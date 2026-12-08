// Package model loads and validates Helicopter model documents.
package model

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

//go:embed schemas/model-v2.json
var modelSchema []byte

var modelValidator = sync.OnceValues(func() (*jsonschema.Schema, error) {
	return compileSchema("model-v2.json", modelSchema)
})

func compileSchema(name string, data []byte) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	resource := "https://helicopter.invalid/schemas/" + name
	if err := compiler.AddResource(resource, doc); err != nil {
		return nil, err
	}
	return compiler.Compile(resource)
}

// Load validates a model before returning its normalized facts and prose.
func Load(modelPath string) (*Input, error) {
	input, err := loadModel(modelPath)
	if err != nil {
		return nil, err
	}
	for _, system := range input.Systems {
		system.normalize()
	}
	return input, nil
}

// VerifyModel checks the model shape against the supplied JSON Schema file, or
// against this build's embedded model schema when schemaPath is empty.
func VerifyModel(modelPath, schemaPath string) error {
	if schemaPath == "" {
		return verifyModelEmbedded(modelPath)
	}
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		return err
	}
	schema, err := compileSchema("supplied-model.json", data)
	if err != nil {
		return fmt.Errorf("%s: %w", schemaPath, err)
	}
	if err := loadDocument(modelPath, schema, nil); err != nil {
		return fmt.Errorf("against schema %s: %w", schemaPath, err)
	}
	return nil
}

func verifyModelEmbedded(modelPath string) error {
	schema, err := modelValidator()
	if err != nil {
		return fmt.Errorf("compile model schema: %w", err)
	}
	if err := loadDocument(modelPath, schema, nil); err != nil {
		return fmt.Errorf("against the embedded model schema: %w", err)
	}
	return nil
}

// SchemaVersion returns the model schema version embedded in this build.
func SchemaVersion() (int, bool) { return embeddedSchemaVersion() }

var embeddedSchemaVersion = sync.OnceValues(func() (int, bool) {
	var doc struct {
		Properties struct {
			SchemaVersion struct {
				Const int `json:"const"`
			} `json:"schema_version"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(modelSchema, &doc); err != nil {
		return 0, false
	}
	return doc.Properties.SchemaVersion.Const, true
})

// VerifyCoverage validates a model and requires explicit descriptions for types,
// fields, tables, and columns.
func VerifyCoverage(modelPath string) error {
	input, err := loadModel(modelPath)
	if err != nil {
		return err
	}
	if err := input.ValidateDescriptions(); err != nil {
		return fmt.Errorf("%s: %w", modelPath, err)
	}
	return nil
}

func loadModel(modelPath string) (*Input, error) {
	var input Input
	schema, err := modelValidator()
	if err != nil {
		return nil, fmt.Errorf("compile model schema: %w", err)
	}
	if err := loadDocument(modelPath, schema, &input); err != nil {
		return nil, err
	}
	if err := input.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", modelPath, err)
	}
	return &input, nil
}

func loadDocument(name string, schema *jsonschema.Schema, dest any) error {
	file, err := os.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := decodeDocument(file, schema, dest); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func decodeDocument(file io.Reader, schema *jsonschema.Schema, dest any) error {
	decoder := yaml.NewDecoder(file)
	var first, second yaml.Node
	if err := decoder.Decode(&first); err != nil {
		return fmt.Errorf("expected one YAML document: %w", err)
	}
	// A nil decode error means a second document followed the first.
	if err := decoder.Decode(&second); err != io.EOF {
		if err != nil {
			return err
		}
		return nodeError(&second, "", "expected one YAML document")
	}
	if len(first.Content) != 1 {
		return nodeError(&first, "", "expected one YAML document")
	}
	instance, err := jsonValue(first.Content[0], "")
	if err != nil {
		return err
	}
	if err := schema.Validate(instance); err != nil {
		return err
	}
	if dest == nil {
		return nil
	}
	data, err := json.Marshal(instance)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dest)
}

func jsonValue(node *yaml.Node, path string) (any, error) {
	switch node.Kind {
	case yaml.MappingNode:
		if node.ShortTag() != "!!map" {
			break
		}
		values := make(map[string]any, len(node.Content)/2)
		for index := 0; index < len(node.Content); index += 2 {
			key, value := node.Content[index], node.Content[index+1]
			if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" {
				return nil, nodeError(key, path, "expected a string key; merge keys are unsupported")
			}
			child := pointer(path, key.Value)
			if _, exists := values[key.Value]; exists {
				return nil, nodeError(key, child, "duplicate mapping key")
			}
			parsed, err := jsonValue(value, child)
			if err != nil {
				return nil, err
			}
			values[key.Value] = parsed
		}
		return values, nil
	case yaml.SequenceNode:
		if node.ShortTag() != "!!seq" {
			break
		}
		values := make([]any, 0, len(node.Content))
		for index, value := range node.Content {
			parsed, err := jsonValue(value, pointer(path, strconv.Itoa(index)))
			if err != nil {
				return nil, err
			}
			values = append(values, parsed)
		}
		return values, nil
	case yaml.ScalarNode:
		switch node.ShortTag() {
		case "!!str":
			return node.Value, nil
		case "!!bool", "!!null", "!!int":
			var value any
			if err := node.Decode(&value); err != nil {
				return nil, nodeError(node, path, err.Error())
			}
			return value, nil
		}
	case yaml.AliasNode:
		return nil, nodeError(node, path, "aliases are unsupported")
	}
	return nil, nodeError(node, path, fmt.Sprintf("unsupported YAML tag %q", node.ShortTag()))
}

func pointer(path, key string) string {
	key = strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
	return path + "/" + key
}

func nodeError(node *yaml.Node, path, message string) error {
	return fmt.Errorf("line %d, column %d %q: %s", node.Line, node.Column, path, message)
}

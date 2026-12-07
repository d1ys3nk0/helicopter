// Package model loads and validates Helicopter fact and annotation documents.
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

//go:embed schemas/model-v1.json
var modelSchema []byte

//go:embed schemas/annotations-v1.json
var annotationsSchema []byte

var factValidator = sync.OnceValues(func() (*jsonschema.Schema, error) {
	return compileSchema("model-v1.json", modelSchema)
})

var annotationValidator = sync.OnceValues(func() (*jsonschema.Schema, error) {
	return compileSchema("annotations-v1.json", annotationsSchema)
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

// Load validates both files before returning their normalized facts and prose.
func Load(modelPath, annotationsPath string) (*Input, error) {
	input, err := loadPair(modelPath, annotationsPath)
	if err != nil {
		return nil, err
	}
	for _, system := range input.Systems {
		system.normalize()
	}
	return input, nil
}

// VerifyModel checks the facts against the caller's JSON Schema.
func VerifyModel(modelPath, schemaPath string) error {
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

// VerifyAnnotations checks both documents and requires descriptions for types,
// fields, tables, and columns.
func VerifyAnnotations(modelPath, annotationsPath string) error {
	input, err := loadPair(modelPath, annotationsPath)
	if err != nil {
		return err
	}
	if err := input.validateDescriptions(); err != nil {
		return fmt.Errorf("%s: %w", annotationsPath, err)
	}
	return nil
}

func loadPair(modelPath, annotationsPath string) (*Input, error) {
	var input Input
	facts, err := factValidator()
	if err != nil {
		return nil, fmt.Errorf("compile model schema: %w", err)
	}
	if err := loadDocument(modelPath, facts, &input); err != nil {
		return nil, err
	}
	if err := input.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", modelPath, err)
	}

	annotations, err := annotationValidator()
	if err != nil {
		return nil, fmt.Errorf("compile annotations schema: %w", err)
	}
	if err := loadDocument(annotationsPath, annotations, &input.Annotations); err != nil {
		return nil, err
	}
	if err := input.validateAnnotations(); err != nil {
		return nil, fmt.Errorf("%s: %w", annotationsPath, err)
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

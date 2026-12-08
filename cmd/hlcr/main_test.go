package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	modelPath       = "../../model/testdata/model.yaml"
	annotationsPath = "../../model/testdata/annotations.yaml"
	schemaPath      = "../../model/schemas/model-v1.json"
)

func TestRunUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "Usage: hlcr") {
		t.Fatalf("no arguments: code %d, stderr %q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"--help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "validate-annotations") {
		t.Fatalf("help: code %d, stdout %q", code, stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"frobnicate"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "frobnicate") {
		t.Fatalf("unknown command: code %d, stderr %q", code, stderr.String())
	}
}

func TestRunValidate(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"validate", "--mp", modelPath, "--ap", annotationsPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate: code %d, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "valid") {
		t.Errorf("validate success message: %q", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate", "--mp", modelPath}, &stdout, &stderr); code != 2 {
		t.Fatalf("validate missing flag: code %d", code)
	}
}

func TestRunValidateModel(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"validate-model", "--mp", modelPath, "--schema", schemaPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate-model: code %d, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "valid") {
		t.Errorf("validate-model success message: %q", stdout.String())
	}

	contents, err := os.ReadFile(modelPath)
	if err != nil {
		t.Fatal(err)
	}
	mutated := filepath.Join(t.TempDir(), "model.yaml")
	if err := os.WriteFile(mutated, []byte(strings.Replace(string(contents), "schema_version: 1", "schema_version: 2", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate-model", "--mp", mutated, "--schema", schemaPath}, &stdout, &stderr); code != 1 {
		t.Fatalf("validate-model invalid: code %d", code)
	}
	if !strings.Contains(stderr.String(), mutated) {
		t.Errorf("diagnostic should name the model file: %q", stderr.String())
	}

	// Without --schema the command validates against the schema embedded in the build.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate-model", "--mp", modelPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate-model embedded: code %d, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "embedded model schema") {
		t.Errorf("embedded success message: %q", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate-model", "--mp", mutated}, &stdout, &stderr); code != 1 {
		t.Fatalf("validate-model embedded invalid: code %d", code)
	}
	if !strings.Contains(stderr.String(), "schema_version 2") || !strings.Contains(stderr.String(), "validates schema_version 1") {
		t.Errorf("embedded version diagnostic: %q", stderr.String())
	}

	stderr.Reset()
	if code := run([]string{"validate-model", "-h"}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate-model help: code %d", code)
	}
	if !strings.Contains(stderr.String(), "Usage: hlcr validate-model --mp MODEL [--schema SCHEMA]") {
		t.Errorf("validate-model usage line: %q", stderr.String())
	}
}

func TestRunValidateAnnotations(t *testing.T) {
	var stdout, stderr bytes.Buffer
	// The bundled sample annotations lack required descriptions.
	if code := run([]string{"validate-annotations", "--mp", modelPath, "--ap", annotationsPath}, &stdout, &stderr); code != 1 {
		t.Fatalf("validate-annotations: code %d, stdout %q", code, stdout.String())
	}
	if !strings.Contains(stderr.String(), "missing or blank descriptions") {
		t.Errorf("coverage diagnostic: %q", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate-annotations", "--mp", modelPath}, &stdout, &stderr); code != 2 {
		t.Fatalf("validate-annotations missing flag: code %d", code)
	}
	if !strings.Contains(stderr.String(), "Usage: hlcr validate-annotations --mp MODEL --ap ANNOTATIONS") {
		t.Errorf("validate-annotations usage line: %q", stderr.String())
	}
}

func TestRunGenerateWiring(t *testing.T) {
	var stdout, stderr bytes.Buffer
	out := filepath.Join(t.TempDir(), "review.html")
	if code := run([]string{"generate", "--mp", "missing.yaml", "--ap", annotationsPath, "-o", out}, &stdout, &stderr); code != 1 {
		t.Fatalf("generate: code %d", code)
	}
	if !strings.Contains(stderr.String(), "missing.yaml") {
		t.Errorf("diagnostic should name the model file: %q", stderr.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Error("failed generate created an output file")
	}
}

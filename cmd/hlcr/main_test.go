package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const modelPath = "../../model/testdata/model.yaml"
const schemaPath = "../../model/schemas/model-v2.json"

func TestRunUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "Usage: hlcr") {
		t.Fatalf("no arguments: code %d, stderr %q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"--help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "validate-coverage") {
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
	if code := run([]string{"validate", "--model", modelPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate: code %d, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "valid") {
		t.Errorf("validate success message: %q", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate"}, &stdout, &stderr); code != 2 {
		t.Fatalf("validate missing flag: code %d", code)
	}
}

func TestRunValidateModel(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"validate-model", "--model", modelPath, "--schema", schemaPath}, &stdout, &stderr); code != 0 {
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
	if err := os.WriteFile(mutated, []byte(strings.Replace(string(contents), "schema_version: 2", "schema_version: 1", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate-model", "--model", mutated, "--schema", schemaPath}, &stdout, &stderr); code != 1 {
		t.Fatalf("validate-model invalid: code %d", code)
	}
	if !strings.Contains(stderr.String(), mutated) {
		t.Errorf("diagnostic should name the model file: %q", stderr.String())
	}

	// Without --schema the command validates against the schema embedded in the build.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate-model", "--model", modelPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate-model embedded: code %d, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "valid") {
		t.Errorf("embedded success message: %q", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate-model", "--model", mutated}, &stdout, &stderr); code != 1 {
		t.Fatalf("validate-model embedded invalid: code %d", code)
	}
	if !strings.Contains(stderr.String(), "/schema_version") || !strings.Contains(stderr.String(), "2") {
		t.Errorf("embedded version diagnostic: %q", stderr.String())
	}

	stderr.Reset()
	if code := run([]string{"validate-model", "-h"}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate-model help: code %d", code)
	}
	if !strings.Contains(stderr.String(), "Usage: hlcr validate-model --model MODEL [--schema SCHEMA]") {
		t.Errorf("validate-model usage line: %q", stderr.String())
	}
}

func TestRunValidateCoverage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"validate-coverage", "--model", modelPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate-coverage: code %d, stderr %q", code, stderr.String())
	}
	if code := run([]string{"validate", "--mp", modelPath, "--ap", "annotations.yaml"}, &stdout, &stderr); code != 2 {
		t.Fatalf("retired pair flags accepted: code %d", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate-coverage"}, &stdout, &stderr); code != 2 {
		t.Fatalf("validate-coverage missing flag: code %d", code)
	}
	if !strings.Contains(stderr.String(), "Usage: hlcr validate-coverage --model MODEL") {
		t.Errorf("validate-coverage usage line: %q", stderr.String())
	}
}

func TestRunGenerateWiring(t *testing.T) {
	var stdout, stderr bytes.Buffer
	out := filepath.Join(t.TempDir(), "review.html")
	if code := run([]string{"generate", "--model", "missing.yaml", "-o", out}, &stdout, &stderr); code != 1 {
		t.Fatalf("generate: code %d", code)
	}
	if !strings.Contains(stderr.String(), "missing.yaml") {
		t.Errorf("diagnostic should name the model file: %q", stderr.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Error("failed generate created an output file")
	}
}

func TestRunGenerateRequireCoverageRejectsBlankDescription(t *testing.T) {
	dir := t.TempDir()
	data, err := os.ReadFile(modelPath)
	if err != nil {
		t.Fatal(err)
	}
	sparse := filepath.Join(dir, "sparse.yaml")
	content := strings.Replace(string(data), "description: The part identifier.", "description: '  '", 1)
	if err := os.WriteFile(sparse, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "review.html")
	const prior = "<html>prior review</html>"
	if err := os.WriteFile(out, []byte(prior), 0600); err != nil {
		t.Fatal(err)
	}
	// The coverage diagnostic must take precedence even when dot is unavailable.
	t.Setenv("PATH", dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"generate", "--model", sparse, "--require-coverage", "-o", out}, &stdout, &stderr); code != 1 {
		t.Errorf("generate: code %d, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "/systems/workshop/modules/inventory/types/Part/fields/id/description") {
		t.Errorf("missing coverage diagnostic: %q", stderr.String())
	}
	after, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != prior {
		t.Errorf("failed generation changed the prior review: %q", after)
	}
}

package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeInput(t *testing.T, name, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestVerifyModelUsesEmbeddedSchema(t *testing.T) {
	if err := VerifyModel("testdata/model.yaml", ""); err != nil {
		t.Fatalf("embedded schema rejected the fixture: %v", err)
	}
	if version, ok := SchemaVersion(); !ok || version != 1 {
		t.Fatalf("unexpected embedded schema version: %d, %v", version, ok)
	}
	contents, err := os.ReadFile("testdata/model.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mutated := writeInput(t, "model.yaml", strings.Replace(string(contents), "schema_version: 1", "schema_version: 2", 1))
	err = VerifyModel(mutated, "")
	if err == nil || !strings.Contains(err.Error(), "schema_version 2") || !strings.Contains(err.Error(), "validates schema_version 1") {
		t.Fatalf("expected a version compatibility diagnostic, got %v", err)
	}
	// A malformed document still reaches the full validation diagnostics.
	broken := writeInput(t, "broken.yaml", "schema_version: 1\nsystems: [")
	if err := VerifyModel(broken, ""); err == nil {
		t.Fatal("malformed model accepted by the embedded schema")
	}
}

func TestVerifyModelUsesSuppliedSchema(t *testing.T) {
	facts := "testdata/model.yaml"
	if err := VerifyModel(facts, "schemas/model-v1.json"); err != nil {
		t.Fatal(err)
	}
	// The supplied schema controls the result, regardless of the embedded model shape.
	custom := writeInput(t, "custom.json", "{\"type\":\"object\",\"required\":[\"label\"]}")
	if err := VerifyModel(facts, custom); err == nil || !strings.Contains(err.Error(), "label") {
		t.Fatalf("expected supplied schema to reject the fixture, got %v", err)
	}
	other := writeInput(t, "other.yaml", "label: Other model\n")
	if err := VerifyModel(other, custom); err != nil {
		t.Fatalf("the embedded model shape was applied to the supplied schema: %v", err)
	}
	duplicate := writeInput(t, "duplicate.yaml", "label: First\nlabel: Second\n")
	if err := VerifyModel(duplicate, custom); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected strict YAML parsing, got %v", err)
	}
	broken := writeInput(t, "broken.json", "{")
	if err := VerifyModel(facts, broken); err == nil || !strings.Contains(err.Error(), broken) {
		t.Fatalf("expected invalid schema path in diagnostic, got %v", err)
	}
	if err := VerifyModel(facts, filepath.Join(t.TempDir(), "missing.json")); !os.IsNotExist(err) {
		t.Fatalf("expected missing schema error, got %v", err)
	}
}

func TestVerifyAnnotationsReportsAllMissingDescriptions(t *testing.T) {
	facts := writeInput(t, "model.yaml", `
schema_version: 1
systems:
  workshop:
    sources: {code: {revision: current}}
    modules:
      inventory:
        types:
          Item:
            kind: entity
            evidence: {source: code, path: Item.java}
            fields:
              id: {type: ItemID, type_ref: inventory/ItemID}
          ItemID:
            kind: typed_id
            evidence: {source: code, path: Item.java}
    stores:
      db:
        kind: postgresql
        tables:
          inventory.item:
            owner: inventory
            evidence: {source: code, path: schema.sql}
            columns:
              id: {type: uuid, nullable: false}
`)
	const complete = `
schema_version: 1
systems:
  workshop:
    modules:
      inventory:
        types:
          Item:
            description: Item tracked in inventory.
            fields:
              id: {description: Identity assigned to this item.}
          ItemID:
            description: Identifier type used by inventory.
    stores:
      db:
        tables:
          inventory.item:
            description: Stores one row per item.
            columns:
              id: {description: Stored identifier of the item.}
`
	if err := VerifyAnnotations(facts, writeInput(t, "complete.yaml", complete)); err != nil {
		t.Fatal(err)
	}
	gaps := strings.NewReplacer(
		"description: Item tracked in inventory.", "title: Item",
		"description: Identity assigned to this item.", "description: '  '",
		"description: Stores one row per item.", "description: ''",
		"description: Stored identifier of the item.", "title: Stored identifier",
	).Replace(complete)
	err := VerifyAnnotations(facts, writeInput(t, "gaps.yaml", gaps))
	if err == nil {
		t.Fatal("expected coverage failure")
	}
	for _, location := range []string{
		"4 missing or blank descriptions",
		"/modules/inventory/types/Item/description",
		"/modules/inventory/types/Item/fields/id/description",
		"/stores/db/tables/inventory.item/description",
		"/stores/db/tables/inventory.item/columns/id/description",
	} {
		if !strings.Contains(err.Error(), location) {
			t.Errorf("missing %q in %v", location, err)
		}
	}
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	if err := VerifyAnnotations(facts, missing); !os.IsNotExist(err) {
		t.Fatalf("expected missing annotations error, got %v", err)
	}
	if err := VerifyAnnotations(facts, writeInput(t, "broken.yaml", "systems: [")); err == nil {
		t.Fatal("malformed annotations accepted")
	}
}

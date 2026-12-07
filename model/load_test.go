package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	input, err := Load("testdata/model.yaml", "testdata/annotations.yaml")
	if err != nil {
		t.Fatal(err)
	}
	system := input.Systems["workshop"]
	domain := system.Stores["db"].Domains["warehouse.part_code"]
	column := system.Tables["db/warehouse.parts"].Columns["code"]
	if column.Domain != "warehouse.part_code" || domain.BaseType != "text" ||
		domain.Checks["part_code_not_empty"].Expression != "VALUE <> ''" {
		t.Fatalf("expected a column referring to the shared SQL domain, got %+v and %+v", column, domain)
	}
	if system.Types["inventory/Part"].AggregateRoot == nil || system.Types["inventory/Shelf"].AggregateRoot != nil {
		t.Fatal("only the entity with explicit evidence should be an aggregate root")
	}
	if system.Types["inventory/PartId"].Kind != "typed_id" || system.Types["dispatch/ShipmentPartLink"].Kind != "link_record" {
		t.Fatal("expected declared structural kinds to remain distinct")
	}
	edges := system.Incoming(Endpoint{Table: "db/warehouse.parts"})
	if len(edges) != 2 || edges[0].Kind != "physical_fk" || edges[1].Kind != "application_lookup" {
		t.Fatalf("unexpected incoming edges: %+v", edges)
	}
	if edges[0].TargetCardinality != "0..1" || edges[0].SourceCardinality != "0..*" {
		t.Fatalf("unexpected cardinalities: %+v", edges[0])
	}
	domainEdge := system.Incoming(Endpoint{Type: "inventory/Part"})[1]
	if domainEdge.Kind != "belongs_to" || domainEdge.From.Field != "partId" || domainEdge.TargetCardinality != "0..1" {
		t.Fatalf("expected a separate domain edge, got %+v", domainEdge)
	}
}

func TestInvalidInput(t *testing.T) {
	tests := []struct{ name, file, old, replacement, diagnostic string }{
		{"version", "model", "schema_version: 1", "schema_version: 2", "/schema_version"},
		{"duplicate", "model", "schema_version: 1", "schema_version: 1\nschema_version: 1", "duplicate"},
		{"wrong YAML type", "model", "nullable: false", "nullable: 'false'", "/nullable"},
		{"unknown", "model", "kind: entity", "kind: entity\n            extra: true", "extra"},
		{"bad table", "model", "target_table: db/warehouse.parts", "target_table: db/warehouse.missing", "target_table"},
		{"bad domain", "model", "domain: warehouse.part_code", "domain: shipping.missing", "/domain"},
		{"domain evidence", "model", "line: 2}", "line: 2, end_line: 1}", "/checks/part_code_not_empty/evidence/end_line"},
		{"bad column", "model", "target_columns: [id]", "target_columns: [missing]", "target_columns"},
		{"duplicate quoted key", "model", "schema_version: 1", "schema_version: 1\n'schema_version': 1", "duplicate"},
		{"missing owner", "model", "owner: inventory", "owner: missing", "/owner"},
		{"source traversal", "model", "path: app/Part.java", "path: ../app/Part.java", "/evidence/path"},
		{"unverified lookup", "model", "mode: read", "mode: write", "/operation"},
		{"missing result type", "model", "returns: dispatch/ShipmentReceipt", "returns: dispatch/Missing", "/returns"},
		{"missing store", "model", "target: {store: files}", "target: {store: missing}", "/target/store"},
		{"unknown domain endpoint", "model", "type: dispatch/Shipment, field: partId, cardinality", "type: dispatch/Missing, field: partId, cardinality", "/domain_relations/shipment_owner_part/from/type"},
		{"unknown domain field", "model", "field: partId, cardinality:", "field: missing, cardinality:", "/domain_relations/shipment_owner_part/from/field"},
		{"bad via", "model", "kind: belongs_to", "kind: belongs_to\n        via: dispatch/Missing", "/domain_relations/shipment_owner_part/via"},
		{"belongs to many", "model", "cardinality: '0..1'", "cardinality: '0..*'", "/domain_relations/shipment_owner_part/to/cardinality"},
		{"mixed many to many", "model", "kind: belongs_to", "kind: many_to_many", "/domain_relations/shipment_owner_part"},
		{"bad field annotation", "annotations", "              id:", "              missing:", "/fields/missing"},
		{"multiple docs", "annotations", "schema_version: 1", "schema_version: 1\n---\nschema_version: 1", "one YAML document"},
		{"aliases", "model", "nullable: false", "nullable: *missing", "unknown anchor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contents, err := os.ReadFile("testdata/" + tt.file + ".yaml")
			if err != nil {
				t.Fatal(err)
			}
			mutated := strings.Replace(string(contents), tt.old, tt.replacement, 1)
			if mutated == string(contents) {
				t.Fatal("fixture replacement did not match")
			}
			temporary := filepath.Join(t.TempDir(), tt.file+".yaml")
			if err := os.WriteFile(temporary, []byte(mutated), 0600); err != nil {
				t.Fatal(err)
			}
			modelPath, annotationPath := "testdata/model.yaml", "testdata/annotations.yaml"
			if tt.file == "model" {
				modelPath = temporary
			} else {
				annotationPath = temporary
			}
			if _, err := Load(modelPath, annotationPath); err == nil || !strings.Contains(err.Error(), tt.diagnostic) || !strings.Contains(err.Error(), temporary) {
				t.Fatalf("expected a diagnostic mentioning %q and %q, got %v", temporary, tt.diagnostic, err)
			}
		})
	}
}

func TestNormalizeKeys(t *testing.T) {
	table := Table{
		Columns: map[string]Column{"scope": {}, "left": {}, "right": {Nullable: true}},
		UniqueKeys: map[string]Key{
			"partial": {Columns: []string{"left"}, Predicate: "published"},
			"pair":    {Columns: []string{"scope", "left", "right"}, NullsNotDistinct: true},
		},
	}
	system := System{Tables: map[string]Table{"db/app.links": table}}
	fk := ForeignKey{
		Columns:       []string{"scope", "right"},
		TargetColumns: []string{"scope", "id"},
	}
	if requiredTarget(table, fk) {
		t.Fatal("MATCH SIMPLE allows the right value to be null")
	}
	fk.Match = "full"
	if !requiredTarget(table, fk) {
		t.Fatal("MATCH FULL requires a target with a non-null scope")
	}
	validated := false
	fk.Validated = &validated
	if requiredTarget(table, fk) {
		t.Fatal("unvalidated constraints allow preexisting rows without a target")
	}
	if hasUniqueKey(table, []string{"left"}, true) || hasUniqueKey(table, []string{"scope", "left"}, false) {
		t.Fatal("partial uniqueness cannot establish a target key or inverse cardinality")
	}
	left := Edge{SourceColumns: []string{"scope", "left"}, SourceCardinality: "0..*", TargetCardinality: "1"}
	right := Edge{SourceColumns: []string{"scope", "right"}, SourceCardinality: "0..*", TargetCardinality: "1"}
	joins := joinPairs(system.Tables["db/app.links"], "db/app.links", []Edge{left, right})
	if len(joins) != 1 || joins[0].Table != "db/app.links" {
		t.Fatalf("expected a scope-sharing bridge pair, got %+v", joins)
	}
}

func TestNestedMappingAndProse(t *testing.T) {
	modelPath := filepath.Join(t.TempDir(), "model.yaml")
	contents, err := os.ReadFile("testdata/model.yaml")
	if err != nil {
		t.Fatal(err)
	}
	nested := strings.Replace(string(contents), "id: {type: UUID}", "identity: {type: Identity, type_ref: inventory/PartIdentity}\n          PartIdentity:\n            kind: value\n            evidence: {source: service, path: app/PartIdentity.java}\n            fields:\n              id: {type: UUID}", 1)
	nested = strings.Replace(nested, "fields: {id: id}", "fields: {identity.id: id}", 1)
	nested = strings.Replace(nested, "to: {type: inventory/Part, field: id}", "to: {type: inventory/Part, field: identity.id}", 1)
	if err := os.WriteFile(modelPath, []byte(nested), 0600); err != nil {
		t.Fatal(err)
	}
	annotationPath := filepath.Join(t.TempDir(), "annotations.yaml")
	annotations := `---

schema_version: 1

systems:
  workshop:
    modules:
      inventory:
        types:
          PartIdentity:
            title: Identity
            description: Type description.
          Part:
            fields:
              identity:
                description: Field override.
`
	if err := os.WriteFile(annotationPath, []byte(annotations), 0600); err != nil {
		t.Fatal(err)
	}
	input, err := Load(modelPath, annotationPath)
	if err != nil {
		t.Fatal(err)
	}
	system := input.Systems["workshop"]
	field, exists := system.Field("inventory/Part", "identity.id")
	if !exists || field.Type != "UUID" {
		t.Fatalf("expected nested UUID field, got %+v", field)
	}
	top, _ := system.Field("inventory/Part", "identity")
	prose := input.Annotations.Systems["workshop"].FieldProse("inventory/Part", "identity", top)
	if prose.Title != "Identity" || prose.Description != "Field override." {
		t.Fatalf("expected the type title and field override, got %+v", prose)
	}
}

func TestPhysicalForeignKeyColumnQueries(t *testing.T) {
	input, err := Load("testdata/model.yaml", "testdata/annotations.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s := input.Systems["workshop"]
	outgoing := s.Outgoing(Endpoint{Table: "db/shipping.shipments", Column: "part_id"})
	if len(outgoing) != 1 || outgoing[0].Name != "shipment_part_fk" {
		t.Fatalf("expected the FK from shipments.part_id, got %+v", outgoing)
	}
	incoming := s.Incoming(Endpoint{Table: "db/warehouse.parts", Column: "id"})
	if len(incoming) != 2 || incoming[0].Kind != "physical_fk" || incoming[1].Kind != "application_lookup" {
		t.Fatalf("expected both the FK and lookup at parts.id, got %+v", incoming)
	}
	if unrelated := s.Outgoing(Endpoint{Table: "db/shipping.shipments", Column: "id"}); len(unrelated) != 0 {
		t.Fatalf("expected no FK from unrelated shipments.id, got %+v", unrelated)
	}
	if unrelated := s.Incoming(Endpoint{Table: "db/warehouse.parts", Column: "code"}); len(unrelated) != 0 {
		t.Fatalf("expected no edge to unrelated parts.code, got %+v", unrelated)
	}
}

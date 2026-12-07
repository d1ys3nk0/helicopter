package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d1ys3nk0/helicopter/model"
)

func TestGenerateAndPreserveOutput(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "review.html")
	// A deterministic dot substitute also checks that stderr and failures are surfaced.
	dot := filepath.Join(dir, "dot")
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf '<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	mp, ap := "../model/testdata/model.yaml", "../model/testdata/annotations.yaml"
	if err := Generate(mp, ap, out); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"inventory/Part", "warehouse.parts", "shipment_part_fk", "part_id → id", "dispatch_shipment", "No declared type mapping", "Source:"} {
		if !strings.Contains(string(first), want) {
			t.Errorf("missing %q", want)
		}
	}
	if err := Generate(mp, ap, out); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(out)
	if string(first) != string(second) {
		t.Error("output is not deterministic")
	}
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf 'broken graph' >&2\nexit 4\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := Generate(mp, ap, out); err == nil || !strings.Contains(err.Error(), "broken graph") {
		t.Fatalf("missing dot diagnostic: %v", err)
	}
	after, _ := os.ReadFile(out)
	if string(after) != string(first) {
		t.Error("failure replaced output")
	}
	if err := Generate("missing.yaml", ap, out); err == nil {
		t.Error("missing input accepted")
	}
	after, _ = os.ReadFile(out)
	if string(after) != string(first) {
		t.Error("invalid input replaced output")
	}
	if err := os.Remove(dot); err != nil {
		t.Fatal(err)
	}
	if err := Generate(mp, ap, out); err == nil || !strings.Contains(err.Error(), "dot") {
		t.Fatalf("missing startup diagnostic: %v", err)
	}
}

func TestGenerateOutputPermissions(t *testing.T) {
	dir := t.TempDir()
	dot := filepath.Join(dir, "dot")
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf '<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	mp, ap := "../model/testdata/model.yaml", "../model/testdata/annotations.yaml"
	out := filepath.Join(dir, "review.html")
	if err := Generate(mp, ap, out); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Errorf("generated mode = %o, want 644", perm)
	}
	if err := os.Chmod(out, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Generate(mp, ap, out); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("regenerated mode = %o, want the preserved 600", perm)
	}
}

func TestEscaping(t *testing.T) {
	dir := t.TempDir()
	dot := filepath.Join(dir, "dot")
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf '<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	annotation := filepath.Join(dir, "annotations.yaml")
	content := "---\n\nschema_version: 1\nsystems:\n  workshop:\n    description: '<script>alert(1)</script>'\n"
	if err := os.WriteFile(annotation, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.html")
	if err := Generate("../model/testdata/model.yaml", annotation, out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if strings.Contains(string(b), "<script>alert(1)</script>") || !strings.Contains(string(b), "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatal("annotation not escaped")
	}
}

func TestGraphLinksIsolatedTablesAndModuleProse(t *testing.T) {
	if _, err := exec.LookPath("dot"); err != nil {
		t.Skip("Graphviz unavailable")
	}
	dir := t.TempDir()
	facts, err := os.ReadFile("../model/testdata/model.yaml")
	if err != nil {
		t.Fatal(err)
	}
	facts = []byte(strings.Replace(string(facts), "          shipping.shipments:\n", "          warehouse.shelves:\n            owner: inventory\n            evidence: {source: service, path: migrations/V001.sql, line: 1}\n            columns:\n              id: {type: uuid, nullable: false}\n          shipping.shipments:\n", 1))
	mp := filepath.Join(dir, "facts.yaml")
	if err := os.WriteFile(mp, facts, 0600); err != nil {
		t.Fatal(err)
	}
	ann := "---\n\nschema_version: 1\nsystems:\n  workshop:\n    modules:\n      inventory:\n        title: Stock room\n        description: Inventory module description.\n"
	ap := filepath.Join(dir, "annotations.yaml")
	if err := os.WriteFile(ap, []byte(ann), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "output.html")
	if err := Generate(mp, ap, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	for _, want := range []string{"Stock room", "Inventory module description.", "db/warehouse.shelves", `xlink:href="#` + id("workshop", "table", "db/warehouse.shelves") + `"`, "Schema-only evidence so far", "semantic_reference · shipment_part", "application_lookup · shipment_part_lookup", "Confirmed Java read", `stroke-dasharray=`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(html, "<?xml") || strings.Contains(html, "<!DOCTYPE svg") {
		t.Error("SVG prolog embedded in HTML")
	}
	system, err := model.Load(mp, ap)
	if err != nil {
		t.Fatal(err)
	}
	domain, _ := diagramDOT("workshop", "inventory", domainView, system.Systems["workshop"])
	database, _ := diagramDOT("workshop", "inventory", databaseView, system.Systems["workshop"])
	if !strings.Contains(domain, "inventory/Shelf") || !strings.Contains(domain, "belongs to") ||
		!strings.Contains(domain, "[dispatch] Shipment") || strings.Contains(domain, "warehouse.parts") {
		t.Errorf("unexpected domain diagram:\n%s", domain)
	}
	if !strings.Contains(database, "db/warehouse.shelves") || !strings.Contains(database, "part_id → id") ||
		!strings.Contains(database, "part_id [FK]") || strings.Contains(database, "dispatch/Shipment") {
		t.Errorf("unexpected database diagram:\n%s", database)
	}
	for _, target := range []string{id("workshop", "type", "inventory/Part"), id("workshop", "table", "db/warehouse.parts")} {
		if !strings.Contains(html, `href="#`+target+`" data-mapping`) {
			t.Errorf("missing mapping link to %s", target)
		}
	}
}

func TestTableCoverageIndependentOfMapping(t *testing.T) {
	dir := t.TempDir()
	dot := filepath.Join(dir, "dot")
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf '<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	input, err := model.Load("../model/testdata/model.yaml", "../model/testdata/annotations.yaml")
	if err != nil {
		t.Fatal(err)
	}
	system := input.Systems["workshop"]
	operation := system.Operations["dispatch_shipment"]
	// Leave the mapped parts table without access evidence, and exercise an
	// unmapped table with both whole-table and column-level runtime accesses.
	operation.Accesses = []model.Access{
		{Mode: "read", Target: model.Endpoint{Table: "db/shipping.shipments"}},
		{Mode: "write", Target: model.Endpoint{Table: "db/shipping.shipments", Column: "part_id"}},
	}
	system.Operations["dispatch_shipment"] = operation
	result, err := build(input)
	if err != nil {
		t.Fatal(err)
	}
	var mapped, runtime card
	for _, c := range result.Systems[0].Cards {
		switch c.Ref {
		case "db/warehouse.parts":
			mapped = c
		case "db/shipping.shipments":
			runtime = c
		}
	}
	coverage := func(c card) string {
		var values []string
		for _, r := range c.Rows {
			if r.Name == "Coverage" {
				values = append(values, r.Value)
			}
		}
		return strings.Join(values, " ")
	}
	if got := coverage(mapped); !strings.Contains(got, "Schema-only evidence") || strings.Contains(got, "No declared type mapping") {
		t.Errorf("mapped table coverage: %q", got)
	}
	if got := coverage(runtime); !strings.Contains(got, "No declared type mapping") || strings.Contains(got, "Schema-only evidence") {
		t.Errorf("runtime table coverage: %q", got)
	}
	var accesses []string
	for _, section := range runtime.Sections {
		if section.Name == "Verified operations" {
			for _, r := range section.Rows {
				accesses = append(accesses, r.Value)
			}
		}
	}
	if got := strings.Join(accesses, " "); !strings.Contains(got, "read db/shipping.shipments") || !strings.Contains(got, "write db/shipping.shipments.part_id") {
		t.Errorf("runtime accesses: %q", got)
	}
	// Column-only access is sufficient evidence too.
	operation.Accesses = operation.Accesses[1:]
	system.Operations["dispatch_shipment"] = operation
	result, err = build(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range result.Systems[0].Cards {
		if c.Ref == "db/shipping.shipments" && strings.Contains(coverage(c), "Schema-only evidence") {
			t.Error("column access incorrectly classified as schema-only")
		}
	}
}

func TestAnnotationTitlesAreRendered(t *testing.T) {
	dir := t.TempDir()
	dot := filepath.Join(dir, "dot")
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf '<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	facts, err := os.ReadFile("../model/testdata/model.yaml")
	if err != nil {
		t.Fatal(err)
	}
	facts = []byte(strings.Replace(string(facts), "id: {type: UUID}", "id: {type: UUID, type_ref: inventory/PartId}", 1))
	mp := filepath.Join(dir, "facts.yaml")
	if err := os.WriteFile(mp, facts, 0600); err != nil {
		t.Fatal(err)
	}
	annotations := `---

schema_version: 1
systems:
  workshop:
    title: System title
    modules:
      inventory:
        title: Module title
        types:
          PartId:
            title: Referenced title
          Part:
            title: Type title
            fields:
              id:
                title: Field override
    stores:
      db:
        title: Store title
        tables:
          shipping.shipments:
            title: Table title
            columns:
              part_id:
                title: Column title
            foreign_keys:
              shipment_part_fk:
                title: FK title
    relations:
      shipment_part:
        title: Semantic title
      shipment_part_lookup:
        title: Lookup title
    operations:
      dispatch_shipment:
        title: Operation title
`
	ap := filepath.Join(dir, "annotations.yaml")
	if err := os.WriteFile(ap, []byte(annotations), 0600); err != nil {
		t.Fatal(err)
	}
	input, err := model.Load(mp, ap)
	if err != nil {
		t.Fatal(err)
	}
	result, err := build(input)
	if err != nil {
		t.Fatal(err)
	}
	sys := result.Systems[0]
	if sys.Title != "System title" || sys.Modules[1].Title != "Module title" {
		t.Fatalf("system/module titles missing: %+v", sys.Modules)
	}
	var part, store, table, operation card
	for _, c := range sys.Cards {
		switch c.Ref {
		case "inventory/Part":
			part = c
		case "db":
			store = c
		case "db/shipping.shipments":
			table = c
		case "dispatch_shipment":
			operation = c
		}
	}
	if part.Title != "Type title" || store.Title != "Store title" || table.Title != "Table title" || operation.Title != "Operation title" {
		t.Fatal("card title missing")
	}
	find := func(c card, text string) bool {
		for _, r := range c.Rows {
			if strings.Contains(r.Detail, text) {
				return true
			}
		}
		for _, section := range c.Sections {
			for _, r := range section.Rows {
				if strings.Contains(r.Detail, text) {
					return true
				}
			}
		}
		return false
	}
	if !find(part, "Field override") || find(part, "Referenced title") {
		t.Error("explicit field title did not override referenced title")
	}
	ann := input.Annotations.Systems["workshop"]
	module := ann.Modules["inventory"]
	typ := module.Types["Part"]
	delete(typ.Fields, "id")
	result, err = build(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range result.Systems[0].Cards {
		if c.Ref == "inventory/Part" && !find(c, "Referenced title") {
			t.Error("referenced type title not inherited")
		}
	}

	for _, title := range []string{"Column title", "FK title"} {
		if !find(table, title) {
			t.Errorf("missing %s", title)
		}
	}
	if !find(part, "Semantic title") {
		t.Error("missing semantic title")
	}
	var foundLookup bool
	for _, c := range sys.Cards {
		if find(c, "Lookup title") {
			foundLookup = true
		}
	}
	if !foundLookup {
		t.Error("missing lookup title")
	}
}

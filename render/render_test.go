package render

import (
	"bytes"
	"fmt"
	"html/template"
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
	mp := "../model/testdata/model.yaml"
	if err := Generate(mp, out); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"inventory/Part", "warehouse.parts", "shipment_part_fk", "part_id → id", "dispatch_shipment", "The part identifier.", "The selected part.", "A shipment can be recorded before selecting a part.", "Dispatch reads the selected part at the time of shipment.", "Record a shipment after resolving the selected part.", "No declared type mapping", "Source:"} {
		if !strings.Contains(string(first), want) {
			t.Errorf("missing %q", want)
		}
	}
	if err := Generate(mp, out); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(out)
	if string(first) != string(second) {
		t.Error("output is not deterministic")
	}
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf 'broken graph' >&2\nexit 4\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := Generate(mp, out); err == nil || !strings.Contains(err.Error(), "broken graph") {
		t.Fatalf("missing dot diagnostic: %v", err)
	}
	after, _ := os.ReadFile(out)
	if string(after) != string(first) {
		t.Error("failure replaced output")
	}
	if err := Generate("missing.yaml", out); err == nil {
		t.Error("missing input accepted")
	}
	after, _ = os.ReadFile(out)
	if string(after) != string(first) {
		t.Error("invalid input replaced output")
	}
	if err := os.Remove(dot); err != nil {
		t.Fatal(err)
	}
	if err := Generate(mp, out); err == nil || !strings.Contains(err.Error(), "dot") {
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
	mp := "../model/testdata/model.yaml"
	out := filepath.Join(dir, "review.html")
	if err := Generate(mp, out); err != nil {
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
	if err := Generate(mp, out); err != nil {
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
	facts, err := os.ReadFile("../model/testdata/model.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mp := filepath.Join(dir, "model.yaml")
	content := strings.Replace(string(facts), "title: Workshop", "title: Workshop\n    description: '<script>alert(1)</script>'", 1)
	content = strings.Replace(content, "      inventory:", "      inventory:\n        title: 'Parts < Stock & Supply'", 1)
	if err := os.WriteFile(mp, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.html")
	if err := Generate(mp, out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if strings.Contains(string(b), "<script>alert(1)</script>") || !strings.Contains(string(b), "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatal("model prose not escaped")
	}
	if !strings.Contains(string(b), `<h3>Parts &lt; Stock &amp; Supply</h3>`) {
		t.Fatal("module panel missing the escaped title heading")
	}
}

func TestTabsOverviewAndModuleDiagrams(t *testing.T) {
	if _, err := exec.LookPath("dot"); err != nil {
		t.Skip("Graphviz unavailable")
	}
	dir := t.TempDir()
	facts, err := os.ReadFile("../model/testdata/model.yaml")
	if err != nil {
		t.Fatal(err)
	}
	facts = []byte(strings.Replace(string(facts), "          shipping.shipments:\n", "          warehouse.shelves:\n            owner: inventory\n            evidence: {source: service, path: migrations/V001.sql, line: 1}\n            columns:\n              id: {type: uuid, nullable: false}\n          shipping.shipments:\n", 1))
	facts = []byte(strings.Replace(string(facts), "      inventory:\n", "      inventory:\n        description: Inventory module description.\n", 1))
	legacy, _, _ := strings.Cut(string(facts), "    domain_views:\n")
	_, afterViews, _ := strings.Cut(string(facts), "    relations:\n")
	facts = []byte(legacy + "    relations:\n" + afterViews)
	facts = []byte(strings.Replace(string(facts), "        label: Receives shipments\n        label_direction: to_from\n        description: A part can appear in several shipments.\n", "", 1))
	mp := filepath.Join(dir, "model.yaml")
	if err := os.WriteFile(mp, facts, 0600); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "output.html")
	if err := Generate(mp, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	// The first tab is the module overview; module tabs use the exact YAML keys.
	for _, want := range []string{`aria-selected="true" tabindex="0">Module links</button>`, `data-tab="inventory" aria-controls="panel-workshop-inventory" aria-selected="false" tabindex="-1">inventory</button>`, `data-tab="dispatch" aria-controls="panel-workshop-dispatch" aria-selected="false" tabindex="-1">dispatch</button>`, "Inventory module description."} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	// Inspector lists, search and their controls are gone from the page.
	for _, gone := range []string{"Inspectors", "type=\"search\"", "data-expand", "data-collapse", "<details class=\"card\"", "data-pair=", "+N других"} {
		if strings.Contains(html, gone) {
			t.Errorf("page still contains %q", gone)
		}
	}
	// Module nodes open dependency modals instead of switching tabs.
	if !strings.Contains(html, "data-module-deps=\"") || !strings.Contains(html, "Dependencies of module") {
		t.Error("module dependency modals missing")
	}
	// Both diagrams live in every module tab.
	if got := strings.Count(html, "<h3>Domain model</h3>"); got < 2 {
		t.Errorf("domain sections = %d, want one per module tab", got)
	}
	if got := strings.Count(html, "<h3>ERD</h3>"); got < 2 {
		t.Errorf("ERD sections = %d, want one per module tab", got)
	}
	// Every diagram of every module has foreign entities in this model, so
	// each gets its own toggle; foreign nodes stay hidden until it is pressed.
	if got := strings.Count(html, ">Show foreign modules</button>"); got != 4 {
		t.Errorf("foreign toggles = %d, want one per diagram with foreign entities", got)
	}
	if !strings.Contains(html, "show-foreign") {
		t.Error("default-hidden foreign CSS missing")
	}
	// Every graph carries zoom controls: one overview plus two diagrams per module.
	for _, control := range []struct {
		label string
		want  int
	}{
		{">Reset zoom</button>", 5},
		{">Fit to screen</button>", 5},
	} {
		if got := strings.Count(html, control.label); got != control.want {
			t.Errorf("%s count = %d, want %d", control.label, got, control.want)
		}
	}
	if strings.Contains(html, "Fit to width") {
		t.Error("old fit-to-width control still present")
	}
	for _, want := range []string{`data-panel="inventory"`, `data-panel="dispatch"`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, want := range []string{"db/warehouse.shelves", `xlink:href="#` + id("workshop", "table", "db/warehouse.shelves") + `"`, "Schema only", "semantic_reference · shipment_part", "application_lookup · shipment_part_lookup", "Confirmed Java read", `stroke-dasharray=`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(html, "<?xml") || strings.Contains(html, "<!DOCTYPE svg") {
		t.Error("SVG prolog embedded in HTML")
	}
	system, err := model.Load(mp)
	if err != nil {
		t.Fatal(err)
	}
	domain, _, domainForeign := diagramDOT("workshop", system.Systems["workshop"], diagramSpec{name: "inventory", kind: domainView})
	database, _, databaseForeign := diagramDOT("workshop", system.Systems["workshop"], diagramSpec{name: "inventory", kind: databaseView})
	if !domainForeign || !databaseForeign {
		t.Errorf("diagrams with foreign entities not flagged: domain=%t database=%t", domainForeign, databaseForeign)
	}
	if !strings.Contains(domain, "inventory/Shelf") || !strings.Contains(domain, "belongs to") ||
		!strings.Contains(domain, "[dispatch] Shipment") || strings.Contains(domain, "warehouse.parts") {
		t.Errorf("unexpected domain diagram:\n%s", domain)
	}
	if !strings.Contains(database, "db/warehouse.shelves") || !strings.Contains(database, "part_id → id") ||
		!strings.Contains(database, dotText("warehouse.parts")) || !strings.Contains(database, dotText("warehouse.shelves")) ||
		strings.Contains(database, "part_id [FK]") || strings.Contains(database, "dispatch/Shipment") {
		t.Errorf("unexpected database diagram:\n%s", database)
	}
	// Foreign nodes and the edges touching them carry markers the page hides
	// by default; local nodes and local-only edges stay unmarked.
	if !strings.Contains(domain, `class="foreign_node"`) || !strings.Contains(domain, `class="foreign_edge"`) {
		t.Errorf("domain diagram missing foreign markers:\n%s", domain)
	}
	if !strings.Contains(database, `class="foreign_node"`) || !strings.Contains(database, `class="foreign_edge"`) {
		t.Errorf("database diagram missing foreign markers:\n%s", database)
	}
	for line := range strings.SplitSeq(database, "\n") {
		if strings.Contains(line, "->") {
			continue // edge lines are checked separately
		}
		if strings.Contains(line, dotText("db/warehouse.parts")+" [id=") && strings.Contains(line, "foreign") {
			t.Errorf("local table node marked foreign: %s", line)
		}
	}
	if strings.Contains(html, "PK = primary key") {
		t.Error("ERD legend still explains removed column marks")
	}
	for _, target := range []string{id("workshop", "type", "inventory/Part"), id("workshop", "table", "db/warehouse.parts")} {
		if !strings.Contains(html, `href="#`+target+`"`) {
			t.Errorf("missing mapping link to %s", target)
		}
	}
}

func TestCuratedDomainViewsAndRelationshipDetails(t *testing.T) {
	if _, err := exec.LookPath("dot"); err != nil {
		t.Skip("Graphviz unavailable")
	}
	facts, err := os.ReadFile("../model/testdata/model.yaml")
	if err != nil {
		t.Fatal(err)
	}
	content := strings.NewReplacer(
		"        label: Receives shipments", `        label: 'Receives "shipments" <script>alert(81)</script> \N'`,
		"        description: A part can appear in several shipments.", "        description: 'Cites <img src=x onerror=alert(82)> as text.'",
		"        to: {type: inventory/Part, cardinality: '0..1'}", "        to: {type: inventory/Part, cardinality: '0..1'}\n        via: dispatch/ShipmentPartLink",
		"    domain_views:\n", "    domain_views:\n      summary:\n        title: Summary\n        nodes: {inventory/Shelf: Stored shelf}\n        relations: []\n",
		"        relations: [shipment_owner_part]\n", "        relations: [shipment_owner_part, shipment_tracking, shipment_record]\n",
		"    domain_relations:\n", "    domain_relations:\n      shipment_tracking:\n        kind: association\n        from: {type: dispatch/Shipment, cardinality: '1..*'}\n        to: {type: inventory/Part, cardinality: '?'}\n        evidence: {source: service, path: app/Shipment.java, line: 9}\n      shipment_record:\n        kind: association\n        from: {type: dispatch/Shipment, cardinality: '1'}\n        to: {type: inventory/Part, cardinality: '1'}\n        evidence: {source: service, path: app/Shipment.java, line: 10}\n",
		"          shipping.shipments:\n", "            unique_keys:\n              part_key: {columns: [id, code]}\n          shipping.shipments:\n",
		"              part_id: {type: uuid, nullable: true, description: The selected part.}\n", "              part_id: {type: uuid, nullable: false, description: The selected part.}\n              part_code: {type: text, nullable: false}\n",
		"                columns: [part_id]", "                columns: [part_id, part_code]",
		"                target_columns: [id]", "                target_columns: [id, code]",
	).Replace(string(facts))
	_, body, _ := strings.Cut(content, "  workshop:\n")
	content += "  warehouse:\n" + body
	dir := t.TempDir()
	mp := filepath.Join(dir, "model.yaml")
	out := filepath.Join(dir, "output.html")
	if err := os.WriteFile(mp, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Generate(mp, out); err != nil {
		t.Fatal(err)
	}
	report, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	html := string(report)
	for _, want := range []string{
		`id="view/workshop/fulfillment"`, `id="view/warehouse/fulfillment"`,
		`aria-selected="true" tabindex="0">Fulfillment lifecycle</button>`,
		`aria-selected="false" tabindex="-1">Summary</button>`,
		"How parts and shipments are connected.", "Stock part", "Recorded shipment", "Stored shelf",
		`inventory/Part&#45;&gt;dispatch/Shipment`, `dispatch/Shipment&#45;&gt;inventory/Part`,
		`xlink:href="#view/workshop/fulfillment/`, `xlink:href="#view/warehouse/fulfillment/`,
		`&lt;script&gt;alert(81)&lt;/script&gt; \N`, "&lt;img src=x onerror=alert(82)&gt;",
		"dispatch/Shipment.partId</a> · Cardinality 0..*", "inventory/Part</a> · Cardinality 0..1",
		"Intermediate type", "dispatch/ShipmentPartLink", "service@42c74b1:app/Shipment.java:9",
		">?</text>", `>0..*</text>`, `>0..1</text>`, `>1..*</text>`, `>1</text>`,
		"part_id → id</text>\n<text", ">part_code → code</text>",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, unwanted := range []string{"<script>alert(81)</script>", "<img src=x onerror=alert(82)>"} {
		if strings.Contains(html, unwanted) {
			t.Errorf("authored text became markup: %q", unwanted)
		}
	}
	input, err := model.Load(mp)
	if err != nil {
		t.Fatal(err)
	}
	s := input.Systems["workshop"]
	view := s.DomainViews["fulfillment"]
	domain, _, foreign := diagramDOT("workshop", s, diagramSpec{name: "fulfillment", kind: domainView, curated: &view})
	if foreign || strings.Contains(domain, `"dispatch/ShipmentPartLink" [`) {
		t.Errorf("curated view added or marked nodes beyond its selection:\n%s", domain)
	}
	module, _, _ := diagramDOT("workshop", s, diagramSpec{name: "dispatch", kind: domainView})
	database, _, _ := diagramDOT("workshop", s, diagramSpec{name: "dispatch", kind: databaseView})
	for _, check := range []struct{ dot, endpoints, cardinalities string }{
		{domain, `"inventory/Part" -> "dispatch/Shipment"`, `dir=both, arrowtail=teeodot, arrowhead=crowodot, taillabel="", headlabel=""`},
		{module, `"inventory/Part" -> "dispatch/Shipment"`, `dir=both, arrowtail=teeodot, arrowhead=crowodot, taillabel="0..1", headlabel="0..*"`},
		{domain, `"dispatch/Shipment" -> "inventory/Part"`, `dir=both, arrowtail=crowtee, arrowhead=none, taillabel="", headlabel="?"`},
		{domain, `"dispatch/Shipment" -> "inventory/Part"`, `dir=both, arrowtail=teetee, arrowhead=teetee, taillabel="", headlabel=""`},
		{database, `"db/shipping.shipments" -> "db/warehouse.parts"`, `dir=both, arrowtail=crowodot, arrowhead=teetee, taillabel="0..*", headlabel="1"`},
	} {
		matched := false
		for line := range strings.SplitSeq(check.dot, "\n") {
			matched = matched || strings.HasPrefix(line, check.endpoints+" [") && strings.Contains(line, check.cardinalities)
		}
		if !matched {
			t.Errorf("missing endpoint markers for %s (%s)", check.endpoints, check.cardinalities)
		}
	}
}

func TestDiagramLayoutDirections(t *testing.T) {
	input, err := model.Load("../model/testdata/model.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s := input.Systems["workshop"]
	view := s.DomainViews["fulfillment"]
	for _, check := range []struct {
		name string
		spec diagramSpec
		want string
	}{
		{"curated domain", diagramSpec{name: "fulfillment", kind: domainView, curated: &view}, "TB"},
		{"module domain", diagramSpec{name: "dispatch", kind: domainView}, "LR"},
		{"module ERD", diagramSpec{name: "dispatch", kind: databaseView}, "LR"},
	} {
		t.Run(check.name, func(t *testing.T) {
			dot, _, _ := diagramDOT("workshop", s, check.spec)
			header, _, _ := strings.Cut(dot, "\n")
			if !strings.Contains(header, "rankdir="+check.want+",") {
				t.Errorf("DOT graph header = %q, want rankdir=%s", header, check.want)
			}
		})
	}
}

func TestModuleOverviewGraph(t *testing.T) {
	input, err := model.Load("../model/testdata/model.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s := input.Systems["workshop"]
	links := crossModuleLinks(s)
	counts := moduleCounts(links)
	dot := moduleGraphDOT("workshop", s, links, counts)
	header, _, _ := strings.Cut(dot, "\n")
	if !strings.Contains(header, "rankdir=LR,") {
		t.Errorf("DOT graph header = %q, want rankdir=LR", header)
	}
	// Every module is a plain node named after the module, even one without
	// cross-module links; the node deep link opens its dependency modal.
	for _, module := range keys(s.Modules) {
		if !strings.Contains(dot, dotText(module)+" [") {
			t.Errorf("module %q missing as overview node", module)
		}
		if !strings.Contains(dot, dotText(module)+" [id=") || strings.Contains(dot, dotText(module)+fmt.Sprintf(" [id=[^,]*, label=%s", dotText(module))) {
			t.Errorf("module %q node label must be the module name only:\n%s", module, dot)
		}
		if !strings.Contains(dot, "#"+id("workshop", "module-deps", module)) {
			t.Errorf("module %q node does not link its dependency modal", module)
		}
	}
	// Edges are plain arrows carrying only the link count as a label, no click targets.
	labeled := 0
	for line := range strings.SplitSeq(dot, "\n") {
		if !strings.Contains(line, "->") {
			continue
		}
		if strings.Contains(line, "URL=") {
			t.Errorf("overview edge is still clickable: %s", line)
		}
		if strings.Contains(line, "label=") {
			labeled++
		}
	}
	if labeled == 0 {
		t.Errorf("no overview edge carries a link count:\n%s", dot)
	}
	// The arrow points from the referencing module to the owner module and
	// its label is the number of links between the pair.
	pairCount := 0
	for _, l := range links {
		if l.from == "dispatch" && l.to == "inventory" {
			pairCount++
		}
	}
	if !strings.Contains(dot, dotText(fmt.Sprintf("%d", pairCount))) {
		t.Errorf("dispatch → inventory edge missing its link count %d:\n%s", pairCount, dot)
	}
	if !strings.Contains(dot, dotText("dispatch")+" -> "+dotText("inventory")) {
		t.Errorf("overview edge direction wrong:\n%s", dot)
	}
	// The dependency modal of dispatch groups the dispatch → inventory links.
	deps := moduleDepsList("workshop", keys(s.Modules), links)
	var dispatch, inventory moduleDeps
	for _, d := range deps {
		switch d.Module {
		case "dispatch":
			dispatch = d
		case "inventory":
			inventory = d
		}
	}
	if dispatch.ID == "" || inventory.ID == "" {
		t.Fatalf("missing module deps: %+v", deps)
	}
	if dispatch.Out != counts["dispatch"][0] || dispatch.In != counts["dispatch"][1] {
		t.Errorf("dispatch counters wrong: %+v", dispatch)
	}
	if inventory.In != counts["inventory"][1] || inventory.Out != counts["inventory"][0] {
		t.Errorf("inventory counters wrong: %+v", inventory)
	}
	var outRows, inRows []string
	for _, g := range dispatch.Groups {
		if g.Name != "Outgoing dependencies" {
			t.Errorf("unexpected dispatch group %q", g.Name)
		}
		for _, n := range g.Neighbors {
			if n.Module != "inventory" {
				continue
			}
			for _, r := range n.Rows {
				outRows = append(outRows, r.Name+" "+r.Value+" "+r.Detail)
			}
		}
	}
	for _, g := range inventory.Groups {
		if g.Name != "Incoming dependencies" {
			t.Errorf("unexpected inventory group %q", g.Name)
		}
		for _, n := range g.Neighbors {
			if n.Module != "dispatch" {
				continue
			}
			for _, r := range n.Rows {
				inRows = append(inRows, r.Name+" "+r.Value+" "+r.Detail)
			}
		}
	}
	joined := strings.Join(outRows, "\n")
	for _, want := range []string{"belongs_to", "semantic_reference", "physical_fk", "application_access", "part_id → id", "dispatch/Shipment.partId → inventory/Part"} {
		if !strings.Contains(joined, want) {
			t.Errorf("dispatch outgoing rows missing %q:\n%s", want, joined)
		}
	}
	if strings.Join(inRows, "\n") != joined {
		t.Errorf("inventory incoming rows differ from dispatch outgoing:\n%s\nvs\n%s", inRows, outRows)
	}
}

func TestTableCoverageIndependentOfMapping(t *testing.T) {
	dir := t.TempDir()
	dot := filepath.Join(dir, "dot")
	if err := os.WriteFile(dot, []byte("#!/bin/sh\nprintf '<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	input, err := model.Load("../model/testdata/model.yaml")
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
	for _, c := range result.Systems[0].Modals {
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
	if got := coverage(mapped); !strings.Contains(got, "Schema only") || strings.Contains(got, "No declared type mapping") {
		t.Errorf("mapped table coverage: %q", got)
	}
	if got := coverage(runtime); !strings.Contains(got, "No declared type mapping") || strings.Contains(got, "Schema only") {
		t.Errorf("runtime table coverage: %q", got)
	}
	var accesses []string
	for _, section := range runtime.Sections {
		if section.Name == "Confirmed operations" {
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
	for _, c := range result.Systems[0].Modals {
		if c.Ref == "db/shipping.shipments" && strings.Contains(coverage(c), "Schema only") {
			t.Error("column access incorrectly classified as schema-only")
		}
	}
}

func TestInlineTitlesAreRendered(t *testing.T) {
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
	titles := strings.NewReplacer(
		"title: Workshop", "title: System title",
		"      inventory:\n", "      inventory:\n        title: Module title\n",
		"          PartId:\n", "          PartId:\n            title: Referenced title\n",
		"          Part:\n", "          Part:\n            title: Type title\n",
		"type: UUID, description: The part identifier.", "type: UUID, type_ref: inventory/PartId, title: Field override",
		"      db:\n", "      db:\n        title: Store title\n",
		"          shipping.shipments:\n", "          shipping.shipments:\n            title: Table title\n",
		"description: The selected part.", "title: Column title",
		"              shipment_part_fk:\n", "              shipment_part_fk:\n                title: FK title\n",
		"      shipment_part:\n", "      shipment_part:\n        title: Semantic title\n",
		"      shipment_part_lookup:\n", "      shipment_part_lookup:\n        title: Lookup title\n",
		"      dispatch_shipment:\n", "      dispatch_shipment:\n        title: Operation title\n",
	).Replace(string(facts))
	mp := filepath.Join(dir, "model.yaml")
	if err := os.WriteFile(mp, []byte(titles), 0600); err != nil {
		t.Fatal(err)
	}
	input, err := model.Load(mp)
	if err != nil {
		t.Fatal(err)
	}
	result, err := build(input)
	if err != nil {
		t.Fatal(err)
	}
	sys := result.Systems[0]
	if sys.Title != "System title" || sys.Modules[1].ID != "inventory" {
		t.Fatalf("system/module titles missing: %+v", sys.Modules)
	}
	var part, store, table, operation card
	for _, c := range sys.Modals {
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
		t.Fatal("modal title missing")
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
	partType := input.Systems["workshop"].Types["inventory/Part"]
	field := partType.Fields["id"]
	field.Title = ""
	partType.Fields["id"] = field
	result, err = build(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range result.Systems[0].Modals {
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
	for _, c := range sys.Modals {
		if find(c, "Lookup title") {
			foundLookup = true
		}
	}
	if !foundLookup {
		t.Error("missing lookup title")
	}
}

func TestReportOverviewNavigation(t *testing.T) {
	runReportScript(t, `
for (const system of systems) {
  assert.equal(activeTab(system), 'view/' + system.dataset.system + '/named');
}
systems[1].tabs[0].fire('keydown', { key: 'ArrowRight', preventDefault() {} });
assert.equal(location.hash, '#overview/b');
hashchange();
assert.equal(activeTab(systems[0]), 'view/a/named');
assert.equal(activeTab(systems[1]), 'overview');
location.hash = '#overview';
hashchange();
assert.deepEqual(systems.map(activeTab), ['overview', 'overview']);
location.hash = '#view/b/named';
hashchange();
assert.deepEqual(systems.map(activeTab), ['overview', 'view/b/named']);
location.hash = '';
hashchange();
assert.deepEqual(systems.map(activeTab), ['view/a/named', 'view/b/named']);
`)
}

func TestReportEdgeNavigation(t *testing.T) {
	runReportScript(t, `
for (const { path, label, title } of edges) {
  assert.equal(path.getAttribute('tabindex'), '-1');
  assert.equal(label.getAttribute('tabindex'), '0');
  assert.equal(label.getAttribute('aria-label'), title);
  for (const link of [path, label]) {
    follow(link);
    assert.equal(backdrop.hidden, false);
    assert.equal(document.activeElement, close);
    close.click();
    assert.equal(document.activeElement, label);
  }
}
assert.equal(node.getAttribute('tabindex'), '0');
follow(node);
close.click();
assert.equal(document.activeElement, node);
follow(node);
follow(element({}, { href: '#mapping' }));
assert.equal(activeTab(systems[1]), 'domain');
assert.equal(backdrop.hidden, false);
close.click();
assert.equal(location.hash, '#module/b/domain');
`)
}

func runReportScript(t *testing.T, assertions string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is required for the report JavaScript regression")
	}
	tpl, err := template.ParseFS(assets, "page.html")
	if err != nil {
		t.Fatal(err)
	}
	var html bytes.Buffer
	systems := []system{
		{ID: "a", DefaultTab: "view/a/named", DomainViews: []domainTab{{Anchor: "view/a/named"}}},
		{ID: "b", DefaultTab: "view/b/named", DomainViews: []domainTab{{Anchor: "view/b/named"}}, Modules: []moduleTab{{ID: "domain"}}},
	}
	if err := tpl.Execute(&html, page{Systems: systems}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "-e", reportScriptHarness+assertions)
	cmd.Stdin = &html
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("report JavaScript: %v\n%s", err, output)
	}
}

const reportScriptHarness = `
const assert = require('node:assert/strict');
const html = require('node:fs').readFileSync(0, 'utf8');
const vm = require('node:vm');

function element(dataset = {}, attributes = {}) {
  const handlers = {};
  return {
    dataset,
    isConnected: true,
    addEventListener(type, handler) { handlers[type] = handler; },
    fire(type, event) { handlers[type](event); },
    click() { this.fire('click', { target: this }); },
    focus() { document.activeElement = this; },
    closest() { return null; },
    querySelectorAll() { return []; },
    getAttribute(name) { return attributes[name] ?? null; },
    hasAttribute(name) { return Object.hasOwn(attributes, name); },
    setAttribute(name, value) { attributes[name] = value; },
    replaceChildren() {},
  };
}
const systems = Array.from(html.matchAll(/<section class="system" data-system="([^"]+)" data-default-tab="([^"]+)">([\s\S]*?)<\/section>/g),
  ([, system, defaultTab, body]) => {
    const root = element({ system, defaultTab });
    root.tabs = Array.from(body.matchAll(/<button[^>]*role="tab"[^>]*>/g), ([tag]) =>
      element({ tab: tag.match(/data-tab="([^"]+)"/)[1], context: tag.match(/data-context="([^"]+)"/)?.[1] }));
    root.panels = Array.from(body.matchAll(/data-panel="([^"]+)"/g), ([, panel]) => element({ panel }));
    root.querySelectorAll = selector => selector === '[role=tab]' ? root.tabs : root.panels;
    return root;
  });
const close = element();
const backdrop = element();
backdrop.hidden = true;
backdrop.querySelector = selector => selector === '[data-close]' ? close : element();
const location = { hash: '' };
const document = element();
document.querySelector = () => backdrop;
const cards = [
  ...['bundle', 'profile', 'node'].map(modal => element({ modal, system: 'b' })),
  element({ modal: 'mapping', system: 'b', module: 'domain' }),
];
for (const card of cards) card.content = { cloneNode() {} };

const svg = element();
const node = element({}, { 'xlink:href': '#view/b/named/node' });
node.closest = selector => selector === 'svg' ? svg : null;
const edges = ['bundle', 'profile'].map(target => {
  const title = 'Open relationship: pins · Run → ' + target;
  const href = '#view/b/named/' + target;
  const path = element({}, { 'xlink:href': href, 'xlink:title': title });
  const label = element({}, { 'xlink:href': href, 'xlink:title': 'pins' });
  path.querySelector = selector => selector === 'path' ? {} : null;
  label.querySelector = selector => selector === 'text' ? {} : null;
  const group = element();
  group.querySelectorAll = () => [path, label];
  group.querySelector = selector => selector === 'title' ? { textContent: 'Run->' + target } : null;
  for (const link of [path, label]) {
    link.closest = selector => ({ 'g.edge': group, svg })[selector] ?? null;
  }
  return { path, label, title, group };
});
const diagram = systems[1].panels.find(panel => panel.dataset.panel === 'view/b/named');
diagram.querySelectorAll = selector => {
  if (selector === 'svg a') return [node, ...edges.flatMap(({ path, label }) => [path, label])];
  if (selector === 'svg g.edge') return edges.map(({ group }) => group);
  return [];
};
document.querySelectorAll = selector => {
  if (selector === '.system') return systems;
  if (selector === 'template[data-modal]') return cards;
  return [];
};
function follow(link) {
  document.fire('click', { button: 0, target: { closest: () => link }, preventDefault() {} });
  hashchange();
}
let hashchange;
function activeTab(system) {
  return system.tabs.find(tab => tab.getAttribute('aria-selected') === 'true').dataset.tab;
}
vm.runInNewContext(html.match(/<script>([\s\S]*?)<\/script>/)[1], {
  document, location,
  history: { replaceState(_state, _unused, hash) { location.hash = hash; } },
  window: { addEventListener(_type, handler) { hashchange = handler; } },
});
`

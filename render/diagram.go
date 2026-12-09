package render

import (
	"bytes"
	"cmp"
	"fmt"
	"html/template"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/d1ys3nk0/helicopter/model"
)

const (
	domainView   = "domain"
	databaseView = "database"
)

type diagramSpec struct {
	name, kind string
	curated    *model.DomainView
}

func (d diagramSpec) context(sid string) string {
	if d.curated != nil {
		return "view/" + sid + "/" + d.name
	}
	return "module/" + sid + "/" + d.name
}

func diagram(sid string, s *model.System, spec diagramSpec) (graph, error) {
	out := graph{Module: spec.name, View: spec.kind}
	dot, hasNodes, hasForeign := diagramDOT(sid, s, spec)
	out.HasForeign = hasForeign
	if !hasNodes {
		return out, nil
	}
	svg, err := runDot(sid, spec.name, spec.kind, dot)
	if err != nil {
		return out, err
	}
	out.SVG = svg
	return out, nil
}

func runDot(sid, module, view, dot string) (template.HTML, error) {
	cmd := exec.Command("dot", "-Tsvg")
	cmd.Stdin = strings.NewReader(dot)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	svg, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("dot for %s / %s / %s: %w: %s", sid, module, view, err, strings.TrimSpace(stderr.String()))
	}
	start := bytes.Index(svg, []byte("<svg"))
	if start < 0 {
		return "", fmt.Errorf("dot for %s / %s / %s: output has no SVG", sid, module, view)
	}
	return template.HTML(svg[start:]), nil
}

// moduleLink is one cross-module fact collected for the module overview graph.
type moduleLink struct {
	category string // domain, semantic_reference, physical_fk, application
	kind     string // exact YAML kind for display
	from, to string // owning modules
	text     string // concrete source → target pair
	detail   string // cardinality, operation, prose, evidence
}

var categoryOrder = []string{"domain", "semantic_reference", "physical_fk", "application"}

var categoryStyle = map[string][2]string{
	"domain":             {"#2e7d32", "solid"},
	"semantic_reference": {"#1565c0", "dashed"},
	"physical_fk":        {"#6d4c41", "solid"},
	"application":        {"#6a1b9a", "dotted"},
}

var categoryLabel = map[string]string{
	"domain":             "domain",
	"semantic_reference": "semantic",
	"physical_fk":        "FK",
	"application":        "application",
}

func linkCategory(e model.Edge) string {
	switch {
	case e.Kind == "physical_fk":
		return "physical_fk"
	case strings.HasPrefix(e.ID, "domain_relation/"):
		return "domain"
	case e.Kind == "application_lookup":
		return "application"
	default:
		return "semantic_reference"
	}
}

// moduleDeps is the dependency card of one module: its outgoing and incoming
// cross-module links grouped by neighbour module.
type moduleDeps struct {
	ID, Module string
	Out, In    int
	Neighbors  int
	Groups     []depGroup
}

// depGroup collects the neighbours of one direction with their link rows.
type depGroup struct {
	Name      string
	Neighbors []depNeighbor
}

// depNeighbor lists every link from or to one neighbouring module.
type depNeighbor struct {
	Module  string
	Summary string
	Rows    []row
}

// moduleCounts counts the outgoing and incoming cross-module links per module.
func moduleCounts(links []moduleLink) map[string][2]int {
	counts := map[string][2]int{}
	for _, l := range links {
		out := counts[l.from]
		out[0]++
		counts[l.from] = out
		in := counts[l.to]
		in[1]++
		counts[l.to] = in
	}
	return counts
}

// moduleGraph renders every module as one node; edges show which module
// depends on which and carry the number of links between the pair. Details
// live in the per-module dependency modal.
func moduleGraph(sid string, s *model.System) (graph, []moduleDeps, error) {
	out := graph{View: "modules"}
	links := crossModuleLinks(s)
	counts := moduleCounts(links)
	dot := moduleGraphDOT(sid, s, links, counts)
	svg, err := runDot(sid, "modules", "modules", dot)
	if err != nil {
		return out, nil, err
	}
	out.SVG = svg
	return out, moduleDepsList(sid, keys(s.Modules), links), nil
}

func moduleGraphDOT(sid string, s *model.System, links []moduleLink, counts map[string][2]int) string {
	groups := map[[2]string][]moduleLink{}
	for _, l := range links {
		key := [2]string{l.from, l.to}
		groups[key] = append(groups[key], l)
	}
	var b strings.Builder
	graphID := id(sid, "modules")
	fmt.Fprintf(&b, "digraph G { graph [id=%q, rankdir=LR, bgcolor=transparent, nodesep=0.5, ranksep=1.2];\n", graphID)
	b.WriteString("node [shape=box, style=filled, fillcolor=\"#f0f7fa\", color=\"#7895a5\", fontcolor=\"#203c4d\", fontname=\"Helvetica\", fontsize=11, margin=\"0.22,0.16\"];\n")
	b.WriteString("edge [color=\"#476a81\", arrowsize=0.7];\n")
	for _, module := range keys(s.Modules) {
		fmt.Fprintf(&b, "%s [id=%q, label=%s, URL=%q, tooltip=%s];\n",
			dotText(module), id(graphID, "module", module), dotText(module), "#"+id(sid, "module-deps", module),
			dotText("Open dependencies of module "+module))
	}
	for _, from := range keys(s.Modules) {
		for _, to := range keys(s.Modules) {
			if from == to {
				continue
			}
			items := groups[[2]string{from, to}]
			if len(items) == 0 {
				continue
			}
			color, attributes := edgeStyle(items)
			fmt.Fprintf(&b, "%s -> %s [id=%q, label=%s, fontname=Helvetica, fontsize=9, fontcolor=\"#203c4d\", labeldistance=1.6, color=%q, style=%s];\n",
				dotText(from), dotText(to), id(sid, "module-edge", from, to),
				dotText(fmt.Sprintf("%d", len(items))), color, attributes)
		}
	}
	b.WriteString("}\n")
	return b.String()
}

// edgeStyle picks the arrow colour and style from the dominant link category.
func edgeStyle(items []moduleLink) (string, string) {
	counts := map[string]int{}
	for _, l := range items {
		counts[l.category]++
	}
	style := categoryStyle[dominantCategory(items)]
	color, kind := style[0], style[1]
	if len(counts) > 1 {
		color, kind = "#476a81", "solid"
	}
	if len(counts) == 1 && dominantCategory(items) == "physical_fk" {
		kind += ",penwidth=2"
	}
	return color, kind
}

// sortModuleLinks orders links by category precedence, then by kind and text.
func sortModuleLinks(items []moduleLink) {
	slices.SortStableFunc(items, func(a, b moduleLink) int {
		if ci, cj := categoryIndex(a.category), categoryIndex(b.category); ci != cj {
			return ci - cj
		}
		return cmp.Compare(a.kind+a.text, b.kind+b.text)
	})
}

func dominantCategory(items []moduleLink) string {
	sortModuleLinks(items)
	return items[0].category
}

// moduleDepsList groups the cross-module links of every module by neighbour.
func moduleDepsList(sid string, modules []string, links []moduleLink) []moduleDeps {
	var out []moduleDeps
	for _, module := range modules {
		d := moduleDeps{ID: id(sid, "module-deps", module), Module: module}
		neighborSet := map[string]bool{}
		for _, group := range []struct {
			name string
			dir  func(l moduleLink) (string, bool)
		}{
			{"Outgoing dependencies", func(l moduleLink) (string, bool) { return l.to, l.from == module }},
			{"Incoming dependencies", func(l moduleLink) (string, bool) { return l.from, l.to == module }},
		} {
			var g depGroup
			byNeighbor := map[string][]moduleLink{}
			for _, l := range links {
				neighbor, ok := group.dir(l)
				if !ok {
					continue
				}
				byNeighbor[neighbor] = append(byNeighbor[neighbor], l)
				neighborSet[neighbor] = true
				if group.name == "Outgoing dependencies" {
					d.Out++
				} else {
					d.In++
				}
			}
			for _, neighbor := range keys(byNeighbor) {
				items := byNeighbor[neighbor]
				sortModuleLinks(items)
				var rows []row
				for _, l := range items {
					rows = append(rows, row{l.kind, l.text, l.detail})
				}
				g.Neighbors = append(g.Neighbors, depNeighbor{Module: neighbor, Summary: categorySummary(items), Rows: rows})
			}
			if len(g.Neighbors) > 0 {
				g.Name = group.name
				d.Groups = append(d.Groups, g)
			}
		}
		d.Neighbors = len(neighborSet)
		out = append(out, d)
	}
	return out
}

// categorySummary renders per-category link counts for one neighbour.
func categorySummary(items []moduleLink) string {
	counts := map[string]int{}
	for _, l := range items {
		counts[l.category]++
	}
	var summary []string
	for _, category := range categoryOrder {
		if counts[category] > 0 {
			summary = append(summary, fmt.Sprintf("%s: %d", categoryLabel[category], counts[category]))
		}
	}
	return strings.Join(summary, " · ")
}

func crossModuleLinks(s *model.System) []moduleLink {
	var links []moduleLink
	for _, e := range s.Edges {
		from, to := owner(s, e.From), owner(s, e.To)
		if from == "" || to == "" || from == to {
			continue
		}
		links = append(links, moduleLink{
			category: linkCategory(e),
			kind:     e.Kind,
			from:     from,
			to:       to,
			text:     edgePairText(s, e),
			detail:   linkDetail(s, e) + " · " + ev(e.Evidence, s),
		})
	}
	for _, name := range keys(s.Operations) {
		op := s.Operations[name]
		from := op.Module
		if _, exists := s.Modules[from]; !exists {
			continue
		}
		for _, ac := range op.Accesses {
			to := owner(s, ac.Target)
			if to == "" || to == from {
				continue
			}
			target := shortRef(ac.Target.Ref())
			if ac.Target.Column != "" {
				target += "." + ac.Target.Column
			}
			links = append(links, moduleLink{
				category: "application",
				kind:     "application_access",
				from:     from,
				to:       to,
				text:     fmt.Sprintf("%s (%s) → %s", name, ac.Mode, target),
				detail:   "confirmed application access · " + ev(ac.Evidence, s),
			})
		}
	}
	return links
}

// edgePairText renders the concrete objects and fields named by one edge.
func edgePairText(s *model.System, e model.Edge) string {
	if e.Kind == "physical_fk" {
		return columnsPairText(shortRef(e.From.Table), e.SourceColumns, shortRef(e.To.Table), e.TargetColumns)
	}
	return endpointText(s, e.From) + " → " + endpointText(s, e.To)
}

func endpointText(s *model.System, e model.Endpoint) string {
	v := shortRef(e.Ref())
	if e.Field != "" {
		v += "." + e.Field
	}
	if e.Column != "" {
		v += "." + e.Column
	}
	return v
}

func columnsPairText(from string, source []string, to string, target []string) string {
	if len(source) == 1 {
		return from + "." + source[0] + " → " + to + "." + target[0]
	}
	return from + "(" + strings.Join(source, ", ") + ") → " + to + "(" + strings.Join(target, ", ") + ")"
}

// shortRef drops the store prefix from table refs; type refs keep module/Name.
func shortRef(ref string) string {
	if _, short, ok := strings.Cut(ref, "/"); ok && strings.Contains(ref, ".") {
		return short
	}
	return ref
}

func categoryIndex(category string) int {
	return slices.Index(categoryOrder, category)
}

// diagramDOT renders a module diagram or a curated domain view. Only module
// diagrams mark foreign nodes and edges for the page's visibility toggle.
func diagramDOT(sid string, s *model.System, spec diagramSpec) (string, bool, bool) {
	var b strings.Builder
	hasForeign := false
	module, view := spec.name, spec.kind
	graphID := id(sid, module, view)
	rankdir := "LR"
	if spec.curated != nil {
		graphID = id(sid, "domain-view", spec.name)
		rankdir = "TB"
	}
	fmt.Fprintf(&b, "digraph G { graph [id=%q, rankdir=%s, bgcolor=transparent, nodesep=0.28, ranksep=0.75];\n", graphID, rankdir)
	b.WriteString("node [shape=box, style=filled, fillcolor=\"#f0f7fa\", color=\"#7895a5\", fontcolor=\"#203c4d\", fontname=\"Helvetica\", fontsize=10, margin=\"0.18,0.12\"];\n")
	b.WriteString("edge [fontname=\"Helvetica\", fontsize=9, labeldistance=1.7, color=\"#476a81\", fontcolor=\"#203c4d\", arrowsize=0.65];\n")
	nodes := make(map[string]bool)
	selectedRelations := make(map[string]bool)
	switch {
	case spec.curated != nil:
		for ref := range spec.curated.Nodes {
			nodes[ref] = true
		}
		for _, name := range spec.curated.Relations {
			selectedRelations[name] = true
		}
	case view == domainView:
		for name, typ := range s.Modules[module].Types {
			if typ.AggregateRoot != nil || typ.Kind == "entity" || typ.Kind == "link_record" {
				nodes[module+"/"+name] = true
			}
		}
	default:
		for ref, table := range s.Tables {
			if table.Owner == module {
				nodes[ref] = true
			}
		}
	}
	for _, e := range s.Edges {
		physical := e.Kind == "physical_fk"
		domain := strings.HasPrefix(e.ID, "domain_relation/")
		if view == databaseView && !physical || view == domainView && !domain {
			continue
		}
		fromOwner, toOwner := owner(s, e.From), owner(s, e.To)
		viaOwner, _, _ := strings.Cut(e.Via, "/")
		switch {
		case spec.curated != nil:
			if !selectedRelations[e.Name] {
				continue
			}
		case fromOwner != module && toOwner != module && viaOwner != module:
			continue
		}
		if spec.curated == nil {
			nodes[e.From.Ref()], nodes[e.To.Ref()] = true, true
			if e.Via != "" && viaOwner == module {
				nodes[e.Via] = true
			}
		}
		attributes := ""
		if spec.curated == nil && (fromOwner != module || toOwner != module) {
			attributes += `, class="foreign_edge"`
			hasForeign = true
		}
		writeDiagramEdge(&b, sid, spec.context(sid), graphID, e, attributes, spec.curated != nil)
	}
	for _, ref := range keys(nodes) {
		var kind, label, nodeOwner string
		if view == databaseView {
			kind = "table"
			table := s.Tables[ref]
			label, nodeOwner = tableLabel(ref), table.Owner
		} else {
			kind = "type"
			label, nodeOwner = domainLabel(s, ref)
		}
		attributes := ""
		if spec.curated != nil {
			label = spec.curated.Nodes[ref]
		} else if nodeOwner != module {
			label = "[" + nodeOwner + "] " + label
			attributes = `, style="filled,dashed", fillcolor="#f5f6f7", class="foreign_node"`
			hasForeign = true
		}
		fmt.Fprintf(&b, "%s [id=%q, label=%s, URL=%q, tooltip=%s%s];\n", dotText(ref), id(graphID, ref),
			dotText(label), "#"+id(sid, kind, ref), dotText("Open "+ref), attributes)
	}
	b.WriteString("}\n")
	return b.String(), len(nodes) > 0, hasForeign
}

func writeDiagramEdge(b *strings.Builder, sid, context, graphID string, e model.Edge, attributes string, hideKnownCounts bool) {
	label, tooltip := domainEdgeLabel(e), e.Kind+" · "+e.Name
	if e.Kind == "physical_fk" {
		label = strings.Join(foreignKeyPairs(e), "\n")
	} else {
		e = displayEdge(e)
		tooltip = "Open relationship: " + label + " · " + endpoint(e.From) + " → " + endpoint(e.To)
		attributes += fmt.Sprintf(", URL=%q", "#"+context+"/"+edgeCardID(sid, e))
		if e.Via != "" {
			_, short, _ := strings.Cut(e.Via, "/")
			label += "\nvia " + typeName(short)
		}
	}
	tailLabel, headLabel := e.SourceCardinality, e.TargetCardinality
	tailMarker, headMarker := cardinalityMarker(tailLabel), cardinalityMarker(headLabel)
	if hideKnownCounts && tailMarker != "none" {
		tailLabel = ""
	}
	if hideKnownCounts && headMarker != "none" {
		headLabel = ""
	}
	fmt.Fprintf(b, "%s -> %s [id=%q, label=%s, dir=both, arrowtail=%s, arrowhead=%s, taillabel=%q, headlabel=%q, tooltip=%s%s];\n",
		dotText(e.From.Ref()), dotText(e.To.Ref()), id(graphID, e.ID), dotText(label),
		tailMarker, headMarker, tailLabel, headLabel, dotText(tooltip), attributes)
}

func foreignKeyPairs(e model.Edge) []string {
	pairs := make([]string, len(e.SourceColumns))
	for i, column := range e.SourceColumns {
		pairs[i] = column + " → " + e.TargetColumns[i]
	}
	return pairs
}

// Graphviz draws the first component closest to the endpoint.
func cardinalityMarker(count string) string {
	switch count {
	case "1":
		return "teetee"
	case "0..1":
		return "teeodot"
	case "0..*":
		return "crowodot"
	case "1..*":
		return "crowtee"
	default: // Unknown cardinality is displayed as a question mark.
		return "none"
	}
}

func domainEdgeLabel(e model.Edge) string {
	if strings.TrimSpace(e.Label) != "" {
		return e.Label
	}
	return strings.ReplaceAll(e.Kind, "_", " ")
}

func displayEdge(e model.Edge) model.Edge {
	if e.LabelDirection == "to_from" {
		e.From, e.To = e.To, e.From
		e.SourceCardinality, e.TargetCardinality = e.TargetCardinality, e.SourceCardinality
	}
	return e
}

func domainLabel(s *model.System, ref string) (string, string) {
	module, name, _ := strings.Cut(ref, "/")
	label := typeName(name)
	typ := s.Types[ref]
	if typ.AggregateRoot != nil {
		label += "\nAggregate root"
	} else if typ.Kind == "link_record" {
		label += "\nLink record"
	}
	return label, module
}

func typeName(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i+1:]
	}
	return name
}

// tableLabel is the schema-qualified table name; the ERD shows no columns.
func tableLabel(ref string) string {
	_, name, _ := strings.Cut(ref, "/")
	return name
}

func dotText(value string) string {
	return strconv.Quote(value)
}

func owner(s *model.System, endpoint model.Endpoint) string {
	if endpoint.Type != "" {
		module, _, _ := strings.Cut(endpoint.Type, "/")
		return module
	}
	if endpoint.Table != "" {
		return s.Tables[endpoint.Table].Owner
	}
	return ""
}

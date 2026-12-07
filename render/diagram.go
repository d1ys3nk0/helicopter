package render

import (
	"bytes"
	"fmt"
	"html/template"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/d1ys3nk0/helicopter/model"
)

const (
	domainView   = "domain"
	databaseView = "database"
)

// shownPairs limits how many concrete links an overview edge spells out.
const shownPairs = 3

func diagram(sid, module, view string, s *model.System) (graph, error) {
	out := graph{Module: module, View: view}
	dot, hasNodes := diagramDOT(sid, module, view, s)
	if !hasNodes {
		return out, nil
	}
	svg, err := runDot(sid, module, view, dot)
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
	detail   string // cardinality, operation, annotations, evidence
}

var categoryOrder = []string{"domain", "semantic_reference", "physical_fk", "application"}

var categoryStyle = map[string][2]string{
	"domain":             {"#2e7d32", "solid"},
	"semantic_reference": {"#1565c0", "dashed"},
	"physical_fk":        {"#6d4c41", "solid"},
	"application":        {"#6a1b9a", "dotted"},
}

var categoryLabel = map[string]string{
	"domain":             "доменные",
	"semantic_reference": "семантические",
	"physical_fk":        "FK",
	"application":        "обращения",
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

// moduleGraph renders every module as one node and groups all cross-module
// links between each pair of modules onto a single clickable edge.
func moduleGraph(sid string, s *model.System, a model.SystemAnnotations) (graph, []pairList, error) {
	out := graph{View: "modules"}
	dot, pairs := moduleGraphDOT(sid, s, a)
	svg, err := runDot(sid, "modules", "modules", dot)
	if err != nil {
		return out, nil, err
	}
	out.SVG = svg
	return out, pairs, nil
}

func moduleGraphDOT(sid string, s *model.System, a model.SystemAnnotations) (string, []pairList) {
	links := crossModuleLinks(s, a)
	groups := map[[2]string][]moduleLink{}
	for _, l := range links {
		key := [2]string{l.from, l.to}
		groups[key] = append(groups[key], l)
	}
	var b strings.Builder
	graphID := id(sid, "modules")
	fmt.Fprintf(&b, "digraph G { graph [id=%q, rankdir=LR, bgcolor=transparent, nodesep=0.5, ranksep=1.4];\n", graphID)
	b.WriteString("node [shape=box, style=filled, fillcolor=\"#f0f7fa\", color=\"#7895a5\", fontcolor=\"#203c4d\", fontname=\"Helvetica\", fontsize=11, margin=\"0.22,0.16\"];\n")
	b.WriteString("edge [fontname=\"Helvetica\", fontsize=9, labeldistance=1.6, color=\"#476a81\", fontcolor=\"#203c4d\", arrowsize=0.7];\n")
	for _, module := range keys(s.Modules) {
		label := module + fmt.Sprintf("\nтипов: %d · таблиц: %d", len(s.Modules[module].Types), ownedTables(s, module))
		fmt.Fprintf(&b, "%s [id=%q, label=%s, URL=%q, tooltip=%s];\n",
			dotText(module), id(graphID, "module", module), dotText(label), "#tab-"+module, dotText("Открыть вкладка модуля "+module))
	}
	var pairIDs []pairList
	for _, from := range keys(s.Modules) {
		for _, to := range keys(s.Modules) {
			if from == to {
				continue
			}
			key := [2]string{from, to}
			items := groups[key]
			if len(items) == 0 {
				continue
			}
			sort.SliceStable(items, func(i, j int) bool {
				if ci, cj := categoryIndex(items[i].category), categoryIndex(items[j].category); ci != cj {
					return ci < cj
				}
				return items[i].kind+items[i].text < items[j].kind+items[j].text
			})
			pairID := id(sid, "pair", from, to)
			pairIDs = append(pairIDs, pairList{ID: pairID, From: from, To: to, Rows: pairRows(items)})
			var label strings.Builder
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
			label.WriteString(strings.Join(summary, " · "))
			shown := min(shownPairs, len(items))
			for _, l := range items[:shown] {
				label.WriteString("\n" + l.text)
			}
			if rest := len(items) - shown; rest > 0 {
				label.WriteString(fmt.Sprintf("\n+%d других", rest))
			}
			style := categoryStyle[items[0].category]
			color, kind := style[0], style[1]
			if len(counts) > 1 {
				color, kind = "#476a81", "solid"
			}
			if len(counts) == 1 && items[0].category == "physical_fk" {
				kind += ",penwidth=2"
			}
			writeEdge(&b, from, to, pairID, label.String(), color, kind)
		}
	}
	b.WriteString("}\n")
	sort.SliceStable(pairIDs, func(i, j int) bool { return pairIDs[i].From+pairIDs[i].To < pairIDs[j].From+pairIDs[j].To })
	return b.String(), pairIDs
}

func writeEdge(b *strings.Builder, from, to, pairID, label, color, attributes string) {
	fmt.Fprintf(b, "%s -> %s [id=%q, label=%s, URL=%q, tooltip=%s, color=%q, style=%s];\n",
		dotText(from), dotText(to), id("edge", pairID), dotText(label), "#"+pairID,
		dotText("Полный список связей "+from+" → "+to), color, attributes)
}

func pairRows(items []moduleLink) []row {
	var rows []row
	for _, l := range items {
		rows = append(rows, row{l.kind, l.text, l.detail})
	}
	return rows
}

func crossModuleLinks(s *model.System, a model.SystemAnnotations) []moduleLink {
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
			detail:   linkDetail(s, a, e) + " · " + ev(e.Evidence, s),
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
				detail:   "подтверждённое обращение приложения · " + ev(ac.Evidence, s),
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

func ownedTables(s *model.System, module string) int {
	n := 0
	for _, table := range s.Tables {
		if table.Owner == module {
			n++
		}
	}
	return n
}

func diagramDOT(sid, module, view string, s *model.System) (string, bool) {
	var b strings.Builder
	graphID := id(sid, module, view)
	fmt.Fprintf(&b, "digraph G { graph [id=%q, rankdir=LR, bgcolor=transparent, nodesep=0.28, ranksep=0.75];\n", graphID)
	b.WriteString("node [shape=box, style=filled, fillcolor=\"#f0f7fa\", color=\"#7895a5\", fontcolor=\"#203c4d\", fontname=\"Helvetica\", fontsize=10, margin=\"0.18,0.12\"];\n")
	b.WriteString("edge [fontname=\"Helvetica\", fontsize=9, labeldistance=1.7, color=\"#476a81\", fontcolor=\"#203c4d\", arrowsize=0.65];\n")
	nodes := make(map[string]bool)
	if view == domainView {
		for name, typ := range s.Modules[module].Types {
			if typ.AggregateRoot != nil || typ.Kind == "entity" || typ.Kind == "link_record" {
				nodes[module+"/"+name] = true
			}
		}
	} else {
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
		viaOwner, _, _ := strings.Cut(e.Via, "/")
		if owner(s, e.From) != module && owner(s, e.To) != module && viaOwner != module {
			continue
		}
		from, to := e.From.Ref(), e.To.Ref()
		nodes[from], nodes[to] = true, true
		if e.Via != "" && viaOwner == module {
			nodes[e.Via] = true
		}
		label := strings.ReplaceAll(e.Kind, "_", " ")
		attributes := ""
		switch {
		case physical:
			var pairs []string
			for i, column := range e.SourceColumns {
				pairs = append(pairs, column+" → "+e.TargetColumns[i])
			}
			label = strings.Join(pairs, "\n")
		case e.Kind == "many_to_many" || e.Kind == "association":
			attributes = ", arrowhead=none"
		}
		if e.Via != "" {
			_, short, _ := strings.Cut(e.Via, "/")
			label += "\nvia " + typeName(short)
		}
		fmt.Fprintf(&b, "%s -> %s [id=%q, label=%s, taillabel=%q, headlabel=%q, tooltip=%s%s];\n",
			dotText(from), dotText(to), id(graphID, e.ID), dotText(label), e.SourceCardinality, e.TargetCardinality,
			dotText(e.Kind+" · "+e.Name), attributes)
	}
	for _, ref := range keys(nodes) {
		var kind, label, nodeOwner string
		if view == databaseView {
			kind = "table"
			table := s.Tables[ref]
			label, nodeOwner = tableLabel(ref, table), table.Owner
		} else {
			kind = "type"
			label, nodeOwner = domainLabel(s, ref)
		}
		attributes := ""
		if nodeOwner != module {
			label = "[" + nodeOwner + "] " + label
			attributes = `, style="filled,dashed", fillcolor="#f5f6f7"`
		}
		fmt.Fprintf(&b, "%s [id=%q, label=%s, URL=%q, tooltip=%s%s];\n", dotText(ref), id(graphID, ref),
			dotText(label), "#"+id(sid, kind, ref), dotText("Open "+ref), attributes)
	}
	b.WriteString("}\n")
	return b.String(), len(nodes) > 0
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

func tableLabel(ref string, table model.Table) string {
	_, name, _ := strings.Cut(ref, "/")
	var b strings.Builder
	b.WriteString(name)
	for _, column := range keys(table.Columns) {
		var marks []string
		if table.PrimaryKey != nil && slices.Contains(table.PrimaryKey.Columns, column) {
			marks = append(marks, "PK")
		}
		for _, fk := range table.ForeignKeys {
			if slices.Contains(fk.Columns, column) {
				marks = append(marks, "FK")
				break
			}
		}
		for _, key := range table.UniqueKeys {
			if slices.Contains(key.Columns, column) {
				marks = append(marks, "UQ")
				break
			}
		}
		b.WriteString("\n" + column)
		if len(marks) > 0 {
			b.WriteString(" [" + strings.Join(marks, ", ") + "]")
		}
	}
	return b.String()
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

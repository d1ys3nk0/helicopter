package render

import (
	"bytes"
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

func diagram(sid, module, view string, s *model.System) (graph, error) {
	out := graph{Module: module, View: view}
	dot, hasNodes := diagramDOT(sid, module, view, s)
	if !hasNodes {
		return out, nil
	}
	cmd := exec.Command("dot", "-Tsvg")
	cmd.Stdin = strings.NewReader(dot)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	svg, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("dot for %s / %s / %s: %w: %s", sid, module, view, err, strings.TrimSpace(stderr.String()))
	}
	start := bytes.Index(svg, []byte("<svg"))
	if start < 0 {
		return out, fmt.Errorf("dot for %s / %s / %s: output has no SVG", sid, module, view)
	}
	out.SVG = template.HTML(svg[start:])
	return out, nil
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
	return s.Tables[endpoint.Table].Owner
}

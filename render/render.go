// Package render builds a self-contained model review from validated inputs.
package render

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/d1ys3nk0/helicopter/model"
)

//go:embed page.html
var assets embed.FS

type row struct{ Name, Value, Detail string }
type card struct {
	ID, Ref, Module, Kind, Title, Description, Evidence string
	Rows                                                []row
	Sections                                            []section
}
type section struct {
	Name string
	Rows []row
}
type graph struct {
	Name string
	Key  string
	SVG  template.HTML
}
type module struct{ ID, Title, Description, Anchor string }
type system struct {
	ID, Title, Description, Panel string
	Modules                       []module
	Cards                         []card
	Graphs                        []graph
}
type page struct{ Systems []system }

func keys[T any](m map[string]T) []string {
	k := make([]string, 0, len(m))
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}
func id(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return fmt.Sprintf("n%x", h[:12])
}
func ev(e model.Evidence, s *model.System) string {
	if e.Source == "" {
		return ""
	}
	v := e.Source + "@" + s.Sources[e.Source].Revision + ":" + e.Path
	if e.Line > 0 {
		v += fmt.Sprintf(":%d", e.Line)
		if e.EndLine > 0 {
			v += fmt.Sprintf("-%d", e.EndLine)
		}
	}
	if e.Symbol != "" {
		v += " (" + e.Symbol + ")"
	}
	return v
}
func evp(e *model.Evidence, s *model.System) string {
	if e == nil {
		return ""
	}
	return ev(*e, s)
}
func endpoint(e model.Endpoint) string {
	v := e.Ref()
	if e.Field != "" {
		v += "." + e.Field
	}
	if e.Column != "" {
		v += "." + e.Column
	}
	return v
}
func prose(p model.Prose) string {
	return strings.TrimSpace(strings.Join([]string{p.Title, p.Description, p.Note}, " "))
}
func add(c *card, name, value, detail string) { c.Rows = append(c.Rows, row{name, value, detail}) }
func sec(c *card, name string, rows []row) {
	if len(rows) > 0 {
		c.Sections = append(c.Sections, section{name, rows})
	}
}
func keyText(k model.Key) string {
	v := strings.Join(k.Columns, ", ")
	if k.Predicate != "" {
		v += " WHERE " + k.Predicate
	}
	if k.Deferrable {
		v += "; deferrable"
	}
	if k.NullsNotDistinct {
		v += "; nulls not distinct"
	}
	return v
}

// Generate validates both inputs before invoking dot and atomically replaces output.
func Generate(mp, ap, out string) error {
	input, err := model.Load(mp, ap)
	if err != nil {
		return err
	}
	p, err := build(input)
	if err != nil {
		return err
	}
	t, err := template.ParseFS(assets, "page.html")
	if err != nil {
		return err
	}
	var b bytes.Buffer
	if err = t.Execute(&b, p); err != nil {
		return fmt.Errorf("render HTML: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(out), ".hlcr-*.tmp")
	if err != nil {
		return fmt.Errorf("create output: %w", err)
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(b.Bytes()); err != nil {
		f.Close()
		return fmt.Errorf("write output: %w", err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("close output: %w", err)
	}
	if err = os.Rename(name, out); err != nil {
		return fmt.Errorf("replace output: %w", err)
	}
	return nil
}

func build(input *model.Input) (page, error) {
	var p page
	for _, sid := range keys(input.Systems) {
		s := input.Systems[sid]
		a := input.Annotations.Systems[sid]
		v := system{ID: sid, Title: a.Title, Description: a.Description, Panel: id(sid, "panel")}
		for _, name := range keys(s.Modules) {
			ann := a.Modules[name]
			title := ann.Title
			if title == "" {
				title = name
			}
			v.Modules = append(v.Modules, module{ID: name, Title: title, Description: ann.Description, Anchor: id(sid, "module", name)})
		}
		if v.Title == "" {
			v.Title = sid
		}
		for _, module := range v.Modules {
			mod := module.ID
			for _, name := range keys(s.Modules[mod].Types) {
				ref := mod + "/" + name
				t := s.Types[ref]
				ann := a.Modules[mod].Types[name]
				c := card{ID: id(sid, "type", ref), Ref: ref, Module: mod, Kind: t.Kind, Title: ann.Title, Description: ann.Description, Evidence: ev(t.Evidence, s)}
				if c.Title == "" {
					c.Title = name
				}
				if t.AggregateRoot != nil {
					add(&c, "Aggregate root", "Declared", ev(*t.AggregateRoot, s))
				}
				if len(t.Values) > 0 {
					add(&c, "Values", strings.Join(t.Values, ", "), "")
				}
				for _, f := range keys(t.Fields) {
					x := t.Fields[f]
					pr := a.FieldProse(ref, f, x)
					val := x.Type
					if x.TypeRef != "" {
						val += " → " + x.TypeRef
					}
					add(&c, f, val, strings.TrimSpace(prose(pr)+" "+evp(x.Evidence, s)))
				}
				var mappings []row
				for _, m := range keys(s.Mappings) {
					x := s.Mappings[m]
					if x.Type == ref {
						var fields []string
						for _, f := range keys(x.Fields) {
							fields = append(fields, f+" → "+x.Fields[f])
						}
						mappings = append(mappings, row{m, x.Table, strings.Join(fields, ", ") + " " + ev(x.Evidence, s)})
					}
				}
				sec(&c, "Storage mappings", mappings)
				addEdges(&c, s, a, model.Endpoint{Type: ref})
				addOperations(&c, s, model.Endpoint{Type: ref})
				v.Cards = append(v.Cards, c)
			}
		}
		for _, store := range keys(s.Stores) {
			st := s.Stores[store]
			for _, dn := range keys(st.Domains) {
				d := st.Domains[dn]
				c := card{ID: id(sid, "domain", store, dn), Ref: store + "/" + dn, Kind: "SQL domain", Title: dn, Evidence: ev(d.Evidence, s)}
				add(&c, "Base type", d.BaseType, "")
				for _, n := range keys(d.Checks) {
					x := d.Checks[n]
					add(&c, n, x.Expression, evp(x.Evidence, s))
				}
				v.Cards = append(v.Cards, c)
			}
			for _, name := range keys(st.Tables) {
				ref := store + "/" + name
				t := s.Tables[ref]
				ann := a.Stores[store].Tables[name]
				c := card{ID: id(sid, "table", ref), Ref: ref, Module: t.Owner, Kind: "table · schema", Title: ann.Title, Description: ann.Description, Evidence: ev(t.Evidence, s)}
				if c.Title == "" {
					c.Title = name
				}
				for _, col := range keys(t.Columns) {
					x := t.Columns[col]
					val := x.Type
					if x.Nullable {
						val += " · nullable"
					} else {
						val += " · not null"
					}
					if x.Domain != "" {
						val += " · domain " + x.Domain
					}
					if x.Default != "" {
						val += " · default " + x.Default
					}
					if x.Generated != "" {
						val += " · generated " + x.Generated
					}
					add(&c, col, val, strings.TrimSpace(prose(ann.Columns[col])+" "+evp(x.Evidence, s)))
				}
				var cons []row
				if t.PrimaryKey != nil {
					cons = append(cons, row{"Primary key " + t.PrimaryKey.Name, keyText(*t.PrimaryKey), evp(t.PrimaryKey.Evidence, s)})
				}
				for _, n := range keys(t.UniqueKeys) {
					x := t.UniqueKeys[n]
					cons = append(cons, row{"Unique " + n, keyText(x), evp(x.Evidence, s)})
				}
				for _, n := range keys(t.Checks) {
					x := t.Checks[n]
					cons = append(cons, row{"Check " + n, x.Expression, evp(x.Evidence, s)})
				}
				for _, n := range keys(t.Constraints) {
					x := t.Constraints[n]
					cons = append(cons, row{x.Kind + " " + n, x.Definition + " " + strings.Join(x.Columns, ", "), evp(x.Evidence, s)})
				}
				sec(&c, "Keys and constraints", cons)
				var maps []row
				for _, n := range keys(s.Mappings) {
					x := s.Mappings[n]
					if x.Table == ref {
						var fields []string
						for _, f := range keys(x.Fields) {
							fields = append(fields, f+" → "+x.Fields[f])
						}
						maps = append(maps, row{n, x.Type, strings.Join(fields, ", ") + " " + ev(x.Evidence, s)})
					}
				}
				if len(maps) == 0 {
					add(&c, "Coverage", "No declared type mapping", "")
				}
				accessed := false
				for _, operation := range s.Operations {
					for _, access := range operation.Accesses {
						if access.Target.Table == ref {
							accessed = true
						}
					}
				}
				if !accessed {
					add(&c, "Coverage", "Schema-only evidence so far (no verified operation)", "")
				}
				sec(&c, "Storage mappings", maps)
				addEdges(&c, s, a, model.Endpoint{Table: ref})
				addOperations(&c, s, model.Endpoint{Table: ref})
				v.Cards = append(v.Cards, c)
			}
			c := card{ID: id(sid, "store", store), Ref: store, Kind: "store", Title: a.Stores[store].Title, Description: a.Stores[store].Description}
			if c.Title == "" {
				c.Title = store
			}
			add(&c, "Kind", st.Kind, "")
			addOperations(&c, s, model.Endpoint{Store: store})
			v.Cards = append(v.Cards, c)
		}
		for _, n := range keys(s.Operations) {
			x := s.Operations[n]
			pr := a.Operations[n]
			c := card{ID: id(sid, "operation", n), Ref: n, Module: x.Module, Kind: "operation", Title: pr.Title, Description: strings.TrimSpace(strings.Join([]string{pr.Description, pr.Note}, " ")), Evidence: ev(x.Evidence, s)}
			if c.Title == "" {
				c.Title = n
			}
			if x.Returns != "" {
				add(&c, "Returns", x.Returns, "")
			}
			for _, ac := range x.Accesses {
				add(&c, ac.Mode, endpoint(ac.Target), ev(ac.Evidence, s))
			}
			v.Cards = append(v.Cards, c)
		}
		var joins []row
		for _, j := range s.Joins {
			joins = append(joins, row{j.Table, j.Left.To.Ref() + " ↔ " + j.Right.To.Ref(), j.Left.Name + " / " + j.Right.Name})
		}
		if len(joins) > 0 {
			v.Cards = append(v.Cards, card{ID: id(sid, "joins"), Ref: "joins", Kind: "join views", Title: "Join views", Rows: joins})
		}
		mods := []string{""}
		for _, module := range v.Modules {
			mods = append(mods, module.ID)
		}
		for _, mod := range mods {
			g, err := diagram(sid, mod, s)
			if err != nil {
				return p, err
			}
			v.Graphs = append(v.Graphs, g)
		}
		p.Systems = append(p.Systems, v)
	}
	return p, nil
}
func addEdges(c *card, s *model.System, annotations model.SystemAnnotations, ep model.Endpoint) {
	var rows []row
	for _, group := range []struct {
		name  string
		edges []model.Edge
	}{{"outgoing", s.Outgoing(ep)}, {"incoming", s.Incoming(ep)}} {
		for _, e := range group.edges {
			var pairs []string
			for i, x := range e.SourceColumns {
				pairs = append(pairs, x+" → "+e.TargetColumns[i])
			}
			detail := strings.Join(pairs, ", ")
			if e.Kind == "physical_fk" {
				detail += fmt.Sprintf(" · source %s / target %s", e.SourceCardinality, e.TargetCardinality)
				fk := s.Tables[e.From.Table].ForeignKeys[e.Name]
				detail += fmt.Sprintf(" · match %s; delete %s; update %s; deferrable %t; initially deferred %t", fk.Match, fk.OnDelete, fk.OnUpdate, fk.Deferrable, fk.InitiallyDeferred)
				if fk.Validated != nil {
					detail += fmt.Sprintf("; validated %t", *fk.Validated)
				}
			}
			if e.Operation != "" {
				detail += " · operation " + e.Operation
			}
			if e.Kind == "physical_fk" {
				store, table, _ := strings.Cut(e.From.Table, "/")
				detail += " · " + prose(annotations.Stores[store].Tables[table].ForeignKeys[e.Name])
			} else {
				detail += " · " + prose(annotations.Relations[e.Name])
			}
			detail += " · " + ev(e.Evidence, s)
			rows = append(rows, row{group.name + " · " + e.Kind + " · " + e.Name, endpoint(e.From) + " → " + endpoint(e.To), detail})
		}
	}
	sec(c, "Relationships", rows)
}
func addOperations(c *card, s *model.System, ep model.Endpoint) {
	var rows []row
	for _, n := range keys(s.Operations) {
		op := s.Operations[n]
		if ep.Type != "" && op.Returns == ep.Type {
			rows = append(rows, row{n, "returns " + op.Returns, ev(op.Evidence, s)})
		}
		for _, a := range op.Accesses {
			if a.Target.Ref() == ep.Ref() {
				rows = append(rows, row{n, a.Mode + " " + endpoint(a.Target), ev(a.Evidence, s)})
			}
		}
	}
	sec(c, "Verified operations", rows)
}
func diagram(sid, mod string, s *model.System) (graph, error) {
	var b strings.Builder
	b.WriteString("digraph G { graph [rankdir=LR, bgcolor=\"transparent\"]; node [shape=box, fontname=\"Helvetica\", fontsize=10]; edge [fontname=\"Helvetica\", fontsize=9];\n")
	nodes := map[string]bool{}
	if mod != "" {
		for ref, table := range s.Tables {
			if table.Owner == mod {
				nodes[ref] = true
			}
		}
	}
	for _, e := range s.Edges {
		from, to := e.From.Ref(), e.To.Ref()
		fm, tm := owner(s, e.From), owner(s, e.To)
		if mod == "" {
			if fm == "" || tm == "" || fm == tm {
				continue
			}
		} else if fm != mod && tm != mod {
			continue
		}
		nodes[from] = true
		nodes[to] = true
		style := "solid"
		switch e.Kind {
		case "semantic_reference":
			style = "dashed"
		case "application_lookup":
			style = "dotted"
		}
		fmt.Fprintf(&b, "%s -> %s [style=%s, tooltip=%s];\n", strconv.Quote(from), strconv.Quote(to), strconv.Quote(style), strconv.Quote(e.Kind+" · "+e.Name))
	}
	for _, n := range keys(nodes) {
		kind := "store"
		if _, ok := s.Tables[n]; ok {
			kind = "table"
		} else if _, ok := s.Types[n]; ok {
			kind = "type"
		}
		fmt.Fprintf(&b, "%s [label=%s, URL=%s, tooltip=%s];\n", strconv.Quote(n), strconv.Quote(n), strconv.Quote("#"+id(sid, kind, n)), strconv.Quote("Open "+n))
	}
	b.WriteString("}\n")
	cmd := exec.Command("dot", "-Tsvg")
	cmd.Stdin = strings.NewReader(b.String())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return graph{}, fmt.Errorf("dot for %s / %s: %w: %s", sid, mod, err, strings.TrimSpace(stderr.String()))
	}
	start := bytes.Index(out, []byte("<svg"))
	if start < 0 {
		return graph{}, fmt.Errorf("dot for %s / %s: output has no SVG", sid, mod)
	}
	out = out[start:]
	name := mod
	if name == "" {
		name = "Cross-module"
	}
	return graph{Name: name, Key: mod, SVG: template.HTML(out)}, nil
}
func owner(s *model.System, e model.Endpoint) string {
	if e.Type != "" {
		m, _, _ := strings.Cut(e.Type, "/")
		return m
	}
	if e.Table != "" {
		return s.Tables[e.Table].Owner
	}
	return ""
}

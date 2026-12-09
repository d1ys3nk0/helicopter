// Package render builds a self-contained model review from validated inputs.
package render

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"html/template"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/d1ys3nk0/helicopter/model"
)

//go:embed page.html
var assets embed.FS

type row struct{ Name, Value, Detail string }
type mappingLink struct {
	Target, Ref, Kind, Coverage, Evidence string
	Fields                                []row
}
type card struct {
	ID, Ref, Name, Module, Kind, Title, Description, Evidence string
	Rows                                                      []row
	Sections                                                  []section
	Mappings                                                  []mappingLink
	Endpoints                                                 []relationshipEndpoint
}
type relationshipEndpoint struct{ Side, Target, Ref, Count string }
type section struct {
	Name string
	Rows []row
}
type graph struct {
	Module, View string
	HasForeign   bool
	SVG          template.HTML
}
type moduleTab struct {
	ID, Title, Description string
	Domain, Schema         graph
}
type domainTab struct {
	Anchor, Title, Description string
	Domain                     graph
}
type system struct {
	ID, Title, Description string
	DefaultTab             string
	Overview               graph
	ModuleDeps             []moduleDeps
	Modules                []moduleTab
	DomainViews            []domainTab
	Modals                 []card
}
type page struct{ Systems []system }

func keys[T any](m map[string]T) []string {
	return slices.Sorted(maps.Keys(m))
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
func prose(parts ...string) string {
	return strings.TrimSpace(strings.Join(parts, " "))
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

// Generate validates the model before invoking dot and atomically replaces output.
func Generate(modelPath, out string) error {
	return GenerateWithOptions(modelPath, out, Options{})
}

// Options controls validation during generation.
type Options struct {
	RequireCoverage bool
}

// GenerateWithOptions validates and renders the model before replacing output.
func GenerateWithOptions(modelPath, out string, options Options) error {
	input, err := model.Load(modelPath)
	if err != nil {
		return err
	}
	if options.RequireCoverage {
		if err := input.ValidateDescriptions(); err != nil {
			return err
		}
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
	// CreateTemp is owner-only; restore the existing target mode or a conventional readable mode.
	mode := os.FileMode(0o644)
	if info, err := os.Stat(out); err == nil {
		mode = info.Mode().Perm()
	}
	if err = os.Chmod(name, mode); err != nil {
		return fmt.Errorf("set output mode: %w", err)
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
		v := system{ID: sid, Title: s.Title, Description: s.Description, DefaultTab: "overview"}
		if v.Title == "" {
			v.Title = sid
		}
		overview, deps, err := moduleGraph(sid, s)
		if err != nil {
			return p, err
		}
		v.Overview, v.ModuleDeps = overview, deps
		for _, name := range keys(s.DomainViews) {
			view := s.DomainViews[name]
			spec := diagramSpec{name: name, kind: domainView, curated: &view}
			tab := domainTab{Anchor: spec.context(sid), Title: view.Title, Description: view.Description}
			if tab.Domain, err = diagram(sid, s, spec); err != nil {
				return p, err
			}
			v.DomainViews = append(v.DomainViews, tab)
		}
		if len(v.DomainViews) > 0 {
			v.DefaultTab = v.DomainViews[0].Anchor
		}
		for _, name := range keys(s.Modules) {
			module := s.Modules[name]
			mt := moduleTab{ID: name, Title: module.Title, Description: module.Description}
			if mt.Domain, err = diagram(sid, s, diagramSpec{name: name, kind: domainView}); err != nil {
				return p, err
			}
			if mt.Schema, err = diagram(sid, s, diagramSpec{name: name, kind: databaseView}); err != nil {
				return p, err
			}
			v.Modules = append(v.Modules, mt)
		}
		for _, e := range s.Edges {
			if linkCategory(e) == "domain" {
				v.Modals = append(v.Modals, relationshipCard(sid, s, e))
			}
		}
		for _, module := range keys(s.Modules) {
			for _, name := range keys(s.Modules[module].Types) {
				ref := module + "/" + name
				t := s.Types[ref]
				c := card{ID: id(sid, "type", ref), Ref: ref, Name: name, Module: module, Kind: t.Kind, Title: t.Title, Description: t.Description, Evidence: ev(t.Evidence, s)}
				if t.AggregateRoot != nil {
					add(&c, "Aggregate root", "declared", ev(*t.AggregateRoot, s))
				}
				if len(t.Values) > 0 {
					add(&c, "Values", strings.Join(t.Values, ", "), "")
				}
				for _, f := range keys(t.Fields) {
					x := t.Fields[f]
					pr := s.FieldProse(x)
					val := x.Type
					if x.TypeRef != "" {
						val += " → " + x.TypeRef
					}
					add(&c, f, val, prose(prose(pr.Title, pr.Description), evp(x.Evidence, s)))
				}
				c.Mappings = mappingLinks(sid, s, ref, domainView)
				addEdges(&c, s, model.Endpoint{Type: ref})
				addOperations(&c, s, model.Endpoint{Type: ref})
				v.Modals = append(v.Modals, c)
			}
		}
		for _, store := range keys(s.Stores) {
			st := s.Stores[store]
			for _, dn := range keys(st.Domains) {
				d := st.Domains[dn]
				c := card{ID: id(sid, "domain", store, dn), Ref: store + "/" + dn, Name: dn, Kind: "SQL domain", Evidence: ev(d.Evidence, s)}
				add(&c, "Base type", d.BaseType, "")
				for _, n := range keys(d.Checks) {
					x := d.Checks[n]
					add(&c, n, x.Expression, evp(x.Evidence, s))
				}
				v.Modals = append(v.Modals, c)
			}
			for _, name := range keys(st.Tables) {
				ref := store + "/" + name
				t := s.Tables[ref]
				c := card{ID: id(sid, "table", ref), Ref: ref, Name: name, Module: t.Owner, Kind: "table · " + st.Kind, Title: t.Title, Description: t.Description, Evidence: ev(t.Evidence, s)}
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
					add(&c, col, val, prose(prose(x.Title, x.Description), evp(x.Evidence, s)))
				}
				var cons []row
				if t.PrimaryKey != nil {
					cons = append(cons, row{"Primary key " + t.PrimaryKey.Name, keyText(*t.PrimaryKey), evp(t.PrimaryKey.Evidence, s)})
				}
				for _, n := range keys(t.UniqueKeys) {
					x := t.UniqueKeys[n]
					cons = append(cons, row{"Unique " + n, keyText(x), evp(t.UniqueKeys[n].Evidence, s)})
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
				c.Mappings = mappingLinks(sid, s, ref, databaseView)
				if len(c.Mappings) == 0 {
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
					add(&c, "Coverage", "Schema only: no confirmed operations yet", "")
				}
				addEdges(&c, s, model.Endpoint{Table: ref})
				addOperations(&c, s, model.Endpoint{Table: ref})
				v.Modals = append(v.Modals, c)
			}
			c := card{ID: id(sid, "store", store), Ref: store, Name: store, Kind: "store · " + st.Kind, Title: st.Title, Description: st.Description}
			add(&c, "Kind", st.Kind, "")
			addOperations(&c, s, model.Endpoint{Store: store})
			v.Modals = append(v.Modals, c)
		}
		for _, n := range keys(s.Operations) {
			x := s.Operations[n]
			c := card{ID: id(sid, "operation", n), Ref: n, Name: n, Module: x.Module, Kind: "operation", Title: x.Title, Description: prose(x.Description, x.Note), Evidence: ev(x.Evidence, s)}
			if x.Returns != "" {
				add(&c, "Returns", x.Returns, "")
			}
			for _, ac := range x.Accesses {
				add(&c, ac.Mode, endpoint(ac.Target), ev(ac.Evidence, s))
			}
			v.Modals = append(v.Modals, c)
		}
		p.Systems = append(p.Systems, v)
	}
	return p, nil
}

func edgeCardID(sid string, e model.Edge) string {
	return id(sid, "domain-edge", e.ID)
}

func relationshipCard(sid string, s *model.System, e model.Edge) card {
	e = displayEdge(e)
	c := card{
		ID: edgeCardID(sid, e), Name: domainEdgeLabel(e),
		Kind: strings.ReplaceAll(e.Kind, "_", " "), Description: e.Description, Evidence: ev(e.Evidence, s),
		Endpoints: []relationshipEndpoint{
			{"From", id(sid, "type", e.From.Type), endpoint(e.From), e.SourceCardinality},
			{"To", id(sid, "type", e.To.Type), endpoint(e.To), e.TargetCardinality},
		},
	}
	if e.Via != "" {
		c.Endpoints = append(c.Endpoints, relationshipEndpoint{
			Side: "Intermediate type", Target: id(sid, "type", e.Via), Ref: e.Via,
		})
	}
	return c
}

func addEdges(c *card, s *model.System, ep model.Endpoint) {
	var rows []row
	for _, group := range []struct {
		name  string
		edges []model.Edge
	}{{"outgoing", s.Outgoing(ep)}, {"incoming", s.Incoming(ep)}} {
		for _, e := range group.edges {
			label := group.name + " · " + e.Kind + " · " + e.Name
			if strings.HasPrefix(e.ID, "domain_relation/") {
				label = group.name + " · " + strings.ReplaceAll(e.Kind, "_", " ")
			}
			detail := linkDetail(s, e) + " · " + ev(e.Evidence, s)
			rows = append(rows, row{label, endpoint(e.From) + " → " + endpoint(e.To), detail})
		}
	}
	sec(c, "Relations", rows)
}

// linkDetail renders the shared detail text for one relationship edge.
func linkDetail(s *model.System, e model.Edge) string {
	var detail string
	switch {
	case strings.HasPrefix(e.ID, "domain_relation/"):
		detail = e.SourceCardinality + " ↔ " + e.TargetCardinality
		if e.Via != "" {
			detail += " · via " + e.Via
		}
	case e.Kind == "physical_fk":
		detail = strings.Join(foreignKeyPairs(e), ", ")
		detail += fmt.Sprintf(" · source %s / target %s", e.SourceCardinality, e.TargetCardinality)
		fk := s.Tables[e.From.Table].ForeignKeys[e.Name]
		detail += fmt.Sprintf(" · match %s; delete %s; update %s; deferrable %t; initially deferred %t", fk.Match, fk.OnDelete, fk.OnUpdate, fk.Deferrable, fk.InitiallyDeferred)
		if fk.Validated != nil {
			detail += fmt.Sprintf("; validated %t", *fk.Validated)
		}
		if p := prose(fk.Title, fk.Description, fk.Note); p != "" {
			detail += " · " + p
		}
	default:
		if e.Operation != "" {
			detail += " · operation " + e.Operation
		}
		relation := s.Relations[e.Name]
		if p := prose(relation.Title, relation.Description, relation.Note); p != "" {
			detail += " · " + p
		}
	}
	return strings.TrimSpace(detail)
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
	sec(c, "Confirmed operations", rows)
}
func mappingLinks(sid string, s *model.System, ref, view string) []mappingLink {
	var links []mappingLink
	for _, name := range keys(s.Mappings) {
		mapping := s.Mappings[name]
		target, kind := mapping.Type, "type"
		if view == domainView {
			if mapping.Type != ref {
				continue
			}
			target, kind = mapping.Table, "table"
		} else if mapping.Table != ref {
			continue
		}
		link := mappingLink{Target: id(sid, kind, target), Ref: target, Evidence: ev(mapping.Evidence, s)}
		switch mapping.Kind {
		case "read":
			link.Kind = "Confirmed Java read"
		case "structural":
			link.Kind = "Structural binding"
		}
		if len(mapping.Fields) == 0 {
			link.Coverage = "Type and table only"
		} else {
			link.Coverage = "Field ↔ column pairs recorded (coverage may be partial)"
		}
		for _, field := range keys(mapping.Fields) {
			link.Fields = append(link.Fields, row{Name: field, Value: mapping.Fields[field]})
		}
		links = append(links, link)
	}
	return links
}

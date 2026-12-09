package model

import (
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

func (i *Input) validate() error {
	for _, id := range keys(i.Systems) {
		system := i.Systems[id]
		system.index()
		if err := system.validate(pointer("/systems", id)); err != nil {
			return err
		}
	}
	return nil
}

func (s *System) index() {
	s.Types = make(map[string]Type)
	s.Tables = make(map[string]Table)
	for moduleID, module := range s.Modules {
		for typeID, t := range module.Types {
			s.Types[moduleID+"/"+typeID] = t
		}
	}
	for storeID, store := range s.Stores {
		for tableID, t := range store.Tables {
			s.Tables[storeID+"/"+tableID] = t
		}
	}
}

func (s *System) validate(root string) error {
	for _, ref := range keys(s.Types) {
		module, name, _ := strings.Cut(ref, "/")
		p := pointer(pointer(root+"/modules", module)+"/types", name)
		if err := s.validateType(p, s.Types[ref]); err != nil {
			return err
		}
	}
	for _, id := range keys(s.Stores) {
		store := s.Stores[id]
		for _, name := range keys(store.Domains) {
			p := pointer(pointer(root+"/stores", id)+"/domains", name)
			if err := s.validateDomain(p, store.Domains[name]); err != nil {
				return err
			}
		}
	}
	for _, ref := range keys(s.Tables) {
		store, name, _ := strings.Cut(ref, "/")
		p := pointer(pointer(root+"/stores", store)+"/tables", name)
		if err := s.validateTable(p, store, s.Tables[ref]); err != nil {
			return err
		}
	}
	for _, id := range keys(s.Mappings) {
		if err := s.validateMapping(pointer(root+"/mappings", id), s.Mappings[id]); err != nil {
			return err
		}
	}
	for _, id := range keys(s.Operations) {
		if err := s.validateOperation(pointer(root+"/operations", id), s.Operations[id]); err != nil {
			return err
		}
	}
	for _, id := range keys(s.Relations) {
		if err := s.validateRelation(pointer(root+"/relations", id), s.Relations[id]); err != nil {
			return err
		}
	}
	for _, id := range keys(s.DomainRelations) {
		if err := s.validateDomainRelation(pointer(root+"/domain_relations", id), s.DomainRelations[id]); err != nil {
			return err
		}
	}
	for _, id := range keys(s.DomainViews) {
		if err := s.validateDomainView(pointer(root+"/domain_views", id), s.DomainViews[id]); err != nil {
			return err
		}
	}
	return nil
}

func (s *System) validateDomainView(p string, view DomainView) error {
	if strings.TrimSpace(view.Title) == "" {
		return invalid(p+"/title", "expected a nonblank title")
	}
	for _, ref := range keys(view.Nodes) {
		child := pointer(p+"/nodes", ref)
		if err := require(s.Types, child, ref, "type"); err != nil {
			return err
		}
		label := view.Nodes[ref]
		if strings.TrimSpace(label) == "" || strings.ContainsFunc(label, func(r rune) bool {
			return unicode.IsControl(r) && !unicode.IsSpace(r)
		}) {
			return invalid(child, "expected a nonblank display label with printable text")
		}
	}
	for i, name := range view.Relations {
		child := pointer(p+"/relations", strconv.Itoa(i))
		if err := require(s.DomainRelations, child, name, "domain relation"); err != nil {
			return err
		}
		relation := s.DomainRelations[name]
		for _, ref := range []string{relation.From.Type, relation.To.Type} {
			if _, selected := view.Nodes[ref]; !selected {
				return invalid(child, "domain relation %q requires endpoint %q in nodes", name, ref)
			}
		}
	}
	return nil
}

func (s *System) validateDomainRelation(p string, r DomainRelation) error {
	if err := s.validateEndpoint(p+"/from", r.From.endpoint()); err != nil {
		return err
	}
	if err := s.validateEndpoint(p+"/to", r.To.endpoint()); err != nil {
		return err
	}
	many := func(cardinality string) bool { return strings.HasSuffix(cardinality, "..*") }
	if r.Kind == "belongs_to" && many(r.To.Cardinality) {
		return invalid(p+"/to/cardinality", "belongs_to permits at most one target")
	}
	if r.Kind == "many_to_many" && (!many(r.From.Cardinality) || !many(r.To.Cardinality)) {
		return invalid(p, "many_to_many requires a many cardinality at both endpoints")
	}
	if r.Via != "" {
		if err := require(s.Types, p+"/via", r.Via, "type"); err != nil {
			return err
		}
		if r.Via == r.From.Type || r.Via == r.To.Type {
			return invalid(p+"/via", "intermediate type must differ from both endpoints")
		}
	}
	return s.validateEvidence(p+"/evidence", &r.Evidence)
}

func (s *System) validateType(p string, t Type) error {
	if err := s.validateEvidence(p+"/evidence", &t.Evidence); err != nil {
		return err
	}
	if t.AggregateRoot != nil && t.Kind != "domain" && t.Kind != "entity" {
		return invalid(p+"/aggregate_root", "aggregate roots require domain or entity kind")
	}
	if err := s.validateEvidence(p+"/aggregate_root", t.AggregateRoot); err != nil {
		return err
	}
	if len(t.Values) > 0 && t.Kind != "enum" {
		return invalid(p+"/values", "values require enum kind")
	}
	for _, id := range keys(t.Fields) {
		field := t.Fields[id]
		child := pointer(p+"/fields", id)
		if field.TypeRef != "" {
			if err := require(s.Types, child+"/type_ref", field.TypeRef, "type"); err != nil {
				return err
			}
		}
		if err := s.validateEvidence(child+"/evidence", field.Evidence); err != nil {
			return err
		}
	}
	return nil
}

func (s *System) validateEvidence(p string, e *Evidence) error {
	if e == nil {
		return nil
	}
	if err := require(s.Sources, p+"/source", e.Source, "source"); err != nil {
		return err
	}
	if !fs.ValidPath(e.Path) || e.Path == "." || strings.ContainsAny(e.Path, "\\:\x00\r\n") {
		return invalid(p+"/path", "expected a repository-relative path, got %q", e.Path)
	}
	if e.EndLine != 0 && (e.Line == 0 || e.EndLine < e.Line) {
		return invalid(p+"/end_line", "expected end_line at or after line")
	}
	return nil
}

func (s *System) validateDomain(p string, domain SQLDomain) error {
	if err := s.validateEvidence(p+"/evidence", &domain.Evidence); err != nil {
		return err
	}
	for _, id := range keys(domain.Checks) {
		child := pointer(p+"/checks", id)
		if err := s.validateEvidence(child+"/evidence", domain.Checks[id].Evidence); err != nil {
			return err
		}
	}
	return nil
}

func (s *System) validateTable(p, store string, table Table) error {
	if err := require(s.Modules, p+"/owner", table.Owner, "module"); err != nil {
		return err
	}
	if err := s.validateEvidence(p+"/evidence", &table.Evidence); err != nil {
		return err
	}
	for _, id := range keys(table.Columns) {
		column := table.Columns[id]
		child := pointer(p+"/columns", id)
		if column.Domain != "" {
			if err := require(s.Stores[store].Domains, child+"/domain", column.Domain, "SQL domain"); err != nil {
				return err
			}
		}
		if column.Generated != "" && column.Default != "" {
			return invalid(child, "column cannot have both generated and default expressions")
		}
		if err := s.validateEvidence(child+"/evidence", column.Evidence); err != nil {
			return err
		}
	}
	if table.PrimaryKey != nil {
		child := p + "/primary_key"
		if err := s.validateKey(child, table, *table.PrimaryKey); err != nil {
			return err
		}
		if table.PrimaryKey.Predicate != "" || table.PrimaryKey.NullsNotDistinct {
			return invalid(child, "primary keys do not accept predicate or nulls_not_distinct")
		}
		for _, column := range table.PrimaryKey.Columns {
			if table.Columns[column].Nullable {
				return invalid(child+"/columns", "primary key column %q must be non-nullable", column)
			}
		}
	}
	names := make(map[string]string)
	if table.PrimaryKey != nil && table.PrimaryKey.Name != "" {
		names[table.PrimaryKey.Name] = p + "/primary_key"
	}
	for _, id := range keys(table.UniqueKeys) {
		key := table.UniqueKeys[id]
		child := pointer(p+"/unique_keys", id)
		if err := registerConstraint(names, child, id); err != nil {
			return err
		}
		if key.Name != "" && key.Name != id {
			return invalid(child+"/name", "expected name to match its key %q", id)
		}
		if err := s.validateKey(child, table, key); err != nil {
			return err
		}
	}
	for _, id := range keys(table.Checks) {
		child := pointer(p+"/checks", id)
		if err := registerConstraint(names, child, id); err != nil {
			return err
		}
		if err := s.validateEvidence(child+"/evidence", table.Checks[id].Evidence); err != nil {
			return err
		}
	}
	for _, id := range keys(table.Constraints) {
		c := table.Constraints[id]
		child := pointer(p+"/constraints", id)
		if err := registerConstraint(names, child, id); err != nil {
			return err
		}
		if err := validateColumns(child+"/columns", table, c.Columns); err != nil {
			return err
		}
		if err := s.validateEvidence(child+"/evidence", c.Evidence); err != nil {
			return err
		}
	}
	for _, id := range keys(table.ForeignKeys) {
		child := pointer(p+"/foreign_keys", id)
		if err := registerConstraint(names, child, id); err != nil {
			return err
		}
		if err := s.validateForeignKey(child, store, table, table.ForeignKeys[id]); err != nil {
			return err
		}
	}
	return nil
}

func registerConstraint(names map[string]string, p, id string) error {
	if previous, exists := names[id]; exists {
		return invalid(p, "constraint name %q also declared at %s", id, previous)
	}
	names[id] = p
	return nil
}

func (s *System) validateKey(p string, table Table, key Key) error {
	if err := validateColumns(p+"/columns", table, key.Columns); err != nil {
		return err
	}
	return s.validateEvidence(p+"/evidence", key.Evidence)
}

func (s *System) validateForeignKey(p, store string, table Table, fk ForeignKey) error {
	target, exists := s.Tables[fk.TargetTable]
	if !exists {
		return invalid(p+"/target_table", "unknown table %q", fk.TargetTable)
	}
	targetStore, _, _ := strings.Cut(fk.TargetTable, "/")
	if store != targetStore {
		return invalid(p+"/target_table", "physical foreign key crosses stores")
	}
	if len(fk.Columns) != len(fk.TargetColumns) {
		return invalid(p+"/target_columns", "column count differs from source columns")
	}
	if err := validateColumns(p+"/columns", table, fk.Columns); err != nil {
		return err
	}
	if err := validateColumns(p+"/target_columns", target, fk.TargetColumns); err != nil {
		return err
	}
	if !hasUniqueKey(target, fk.TargetColumns, true) {
		return invalid(p+"/target_columns", "expected the columns of an unconditional unique key on %q", fk.TargetTable)
	}
	if fk.InitiallyDeferred && !fk.Deferrable {
		return invalid(p+"/initially_deferred", "requires a deferrable foreign key")
	}
	return s.validateEvidence(p+"/evidence", &fk.Evidence)
}

func (s *System) validateMapping(p string, m Mapping) error {
	if err := require(s.Types, p+"/type", m.Type, "type"); err != nil {
		return err
	}
	if err := require(s.Tables, p+"/table", m.Table, "table"); err != nil {
		return err
	}
	table := s.Tables[m.Table]
	for _, field := range keys(m.Fields) {
		child := pointer(p+"/fields", field)
		if _, exists := s.Field(m.Type, field); !exists {
			return invalid(child, "unknown field path %q on type %q", field, m.Type)
		}
		if err := require(table.Columns, child, m.Fields[field], "column"); err != nil {
			return err
		}
	}
	return s.validateEvidence(p+"/evidence", &m.Evidence)
}

func (s *System) validateOperation(p string, op Operation) error {
	if err := require(s.Modules, p+"/module", op.Module, "module"); err != nil {
		return err
	}
	if op.Returns != "" {
		if err := require(s.Types, p+"/returns", op.Returns, "type"); err != nil {
			return err
		}
	}
	if err := s.validateEvidence(p+"/evidence", &op.Evidence); err != nil {
		return err
	}
	for index, a := range op.Accesses {
		child := pointer(p+"/accesses", strconv.Itoa(index))
		if err := s.validateEndpoint(child+"/target", a.Target); err != nil {
			return err
		}
		if err := s.validateEvidence(child+"/evidence", &a.Evidence); err != nil {
			return err
		}
	}
	return nil
}

func (s *System) validateRelation(p string, r Relation) error {
	if err := s.validateEndpoint(p+"/from", r.From); err != nil {
		return err
	}
	if err := s.validateEndpoint(p+"/to", r.To); err != nil {
		return err
	}
	if r.Kind == "application_lookup" {
		op, exists := s.Operations[r.Operation]
		if !exists {
			return invalid(p+"/operation", "unknown operation %q", r.Operation)
		}
		if !slices.ContainsFunc(op.Accesses, func(a Access) bool {
			return a.Mode == "read" && covers(a.Target, r.To)
		}) {
			return invalid(p+"/operation", "operation %q does not read lookup target %q", r.Operation, r.To.Ref())
		}
	}
	return s.validateEvidence(p+"/evidence", &r.Evidence)
}

func covers(access, target Endpoint) bool {
	if access == target {
		return true
	}
	if access.Type != "" && access.Type == target.Type {
		return access.Field == "" || strings.HasPrefix(target.Field, access.Field+".")
	}
	return access.Table != "" && access.Table == target.Table && access.Column == ""
}

func (s *System) validateEndpoint(p string, e Endpoint) error {
	if e.Store != "" {
		return require(s.Stores, p+"/store", e.Store, "store")
	}
	if e.Type != "" {
		if err := require(s.Types, p+"/type", e.Type, "type"); err != nil {
			return err
		}
		if e.Field != "" {
			if _, exists := s.Field(e.Type, e.Field); !exists {
				return invalid(p+"/field", "unknown field path %q on type %q", e.Field, e.Type)
			}
		}
		return nil
	}
	table, exists := s.Tables[e.Table]
	if !exists {
		return invalid(p+"/table", "unknown table %q", e.Table)
	}
	if e.Column != "" {
		return require(table.Columns, p+"/column", e.Column, "column")
	}
	return nil
}

func validateColumns(p string, table Table, columns []string) error {
	for index, column := range columns {
		if err := require(table.Columns, pointer(p, strconv.Itoa(index)), column, "column"); err != nil {
			return err
		}
	}
	return nil
}

func invalid(path, format string, args ...any) error {
	return fmt.Errorf("%s: %s", path, fmt.Sprintf(format, args...))
}

func require[T any](items map[string]T, p, id, noun string) error {
	if _, exists := items[id]; !exists {
		return invalid(p, "unknown %s %q", noun, id)
	}
	return nil
}

func keys[T any](items map[string]T) []string {
	return slices.Sorted(maps.Keys(items))
}

package model

import (
	"slices"
	"strings"
)

// Field resolves a dotted path through declared type references.
func (s *System) Field(typeRef, path string) (Field, bool) {
	for {
		name, rest, nested := strings.Cut(path, ".")
		field, exists := s.Types[typeRef].Fields[name]
		if !exists || !nested {
			return field, exists
		}
		typeRef, path = field.TypeRef, rest
	}
}

// Incoming returns edges whose destination is covered by the endpoint.
func (s *System) Incoming(target Endpoint) []Edge {
	return s.edgesAt(target, func(edge Edge) (Endpoint, []string) { return edge.To, edge.TargetColumns })
}

// Outgoing returns edges whose origin is covered by the endpoint.
func (s *System) Outgoing(source Endpoint) []Edge {
	return s.edgesAt(source, func(edge Edge) (Endpoint, []string) { return edge.From, edge.SourceColumns })
}

func (s *System) edgesAt(endpoint Endpoint, side func(Edge) (Endpoint, []string)) []Edge {
	var result []Edge
	for _, edge := range s.Edges {
		edgeEndpoint, columns := side(edge)
		physicalColumn := endpoint.Table != "" && endpoint.Table == edgeEndpoint.Table &&
			slices.Contains(columns, endpoint.Column)
		if covers(endpoint, edgeEndpoint) || physicalColumn {
			result = append(result, edge)
		}
	}
	return result
}

// FieldProse applies an explicit field annotation over the referenced type's prose.
func (a SystemAnnotations) FieldProse(typeRef, fieldName string, field Field) Prose {
	var prose Prose
	if field.TypeRef != "" {
		module, name, _ := strings.Cut(field.TypeRef, "/")
		prose = a.Modules[module].Types[name].Prose
	}
	module, name, _ := strings.Cut(typeRef, "/")
	override := a.Modules[module].Types[name].Fields[fieldName]
	if override.Title != "" {
		prose.Title = override.Title
	}
	if override.Description != "" {
		prose.Description = override.Description
	}
	return prose
}

func (s *System) normalize() {
	for _, ref := range keys(s.Tables) {
		table := s.Tables[ref]
		var physical []Edge
		for _, name := range keys(table.ForeignKeys) {
			fk := table.ForeignKeys[name]
			edge := Edge{
				ID:                "physical_fk/" + ref + "/" + name,
				Name:              name,
				Kind:              "physical_fk",
				From:              Endpoint{Table: ref},
				To:                Endpoint{Table: fk.TargetTable},
				Evidence:          fk.Evidence,
				SourceColumns:     fk.Columns,
				TargetColumns:     fk.TargetColumns,
				SourceCardinality: "0..*",
				TargetCardinality: "0..1",
			}
			if hasUniqueKey(table, fk.Columns, false) {
				edge.SourceCardinality = "0..1"
			}
			if requiredTarget(table, fk) {
				edge.TargetCardinality = "1"
			}
			physical = append(physical, edge)
		}
		s.Edges = append(s.Edges, physical...)
		s.Joins = append(s.Joins, joinPairs(table, ref, physical)...)
	}
	for _, name := range keys(s.Relations) {
		r := s.Relations[name]
		s.Edges = append(s.Edges, Edge{
			ID: "relation/" + name, Name: name, Kind: r.Kind,
			From: r.From, To: r.To, Operation: r.Operation, Evidence: r.Evidence,
		})
	}
	for _, name := range keys(s.DomainRelations) {
		r := s.DomainRelations[name]
		s.Edges = append(s.Edges, Edge{
			ID: "domain_relation/" + name, Name: name, Kind: r.Kind,
			From: r.From.endpoint(), To: r.To.endpoint(), Via: r.Via, Evidence: r.Evidence,
			SourceCardinality: r.From.Cardinality, TargetCardinality: r.To.Cardinality,
		})
	}
}

func requiredTarget(table Table, fk ForeignKey) bool {
	if fk.Validated != nil && !*fk.Validated {
		return false
	}
	nullable := 0
	for _, column := range fk.Columns {
		if table.Columns[column].Nullable {
			nullable++
		}
	}
	if fk.Match == "full" {
		return nullable < len(fk.Columns)
	}
	return nullable == 0
}

func hasUniqueKey(table Table, columns []string, fkTarget bool) bool {
	matches := func(key Key) bool {
		if key.Predicate != "" || fkTarget && (key.Deferrable || len(key.Columns) != len(columns)) {
			return false
		}
		return containsColumns(columns, key.Columns)
	}
	if table.PrimaryKey != nil && matches(*table.PrimaryKey) {
		return true
	}
	for _, key := range table.UniqueKeys {
		if matches(key) {
			return true
		}
	}
	return false
}

func containsColumns(have, want []string) bool {
	for _, col := range want {
		if !slices.Contains(have, col) {
			return false
		}
	}
	return true
}

func joinPairs(table Table, ref string, edges []Edge) []Join {
	var joins []Join
	isManyRequired := func(e Edge) bool {
		return e.SourceCardinality == "0..*" && e.TargetCardinality == "1"
	}
	for i, left := range edges {
		if !isManyRequired(left) {
			continue
		}
		for _, right := range edges[i+1:] {
			if !isManyRequired(right) || containsColumns(left.SourceColumns, right.SourceColumns) ||
				containsColumns(right.SourceColumns, left.SourceColumns) {
				continue
			}
			columns := slices.Concat(left.SourceColumns, right.SourceColumns)
			if hasUniqueKey(table, columns, false) {
				joins = append(joins, Join{Table: ref, Left: left, Right: right})
			}
		}
	}
	return joins
}

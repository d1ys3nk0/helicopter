package model

type Input struct {
	SchemaVersion int                `json:"schema_version"`
	Systems       map[string]*System `json:"systems"`
}

type System struct {
	Prose
	Sources         map[string]Source         `json:"sources"`
	Modules         map[string]Module         `json:"modules"`
	Stores          map[string]Store          `json:"stores"`
	Mappings        map[string]Mapping        `json:"mappings"`
	Relations       map[string]Relation       `json:"relations"`
	Operations      map[string]Operation      `json:"operations"`
	DomainRelations map[string]DomainRelation `json:"domain_relations"`
	DomainViews     map[string]DomainView     `json:"domain_views"`

	Types  map[string]Type  `json:"-"`
	Tables map[string]Table `json:"-"`
	Edges  []Edge           `json:"-"`
	Joins  []Join           `json:"-"`
}

type Source struct {
	Revision string `json:"revision"`
}

type Evidence struct {
	Source  string `json:"source"`
	Path    string `json:"path"`
	Line    int    `json:"line"`
	EndLine int    `json:"end_line"`
	Symbol  string `json:"symbol"`
}

type Module struct {
	Prose
	Types map[string]Type `json:"types"`
}

type Type struct {
	Prose
	Kind          string           `json:"kind"`
	Evidence      Evidence         `json:"evidence"`
	AggregateRoot *Evidence        `json:"aggregate_root"`
	Fields        map[string]Field `json:"fields"`
	Values        []string         `json:"values"`
}

type Field struct {
	Prose
	Type     string    `json:"type"`
	TypeRef  string    `json:"type_ref"`
	Evidence *Evidence `json:"evidence"`
}

type Store struct {
	Prose
	Domains map[string]SQLDomain `json:"domains"`
	Kind    string               `json:"kind"`
	Tables  map[string]Table     `json:"tables"`
}

type SQLDomain struct {
	BaseType string           `json:"base_type"`
	Evidence Evidence         `json:"evidence"`
	Checks   map[string]Check `json:"checks"`
}

type Table struct {
	Prose
	Owner       string                `json:"owner"`
	Evidence    Evidence              `json:"evidence"`
	Columns     map[string]Column     `json:"columns"`
	PrimaryKey  *Key                  `json:"primary_key"`
	UniqueKeys  map[string]Key        `json:"unique_keys"`
	ForeignKeys map[string]ForeignKey `json:"foreign_keys"`
	Checks      map[string]Check      `json:"checks"`
	Constraints map[string]Constraint `json:"constraints"`
}

type Column struct {
	Prose
	Domain    string    `json:"domain"`
	Type      string    `json:"type"`
	Nullable  bool      `json:"nullable"`
	Default   string    `json:"default"`
	Generated string    `json:"generated"`
	Evidence  *Evidence `json:"evidence"`
}

type Key struct {
	Name             string    `json:"name"`
	Columns          []string  `json:"columns"`
	Deferrable       bool      `json:"deferrable"`
	Predicate        string    `json:"predicate"`
	NullsNotDistinct bool      `json:"nulls_not_distinct"`
	Evidence         *Evidence `json:"evidence"`
}

type ForeignKey struct {
	Prose
	Note              string   `json:"note"`
	Columns           []string `json:"columns"`
	TargetTable       string   `json:"target_table"`
	TargetColumns     []string `json:"target_columns"`
	Evidence          Evidence `json:"evidence"`
	Match             string   `json:"match"`
	Validated         *bool    `json:"validated"`
	OnDelete          string   `json:"on_delete"`
	OnUpdate          string   `json:"on_update"`
	Deferrable        bool     `json:"deferrable"`
	InitiallyDeferred bool     `json:"initially_deferred"`
}

type Check struct {
	Expression string    `json:"expression"`
	Evidence   *Evidence `json:"evidence"`
}

type Constraint struct {
	Kind       string    `json:"kind"`
	Definition string    `json:"definition"`
	Columns    []string  `json:"columns"`
	Evidence   *Evidence `json:"evidence"`
}

type Mapping struct {
	Type     string            `json:"type"`
	Table    string            `json:"table"`
	Fields   map[string]string `json:"fields"`
	Evidence Evidence          `json:"evidence"`
	Kind     string            `json:"kind"`
}

type DomainEndpoint struct {
	Type        string `json:"type"`
	Field       string `json:"field"`
	Cardinality string `json:"cardinality"`
}

func (e DomainEndpoint) endpoint() Endpoint {
	return Endpoint{Type: e.Type, Field: e.Field}
}

type DomainRelation struct {
	Label          string         `json:"label"`
	LabelDirection string         `json:"label_direction"`
	Description    string         `json:"description"`
	Kind           string         `json:"kind"`
	From           DomainEndpoint `json:"from"`
	To             DomainEndpoint `json:"to"`
	Via            string         `json:"via"`
	Evidence       Evidence       `json:"evidence"`
}

type DomainView struct {
	Prose
	Nodes     map[string]string `json:"nodes"`
	Relations []string          `json:"relations"`
}

type Endpoint struct {
	Store  string `json:"store"`
	Type   string `json:"type"`
	Field  string `json:"field"`
	Table  string `json:"table"`
	Column string `json:"column"`
}

func (e Endpoint) Ref() string {
	if e.Table != "" {
		return e.Table
	}
	if e.Type != "" {
		return e.Type
	}
	return e.Store
}

type Relation struct {
	Prose
	Note      string   `json:"note"`
	Kind      string   `json:"kind"`
	From      Endpoint `json:"from"`
	To        Endpoint `json:"to"`
	Operation string   `json:"operation"`
	Evidence  Evidence `json:"evidence"`
}

type Operation struct {
	Prose
	Note     string   `json:"note"`
	Returns  string   `json:"returns"`
	Module   string   `json:"module"`
	Evidence Evidence `json:"evidence"`
	Accesses []Access `json:"accesses"`
}

type Access struct {
	Mode     string   `json:"mode"`
	Target   Endpoint `json:"target"`
	Evidence Evidence `json:"evidence"`
}

type Edge struct {
	Name              string
	ID                string
	Kind              string
	From              Endpoint
	To                Endpoint
	Operation         string
	Evidence          Evidence
	SourceColumns     []string
	TargetColumns     []string
	SourceCardinality string
	TargetCardinality string
	Via               string
	Label             string
	LabelDirection    string
	Description       string
}

type Join struct {
	Table string
	Left  Edge
	Right Edge
}

type Prose struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

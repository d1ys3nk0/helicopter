# Helicopter

Helicopter validates source-linked facts and annotations for architecture and domain model reviews.

## Validate a model

Build with Go 1.23 or later. The executable contains both JSON Schemas and validates local files offline.

```sh
go build -o /tmp/hlcr ./cmd/hlcr
/tmp/hlcr validate --mp model/testdata/model.yaml --ap model/testdata/annotations.yaml
```

Validation returns 0 on success, 1 for an invalid or unreadable input, and 2 for incorrect command usage. Input errors identify the file and a YAML location or JSON Pointer.

Use the focused checks when validating a model against a schema or enforcing description coverage.

```sh
/tmp/hlcr validate-model --mp model/testdata/model.yaml
/tmp/hlcr validate-annotations --mp MODEL --ap ANNOTATIONS
```

`validate-model` checks the facts against the model schema embedded in the build and rejects a document whose `schema_version` differs from the version the build validates. The optional `--schema` validates against a supplied local JSON Schema with self-contained references instead. `validate-annotations` checks the same facts and annotations as `validate` and requires an explicit non-blank `description` for each type, field, table, and column. Its coverage diagnostic lists every missing description by JSON Pointer. The bundled sample annotations are intentionally sparse: they support `validate` and `generate`, but do not satisfy the coverage check.

## Version 1 YAML

The [fact schema](model/schemas/model-v1.json), [annotation schema](model/schemas/annotations-v1.json), and [sample facts](model/testdata/model.yaml) define the vocabulary and show the layout. Start each file with `---` and a blank line. Use a single YAML document with string mapping keys. Quote strings that YAML would interpret as other scalar types. Unknown keys, duplicate mapping keys, aliases, merge keys, unsupported tags, and schema versions other than 1 are rejected.

Facts and annotations both use `schema_version: 1`. Fact documents declare `systems` keyed by system ID. All references are local to the containing system. Use `module/Type` for types and `store/schema.table` for tables. Use stable IDs as map keys. Write source locations as repository-relative POSIX paths and line numbers as one-based integers.

| Path below a system | Fact contract |
| --- | --- |
| `sources.<id>` | The source repository or source tree identity and its `revision`. Evidence names this source, gives its `path`, and can include `line`, `end_line`, and `symbol`. |
| `modules.<id>.types.<Type>` | A type with declaration `evidence` and structural `kind` of `entity`, `typed_id`, `link_record`, `value`, `enum`, `dto`, `interface`, `domain` (other domain types), or `other`. An explicit `aggregate_root` evidence location records the source declaration for an entity or a domain type. Enum `values` retain their declared order. |
| `modules.<id>.types.<Type>.fields.<field>` | A field with a display `type`, optional scoped `type_ref`, and optional declaration `evidence`. |
| `stores.<id>` | A store with a `kind`, such as `postgresql` or `object_storage`. |
| `stores.<id>.domains.<schema.name>` | One named SQL domain declaration with `base_type`, source `evidence`, and optional keyed `checks`. Each check gives an SQL `expression` and optional source `evidence`. |
| `stores.<id>.tables.<schema.table>` | One table declaration with an owning module and source evidence. Columns give the SQL `type` and explicit `nullable`, with optional `default`, `generated`, and `evidence`. A column can also reference its store’s named SQL domain using `domain: schema.name`. |
| `…tables.<schema.table>.primary_key`, `unique_keys.<id>` | Ordered key `columns` and optional evidence. Record a partial unique index with `predicate`, PostgreSQL null equivalence with `nulls_not_distinct`, and deferred uniqueness capability with `deferrable`. A named primary key uses `name`. |
| `…tables.<schema.table>.foreign_keys.<id>` | Physical FK with ordered source `columns`, scoped `target_table`, positionally paired `target_columns`, and source evidence. Optional facts record `match`, `validated`, SQL referential actions, and deferral. |
| `…tables.<schema.table>.checks.<id>`, `constraints.<id>` | A check supplies its SQL `expression`. Other definitions such as expression indexes supply a `kind` and SQL `definition` plus any directly recorded ordered `columns`. Both accept evidence. |
| `mappings.<id>` | A source-backed storage binding between one scoped `type` and one scoped `table`. Optional `kind` distinguishes a `structural` binding from a `read` verified in application code. Optional `fields` map field paths to SQL column keys. Each dotted field path traverses declared `type_ref` links. Use a separate binding for each table contributing to a type. |
| `domain_relations.<id>` | An optional source-backed `belongs_to`, `association`, or `many_to_many` between domain types. Each `from` and `to` supplies the scoped `type`, its `cardinality`, and an optional `field` path. `via` can name a distinct intermediate Java type. |
| `relations.<id>` | A source-backed `semantic_reference` or `application_lookup` with `from` and `to` endpoints. A lookup names the operation that reads its target. |
| `operations.<id>` | A verified code path with a `module`, source `evidence`, optional scoped result type in `returns`, and ordered `accesses`. Each access supplies its `mode` of `read` or `write`, a `target`, and source evidence for the access. |

An endpoint is a scoped `type` with optional `field`, a scoped `table` with optional `column`, or a `store` ID. Fields may be dotted paths. A read of a whole type or table can support a lookup of a member of that endpoint. Table ownership stays independent of which module declares a mapping or performs an operation. Evidence coordinates are checked for structure and source identity. The producer is responsible for citing real files and source declarations at the recorded revision.

Domain cardinalities count instances at the annotated endpoint per instance at the opposite endpoint. Use strings `1`, `0..1`, `0..*`, `1..*`, or `?` for unknown. A `belongs_to` points from the dependent type to its owner. A `many_to_many` requires a many cardinality at both endpoints. Domain cardinalities and foreign keys come from their respective source evidence.

The [sample annotations](model/testdata/annotations.yaml) follow the same keys as the facts they describe. Systems, modules, types, fields, stores, tables, columns, foreign keys, soft relations, and operations may carry optional `title` and `description`. Foreign keys, soft relations, and operations also accept `note`. Skip any node with no prose. A file with just `schema_version: 1` is valid. Every annotated path must identify a declared fact.

## Normalized Go model

Use `model.Load(modelPath, annotationsPath)` to run YAML, schema, and referential validation together. The returned `Input.Systems` and `Input.Annotations.Systems` share stable system IDs. Each system indexes its `Types` and `Tables` by scoped reference. `Field` resolves dotted type-field paths. `SystemAnnotations.FieldProse` uses descriptions and titles from the referenced type where the field leaves them empty.

Each system supplies deterministic `Edges`, ordered by table reference and FK name, soft relation ID, then domain relation ID. `Incoming` and `Outgoing` query the same edges by typed endpoint. A table-column query matches physical FKs using that side’s ordered column list. Use edge `Name` to resolve FK and soft-relation annotations and `ID` as a system-local edge identifier. `SourceColumns` and `TargetColumns` retain FK order. SQL cardinalities count referenced rows per source row and source rows per referenced row. An FK targeting an unconditional, non-deferrable primary or unique key supplies at most one target. The minimum follows FK validation, nullability, and `MATCH SIMPLE` or `MATCH FULL`. An unconditional unique key on a subset of source FK columns bounds the inverse to one. Domain relations retain their declared cardinalities. Semantic references and application lookups leave cardinalities empty.

`Joins` reports SQL bridge pairs when both FKs are required and allow many referencing rows, each contributes a distinct column, and their combined columns are unique. The bridge table and both FK edges remain available. Sort map keys when traversing the typed model for stable presentation.

## Checks

```sh
go test ./...
go vet ./...
go build ./...
```

## Generate an offline review

Install Graphviz and make `dot` available on `PATH`. Generation validates both inputs before invoking `dot`, then atomically replaces the requested output only after the complete HTML has been rendered.

```sh
/tmp/hlcr generate --mp model/testdata/model.yaml --ap model/testdata/annotations.yaml -o /tmp/model-review.html
```

The self-contained HTML includes keyboard-navigable module tabs with **Domain model** and **Database schema** views. The domain diagram shows Java entities, aggregate roots, link records, and declared domain relationships. The database diagram shows SQL tables, keys, and ordered FK column pairs. Dashed boxes are linked nodes from another module. In the inspectors, follow a storage mapping to open its counterpart and highlight the matching diagram node when present. Inspector links restore the module and view. **Focus relationships** highlights a node’s immediate neighbors. Inspectors also show semantic references, application lookups, source citations, and verified operations. Graphviz and fonts must remain fixed for byte-identical output from identical inputs. The document requires no network access.

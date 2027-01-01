---
name: check-schema-drift
description: Find drift between the specification and the JSON schemas that CI cannot see, such as types, nested objects, constraints and vocabulary definitions
allowed-tools:
  - Read
  - Grep
  - Glob
  - Bash(git rev-parse:*)
  - Bash(gh issue list:*)
  - Bash(make check-schemas:*)
  - Bash(make check-spec-schema-drift:*)
model: claude-opus-5-6
---

# check-schema-drift

Find drift between the specification and the JSON schemas derived from it. The specification is the source of truth, so frame a finding as "schema X needs to change because the specification says Y". The one exception is a deliberate schema constraint the specification never mentions: there the fix may be to document it.

Emit one `findings-json` block per run, conforming to `.claude/skills/check-suite/findings.schema.json`. Severity levels follow `.claude/skills/check-suite/severity-rubric.md`; use `info` when uncertain.

## What CI already checks

Do not redo these by hand:

| Check | Covers | Does not cover |
|---|---|---|
| `make check-spec-schema-drift` | Every page in `specification/4-entity-types/` has a schema and the reverse; the fields under "Required Fields" and "Optional Fields" match the schema's `properties` and `required` | Types, nested-object tables, conditional rules, a missing `additionalProperties: false`, vocabulary schemas, `glx-file.schema.json` |
| `make check-schemas` | Every schema is valid JSON Schema and compiles; every `$ref` in `glx-file.schema.json` resolves; every standard vocabulary `.glx` has a schema and conforms to it | Whether a schema says what the specification says |

`make check-code-drift` compares the schemas with the Go types. That belongs to the `check-code-drift` skill.

## Step 1 — Scope

Run `git rev-parse HEAD` for the `commit` field. Always check every schema. Glob them, so that new ones are included:

| Schemas | Compare with |
|---|---|
| `specification/schema/v1/*.schema.json`, except `glx-file` | `specification/4-entity-types/<name>.md` |
| `specification/schema/v1/glx-file.schema.json` | `specification/3-archive-organization.md` |
| `specification/schema/v1/vocabularies/*.schema.json` | `specification/4-entity-types/vocabularies.md` |

`checked_files` lists every schema and specification page you open.

## Step 2 — Run the deterministic checks

```bash
make check-spec-schema-drift
make check-schemas
```

- **Clean:** go on to step 3. A clean result never means a schema can be skipped.
- **Failure:** report each one with `validator_caught: true` and `llm_only: false`, then go on.
- **Cannot run:** record one `validator_unavailable` finding as described in `.claude/skills/check-suite/README.md`, then go on. `make check-schemas` needs `make deps-spec` once per clone.

## Step 3 — Compare each schema with its page

**Types.** Compare the Type column with the schema type. These pairs are equivalent:

| Specification | Schema |
|---|---|
| `string \| string[]` | `oneOf` of string and array |
| `date` | `string` (Go checks the format) |
| `object` with exactly one typed reference | `oneOf` of single-property objects |

**Nested objects.** CI reads only the two top-level tables. Compare every other table that defines the fields of a nested object or array item (participants, census tally rows and neighbors, searches, leads) with the nested schema: fields, types and required. Tables of vocabulary values, standard properties and GEDCOM mappings do not define schema fields.

**Closed objects.** Every entity schema must set `additionalProperties: false` at its root and on every nested object that lists its fields (participants, census, searches, leads, typed references). Without it, a misspelled or undocumented field passes validation. The `properties` maps are the only open objects. Subschemas inside `if`, `then`, `else`, `not`, `anyOf` and `allOf` that only add conditions do not need it.

**Shared shapes.** The participant object appears in the event, relationship and assertion schemas and must accept the same values in all three. `PropertyDefinition` and `FieldDefinition` are repeated in every `*-properties` vocabulary schema and must match apart from descriptions.

**Constraints.** Compare in both directions, reading the page's "Validation Rules" as well as its tables.

- *Schema to specification:* list every `pattern`, `format`, `enum`, `minimum`, `maximum`, `minItems`, `uniqueItems`, `dependentRequired`, `if`, `not` and `anyOf`, and find where the specification states it. `minLength: 1` on a required field, or on a vocabulary reference, needs no statement of its own.
- *Specification to schema:* validation has two layers, and most rules belong to the second one. The schema checks the structure of one entity. Go (`go-glx/validation*.go`) checks that references exist, vocabulary membership, date and URI formats, `properties` values including the temporal `value`/`date` form, place cycles, and rules that compare fields. **A rule that Go enforces is not schema drift.** Search the Go code before reporting a rule as missing, and report it only if neither layer enforces it.

**Descriptions.** Report a schema description only if it states a constraint the specification does not, or contradicts one. Different wording, examples and lists of vocabulary values are not drift.

**Archive root.** Compare the `metadata` table, including the `submitter` fields, with the schema. Every entity schema and vocabulary schema must be referenced from a top-level property.

**Entity IDs.** In `glx-file.schema.json`, compare the `patternProperties` key of every entity map with the ID format the specification states: letters, digits and hyphens, 1-64 characters ("Entity ID (map key)" on each entity page, and the entity ID rules in `3-archive-organization.md`). Check each map, because the pattern is repeated, and check that the map also sets `additionalProperties: false`: without it, a key that does not match the pattern is accepted unchecked. The reference fields in the entity schemas repeat the same pattern and must agree with it.

**Vocabularies.** Compare each table in `vocabularies.md` that defines an entry's fields with the definition under the schema's `$defs`: fields, required, and listed values such as `category`. Most are headed "Fields". Two are not, and they apply to every `*-properties` schema:

| Table in `vocabularies.md` | Definition |
|---|---|
| "Property Definition Structure" | `PropertyDefinition`, including the listed `value_type` and `reference_type` values and the rule that exactly one of `value_type`, `reference_type` and `vocabulary_type` is set |
| "Field Definition Structure" | `FieldDefinition` |

Other sections describe the entry in prose or in a table of values.

### Not drift

- An "Entity ID (map key)" row with no matching field in the entity schema. The ID is the key in the parent map, so its format is checked under "Entity IDs" above.
- `additionalProperties: true` on a `properties` map. Its keys come from the property vocabularies.
- Vocabulary definitions that accept unknown fields. `vocabularies.md` allows custom fields on entries.
- Vocabulary keys that allow underscores and have no length limit. Only entity IDs use `^[a-zA-Z0-9-]{1,64}$`.

The schemas use JSON Schema 2020-12: write fixes with `$defs` and `dependentRequired`, not `definitions` and `dependencies`.

## Step 4 — Drop findings already tracked

Leave out a finding that matches an entry in `.claude/drift-allowlist.yaml` by file and symbol. Do not add entries yourself. Then compare the rest with the open issues:

```bash
gh issue list -R genealogix/glx --state open --limit 1000 --json number,title --jq '.[] | "#\(.number) \(.title)"'
```

If an open issue already covers a finding, leave it out of `findings` and count it in `suppressed_as_duplicate_of_known_issue`.

## Categories

| Category | Default severity | Condition |
|---|---|---|
| `field_presence` | critical | The specification documents a field, the schema lacks it, and the object has `additionalProperties: false` |
| `field_presence` | major | The schema has a field the specification does not document |
| `required_optional` | critical | The schema requires a field the specification says is optional |
| `required_optional` | major | The specification requires a field the schema leaves optional, and Go does not require it either |
| `field_type` | critical | The schema rejects a type the specification allows |
| `field_type` | major | The schema accepts a type the specification does not allow |
| `constraint` | major | The schema enforces a rule the specification does not state. Critical if it rejects data the specification explicitly allows |
| `constraint` | major | The specification states a rule that neither the schema nor Go enforces |
| `constraint` | major | An object that lists its fields, or an entity map in `glx-file.schema.json`, lacks `additionalProperties: false` |
| `constraint` | major | An entity ID pattern accepts IDs the specification does not allow. Critical if it rejects IDs the specification allows |
| `shared_shape` | major | Copies of a shared shape accept different values |
| `ref_type` | major | `glx-file.schema.json` does not reference a schema |
| `vocabulary` | major | A vocabulary definition and `vocabularies.md` disagree |
| `schema_validity` | critical | `make check-schemas` fails |
| `validator_unavailable` | info | A deterministic check could not run |

Findings from `make check-spec-schema-drift` use `field_presence` or `required_optional`. A missing schema is critical and a missing page is major, both `field_presence`.

## Output

First a short human-readable report: the commit, the number of schemas checked, then each schema with "No drift detected" or its findings. Quote the specification line and the schema path for each finding. End with exactly one `findings-json` block. Clean schemas go in `positive_notes`, not in `findings`. `file` is the file that needs to change.

```findings-json
{
  "command": "check-schema-drift",
  "commit": "<SHA from git rev-parse HEAD>",
  "checked_files": ["specification/schema/v1/event.schema.json", "specification/4-entity-types/event.md", "..."],
  "findings": [
    {
      "file": "specification/schema/v1/event.schema.json",
      "line": 42,
      "severity": "critical",
      "category": "field_presence",
      "message": "The specification documents `age` on a tally row; the schema lacks it and sets additionalProperties: false, so valid archives are rejected.",
      "fix": "Add `age` to the tally row's properties.",
      "validator_caught": false,
      "llm_only": true
    }
  ],
  "positive_notes": [
    "citation.schema.json: types and constraints match the specification"
  ],
  "summary": {
    "critical": 1,
    "major": 0,
    "minor": 0,
    "info": 0,
    "suppressed_as_duplicate_of_known_issue": 0
  }
}
```

If you run out of context before covering every schema, say which ones were not checked.

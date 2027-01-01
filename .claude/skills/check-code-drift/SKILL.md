---
name: check-code-drift
description: Detect semantic drift between the go-glx Go code, the JSON schemas and the specification that `make check-code-drift` cannot see
allowed-tools:
  - Read
  - Grep
  - Glob
  - Bash(git rev-parse:*)
  - Bash(git diff:*)
  - Bash(gh issue list:*)
  - Bash(grep:*)
  - Bash(rg:*)
  - Bash(make check-code-drift:*)
  - Bash(make check-drift-allowlist:*)
model: claude-opus-5-6
---

# check-code-drift

Identify drift between the GLX Go implementation and JSON schemas/specification. Emit one `findings-json` block per run, conforming to `.claude/skills/check-suite/findings.schema.json`. Severity levels follow `.claude/skills/check-suite/severity-rubric.md` — default to `info` when uncertain.

## Relationship to the deterministic checker

`make check-code-drift` (`tools/driftcheck`, #673) runs in CI and compares every entity, nested type and vocabulary type against its schema: missing/extra fields, yaml-tag mismatches, `omitempty`-vs-`required` mismatches, and type-family mismatches. Do not redo that comparison by hand. This skill covers what the tool does not decide: reference tags (section 1), special cases (section 2), validation drift (section 3), GEDCOM converter drift (section 4), and comments that contradict the schema. Both read the same allowlist.

## Step 0 — Capture run context

Before anything else, run:

```bash
git rev-parse HEAD
```

Record the short SHA. It goes in the `commit` field of the `findings-json` block.

## Step 1 — Scope (incremental by default, --full override)

Unless the user passes `--full`:

```bash
git diff --name-only origin/main...HEAD -- 'go-glx/*.go' 'glx/validator.go' 'specification/schema/v1/**/*.json' 'specification/4-entity-types/*.md'
```

Check only the entities/vocabularies touched by the changed files. If nothing is returned (clean branch or no relevant changes), fall back to full scope. With `--full`, always check every entity and vocabulary.

## Step 2 — Read allowlist

Read `.claude/drift-allowlist.yaml` (validated by `.claude/drift-allowlist.schema.json`). It is the single source of truth for known, per-symbol drift already triaged.

- If a finding's `file` and Go symbol match an allowlist entry, suppress it. Match on symbol identity, not exact string: an entry written as `GLXFile.ImportMetadata` matches a finding naming the field bare (`ImportMetadata`) or by yaml tag (`metadata`).
- `permanent: true` entries are by-design — treat them as not drift.
- Entries with `tracking_issue` are temporary deferrals — don't re-report; note the tracking issue.
- Do not invent allowlist entries. If a new exception seems warranted, report the drift and recommend adding an entry.

## Step 3 — Discover entity and vocabulary types dynamically

Read `go-glx/types.go`. Find the `GLXFile` struct. For every field of type `map[string]*X` where X is any struct, treat that as one type-to-check. The yaml tag on the `GLXFile` field is the schema property name; the pointee struct is the Go side. Do not use a hard-coded entity list — this auto-tracks every type added in the future.

The fields fall into three groups: entity maps (one struct each), vocabulary maps (all `*VocabularyEntry`), and property maps (all `*PropertyDefinition`).

## Step 4 — Run the deterministic checker

```bash
make check-code-drift
```

- **Clean:** structure is settled for every entity. Go on to step 5 for every entity in scope. A clean result never means an entity can be skipped: the drift this skill looks for is invisible to the tool.
- **Drift reported:** copy each finding into `findings-json` with its severity and line, `validator_caught: true` and `llm_only: false`. Then go on to step 5.
- **Cannot run:** record one `validator_unavailable` finding as described in `.claude/skills/check-suite/README.md`, then go on to step 5.

## Step 5 — Per-entity analysis

For each entity in scope, run the checks below against:
- The Go struct in `go-glx/types.go`
- The JSON schema (`specification/schema/v1/<entity>.schema.json`)
- The specification page (`specification/4-entity-types/<entity>.md`)
- The matching parts of `go-glx/validation*.go`
- The allowlist (from step 2)

With many entities in scope, use one read-only subagent per entity if the `Agent` tool is available, then merge and deduplicate their findings.

## Source of truth flow

```
Specification (*.md) → Schema (*.schema.json) → Go Code (types.go)
     SOURCE OF TRUTH         DERIVED FROM SPEC      DERIVED FROM SCHEMA
```

Frame struct/field drift as "the Go code needs to change to match the schema." Frame validation drift bidirectionally — both code and spec may need updates.

## What to check per entity

### 1. Reference types

- Reference fields must carry a `refType:"<target>"` struct tag.
- Two distinct reference patterns exist — apply the correct one:
  - **Entity ID pattern** (for `persons`, `events`, `places`, etc.): `^[a-zA-Z0-9-]{1,64}$` — hyphens allowed, no underscores, max 64 chars.
  - **Vocabulary key pattern** (for `event_types`, `participant_roles`, etc.): `^[a-zA-Z0-9_-]+$` — underscores also allowed, no length cap.
  Do not apply the entity-ID pattern to vocabulary `refType` targets, or vice versa.

### 2. Special cases

- **Assertion:** `property`/`participant` and `value`/`participant` are mutually exclusive, at least one of `sources`, `citations`, `media` is required, and `subject` accepts several entity types. Check that the schema, the Go validator and the spec page agree. Assertion has no `properties` map.
- **EntityRef:** exactly one field must be set. The schema enforces it via `oneOf`; `validateEntityRef` enforces it in Go.
- **VocabularyEntry:** one struct backs every type vocabulary, and its fields are the superset across all of them. YAML field order is load-bearing and guarded by `TestVocabularyEntryYAMLFieldOrder`.
- **PropertyDefinition:** `Temporal` and `MultiValue` are `*bool` by design (`nil` means omitted, which is distinct from `false`).
- **Vocabulary constants:** check `go-glx/constants.go` against the standard vocabularies.

### 3. Validation logic and constraints

**Two-layer validation architecture:**

Pass 1 — JSON schema validation (`glx/validator.go` → `ValidateGLXFileStructure`): enforces `required`, `minLength`/`minItems`/`minimum`/`maximum`, `allOf`/`anyOf`/`not`, `additionalProperties: false`, `pattern`, `format`.

Pass 2 — Go cross-reference validation (`go-glx/validation.go` → `archive.Validate()`): handles what JSON schema cannot:
1. Entity and vocabulary reference existence (does the referenced ID actually exist?)
2. Place hierarchy cycle detection
3. Property vocabulary and value type validation (one phase: `validateAllProperties` handles both)
4. Entity field format validation — dates, URIs, and other formats (broader than dates alone; handled by `validateEntityFieldFormats`)
5. Temporal property structure validation

Do NOT flag constraints already enforced by the JSON schema as missing from Go code. Only flag validation gaps where NEITHER layer covers a specification requirement.

Also check the reverse: validation logic in Go code not documented in the specification.

### 4. GEDCOM converter drift

The GEDCOM converter is the I/O boundary to external genealogy software — field drift causes silent round-trip data loss. Importer: `gedcom_<entity>.go`. Exporter: `gedcom_export_<entity>.go`. Exceptions:
- Person: `gedcom_individual.go` / `gedcom_export_person.go`
- Relationship: `gedcom_family.go` / `gedcom_export_family.go`
- Citation, Assertion, source-citation chains: `gedcom_evidence.go`
- Event: nested in Person/Relationship importers (no dedicated file)

Search all `go-glx/gedcom_*.go` (including helpers and `_test.go` goldens), case-insensitive:

- Renamed field: search for old name — any active read/write is drift.
- Removed field: search for field name — active read/write is drift; an `assert.NotEqual` or "should be skipped" guard assertion is the post-cleanup state, not drift.
- Added field: zero matches means the GEDCOM layer ignores the field. Some GLX fields legitimately have no GEDCOM tag — ask "is this intentionally not exported?"

## Step 6 — Drop findings already tracked

```bash
gh issue list -R genealogix/glx --state open --limit 1000 --json number,title --jq '.[] | "#\(.number) \(.title)"'
```

If an open issue already covers a finding, leave it out of `findings` and count it in `suppressed_as_duplicate_of_known_issue`.

## Calibration examples (true positive / true negative)

**True positive — critical:** A field was renamed in the schema and `types.go`, but `gedcom_export_<entity>.go` still writes the old property key. Exports silently lose the value. Report it.

**True positive — major:** The spec page says a value MUST satisfy a constraint that neither the JSON schema nor `go-glx/validation*.go` checks. Report it, citing the spec line.

**True negative — suppress:** `GLXFile.ImportMetadata` has Go name `ImportMetadata` but yaml tag `metadata`. This is in the allowlist as a permanent by-design difference. Do not report it.

**True negative — suppress:** `PropertyDefinition.Temporal` is `*bool` while the schema type is `boolean`. This is intentional tri-state semantics (see section 2). Do not report it as a type mismatch.

**Uncertain finding — default to info:** Go comment says "maximum 64 characters" but schema has no `maxLength` constraint visible in the excerpt you have. Without seeing the full schema, assign `info` rather than guessing `major`.

## Severity category table

Structural findings keep the severity `make check-code-drift` gave them, with category `field_presence`, `field_type`, `required_optional` or `yaml_tag`. For everything else:

| Category | Condition | Severity |
|---|---|---|
| `ref_type` | Missing `refType` tag on a reference field | major |
| `ref_type` | Wrong `refType` target (e.g., `persons` vs `events`) | critical |
| `gedcom_converter` | Removed schema field still read/written by `gedcom_*.go` — silent data loss | critical |
| `gedcom_converter` | Renamed schema field still read/written under old name | critical |
| `gedcom_converter` | Added schema field with zero `gedcom_*.go` references — verify intentionally not exported | info |
| `validation` | Spec requires constraint neither JSON schema nor Go enforces | major |
| `validation` | Go enforces constraint not documented in spec | minor |
| `documentation` | Go comment doesn't match schema description | info |

When uncertain about category or severity, use `info`. A false `critical` costs more reviewer trust than a missed `minor`.

## Output format

### Human-readable section

For each entity type, emit a brief section:

```
## [Entity Type]

No drift detected.

OR

Drift detected — see findings-json below.
```

Findings in the human-readable section should include severity, category, a one-sentence description, and a Fix line.

### Machine-readable findings-json block

At the end of your report, emit exactly one fenced code block with info-string `findings-json`. The block must be valid JSON conforming to `.claude/skills/check-suite/findings.schema.json`.

Every finding must have `file`, `line`, `severity`, `category`, `message`, `validator_caught`, `llm_only`, and `location`. The `location` object must include `go_line` and `schema_line` (integers or null). For a missing check, `file` and `line` point at the requirement nobody enforces. Drop any other finding you cannot assign a line number to. Validate the block against the schema before finishing.

```findings-json
{
  "command": "check-code-drift",
  "commit": "<7-char SHA from git rev-parse HEAD>",
  "checked_files": [
    "go-glx/types.go",
    "specification/schema/v1/person.schema.json",
    "..."
  ],
  "findings": [
    {
      "file": "go-glx/gedcom_export_place.go",
      "line": 42,
      "severity": "critical",
      "category": "gedcom_converter",
      "message": "Exporter still writes property `old_key`, which the schema renamed to `new_key`; the value is lost on export.",
      "fix": "Write `new_key` instead.",
      "validator_caught": false,
      "llm_only": true,
      "location": {
        "go_line": 42,
        "schema_line": 34
      }
    }
  ],
  "positive_notes": [
    "Person: every refType target matches its schema pattern."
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

If you run out of context before covering every entity, say in the report which ones were not checked.

## Notes

- Schema is the source of truth. Go code is updated to match it, not the reverse.
- Schemas are JSON Schema **2020-12** (#794): subschemas live under `$defs` (not draft-07 `definitions`), and property co-requirements use `dependentRequired` (not `dependencies`). Do not suggest draft-07 idioms or flag 2020-12 keywords as drift.
- Two-layer validation: JSON schema (pass 1) handles structural constraints; Go validator (pass 2) handles cross-references and semantic checks. Do not flag schema-covered constraints as missing from Go code.
- Internal fields (`validation *ValidationResult` in `GLXFile`) are expected to be absent from schemas.
- Comment differences are informational only.
- Check both directions: schema → Go (missing in Go) and Go → schema (not in schema, may need removal).

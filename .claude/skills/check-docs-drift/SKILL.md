---
name: check-docs-drift
description: Find places where the hand-written user docs under docs/ contradict the specification, schemas or CLI, beyond what CI already checks
allowed-tools:
  - Read
  - Grep
  - Glob
  - Bash(git rev-parse:*)
  - Bash(gh issue list:*)
  - Bash(make check-docs-snippets:*)
  - Bash(make check-links:*)
model: claude-opus-5-6
---

# check-docs-drift

Find drift between the hand-written user documentation and its sources of truth. Documentation is derived from the specification, the schemas and the code, so frame every finding as "documentation X needs to be updated because source Y says Z". Judge technical accuracy, not writing style.

Emit one `findings-json` block per run, conforming to `.claude/skills/check-suite/findings.schema.json`. Severity levels follow `.claude/skills/check-suite/severity-rubric.md`; use `info` when uncertain.

## What CI already checks

Do not redo these by hand:

| Check | Covers |
|---|---|
| `make check-docs-snippets` | Every YAML block under `docs/` (except `cli/`, `decisions/`, `gedcom-spec/` and `rfcs/`) passes `glx validate`, or is listed as an excerpt in `glx/docs_snippets_test.go`. Structure only: not cross-references or vocabulary values |
| `make check-links` | Internal links resolve and are relative `.md` paths. Not `#heading` anchors |
| `make docs-cli` + `docs-drift.yml` | `docs/cli/` matches the CLI's commands and flags |

## Step 1 — Scope

Run `git rev-parse HEAD` for the `commit` field.

Glob `docs/**/*.md`, drop the paths below, and add `glx/README.md`, which is published as the website's CLI page.

| Excluded | Reason |
|---|---|
| `docs/examples/**` | Owned by `check-examples` |
| `docs/cli/**` | Generated, checked by CI |
| `docs/decisions/**` | Historical records |
| `docs/rfcs/**` | Proposals: they describe fields and commands that do not exist yet |
| `docs/gedcom-spec/**` | External GEDCOM reference |

`specification/**`, including the glossary, belongs to `check-spec`.

`checked_files` lists every documentation file in scope plus every source-of-truth file you open.

## Step 2 — Run the deterministic checks

```bash
make check-docs-snippets
make check-links
```

- **Clean:** go on to step 3. A clean result never means a page can be skipped.
- **Failure:** report each one with `validator_caught: true` and `llm_only: false`, category `example_validation` or `cross_reference`, then go on.
- **Cannot run:** record one `validator_unavailable` finding as described in `.claude/skills/check-suite/README.md`, then go on.

## Step 3 — Read each page against its sources

**Entity fields.** Compare prose, tables and excerpts with `specification/4-entity-types/*.md`: field names, types, and required or optional.

**CLI.** The reference for commands and flags is `docs/cli/glx_<command>.md`. For each command shown or described, check that the command and flags exist, that defaults and described behavior match, and that sample output looks like what the command prints. Where the page does not settle a question, read the implementation in `glx/*_runner.go`. `glx <name>` for an unknown name can be a plugin (`docs/guides/cli-plugins.md`).

**Vocabularies.** Vocabulary names and values, including those inside YAML blocks, must exist in `specification/5-standard-vocabularies/`, unless the page presents them as custom.

**Links.** Check that `#heading` anchors match a heading in the target page.

**Navigation.** Every page in scope should be reachable from `website/.vitepress/config.js`.

## Step 4 — Drop findings already tracked

```bash
gh issue list -R genealogix/glx --state open --limit 1000 --json number,title --jq '.[] | "#\(.number) \(.title)"'
```

If an open issue already covers a finding, leave it out of `findings` and count it in `suppressed_as_duplicate_of_known_issue`.

## Categories

| Category | Default severity | Condition |
|---|---|---|
| `example_validation` | critical | `make check-docs-snippets` fails |
| `required_optional` | major | Doc and spec disagree on required or optional |
| `field_type` | major | Doc and spec disagree on a field's type |
| `field_presence` | major | Doc describes a field the spec does not have, or presents a complete field list that omits one |
| `cli_example` | major | Command or flag does not exist, or behaves differently from the doc |
| `vocabulary` | major | Vocabulary or value does not exist |
| `cross_reference` | minor | Broken link or anchor |
| `navigation` | minor | Page missing from the website navigation |
| `validator_unavailable` | info | A deterministic check could not run |
| `pedagogical` | info | Wording is misleading but technically accurate |

## Output

First a short human-readable report: the commit, the number of files checked, then each file with "No drift detected" or its findings with line numbers. End with exactly one `findings-json` block. Clean files go in `positive_notes`, not in `findings`.

```findings-json
{
  "command": "check-docs-drift",
  "commit": "<SHA from git rev-parse HEAD>",
  "checked_files": ["docs/quickstart.md", "docs/cli/glx_validate.md", "..."],
  "findings": [
    {
      "file": "docs/quickstart.md",
      "line": 42,
      "severity": "major",
      "category": "required_optional",
      "message": "Documentation says `name` is required; the specification says it is optional.",
      "fix": "Change 'required' to 'optional'.",
      "validator_caught": false,
      "llm_only": true
    }
  ],
  "positive_notes": [
    "docs/guides/best-practices.md: field names and types match the specification"
  ],
  "summary": {
    "critical": 0,
    "major": 1,
    "minor": 0,
    "info": 0,
    "suppressed_as_duplicate_of_known_issue": 2
  }
}
```

If you run out of context before covering every page, say which ones were not checked.

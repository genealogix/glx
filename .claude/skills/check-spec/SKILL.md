---
name: check-spec
description: Find places where the GLX specification contradicts itself, its vocabularies or its own claims about the tools, or can be read two ways, beyond what CI already checks
allowed-tools:
  - Read
  - Grep
  - Glob
  - Bash(git rev-parse:*)
  - Bash(gh issue list:*)
  - Bash(gh issue view:*)
  - Bash(make check-schemas:*)
  - Bash(make check-docs-snippets:*)
  - Bash(make check-links:*)
  - Bash(go run ./glx:*)
model: claude-opus-5-6
---

# check-spec

Read the specification as someone writing a second implementation from it. Find the places where they would get it wrong: two pages that disagree, an example that breaks the rule beside it, a rule with two readings, a claim that is no longer true. Judge correctness, not writing style.

Emit one `findings-json` block per run, conforming to `.claude/skills/check-suite/findings.schema.json`. Severity levels follow `.claude/skills/check-suite/severity-rubric.md`; use `info` when uncertain.

## What CI already checks

Do not redo these by hand:

| Check | Covers | Does not cover |
|---|---|---|
| `make check-docs-snippets` | Every YAML block in `specification/` is valid GLX, or a valid part of the entity its page describes | Vocabulary terms, property names, references between entities, misspelled fields of a vocabulary entry, and the blocks listed in `notEntitySnippets` (`glx/docs_snippets_test.go`) |
| `make check-schemas` | Every standard vocabulary `.glx` conforms to its schema | Whether `vocabularies.md` describes it correctly |
| `make check-links` | Links between files resolve | Heading anchors (`page.md#section`) |

These belong to other skills: the specification against the JSON schemas (`check-schema-drift`), the schemas against the Go types (`check-code-drift`), and everything in `docs/` (`check-docs-drift`, `check-examples`).

## Step 1 — Scope

Run `git rev-parse HEAD` for the `commit` field.

Glob `specification/**/*.md` (not `node_modules/`) and `specification/5-standard-vocabularies/*.glx`, so that new pages are included. Read all of them: a contradiction is only visible to someone who has read both sides. `checked_files` lists every file you open.

## Step 2 — Run the deterministic checks

```bash
make check-docs-snippets
make check-schemas
make check-links
```

- **Clean:** go on to step 3. A clean result never means a page can be skipped.
- **Failure:** report each one with `validator_caught: true` and `llm_only: false`, category `example_invalid`, `vocabulary` or `broken_reference`, then go on.
- **Cannot run:** record one `validator_unavailable` finding as described in `.claude/skills/check-suite/README.md`, then go on. `make check-schemas` needs `make deps-spec` once per clone.

## Step 3 — Read the specification

**Each page against itself.** The field tables, "Validation Rules", prose and examples must agree on what is required, which types and values are allowed, and what is an error or a warning. Each example must show what the text around it says it shows. Read the blocks in `notEntitySnippets` with care, because nothing validates them.

**Pages against each other.** The same rule is often stated on several pages. Collect every statement of it and compare them:

| Rule | Stated in |
|---|---|
| The participant object, its `role` and its `properties` | `event.md`, `relationship.md`, `assertion.md` |
| The forms a property value can take: simple, dated, list, with `fields` | `2-core-concepts.md`, `vocabularies.md`, `person.md`, the glossary |
| Which names an assertion's `property` can have | `2-core-concepts.md`, `assertion.md`, `vocabularies.md` |
| Repository, source, citation, assertion: which entity names which, and what is required | `2-core-concepts.md` and the four entity pages |
| Entity ID format and uniqueness | `3-archive-organization.md`, every entity page, the glossary |
| What is an error and what is a warning | `3-archive-organization.md`, `vocabularies.md`, every "Validation Rules" section |
| Date formats and calendars | `2-core-concepts.md`, and every page that has a date field |

The table is a start, not a limit.

**Vocabularies against the pages.** In `vocabularies.md`, `5-standard-vocabularies/README.md` and the entity pages, every standard term, property and GEDCOM tag must match the `.glx` file: its name, type, `applies_to`, `category`, `temporal` and `gedcom` value. A term in an example must exist unless the page presents it as custom. Report a term that a page leaves out only if the page says its list is complete.

**Claims about the tools.** Search for "Implementation status", "currently", "not yet", "tracked in" and links to issues. For each one, run `gh issue view <number>` and try the behaviour with `go run ./glx`, on an archive in a new directory outside the repository. A closed issue does not prove the claim is out of date, and an open one does not prove it is true.

**Glossary.** Each definition must match how the entity pages use the term, and must not describe something that was removed or renamed.

**Two readings.** Report a rule only if two careful readers could build implementations that disagree about the same archive. State both readings and an archive that tells them apart.

**Loose ends.** Check that heading anchors exist, that no "TODO" or "coming soon" is left, and that the version in `specification/README.md` is the newest release in `CHANGELOG.md`.

### Not findings

- A reference in one direction only. A citation names its source and the source does not name its citations; that is how GLX references work.
- Entity types that refer to each other in a circle, such as persons and events.
- A missing definition of "must", "should" and "may", or a choice between them, unless two statements of the same rule disagree. #1742 tracks this.
- A block that shows part of an entity, or repeats a key to show alternatives.
- Terms, properties and fields that a page presents as custom.

## Step 4 — Drop findings already tracked

```bash
gh issue list -R genealogix/glx --state open --limit 1000 --json number,title --jq '.[] | "#\(.number) \(.title)"'
```

If an open issue already covers a finding, leave it out of `findings` and count it in `suppressed_as_duplicate_of_known_issue`. Open the issue if its title alone does not settle it.

## Categories

| Category | Default severity | Condition |
|---|---|---|
| `internal_contradiction` | critical | Two statements disagree, and following one produces archives that the other rejects |
| `internal_contradiction` | major | Any other two statements that disagree |
| `ambiguous_language` | major | A rule has two readings that lead to different implementations |
| `example_invalid` | critical | `make check-docs-snippets` fails for a block in `specification/` |
| `example_invalid` | major | An example breaks a stated rule, or does not show what the text says |
| `vocabulary` | major | A page and a `.glx` file disagree, or an example uses a term that does not exist. Critical if `make check-schemas` fails |
| `stale_claim` | major | A claim about what the tools do is not true |
| `completeness` | major | An entity, field or rule is mentioned but defined nowhere, or a page has an unfinished section |
| `glossary` | major | A definition contradicts the entity pages |
| `glossary` | minor | A term the entity pages rely on has no entry |
| `broken_reference` | minor | A link or heading anchor does not resolve |
| `version` | minor | The version in `specification/README.md` is not the newest release |
| `validator_unavailable` | info | A deterministic check could not run |

## Output

First a short human-readable report: the commit, the number of files read, then the findings by severity. Quote both sides of a contradiction, with file and line. End with exactly one `findings-json` block. Pages and rules that hold up go in `positive_notes`, not in `findings`. `file` is the file that needs to change.

```findings-json
{
  "command": "check-spec",
  "commit": "<SHA from git rev-parse HEAD>",
  "checked_files": ["specification/2-core-concepts.md", "specification/4-entity-types/assertion.md", "..."],
  "findings": [
    {
      "file": "specification/4-entity-types/vocabularies.md",
      "line": 1656,
      "severity": "major",
      "category": "internal_contradiction",
      "message": "Lists `date`, `place` and `title` as the event fields an assertion can name; assertion.md line 626 also lists `type`.",
      "fix": "Add `type`.",
      "validator_caught": false,
      "llm_only": true
    }
  ],
  "positive_notes": [
    "The participant object is the same in event.md, relationship.md and assertion.md"
  ],
  "summary": {
    "critical": 0,
    "major": 1,
    "minor": 0,
    "info": 0,
    "suppressed_as_duplicate_of_known_issue": 0
  }
}
```

If you run out of context before reading every file, say which ones were not read.

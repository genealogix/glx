---
name: check-examples
description: Find places where the example archives in docs/examples/ contradict their READMEs, their own evidence or the specification, beyond what CI already checks
allowed-tools:
  - Read
  - Grep
  - Glob
  - Bash(git rev-parse:*)
  - Bash(gh issue list:*)
  - Bash(go test:*)
  - Bash(make check-docs-snippets:*)
model: claude-opus-5-6
---

# check-examples

People learn GLX by copying the archives in `docs/examples/`. Find what is wrong in them that a validator cannot see: a README that promises something the archive does not show, or facts that contradict each other. Judge accuracy, not writing style.

Emit one `findings-json` block per run, conforming to `.claude/skills/check-suite/findings.schema.json`. Severity levels follow `.claude/skills/check-suite/severity-rubric.md`; use `info` when uncertain.

## What CI already checks

Do not redo these by hand:

| Check | Covers |
|---|---|
| `TestExamplesValidation` (`glx/examples_test.go`) | Every example validates with no errors and no warnings: schema, vocabulary terms, entity references, date formats, unknown properties |
| `TestExampleVocabulariesMatchStandard` (`glx/example_vocabularies_test.go`) | Files in the examples' `vocabularies/` directories are identical to the standard ones. It does not read vocabularies written inside an archive file |
| `TestExampleArchivesRoundTrip` (`go-glx/example_archives_roundtrip_test.go`) | No field is lost when an example is read and written back |
| `make check-docs-snippets` | YAML blocks in the READMEs pass `glx validate`. Structure only: not that they match the archive |
| `make check-links`, `lychee.yml` | Internal links on pull requests, external links weekly |

Gaps to cover by reading:

- An assertion's `value` is not checked as a reference, so an assertion can name a place that does not exist.
- A media `uri` that points to a missing file is only a warning in `glx validate`, and no test fails on it. Glob for each local `uri`, relative to the archive root.
- Vocabularies written inside an archive file, as in `single-file/archive.glx`, are not compared with the standard ones. Step 3 does that.
- Nothing compares the counts in `westeros/README.md` with its archive, which is in another repository.

## Step 1 — Scope

Run `git rev-parse HEAD` for the `commit` field.

Glob `docs/examples/**`. Review `docs/examples/README.md` and every directory beside it. Skip the `vocabularies/` directories. A directory with only a README, such as `westeros/`, points to an archive in another repository: review the README alone, and report its counts as unchecked in one `info` finding, category `external_unchecked`. Counts that contradict each other within the README are still `readme_accuracy`.

`checked_files` lists every README and archive directory in scope plus every source-of-truth file you open.

## Step 2 — Run the deterministic checks

```bash
go test ./glx ./go-glx -run '^TestExample' -count=1
make check-docs-snippets
```

- **Clean:** go on to step 3. A clean result never means an example can be skipped.
- **Failure:** report each one with `validator_caught: true` and `llm_only: false`, category `example_validation` or `roundtrip_failure`, then go on.
- **Cannot run:** record one `validator_unavailable` finding as described in `.claude/skills/check-suite/README.md`, then go on.

## Step 3 — Read each example

Read the README and every `.glx` file of the example together.

**README against archive.** Every claim must hold: the features it says are shown, file lists and counts, names, dates, IDs, and YAML excerpts of the archive's files. Comments and `notes` in the `.glx` files make claims too ("all properties are backed by assertions"). So do statements about another example ("see X for conflicting evidence") and the descriptions in `docs/examples/README.md`; check them against that other example.

**Commands.** Commands must exist with the flags shown (`docs/cli/glx_<command>.md`), work from the directory the page implies, and print what the page says they print. Report manual instructions for something a command now does.

**Facts against each other.** Work these out, do not skim:

- Ages in a citation or transcription against the birth date and the date of the record.
- Whether a person was alive for each event, record and planned search that involves them.
- Each assertion's `value` against the event or property it is about and against the text of its citations. Different values are correct only when the assertion's `status` or `notes` say the evidence conflicts.
- Research log `conclusions` and `leads` against the searches and citations they rest on.

**Inline vocabularies.** When an archive file defines vocabularies itself, compare each term with the same term in `specification/5-standard-vocabularies/`. Report every field that is missing or has a different value, such as `rank`, `temporal`, `applies_to`, `category` or `gedcom`, in one finding per file. Leaving out whole terms is fine, and so is different wording in a `label` or `description`.

**Sources.** Repositories and record collections must be real, and the record must be one a researcher could open. For example, US census schedules are closed for 72 years. A fictional person's entry in a real collection is expected.

**Purpose.** The archive must show what its name and README say it teaches, in full. Do not report a feature that an example never claims to show.

Do not report entity ID style: `specification/3-archive-organization.md` allows descriptive, random and sequential IDs. Do not report standard `properties` such as `name`, `sex` or `occupation`: that is where the specification puts them.

## Step 4 — Drop findings already tracked

```bash
gh issue list -R genealogix/glx --state open --limit 1000 --json number,title --jq '.[] | "#\(.number) \(.title)"'
```

If an open issue already covers a finding, leave it out of `findings` and count it in `suppressed_as_duplicate_of_known_issue`.

## Categories

| Category | Default severity | Condition |
|---|---|---|
| `example_validation` | critical | An example test other than the round trip, or `make check-docs-snippets`, fails |
| `roundtrip_failure` | critical | `TestExampleArchivesRoundTrip` fails |
| `pedagogical` | major | The example does not show what its name or README says it teaches |
| `cli_example` | major | A command does not exist, does not work as shown, or behaves differently |
| `fact_conflict` | minor | Facts in the archive contradict each other or are impossible |
| `source_realism` | minor | The repository or collection does not exist, or the record is not open to researchers |
| `vocabulary_drift` | minor | A term in an inline vocabulary lacks a field of the standard term or gives it a different value |
| `readme_accuracy` | minor | Any other claim that does not match the archive |
| `external_unchecked` | info | A claim depends on an archive in another repository, so it was not checked |
| `validator_unavailable` | info | A deterministic check could not run |

## Output

First a short human-readable report: the commit, then each example with "No problems found" or its findings with line numbers. End with exactly one `findings-json` block. Clean examples go in `positive_notes`, not in `findings`.

```findings-json
{
  "command": "check-examples",
  "commit": "<SHA from git rev-parse HEAD>",
  "checked_files": ["docs/examples/README.md", "docs/examples/basic-family", "..."],
  "findings": [
    {
      "file": "docs/examples/basic-family/citations/citation-census.glx",
      "line": 7,
      "severity": "minor",
      "category": "fact_conflict",
      "message": "The 1880 census transcription gives age 5, but the birth event is dated 1878.",
      "fix": "Change the age to 2.",
      "validator_caught": false,
      "llm_only": true
    }
  ],
  "positive_notes": [
    "docs/examples/minimal: README matches the archive"
  ],
  "summary": {
    "critical": 0,
    "major": 0,
    "minor": 1,
    "info": 0,
    "suppressed_as_duplicate_of_known_issue": 0
  }
}
```

If you run out of context before covering every example, say which ones were not checked.

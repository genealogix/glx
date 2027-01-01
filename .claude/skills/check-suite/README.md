# `check-*` drift skill suite

Shared files for the five `check-*` skills. Each skill looks for drift that the deterministic checks in `make check` cannot see.

| Skill | Compares |
|-------|----------|
| [check-spec](../check-spec/SKILL.md) | The specification with itself |
| [check-schema-drift](../check-schema-drift/SKILL.md) | The JSON schemas with the specification |
| [check-code-drift](../check-code-drift/SKILL.md) | The Go code with the schemas and the specification |
| [check-docs-drift](../check-docs-drift/SKILL.md) | The user docs with the specification, schemas and CLI |
| [check-examples](../check-examples/SKILL.md) | The example archives with their READMEs and the specification |

No LLM runs in CI. Run a skill locally, and when one keeps finding the same kind of drift, move that check into a deterministic tool.

## Shared files

- **`findings.schema.json`**: the shape of the `findings-json` block that ends every report. Nothing reads these blocks automatically yet; #796 proposes to.
- **`severity-rubric.md`**: what `critical`, `major`, `minor` and `info` mean.

Skills refer to these two files instead of repeating them. Two things are left to each skill:

- `category` is a free-form string. Each `SKILL.md` lists its own categories and their default severity.
- `location` (`go_line`/`schema_line`) is optional. Only `check-code-drift` uses it.

## Conventions

- **`validator_caught` and `llm_only` are opposites.** Exactly one is `true`; the schema enforces it.
- **A check that cannot run** (a missing tool or dependency) is one `validator_unavailable` finding with severity `info`, `validator_caught: false` and `llm_only: true`. No validator caught anything, and the schema has no third choice.
- **A clean check goes in `positive_notes`**, not in `findings`.
- **Drift that an open issue already tracks is left out of `findings`** and counted in `suppressed_as_duplicate_of_known_issue`.

## Frontmatter

Each `SKILL.md` has a `model:` and an `allowed-tools:` list. Per the [skills reference](https://code.claude.com/docs/en/skills), running a skill as `/check-<name>` at the start of a message uses its `model:` for that turn, while a run Claude starts itself keeps the session's model. Keep the pin on a current model: an old one downgrades every direct run. `allowed-tools` approves the listed tools without a prompt. It does not block the others.

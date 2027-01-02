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

Skills refer to these two files instead of repeating them. `category` is a free-form string: each `SKILL.md` lists its own categories and their default severity.

## Conventions

- **A check that cannot run** (a missing tool or dependency) is one `validator_unavailable` finding with severity `info` and `validator_caught: false`.
- **A clean check goes in `positive_notes`**, not in `findings`.
- **Drift that an open issue already tracks is left out of `findings`** and its issue number is listed in `suppressed_issues`.

## Frontmatter

Each `SKILL.md` has a `model:` and an `allowed-tools:` list. Per the [skills reference](https://code.claude.com/docs/en/skills), running a skill as `/check-<name>` at the start of a message uses its `model:` for that turn, while a run Claude starts itself keeps the session's model. Keep the pin on a current model: an old one downgrades every direct run. `allowed-tools` approves the listed tools without a prompt. It does not block the others.

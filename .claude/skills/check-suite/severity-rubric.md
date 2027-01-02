# Severity rubric

What the four levels mean in the five `check-*` skills and in `tools/driftcheck`. Each `SKILL.md` has a table that gives its own categories a default level.

| Level | Meaning | Examples |
|-------|---------|----------|
| **critical** | Valid data is rejected, or data is lost or corrupted. | The specification has a field that a schema with `additionalProperties: false` lacks. A schema requires a field that the specification says is optional. A GEDCOM export drops a value. |
| **major** | Users or tools are misled, or a documented contract is broken, but no data is lost. | The docs describe a command that was removed. A CLI or YAML example does not work. Validation enforces a rule that the specification does not state. An optional Go field has no `omitempty`. |
| **minor** | Worth fixing, safe to defer. | A broken link or heading anchor. A page missing from the website navigation. |
| **info** | Nothing to fix yet: a harmless difference, a check that could not run, or a finding you could not confirm. | A Go comment worded differently from the schema description. |

- **When uncertain, use `info`**, and say in `message` what would settle it. A false `critical` costs more trust than a missed `minor`.
- **Who found it does not change the level.** Report what a deterministic check already caught at the same level, with `validator_caught: true`.
- **`make check-code-drift` fails on `critical` and `major`.**

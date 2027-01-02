# `tools/refcheck` — changelog reference-integrity gate

The reference check of the [`/compact-changelog`](../../.claude/skills/compact-changelog/SKILL.md)
skill (#1608). It compares the `#NNN` issue/PR references in a changelog section
before and after a consolidation rewrite, and fails when the rewrite drops,
swaps or invents one:

- **forward (#855):** every reference in `R_pre − R_drop` must appear in the
  rewrite;
- **reverse (#965):** `(R_post − R_pre) − R_add` must be empty.

`R_drop` is the set of references that left with entries removed in full (a
self-cancelling pair); `R_add` is the set of additions the user approved.

## Usage

```bash
go run ./tools/refcheck <before.md> <after.md> [--drop <refs>] [--add <refs>] [--apply]

go run ./tools/refcheck .changes/0.0.0-beta.13.md .changes/0.0.0-beta.13.md.proposed \
  --drop 700,701 --apply
```

References are passed as bare numbers or quoted (`--drop 700,701`,
`--drop '#700 #701'`): an unquoted `#700` on a shell command line is a comment.

With `--apply`, `<after.md>` is moved over `<before.md>` only when both checks
pass, so a failed check can never leave a half-checked rewrite in place.

| Exit | Meaning |
| --- | --- |
| 0 | Every expected reference preserved, none invented (and, with `--apply`, the rewrite applied) |
| 1 | A reference was dropped or invented; each prints as `DROPPED #N` / `INVENTED #N` with its line. Nothing is written |
| 2 | Misuse: wrong arguments, an unreadable file, a `--drop` the original never carried, an `--add` it already carried |

Under `go run`, every non-zero status reaches the shell as 1 (`go run` prints
`exit status 2` and exits 1), so callers that go through `go run`, like the
skill, tell a failed check from misuse by the output: `DROPPED` / `INVENTED`
lines versus a `refcheck:` line.

The last line of the check's output is the summary the skill quotes, e.g.
`12/12 preserved, 0 invented, 2 dropped on purpose (#700, #701)`.

## Why a Go tool

The check used to be about 45 lines of prose and `grep` / `sort` / `comm` /
`cp` / `[ -s ]` snippets the agent ran step by step. That had no tests, depended
on Git Bash for `${TMPDIR:-/tmp}` and `comm` on Windows, and needed seven
`Bash(...)` allowances, some of which prompted on every run. The semantics are
unchanged; only where the check runs moved.

## Tests

`go test ./tools/refcheck/` covers extraction, both directions of the check,
declared drops and approved additions, `--apply` (moves on pass, leaves both
files alone on failure), misuse, and every committed `.changes/<version>.md`
checked against itself.

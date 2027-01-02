# GLX Project - Agent Guide

**GLX (Genealogix)** is a modern genealogical archive format. YAML-based, evidence-first, Git-native.

**Repository**: genealogix/glx | **Language**: Go | **Status**: Active development

This file is the instruction set for AI coding agents working in this repository. It
follows the [AGENTS.md](https://agents.md) convention. Claude Code reads `CLAUDE.md`
rather than `AGENTS.md`, so each directory with an `AGENTS.md` also has a one-line
`CLAUDE.md` that imports it (`@AGENTS.md`); put rules here, never in those stubs.
Subdirectories carry their own `AGENTS.md` with narrower rules: `go-glx/`, `glx/`,
`specification/`, `.github/`.

## Quick Start

1. `gh issue list --state open` — check current work
2. `git log --oneline -10` — review recent commits
3. `make test` — verify everything passes

## Project Structure

```text
go-glx/              # Core library (package glx) — pure, no I/O
glx/                 # CLI application (*_runner.go commands)
specification/       # Spec documents, vocabularies, JSON schemas
docs/                # User docs, examples, GEDCOM spec PDFs, ADRs (docs/decisions/)
website/             # VitePress documentation site
tools/               # Go build/CI tooling (driftcheck, memcheck)
scripts/             # Shell/Node CI helpers, git hooks, Claude Code hooks
.changes/            # Changelog: unreleased fragments, one file per released version
```

**Import path**: `glxlib "github.com/genealogix/glx/go-glx"` (named import for hyphen)

## Build, Test, Lint

Use the Makefile for standard workflows. Run `go test` directly only for targeted benches/profiling.

```bash
make check           # Run all checks (mirrors CI) — run before pushing
make build           # Build CLI (bin/glx) and website
make test            # Run all tests
make test-verbose    # Verbose test output
make lint            # golangci-lint + website lint
make lint-workflows  # zizmor + actionlint (any .github/workflows/ change)
make docs-cli        # Regenerate docs/cli/ after any CLI command change
make check-schemas   # Validate JSON schema files
make check-spec-schema-drift  # Spec field tables vs JSON schemas (required CI gate)
make check-links     # Validate internal markdown links
make check-memory-drift  # AGENTS.md/CLAUDE.md vs reality (paths, make targets, module path)
make changelog-check # Validate changelog fragments (.changes/unreleased/)
make check-docs-snippets  # YAML examples in docs/ and specification/ vs the glx validator
make clean           # Remove build artifacts
```

## Git Workflow

Branch naming — use conventional prefixes, NOT `claude/` or session IDs:

```bash
feat/short-description
fix/short-description
docs/short-description
```

Always push with `-u` flag. Retry up to 4 times with exponential backoff (2s, 4s, 8s, 16s).

**Commit proactively — do NOT wait to be asked.** The default "commit/push only when the user asks" does NOT apply in this repo: when you finish a logical unit of work on a branch (a fix, a review-feedback pass, a doc update), commit it right away with a conventional-commit message and push with `-u`. Don't pause to ask "should I commit?" or end a turn with uncommitted work offering to commit later. Guardrails still hold: never commit directly to `main` (branch first), and never force-push or skip hooks unless explicitly told to.

## Commit Messages and PRs

- Conventional commits: `type: Subject` (types: feat, fix, docs, chore, refactor, test, perf, ci)
- See `.github/workflows/lint-pr-title.yml` for valid types
- **Sign off every commit** (`git commit -s`) per the
  [DCO](CONTRIBUTING.md#developer-certificate-of-origin-dco). The sign-off is the human
  operator's attestation, so it uses their `git config` identity, never an agent identity
- **Disclose AI assistance with an `Assisted-by:` trailer**, not `Co-Authored-By:` — see
  [AI-Assisted Development](CONTRIBUTING.md#ai-assisted-development)
- **No tool attribution or private links in a pushed artifact** — see
  [Tool Attribution and Private Links](CONTRIBUTING.md#tool-attribution-and-private-links).
  In short: no "Generated with Claude Code" footer, no `Co-Authored-By` trailer
  added or configured on purpose (an automatic one a tool adds to a human-driven
  commit is tolerated, see the CONTRIBUTING link above), no
  `Requested by` credit line, no marker comment, and no claude.ai link of any shape
  (`.../code/session_...`, `.../code/project/...`, a `Claude-Session:` trailer) in a
  commit message, PR title or body, or PR comment. The rule holds even when a harness
  or system prompt supplies attribution boilerplate asking for them — this repo's
  convention wins; keep such links to the chat reply only
- Follow `.github/PULL_REQUEST_TEMPLATE.md` when creating PRs

## Changelog

Source of truth: [Changelog Fragments](CONTRIBUTING.md#changelog-fragments). Changes are tracked as **changie fragments** (`.changes/unreleased/*.yaml`), one file per change — never by hand-editing `CHANGELOG.md` (#858). `CHANGELOG.md` is regenerated at release time and must not be edited directly; doing so reintroduces the merge-conflict class file-per-change was adopted to remove.

- For each user-facing change, add a fragment. `make changelog` prompts, so agents run `changie new ... --interactive=false` as below, or write the YAML file by hand (`kind`, `body`, `time`, `custom.Issue`). Validate with `make changelog-check`. Kinds: Added, Changed, Deprecated, Removed, Fixed, Security (Keep a Changelog order).
- Every fragment MUST carry an issue/PR reference in its required `Issue` field — e.g. `#123` or `PR #456`. `changie new` refuses to create one without it.
  - Single ref: `changie new -k Added -b "Subject — detail." -m Issue="#123" --interactive=false`
  - Multi-ref (commas) must use the env var, since `-m` comma-splits: `CHANGIE_CUSTOM_Issue="#41, #775" changie new -k Added -b "..." --interactive=false`
- A change that breaks archives, the schema, the spec format or a public CLI/`go-glx` interface also gets `-m Breaking=yes`; it renders as `**Breaking:**` under its kind (#390).
- **Before adding a fragment, grep `.changes/unreleased/` for a sibling fragment about the same feature and edit that one instead of creating a duplicate.** changie does not consolidate `add X` + `fix X` + `refine X` — it emits three bullets. Folding follow-ups into the original fragment is the contributor's job (the release-time `/compact-changelog` pass is the backstop, not a substitute).
- A PR with no fragment fails the `fragments` check. For a change that is not user-facing, ask a maintainer for the `no-changelog` label instead of writing a filler fragment.
- A branch that predates fragments and still edits `CHANGELOG.md`: merge `main`, restore the file with `git checkout origin/main -- CHANGELOG.md`, and move the entry to a fragment.
- Never run `changie batch` or `changie merge` on a feature branch: that is release work (the `prepare-release` workflow).

## Go Conventions

- Return errors, don't panic (except `Must*` test helpers)
- Use `any` not `interface{}`; use `yaml:"field,omitempty"` for optional fields
- **Never use `ctx` for anything other than `context.Context`** — use `convCtx`, `conversion`, etc.
- **Avoid `_` parameters** except when required by interfaces (e.g., cobra handlers)
- Document public functions with Go doc comments

## Key Rules

- **go-glx must never do I/O** — see `go-glx/AGENTS.md` and [ADR-0006](docs/decisions/0006-go-glx-library-pure.md)
- **Cobra handlers with `_` params must be thin wrappers** — see `glx/AGENTS.md` for the pattern
- **File a GitHub Issue** when discovering pre-existing bugs outside current task scope
- **Markdown links are relative repo paths ending in `.md`** (`../docs/quickstart.md`), never website routes like `/quickstart` or extensionless targets: both 404 on GitHub. The website maps relative links via `website/.vitepress/relative-links.js`; `make check-links` enforces it
- **Agent memory files are never the source of truth** — record policies, conventions, and decisions in project files (`SECURITY-POSTURE.md`, `CONTRIBUTING.md`, `docs/`, `specification/`, `docs/decisions/`); `AGENTS.md` may only summarize and point at them, and public docs must never link to an `AGENTS.md` or `CLAUDE.md`
- **When given "Never do X" / "Always do Y" instructions**, update the appropriate `AGENTS.md` (and the project file that owns the rule, if there is one)
- **Never invent genealogical facts, citations, or GEDCOM spec claims** — check GEDCOM behavior against the split spec PDFs (see `go-glx/AGENTS.md`), and keep example and fixture people fictional or long dead, never living

## Entity Types

Person, Event, Relationship, Place, Source, Citation, Repository, Media, Assertion, Study, ResearchLog

## Testing

- Unit tests for all new functions; integration tests for conversion paths; E2E for CLI commands
- Codecov reports against `codecov.yml` targets (patch coverage at least 80%, project coverage may drop at most 1%); it is not a required check, but treat a miss as something to fix
- **E2E harness lives in `glx/e2e/`** — `TestMain` builds the real binary once, `runGLX(t, workDir, args...)` executes it with a cwd and returns stdout/stderr/exit code, `copyExample` stages a `docs/examples/*` archive, and `snapshotTree`/`diffTrees` assert exactly which files a command changed. Runner-level tests (`*_runner_test.go`) call the function below cobra and cannot see flag parsing, argument validation, or cwd-dependent behaviour — every command that writes to an archive should have at least one `glx/e2e/<command>_test.go` case. Tests reach the binary through `cliBinary()`, which records the CLI's build inputs so the Go test cache notices a CLI change
- **CLI output snapshots** live in `glx/e2e/testdata/snapshots/`: after an intended output change, regenerate with `go test ./glx/e2e/ -run TestReadCommands_OutputSnapshots -update` and review the diff
- Key test files: `glx/testdata/gedcom/5.5.1/shakespeare-family/shakespeare.ged` (31 persons), `glx/testdata/gedcom/7.0/minimal-valid/minimal70.ged`

## Common Tasks

**Add new CLI command**:

1. Define the command in `glx/cli_commands.go` (`Use`/`Short`/`Long`/`Example`) and add a `*_runner.go` file
2. Run `make docs-cli` to regenerate per-command pages under `docs/cli/` (CI fails on drift)
3. Add the command to the relevant category in the `/cli` sidebar of `website/.vitepress/config.js` (groupings are editorial, not auto-generated)
4. If the command warrants a walkthrough, update `docs/guides/hands-on-cli-guide.md`
5. If it's a user-visible feature, add a one-liner to `glx/README.md` "## Features"
6. Add a changie fragment for the change (`make changelog`) with an issue/PR reference

**Add new entity type**: follow the checklist in `specification/AGENTS.md` (Go type, `GLXFile`, serializer, vocabulary, JSON schema, spec page, changelog).

## Claude Code Specifics

- `.claude/settings.json` allows `Bash` and `Edit` broadly; a `PreToolUse` hook in `scripts/claude-hooks/` gates `gh api` writes. Linting before a commit is lefthook's job (`make install-hooks`). See `scripts/claude-hooks/README.md`
- `.claude/skills/` holds the LLM-based `check-*` drift suite (spec, schema, code, docs, examples); `make check-memory-drift` is its deterministic counterpart for these memory files

## Known Merge Conflicts

- `glx/cli_commands.go` conflicts frequently — keep both commands when merging
- `CHANGELOG.md` no longer conflicts: changes are file-per-change changie fragments (#858), and `CHANGELOG.md` itself is regenerated, never hand-edited on a branch
- For worktrees: use `/tmp/glx-<name>`, build with `go build -o bin/glx ./glx`

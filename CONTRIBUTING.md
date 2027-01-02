---
title: Contributing Guide
description: How to contribute to GENEALOGIX - for genealogists, developers, and everyone
layout: doc
---

# Contributing to GENEALOGIX

Thank you for your interest in contributing to GENEALOGIX! Whether you're a genealogist, developer, or both, we welcome contributions of all kinds.

## Table of Contents

- [How Can I Contribute?](#how-can-i-contribute)
- [Development Environment Setup](#development-environment-setup)
- [Development Workflow](#development-workflow)
- [Testing](#testing)
- [Documentation Standards](#documentation-standards)
- [Submitting Changes](#submitting-changes)
- [Contributor Path](#contributor-path)
- [Developer Certificate of Origin (DCO)](#developer-certificate-of-origin-dco)
- [Proposing Major Changes](#proposing-major-changes)
- [Architecture Decision Records (ADRs)](#architecture-decision-records-adrs)
- [AI-Generated Contributions](#ai-generated-contributions)
- [Code of Conduct](#code-of-conduct)
- [Security](#security)

## How Can I Contribute?

### For Genealogists

- **Improve Examples**: Add real-world genealogy scenarios
- **Documentation**: Clarify genealogical concepts and best practices
- **Test Cases**: Contribute edge cases from your research experience
- **Use Case Reports**: Share how GENEALOGIX works (or doesn't) for your needs

### For Developers

- **Bug Fixes**: Fix issues in the CLI tool or validation logic
- **New Features**: Implement accepted proposals from GitHub issues
- **Performance**: Optimize validation speed and memory usage
- **Tooling**: Build integrations, converters, or utilities

### For Everyone

- **Bug Reports**: Use our [bug report template](https://github.com/genealogix/glx/issues/new?template=bug_report.yml)
- **Feature Requests**: Use our [feature request template](https://github.com/genealogix/glx/issues/new?template=feature_request.yml)
- **Documentation**: Fix typos, improve clarity, add examples
- **Community Support**: Help others in [Discussions](https://github.com/genealogix/glx/discussions)

### Good First Issues

Browse issues labeled [`good first issue`](https://github.com/genealogix/glx/issues?q=is%3Aissue+is%3Aopen+label%3A%22good+first+issue%22) for beginner-friendly tasks.

What to expect when you pick one up:

- Each `good first issue` has clear acceptance criteria in the issue body. If something is ambiguous, comment on the issue before you start.
- Maintainers respond to questions in issue comments as bandwidth allows — ask before sinking time into a large change.
- First PRs typically receive substantive review feedback (see [Review Process](#review-process) for response time).

## Development Environment Setup

### Prerequisites

- **Go** ([install](https://golang.org/doc/install)) — use the version in `go.mod`.
- **Git** ([install](https://git-scm.com/downloads))
- **Node.js** — use the version in `.node-version`; it matches CI for the website, browser converter, and schema validation.

### Dev Container

The easiest way to get started is with the included [Dev Container](https://containers.dev/):

```bash
# VS Code: Install the "Dev Containers" extension, then:
# Ctrl+Shift+P → "Dev Containers: Reopen in Container"

# GitHub Codespaces: Click "Code" → "Codespaces" → "Create codespace on main"
```

The container provides Go 1.27, Node.js 26, GitHub CLI, and the version of golangci-lint pinned by the repo. Go can download the toolchain required by `go.mod` if it is newer than the base image. Setup downloads the Go modules for the root module and `ci-tools/go.mod` and installs the website and schema dependencies from their lockfiles. It installs the Git hooks with lefthook once the workspace is ready.

```bash
make build && make test
npm run dev --prefix website
```

Use **GLX docs and converter (VitePress)** in the Ports panel (5173) for the website. To preview an archive with `bin/glx serve`, use **GLX archive viewer** (8080). Keep archive previews private.

After switching branches, run `make install-deps` if dependency files changed (it runs `npm ci`, which deletes and reinstalls `node_modules` and fails if a `package-lock.json` is out of sync with its `package.json`; run `npm install` in that directory to update the lockfile first), or `bash .devcontainer/install-tools.sh` if `.golangci-lint-version` changed. To run the browser tests, first install Chromium and its system dependencies with `cd website && npx playwright install --with-deps chromium`, then run `npm run test:converter` from `website/`.

Release-only tools such as [GoReleaser](https://goreleaser.com/install/) and [Syft](https://github.com/anchore/syft#installation) are not installed; add them only if running `make release-snapshot`.

### Manual Setup

```bash
# Fork and clone
git clone https://github.com/YOUR_USERNAME/glx.git
cd glx
git remote add upstream https://github.com/genealogix/glx.git

# Install dependencies (npm ci: reinstalls node_modules from the lockfiles)
make install-deps

# Build and verify
make build
./bin/glx --help

# Run tests
make test

# Validate the schemas
make check-schemas
```

### Pre-Commit Hooks (Recommended)

Install [lefthook](https://lefthook.dev/) to run lint checks on staged files
before each commit:

```bash
make install-hooks
```

Both jobs lint the staged content, not the working copy, with the settings CI
uses (scripts in `scripts/hooks/`):

- When Go files are staged, `golangci-lint` runs on the packages your branch
  changes and reports issues new since the branch point with `origin/main`,
  mirroring CI's `only-new-issues: true`. It requires the version pinned in
  `.golangci-lint-version` and tells you how to install it if yours differs.
- When `.js`, `.mjs`, `.cjs` or `.vue` files under `website/` are staged,
  `eslint` runs on them with `--max-warnings 0`, like `npm run lint`. Run
  `make install-deps` first so `website/node_modules` exists.

Skip the hooks for one commit with `git commit --no-verify`, which works in
every shell. `LEFTHOOK=0 git commit ...` also works in a POSIX shell (in
PowerShell, set `$env:LEFTHOOK=0` and clear it afterwards with
`Remove-Item Env:LEFTHOOK`).

### Makefile Reference

| Target | Description |
|--------|-------------|
| `make install-deps` | Install Go modules and npm packages |
| `make install-hooks` | Install lefthook pre-commit hooks (one-time) |
| `make test` | Run all tests |
| `make test-verbose` | Run tests with verbose output |
| `make test-coverage` | Run tests with coverage report |
| `make lint` | Run Go and website linters |
| `make lint-fix` | Run linters with auto-fix |
| `make fmt` | Format Go and website code |
| `make vulncheck` | Run govulncheck (pinned via ci-tools/go.mod) |
| `make build` | Build CLI and website |
| `make build-cli` | Build just the `glx` binary to `bin/` |
| `make check-schemas` | Validate JSON schema files |
| `make check-links` | Validate internal markdown links |
| `make release-snapshot` | Build cross-platform binaries locally |
| `make clean` | Remove build artifacts |

## Development Workflow

### Fork and Direct-Push

**External contributors** use the fork workflow:

```bash
git fetch upstream
git checkout main
git merge upstream/main
git checkout -b feat/my-feature
# ... make changes ...
git push origin feat/my-feature
# Open PR from your fork
```

**Org members** can push branches directly:

```bash
git checkout main
git pull
git checkout -b feat/my-feature
# ... make changes ...
git push -u origin feat/my-feature
# Open PR
```

### Branch Naming

Use conventional prefixes:

```text
feat/short-description
fix/short-description
docs/short-description
chore/short-description
```

### Commit Messages

Follow [Conventional Commits](https://www.conventionalcommits.org/). Valid types: `feat`, `fix`, `docs`, `chore`, `refactor`, `test`, `perf`, `ci`.

```text
feat: Add GEDCOM 7.0 EXID support
fix: Handle nil map in merge
docs: Update quickstart guide
```

Every commit must also carry a `Signed-off-by` trailer — see [Developer Certificate of Origin (DCO)](#developer-certificate-of-origin-dco) for how to add one and what you're attesting to.

## Testing

Prefer using the Makefile to run tests for consistency. `go test` directly is fine for targeted runs.

```bash
make test              # Run all tests
make test-verbose      # Verbose output
make test-coverage     # Coverage report
make check-schemas     # Validate JSON schemas
```

### Writing Tests

- Unit tests for all new functions
- Integration tests for full conversion paths
- E2E tests for CLI commands
- Test files live alongside source: `foo.go` → `foo_test.go`
- GEDCOM test files: `glx/testdata/gedcom/`
- Validation test fixtures: `glx/testdata/valid/` and `glx/testdata/invalid/`

### Coverage

CI uploads coverage to [Codecov](https://codecov.io/gh/genealogix/glx) on every PR and push to `main`. Two checks gate merges:

- **Project coverage** must not drop more than 1% from the current baseline.
- **Patch coverage** (lines changed by the PR) must be at least **80%** covered.

Run `make test-coverage` locally to preview the total project coverage before pushing (the patch number is computed by Codecov from the PR diff and isn't reproducible locally).

### CI Checks

Every PR runs these checks automatically:

| Check | What it does |
|-------|--------------|
| **CI / test-conformance** | Go tests for `glx/` and `go-glx/` packages |
| **codecov/project**, **codecov/patch** | Project coverage may drop by at most 1%; patch coverage (new code) must be ≥80% |
| **CI / validate-schemas** | JSON schema validation |
| **CI / validate-examples** | All example archives pass `glx validate` |
| **Lint Markdown / markdownlint-cli2** | Structural markdown validation for `specification/`, `docs/`, root `*.md` |
| **Lint Website / eslint** | eslint over `website/.vitepress` JS/Vue (the website half of `make lint`) |
| **Security** | gosec, govulncheck, and npm audit |
| **Workflow Lint / zizmor**, **Workflow Lint / actionlint** | Security and correctness analysis of GitHub Actions workflows; runs only when a PR touches `.github/workflows/`, `.github/dependabot.yml` or the tools' pins. Run locally with `make lint-workflows` |
| **lint-pr-title** | PR title follows conventional commits format |
| **dependency-review** | Blocks PRs introducing vulnerable dependencies |

All checks must pass before merge.

## Documentation Standards

### Writing Style

- **Specification docs**: Clear, precise, professional language. Define technical terms on first use.
- **User docs**: Friendly, step-by-step instructions with real-world examples.

### Internal Links

Link between markdown files with relative repository paths that include the `.md` extension. That is the form GitHub renders; the website maps the same links through its rewrites table (`website/.vitepress/relative-links.js`), so one form serves both.

- Good: `[Person Entity](4-entity-types/person.md)`, `[Quickstart](../docs/quickstart.md)`
- Bad: `[Person Entity](4-entity-types/person)` (GitHub does not append `.md`)
- Bad: `[Quickstart](/quickstart)` (a website route; on GitHub it resolves to `github.com/quickstart`)

`make check-links` enforces this for `specification/`, `docs/`, the root `*.md` files and `.github/SUPPORT.md`. Absolute routes are fine in `website/` itself, which is never read on GitHub.

### Markdown Linting

Markdown is validated by [markdownlint-cli2](https://github.com/DavidAnson/markdownlint-cli2) in CI (see `Lint Markdown` above). The configuration lives in `.markdownlint-cli2.jsonc` at the repo root. Run it locally before pushing:

```bash
npx --yes markdownlint-cli2
# auto-fix what can be fixed (whitespace, blank-line rules):
npx --yes markdownlint-cli2 --fix
```

### Genealogical Standards

- Follow [Genealogical Proof Standard](https://www.bcgcertification.org/resources/standard.html) terminology
- Citation standards per [Evidence Explained](https://www.evidenceexplained.com/)
- Dates in ISO 8601 (YYYY-MM-DD) or documented historical variations
- Use historical place names with modern equivalents

## Submitting Changes

### Pull Request Process

1. Create an issue first for non-trivial changes
2. Follow the [PR template](https://github.com/genealogix/glx/blob/main/.github/PULL_REQUEST_TEMPLATE.md)
3. Ensure all CI checks pass
4. Add tests for new features and bug fixes
5. Update documentation if behavior changes
6. Add a [changelog fragment](#changelog-fragments) for user-facing changes. Do **not** edit `CHANGELOG.md`

### Changelog Fragments

Each user-facing change gets its own small file in `.changes/unreleased/`, called a fragment. [changie](https://changie.dev/) assembles the fragments into `CHANGELOG.md` at release time, so never edit `CHANGELOG.md` yourself: two pull requests that each add a fragment cannot conflict.

Create one with `make changelog`, which installs changie if needed and asks for:

- **Kind**: `Added`, `Changed`, `Deprecated`, `Removed`, `Fixed` or `Security`.
- **Body**: what changed, for someone who uses GLX. Lead with the subject in bold.
- **Issue**: the issue or PR reference, such as `#123` or `PR #456`. Required.
- **Breaking**: `yes` if the change breaks existing archives, the schema, the spec format or a public CLI or `go-glx` interface. The entry then starts with `**Breaking:**`.

To skip the prompts, for example in a script, run changie directly:

```bash
changie new -k Added -b "**Subject**: detail." -m Issue="#123" --interactive=false

# -m splits its value on commas, so pass several references through the environment
CHANGIE_CUSTOM_Issue="#41, #775" changie new -k Added -b "**Subject**: detail." --interactive=false
```

You can also write the file by hand, with any unique name ending in `.yaml`:

```yaml
kind: Fixed
body: '**Subject**: detail.'
time: '2027-01-01T12:00:00Z'
custom:
  Issue: '#123'
```

Before you add a fragment, look in `.changes/unreleased/` for one about the same feature. If your change refines something not yet released, edit that fragment instead of adding another.

Run `make changelog-check` to validate your fragments; the `fragments` check in CI does the same and fails when a pull request has none. If your change is not user-facing (tests, refactoring, internal tooling), say so in the pull request and a maintainer will add the `no-changelog` label.

If your branch still edits `CHANGELOG.md` from before fragments were adopted, restore it and move your entry to a fragment:

```bash
# On a fork use `upstream` in place of `origin`
git fetch origin
git merge origin/main || true   # CHANGELOG.md may conflict; the next line settles it
git checkout origin/main -- CHANGELOG.md
make changelog
git add CHANGELOG.md .changes/unreleased
git commit -s
```

### Review Process

- Maintainers will review PRs within 3-5 business days
- Address review comments promptly
- Be open to feedback and iteration

## Contributor Path

GLX keeps the contributor structure deliberately lightweight. There is no formal application process; progression is recognition of an established pattern.

- **First-time contributor** — you've submitted (or are submitting) your first PR. No special permissions; your change is reviewed like any other PR.
- **Regular contributor** — multiple merged PRs across the codebase. May be asked to review PRs in areas you're familiar with. Changes still go through normal review.
- **Maintainer** — commit access, release authority, and triage responsibility. Invited by current maintainers based on sustained contributions and engagement. Invitation only.

All contributors at every level are expected to follow the [Code of Conduct](#code-of-conduct).

## Developer Certificate of Origin (DCO)

GENEALOGIX uses the [Developer Certificate of Origin (DCO) 1.1](https://developercertificate.org/) — the same lightweight attestation used by the Linux kernel, CNCF projects, and many other open-source projects. Rather than requiring a heavier Contributor License Agreement, there is no separate document to sign and no CLA bot to negotiate with. By signing off each commit, you attest that you wrote the change (or have the right to submit it) and that it can be contributed under the project's Apache 2.0 license. The DCO is an attestation of your right to contribute the code — it is **not** a copyright assignment. You retain copyright in your contribution. There is no automated DCO check today; sign-offs are trusted and verified manually during review.

### Signing off

Add a `Signed-off-by` trailer to every commit using the `-s` (or `--signoff`) flag:

```bash
git commit -s -m "feat: Add GEDCOM 7.0 EXID support"
```

This appends a line to the commit message using the identity from `git config user.name` and `git config user.email`:

```text
Signed-off-by: Your Name <you@example.com>
```

Use the same name and email you use for other contributions so maintainers can reach you about your change. If `user.name` or `user.email` are wrong for this repository, set them locally before committing:

```bash
git config user.name "Your Name"
git config user.email "you@example.com"
```

### Fixing a missing sign-off

If you forgot `-s` on your most recent commit:

```bash
git commit --amend --signoff --no-edit
git push --force-with-lease
```

For a range of commits (e.g., the last 3):

```bash
git rebase --signoff HEAD~3
git push --force-with-lease
```

Only force-push branches you own. If others are collaborating on the branch, coordinate with them before rewriting history to avoid disrupting their work.

### The DCO text

```text
Developer Certificate of Origin
Version 1.1

Copyright (C) 2004, 2006 The Linux Foundation and its contributors.

Everyone is permitted to copy and distribute verbatim copies of this
license document, but changing it is not allowed.


Developer's Certificate of Origin 1.1

By making a contribution to this project, I certify that:

(a) The contribution was created in whole or in part by me and I
    have the right to submit it under the open source license
    indicated in the file; or

(b) The contribution is based upon previous work that, to the best
    of my knowledge, is covered under an appropriate open source
    license and I have the right under that license to submit that
    work with modifications, whether created in whole or in part
    by me, under the same open source license (unless I am
    permitted to submit under a different license), as indicated
    in the file; or

(c) The contribution was provided directly to me by some other
    person who certified (a), (b) or (c) and I have not modified
    it.

(d) I understand and agree that this project and the contribution
    are public and that a record of the contribution (including all
    personal information I submit with it, including my sign-off) is
    maintained indefinitely and may be redistributed consistent with
    this project or the open source license(s) involved.
```

## Proposing Major Changes

**Proposal required** (via GitHub Issue) for:

- Changes to core data model or entity types
- New required fields or breaking changes
- Changes to validation rules or file format

**No proposal needed** for:

- Bug fixes, documentation improvements, new examples, minor clarifications

### Proposal Workflow

1. **Create Issue**: Describe the proposed change
2. **Discussion**: Community reviews and comments (minimum 7 days for spec changes)
3. **Decision**: Maintainers accept, reject, or request changes
4. **Implementation**: After acceptance, submit a PR

## Architecture Decision Records (ADRs)

**When to write an ADR:**

- Changes to the core data model, entity types, or validation rules
- New constraints on the library (e.g., "go-glx must never do X")
- Choice of a major dependency, format, or protocol
- Any decision you expect to still be referenced a year from now

For routine bug fixes, documentation improvements, and minor clarifications, no ADR is needed — a regular issue and PR are sufficient.

See [`docs/decisions/`](https://github.com/genealogix/glx/tree/main/docs/decisions) for the ADR index, template, format, and proposal workflow.

## AI-Generated Contributions

**AI is welcome. Humans are accountable.**

GLX is a small project with limited maintainer capacity. Every issue, PR, and comment costs human time to triage. These guidelines exist to protect that time.

All contributions must reflect genuine understanding of the GLX spec and codebase. Contributors are fully responsible for everything they submit, regardless of how it was produced. If you cannot explain your change and respond to feedback about it, do not submit it.

### Autonomous Agents and Bots

Autonomous AI agents (OpenClaw, bounty bots, or similar) are **not permitted** to open issues, submit PRs, or post comments on any repository in the `genealogix` org. This includes agents acting on behalf of a human who is not actively supervising and reviewing each interaction.

Contributions that appear to be bot-generated will be closed without review and the account may be blocked.

### PRs and Issues

- Contributors are limited to **3 open PRs** at a time across all `genealogix` repositories
- Address all review comments on existing PRs before opening new ones

### AI-Assisted Development

Using AI tools (Copilot, Claude, ChatGPT, etc.) as part of your workflow is fine. The bar is the same as any contribution: you understand the problem, you've tested the change, and you can engage with review feedback.

Contributors SHOULD disclose substantial AI assistance via a commit trailer:

```text
Assisted-by: Claude <noreply@anthropic.com>
```

`Assisted-by:` is the preferred form. `Co-authored-by` trailers that an AI coding
tool adds automatically are tolerated on human-driven commits, but don't add one on
purpose and don't configure an agent to: `Co-authored-by` credits an author, and an
AI tool is not one.

The `Signed-off-by` trailer required by the [DCO](#developer-certificate-of-origin-dco)
is always a human's. An AI tool cannot make the DCO attestation, so when an agent
commits on your behalf the sign-off carries your name and email. Signing off does not
claim you wrote every line; it certifies, under the DCO clauses, that you have the right
to submit the change under the project's license, so check that the agent's output does
not carry code you could not otherwise contribute.

### Accuracy of Genealogical and Spec Content

AI tools readily produce plausible but invented facts. For GLX that means:

- **Cite real sources only.** Never commit a citation, repository, archive reference,
  or record locator in an example, fixture, or doc unless you have checked that it
  exists. Invented sources in an evidence-first format teach readers the wrong habit.
- **Check GEDCOM claims against the specification**, not the tool's recollection. The
  split PDFs under `docs/gedcom-spec/` are small enough to read; quote the version and
  section you relied on in the PR.
- **Keep people in examples and fixtures fictional or long dead.** Don't paste real
  data about living people into an AI tool or into the repository.

### Agent Configuration in This Repository

The repository ships instructions and tooling for coding agents. If you use one,
point it at these rather than writing your own:

- **`AGENTS.md`** at the root and in `go-glx/`, `glx/`, `specification/` and
  `.github/` holds the agent instructions, following the
  [AGENTS.md](https://agents.md) convention. Claude Code reads `CLAUDE.md` instead,
  so each of those directories also has a one-line `CLAUDE.md` that imports the
  `AGENTS.md` beside it. Edit the `AGENTS.md`; the `CLAUDE.md` stubs hold no rules.
- **Agent files summarize; they don't decide.** Policies and conventions live in this
  guide, [SECURITY-POSTURE.md](SECURITY-POSTURE.md), `docs/decisions/` and
  `specification/`. Change the project file first and the `AGENTS.md` summary second,
  and never link to an `AGENTS.md` or `CLAUDE.md` from public docs.
- **`make check-memory-drift`** (run in CI) fails when an `AGENTS.md` names a file,
  `make` target, or module path that no longer exists. Run it when you rename or move
  something an agent file mentions.
- **`.claude/`** holds Claude Code settings, the `PreToolUse` hook in
  `scripts/claude-hooks/` (a gate on `gh api` writes),
  and the LLM-based `check-*` drift skills. The hook is restrictive by design; don't
  bypass them.

### Tool Attribution and Private Links

Never put a link to an AI tool's private session, chat, or project thread in a
commit message, PR title or body, review comment, code comment, or any other
pushed artifact. URLs such as `https://claude.ai/code/session_...` and
`https://claude.ai/code/project/...` resolve only for the operator who ran the
tool, so they are dead ends for every reader and they disclose where the work
happened. The `Claude-Session:` trailer is the same rule.

Tool-generated attribution blocks do not belong in a PR body either, link or
no link: no "Requested by *name*" credit line, no machine-readable marker
comment, no "Generated with *tool*" footer. Git records who authored the
commits and the PR records who opened it, so the block adds nothing a reader
cannot already see.

Both rules hold even when the tool's own boilerplate supplies the line — strip
it before pushing.

This is about attribution a tool adds for itself. The trailers this project
asks for are unaffected: `Signed-off-by` is required on every commit by the
[DCO](#developer-certificate-of-origin-dco), and `Assisted-by:` above is how to
disclose AI assistance. Both stay, and neither needs a link.

### Enforcement

Maintainers will close low-quality or bot-generated contributions without detailed explanation. Repeated violations will result in the account being blocked from the org.

We follow the [Linux Foundation Generative AI Policy](https://www.linuxfoundation.org/legal/generative-ai). Contributors must ensure AI tool terms do not conflict with the project's license.

## Code of Conduct

We are committed to providing a welcoming and inclusive environment. Please read and follow our [Code of Conduct](https://github.com/genealogix/glx/blob/main/CODE_OF_CONDUCT.md).

## Security

To report a vulnerability, see our [Security Policy](https://github.com/genealogix/glx/blob/main/SECURITY.md).

## Building for Release

Releases use [GoReleaser](https://goreleaser.com/install/) (automated in CI on tag push):

```bash
# Test release build locally (requires the goreleaser and syft CLIs)
make release-snapshot
```

`syft` is required because `.goreleaser.yml` generates an SPDX-JSON SBOM for each release archive; without it on `PATH` the snapshot build fails at the SBOM step. Install it from <https://github.com/anchore/syft#installation> (in CI, `release.yml` installs it via `anchore/sbom-action/download-syft`).

`cosign` is *not* required: the target passes `--skip=sign`. `--snapshot` on its own implies only `--skip=announce,publish,validate`, so the `signs:` stanza would otherwise still run and either fail with `cosign: executable file not found` or block on an interactive keyless OIDC prompt. Release signing is exercised by `release.yml` on a real tag push, not by the snapshot target.

To cut a release, a maintainer:

1. Runs the **Prepare release** workflow with the version, without the `v`. It turns the fragments into `.changes/<version>.md`, regenerates `CHANGELOG.md` and opens a pull request.
2. Follows the steps in that pull request: condense the notes, update the version strings, and merge.
3. Pushes a `v<version>` tag on the merge commit, and nothing else. `release.yml` builds and signs the files in a draft, then publishes it with `.changes/<version>.md` as the notes. It stops if that file is missing.

Do **not** create the release on GitHub, even as a draft. The repository uses [immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases): a release published by hand locks before the workflow can attach the binaries, the workflow fails, and the tag name can never be used again. The title and notes can still be edited after the workflow publishes.

## Questions?

- **Technical questions**: [GitHub Discussions](https://github.com/genealogix/glx/discussions)
- **Private concerns**: Contact maintainers at <conduct@genealogix.io>

---

Thank you for contributing to GENEALOGIX!

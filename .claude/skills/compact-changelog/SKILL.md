---
name: compact-changelog
description: Release-time pass that folds self-cancelling and follow-up changie entries in the freshly-batched version section and verifies reference integrity
allowed-tools:
  - Read
  - Edit
  - Write
  - Bash(changie:*)
  - Bash(git fetch:*)
  - Bash(git -c versionsort.suffix=- tag:*)
  - Bash(grep:*)
  - Bash(head:*)
  - Bash(go run ./tools/refcheck:*)
model: claude-opus-5-6
disable-model-invocation: true
argument-hint: "[target-version]"
---

Consolidate the changelog section that `changie batch` just produced. Since the move to file-per-change fragments (#858), changes are authored as `.changes/unreleased/*.yaml` fragments and assembled by `changie batch <version>` into a single per-version file `.changes/<version>.md` (then `changie merge` regenerates `CHANGELOG.md`). changie concatenates each fragment as its own bullet under its kind — it does **no** semantic merging — so this skill is the **once-per-release** pass that does the semantic work changie cannot: removing self-cancelling pairs, folding follow-up entries into the change they refine, and verifying that no issue/PR reference is dropped, swapped, or invented in the process.

This is *not* a continuous after-every-edit pass anymore. Run it during release preparation, after `changie batch <version>` and before merging the release PR (the `prepare-release` workflow points here). The duplicate-`###`-section merge that the old pass did is gone: changie emits exactly one header per kind in Keep-a-Changelog order, so that class cannot occur (#853 is fixed by construction).

## Target

Operate on the single freshly-batched version file: `.changes/<version>.md` (e.g. `.changes/0.0.0-beta.12.md`). It contains one `## [version] - date` header followed by `### Kind` subsections (Keep a Changelog order: Added, Changed, Deprecated, Removed, Fixed, Security) and `- {body} ({ref})` bullets.

## Pre-Flight

1. Determine the version being prepared. If the user passed one, use `.changes/<version>.md`. Otherwise run `changie latest` to get the most recently batched version and target that file. If the file does not exist, STOP and tell the user to run `changie batch <version>` first.
2. Confirm the target version is **not already released**: run `git fetch --tags --quiet` then `git -c versionsort.suffix=- tag --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+(-beta.*)?$' | head -1`. If a tag already matches the target version, STOP — the section is released history and must not be rewritten. (This is the same POSIX-ERE tag pattern the release workflow uses; `grep -E` avoids fnmatch `*` matching dots. `versionsort.suffix=-` sorts a pre-release below its final release: without it `v1.0.0-beta.1` sorts above `v1.0.0`, so once a final release exists the newest beta of that version would be taken as the latest tag.)
3. Leave `.changes/<version>.md` untouched until the reference check passes: it is the baseline the check compares against. The rewrite goes to `.changes/<version>.md.proposed` (gitignored), and `tools/refcheck --apply` moves it into place.

## Rules

### 1. Remove self-cancelling changes

If a feature was added and then removed in the same version, or a bug was introduced and then fixed within this same version, remove both entries. Look for:
- an `Added` bullet paired with a `Removed` bullet for the same feature;
- a `Fixed` bullet that fixes something introduced by an `Added`/`Changed` bullet in this same version;
- a `Changed` bullet that reverts an earlier `Changed` bullet in this same version.

Only remove entries that fully cancel out. If a feature was added and then *modified*, keep the final state as a single `Added` entry (that is Rule 2, not this rule).

### 2. Consolidate follow-up entries

When a feature is added and then enhanced, refined, or fixed within the same version, combine the bullets into a single entry reflecting the final state. The agentic "one fragment per change" workflow makes this common: `add X`, `fix X bug`, and `refine X` arrive as three separate fragments (under three different kinds), so they will not even be adjacent. Fold them into one bullet under the most appropriate kind (usually the original `Added`/`Changed`). The result should read as if the feature were implemented correctly the first time.

**Preserve every reference.** This is the highest-risk part: a careless merge can silently drop a `(#688)`, swap it for `(#687)`, or invent a `(#689)` that no source bullet carried — and `CONTRIBUTING.md` requires every changelog entry to carry an issue/PR reference. When consolidating bullets, the merged bullet MUST carry the **union** of every reference from every source bullet — never drop, renumber, or invent one. "Reference" means any `#NNN` in any form (`(#681)`, `Fixes #687`, `(PR #456)`, bare `#673`). For example, an `Added` bullet `(#681)` merged with a `Fixed` bullet `(#688, Fixes #687)` becomes a single bullet carrying `(#681, #687, #688)`.

### 3. Keep the structure changie produced

- Keep the `## [version] - date` header and the `### Kind` headers/order exactly as changie emitted them.
- Remove a `### Kind` header only if consolidation empties it entirely.
- Keep the file under 125,000 bytes: it is the GitHub release body, and GoReleaser cuts off anything longer. If folding is not enough, shorten long entries to what a user needs, keeping every reference.
- Do not reintroduce audit/provenance prose; bullets stay in their normal kind sections.

## Process

1. Run the pre-flight. Stop if any check fails.
2. Compute the rewritten section following Rules 1–3 and write it, whole, to `.changes/<version>.md.proposed` with the Write tool. Do not edit `.changes/<version>.md` itself.
3. **Account for intentional removals.** Note **R_drop**: the references that appear *only* inside entries you removed in full under Rule 1 (they do not also appear in any retained entry). Every reference in R_drop must be named in the summary alongside the entry it left with. If the user approved adding a reference (e.g. backfilling one an original entry omitted), note it as **R_add**; there are none by default.
4. **Run the reference check.**

       go run ./tools/refcheck .changes/<version>.md .changes/<version>.md.proposed --drop <R_drop> --add <R_add> --apply

   Pass references as bare numbers or quoted (`--drop 700,701`, `--drop '#700 #701'`): an unquoted `#700` starts a shell comment. Omit `--drop` / `--add` when the set is empty. `tools/refcheck` extracts every `#NNN` (any form: `(#681)`, `Fixes #687`, `(PR #456)`, bare `#673`) from both files and runs both directions:

   - **forward (#855):** every reference in R_pre − R_drop must appear in the rewrite; each missing one prints as `DROPPED #NNN` with the line it was on in the original.
   - **reverse (#965):** (R_post − R_pre) − R_add must be empty; each invented one prints as `INVENTED #NNN` with the line it is on in the rewrite.

   Read the outcome from the output, not the exit status: `go run` reports every failure as exit 1, whatever the tool returned.

   - **Exit 0, last lines `N/N preserved, 0 invented` and `Applied:`**: both checks passed and the rewrite is now `.changes/<version>.md`.
   - **`DROPPED` / `INVENTED` lines and `Not applied:`**: a reference was dropped, swapped or invented, and **nothing was written**. Fix `.changes/<version>.md.proposed` and run it again. If the user explicitly waives a dropped reference in natural language (there is no waiver flag), pass it in `--drop` and list it as waived in the summary.
   - **A `refcheck:` line**: misuse, such as a missing file, a `--drop` the original never carried or an `--add` it already carried. Correct the command; nothing was checked or written.

5. Regenerate the changelog so `CHANGELOG.md` reflects the consolidation:

       changie merge

6. Show a summary: entries removed (self-cancelling, with their R_drop references), entries consolidated, the reference check's last line as printed (e.g. `12/12 preserved, 0 invented, 2 dropped on purpose (#700, #701)`, naming any waived), and the net reduction in bullet count.

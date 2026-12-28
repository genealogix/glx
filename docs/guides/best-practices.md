---
title: Best Practices
description: Practical recommendations for maintaining GENEALOGIX archives.
layout: doc
---

# Best Practices Guide

Practical recommendations for maintaining GENEALOGIX archives.

## Evidence Documentation

> **Background:** For an explanation of the assertion-based evidence model, see [Core Concepts](../../specification/2-core-concepts.md#assertion-aware-data-model).

### Complete Evidence Chains

**Best Practice:** Always link assertions to their supporting citations. Never create "orphan" assertions without evidence.

```yaml
assertions:
  assertion-john-birth:
    subject:
      event: event-john-birth
    property: date
    value: "1850-01-15"
    citations: [citation-birth-cert]  # ✓ Always include citations
    confidence: high
    status: proven                     # Track research verification state
```

### Confidence Assessment

**Best Practice:** Assess confidence based on available evidence, not personal opinion:

```yaml
assertions:
  assertion-birth-date:
    subject:
      event: event-john-birth
    property: date
    value: "1850-01-15"
    confidence: high  # high, medium, or low
    citations: [citation-birth-cert, citation-baptism]
```

Use `confidence` to express certainty and `status` to track research state (`proven`, `speculative`, `disputed`, `disproven`, `unresearched`). These are independent — `confidence: high` + `status: speculative` means "I'm fairly sure, but haven't verified yet"; `status: unresearched` flags claims that haven't been investigated at all. See [Assertion Entity](../../specification/4-entity-types/assertion.md#status).

### Transcribe Key Evidence

Include transcriptions for important sources:

```yaml
citations:
  citation-parish:
    source: source-parish-register
    properties:
      text_from_source: |
        "January 20th, 1850. John, son of Thomas Smith, blacksmith,
        and Mary Smith, of 23 Wellington Street. Born January 15th."
```

## Git Workflow

> **See also:** The [Git Workflow Guide](git-workflow.md) covers this topic in depth — branching strategies, collaboration patterns, merging, and conflict resolution.

### Validation Before Commit

Always validate before committing:

```bash
# Validate entire archive
glx validate

# Validate specific changes
glx validate persons/ events/
```

### Descriptive Commits

Write clear commit messages:

```bash
# Good commit message
git commit -m "Add 1851 Census evidence for Smith family

- John Smith: occupation (blacksmith), residence
- Mary Smith: age, birthplace
- Source: HO107, Piece 2319, Yorkshire"
```

### Branch for Research

Use branches for research investigations:

```bash
git checkout -b research/1851-census
git checkout -b evidence/vital-records
```

## Vocabulary Design

### When to Use Standard Vocabularies

**Best Practice:** Start with standard vocabularies and extend only when necessary.

```yaml
# vocabularies/event-types.glx
event_types:
  # Standard types cover most genealogy needs
  birth:
    label: "Birth"
    gedcom: "BIRT"

  marriage:
    label: "Marriage"
    gedcom: "MARR"

  # Add custom types sparingly
  land_grant:
    label: "Land Grant"
    description: "Colonial land grant from government"
```

### When to Create Custom Vocabularies

**Best Practice:** Create custom types when:

1. Standard types don't capture your research domain
2. The event/relationship is common in your data
3. You need to distinguish it for analysis

**Good custom types:**

- Domain-specific events (`ship_departure` for maritime history)
- Specialized relationships (`patron-artist` for art history)
- Cultural practices (`coming_of_age`, `pilgrimage`)

**Avoid:**

- Over-granularity (use properties/notes instead)
- Temporary research needs (use tags/notes)
- Personal preferences when standard types exist

### Vocabulary Governance

**Best Practice:** For collaborative archives, document vocabulary decisions:

```markdown
<!-- vocabularies/README.md -->
# Vocabulary Change Policy

All vocabulary changes require:
1. Discussion in GitHub issue
2. Approval from 2+ collaborators
3. Update to vocabulary documentation
4. Backward compatibility check

## Custom Types Rationale

- `ship_departure`: Standard GEDCOM EMIG doesn't capture naval context
- `port_arrival`: Needed for tracking maritime movements
```

### Cross-Archive Compatibility

**Best Practice:** If sharing data between archives, align vocabularies:

```bash
# Copy vocabulary files between related archives
cp archive-1/vocabularies/event-types.glx archive-2/vocabularies/

# Or maintain shared vocabularies in a separate repo
git submodule add https://github.com/org/shared-vocabularies vocabularies/
```

## Conflicting Evidence

Document resolution when sources conflict:

```yaml
assertions:
  assertion-birth-date:
    subject:
      event: event-john-birth
    property: date
    value: "1850-01-15"
    confidence: medium
    status: speculative
    notes: |
      Birth certificate: Jan 15 - primary source, preferred
      Baptism record: Jan 20 - 5 day delay typical
      Census age: supports 1850
    citations:
      - citation-birth-cert
      - citation-baptism
      - citation-census
```

## File Organization

GENEALOGIX is flexible about file organization. Choose what works for your workflow:

**One-entity-per-file** (good for collaboration):

```text
persons/person-john.glx
events/event-birth.glx
```

**Single file** (good for small archives):

```text
family.glx  # All entities in one file
```

**Hybrid** (logical groupings):

```text
core-family.glx
sources/vital-records.glx
```

What matters:

- Use `.glx` extension
- Correct entity type prefixes on IDs
- Valid references between entities

## ID Generation

Multi-file archive filenames are derived deterministically from entity IDs (`person-john-smith` → `persons/person-john-smith.glx`), so the ID you choose IS the filename. Two patterns work well:

```bash
# Descriptive IDs — readable in diffs and file listings
person-john-smith-1850
event-marriage-john-mary-1875

# Random hex — better for privacy or when names aren't yet known
person-a1b2c3d4
echo "person-$(openssl rand -hex 4)"
```

`glx import`, `glx add` and `glx census add` give new records hex IDs. To choose one yourself, pass `--id` to `glx add`.

Either format is stable across writes. Avoid IDs differing only by case (e.g., `Person-A` and `person-a`) — they collide on case-insensitive filesystems and are rejected at serialize time.

## Validation

Run validation regularly:

```bash
# During active research
glx validate

# Before commits
glx validate
git add .
git commit -m "..."

# After merges
git merge research-branch
glx validate
```

## See Also

- [Entity Types](../../specification/4-entity-types/README.md) - Entity specifications
- [CLI Documentation](../cli/index.md) - Command reference
- [Git Workflow Guide](git-workflow.md) - Branching strategies and collaboration patterns

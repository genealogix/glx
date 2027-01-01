---
title: Vocabularies
description: Archive-owned controlled lists for types, roles, and classifications
layout: doc
---

# Vocabularies

[← Back to Entity Types](README.md)

## Overview

GENEALOGIX uses **archive-owned vocabularies** to define controlled lists of types, roles, and classifications used throughout the archive. Vocabulary files are ordinary `.glx` files that can live anywhere in the archive — the parser scans all `.glx` files regardless of directory. By convention, the CLI places them in a `vocabularies/` directory (via `glx init` and `glx import`), but this is not a requirement.

## Benefits of Vocabularies

- **Consistency**: Ensures all researchers use the same terminology
- **Validation**: The `glx validate` command checks that all types exist in vocabularies
- **Customization**: Archives can extend standard types with custom definitions
- **Documentation**: Each type can include labels, descriptions, and metadata
- **Interoperability**: Standard types map to GEDCOM and other formats

## Vocabulary Files

The standard vocabulary files are:

- `event-types.glx`
- `relationship-types.glx`
- `place-types.glx`
- `source-types.glx`
- `media-types.glx`
- `confidence-levels.glx`
- `participant-roles.glx`
- `repository-types.glx`
- `search-result-types.glx`
- `research-log-status-types.glx`
- `lead-statuses.glx`
- `person-statuses.glx`
- `person-properties.glx`
- `event-properties.glx`
- `relationship-properties.glx`
- `place-properties.glx`
- `media-properties.glx`
- `repository-properties.glx`
- `source-properties.glx`
- `citation-properties.glx`
- `sex-types.glx`
- `gender-types.glx`
- `study-types.glx`
- `study-statuses.glx`
- `legal-statuses.glx`
- `source-natures.glx`
- `information-types.glx`

When creating an archive with `glx init` or `glx import`, these files are automatically copied from the [Standard Vocabularies](../5-standard-vocabularies/) templates into a `vocabularies/` directory. You can reorganize or relocate them as you see fit — the parser discovers vocabulary definitions by their top-level keys, not by file path.

A vocabulary the archive does not define at all falls back to the standard one, so an archive missing `source-types.glx` still accepts the standard source types. A vocabulary the archive does define replaces the standard one entirely: values it leaves out are not valid in that archive. Property vocabularies fall back per property: a property the archive does not define uses the standard definition.

---

## Event Types Vocabulary

**Default file**: `vocabularies/event-types.glx`

**Used By**: [Event Entity](event.md#event-types)

**Purpose**: Defines all event and fact types used in the archive (birth, marriage, death, immigration, etc.)

**Standard Templates**: See [Standard Vocabularies - Event Types](../5-standard-vocabularies/#event-types) for the complete default vocabulary with all standard event types.

### Structure

```yaml
event_types:
  birth:
    label: "Birth"
    description: "Person's birth"
    category: "lifecycle"
    gedcom: "BIRT"
  
  marriage:
    label: "Marriage"
    description: "Marriage ceremony"
    category: "lifecycle"
    gedcom: "MARR"

  # Additional event types
  apprenticeship:
    label: "Apprenticeship"
    description: "Beginning of apprenticeship training"
    category: "lifecycle"
```

**Note:** Attributes like occupation, religion, and nationality are represented as temporal properties on Person entities, not as events. Residence can be either: a temporal `residence` person property for a simple place reference, or a `residence` event when participants, dates, or detailed evidence are needed. See [Person Entity](person.md) and [Event Entity](event.md) for details.

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |
| `category` | No | Category (lifecycle, religious, legal, migration, other) |
| `gedcom` | No | GEDCOM tag mapping |

### Standard Event Types

**Standard Event Types**: GENEALOGIX provides standardized event type codes including lifecycle events (birth, death, marriage, adoption), religious events (baptism, confirmation, bar/bat mitzvah), legal events (annulment, probate, will, land_transaction), and migration events (immigration, emigration, naturalization).

**Complete List**: See [Standard Vocabularies - Event Types](../5-standard-vocabularies/#event-types) for the complete default vocabulary file with all standard types.

### Adding Additional Event Types

Add additional event types for specialized research:

```yaml
event_types:
  # ... standard types ...

  # Additional types
  apprenticeship:
    label: "Apprenticeship"
    description: "Beginning of apprenticeship training"

  land-grant:
    label: "Land Grant"
    description: "Receipt of land grant or patent"
    category: "legal"
    gedcom: "_LAND"
```

---

## Relationship Types Vocabulary

**Default file**: `vocabularies/relationship-types.glx`

**Used By**: [Relationship Entity](relationship.md#relationship-types)

**Purpose**: Defines all relationship types between persons (marriage, parent-child, sibling, etc.)

**Standard Templates**: See [Standard Vocabularies - Relationship Types](../5-standard-vocabularies/#relationship-types) for the complete default vocabulary with all standard relationship types.

### Structure

```yaml
relationship_types:
  marriage:
    label: "Marriage"
    description: "Legal or religious union of two people"
    gedcom: "MARR"
  
  parent_child:
    label: "Parent-Child"
    description: "Parent-child relationship (unspecified type)"
    gedcom: "CHIL/FAMC"
  
  sibling:
    label: "Sibling"
    description: "Brother or sister relationship"
    gedcom: "SIBL"
  
  # Additional relationship types
  godparent:
    label: "Godparent"
    description: "Spiritual sponsor relationship"
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |
| `gedcom` | No | GEDCOM tag mapping |

### Standard Relationship Types

**Standard Relationship Types**: GENEALOGIX provides standardized relationship type codes including marriage, civil union, common-law marriage, parent-child (plus biological, adoptive, and foster variants), sibling, step-parent, godparent, guardian, partner, social/occupational relationships, and `possibly_same_person` for unconfirmed identifications between two person records.

**Complete List**: See [Standard Vocabularies - Relationship Types](../5-standard-vocabularies/#relationship-types) for the complete default vocabulary file with all standard types.

### Adding Additional Relationship Types

Add additional relationship types for specialized research:

```yaml
relationship_types:
  # ... standard types ...

  # Additional types
  blood_brother:
    label: "Blood Brother"
    description: "Non-biological brotherhood bond through ceremony"

  chosen_family:
    label: "Chosen Family"
    description: "Close familial bond without biological or legal tie"
```

---

## Place Types Vocabulary

**Default file**: `vocabularies/place-types.glx`

**Used By**: [Place Entity](place.md#place-types)

**Purpose**: Defines geographic and administrative place classifications (country, state, city, parish, etc.)

**Standard Templates**: See [Standard Vocabularies - Place Types](../5-standard-vocabularies/#place-types) for the complete default vocabulary with all standard place types.

### Structure

```yaml
place_types:
  country:
    label: "Country"
    description: "Nation state or country"
    category: "administrative"
  
  county:
    label: "County"
    description: "County or similar administrative division"
    category: "administrative"
  
  city:
    label: "City"
    description: "Incorporated city or large municipality"
    category: "administrative"
  
  parish:
    label: "Parish"
    description: "Church parish or ecclesiastical division"
    category: "religious"
  
  # Additional place types
  battlefield:
    label: "Battlefield"
    description: "Site of a battle or military engagement"
    category: "geographic"
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |
| `category` | No | Category (administrative, geographic, religious, institution, other) |

### Standard Place Types

**Standard Place Types**: GENEALOGIX provides standardized place type codes including administrative divisions (country, state, territory, county, city, town, village, hamlet, township, district, reservation), geographic features (region, locality, neighborhood, street, building, estate, farm, plantation, port), religious divisions (parish, church), and institutions (hospital, cemetery, workhouse, poorhouse, asylum, prison, fort, military_base, school).

**Complete List**: See [Standard Vocabularies - Place Types](../5-standard-vocabularies/#place-types) for the complete default vocabulary file with all standard types.

### Adding Additional Place Types

Add additional place types for specialized research:

```yaml
place_types:
  # ... standard types ...

  # Additional types
  battlefield:
    label: "Battlefield"
    description: "Site of a battle or military engagement"
    category: "geographic"

  mission:
    label: "Mission"
    description: "Religious mission station"
    category: "religious"
```

---

## Source Types Vocabulary

**Default file**: `vocabularies/source-types.glx`

**Used By**: [Source Entity](source.md#source-types)

**Purpose**: Defines categories of sources (vital records, census, church registers, newspapers, etc.)

**Standard Templates**: See [Standard Vocabularies - Source Types](../5-standard-vocabularies/#source-types) for the complete default vocabulary with all standard source types.

### Structure

```yaml
source_types:
  vital_record:
    label: "Vital Record"
    description: "Birth, marriage, death certificates"
    
  census:
    label: "Census Record"
    description: "Population census enumerations"
    
  church_register:
    label: "Church Register"
    description: "Parish registers of baptisms, marriages, burials"
    
  newspaper:
    label: "Newspaper"
    description: "Newspapers, periodicals, gazettes"
  
  oral_history:
    label: "Oral History"
    description: "Interviews, recorded memories"
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |
| `gedcom` | No | GEDCOM `SOUR.TYPE` tag value emitted/consumed for round-trip (#561) |

### Standard Source Types

**Standard Source Types**: GENEALOGIX provides standardized source type codes including vital records, census, church registers, military records, newspapers, probate, land records, court records, immigration records, directories, books, articles, websites, databases, oral history, correspondence, photograph collections, population registers, tax records, notarial records, family Bibles, gravestones, DNA tests, memoirs, manuscripts, maps, social media, and other.

**Complete List**: See [Standard Vocabularies - Source Types](../5-standard-vocabularies/#source-types) for the complete default vocabulary file with all standard types.

### Adding Additional Source Types

Add additional source types for specialized research:

```yaml
source_types:
  # ... standard types ...

  # Additional types
  oral_history:
    label: "Oral History"
    description: "Interviews, recorded memories"
```

---

## Media Types Vocabulary

**Default file**: `vocabularies/media-types.glx`

**Used By**: [Media Entity](media.md#media-types)

**Purpose**: Defines categories of media objects (photographs, documents, audio, video, etc.)

**Standard Templates**: See [Standard Vocabularies - Media Types](../5-standard-vocabularies/#media-types) for the complete default vocabulary with all standard media types.

### Structure

```yaml
media_types:
  photograph:
    label: "Photograph"
    description: "Photographic image"
    mime_type: "image/jpeg"
  
  document:
    label: "Document"
    description: "Scanned or digital document"
    mime_type: "application/pdf"
  
  audio:
    label: "Audio Recording"
    description: "Audio interview or recording"
    mime_type: "audio/mpeg"
  
  video:
    label: "Video Recording"
    description: "Video recording or footage"
    mime_type: "video/mp4"
  
  certificate:
    label: "Certificate"
    description: "Official certificate or license"
    mime_type: "image/tiff"
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |
| `mime_type` | No | Default MIME type for this media type |
| `gedcom` | No | GEDCOM `MEDI` tag value emitted/consumed for round-trip |

### Standard Media Types

**Standard Media Types**: GENEALOGIX provides standardized media type codes including photograph, document, audio, video, scan, image, and certificate, each with default MIME types.

**Complete List**: See [Standard Vocabularies - Media Types](../5-standard-vocabularies/#media-types) for the complete default vocabulary file with all standard types.

### Adding Additional Media Types

Add additional media types for specialized collections:

```yaml
media_types:
  # ... standard types ...

  # Additional types
  certificate:
    label: "Certificate"
    description: "Official certificate or license"
    mime_type: "image/tiff"

  artifact:
    label: "Artifact"
    description: "3D scan or photo of physical artifact"
    mime_type: "model/gltf"
```

---

## Confidence Levels Vocabulary

**Default file**: `vocabularies/confidence-levels.glx`

**Used By**: [Assertion Entity](assertion.md#confidence)

**Purpose**: Defines confidence levels for assertions

**Standard Templates**: See [Standard Vocabularies - Confidence Levels](../5-standard-vocabularies/#confidence-levels) for the complete default vocabulary with all standard confidence levels.

### Structure

```yaml
confidence_levels:
  high:
    label: "High Confidence"
    description: "Multiple high-quality sources agree, minimal uncertainty"
    rank: 3

  medium:
    label: "Medium Confidence"
    description: "Some evidence supports conclusion, but conflicts or gaps exist"
    rank: 2

  low:
    label: "Low Confidence"
    description: "Limited evidence, significant uncertainty"
    rank: 0


  # Additional confidence levels
  tentative:
    label: "Tentative"
    description: "Working hypothesis pending additional research"
    rank: 1
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |
| `rank` | No | Numeric ordering used by `glx diff` to detect confidence upgrades vs downgrades. Higher values rank above lower. Standard levels supply ranks `low=0, medium=2, high=3`; rank 1 is intentionally reserved for a custom level (e.g. `tentative`). Custom levels without a rank are skipped by upgrade-detection. |
| `gedcom` | No | Reserved for the corresponding GEDCOM QUAY value (`0`-`3`) for import/export mapping. The standard levels do not currently populate this field; defined in the JSON schema for forward compatibility with QUAY round-tripping. |

### Important Notes

- **Researcher's judgment**: Reflects overall confidence in conclusion
- **Archive-defined**: Each archive can customize the meaning of confidence levels
- **Rank is optional**: Archives that extend the vocabulary with custom levels can opt into `glx diff` upgrade detection by supplying a `rank`. Levels without a rank are still valid; they just don't contribute to the confidence-upgrade/downgrade counters.

See [Assertion Entity - Confidence](assertion.md#confidence) for usage details.

---

## Repository Types Vocabulary

**Default file**: `vocabularies/repository-types.glx`

**Used By**: [Repository Entity](repository.md#repository-types)

**Purpose**: Defines categories of repositories (archives, libraries, churches, online databases, etc.)

**Standard Templates**: See [Standard Vocabularies - Repository Types](../5-standard-vocabularies/#repository-types) for the complete default vocabulary with all standard repository types.

### Structure

```yaml
repository_types:
  archive:
    label: "Archive"
    description: "Government or historical archive"
  
  library:
    label: "Library"
    description: "Public, university, or specialty library"
  
  church:
    label: "Church"
    description: "Church or religious organization archives"
  
  database:
    label: "Online Database"
    description: "Online genealogical database service"
  
  museum:
    label: "Museum"
    description: "Museum with genealogical collections"
  
  # Additional repository types
  historical_society:
    label: "Historical Society"
    description: "Local historical society"
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |
| `gedcom` | No | GEDCOM repository-type tag value emitted/consumed for round-trip (#555) |

### Standard Repository Types

See [Repository Entity](repository.md#repository-types) for the complete list of standard repository types.

---

## Participant Roles Vocabulary

**Default file**: `vocabularies/participant-roles.glx`

**Used By**: [Event Entity](event.md#participant-roles), [Relationship Entity](relationship.md#participant-roles)

**Purpose**: Defines roles that people play in events and relationships (principal, witness, officiant, etc.)

**Standard Templates**: See [Standard Vocabularies - Participant Roles](../5-standard-vocabularies/#participant-roles) for the complete default vocabulary with all standard participant roles.

### Structure

```yaml
participant_roles:
  # Event roles
  principal:
    label: "Principal"
    description: "Primary person in the event"
    applies_to:
      - event
  
  witness:
    label: "Witness"
    description: "Person who witnessed the event"
    applies_to:
      - event
  
  officiant:
    label: "Officiant"
    description: "Person who officiated the ceremony"
    applies_to:
      - event
  
  # Event and relationship roles
  spouse:
    label: "Spouse"
    description: "Marriage partner"
    applies_to:
      - event
      - relationship

  parent:
    label: "Parent"
    description: "Parent in a parent-child relationship, or a parent named in an event"
    applies_to:
      - event
      - relationship

  # Relationship roles
  sibling:
    label: "Sibling"
    description: "Brother or sister"
    applies_to:
      - relationship

  # Additional roles
  godparent:
    label: "Godparent"
    description: "Spiritual sponsor at baptism"
    applies_to:
      - event
      - relationship
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |
| `applies_to` | No | Array of contexts the role is meant for (`event`, `relationship`). Omitted means all contexts; see [applies_to semantics](#applies_to-semantics) |
| `gedcom` | No | GEDCOM 7.0 `ASSO.ROLE` enumeration value (e.g., `WITN`, `CLERGY`) emitted on export, overriding the built-in mapping (#524). Roles without one export as `ROLE OTHER` with a `PHRASE` naming the role |
| `implies_presence` | No | Boolean. Whether a person in this role was at the event's place on its date. Set `false` for roles that name a person without placing them there, such as a grantor selling land from another state or an absent legatee. When omitted, tools fall back to a built-in default (see below) |

#### Role semantics in tooling

Tools that reason about a person's records distinguish three kinds of participation:

- **Own record**: the event is a record of this person. `principal`, `subject` (or no role), `bride`, `groom`, `godchild`, `adopted_child`, `decedent` and `testator` on any event; the legacy `child` role on a birth, baptism or christening; `spouse` (or `husband`/`wife`) on a marriage-type event; and any household role (`subject`, `household_head`, `head`, `wife`, `son`, ...) on a `census` event. `glx coverage` counts only these toward a record category.
- **Present**: the person was at the event's place but it is someone else's record (`witness`, `officiant`, `informant`, `godparent`, `parent`, and any role not otherwise listed).
- **Mentioned**: named without being placed there. Built-in defaults: `grantor`, `grantee`, `adjoining_owner`, `legatee`, `devisee`, `beneficiary`, `heir`, `executor`, `administrator`, `creditor`, `debtor`, `mentioned`, `neighbor`. `glx migrations` shows these events but does not count their place as a movement.

Own-record status and presence are independent. `implies_presence` overrides only the present/not-present default for a role, so an archive can classify its own roles without changing whose record the event is.

### applies_to Semantics

`applies_to` lists the contexts in which a role is meant to be used:

- `event`: the role may appear in an event's `participants`, or on the participant of an assertion whose subject is an event.
- `relationship`: the role may appear in a relationship's `participants`, or on the participant of an assertion whose subject is a relationship.

When `applies_to` is **omitted** (or empty), the role applies to **all contexts**. Custom roles written before the field was checked therefore stay valid everywhere, and no existing archive changes meaning. Every standard role declares `applies_to` explicitly, and archives should do the same for their own roles.

`glx validate` emits a **warning**, not an error, when a role is used in a context its `applies_to` excludes (for example `subject` on a relationship, or `sibling` on an event). A role that is not in the vocabulary at all remains an error. The check is a warning so that existing archives still validate while their authors move the participant to a better-fitting role or widen the role's `applies_to` in their own vocabulary.

### Standard Participant Roles

Event roles:

- `principal` - Primary person in the event. Canonical role; this is what `glx init` and GEDCOM import emit.
- `subject` - Accepted synonym of `principal`. Tooling treats both as equivalent (no data migration needed).
- `groom`, `bride` - Marriage participants
- `witness` - Event witness
- `officiant` - Ceremony officiant
- `informant` - Person providing information
- `enumerator` - Census taker who recorded the household
- `attending_physician` - Physician or medical attendant named on a birth or death record
- `registrar` - Official who registered or filed a vital or civil record
- `bondsman` - Surety on a marriage, guardian, administration or executor's bond
- `testator` - Person whose will is made, proved or executed
- `executor` - Executor or administrator of an estate
- `legatee` - Person named in a will to receive a bequest
- `beneficiary` - Person receiving property or benefit other than a will's bequest (intestate heir, insurance or pension beneficiary, trust beneficiary)
- `grantor`, `grantee` - Parties conveying and receiving land in a deed, entry, patent or grant (see [land transactions](event.md#property-records-probate-will-and-land-transaction))
- `adjoining_owner` - Neighbouring landowner named only in a land record's boundary description

`legatee` and `beneficiary` are both standard. `legatee` is the precise term for a person a will names to receive a bequest, and is what will abstracts use; `beneficiary` covers the cases a will does not, such as heirs in an intestate division or the beneficiary of a policy. Use `legatee` when the record is a will.

Roles for both events and relationships:

- `spouse` - Marriage partner, in a marriage relationship or named in an event (GEDCOM import emits it on marriage and divorce events)
- `parent`, `child` - In a parent-child relationship, or named in an event (the parents in a baptism entry)
- `godparent`, `godchild` - Baptismal sponsor and the person sponsored
- `guardian`, `ward` - Legal guardianship, in a `guardian` relationship or a guardianship event such as a guardian's bond
- `household_head` - The head named in a census or other household enumeration event, or the householder in a boarder relationship
- `boarder` - Boarder, lodger or servant, in a boarder relationship or enumerated in a census event

Relationship roles:

- `adoptive_parent`, `adopted_child` - Adoption roles
- `foster_parent`, `foster_child` - Foster care roles
- `step_parent`, `step_child` - Step-family through marriage
- `sibling` - Brother or sister
- `enslaver`, `enslaved_person` - Enslavement roles
- `associate` - FAN-club associate

`household_head` and `boarder` apply to events as well as relationships: a census names them in its relationship-to-head column, and recording that on the census event is natural. In a census event the head may equally be recorded as `principal`, which is what `glx census add` writes.

---

## Search Result Types Vocabulary

**Default file**: `vocabularies/search-result-types.glx`

**Used By**: [ResearchLog Entity](research-log.md#search-results)

**Purpose**: Defines the outcome of each search recorded in a research log (found, not found, inconclusive, partial, not searched, unavailable, requires visit). Negative evidence (`not_found`) is a first-class outcome, supporting the [Genealogical Proof Standard](https://bcgcertification.org/ethics-standards/) requirement for a "reasonably exhaustive search."

**Standard Templates**: See [Standard Vocabularies - Search Result Types](../5-standard-vocabularies/#search-result-types) for the complete default vocabulary with all standard search result types.

### Structure

```yaml
search_result_types:
  found:
    label: "Found"
    description: "The target of the search was located in the source."

  not_found:
    label: "Not Found"
    description: "The source was searched and the target was not present (negative evidence)."

  inconclusive:
    label: "Inconclusive"
    description: "A candidate record was located but cannot be confirmed to identify the target."

  partial:
    label: "Partial"
    description: "Some relevant information was located, but the search objective was not fully met."

  not_searched:
    label: "Not Searched"
    description: "Search is planned but has not yet been performed."

  unavailable:
    label: "Unavailable"
    description: "The source was sought but does not survive, is restricted, or is not accessible."

  requires_visit:
    label: "Requires Visit"
    description: "The source exists but can only be searched on site or by request."
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |

### Standard Search Result Types

See [ResearchLog Entity - Search results](research-log.md#search-results) for the standard search result types and guidance on when to use each.

---

## Research Log Status Types Vocabulary

**Default file**: `vocabularies/research-log-status-types.glx`

**Used By**: [ResearchLog Entity](research-log.md#status-lifecycle)

**Purpose**: Defines the lifecycle status of a research investigation (open, in progress, complete, blocked).

**Standard Templates**: See [Standard Vocabularies - Research Log Status Types](../5-standard-vocabularies/#research-log-status-types) for the complete default vocabulary with all standard status values.

### Structure

```yaml
research_log_status_types:
  open:
    label: "Open"
    description: "Research objective defined but not yet started."

  in_progress:
    label: "In Progress"
    description: "Research is actively being performed."

  complete:
    label: "Complete"
    description: "Research objective met and conclusions documented."

  blocked:
    label: "Blocked"
    description: "Research cannot proceed (waiting on access, missing records, or other obstacle)."
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |

### Standard Research Log Status Types

See [ResearchLog Entity - Status lifecycle](research-log.md#status-lifecycle) for the standard status values and the investigation lifecycle.

---

## Lead Statuses Vocabulary

**Default file**: `vocabularies/lead-statuses.glx`

**Used By**: [ResearchLog Entity](research-log.md#researchlead) (each lead's `status`)

**Purpose**: Records whether a lead (a competing hypothesis inside a research log) is still being pursued, has been ruled out, or has been confirmed. A lead status is research workflow state: changing it never changes the assertions the lead references.

**Standard Templates**: See [Standard Vocabularies - Lead Statuses](../5-standard-vocabularies/#lead-statuses) for the complete default vocabulary.

### Structure

```yaml
lead_statuses:
  active:
    label: "Active"
    description: "Hypothesis is still being pursued; evidence neither rules it in nor out yet."

  eliminated:
    label: "Eliminated"
    description: "Hypothesis has been ruled out by contradicting evidence."

  confirmed:
    label: "Confirmed"
    description: "The research has settled on this hypothesis. Setting this status changes no assertion; record the conclusion in assertions and relationships separately."
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |

### Standard Lead Statuses

See [ResearchLog Entity - Leads](research-log.md#researchlead) for guidance on recording and eliminating leads.

---

## Person Statuses Vocabulary

**Default file**: `vocabularies/person-statuses.glx`

**Used By**: [Person Entity](person.md#research-placeholders) (the `status` property)

**Purpose**: Marks a person as a research placeholder for someone not yet identified, and records when that placeholder has been resolved. A person with no status is an ordinary person. Status does not express confidence, which stays on assertions.

**Standard Templates**: See [Standard Vocabularies - Person Statuses](../5-standard-vocabularies/#person-statuses) for the complete default vocabulary.

### Structure

```yaml
person_statuses:
  predicted:
    label: "Predicted"
    description: "Inferred from indirect evidence, such as DNA match clusters, but not yet identified."
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |

### Standard Person Statuses

`hypothetical` and `predicted` mark an unresolved placeholder; `resolved` marks one that has been identified. Archives can add their own values, but tools treat a custom status like any other person. See [Person Entity - Research Placeholders](person.md#research-placeholders).

---

## Study Types Vocabulary

**Default file**: `vocabularies/study-types.glx`

**Used By**: [Study Entity](study.md#type)

**Purpose**: Classifies the kind of research project a Study represents (one place study, one name study, family reconstruction, brick-wall investigation, etc.)

**Standard Templates**: See [Standard Vocabularies - Study Types](../5-standard-vocabularies/#study-types) for the complete default vocabulary.

### Structure

```yaml
study_types:
  one_place_study:
    label: "One Place Study"
    description: "Systematic research of all records and people associated with a specific place over a defined time range"

  one_name_study:
    label: "One Name Study"
    description: "Systematic research of all bearers of a specific surname (and its variants) across places and time"

  family_reconstruction:
    label: "Family Reconstruction"
    description: "Reconstruction of the membership and connections of a single family or kin group"

  # Additional study types
  brick_wall:
    label: "Brick Wall Research"
    description: "Focused investigation aimed at resolving a specific genealogical problem or unanswered question"
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |

### Standard Study Types

See [Study Entity](study.md#type) for the full list of standard types.

---

## Study Statuses Vocabulary

**Default file**: `vocabularies/study-statuses.glx`

**Used By**: [Study Entity](study.md#status)

**Purpose**: Indicates the current state of a research project (active, paused, completed, abandoned).

**Standard Templates**: See [Standard Vocabularies - Study Statuses](../5-standard-vocabularies/#study-statuses) for the complete default vocabulary.

### Structure

```yaml
study_statuses:
  active:
    label: "Active"
    description: "Currently being researched"

  paused:
    label: "Paused"
    description: "Temporarily on hold, expected to resume"

  completed:
    label: "Completed"
    description: "Research goals met; no further work planned"

  abandoned:
    label: "Abandoned"
    description: "Research will not be continued"
```

### Fields

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label |
| `description` | No | Detailed description |

### Standard Study Statuses

See [Study Entity](study.md#status) for the full list of standard statuses.

---

## Sex Types Vocabulary

**Default file**: `vocabularies/sex-types.glx`

**Used By**: [Person Entity](person.md) via the `sex` person property.

**Purpose**: Defines the recorded-sex values used in source documents (GEDCOM `SEX`, census enumerations, vital records). For self-identified gender identity, see the Gender Types Vocabulary below.

**Standard Templates**: See [Standard Vocabularies — Sex Types](../5-standard-vocabularies/#sex-types) for the complete default vocabulary.

### Standard Sex Types

| Key | Label | GEDCOM | Description |
|-----|-------|--------|-------------|
| `male` | Male | `M` | Recorded as male in source documents |
| `female` | Female | `F` | Recorded as female in source documents |
| `unknown` | Unknown | `U` | Source was consulted but sex could not be determined |
| `not_recorded` | Not Recorded | — (import-only `N` from GEDCOM 5.5.x; export emits `U` on 7.0 and `N` on 5.5.x) | Source does not contain a sex field |
| `other` | Other | `X` | Recorded value outside the male/female/unknown categories |

---

## Gender Types Vocabulary

**Default file**: `vocabularies/gender-types.glx`

**Used By**: [Person Entity](person.md) via the `gender` person property.

**Purpose**: Defines self-identified gender identity values, primarily relevant for modern records and living persons. For sex as recorded in historical sources, see the Sex Types Vocabulary above. GEDCOM has no direct mapping for gender identity (it defers to `FACT`); archives may extend entries with a `gedcom:` field if they choose to export identity to a specific tag.

**Standard Templates**: See [Standard Vocabularies — Gender Types](../5-standard-vocabularies/#gender-types) for the complete default vocabulary.

### Standard Gender Types

| Key | Label | Description |
|-----|-------|-------------|
| `male` | Male | Self-identified as male |
| `female` | Female | Self-identified as female |
| `nonbinary` | Non-binary | Self-identified as non-binary |
| `other` | Other | Self-identified gender outside the male/female/non-binary categories |

---

## Legal Statuses Vocabulary

**Default file**: `vocabularies/legal-statuses.glx`

**Used By**: [Relationship Entity](relationship.md) via the `legal_status` relationship property, primarily for distinguishing forms of coerced labor on the `enslavement` relationship type.

**Purpose**: Captures the legal form under which a relationship operated when the distinction is historically meaningful (e.g., chattel slavery vs. indentured servitude vs. debt bondage).

**Standard Templates**: See [Standard Vocabularies — Legal Statuses](../5-standard-vocabularies/#legal-statuses) for the complete default vocabulary.

### Standard Legal Statuses

| Key | Label | Description |
|-----|-------|-------------|
| `chattel` | Chattel Slavery | Lifelong, hereditary enslavement with the enslaved person treated as transferable property |
| `indentured` | Indentured Servitude | Fixed-term labor contract; may have been entered voluntarily or under coercion |
| `debt_bondage` | Debt Bondage | Servitude pledged against a debt, lasting until the debt is repaid |
| `apprenticeship` | Apprenticeship | Trade-learning contract; in some jurisdictions used post-emancipation as a euphemism for continued enslavement of free children of color |

---

## Source Natures Vocabulary

**Default file**: `vocabularies/source-natures.glx`

**Used By**: [Source Entity](source.md#source-classification-evidence-explained) via the `source_nature` source property.

**Purpose**: Classifies a source by how it was produced relative to the event it documents, following the "source" axis of [Evidence Explained](https://www.evidenceexplained.com/) (Elizabeth Shown Mills, 4th ed., 2024). This axis is independent of the information-quality axis below — a source carries one nature but may convey both primary and secondary information.

**Standard Templates**: See [Standard Vocabularies — Source Natures](../5-standard-vocabularies/#source-natures) for the complete default vocabulary.

### Standard Source Natures

| Key | Label | Description |
|-----|-------|-------------|
| `original` | Original Source | A record in its first-recorded or first-issued form, created at or near the time of the event (e.g., an original vital register, a deed as filed, a first-generation photograph) |
| `derivative` | Derivative Source | A source produced from an earlier one by copying, abstracting, transcribing, indexing, or translating (e.g., a published transcription, a database index, a later certified copy) |
| `authored` | Authored Work | A source that selects, analyzes, narrates, or synthesizes information from other sources into a new work (e.g., a compiled genealogy, a county history, a journal article) |

---

## Information Types Vocabulary

**Default file**: `vocabularies/information-types.glx`

**Used By**: [Source Entity](source.md#source-classification-evidence-explained) via the `information_type` source property.

**Purpose**: Classifies the information a source conveys by the informant's relationship to the event, following the "information" axis of Evidence Explained. A single source can carry both primary and secondary information (a death certificate records the death firsthand but the deceased's birth date secondhand); at the source level this records the predominant or default quality, with fact-level variation expressed per item.

**Standard Templates**: See [Standard Vocabularies — Information Types](../5-standard-vocabularies/#information-types) for the complete default vocabulary.

### Standard Information Types

| Key | Label | Description |
|-----|-------|-------------|
| `primary` | Primary Information | Reported by someone with firsthand knowledge — an eyewitness or participant recording at or near the time of the event |
| `secondary` | Secondary Information | Reported by someone without firsthand knowledge — secondhand, hearsay, or recorded substantially after the event |
| `indeterminate` | Indeterminate Information | The informant or origin of the information cannot be determined, so its primary/secondary character is unknown (Evidence Explained: "undetermined") |

---

## Property Vocabularies

Property vocabularies define the custom properties available for each entity type. These properties represent "concluded" or "accepted" values and support flexible, extensible data modeling beyond the standard entity fields.

### Overview

Property vocabularies enable archives to:

- Define custom properties for any entity type
- Control property value types (string, date, integer, boolean)
- Validate entity references for reference-type properties
- Support temporal properties that change over time
- Extend GENEALOGIX for domain-specific needs

### Files

Property vocabulary files are included in the `vocabularies/` directory:

```text
vocabularies/
├── person-properties.glx
├── event-properties.glx
├── relationship-properties.glx
├── place-properties.glx
├── media-properties.glx
├── repository-properties.glx
├── source-properties.glx
└── citation-properties.glx
```

### Person Properties Vocabulary

**Default file**: `vocabularies/person-properties.glx`

**Used By**: [Person Entity](person.md#properties)

**Purpose**: Defines properties that can be set on person entities (name, sex, gender, occupation, residence, etc.)

### Standard Properties

GENEALOGIX provides standard person properties:

| Property | Type | Temporal | GEDCOM | Description |
|----------|------|----------|--------|-------------|
| `name` | string (with fields) | Yes | | Person's name as recorded, with optional structured fields (type, given, surname, prefix, suffix, etc.) |
| `sex` | `vocabulary_type: sex_types` | Yes | SEX | Sex as recorded in source documents (M/F/X/U → male/female/other/unknown; absent → not_recorded) |
| `gender` | `vocabulary_type: gender_types` | Yes | | Self-identified gender identity (no direct GEDCOM tag; GEDCOM 7.0 defers to FACT) |
| `occupation` | string | Yes | OCCU | Profession or trade |
| `title` | string | Yes | TITL | Nobility or honorific title |
| `residence` | places | Yes | | Place of residence |
| `religion` | string | Yes | RELI | Religious affiliation |
| `education` | string | Yes | EDUC | Educational attainment |
| `ethnicity` | string | Yes | | Ethnic background |
| `race` | string | Yes | | Racial classification as recorded in historical documents |
| `nationality` | string | Yes | NATI | National citizenship |
| `caste` | string | Yes | CAST | Caste, tribe, or social group |
| `national_id` | string | No | SSN | National identification number (e.g., US SSN, UK NI number, Canadian SIN, Australian TFN). GEDCOM `SSN` maps here. |
| `primary_name` | string | No | | Simple display name for the person, used as a fallback when the structured `name` property is not available |
| `external_ids` | string (multi) | No | EXID | External identifiers from other systems |
| `living` | boolean | No | | Opt-in marker that the person is currently living; honored by `glx export --privatize-living` (see [#288](https://github.com/genealogix/glx/issues/288)) |

**Upgrading archives from earlier betas.** Several standard keys were renamed or moved in the beta.11 and beta.12 releases; `glx migrate` rewrites existing archives in place, one flag per change: `--rename-ssn-to-national-id` (person `ssn` → `national_id`), `--rename-gender-to-sex` (the pre-split `gender` property → `sex`), `--confidence-disputed-to-status` (assertion `confidence: disputed` → `status: disputed`), `--source-description-to-property` and `--media-description-to-property` (top-level `description` → `properties.description`), and `--strip-event-title-year` (stale `(YEAR)` suffix on imported event titles). See `glx migrate --help` for details.

### Event Properties Vocabulary

**Default file**: `vocabularies/event-properties.glx`

**Used By**: [Event Entity](event.md#properties)

**Purpose**: Defines properties that can be set on event entities

Event properties are generally less common than person properties, since most event data is structural (type, date, place, participants). Standard properties include:

- `age_at_event` - Age of the person at the time of the event (GEDCOM: AGE)
- `cause` - Cause of the event, e.g., cause of death (GEDCOM: CAUS)
- `event_subtype` - Further classification of the event type (GEDCOM: TYPE)
- `marriage_type` - Free-text `MARR TYPE` value preserved on import (civil, religious, common law, …)
- `name_as_recorded` - **Participant-level only**: set under `event.participants[].properties`, not `event.properties`. The participant's name as written in the source (structured, with name fields)
- `named` - **Participant-level only**: boolean; `false` when the source counts the participant without naming them (a tick mark in a head-only census household). See [Census Households](event.md#census-households)
- `relationship_to_head` - **Participant-level only**: relationship to the head of household as written in the source (head, wife, son, boarder...)
- `description` - Event description

**Note:** Event timing and location are handled by the `date` and `place` fields directly on the event, not as properties. The `notes` field is a standard entity field available on all entity types, not a property.

### Relationship Properties Vocabulary

**Default file**: `vocabularies/relationship-properties.glx`

**Used By**: [Relationship Entity](relationship.md#properties)

**Purpose**: Defines properties that can be set on relationship entities

Standard properties include:

- `started_on` - When the relationship began
- `ended_on` - When the relationship ended
- `location` - Location of the relationship
- `description` - Relationship description
- `number_of_children` - Recorded number of children of a couple (GEDCOM `FAM.NCHI`)
- `legal_status` - Legal form of a coerced-labor relationship (validated against `legal_statuses`)
- `name_as_recorded` - **Participant-level only**: set under `relationship.participants[].properties`, not `relationship.properties`. The participant's name as written in the source (structured, with name fields)

Use `started_on` / `ended_on` only when the boundary is not modelled as an event; setting one alongside the matching `start_event` / `end_event` generates a warning (see [Relationship - Properties](relationship.md#properties)).

### Place Properties Vocabulary

**Default file**: `vocabularies/place-properties.glx`

**Used By**: [Place Entity](place.md#properties)

**Purpose**: Defines properties that can be set on place entities

Standard properties include:

- `existed_from` - When the place came into existence
- `existed_to` - When the place ceased to exist
- `population` - Population count (temporal)
- `description` - Place description
- `jurisdiction` - Formal jurisdiction identifier or code
- `place_format` - Standard format string for place hierarchy
- `alternative_names` - Historical or alternate names for a place (temporal, multi-value)
- `external_ids` - External identifiers from geographic databases (GeoNames, Wikidata, etc.)

### Media Properties Vocabulary

**Default file**: `vocabularies/media-properties.glx`

**Used By**: [Media Entity](media.md#properties)

**Purpose**: Defines properties that can be set on media entities

Standard properties include:

- `description` - Detailed description of the media content
- `subjects` - People or entities depicted/recorded
- `width` - Width in pixels (for images/video)
- `height` - Height in pixels (for images/video)
- `duration` - Duration in seconds (for audio/video)
- `file_size` - File size in bytes
- `crop` - Crop coordinates for images
- `medium` - Physical medium type
- `original_filename` - Original filename when imported
- `source_path` - The imported GEDCOM's `FILE` reference, when recorded with `glx import --media-source-paths`
- `external_ids` - External media identifiers with optional authority (multi-value, GEDCOM: EXID or REFN)
- `photographer` - Person who captured the media
- `location` - Location where media was captured
- `blob_size` - Length in bytes of the encoded GEDCOM 5.5.1 BLOB text (pre-decode), when imported from a BLOB record

### Repository Properties Vocabulary

**Default file**: `vocabularies/repository-properties.glx`

**Used By**: [Repository Entity](repository.md#properties)

**Purpose**: Defines properties that can be set on repository entities for contact information, access details, and holdings

Standard properties include:

- `phones` - Phone number(s) for the repository
- `emails` - Email address(es) for the repository
- `fax` - Fax number
- `access_hours` - Hours of operation/access
- `access_restrictions` - Any restrictions on access (appointment required, subscription, etc.)
- `holding_types` - Types of materials held (microfilm, digital, books, etc.)
- `external_ids` - External identifiers from other systems (FamilySearch, WikiTree, etc.)

### Source Properties Vocabulary

**Default file**: `vocabularies/source-properties.glx`

**Used By**: [Source Entity](source.md#properties)

**Purpose**: Defines properties that can be set on source entities for bibliographic metadata

Standard properties include:

- `description` - Free-text description of the source (round-trips through GEDCOM `SOUR.TEXT`/`SOUR.NOTE`; demoted from a top-level Source field in #667)
- `abbreviation` - Short reference name or title for the source (from GEDCOM ABBR)
- `call_number` - Repository catalog or call number (from GEDCOM CALN)
- `events_recorded` - Types of events this source documents (from GEDCOM EVEN)
- `agency` - Agency responsible for creating/maintaining this source (from GEDCOM AGNC)
- `coverage` - Geographic or temporal scope of source content
- `external_ids` - External identifiers from other systems
- `publication_info` - Publication details: publisher, place, edition (from GEDCOM PUBL)
- `url` - Web address where the source can be accessed online (e.g., FamilySearch, Ancestry)
- `source_nature` - Evidence Explained source classification: original, derivative, or authored (validated against `source_natures`)
- `information_type` - Evidence Explained information classification: primary, secondary, or indeterminate (validated against `information_types`)

### Citation Properties Vocabulary

**Default file**: `vocabularies/citation-properties.glx`

**Used By**: [Citation Entity](citation.md#properties)

**Purpose**: Defines properties that can be set on citation entities for locator, transcription, record-level links, and external identifier details

Standard properties include:

- `locator` - Location within source where cited material can be found (page number, film number, image number, entry reference, etc.; from GEDCOM PAGE)
- `text_from_source` - Transcription or excerpt of relevant text from the source (from GEDCOM TEXT)
- `source_date` - Date when the source recorded the information (from GEDCOM DATE)
- `accessed` - Date when an online source or digital record was last accessed or retrieved
- `url` - Direct web address for the specific cited material (e.g., a permalink to a record or image viewer)
- `original_place_name` - Verbatim place name from the source before normalization to a place entity
- `external_ids` - Identifiers from external systems for the specific cited record (e.g., FamilySearch ARK, Ancestry record ID; multi-value)

### Property Definition Structure

Each property in a property vocabulary is defined with the following fields:

```yaml
person_properties:
  sex:
    label: "Sex"
    description: "Sex as recorded in source documents"
    vocabulary_type: sex_types
    temporal: true

  gender:
    label: "Gender"
    description: "Self-identified gender identity"
    vocabulary_type: gender_types
    temporal: true

  occupation:
    label: "Occupation"
    description: "Profession or trade"
    value_type: string
    temporal: true
    gedcom: "OCCU"

  residence:
    label: "Residence"
    description: "Place where person lived"
    reference_type: places
    temporal: true
```

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label for the property |
| `description` | No | Detailed description of the property |
| `value_type` | No* | Data type: `string`, `date`, `integer`, or `boolean` |
| `reference_type` | No* | Entity type for references: `persons`, `places`, `events`, `relationships`, `sources`, `citations`, `repositories`, `media`, `assertions` |
| `vocabulary_type` | No* | Vocabulary that constrains allowed values (e.g., `sex_types`, `gender_types`). Values not found in the vocabulary produce a **warning**, not an error — archives may use values before adding them to their vocabulary |
| `temporal` | No | Whether property can change over time (default: false) |
| `multi_value` | No | Whether property can have multiple values as an array (default: false) |
| `gedcom` | No | Corresponding GEDCOM tag for import/export mapping (e.g., `OCCU`, `PAGE`) |
| `fields` | No | Sub-schema for structured property components (see below) |

***Exactly one of `value_type`, `reference_type`, or `vocabulary_type` must be specified** (there is no implicit default)

### Multi-Value Properties

Some properties naturally have multiple values. For example, a repository may have several phone numbers, or a media item may depict multiple people. The `multi_value` attribute indicates that a property accepts an array of values.

#### Defining Multi-Value Properties

```yaml
repository_properties:
  phones:
    label: "Phone Numbers"
    description: "Telephone numbers for the repository"
    value_type: string
    multi_value: true

  emails:
    label: "Email Addresses"
    description: "Email addresses for the repository"
    value_type: string
    multi_value: true

media_properties:
  subjects:
    label: "Subjects"
    description: "People depicted in the media"
    reference_type: persons
    multi_value: true
```

#### Using Multi-Value Properties in Data

When a property has `multi_value: true`, provide values as a YAML array:

```yaml
repositories:
  repository-family-history-library:
    name: "Family History Library"
    properties:
      phones:
        - "+1 801-240-2584"
        - "+1 801-240-2331"
      emails:
        - "fhl@familysearch.org"
        - "research@familysearch.org"
      holding_types:
        - "microfilm"
        - "digital"
        - "books"
```

For reference properties with `multi_value: true`:

```yaml
media:
  media-family-photo:
    uri: "media/files/family-reunion-1985.jpg"
    properties:
      subjects:
        - person-john
        - person-mary
        - person-sarah
```

#### Multi-Value with Temporal Properties

A property can be both `multi_value: true` and `temporal: true`. The value is then a single list of dated entries with one scalar `value` each — one entry per value, and entries may share a date. Do not nest an array inside an entry's `value`; the validator checks each entry's `value` against the declared `value_type` and warns on a list:

```yaml
person_properties:
  nicknames:
    label: "Nicknames"
    description: "Informal names used for the person"
    value_type: string
    multi_value: true
    temporal: true
```

```yaml
persons:
  person-john:
    properties:
      nicknames:
        - value: "Johnny"
          date: "FROM 1950 TO 1970"
        - value: "Jack"
          date: "FROM 1950 TO 1970"
        - value: "Big John"
          date: "FROM 1970"
        - value: "J.D."
          date: "FROM 1970"
```

#### Validation Behavior

- **Single value for multi_value property**: Validators should accept a single value (not in array) and treat it as a one-element array
- **Array for non-multi_value property**: Validators should issue an error if an array is provided for a property without `multi_value: true`

### Structured Properties with Fields

Some properties benefit from having structured sub-components. For example, a person's name can be stored as a simple string but may also include parsed components like given name, surname, prefix, etc. The `fields` attribute allows you to define this structured breakdown in the vocabulary.

#### Defining Fields

```yaml
person_properties:
  name:
    label: "Name"
    description: "Person's name as recorded, with optional structured breakdown"
    value_type: string
    temporal: true
    fields:
      type:
        label: "Name Type"
        description: "Classification of name usage or origin. Standard values: birth, married, maiden, alias, aka, immigrant, anglicized, religious, formal, professional, as_recorded"
      prefix:
        label: "Prefix"
        description: "Honorific prefix (Dr., Rev., Hon.)"
      given:
        label: "Given Name"
        description: "Given/first name(s)"
      nickname:
        label: "Nickname"
        description: "Familiar or descriptive name"
      surname_prefix:
        label: "Surname Prefix"
        description: "Article or prefix (von, van, de)"
      surname:
        label: "Surname"
        description: "Family name"
      suffix:
        label: "Suffix"
        description: "Generational suffix (Jr., Sr., III)"
```

#### Field Definition Structure

Each field in the `fields` map is defined with:

| Field | Required | Description |
|-------|----------|-------------|
| `label` | Yes | Human-readable label for the field |
| `value_type` | No | Data type for the field value (e.g., `string`, `date`, `integer`) |
| `description` | No | Detailed description of the field |

#### Using Structured Properties in Data

When a property has `fields` defined, the property value can be either:

1. **Simple value** - Just a string:

   ```yaml
   properties:
     name: "John Smith"
   ```

2. **Structured value** - Object with `value` and optional `fields`:

   ```yaml
   properties:
     name:
       value: "John Smith"
       fields:
         given: "John"
         surname: "Smith"
   ```

3. **Temporal list** - For properties with `temporal: true`:

   ```yaml
   properties:
     name:
       - value: "Mary Johnson"
         date: "1850"
         fields:
           given: "Mary"
           surname: "Johnson"
       - value: "Mary Smith"
         date: "FROM 1875"
         fields:
           given: "Mary"
           surname: "Smith"
   ```

   Entries in a temporal list may omit `date` (an *undated list*, for values known without dates), and dated and undated entries may be mixed. For properties that are also `multi_value: true`, list one entry per value; each entry's `value` stays a scalar (see [Multi-Value with Temporal Properties](#multi-value-with-temporal-properties)). These are the same shapes described under [Core Concepts - Temporal Properties](../2-core-concepts.md#temporal-properties) and [Structured Properties](../2-core-concepts.md#structured-properties).

#### When to Use Fields

Use `fields` when:

- A property has well-known components (name → given, surname, etc.)
- You want to preserve both the original recorded value and parsed components
- Different sources may record different components
- You need to support searching or sorting by component

The `value` field should always contain the complete value as recorded, while `fields` provides the optional parsed breakdown. This design:

- Preserves the original source data
- Allows flexible parsing (not all sources have all components)
- Supports temporal changes (name changes over time)
- Enables rich querying and display

#### Field Validation

When validating structured properties with `fields`, the following rules apply:

**All Fields Are Optional**

Fields defined in a vocabulary are never required. You can provide any subset of the defined fields:

```yaml
properties:
  name:
    value: "Dr. John Smith Jr."
    fields:
      given: "John"
      surname: "Smith"
      # prefix and suffix omitted - this is valid
```

**Unknown Fields Generate Warnings**

If a property value includes fields not defined in the vocabulary, validators should issue a warning (not an error). This allows archives to capture additional data while encouraging consistency:

```yaml
properties:
  name:
    value: "John Smith"
    fields:
      given: "John"
      surname: "Smith"
      clan: "MacLeod"  # WARNING: unknown field if not defined in vocabulary
```

**The `value` Field**

When a property has a natural single-value representation, include `value` alongside `fields` to preserve the original recorded form:

```yaml
# Value + fields: preserves original while providing structure
properties:
  name:
    value: "John Smith"
    fields:
      given: "John"
      surname: "Smith"
```

When there is no natural single-value representation, fields-only is valid. A fields-only value is written as a bare map of the field values, with no `value` key and no `fields:` wrapper:

```yaml
# Fields only: appropriate for structured data like coordinates
properties:
  crop:
    top: 450
    left: 100
    width: 800
    height: 200
```

#### Custom Structured Properties

You can define `fields` for any custom property:

```yaml
person_properties:
  # Custom structured property for address
  mailing_address:
    label: "Mailing Address"
    description: "Postal address with structured components"
    value_type: string
    temporal: true
    fields:
      street:
        label: "Street Address"
        description: "House number and street name"
      city:
        label: "City"
        description: "City or town"
      state:
        label: "State/Province"
        description: "State, province, or region"
      postal_code:
        label: "Postal Code"
        description: "ZIP or postal code"
      country:
        label: "Country"
        description: "Country name"
```

Usage:

```yaml
properties:
  mailing_address:
    value: "123 Main St, Springfield, IL 62701, USA"
    fields:
      street: "123 Main St"
      city: "Springfield"
      state: "IL"
      postal_code: "62701"
      country: "USA"
```

### Temporal Properties

Properties marked with `temporal: true` support capturing how values change over time:

```yaml
properties:
  occupation:
    - value: "blacksmith"
      date: "1880"
    - value: "farmer"
      date: "FROM 1885 TO 1920"
  residence:
    - value: "place-leeds"
      date: "1900"
    - value: "place-london"
      date: "FROM 1920 TO 1950"
```

See [Core Concepts - Data Types - Temporal Properties](../2-core-concepts.md#temporal-properties) for complete documentation.

### Adding Additional Properties

Add additional properties for archive-specific needs:

```yaml
person_properties:
  # Standard properties...

  # Additional properties
  militia_service:
    label: "Militia Service"
    description: "Service in local militia"
    value_type: string
    temporal: true

  land_holdings:
    label: "Land Holdings"
    description: "Land owned by person"
    reference_type: places
    temporal: true
```

### Context-Aware Validation

Assertions use property vocabularies for context-aware property validation:

```yaml
assertions:
  assertion-john-occupation:
    subject:
      person: person-john
    property: occupation  # Validated against person_properties
    value: "blacksmith"
    citations: [citation-trade-directory]
    confidence: high
```

The validator:

1. Determines the subject's entity type from the typed reference (person, event, relationship, or place)
2. Looks up the appropriate property vocabulary for that type
3. Validates the `property` against the vocabulary
4. **Emits warnings for unknown properties** (allows flexibility for emerging properties)
5. Validates the value according to the property's `value_type` or `reference_type`
6. **Emits errors for broken references** when a property is defined with `reference_type` but the referenced entity doesn't exist

Structural entity fields are valid `property` targets without a vocabulary entry: `date`, `place`, `title`, and `type` on event subjects; `name`, `type`, `parent`, `latitude`, and `longitude` on place subjects; `type`, `start_event`, and `end_event` on relationship subjects. `property: date` on an event is the most common assertion in the specification's examples.

> **Implementation status:** steps 5 and 6 describe the intended behavior. `glx validate` does not yet check an assertion's `value`, so a value of the wrong type, or one naming an entity that does not exist, is accepted silently. The missing reference check is tracked in [#1717](https://github.com/genealogix/glx/issues/1717).

---

## Vocabulary Validation

The `glx validate` command performs comprehensive validation with different severity levels:

### Validation Errors (Hard Failures)

The following issues cause validation to fail:

1. **Unknown vocabulary values on top-level entity type fields**: Values used on structural entity fields (`event.type`, `relationship.type`, `place.type`, `source.type`, `repository.type`, `media.type`, `participant.role`, `assertion.confidence`, `study.type`, `study.status`, `research_log.status`, `search.result`) must resolve in the corresponding vocabulary. Out-of-vocabulary values here are hard errors so that misspelled or unknown structural types fail loudly.

   ```yaml
   # Error: bogus_event_type not in event_types vocabulary
   events:
     event-test:
       type: bogus_event_type  # ERROR
       participants:
         - person: person-john
   ```

2. **Broken entity references**: All entity references must point to existing entities

3. **Broken property references**: Properties defined with `reference_type` must reference existing entities

   ```yaml
   # Error: place-nonexistent doesn't exist
   persons:
     person-john:
       properties:
         residence: place-nonexistent  # ERROR if residence has reference_type: places
   ```

4. **Structural validation**: Files must follow proper YAML/JSON structure and schema (JSON Schema pass).

Note: this hard-error rule covers *structural* type fields. Unknown values on properties declared with `vocabulary_type:` (e.g. the `gender` person property pointing at `gender_types`) are warnings, not errors — see the next section — so archives can experiment with new identity terms before formally adding them to the vocabulary.

### Validation Warnings (Soft Failures)

The following issues generate warnings but don't fail validation:

1. **Unknown property definitions**: Properties used but not defined in property vocabularies

   ```yaml
   # Warning: custom_field not in person_properties vocabulary
   persons:
     person-john:
       properties:
         custom_field: "some value"  # WARNING: unknown property
   ```

2. **Unknown assertion properties**: Properties used but not defined in property vocabularies

   ```yaml
   # Warning: custom_property not in person_properties vocabulary
   assertions:
     assertion-custom:
       subject:
         person: person-john
       property: custom_property  # WARNING: unknown property
       value: "some value"
       sources: [source-family-bible]
   ```

3. **Out-of-vocabulary values**: Property values not found in the vocabulary referenced by `vocabulary_type`. This is a warning (not an error) because archives may use a value before adding it to their vocabulary file

   ```yaml
   # Warning: 'two-spirit' not found in gender_types vocabulary
   persons:
     person-jane:
       properties:
         gender: two-spirit  # WARNING: not in gender_types vocabulary
   ```

4. **Participant role used outside its `applies_to`**: A role whose `applies_to` excludes the context it is used in (see [applies_to semantics](#applies_to-semantics))

   ```yaml
   # Warning: 'subject' applies_to [event], used on a relationship
   relationships:
     rel-same:
       type: possibly_same_person
       participants:
         - person: person-a
           role: subject  # WARNING: role not meant for relationships
         - person: person-b
   ```

Warnings allow flexibility for emerging properties and rapid data entry while still notifying researchers of potential issues.

### Example Validation Output

```bash
$ glx validate

✓ vocabularies/event-types.glx
✓ vocabularies/relationship-types.glx
✓ events/event-birth.glx
✓ relationships/rel-marriage.glx

⚠ persons/person-john.glx
  - WARNING: property 'custom_field' not defined in person_properties vocabulary

❌ events/event-custom.glx
  - ERROR: event type 'unknown-type' not found in vocabularies/event-types.glx
  - ERROR: place reference 'place-nonexistent' not found
```

---

## Creating Additional Types

### Step 1: Add to Vocabulary File

```yaml
event_types:
  # ... standard types ...

  # Additional types
  land-grant:
    label: "Land Grant"
    description: "Receipt of land grant or patent"
    category: "legal"
    gedcom: "_LAND"  # Non-standard GEDCOM tag
```

### Step 2: Use in Entity

```yaml
events:
  event-john-land-grant:
    type: land-grant  # Custom type from vocabulary
    date: "1850-03-10"
    place: place-indiana
    participants:
      - person: person-john
        role: subject
    notes: "160 acres in Howard County"
```

### Step 3: Validate

```bash
$ glx validate events/event-land-grant.glx
✓ events/event-land-grant.glx
  - event type 'land-grant' found in vocabulary
```

---

## Best Practices

### Use Standard Types First

Before creating custom types, check if standard types meet your needs. Standard types:

- Ensure GEDCOM compatibility
- Work with most genealogy software
- Are understood by other researchers

### Document Additional Types

When adding additional types:

- Provide clear `label` and `description`
- Document why the additional type is needed
- Include GEDCOM mapping if possible (use `_TAG` format for custom GEDCOM tags)

### Keep Vocabularies Consistent

- Use consistent naming conventions (lowercase with underscores)
- Group related types together
- Add comments to explain complex types
- Version vocabulary files alongside schema updates

### Share Vocabularies

- Additional vocabularies can be shared between archives
- Archives working on similar research can standardize additional types
- Consider submitting useful types as proposals for standard types

---

## Vocabulary Extensibility

Vocabularies support various extension mechanisms:

### Additional Fields

Add custom fields to vocabulary entries:

```yaml
event_types:
  baptism:
    label: "Baptism"
    description: "Religious baptism ceremony"
    category: "religious"
    gedcom: "BAPM"
    # Custom fields
    icon: "water-drop"
    color: "#4A90E2"
    requires_place: true
    requires_participants: true
```

### Localization

Add translations for labels:

```yaml
place_types:
  county:
    label: "County"
    label_es: "Condado"
    label_fr: "Comté"
    label_de: "Landkreis"
    description: "County or similar administrative division"
```

---

## Schema Reference

Each vocabulary type has a corresponding JSON Schema for validation:

| Vocabulary | Schema File |
|------------|-------------|
| Event Types | [event-types.schema.json](../schema/v1/vocabularies/event-types.schema.json) |
| Relationship Types | [relationship-types.schema.json](../schema/v1/vocabularies/relationship-types.schema.json) |
| Place Types | [place-types.schema.json](../schema/v1/vocabularies/place-types.schema.json) |
| Source Types | [source-types.schema.json](../schema/v1/vocabularies/source-types.schema.json) |
| Media Types | [media-types.schema.json](../schema/v1/vocabularies/media-types.schema.json) |
| Participant Roles | [participant-roles.schema.json](../schema/v1/vocabularies/participant-roles.schema.json) |
| Repository Types | [repository-types.schema.json](../schema/v1/vocabularies/repository-types.schema.json) |
| Confidence Levels | [confidence-levels.schema.json](../schema/v1/vocabularies/confidence-levels.schema.json) |
| Sex Types | [sex-types.schema.json](../schema/v1/vocabularies/sex-types.schema.json) |
| Gender Types | [gender-types.schema.json](../schema/v1/vocabularies/gender-types.schema.json) |
| Legal Statuses | [legal-statuses.schema.json](../schema/v1/vocabularies/legal-statuses.schema.json) |
| Source Natures | [source-natures.schema.json](../schema/v1/vocabularies/source-natures.schema.json) |
| Information Types | [information-types.schema.json](../schema/v1/vocabularies/information-types.schema.json) |
| Study Types | [study-types.schema.json](../schema/v1/vocabularies/study-types.schema.json) |
| Study Statuses | [study-statuses.schema.json](../schema/v1/vocabularies/study-statuses.schema.json) |
| Search Result Types | [search-result-types.schema.json](../schema/v1/vocabularies/search-result-types.schema.json) |
| Research Log Status Types | [research-log-status-types.schema.json](../schema/v1/vocabularies/research-log-status-types.schema.json) |
| Lead Statuses | [lead-statuses.schema.json](../schema/v1/vocabularies/lead-statuses.schema.json) |
| Person Statuses | [person-statuses.schema.json](../schema/v1/vocabularies/person-statuses.schema.json) |
| Person Properties | [person-properties.schema.json](../schema/v1/vocabularies/person-properties.schema.json) |
| Event Properties | [event-properties.schema.json](../schema/v1/vocabularies/event-properties.schema.json) |
| Relationship Properties | [relationship-properties.schema.json](../schema/v1/vocabularies/relationship-properties.schema.json) |
| Place Properties | [place-properties.schema.json](../schema/v1/vocabularies/place-properties.schema.json) |
| Media Properties | [media-properties.schema.json](../schema/v1/vocabularies/media-properties.schema.json) |
| Repository Properties | [repository-properties.schema.json](../schema/v1/vocabularies/repository-properties.schema.json) |
| Source Properties | [source-properties.schema.json](../schema/v1/vocabularies/source-properties.schema.json) |
| Citation Properties | [citation-properties.schema.json](../schema/v1/vocabularies/citation-properties.schema.json) |

All vocabulary schemas are located in `specification/schema/v1/vocabularies/` and define:

- Required top-level key (e.g., `event_types`, `relationship_types`)
- Required fields for each entry (typically `label`)
- Optional fields (e.g., `description`, `gedcom`)
- Vocabulary keys: the per-vocabulary schemas listed above accept any map key, but the archive-root schema (`glx-file.schema.json`) constrains keys in every vocabulary collection to `^[a-zA-Z0-9_-]+$` — letters, digits, underscores, and hyphens, with no length cap. By convention keys are lowercase with underscores (`parent_child`, `vital_record`), matching the standard vocabularies

Vocabulary files are validated by the `glx validate` command using these schemas.

## See Also

- **[Standard Vocabularies](../5-standard-vocabularies/)** - Complete default vocabulary files with all standard types
- [Core Concepts - Archive-Owned Vocabularies](../2-core-concepts.md#archive-owned-vocabularies)
- [Archive Organization](../3-archive-organization.md) - Where vocabulary files are stored
- [Event Entity](event.md) - Event types vocabulary
- [Relationship Entity](relationship.md) - Relationship types vocabulary
- [Place Entity](place.md) - Place types vocabulary
- [Source Entity](source.md) - Source types vocabulary
- [Media Entity](media.md) - Media types vocabulary
- [Citation Entity](citation.md) - Citation documentation
- [ResearchLog Entity](research-log.md) - Search result types and research log status types vocabularies

---

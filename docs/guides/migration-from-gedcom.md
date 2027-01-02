---
title: Migration from GEDCOM
description: Guide for converting GEDCOM files to GENEALOGIX format.
layout: doc
---

# Migration from GEDCOM Guide

Guide for converting GEDCOM files to GENEALOGIX format using the automated import tool.

Use the [browser converter](../../website/convert.md) to download a single GLX file or a ZIP of a multi-file archive from a GEDCOM file. Extract the ZIP to get the archive folder.

## Key Differences

Understanding how GENEALOGIX differs from GEDCOM helps you get the most out of your migration.

| Aspect | GEDCOM | GENEALOGIX |
|--------|--------|------------|
| **Format** | Custom tag-based text format | YAML |
| **Evidence model** | Source citations attached to facts | Full evidence chains (Source → Citation → Assertion) |
| **Version control** | Monolithic file | Git-native, multi-file archives |
| **IDs** | Sequential references (`@I1@`, `@F1@`) | Typed, descriptive IDs (`person-a3f8d2c1`) |
| **Places** | Flat comma-separated strings | Hierarchical entities with coordinates |
| **Media** | File paths or embedded BLOBs | Media entities with MIME types and metadata |
| **Notes** | Inline or shared text blocks | First-class entity notes |
| **Extensibility** | Underscore-prefixed custom tags | Custom vocabularies |

## Before You Start

### Prerequisites

- The `glx` CLI tool installed ([installation instructions](../../glx/README.md#installation))
- Your GEDCOM file (`.ged`)
- Git installed (recommended for version control)

### Supported GEDCOM Versions

| Version | Support Level |
|---------|--------------|
| GEDCOM 5.5.1 | Full support |
| GEDCOM 7.0 | Full support |

The importer auto-detects the GEDCOM version from the `HEAD.GEDC.VERS` tag. Unknown versions are treated as GEDCOM 5.5.1.

::: tip Check your version
Open your `.ged` file in a text editor and look near the top for a line like `2 VERS 5.5.1` or `2 VERS 7.0`.
:::

## Automated Import

### Basic Usage

```bash
# Import to multi-file archive (default)
glx import family.ged -o family-archive/

# Import to single-file archive
glx import family.ged -o family.glx --format single
```

### Entity IDs

Every imported record gets an ID made of its type and 8 hex characters, such as `person-a3f8d2c1`. The characters are derived from the contents of the GEDCOM file and the order of its records, so:

- Importing the same file again, with the same `--platform`, gives the same IDs.
- Two different files give different IDs, so their archives can be merged without `person-…` in one standing for somebody else in the other.
- A file that changed in any way, such as a newer export of the same tree, gets all new IDs. Import it into a new folder.
- An import into a folder that already has other people stops before writing anything. That includes an archive made by an older version of glx, whose records are numbered (`person-1`). Pass `--add-to-existing` to keep those people and add the imported ones beside them.

IDs in an archive you already have do not change.

### CLI Flags

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--output` | `-o` | (required) | Output file or directory |
| `--format` | `-f` | `multi` | Output format: `multi` or `single` |
| `--no-validate` | | `false` | Skip validation before saving |
| `--verbose` | `-v` | `false` | Show detailed import progress |
| `--media-source-paths` | | `false` | Preserve the media paths as written; folder names may be private |
| `--show-first-errors` | | `10` | Number of validation errors to show (0 for all) |
| `--add-to-existing` | | `false` | Add the imported people beside other people already in the output folder |
| `--platform` | | (detected) | Force a platform adapter instead of detecting it from `HEAD.SOUR` |
| `--list-platforms` | | `false` | List the platform adapters and exit |

### Platform Adapters

Ancestry, Family Tree Maker, RootsMagic and other programs each write their own custom tags. The importer reads the exporting program from the file's `HEAD.SOUR` record and, before converting, rewrites that program's custom tags into the standard GEDCOM structures it already maps. On both plain GEDCOM and GEDZIP imports, `--verbose` prints the adapter it chose and how many tags of each kind it rewrote.

| Platform | `--platform` | Rewrites |
|----------|--------------|----------|
| Ancestry | `ancestry` | `_MILT` → `military_service` event (its value kept as `event_subtype`); `_DCAUSE` → the death event's `cause` (a death event is created if there is none); `_APID` on a citation → `external_ids` plus a `url` to the Ancestry record, on a source → `external_ids`; HTML markup in notes stripped; `_UID` → `external_ids` |
| Family Tree Maker | `ftm` | Same as Ancestry |
| MyHeritage | `myheritage` | `_UID` → `external_ids`; HTML markup in notes stripped |
| RootsMagic | `rootsmagic` | `_UID` → `external_ids` |
| Legacy Family Tree | `legacy` | `_UID` → `external_ids` |
| Findmypast | `findmypast` | `_UID` → `external_ids` |
| Anything else | `generic` | Nothing |

`_UID` is rewritten on individuals, sources and repositories, the records whose external IDs are kept. A custom tag no adapter maps is still preserved on persons under `gedcom_extensions`, exactly as without an adapter. A `_DCAUSE` that carries its own citations, or names a cause when the death event already has one, is left as an extension rather than merged. An adapter only rewrites a structure it can convert without loss: a `_MILT` whose value breaks onto a `CONT` line, whose `TYPE` has sub-records, or that holds a sub-record the event converter does not map (a vendor tag such as `_CUSTOM`, or `RESN`), is left as an extension whole, and a `_UID` or `_APID` with sub-records of its own is left as it is. A `CONC` continuation is folded into the `_MILT` value first. Stripping HTML keeps a link's destination, as `label (url)`, and a note with a link that cannot be paired with its closing tag is kept exactly as written.

### Single-File vs Multi-File

**Single-file** (`--format single`): All entities in one `.glx` file. Best for small archives or sharing.

**Multi-file** (`--format multi`): One entity per file in a directory structure. Best for Git tracking, collaboration, and large archives.

```bash
# Single-file output
glx import family.ged -o family.glx --format single

# Multi-file output creates a directory structure:
# family-archive/
# ├── persons/
# ├── events/
# ├── relationships/
# ├── places/
# ├── sources/
# ├── citations/
# ├── repositories/
# ├── media/
# ├── assertions/
# └── vocabularies/
glx import family.ged -o family-archive/
```

### Import Statistics

After a successful import, the CLI prints a summary of what was created:

```text
✓ Successfully imported to family.glx

Import statistics:
  Persons:       31
  Events:        77
  Relationships: 49
  Places:        5
  Sources:       3
  Citations:     12
  Repositories:  1
  Media:         0
  Assertions:    150
```

### What Gets Imported

The importer processes records in dependency order across multiple passes, handling all standard GEDCOM record types.

**Individuals**: Names (with parsed components), sex, 20+ event types, 8+ property types, external IDs, notes, media references

**Events**: Each imported event receives an auto-generated `title` field for human readability. The format varies by event type:

- Individual events: "Birth of Robert Webb"
- Couple events: "Marriage of John Smith and Jane Doe"
- No participant names: "Census"

Unknown event types fall back to Title Case of the snake_case type (e.g., `military_service` → "Military Service"). Titles are generated from participant names — the event date is omitted because it is already carried by the event's `date` field. Titles are not extracted from the GEDCOM source.

**Families**: Spouse relationships, parent-child relationships (with pedigree types), 9 family event types, media

**Sources and evidence**: Source records with metadata, inline citations, evidence chain construction (Source → Citation → Assertion)

**Places**: Hierarchical place entities built from comma-separated GEDCOM places, with coordinates from MAP/LATI/LONG tags

**Repositories**: Repository records with address, contact info, and type detection

**Media**: Media entities with MIME type resolution, file path rewriting, and BLOB decoding

**Notes**: Both shared notes (GEDCOM 5.5.1 `NOTE` records, GEDCOM 7.0 `SNOTE` records) and inline notes

### Media File Handling

The importer handles three types of media references:

- **Relative file paths**: Copied to `media/files/` in your archive, with paths rewritten automatically. Duplicate filenames are deduplicated (e.g., `photo.jpg` → `photo-2.jpg`), and the source file's basename is preserved in `media.properties.original_filename`. A GEDCOM 7.0 `FILE` payload is a URI reference, so a percent-encoded basename is decoded, and the archive file, its `uri` and `original_filename` all use the decoded name (`CharlotteBront%C3%AB.jpg` → `CharlotteBrontë.jpg`). A malformed encoding, or one that decodes to something that is not a bare filename, keeps the raw basename. GEDCOM 5.5.1 payloads are plain paths and are used verbatim, so a literal `%` survives untouched. When only the other spelling exists next to the GEDCOM (a literal `%`-named file under 7.0), `original_filename` names the file that was actually copied. With `--media-source-paths`, `media.properties.source_path` also keeps the reference's directory, so `photos/photo.jpg` and `backup/photo.jpg` stay distinguishable; it is off by default because folder names can be private. A ref already pointing into `media/files/` (a re-imported GLX export) is not stamped — its basename is the canonicalized name, not an original — unless a collision during the new import renames it, in which case the pre-rename name is recorded.
- **URLs and absolute paths**: Preserved as-is in the media entity's URI field.
- **BLOB data** (GEDCOM 5.5.1): Binary data is decoded and written to files in `media/files/`.

A GEDCOM 7.0 `OBJE` with several `FILE` structures becomes one media entity per `FILE`, because a media entity has one `uri`. Each keeps the object's title, notes, crop and identifiers, plus its own file's format and title, and every record that points to the `OBJE` links all of them.

Imports that write media to the same `media/files/` directory, such as single-file archives side by side, take turns: a second import waits for the first to finish instead of reusing a file the first may still roll back.

::: warning Media source directory
Relative file paths in the GEDCOM are resolved from the directory containing the `.ged` file. Make sure media files are accessible at those paths before importing.
:::

## Field Mapping

### Individual Records (INDI)

#### Events

| GEDCOM Tag | GLX Event Type | Notes |
|------------|---------------|-------|
| `BIRT` | `birth` | Date/place also propagated to person properties |
| `DEAT` | `death` | Date/place also propagated to person properties |
| `CHR` | `christening` | |
| `BURI` | `burial` | |
| `CREM` | `cremation` | |
| `ADOP` | `adoption` | |
| `BAPM` | `baptism` | |
| `BARM` | `bar_mitzvah` | |
| `BATM` | `bat_mitzvah` | |
| `BLES` | `blessing` | |
| `CHRA` | `adult_christening` | |
| `CONF` | `confirmation` | |
| `FCOM` | `first_communion` | |
| `ORDN` | `ordination` | |
| `NATU` | `naturalization` | |
| `EMIG` | `emigration` | |
| `IMMI` | `immigration` | |
| `PROB` | `probate` | |
| `WILL` | `will` | |
| `GRAD` | `graduation` | |
| `RETI` | `retirement` | |
| `EVEN` | `event` | `TYPE` → `event_subtype`. A `TYPE` naming an event type with no tag of its own (`Taxation`, `Voter Registration`, or `<label>: <subtype>`) restores that type, which is how GLX exports those types |
| `ASSO` (under an event) | participant | `ROLE` (7.0), or `RELA` in legacy 5.5.1 event extensions, → participant role; `ROLE OTHER` with a `PHRASE`, or a `RELA`, naming a vocabulary role restores that role. Other declared `ROLE` values retain their meaning in notes when no vocabulary role maps them |

#### Properties

For `OCCU`, `RELI`, `EDUC`, `NATI`, `CAST` and `SSN`, each entry keeps its own `DATE` when present. A single undated value stays a plain string.

| GEDCOM Tag | GLX Property | Notes |
|------------|-------------|-------|
| `NAME` | `name` | Parsed into structured fields (see [Name Conversion](#name-conversion)) |
| `SEX` | `sex` | M→male, F→female, U→unknown, X→other; `N` or empty `SEX` value→not_recorded. A missing `SEX` tag leaves the `sex` property unset. |
| `OCCU` | `occupation` | Temporal property |
| `RELI` | `religion` | |
| `EDUC` | `education` | |
| `NATI` | `nationality` | |
| `CAST` | `caste` | |
| `SSN` | `national_id` | GEDCOM's US-specific Social Security Number maps to the generic `national_id` property |
| `TITL` | `title` | Handles CONT/CONC for long values |
| `RESI` | `residence` | With `PLAC` → temporal person property; without `PLAC` → residence Event entity (preserves date/type/notes) |
| `FACT` | (varies) | Mapped to properties or generic events based on content |
| `EXID` | `external_ids` | GEDCOM 7.0 external identifiers |
| `NOTE` | `notes` | Inline or shared note text |
| `OBJE` | `media` | Media references or embedded media |

#### Special Handling

| GEDCOM Tag | GLX Mapping | Notes |
|------------|-------------|-------|
| `CENS` | Temporal properties + synthetic source | Census records create residence properties and synthetic sources/citations — not events |
| `FAMC` | Parent-child relationship | Deferred until all individuals are processed; uses PEDI for relationship type; STAT and NOTE are kept in the relationship's notes |
| `FAMS` | Spouse link | Used during family processing |
| `NO` | Negative assertion | GEDCOM 7.0 only; creates assertion with `no_` prefix |
| `SOUR` | [Existential assertion](../../specification/4-entity-types/assertion.md#existential-assertions) | A source cited by the `INDI` itself documents the person rather than one fact. A `NOTE` that `glx export` wrote for such an assertion is read back as its status, confidence, date and notes. A confidence level outside the standard vocabulary is kept in the notes, with a warning |

### Family Records (FAM)

#### Participants

| GEDCOM Tag | GLX Mapping | Notes |
|------------|-------------|-------|
| `HUSB` | Participant (role: spouse) | |
| `WIFE` | Participant (role: spouse) | |
| `CHIL` | (via INDI FAMC) | Parent-child relationships created from individual records |

#### Events

| GEDCOM Tag | GLX Event Type | Notes |
|------------|---------------|-------|
| `MARR` | `marriage` | Also sets `start_event` on the relationship |
| `DIV` | `divorce` | Also sets `end_event` on the relationship |
| `ENGA` | `engagement` | |
| `MARB` | `marriage_banns` | |
| `MARC` | `marriage_contract` | |
| `MARL` | `marriage_license` | |
| `MARS` | `marriage_settlement` | |
| `ANUL` | `annulment` | |
| `DIVF` | `divorce_filed` | |
| `EVEN` | `event` | Generic family event; `TYPE` handled as for individual events |

### Source Records (SOUR)

| GEDCOM Tag | GLX Field | Notes |
|------------|-----------|-------|
| `TITL` | `source.title` | |
| `AUTH` | `source.authors` | |
| `PUBL` | `source.properties.publication_info` | |
| `ABBR` | `source.properties.abbreviation` | |
| `REPO` | `source.repository` | With `CALN` stored as `call_number` |
| `TEXT` | `source.properties.description` | |
| `NOTE` | `source.notes` | |
| `DATA.EVEN` | `source.properties.events_recorded` | Event types this source records |
| `DATA.AGNC` | `source.properties.agency` | Responsible agency |
| `DATA.DATE` | `source.date` | |
| `TYPE` | `source.type` | Mapped via source type vocabulary |
| `OBJE` | `source.media` | |
| `EXID` | `source.properties.external_ids` | GEDCOM 7.0 |

::: info Source type inference
If no `TYPE` tag is present, the importer infers the source type from keywords in the title: "census" → `census`, "birth certificate" → `vital_record`, "parish register" → `church_register`, "newspaper" → `newspaper`, and so on.
:::

### Citation Subrecords (SOUR within events)

| GEDCOM Tag | GLX Field | Notes |
|------------|-----------|-------|
| `PAGE` | `citation.properties.locator` | Location within the source |
| `DATA.DATE` | `citation.properties.source_date` | When the source recorded the information |
| `DATA.TEXT` | `citation.properties.text_from_source` | Transcription from source |
| `TEXT` | `citation.properties.text_from_source` | GEDCOM 5.5.1 direct text |
| `QUAY` | `citation.properties.gedcom_quay` | Original integer 0–3 retained for GEDCOM round-trip; not assertion confidence |
| `EXID` | `citation.properties.external_ids` | |
| `WWW` | `citation.properties.url` | Not a standard citation tag; written by some programs and by the Ancestry adapter for `_APID` |
| `NOTE` | `citation.notes` | |
| `OBJE` | `citation.media` | |

### Repository Records (REPO)

| GEDCOM Tag | GLX Field | Notes |
|------------|-----------|-------|
| `NAME` | `repository.name` | |
| `ADDR` | `repository.address`, `.city`, `.state_province`, `.postal_code`, `.country` | Full address with subfields |
| `PHON` | `repository.properties.phones` | |
| `EMAIL` | `repository.properties.emails` | |
| `WWW` | `repository.website` | |
| `NOTE` | `repository.notes` | |
| `TYPE` | `repository.type` | GEDCOM 7.0 |
| `EXID` | `repository.properties.external_ids` | GEDCOM 7.0 |

::: info Repository deduplication
Repositories are automatically deduplicated by name, city, and country. If two GEDCOM REPO records match on these fields, they are merged into a single repository entity.
:::

### Media Records (OBJE)

| GEDCOM Tag | GLX Field | Notes |
|------------|-----------|-------|
| `FILE` | `media.uri` | One media entity per `FILE`. Relative paths rewritten to `media/files/` (percent-decoded for 7.0); source basename kept in `media.properties.original_filename` |
| `FILE._ORIG` | `media.properties.original_filename` | GLX extension: `glx export` writes the original filename here and `glx import` reads it back, so a round trip keeps it |
| `FILE.FORM` | (MIME inference) | GEDCOM 5.5.1 format |
| `FILE.MIME` | `media.mime_type` | GEDCOM 7.0 explicit MIME |
| `FILE.TITL` | `media.title` | |
| `FORM` | (MIME inference) | GEDCOM 5.5.1 format at OBJE level |
| `FORM.MEDI` | `media.properties.medium` | Medium type (photo, document, etc.) |
| `TITL` | `media.title` | |
| `CROP` | `media.properties.crop` | GEDCOM 7.0 crop coordinates |
| `NOTE` | `media.notes` | |
| `EXID` | `media.properties.external_ids` | With `EXID.TYPE` as the identifier type |
| `_OID` | `media.properties.external_ids` | Ancestry media object id, type `ancestry` |
| `_CLON._OID` | `media.properties.external_ids` | Media id in the tree an Ancestry tree was cloned from, type `ancestry_clone` |
| `BLOB` | (decoded to file) | GEDCOM 5.5.1 deprecated binary data |

## Common Challenges

### Name Conversion

GEDCOM names use slash delimiters for surnames and quotes for nicknames. The importer parses these into structured name fields.

**GEDCOM:**

```text
1 NAME Dr. John "Jack" /von Smith/ Jr.
```

**GENEALOGIX:**

```yaml
properties:
  name:
    value: "Dr. John \"Jack\" von Smith Jr."
    fields:
      prefix: "Dr."
      given: "John"
      nickname: "Jack"
      surname_prefix: "von"
      surname: "Smith"
      suffix: "Jr."
```

The importer also handles GEDCOM name substructure tags (`NPFX`, `GIVN`, `NICK`, `SPFX`, `SURN`, `NSFX`) which override the parsed values when present.

**Multiple NAME records** on a single individual are imported as a temporal name list. The `TYPE` subrecord (e.g., `birth`, `married`, `aka`) is preserved as the `type` field. See [Name Variations](../../specification/4-entity-types/person.md#name-variation-examples) for all supported type values.

Recognized surname prefixes include: von, van, de, der, den, del, della, di, da, le, la, du, des, af, av.

### Place Hierarchy

GEDCOM stores places as flat, comma-separated strings (specific to general). The importer builds a proper hierarchy of Place entities with parent references.

**GEDCOM:**

```text
2 PLAC Leeds, Yorkshire, England
```

**GENEALOGIX:**

```yaml
places:
  place-c40a91e7:
    name: "England"
    type: country

  place-5b7d02f3:
    name: "Yorkshire"
    type: county
    parent: place-c40a91e7

  place-e18f6a2c:
    name: "Leeds"
    type: city
    parent: place-5b7d02f3
```

Place types are inferred from the position in the hierarchy, smallest place first (city, county, state, country), and from keywords (cemetery, church, hospital, etc.). A blank slot keeps its position, so in `, Cedar, Iowa, USA` Cedar is a county. A cemetery, church or other site at the start of a line does not count as a position. In a line of more than four other places, the last four get those types and the smaller ones are `locality`. The United States and Canada are always a country, and the place before them is a state when the line also has a smaller place. When several lines name a place, the one that ranks it highest decides its type. Coordinates from `MAP`/`LATI`/`LONG` subrecords are preserved.

Places are deduplicated by name and parent, so "Leeds, Yorkshire, England" appearing in multiple records creates only one set of place entities.

### Date Formats

GEDCOM dates are converted to ISO 8601 format where possible. Qualified and range dates preserve GEDCOM keywords.

| GEDCOM | GENEALOGIX | Description |
|--------|------------|-------------|
| `15 JAN 1850` | `1850-01-15` | Exact date |
| `JAN 1850` | `1850-01` | Month precision |
| `1850` | `1850` | Year precision |
| `ABT 1850` | `ABT 1850` | Approximate |
| `BEF 1920` | `BEF 1920` | Before |
| `AFT 15 MAR 1900` | `AFT 1900-03-15` | After |
| `CAL 1850` | `CAL 1850` | Calculated |
| `EST 1850` | `EST 1850` | Estimated from another event |
| `circa 1850`, `c. 1850`, `about 1850` | `ABT 1850` | Dialect spellings canonicalize |
| `510 BC`, `510 B.C.` | `0510 BCE` | Before the common era (year reads as -510) |
| `BET 1849 AND 1851` | `BET 1849 AND 1851` | Between range |
| `BET 1675 - 1740` | `BET 1675 AND 1740` | Dash for AND canonicalizes |
| `BET JUL AND SEP 1857` | `BET 1857-07 AND 1857-09` | Start takes the end's year |
| `FROM 1900 TO 1950` | `FROM 1900 TO 1950` | Period range |
| `@#DJULIAN@ 15 MAR 1731` | `JULIAN 1731-03-15` | Julian calendar date |
| `@#DHEBREW@ 15 TSH 5765` | `HEBREW 15 TSH 5765` | Hebrew calendar (raw preserved) |
| `@#DFRENCH R@ 1 VEND 0012` | `FRENCH_R 1 VEND 0012` | French Republican (raw preserved) |
| `@#DGREGORIAN@ 15 MAR 1731` | `1731-03-15` | Gregorian (default, no prefix) |

See [Core Concepts - Data Types](../../specification/2-core-concepts.md#data-types) for the complete date format specification.

### Evidence Chains

GEDCOM attaches source citations directly to facts. The importer expands these into complete evidence chains with separate Source, Citation, and Assertion entities.

**GEDCOM:**

```text
0 @I1@ INDI
1 BIRT
2 DATE 15 JAN 1850
2 SOUR @S1@
3 PAGE Page 23
3 DATA
4 TEXT "Born January 15, 1850"
```

**GENEALOGIX:**

```yaml
sources:
  source-9d3c71b0:
    title: "Birth Certificate"
    type: vital_record

citations:
  citation-27ae84d5:
    source: source-9d3c71b0
    properties:
      locator: "Page 23"
      text_from_source: "Born January 15, 1850"

assertions:
  assertion-f06b19c8:
    subject:
      event: event-a3f8d2c1
    property: date
    value: "1850-01-15"
    citations: [citation-27ae84d5]
```

::: tip Assertions require citations
The importer only creates assertions when citations exist. Properties without source citations are stored directly on the entity without an assertion wrapper.
:::

### Pedigree Types

GEDCOM `FAMC.PEDI` tags specify the nature of parent-child relationships. The importer maps these to relationship types.

| PEDI Value | GLX Relationship Type |
|------------|----------------------|
| `birth` | `biological_parent_child` |
| `adopted` | `adoptive_parent_child` |
| `foster` | `foster_parent_child` |
| (empty or `unknown`) | `parent_child` |
| Any other value | `parent_child` |

`PEDI` describes the family as a whole. Ancestry, Family Tree Maker and other programs also write `_FREL` (father) and `_MREL` (mother) under `FAM.CHIL`, one value per parent. Where a parent has one, it decides that parent's relationship type. Case does not matter.

| `_FREL` / `_MREL` Value | GLX Relationship Type |
|-------------------------|----------------------|
| `Natural`, `Birth` or `Biological` | `biological_parent_child` |
| `Adopted` | `adoptive_parent_child` |
| `Foster` | `foster_parent_child` |
| `Step` | `step_parent` |
| `Unknown` | `parent_child` |
| Any other value | The type `PEDI` gives. The value is kept in the relationship's notes, and `glx import` prints a warning |

If `PEDI` matches neither parent's value, it is kept in the notes and `glx import` prints a warning. Export writes `_FREL` and `_MREL` only where `PEDI` cannot say the same: for a step-parent, or for two parents whose types differ.

`FAMC.STAT` and its `PHRASE` become a relationship note such as `GEDCOM STAT: CHALLENGED. Baptism names another father`, beside any `FAMC.NOTE`. Import does not turn the status into an assertion, because `FAMC` carries no citation and an assertion needs one. Export writes the note back as a `NOTE` under `FAMC`, not as `STAT`. `FAMC` covers both parents, and export merges a family with only one of them into the couple's, so a note that is not about every link there says whose it is: `For the link to Abel Example: GEDCOM STAT: DISPROVEN`, or `For one of the links to Abel Example: ...` when the child has another link to that parent without the note. Each parent is worded separately, and one without a name is called `the unnamed parent (HUSB)` or `(WIFE)`, after the tag in the exported `FAM`. Export warns about a note it cannot place in one family, and about a link whose note it writes only once together with another link's. A link marked `DISPROVEN` is still imported as a parent, and `glx import` prints a warning.

### Address Handling

GEDCOM `ADDR` records with subfields (`ADR1`, `ADR2`, `CITY`, `STAE`, `POST`, `CTRY`) are handled in two ways:

1. **Full address text**: Preserved in the entity's address properties
2. **Place hierarchy fallback**: When no `PLAC` tag is present on an event, `ADDR` subfields (`CITY`, `STAE`, `CTRY`) are used to build a place hierarchy

### Residence Records

GEDCOM `RESI` records follow two import paths depending on whether a `PLAC` sub-record is present:

- **With `PLAC`**: Imported as a temporal `residence` person property (a place reference with optional date). This represents a known location of residence.
- **Without `PLAC`**: Imported as a `residence` Event entity. Date, `TYPE` sub-record, notes, and source citations are preserved on the event. This handles bare `RESI Y` records and RESI records with only date/type information.

On GEDCOM export, the two paths reverse: residence person properties export as `RESI` with `PLAC`, and residence events export as `RESI` via the standard event export path.

### Census Records

Census records receive special handling. Instead of creating events, the importer:

1. Creates a synthetic Source and Citation (titled "Census of {date}" or using the `TYPE` subrecord)
2. Creates temporal residence properties on the person when a place is present
3. Links everything through assertions backed by the census citation
4. For family-level `CENS` records, applies the same data to both spouses

## Post-Migration Workflow

### Validate Your Import

```bash
# Validate the imported archive
glx validate family-archive/

# Or for single-file
glx validate family.glx
```

Fix any reported errors and re-validate. Use `--show-first-errors 0` to see all errors at once.

### Review Import Results

After importing, review the results:

- **Entity counts**: Check the import statistics match expectations for your tree
- **Relationships**: Verify parent-child and spouse relationships were created correctly
- **Places**: Review the inferred place hierarchy and types
- **Evidence chains**: Spot-check that source citations created proper assertions

### Enhancement Opportunities

The automated import creates a solid foundation. Consider enhancing:

- **Confidence levels**: Add `confidence: high/medium/low` to assertions
- **Assertion status**: Add `status: proven/speculative/disproven/unresearched` to track research verification (use `unresearched` to flag claims that haven't been investigated yet)
- **Transcriptions**: Add `text_from_source` to citations
- **Place details**: Add coordinates and refine place types
- **Research notes**: Add notes to entities documenting your analysis
- **Custom vocabularies**: Extend vocabulary files for domain-specific event or relationship types

### Git Tracking

Initialize version control for your archive:

```bash
cd family-archive/
git init
git add .
git commit -m "Import from GEDCOM: family.ged"
```

## Troubleshooting

### Common Issues

**"Failed to open GEDCOM file"**
Check that the file path is correct and the file is readable.

**Validation errors after import**
Run with `--no-validate` to skip validation and import anyway, then fix issues manually. Use `--show-first-errors 0` to see all errors.

**Missing media files**
Media files referenced by relative paths must exist alongside the `.ged` file. The importer copies them to `media/files/` in your archive. Check that the files exist at the paths specified in your GEDCOM.

**Garbled text or encoding issues**
The parser handles UTF-8 (with or without BOM) and standard line endings (LF, CRLF, CR). If your file uses a different encoding, convert it to UTF-8 first.

**Large GEDCOM files**
The parser supports files up to 1MB line buffer size. Very large files with long continuation lines should import without issues.

**Extension tags not imported**
Custom tags starting with `_` (e.g., `_MARNM`, `_PRIM`) are recognized but not stored in the GLX output. These are logged as warnings in verbose mode.

## GEDCOM Version Differences

Most differences are handled transparently by the importer, but it helps to know what to expect.

| Feature | GEDCOM 5.5.1 | GEDCOM 7.0 |
|---------|-------------|------------|
| **Shared notes** | `NOTE` records with XRef | `SNOTE` tag |
| **Media MIME types** | Format name in `FILE.FORM` | Media type in `FILE.FORM` |
| **External IDs** | `REFN` with `TYPE` | `EXID` with authority `TYPE` |
| **Negative assertions** | Not supported | `NO` tag (e.g., `NO BIRT`) |
| **Crop coordinates** | Not supported | `CROP` tag on media |
| **Extension schemas** | Convention only (`_` prefix) | `SCHMA` tag with URI definitions |
| **Event associations on export** | Standard INDI-level `ASSO` + `RELA`; event context in `NOTE` | Event-level `ASSO` + `ROLE` |
| **Binary data** | `BLOB` tag (deprecated) | Not supported |
| **Void pointers** | Not used | `@VOID@` for embedded structures |

GEDCOM 5.5.1 exports associations between people using standard person-level structures. Family-event associations appear on each known spouse, with event type, archive event ID, date, place and subjects in notes. The importer restores participants when these notes identify one event; otherwise it retains a referenced social relationship and warns. GEDCOM 7.0 uses structured event associations directly.

## Export and round trips

When exporting back to GEDCOM, identifier authorities are retained as
`REFN.TYPE` in 5.5.1 and `EXID.TYPE` in 7.0. Known short authority names such
as `wikitree` become authority URIs in 7.0; unknown names use an opaque
`urn:glx:external-id:` URI. A bare identifier remains untyped.

An individual's event age belongs to that participant and exports as `AGE`.
In 5.5.1, an event's other participants use individual-level `ASSO` records
with an event-context note. Import restores them when that context identifies
one event. Unscoped or ambiguous associations become referenced `associate`
relationships with the original relation and notes, plus an import warning.

GEDCOM 7.0 media types use `FILE.FORM`. Media with no URI cannot supply the
required file reference: export warns, keeps identifiers at the object level,
and retains the available title and media type in notes where necessary.
It never invents a filename. Long 7.0 values stay on one line, with `CONT`
only for actual newlines; 5.5.1 retains `CONC` wrapping.

## See Also

- [Quickstart Guide](../quickstart.md) - Create a new archive from scratch
- [Entity Types](../../specification/4-entity-types/README.md) - Entity specifications
- [Best Practices](best-practices.md) - Workflow recommendations
- [CLI Documentation](../cli/index.md) - Command reference

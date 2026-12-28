# RFC: Typed media regions

Status: Draft for discussion. This proposal does not change the GLX spec, schema, CLI, or MCP server.

## Why

A group photo can depict several people. A scan can contain multiple passages worth citing. Today, `media.properties.subjects` identifies people at the file level and `media.properties.crop` describes a display crop. Neither answers “which face is Rita?” or “where on this page did you read that?” We want reusable annotations on the source file, without creating a separate image for every region.

## Proposal

Add a repeatable, structured `media.properties.regions` property. The property's value comes from an archive-owned `media_region_types` vocabulary. Start with `face`, `text`, and `artifact`. The property uses existing `value` / `fields` syntax; typed nested references (see [Nested Person references](#nested-person-references)), bounds and kind-specific constraints would need implementation. Do not change the meaning of `subjects` or `crop`.

V1 adds a **new top-level vocabulary collection**, `media_region_types`. Current GLX readers do not recognize it: the loader ignores the unknown top-level key, so loading and saving an archive with one of them loses the collection. Like other [archive-owned vocabularies](../../specification/4-entity-types/vocabularies.md), it can be declared in any archive `.glx` file; `vocabularies/media-region-types.glx` is the suggested path, not part of resolution. V1 must register and preserve the collection in the schema, loader, serializer, init/import, and split/join. The round-trip guarantee applies only to readers that implement the collection: they must keep its definitions, and keep the value and fields of any region whose kind they cannot act on.

The canonical standard set is a new template, `specification/5-standard-vocabularies/media-region-types.glx`, containing the `face`, `text`, and `artifact` entries shown below. V1 adds it to the embedded templates and to the documented list of standard vocabularies, and adds `regions` and `region_basis` to the standard `media-properties.glx`. The existing fallback rules apply. An archive that does not define `media_region_types` uses the standard set; one that does define it replaces the standard set as a whole, so kinds it leaves out are unknown in that archive. The two property definitions fall back individually.

| Field | Meaning |
| --- | --- |
| `id` | Required, stable ID unique within the media entity; references use the media ID and region ID together. Never use array position as identity. |
| `x`, `y`, `width`, `height` | Required integer pixel coordinates, top-left origin, positive size, on the specified reference raster. The rectangle is half-open. Overlap is allowed. |
| `person` | Optional typed Person reference for a confirmed `face` tag. Omit when unidentified; a name suggestion is not an identity. |
| `text` | Optional literal transcription for `text`; preserve the reading as recorded, not a corrected genealogy fact. |
| `label` | Optional short display label, especially for `artifact`. |

V1 uses a single coordinate frame for still images: the full decoded raster after applying EXIF orientation exactly once (including mirrored orientations), before viewport transforms, resizing, or display crops. If no orientation is declared, use the decoded raster as stored. The proposed `media.properties.region_basis` stores the **post-orientation** width and height, independent of any existing media dimension properties. Validate `0 ≤ x < x + width ≤ basis.width` and the corresponding inequality for y and height. Future selectors for multipage documents, polygons or audiovisual time ranges should extend that model rather than reinterpret existing coordinates. Unknown region kinds are preserved with a validation warning, not interpreted. A tool may decline to write a kind it does not understand.

Every nonempty region set has one `region_basis`, shared by all its regions. Its `hash` is canonical `sha256:` plus the lowercase hexadecimal SHA-256 digest of the original encoded bytes, not of decoded pixels. This binding does not change when the optional Media `hash` changes. Verify the actual bytes against the basis digest and the decoded, oriented dimensions against the basis dimensions before using the boxes. A failed comparison means stale; unavailable bytes mean unverified. A comparable declared Media hash that disagrees is a metadata inconsistency. Declarations that use different algorithms cannot be compared as strings, and equal declarations do not replace the byte check. Readers can still check internal bounds against the declared basis when bytes are unavailable. Keep stale or unverified regions readable; do not project them onto replacement pixels or use them for recognition. Reconfirm or remap the whole set and update its basis atomically, or remove the stale regions before changing the basis. The basis and the regions are also one unit in a three-way merge: if one side changes `region_basis` and the other changes `regions`, the merge must report a conflict, even when a per-property or text merge would succeed. The current merge driver resolves each property independently, so V1 must add this rule. Thumbnails and cropped views are derivatives. A NAS resolver or deployment-specific mount can supply media bytes without changing the tags or committing machine paths, credentials, or master scans. No resolver is introduced here.

### Nested Person references

Today a field definition accepts only `value_type`, so it cannot mark a nested value as a reference. V1 adds an optional `reference_type` to field definitions, with the same allowed values as the property-level key and mutually exclusive with the field's `value_type`. `person` is declared with `reference_type: persons`, and its value is a Person ID.

A nested reference has the same contract as a property-level one. A missing target is a validation error, and every operation that finds or rewrites property-level references, including rename, must also visit nested ones. An operation that deletes a Person must report the regions that reference it and either refuse or remove their `person` field; it must not leave a dangling ID or delete the region itself. Readers without this support treat `person` as an opaque string and must not claim to have validated it.

## Public-domain examples

Boxes below were marked by hand on the **exact bundled JPEGs**. The annotations do not infer anybody's identity from a face. The Library of Congress catalog identifies both people in the photograph.

![Lincoln and McClellan seated in a tent at Antietam](media-regions/antietam.jpg)

Alexander Gardner, 1862. [Library of Congress, LC-DIG-cwpb-01131](https://www.loc.gov/item/2018666253/). U.S. public domain; LOC reports no known restrictions on publication.

![Joint resolution proposing the Nineteenth Amendment](media-regions/amendment.jpg)

U.S. Congress, 1919. [National Archives, NAID 596314](https://docsteach.org/document/nineteenth-amendment/). Public domain. [Source JPEG](https://www.archives.gov/files/milestone-documents/images/doc-063-big.jpg).

The following is **proposed syntax**, not a fixture for today's validator. Person records are omitted here. The `media_properties` declarations reuse repeatable structured entries (`external_ids`) and a single fields-only map (`crop`); `reference_type` on the `person` field is the proposed extension described above. The V1 region validator, not the vocabulary declarations alone, requires the basis map and its fields, enforces stable unique IDs and bounds, and restricts `person` to `face` and `text` to `text`. A future multipage profile must define its own reproducible page raster.

```yaml
media_region_types:
  face:
    label: Face
  text:
    label: Text
  artifact:
    label: Artifact
media_properties:
  region_basis:
    label: Region basis
    value_type: string
    fields:
      hash: {label: Encoded file SHA-256, value_type: string}
      width: {label: Oriented width, value_type: integer}
      height: {label: Oriented height, value_type: integer}
  regions:
    label: Regions
    vocabulary_type: media_region_types
    multi_value: true
    fields:
      id: {label: Region ID, value_type: string}
      x: {label: Left edge, value_type: integer}
      y: {label: Top edge, value_type: integer}
      width: {label: Region width, value_type: integer}
      height: {label: Region height, value_type: integer}
      person: {label: Confirmed person, reference_type: persons}
      text: {label: Transcription, value_type: string}
      label: {label: Display label, value_type: string}
media:
  media-antietam:
    title: Lincoln and McClellan at Antietam
    uri: docs/rfcs/media-regions/antietam.jpg
    mime_type: image/jpeg
    hash: sha256:66c60f9c77ff056b8b95e7fb810f60813cd522d9dbba7bf49a1532a479cbf230
    properties:
      region_basis:
        hash: sha256:66c60f9c77ff056b8b95e7fb810f60813cd522d9dbba7bf49a1532a479cbf230
        width: 1024
        height: 837
      regions:
        - value: face
          fields:
            id: lincoln
            x: 550
            y: 404
            width: 40
            height: 49
            person: person-abraham-lincoln
        - value: face
          fields:
            id: mcclellan
            x: 730
            y: 414
            width: 41
            height: 46
            person: person-george-mcclellan
        - value: artifact
          fields:
            id: draped-textile
            x: 443
            y: 478
            width: 130
            height: 110
            label: Draped stars-and-stripes textile
  media-joint-resolution:
    title: Joint resolution proposing the Nineteenth Amendment
    uri: docs/rfcs/media-regions/amendment.jpg
    mime_type: image/jpeg
    hash: sha256:11abfa2b56372c75767e4b47f5c54c6e84974f50d853f706c9d1b84a58334e57
    properties:
      region_basis:
        hash: sha256:11abfa2b56372c75767e4b47f5c54c6e84974f50d853f706c9d1b84a58334e57
        width: 500
        height: 747
      regions:
        - value: text
          fields:
            id: heading
            x: 173
            y: 272
            width: 152
            height: 22
            text: JOINT RESOLUTION
```

## Recognition plugins and review

Make confirmed tags the durable input to an optional local plugin. A plugin can derive a per-person embedding index and recompute it when a face is accepted, corrected, or deleted. Key each vector by model/version, media ID, `region_basis.hash`, region ID, box coordinates and confirmed person, or a digest of those, so that a moved box or a changed person invalidates it even when the plugin saw no edit event. Do not use the optional Media `hash` for this; it can be absent or stale. Vectors from different models aren't interchangeable. A file checksum detects changed bytes; it is not a face identity template. Keep embeddings, candidate matches, and similarity scores in a disposable private index by default, not in person files, Git history, exports, or the public example. Match scores are suggestions, not evidence of identity. Keep living-person enrollment opt-in and support deleting an enrollment and rebuilding the index. Do not require a recognition plugin to read or edit an archive.

A tag can be manually drawn without identifying the person. An accepted identification should retain who or what provided the evidence, rather than turning an agent's confidence score into genealogy evidence. A follow-up can add a stable region locator to an assertion or citation; this avoids duplicating evidence in ad hoc tag notes. Until then, cite the media and supporting identification evidence through the existing GLX evidence chain.

## Living-person redaction

Existing living-person redaction does not touch Media, and the JSON-LD exporter writes every media property. V1 must extend redaction, for every export and publish path that offers it, to drop each region whose `person` is living, including its `id`, coordinates, `label` and `text`. If no regions remain, drop `region_basis` too. Regions without a living `person` keep their `label` and `text`; like other free text, these are not scanned for names, so the user must review them. Redaction does not alter the image itself.

## CLI and MCP follow-up

Expose the same operations and validation in both entry points. Proposed names are illustrative.

- `media_region_list` / `media_region_get`: list by media or tag kind; allow an indexed reverse lookup by person. Return selectors and metadata by default, not image bytes or vectors.
- `media_region_add` / `media_region_update` / `media_region_remove`: address a stable media/region ID pair. Accept an expected annotation basis hash, current media hash, and record revision so a stale edit can't label the wrong pixels or overwrite somebody else's change. Ordinary edits must not silently rebind a stale set. Make retries idempotent. Use explicit field changes; do not replace a whole array for a single edit.
- Permit an agent to add an unidentified region or propose an identity for review. Do not turn recognition suggestions into confirmed person associations by default. Preview batch writes and any affected citations or assertions before applying them.

Test duplicate IDs, missing Person references, rename and deletion of a referenced Person, archives with and without their own `media_region_types`, out-of-bounds boxes, all eight EXIF orientations, same-dimension replacements both with and without a Media hash update, unchanged bytes with an MD5 Media hash and a SHA-256 basis, stale edits, missing media, and lossless round trips of supported and unknown kinds. Also test that two independent edits on one photo do not overwrite each other, that a merge conflicts when one side changes the basis and the other changes the regions, that moving a box or reassigning its person invalidates its cached vector, and that living-person redaction removes regions naming a living person from every output format. No CLI or MCP implementation is proposed in this PR.

## IPTC/XMP interoperability

The [IPTC Image Region standard](https://iptc.org/std/photometadata/specification/IPTC-PhotoMetadata-2025.1.html#region-boundary-structure) measures boxes on the stored raster, before EXIF orientation. A future adapter must transform all four half-open rectangle corners into GLX’s oriented frame on import and apply the inverse on export. For a stored 400 × 300 image and IPTC box `(40, 60, 80, 30)`, EXIF 6 gives GLX `(210, 40, 30, 80)`; EXIF 7 gives `(210, 280, 30, 80)`. Both use a 300 × 400 basis. Adapters should not treat sidecar labels as verified GLX person references, or export private biometric templates.

## GEDCOM 7 interoperability

[GEDCOM 7 `CROP`](https://gedcom.io/specifications/FamilySearchGEDCOMv7.html#CROP) stores one pixel rectangle per multimedia link. For a face explicitly selected as the display crop for a person, an exporter can link that person to the same multimedia record with `LEFT`, `TOP`, `WIDTH`, and `HEIGHT` converted from the selector. Two people can therefore use two crops on links to the same file. Don't export every face region as a portrait crop. A generic crop on import conveys where to display; it doesn't by itself identify the person inside it. Typed regions, provenance, text and multiple regions on one link don't survive plain GEDCOM 7; keep GLX authoritative and report export loss.

## Questions for review

1. Is a repeatable structured media property the right API for V1, or do region-level citations and concurrent editing justify first-class region IDs outside the property?
2. Is a single basis per media entity sufficient, or is there a concrete use case for regions drawn against different revisions?
3. Should multipage support wait until a portable page coordinate system is specified?

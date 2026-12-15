# RFC: Typed media regions

Status: Draft for discussion. This proposal does not change the GLX spec, schema, CLI, or MCP server.

## Why

A group photo can depict several people. A scan can contain multiple passages worth citing. Today, `media.properties.subjects` identifies people at the file level and `media.properties.crop` describes a display crop. Neither answers “which face is Rita?” or “where on this page did you read that?” We want reusable annotations on the source file, without creating a separate image for every region.

## Proposal

Add a repeatable, structured `media.properties.regions` property. The property's value comes from an archive-owned `media_region_types` vocabulary. Start with `face`, `text`, and `artifact`. The property uses existing `value` / `fields` syntax; typed nested references, bounds and kind-specific constraints would need implementation. Do not change the meaning of `subjects` or `crop`.

| Field | Meaning |
| --- | --- |
| `id` | Required, stable ID unique within the media entity; references use the media ID and region ID together. Never use array position as identity. |
| `x`, `y`, `width`, `height` | Required integer pixel coordinates, top-left origin, positive size, on the specified reference raster. The rectangle is half-open. Overlap is allowed. |
| `page` | Omit for a single raster. A future multipage profile uses a 1-based page and declares a reproducible reference raster; a PDF's bytes alone do not define pixel dimensions. |
| `person` | Optional typed Person reference for a confirmed `face` tag. Omit when unidentified; a name suggestion is not an identity. |
| `text` | Optional literal transcription for `text`; preserve the reading as recorded, not a corrected genealogy fact. |
| `label` | Optional short display label, especially for `artifact`. |

V1 should standardize still-image rectangles first. Interpret pixels after applying the source's EXIF orientation, before viewport transforms, resizing, or display crops. Future selectors for multipage documents, polygons or audiovisual time ranges should extend that model rather than reinterpret existing coordinates. Unknown vocabulary values should be preservable without silently doing kind-specific actions.

Use the Media `hash` to pin the file revision, with dimensions for validation. If the file is unavailable, tags remain readable and editable as metadata, but bounds can't be verified from the bytes. If a replacement changes the hash, don't silently carry the boxes forward: report them as stale until reviewed or explicitly transformed. Thumbnails and cropped views are derivatives. A NAS resolver or deployment-specific mount can supply media bytes without changing the tags or committing machine paths, credentials, or master scans. No resolver is introduced here.

## Public-domain examples

Boxes below were marked by hand on the **exact bundled JPEGs**. The annotations do not infer anybody's identity from a face. The Library of Congress catalog identifies both people in the photograph.

![Lincoln and McClellan seated in a tent at Antietam](media-regions/antietam.jpg)

Alexander Gardner, 1862. [Library of Congress, LC-DIG-cwpb-01131](https://www.loc.gov/item/2018666253/). U.S. public domain; LOC reports no known restrictions on publication.

![Joint resolution proposing the Nineteenth Amendment](media-regions/amendment.jpg)

U.S. Congress, 1919. [National Archives, NAID 596314](https://docsteach.org/document/nineteenth-amendment/). Public domain. [Source JPEG](https://www.archives.gov/files/milestone-documents/images/doc-063-big.jpg).

The following is **proposed syntax**, not a fixture for today's validator. Person records are omitted here.

```yaml
media:
  media-antietam:
    title: Lincoln and McClellan at Antietam
    uri: docs/rfcs/media-regions/antietam.jpg
    mime_type: image/jpeg
    hash: sha256:66c60f9c77ff056b8b95e7fb810f60813cd522d9dbba7bf49a1532a479cbf230
    properties:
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

Make confirmed tags the durable input to an optional local plugin. A plugin can derive a per-person embedding index and recompute it when a face is accepted, corrected, or deleted. Key it by model/version and contributing media hashes and region IDs; vectors from different models aren't interchangeable. A file checksum detects changed bytes; it is not a face identity template. Keep embeddings, candidate matches, and similarity scores in a disposable private index by default, not in person files, Git history, exports, or the public example. Match scores are suggestions, not evidence of identity. Keep living-person enrollment opt-in and support deleting an enrollment and rebuilding the index. Do not require a recognition plugin to read or edit an archive.

A tag can be manually drawn without identifying the person. An accepted identification should retain who or what provided the evidence, rather than turning an agent's confidence score into genealogy evidence. A follow-up can add a stable region locator to an assertion or citation; this avoids duplicating evidence in ad hoc tag notes. Until then, cite the media and supporting identification evidence through the existing GLX evidence chain.

## CLI and MCP follow-up

Expose the same operations and validation in both entry points. Proposed names are illustrative.

- `media_region_list` / `media_region_get`: list by media, page or tag kind; allow an indexed reverse lookup by person. Return selectors and metadata by default, not image bytes or vectors.
- `media_region_add` / `media_region_update` / `media_region_remove`: address a stable media/region ID pair. Accept an expected media hash and record revision so a stale edit can't label the wrong pixels or overwrite somebody else's change. Make retries idempotent. Use explicit field changes; do not replace a whole array for a single edit.
- Permit an agent to add an unidentified region or propose an identity for review. Do not turn recognition suggestions into confirmed person associations by default. Preview batch writes and any affected citations or assertions before applying them.

Test duplicate IDs, missing Person references, out-of-bounds boxes, EXIF rotation, stale edits, missing media, and lossless round trips of supported and unknown kinds. Also test that two independent edits on one photo do not overwrite each other. No CLI or MCP implementation is proposed in this PR.

## GEDCOM 7 interoperability

[GEDCOM 7 `CROP`](https://gedcom.io/specifications/FamilySearchGEDCOMv7.html#CROP) stores one pixel rectangle per multimedia link. For a face explicitly selected as the display crop for a person, an exporter can link that person to the same multimedia record with `LEFT`, `TOP`, `WIDTH`, and `HEIGHT` converted from the selector. Two people can therefore use two crops on links to the same file. Don't export every face region as a portrait crop. A generic crop on import conveys where to display; it doesn't by itself identify the person inside it. Typed regions, provenance, text and multiple regions on one link don't survive plain GEDCOM 7; keep GLX authoritative and report export loss.

## Questions for review

1. Is a repeatable structured media property the right API for V1, or do region-level citations and concurrent editing justify first-class region IDs outside the property?
2. Should all tagged media require a stored hash and reference dimensions, or should missing values be warnings for older archives?
3. Should multipage support wait until a portable page coordinate system is specified?

// Copyright 2025 Oracynth, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	glxlib "github.com/genealogix/glx/go-glx"
	"github.com/genealogix/glx/go-glx/glxdate"
)

// maxVocabKeysInError bounds how many accepted keys a vocabulary rejection
// lists inline before it defers to the vocabulary file.
const maxVocabKeysInError = 12

// addCommonOptions holds the flags shared by every `glx add` subcommand.
// Per-subcommand option structs embed it.
type addCommonOptions struct {
	ArchivePath  string
	OverrideID   string
	Force        bool
	SkipValidate bool
	DryRun       bool
	Notes        []string
}

// addContext bundles the loaded archive and the source of new entity IDs for
// the duration of a single add call. Built once at the start of each
// subcommand; passed to the entity-specific build step.
type addContext struct {
	archive *glxlib.GLXFile
	files   map[string][]byte
	ids     *glxlib.EntityIDAllocator
}

// loadAddContext loads the archive and surfaces any duplicate-ID warnings
// from the multi-file loader to stderr.
func loadAddContext(io *IOStreams, archivePath string) (*addContext, error) {
	if err := refuseSingleFileArchive("add", archivePath); err != nil {
		return nil, err
	}
	archive, duplicates, files, err := loadArchiveForWrite(archivePath)
	if err != nil {
		return nil, fmt.Errorf("loading archive: %w", err)
	}
	for _, d := range duplicates {
		io.Errorf("Warning: %s\n", d)
	}

	return &addContext{archive: archive, files: files, ids: glxlib.NewEntityIDAllocator(nil, archive)}, nil
}

// validEntityIDPattern matches the GLX entity-ID grammar: must start with an
// alphanumeric and otherwise contain only alphanumerics and hyphens, up to
// 64 chars total. Enforced here as defense-in-depth on top of
// EntityIDToFilename: that helper rejects path-traversal and reserved device
// names but does not enforce the spec's charset/length, so a NUL byte,
// control character, or 200-char ID could otherwise reach disk.
var validEntityIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

// mustBeSafeID returns ErrAddInvalidID if the proposed ID is unsafe as either
// a filename (EntityIDToFilename) or as a GLX entity ID (validEntityIDPattern).
func mustBeSafeID(id string) error {
	if _, err := glxlib.EntityIDToFilename(id); err != nil {
		return fmt.Errorf("%w: %s", ErrAddInvalidID, id)
	}
	if !validEntityIDPattern.MatchString(id) {
		return fmt.Errorf("%w: %s (must match %s)", ErrAddInvalidID, id, validEntityIDPattern.String())
	}

	return nil
}

// newEntityID returns the ID to give entity: the user's --id as typed, or
// else one from the archive's ID generator. An --id that is already in use is
// refused unless --force is given; --force has no effect on generated IDs,
// which are always unused.
func newEntityID(ctx *addContext, entityType glxlib.EntityType, entity any, opts *addCommonOptions) (string, error) {
	if opts.OverrideID == "" {
		return ctx.ids.NewID(entityType, entity)
	}
	if err := mustBeSafeID(opts.OverrideID); err != nil {
		return "", err
	}
	if !opts.Force && entityIDExists(ctx.archive, entityType, opts.OverrideID) {
		return "", fmt.Errorf("%w: %s", ErrAddEntityExists, opts.OverrideID)
	}

	return opts.OverrideID, nil
}

// validateVocabKey ensures `value` is a key in the archive's named vocabulary.
// vocabularies are loaded with standard defaults by LoadArchiveWithOptions, so
// callers can rely on the standard vocabularies being present even for a
// freshly-initialized archive. An empty value is a no-op (optional field).
func validateVocabKey(archive *glxlib.GLXFile, vocabName, value string) error {
	if value == "" {
		return nil
	}
	vocab := pickVocab(archive, vocabName)
	if vocab == nil {
		return fmt.Errorf("%w: unknown vocabulary %q", ErrAddVocabKeyUnknown, vocabName)
	}
	if _, ok := vocab[value]; !ok {
		if hint := glxlib.MissingStandardSourceTypeHint(value); vocabName == glxlib.VocabSourceTypes && hint != "" {
			return fmt.Errorf("%w: %s=%q; %s", ErrAddVocabKeyUnknown, vocabName, value, hint)
		}

		return fmt.Errorf("%w: %s=%q; %s", ErrAddVocabKeyUnknown, vocabName, value, vocabKeyHint(vocabName, vocab))
	}

	return nil
}

// vocabKeyHint renders the accepted keys of a vocabulary for a rejection
// message. Long vocabularies (event types, source types) are truncated so the
// rejected value stays readable, and the file that holds the full list is
// always named so the caller can read or extend it.
func vocabKeyHint(vocabName string, vocab map[string]*glxlib.VocabularyEntry) string {
	file := "vocabularies/" + strings.ReplaceAll(vocabName, "_", "-") + ".glx"
	if len(vocab) == 0 {
		return "no values defined in " + file
	}

	keys := make([]string, 0, len(vocab))
	for key := range vocab {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	if len(keys) > maxVocabKeysInError {
		return fmt.Sprintf("valid values: %s and %d more in %s",
			strings.Join(keys[:maxVocabKeysInError], ", "), len(keys)-maxVocabKeysInError, file)
	}

	return fmt.Sprintf("valid values: %s (see %s)", strings.Join(keys, ", "), file)
}

// pickVocab returns the requested vocabulary map by name.
func pickVocab(archive *glxlib.GLXFile, vocabName string) map[string]*glxlib.VocabularyEntry {
	switch vocabName {
	case glxlib.VocabEventTypes:
		return archive.EventTypes
	case glxlib.VocabRelationshipTypes:
		return archive.RelationshipTypes
	case glxlib.VocabPlaceTypes:
		return archive.PlaceTypes
	case glxlib.VocabSourceTypes:
		return archive.SourceTypes
	case glxlib.VocabRepositoryTypes:
		return archive.RepositoryTypes
	case glxlib.VocabConfidenceLevels:
		return archive.ConfidenceLevels
	case glxlib.VocabSexTypes:
		return archive.SexTypes
	case glxlib.VocabGenderTypes:
		return archive.GenderTypes
	case glxlib.VocabParticipantRoles:
		return archive.ParticipantRoles
	case glxlib.VocabMediaTypes:
		return archive.MediaTypes
	case glxlib.VocabResearchLogStatusTypes:
		return archive.ResearchLogStatusTypes
	case glxlib.VocabSearchResultTypes:
		return archive.SearchResultTypes
	case glxlib.VocabStudyTypes:
		return archive.StudyTypes
	case glxlib.VocabStudyStatuses:
		return archive.StudyStatuses
	case glxlib.VocabSourceNatures:
		return archive.SourceNatures
	case glxlib.VocabInformationTypes:
		return archive.InformationTypes
	default:
		return nil
	}
}

// validateDateFlag rejects a date the GLX date grammar does not accept, so a
// value typed at the prompt is caught by the add that writes it rather than
// surfacing later as a `glx validate` warning (#1373). `flag` names the flag in
// the error. An empty value is a no-op (optional field).
func validateDateFlag(flag, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parsed, err := glxdate.Parse(value)
	if err != nil {
		reason := err.Error()
		if perr, ok := errors.AsType[*glxdate.ParseError](err); ok {
			reason = perr.Reason
		}

		return fmt.Errorf("%w: %s %q: %s", ErrAddDateInvalid, flag, value, reason)
	}
	if parsed.Timing().Reversed {
		return fmt.Errorf("%w: %s %q: range end precedes its start", ErrAddDateInvalid, flag, value)
	}

	return nil
}

// validateRefExists ensures `id` is a key in the archive's named entity map.
// An empty id is a no-op.
func validateRefExists(archive *glxlib.GLXFile, entityType glxlib.EntityType, id string) error {
	if id == "" {
		return nil
	}
	if !entityIDExists(archive, entityType, id) {
		return fmt.Errorf("%w: %s %q", ErrAddRefNotFound, entityType, id)
	}

	return nil
}

// entityIDExists returns whether `id` is present in the entity map for
// `entityType`. Unknown entity types return false so callers see a typed
// ErrAddRefNotFound rather than a panic.
func entityIDExists(archive *glxlib.GLXFile, entityType glxlib.EntityType, id string) bool {
	switch entityType {
	case glxlib.EntityTypePersons:
		return mapHas(archive.Persons, id)
	case glxlib.EntityTypeEvents:
		return mapHas(archive.Events, id)
	case glxlib.EntityTypeRelationships:
		return mapHas(archive.Relationships, id)
	case glxlib.EntityTypePlaces:
		return mapHas(archive.Places, id)
	case glxlib.EntityTypeSources:
		return mapHas(archive.Sources, id)
	case glxlib.EntityTypeCitations:
		return mapHas(archive.Citations, id)
	case glxlib.EntityTypeRepositories:
		return mapHas(archive.Repositories, id)
	case glxlib.EntityTypeAssertions:
		return mapHas(archive.Assertions, id)
	case glxlib.EntityTypeMedia:
		return mapHas(archive.Media, id)
	case glxlib.EntityTypeResearchLogs:
		return mapHas(archive.ResearchLogs, id)
	case glxlib.EntityTypeStudies:
		return mapHas(archive.Studies, id)
	default:
		return false
	}
}

// mapHas reports whether `id` is a key in `m`. Generic over value type.
func mapHas[T any](m map[string]*T, id string) bool {
	_, ok := m[id]

	return ok
}

// parseParticipantFlag splits "person-x:role" into ("person-x", "role").
// Whitespace around either part is trimmed. The role half is optional only
// when the flag omits the colon entirely; "person-x:" (trailing colon with
// empty role) is rejected so the help-string "person-id:role" contract is
// enforced uniformly with parseExternalIDFlag.
func parseParticipantFlag(s string) (person, role string, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", fmt.Errorf("%w: empty value", ErrAddParticipantFormat)
	}
	parts := strings.SplitN(s, ":", 2)
	person = strings.TrimSpace(parts[0])
	if person == "" {
		return "", "", fmt.Errorf("%w: missing person ID in %q", ErrAddParticipantFormat, s)
	}
	if len(parts) == 2 {
		role = strings.TrimSpace(parts[1])
		if role == "" {
			return "", "", fmt.Errorf("%w: empty role in %q", ErrAddParticipantFormat, s)
		}
	}

	return person, role, nil
}

// parseExternalIDFlag splits "type:value" into ("type", "value"). Both halves
// are required.
func parseExternalIDFlag(s string) (typ, value string, err error) {
	s = strings.TrimSpace(s)
	parts := strings.SplitN(s, ":", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("%w: %q", ErrAddExternalIDFormat, s)
	}
	typ = strings.TrimSpace(parts[0])
	value = strings.TrimSpace(parts[1])
	if typ == "" || value == "" {
		return "", "", fmt.Errorf("%w: %q", ErrAddExternalIDFormat, s)
	}

	return typ, value, nil
}

// runWholeArchiveValidate merges `partial` into a working copy of the loaded
// archive and runs the standard validator. Returns a wrapped error listing the
// first few validation errors; nil if validation passes.
//
// `partial` is the GLXFile of newly-minted entities (built by the caller).
// We do NOT mutate `archive` — instead we walk partial's entity maps and
// temporarily install each entity into archive's maps for the validation pass,
// then remove them so further callers see the unmodified archive.
func runWholeArchiveValidate(archive, partial *glxlib.GLXFile) error {
	added := installPartial(archive, partial)
	// LIFO defer order matters: InvalidateCache must run AFTER
	// uninstallPartial so the cleared cache reflects the restored
	// (uninstalled) state, not the merged state.
	defer archive.InvalidateCache()
	defer uninstallPartial(archive, added)
	archive.InvalidateCache()

	result := archive.Validate()
	if len(result.Errors) == 0 {
		return nil
	}
	const showFirst = 5
	lines := make([]string, 0, len(result.Errors))
	for _, e := range result.Errors {
		lines = append(lines, e.Message)
	}
	sort.Strings(lines)
	if len(lines) > showFirst {
		lines = append(lines[:showFirst],
			fmt.Sprintf("… and %d more error(s)", len(result.Errors)-showFirst))
	}

	return fmt.Errorf("%w:\n  - %s", ErrValidationFailed, strings.Join(lines, "\n  - "))
}

// installPartial copies every entity in `partial` into `archive`, returning a
// list of (entityType, id) pairs so they can be removed afterwards.
func installPartial(archive, partial *glxlib.GLXFile) []addedEntity {
	archive.InvalidateCache()
	total := len(partial.Persons) + len(partial.Events) + len(partial.Relationships) +
		len(partial.Places) + len(partial.Sources) + len(partial.Citations) +
		len(partial.Repositories) + len(partial.Assertions) + len(partial.Media) +
		len(partial.ResearchLogs) + len(partial.Studies)
	added := make([]addedEntity, 0, total)
	added = append(added, copyEntities(&archive.Persons, partial.Persons, glxlib.EntityTypePersons)...)
	added = append(added, copyEntities(&archive.Events, partial.Events, glxlib.EntityTypeEvents)...)
	added = append(added, copyEntities(&archive.Relationships, partial.Relationships, glxlib.EntityTypeRelationships)...)
	added = append(added, copyEntities(&archive.Places, partial.Places, glxlib.EntityTypePlaces)...)
	added = append(added, copyEntities(&archive.Sources, partial.Sources, glxlib.EntityTypeSources)...)
	added = append(added, copyEntities(&archive.Citations, partial.Citations, glxlib.EntityTypeCitations)...)
	added = append(added, copyEntities(&archive.Repositories, partial.Repositories, glxlib.EntityTypeRepositories)...)
	added = append(added, copyEntities(&archive.Assertions, partial.Assertions, glxlib.EntityTypeAssertions)...)
	added = append(added, copyEntities(&archive.Media, partial.Media, glxlib.EntityTypeMedia)...)
	added = append(added, copyEntities(&archive.ResearchLogs, partial.ResearchLogs, glxlib.EntityTypeResearchLogs)...)
	added = append(added, copyEntities(&archive.Studies, partial.Studies, glxlib.EntityTypeStudies)...)

	return added
}

type addedEntity struct {
	entityType glxlib.EntityType
	id         string
	// previous holds the pointer that lived at archive.<Map>[id] before
	// installPartial overwrote it, so uninstallPartial can restore the
	// archive's in-memory state exactly when --force overwrote a key. nil
	// means the key was newly created and should be deleted on uninstall.
	previous any
}

// copyEntities adds every key in src to dest, allocating dest if nil, and
// returns the addedEntity list. Generic over the value type so each entity
// kind can use it. If a key already exists in dest, the prior pointer is
// captured in addedEntity.previous so uninstall can restore it.
func copyEntities[T any](dest *map[string]*T, src map[string]*T, entityType glxlib.EntityType) []addedEntity {
	if len(src) == 0 {
		return nil
	}
	if *dest == nil {
		*dest = make(map[string]*T, len(src))
	}
	added := make([]addedEntity, 0, len(src))
	for id, v := range src {
		var prior any
		if existing, ok := (*dest)[id]; ok {
			prior = existing
		}
		(*dest)[id] = v
		added = append(added, addedEntity{entityType: entityType, id: id, previous: prior})
	}

	return added
}

// uninstallPartial reverses installPartial: deletes newly-installed entities
// and restores any pointer that an overwrite displaced, so the archive's
// in-memory state matches the on-disk state exactly. Without the restore,
// a --force overwrite would leave `archive` missing the prior entity even
// though the on-disk write is a no-op for it.
func uninstallPartial(archive *glxlib.GLXFile, added []addedEntity) {
	for _, e := range added {
		switch e.entityType {
		case glxlib.EntityTypePersons:
			restoreOrDelete(archive.Persons, e)
		case glxlib.EntityTypeEvents:
			restoreOrDelete(archive.Events, e)
		case glxlib.EntityTypeRelationships:
			restoreOrDelete(archive.Relationships, e)
		case glxlib.EntityTypePlaces:
			restoreOrDelete(archive.Places, e)
		case glxlib.EntityTypeSources:
			restoreOrDelete(archive.Sources, e)
		case glxlib.EntityTypeCitations:
			restoreOrDelete(archive.Citations, e)
		case glxlib.EntityTypeRepositories:
			restoreOrDelete(archive.Repositories, e)
		case glxlib.EntityTypeAssertions:
			restoreOrDelete(archive.Assertions, e)
		case glxlib.EntityTypeMedia:
			restoreOrDelete(archive.Media, e)
		case glxlib.EntityTypeResearchLogs:
			restoreOrDelete(archive.ResearchLogs, e)
		case glxlib.EntityTypeStudies:
			restoreOrDelete(archive.Studies, e)
		}
	}
}

// restoreOrDelete restores e.previous if it holds the appropriate concrete
// pointer type, otherwise deletes the key. Concrete pointer types are
// emitted by copyEntities so the type assertion is total in practice.
func restoreOrDelete[T any](m map[string]*T, e addedEntity) {
	if e.previous == nil {
		delete(m, e.id)

		return
	}
	if prior, ok := e.previous.(*T); ok {
		m[e.id] = prior

		return
	}
	// Type mismatch should be unreachable (entityType determines T at the
	// call site). Fail closed by deleting rather than silently leaving the
	// overwrite in place.
	delete(m, e.id)
}

// finalizeAdd is the tail of every add subcommand: optionally run whole-archive
// validation, print a summary, write the partial (unless --dry-run), and echo
// the created ID on its own line so `$(glx add …)` shell substitution works.
func finalizeAdd(io *IOStreams, opts *addCommonOptions, ctx *addContext, entityType glxlib.EntityType, entityID string, partial *glxlib.GLXFile) error {
	if !opts.SkipValidate {
		if err := runWholeArchiveValidate(ctx.archive, partial); err != nil {
			return err
		}
	}

	// Print the singular form with a separator: entityType's own value is the
	// plural YAML key / directory name ("persons"), which reads as a list when
	// run straight into the ID. See issue #1276.
	io.Printf("Adding %s: %s\n", entityType.Singular(), entityID)
	if opts.Force {
		if dropped := droppedParticipants(ctx.archive, partial, entityType, entityID); len(dropped) > 0 {
			io.Printf("  replaces %s; drops participant %s\n", entityID, strings.Join(dropped, ", "))
		}
	}
	if opts.DryRun {
		io.Println("(dry run — no files written)")
		fmt.Fprintln(io.MachineOut, entityID)

		return nil
	}

	if opts.Force && opts.OverrideID != "" && entityIDExists(ctx.archive, entityType, entityID) {
		added := installPartial(ctx.archive, partial)
		err := replaceEntityInPlace(io, opts.ArchivePath, ctx, entityType, entityID)
		uninstallPartial(ctx.archive, added)
		if err != nil {
			return err
		}
	} else if _, err := writePartialArchive(opts.ArchivePath, partial); err != nil {
		if errors.Is(err, os.ErrExist) || errors.Is(err, ErrRenameTargetFileExists) {
			return fmt.Errorf("%w: %s (destination occupied; reload the archive and retry): %w", ErrAddEntityExists, entityID, err)
		}

		return err
	}

	fmt.Fprintln(io.MachineOut, entityID)

	return nil
}

// droppedParticipants lists, as person:role, the participants of the event or
// relationship that a replacement leaves out. add --force replaces the whole
// entity, so a participant not repeated on the command line is lost (#1468).
func droppedParticipants(archive, partial *glxlib.GLXFile, entityType glxlib.EntityType, entityID string) []string {
	var before, after []glxlib.Participant
	switch entityType {
	case glxlib.EntityTypeEvents:
		if held, added := archive.Events[entityID], partial.Events[entityID]; held != nil && added != nil {
			before, after = held.Participants, added.Participants
		}
	case glxlib.EntityTypeRelationships:
		if held, added := archive.Relationships[entityID], partial.Relationships[entityID]; held != nil && added != nil {
			before, after = held.Participants, added.Participants
		}
	default:
	}
	var dropped []string
	for _, p := range before {
		if slices.ContainsFunc(after, func(kept glxlib.Participant) bool { return kept.Person == p.Person && kept.Role == p.Role }) {
			continue
		}
		name := p.Person
		if p.Role != "" {
			name += ":" + p.Role
		}
		dropped = append(dropped, name)
	}

	return dropped
}

// replaceEntityInPlace writes the entity as ctx.archive now holds it to the
// file that defines it, refusing a stale snapshot or an unsupported filesystem
// entry as writeArchiveInPlace does. The rest of the file keeps its comments
// and any field GLX does not recognize; a file whose shape rules that out is
// re-serialized with a warning.
func replaceEntityInPlace(io *IOStreams, archivePath string, ctx *addContext, entityType glxlib.EntityType, entityID string) error {
	if err := checkInPlaceJournal(archivePath); err != nil {
		return err
	}
	ops, err := planInPlaceWrites(ctx.files, ctx.archive, rewriteChanged)
	if err != nil || len(ops) == 0 {
		return err
	}

	serializer := createSerializer(false, "  ")
	var reserialized []string
	for i := range ops {
		op := &ops[i]
		if op.oldData == nil || op.newData == nil {
			continue
		}
		if data, ok := replaceEntityPreservingLayout(serializer, op.oldData, op.newData, entityType, entityID); ok {
			op.newData = data
		} else {
			reserialized = append(reserialized, op.relPath)
		}
	}

	ordered := orderFileOps(ops)
	if err := preflightFileOps(archivePath, ordered); err != nil {
		return err
	}
	if err := executeInPlaceOps(archivePath, ordered); err != nil {
		return err
	}
	for _, relPath := range reserialized {
		io.Errorf("Warning: %s was rewritten; its comments and unrecognized fields were not kept\n", filepath.ToSlash(relPath))
	}

	return nil
}

// replaceEntityPreservingLayout returns oldData with only the entity's YAML
// node replaced by the one in newData, the re-serialized file. It reports
// ok=false when the result would not load the same as newData.
func replaceEntityPreservingLayout(serializer *glxlib.DefaultSerializer, oldData, newData []byte, entityType glxlib.EntityType, entityID string) ([]byte, bool) {
	var oldDoc, newDoc yaml.Node
	if yaml.Unmarshal(oldData, &oldDoc) != nil || yaml.Unmarshal(newData, &newDoc) != nil ||
		len(oldDoc.Content) != 1 || len(newDoc.Content) != 1 {
		return nil, false
	}
	oldNode := mappingValue(mappingValue(oldDoc.Content[0], entityType.String()), entityID)
	newNode := mappingValue(mappingValue(newDoc.Content[0], entityType.String()), entityID)
	if oldNode == nil || newNode == nil {
		return nil, false
	}
	*oldNode = *newNode

	want, err := serializer.DeserializeSingleFileBytes(newData)
	if err != nil {
		return nil, false
	}

	return encodePreservingLayout(serializer, &oldDoc, oldData, want)
}

// =============================================================================
// add person
// =============================================================================

type addPersonOptions struct {
	addCommonOptions
	Given         string
	Surname       string
	Prefix        string
	SurnamePrefix string
	Suffix        string
	Nickname      string
	Sex           string
	Gender        string
	Occupation    string
	Residence     string
	ExternalIDs   []string
}

// addPerson mints a Person entity from the supplied flags.
func addPerson(io *IOStreams, opts *addPersonOptions) error {
	ctx, err := loadAddContext(io, opts.ArchivePath)
	if err != nil {
		return err
	}

	if strings.TrimSpace(opts.Given) == "" && strings.TrimSpace(opts.Surname) == "" && opts.OverrideID == "" {
		return ErrAddPersonNameRequired
	}
	if err := validateVocabKey(ctx.archive, glxlib.VocabSexTypes, opts.Sex); err != nil {
		return err
	}
	if err := validateVocabKey(ctx.archive, glxlib.VocabGenderTypes, opts.Gender); err != nil {
		return err
	}
	// person_properties.residence is reference_type: places per the standard
	// vocab, so --residence is a place ID, not free text.
	if err := validateRefExists(ctx.archive, glxlib.EntityTypePlaces, opts.Residence); err != nil {
		return err
	}

	externalIDs, err := buildExternalIDs(opts.ExternalIDs)
	if err != nil {
		return err
	}

	person := &glxlib.Person{Properties: map[string]any{}}
	if name := buildNameProperty(opts); name != nil {
		person.Properties[glxlib.PersonPropertyName] = name
	}
	if opts.Sex != "" {
		person.Properties[glxlib.PersonPropertySex] = opts.Sex
	}
	if opts.Gender != "" {
		person.Properties[glxlib.PersonPropertyGender] = opts.Gender
	}
	if opts.Occupation != "" {
		person.Properties[glxlib.PersonPropertyOccupation] = opts.Occupation
	}
	if opts.Residence != "" {
		person.Properties[glxlib.PersonPropertyResidence] = opts.Residence
	}
	if len(externalIDs) > 0 {
		person.Properties["external_ids"] = externalIDs
	}
	if len(opts.Notes) > 0 {
		person.Notes = glxlib.NoteList(opts.Notes)
	}
	if len(person.Properties) == 0 {
		person.Properties = nil
	}

	id, err := newEntityID(ctx, glxlib.EntityTypePersons, person, &opts.addCommonOptions)
	if err != nil {
		return err
	}

	partial := &glxlib.GLXFile{Persons: map[string]*glxlib.Person{id: person}}

	return finalizeAdd(io, &opts.addCommonOptions, ctx, glxlib.EntityTypePersons, id, partial)
}

// buildNameProperty constructs a structured `name` property value from the
// person flags. Returns nil if no name fields were supplied.
func buildNameProperty(opts *addPersonOptions) map[string]any {
	fields := map[string]any{}
	addIfSet := func(k, v string) {
		if v != "" {
			fields[k] = v
		}
	}
	addIfSet(glxlib.NameFieldPrefix, opts.Prefix)
	addIfSet(glxlib.NameFieldGiven, opts.Given)
	addIfSet(glxlib.NameFieldNickname, opts.Nickname)
	addIfSet(glxlib.NameFieldSurnamePrefix, opts.SurnamePrefix)
	addIfSet(glxlib.NameFieldSurname, opts.Surname)
	addIfSet(glxlib.NameFieldSuffix, opts.Suffix)
	if len(fields) == 0 {
		return nil
	}

	return map[string]any{"value": joinNameValue(opts), "fields": fields}
}

// joinNameValue assembles the human-readable form of the name from its parts.
// Used so the `name` property has a populated top-level `value` in addition to
// the structured `fields` breakdown.
func joinNameValue(opts *addPersonOptions) string {
	parts := []string{opts.Prefix, opts.Given, opts.Nickname, opts.SurnamePrefix, opts.Surname, opts.Suffix}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}

	return strings.Join(out, " ")
}

// =============================================================================
// add place
// =============================================================================

type addPlaceOptions struct {
	addCommonOptions
	Name      string
	Type      string
	Parent    string
	Latitude  *float64
	Longitude *float64
}

// addPlace mints a Place entity from the supplied flags.
func addPlace(io *IOStreams, opts *addPlaceOptions) error {
	ctx, err := loadAddContext(io, opts.ArchivePath)
	if err != nil {
		return err
	}

	if strings.TrimSpace(opts.Name) == "" && opts.OverrideID == "" {
		return ErrAddPlaceNameRequired
	}
	if err := validateVocabKey(ctx.archive, glxlib.VocabPlaceTypes, opts.Type); err != nil {
		return err
	}
	if err := validateRefExists(ctx.archive, glxlib.EntityTypePlaces, opts.Parent); err != nil {
		return err
	}

	place := &glxlib.Place{}
	if previous := ctx.archive.Places[opts.OverrideID]; previous != nil && opts.Force {
		// The flags cannot express a parent history or arbitrary place
		// properties. Retain the loaded values rather than rebuilding a
		// reduced place and silently discarding known dated information.
		*place = *previous
		if opts.Parent != "" && previous.HasTemporalParent() {
			return fmt.Errorf("%w: %s; edit the place YAML to preserve its dated parents", ErrAddTemporalParentReplace, opts.OverrideID)
		}
	}
	if name := strings.TrimSpace(opts.Name); name != "" {
		place.Name = name
	}
	if opts.Parent != "" {
		place.ParentID = opts.Parent
	}
	if opts.Type != "" {
		place.Type = opts.Type
	}
	if opts.Latitude != nil {
		place.Latitude = opts.Latitude
	}
	if opts.Longitude != nil {
		place.Longitude = opts.Longitude
	}
	if len(opts.Notes) > 0 {
		place.Notes = glxlib.NoteList(opts.Notes)
	}

	id, err := newEntityID(ctx, glxlib.EntityTypePlaces, place, &opts.addCommonOptions)
	if err != nil {
		return err
	}

	partial := &glxlib.GLXFile{Places: map[string]*glxlib.Place{id: place}}

	return finalizeAdd(io, &opts.addCommonOptions, ctx, glxlib.EntityTypePlaces, id, partial)
}

// =============================================================================
// add event
// =============================================================================

type addEventOptions struct {
	addCommonOptions
	Type         string
	Date         string
	Place        string
	Title        string
	Principals   []string
	Participants []string
	Properties   []string
	// RefuseIdentical refuses an event the archive already records. The
	// browser form sets it; the CLI does not, and adds the event again.
	RefuseIdentical bool
}

// addEvent mints an Event entity from the supplied flags. Participants are
// assembled from repeated --principal flags (each adds the named person with
// role "principal") and repeated --participant flags.
func addEvent(io *IOStreams, opts *addEventOptions) error {
	ctx, err := loadAddContext(io, opts.ArchivePath)
	if err != nil {
		return err
	}

	if strings.TrimSpace(opts.Type) == "" {
		return ErrAddEventTypeRequired
	}
	if err := validateVocabKey(ctx.archive, glxlib.VocabEventTypes, opts.Type); err != nil {
		return err
	}
	if err := validateRefExists(ctx.archive, glxlib.EntityTypePlaces, opts.Place); err != nil {
		return err
	}
	if err := validateDateFlag("--date", opts.Date); err != nil {
		return err
	}

	participants, err := buildEventParticipants(ctx.archive, opts)
	if err != nil {
		return err
	}
	props, err := buildEventPropertyFlags(opts.Properties, ctx.archive.EventProperties)
	if err != nil {
		return err
	}
	// The schema requires at least one participant; an event written without
	// one leaves an archive that `glx validate` refuses to load (#1373).
	if len(participants) == 0 {
		return ErrAddEventParticipantsRequired
	}

	event := &glxlib.Event{
		Title:        strings.TrimSpace(opts.Title),
		Type:         opts.Type,
		PlaceID:      opts.Place,
		Date:         glxlib.DateString(opts.Date),
		Participants: participants,
		Properties:   props,
	}
	if len(opts.Notes) > 0 {
		event.Notes = glxlib.NoteList(opts.Notes)
	}
	if opts.RefuseIdentical {
		if existing := identicalEvent(ctx.archive, event); existing != "" {
			return fmt.Errorf("%w: %s", ErrServeEventDuplicate, existing)
		}
	}

	id, err := newEntityID(ctx, glxlib.EntityTypeEvents, event, &opts.addCommonOptions)
	if err != nil {
		return err
	}

	partial := &glxlib.GLXFile{Events: map[string]*glxlib.Event{id: event}}

	return finalizeAdd(io, &opts.addCommonOptions, ctx, glxlib.EntityTypeEvents, id, partial)
}

// buildEventParticipants resolves the repeated --principal and --participant
// flags into a Participant slice. Each participant person and role is
// validated against the archive's vocab maps and persons map.
func buildEventParticipants(archive *glxlib.GLXFile, opts *addEventOptions) ([]glxlib.Participant, error) {
	parts := make([]glxlib.Participant, 0, len(opts.Principals)+len(opts.Participants))
	seen := make(map[string]struct{})
	add := func(person, role string) error {
		if err := validateRefExists(archive, glxlib.EntityTypePersons, person); err != nil {
			return err
		}
		if err := validateVocabKey(archive, glxlib.VocabParticipantRoles, role); err != nil {
			return err
		}
		key := person + ":" + role
		if _, dup := seen[key]; dup {
			return nil
		}
		seen[key] = struct{}{}
		parts = append(parts, glxlib.Participant{Person: person, Role: role})

		return nil
	}
	for _, person := range opts.Principals {
		// An unset shell variable must not silently drop a participant (#1634).
		if strings.TrimSpace(person) == "" {
			return nil, ErrAddEventPrincipalEmpty
		}
		if err := add(person, glxlib.ParticipantRolePrincipal); err != nil {
			return nil, err
		}
	}
	for _, flag := range opts.Participants {
		person, role, err := parseParticipantFlag(flag)
		if err != nil {
			return nil, err
		}
		if err := add(person, role); err != nil {
			return nil, err
		}
	}

	return parts, nil
}

// =============================================================================
// add repository
// =============================================================================

type addRepositoryOptions struct {
	addCommonOptions
	Name       string
	Type       string
	Address    string
	City       string
	State      string
	PostalCode string
	Country    string
	Website    string
}

// addRepository mints a Repository entity from the supplied flags.
func addRepository(io *IOStreams, opts *addRepositoryOptions) error {
	ctx, err := loadAddContext(io, opts.ArchivePath)
	if err != nil {
		return err
	}

	if strings.TrimSpace(opts.Name) == "" && opts.OverrideID == "" {
		return ErrAddRepositoryNameRequired
	}
	if err := validateVocabKey(ctx.archive, glxlib.VocabRepositoryTypes, opts.Type); err != nil {
		return err
	}

	repo := &glxlib.Repository{
		Name:       strings.TrimSpace(opts.Name),
		Type:       opts.Type,
		Address:    opts.Address,
		City:       opts.City,
		State:      opts.State,
		PostalCode: opts.PostalCode,
		Country:    opts.Country,
		Website:    opts.Website,
	}
	if len(opts.Notes) > 0 {
		repo.Notes = glxlib.NoteList(opts.Notes)
	}

	id, err := newEntityID(ctx, glxlib.EntityTypeRepositories, repo, &opts.addCommonOptions)
	if err != nil {
		return err
	}

	partial := &glxlib.GLXFile{Repositories: map[string]*glxlib.Repository{id: repo}}

	return finalizeAdd(io, &opts.addCommonOptions, ctx, glxlib.EntityTypeRepositories, id, partial)
}

// =============================================================================
// add source
// =============================================================================

type addSourceOptions struct {
	addCommonOptions
	Title           string
	Type            string
	Repository      string
	Authors         []string
	Date            string
	Description     string
	Language        string
	URL             string
	PublicationInfo string
	CallNumber      string
	SourceNature    string
	InformationType string
}

// addSource mints a Source entity from the supplied flags.
func addSource(io *IOStreams, opts *addSourceOptions) error {
	ctx, err := loadAddContext(io, opts.ArchivePath)
	if err != nil {
		return err
	}

	if strings.TrimSpace(opts.Title) == "" && opts.OverrideID == "" {
		return ErrAddSourceTitleRequired
	}
	if err := validateVocabKey(ctx.archive, glxlib.VocabSourceTypes, opts.Type); err != nil {
		return err
	}
	if err := validateRefExists(ctx.archive, glxlib.EntityTypeRepositories, opts.Repository); err != nil {
		return err
	}
	if err := validateVocabKey(ctx.archive, glxlib.VocabSourceNatures, opts.SourceNature); err != nil {
		return err
	}
	if err := validateVocabKey(ctx.archive, glxlib.VocabInformationTypes, opts.InformationType); err != nil {
		return err
	}
	if err := validateDateFlag("--date", opts.Date); err != nil {
		return err
	}

	source := &glxlib.Source{
		Title:        strings.TrimSpace(opts.Title),
		Type:         opts.Type,
		Authors:      opts.Authors,
		Date:         glxlib.DateString(opts.Date),
		RepositoryID: opts.Repository,
		Language:     opts.Language,
	}
	if props := sourcePropertiesFromFlags(opts); len(props) > 0 {
		source.Properties = props
	}
	if len(opts.Notes) > 0 {
		source.Notes = glxlib.NoteList(opts.Notes)
	}

	id, err := newEntityID(ctx, glxlib.EntityTypeSources, source, &opts.addCommonOptions)
	if err != nil {
		return err
	}

	partial := &glxlib.GLXFile{Sources: map[string]*glxlib.Source{id: source}}

	return finalizeAdd(io, &opts.addCommonOptions, ctx, glxlib.EntityTypeSources, id, partial)
}

// sourcePropertiesFromFlags collects the source_properties set by flags. The
// keys are the source_properties vocabulary keys.
func sourcePropertiesFromFlags(opts *addSourceOptions) map[string]any {
	props := map[string]any{}
	for key, value := range map[string]string{
		"description":      opts.Description,
		"url":              opts.URL,
		"publication_info": opts.PublicationInfo,
		"call_number":      opts.CallNumber,
		"source_nature":    opts.SourceNature,
		"information_type": opts.InformationType,
	} {
		if value != "" {
			props[key] = value
		}
	}

	return props
}

// =============================================================================
// add citation
// =============================================================================

type addCitationOptions struct {
	addCommonOptions
	Source         string
	Repository     string
	URL            string
	Accessed       string
	Locator        string
	TextFromSource string
	SourceDate     string
	ExternalIDs    []string
}

// addCitation mints a Citation entity from the supplied flags.
func addCitation(io *IOStreams, opts *addCitationOptions) error {
	ctx, err := loadAddContext(io, opts.ArchivePath)
	if err != nil {
		return err
	}

	if strings.TrimSpace(opts.Source) == "" {
		return ErrAddCitationSourceRequired
	}
	if err := validateRefExists(ctx.archive, glxlib.EntityTypeSources, opts.Source); err != nil {
		return err
	}
	if err := validateRefExists(ctx.archive, glxlib.EntityTypeRepositories, opts.Repository); err != nil {
		return err
	}
	if err := validateDateFlag("--accessed", opts.Accessed); err != nil {
		return err
	}
	if err := validateDateFlag("--source-date", opts.SourceDate); err != nil {
		return err
	}

	externalIDs, err := buildExternalIDs(opts.ExternalIDs)
	if err != nil {
		return err
	}

	// Without --url/--locator/--text-from-source there is nothing
	// evidence-bearing to distinguish one citation of a source from another.
	if opts.URL == "" && opts.Locator == "" && opts.TextFromSource == "" && opts.OverrideID == "" {
		return ErrAddCitationDistinguisherRequired
	}

	props := map[string]any{}
	if opts.URL != "" {
		props["url"] = opts.URL
	}
	if opts.Accessed != "" {
		props["accessed"] = opts.Accessed
	}
	if opts.Locator != "" {
		props["locator"] = opts.Locator
	}
	if opts.TextFromSource != "" {
		props["text_from_source"] = opts.TextFromSource
	}
	if opts.SourceDate != "" {
		props["source_date"] = opts.SourceDate
	}
	if len(externalIDs) > 0 {
		props["external_ids"] = externalIDs
	}

	citation := &glxlib.Citation{
		SourceID:     opts.Source,
		RepositoryID: opts.Repository,
	}
	if len(props) > 0 {
		citation.Properties = props
	}
	if len(opts.Notes) > 0 {
		citation.Notes = glxlib.NoteList(opts.Notes)
	}

	id, err := newEntityID(ctx, glxlib.EntityTypeCitations, citation, &opts.addCommonOptions)
	if err != nil {
		return err
	}

	partial := &glxlib.GLXFile{Citations: map[string]*glxlib.Citation{id: citation}}

	return finalizeAdd(io, &opts.addCommonOptions, ctx, glxlib.EntityTypeCitations, id, partial)
}

// buildExternalIDs parses each --external-id flag value of the form type:value
// into the canonical external_ids entry shape via glxlib.NewExternalIDEntry.
func buildExternalIDs(flags []string) ([]any, error) {
	if len(flags) == 0 {
		return nil, nil
	}
	out := make([]any, 0, len(flags))
	for _, f := range flags {
		typ, value, err := parseExternalIDFlag(f)
		if err != nil {
			return nil, err
		}
		out = append(out, glxlib.NewExternalIDEntry(value, typ))
	}

	return out, nil
}

// parsePropertyFlag splits "key=value" on the first "=". The key is trimmed
// and required; the value is kept verbatim but must not be blank.
func parsePropertyFlag(s string) (key, value string, err error) {
	key, value, ok := strings.Cut(s, "=")
	key = strings.TrimSpace(key)
	if !ok || key == "" || strings.TrimSpace(value) == "" {
		return "", "", fmt.Errorf("%w: %q", ErrAddPropertyFormat, s)
	}

	return key, value, nil
}

// buildEventPropertyFlags turns repeated --property key=value flags into an
// event properties map. Each key must be defined in the event_properties
// vocabulary. Integer and boolean properties are stored
// as typed values; a key given more than once becomes a list when the
// property is multi_value and is rejected otherwise. Value-level checks
// (vocabulary_type, reference_type) are left to whole-archive validation.
func buildEventPropertyFlags(flags []string, vocab map[string]*glxlib.PropertyDefinition) (map[string]any, error) {
	const vocabName = "event_properties"
	if len(flags) == 0 {
		return nil, nil
	}
	props := make(map[string]any, len(flags))
	for _, flag := range flags {
		key, raw, err := parsePropertyFlag(flag)
		if err != nil {
			return nil, err
		}
		def, ok := vocab[key]
		if !ok || def == nil {
			return nil, fmt.Errorf("%w: %s %q; %s", ErrAddPropertyUnknown, vocabName, key, propertyKeyHint(vocabName, vocab))
		}
		value, err := typedPropertyValue(key, raw, def)
		if err != nil {
			return nil, err
		}
		existing, seen := props[key]
		switch {
		case !seen:
			props[key] = value
		case def.MultiValue == nil || !*def.MultiValue:
			return nil, fmt.Errorf("%w: %s", ErrAddPropertyRepeated, key)
		default:
			list, isList := existing.([]any)
			if !isList {
				list = []any{existing}
			}
			props[key] = append(list, value)
		}
	}

	return props, nil
}

// typedPropertyValue converts a raw flag value to the property's value_type.
func typedPropertyValue(key, raw string, def *glxlib.PropertyDefinition) (any, error) {
	switch def.ValueType {
	case "integer":
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("%w: %s=%q is not an integer", ErrAddPropertyFormat, key, raw)
		}

		return n, nil
	case "boolean":
		b, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("%w: %s=%q is not a boolean", ErrAddPropertyFormat, key, raw)
		}

		return b, nil
	case "date":
		if err := validateDateFlag("--property "+key, raw); err != nil {
			return nil, err
		}

		return raw, nil
	default:
		return raw, nil
	}
}

// propertyKeyHint lists the defined property keys for a rejection message.
func propertyKeyHint(vocabName string, vocab map[string]*glxlib.PropertyDefinition) string {
	entries := make(map[string]*glxlib.VocabularyEntry, len(vocab))
	for key := range vocab {
		entries[key] = nil
	}

	return vocabKeyHint(vocabName, entries)
}

// =============================================================================
// add relationship
// =============================================================================

type addRelationshipOptions struct {
	addCommonOptions
	Type         string
	Parents      []string
	Children     []string
	Spouses      []string
	Participants []string
	StartEvent   string
	EndEvent     string
}

// addRelationship mints a Relationship entity from the supplied flags. At
// least two participants must be specified via --parent/--child/--spouse or
// the generic --participant person-id:role flag.
func addRelationship(io *IOStreams, opts *addRelationshipOptions) error {
	ctx, err := loadAddContext(io, opts.ArchivePath)
	if err != nil {
		return err
	}

	if strings.TrimSpace(opts.Type) == "" {
		return ErrAddRelationshipTypeRequired
	}
	if err := validateVocabKey(ctx.archive, glxlib.VocabRelationshipTypes, opts.Type); err != nil {
		return err
	}
	if err := validateRefExists(ctx.archive, glxlib.EntityTypeEvents, opts.StartEvent); err != nil {
		return err
	}
	if err := validateRefExists(ctx.archive, glxlib.EntityTypeEvents, opts.EndEvent); err != nil {
		return err
	}

	participants, err := buildRelationshipParticipants(ctx.archive, opts)
	if err != nil {
		return err
	}
	if len(participants) < 2 {
		return ErrAddRelationshipParticipantsRequired
	}

	rel := &glxlib.Relationship{
		Type:         opts.Type,
		Participants: participants,
		StartEvent:   opts.StartEvent,
		EndEvent:     opts.EndEvent,
	}
	if len(opts.Notes) > 0 {
		rel.Notes = glxlib.NoteList(opts.Notes)
	}
	id, err := newEntityID(ctx, glxlib.EntityTypeRelationships, rel, &opts.addCommonOptions)
	if err != nil {
		return err
	}
	if err := checkDuplicateRelationship(io, ctx.archive, rel, id, opts.Force); err != nil {
		return err
	}

	partial := &glxlib.GLXFile{Relationships: map[string]*glxlib.Relationship{id: rel}}

	return finalizeAdd(io, &opts.addCommonOptions, ctx, glxlib.EntityTypeRelationships, id, partial)
}

// checkDuplicateRelationship refuses rel when the archive already records it
// (#1506): a relationship of the same type between the same participants in
// the same roles, or a parent-child relationship every link of which another
// relationship already records. With force it warns instead. A parent-child
// relationship only some of whose links are already recorded is added with a
// warning naming them.
func checkDuplicateRelationship(io *IOStreams, archive *glxlib.GLXFile, rel *glxlib.Relationship, id string, force bool) error {
	if existing := glxlib.FindDuplicateRelationship(archive, rel, id); len(existing) > 0 {
		names := strings.Join(existing, ", ")
		if !force {
			return fmt.Errorf("%w: %s already records a %s relationship between these participants in these roles; "+
				"edit it instead, or pass --force to add another", ErrAddRelationshipDuplicate, names, rel.Type)
		}
		io.Errorf("Warning: %s duplicates %s (same type and participants in the same roles)\n", id, names)

		return nil
	}

	recorded, total := glxlib.FindRecordedParentChildLinks(archive, rel, id)
	if len(recorded) == 0 {
		return nil
	}
	descs := make([]string, len(recorded))
	for i, l := range recorded {
		descs[i] = fmt.Sprintf("%s to %s in %s", l.ParentID, l.ChildID, l.RecordedIn)
	}
	list := strings.Join(descs, "; ")
	if len(recorded) == total && !force {
		return fmt.Errorf("%w: every parent-child link it records is already recorded (%s); "+
			"edit that relationship instead, or pass --force to add another", ErrAddRelationshipDuplicate, list)
	}
	io.Errorf("Warning: %s records parent-child links already recorded elsewhere (%s)\n", id, list)

	return nil
}

func buildRelationshipParticipants(archive *glxlib.GLXFile, opts *addRelationshipOptions) ([]glxlib.Participant, error) {
	parts := make([]glxlib.Participant, 0, len(opts.Parents)+len(opts.Children)+len(opts.Spouses)+len(opts.Participants))
	seen := make(map[string]struct{})
	add := func(person, role string) error {
		if err := validateRefExists(archive, glxlib.EntityTypePersons, person); err != nil {
			return err
		}
		if err := validateVocabKey(archive, glxlib.VocabParticipantRoles, role); err != nil {
			return err
		}
		key := person + ":" + role
		if _, dup := seen[key]; dup {
			return nil
		}
		seen[key] = struct{}{}
		parts = append(parts, glxlib.Participant{Person: person, Role: role})

		return nil
	}
	for _, p := range opts.Parents {
		if err := add(p, glxlib.ParticipantRoleParent); err != nil {
			return nil, err
		}
	}
	for _, c := range opts.Children {
		if err := add(c, glxlib.ParticipantRoleChild); err != nil {
			return nil, err
		}
	}
	for _, s := range opts.Spouses {
		if err := add(s, glxlib.ParticipantRoleSpouse); err != nil {
			return nil, err
		}
	}
	for _, flag := range opts.Participants {
		person, role, err := parseParticipantFlag(flag)
		if err != nil {
			return nil, err
		}
		if err := add(person, role); err != nil {
			return nil, err
		}
	}

	return parts, nil
}

// =============================================================================
// add assertion
// =============================================================================

type addAssertionOptions struct {
	addCommonOptions
	SubjectPerson       string
	SubjectEvent        string
	SubjectRelationship string
	SubjectPlace        string

	Property    string
	Value       string
	Participant string // person-id:role; mutually exclusive with property/value
	// PayloadFlagSet records that a payload flag was given, even with an empty
	// value, so an unset shell variable is not read as an existential assertion.
	PayloadFlagSet bool
	AssertionDate  string
	Confidence     string
	Status         string

	Sources   []string
	Citations []string
	Media     []string
}

// addAssertion mints an Assertion entity from the supplied flags. Exactly one
// of --subject-person/event/relationship/place must be given. The payload is
// either --property + --value (a fact assertion) or --participant (a
// participant-role assertion); the two payload shapes are mutually exclusive.
func addAssertion(io *IOStreams, opts *addAssertionOptions) error {
	ctx, err := loadAddContext(io, opts.ArchivePath)
	if err != nil {
		return err
	}

	subjectType, subjectID, err := resolveAssertionSubject(ctx.archive, opts)
	if err != nil {
		return err
	}
	if err := validateAssertionPayload(opts); err != nil {
		return err
	}
	if err := validateVocabKey(ctx.archive, glxlib.VocabConfidenceLevels, opts.Confidence); err != nil {
		return err
	}
	if err := validateDateFlag("--date", opts.AssertionDate); err != nil {
		return err
	}
	participant, err := resolveAssertionParticipant(ctx.archive, opts)
	if err != nil {
		return err
	}
	if err := validateAssertionRefs(ctx.archive, opts); err != nil {
		return err
	}

	assertion := buildAssertion(opts, subjectType, subjectID, participant)
	id, err := newEntityID(ctx, glxlib.EntityTypeAssertions, assertion, &opts.addCommonOptions)
	if err != nil {
		return err
	}

	partial := &glxlib.GLXFile{Assertions: map[string]*glxlib.Assertion{id: assertion}}

	return finalizeAdd(io, &opts.addCommonOptions, ctx, glxlib.EntityTypeAssertions, id, partial)
}

// validateAssertionPayload enforces the "either --property+--value OR
// --participant" payload contract. --property without --value (or vice
// versa) is rejected — half a fact assertion is not a valid shape. With none
// of them the assertion is existential: it attests that the subject exists, and
// must cite something, since the evidence is all it says (#1376). A payload flag
// given an empty value is refused, and an empty evidence ID cites nothing.
func validateAssertionPayload(opts *addAssertionOptions) error {
	hasProperty := opts.Property != ""
	hasValue := opts.Value != ""
	hasParticipant := opts.Participant != ""
	hasFact := hasProperty && hasValue
	hasPartialFact := (hasProperty || hasValue) && !hasFact
	isGiven := func(id string) bool { return id != "" }
	hasEvidence := slices.ContainsFunc(opts.Sources, isGiven) ||
		slices.ContainsFunc(opts.Citations, isGiven) ||
		slices.ContainsFunc(opts.Media, isGiven)

	switch {
	case hasPartialFact:
		return ErrAddAssertionPayloadRequired
	case !hasFact && !hasParticipant && (opts.PayloadFlagSet || !hasEvidence):
		return ErrAddAssertionPayloadRequired
	case hasFact && hasParticipant:
		return ErrAddAssertionPayloadConflict
	case slices.Contains(opts.Sources, "") || slices.Contains(opts.Citations, "") || slices.Contains(opts.Media, ""):
		return ErrAddAssertionEmptyEvidence
	}

	return nil
}

// resolveAssertionParticipant parses and validates the optional --participant
// flag, returning nil when --participant was not supplied.
func resolveAssertionParticipant(archive *glxlib.GLXFile, opts *addAssertionOptions) (*glxlib.Participant, error) {
	if opts.Participant == "" {
		return nil, nil
	}
	person, role, err := parseParticipantFlag(opts.Participant)
	if err != nil {
		return nil, err
	}
	if err := validateRefExists(archive, glxlib.EntityTypePersons, person); err != nil {
		return nil, err
	}
	if err := validateVocabKey(archive, glxlib.VocabParticipantRoles, role); err != nil {
		return nil, err
	}

	return &glxlib.Participant{Person: person, Role: role}, nil
}

// validateAssertionRefs reference-checks all supporting evidence IDs.
func validateAssertionRefs(archive *glxlib.GLXFile, opts *addAssertionOptions) error {
	for _, sid := range opts.Sources {
		if err := validateRefExists(archive, glxlib.EntityTypeSources, sid); err != nil {
			return err
		}
	}
	for _, cid := range opts.Citations {
		if err := validateRefExists(archive, glxlib.EntityTypeCitations, cid); err != nil {
			return err
		}
	}
	for _, mid := range opts.Media {
		if err := validateRefExists(archive, glxlib.EntityTypeMedia, mid); err != nil {
			return err
		}
	}

	return nil
}

// buildAssertion assembles the Assertion struct from the validated inputs.
func buildAssertion(opts *addAssertionOptions, subjectType glxlib.EntityType, subjectID string, participant *glxlib.Participant) *glxlib.Assertion {
	assertion := &glxlib.Assertion{
		Subject:     assertionSubjectRef(subjectType, subjectID),
		Property:    opts.Property,
		Value:       opts.Value,
		Date:        glxlib.DateString(opts.AssertionDate),
		Participant: participant,
		Confidence:  opts.Confidence,
		Status:      opts.Status,
		Sources:     copyStrings(opts.Sources),
		Citations:   copyStrings(opts.Citations),
		Media:       copyStrings(opts.Media),
	}
	if len(opts.Notes) > 0 {
		assertion.Notes = glxlib.NoteList(opts.Notes)
	}

	return assertion
}

// resolveAssertionSubject enforces "exactly one of --subject-*" and returns the
// entity type + ID. Each non-empty subject flag is also reference-checked.
// Iterated as an ordered slice (not a map) so error messages, future
// conflict-reporting extensions, and tests stay deterministic across runs.
func resolveAssertionSubject(archive *glxlib.GLXFile, opts *addAssertionOptions) (glxlib.EntityType, string, error) {
	subjects := []struct {
		entityType glxlib.EntityType
		id         string
	}{
		{glxlib.EntityTypePersons, opts.SubjectPerson},
		{glxlib.EntityTypeEvents, opts.SubjectEvent},
		{glxlib.EntityTypeRelationships, opts.SubjectRelationship},
		{glxlib.EntityTypePlaces, opts.SubjectPlace},
	}
	var (
		chosenType glxlib.EntityType
		chosenID   string
	)
	for _, s := range subjects {
		if s.id == "" {
			continue
		}
		if chosenID != "" {
			return "", "", ErrAddSubjectConflict
		}
		chosenType, chosenID = s.entityType, s.id
	}
	if chosenID == "" {
		return "", "", ErrAddSubjectRequired
	}
	if err := validateRefExists(archive, chosenType, chosenID); err != nil {
		return "", "", err
	}

	return chosenType, chosenID, nil
}

// assertionSubjectRef builds an EntityRef from the resolved subject type/id.
func assertionSubjectRef(entityType glxlib.EntityType, id string) glxlib.EntityRef {
	switch entityType {
	case glxlib.EntityTypePersons:
		return glxlib.EntityRef{Person: id}
	case glxlib.EntityTypeEvents:
		return glxlib.EntityRef{Event: id}
	case glxlib.EntityTypeRelationships:
		return glxlib.EntityRef{Relationship: id}
	case glxlib.EntityTypePlaces:
		return glxlib.EntityRef{Place: id}
	}

	return glxlib.EntityRef{}
}

// =============================================================================
// small helpers
// =============================================================================

// copyStrings returns a fresh copy of `s`, or nil if `s` is empty. Used when
// assigning user-supplied slices to entity fields to avoid the runner's caller
// inadvertently mutating archive state through a shared slice.
func copyStrings(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	out := make([]string, len(s))
	copy(out, s)

	return out
}

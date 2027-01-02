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

	glxlib "github.com/genealogix/glx/go-glx"
)

// Command validation errors
var (
	ErrInvalidApproximation       = glxlib.ErrInvalidApproximation
	ErrMissingArguments           = errors.New("missing required argument(s)")
	ErrTooManyArguments           = errors.New("too many arguments")
	ErrImportOutputRequired       = errors.New(`required flag(s) "output" not set`)
	ErrMediaFileNotFound          = errors.New("file not found")
	ErrUnknownCensusCountry       = glxlib.ErrUnknownCensusCountry
	ErrValidationWithErrors       = errors.New("validation failed with errors")
	ErrInvalidFormat              = errors.New("invalid format (must be 'single' or 'multi')")
	ErrGEDCOMFileNotFound         = errors.New("GEDCOM file not found")
	ErrTargetNotDirectory         = errors.New("target path exists and is not a directory")
	ErrNonEmptyDirectory          = errors.New("cannot run 'glx init' in a non-empty directory. Please create a new directory for your family archive")
	ErrInputDirectoryNotFound     = errors.New("input directory not found")
	ErrOutputFileExists           = errors.New("output file already exists (please remove it first)")
	ErrInputFileNotFound          = errors.New("input file not found")
	ErrOutputDirectoryExists      = errors.New("output directory already exists (please remove it first)")
	ErrStructuralValidationFailed = errors.New("structural validation failed")
	ErrNothingToValidate          = errors.New("nothing to validate")
	ErrValidationFailed           = errors.New("validation failed")
	ErrYAMLNotObject              = errors.New("YAML document is not an object")
	ErrPathNotFound               = errors.New("path not found")
	ErrInvalidPath                = errors.New("invalid path")
	ErrPointerNotObject           = errors.New("pointer does not reference an object")
	ErrFileValidationFailed       = errors.New("validation of file failed")
	ErrYAMLParseFailed            = errors.New("failed to parse YAML file")
	ErrMultipleFilesFailed        = errors.New("multiple files failed validation")
	ErrInvalidExportFormat        = errors.New("invalid GEDCOM version format")
	ErrInputNotFound              = errors.New("input path not found")
	ErrInvalidARK                 = errors.New("not a valid FamilySearch ARK")
	ErrEmptyARK                   = errors.New("empty ARK")
	ErrImportOtherPersons         = errors.New("the output folder already has other people")
	ErrLinkSourceRequired         = errors.New("exactly one of --source or --create-source is required")
	ErrLinkSourceConflict         = errors.New("--source and --create-source are mutually exclusive")
	ErrLinkSourceNotFound         = errors.New("--source not found in archive")
	ErrGEDZIPNilBundle            = glxlib.ErrGEDZIPNilBundle
	ErrGEDZIPMissingGedcom        = glxlib.ErrGEDZIPMissingGedcom
	ErrGEDZIPMultipleGedcom       = glxlib.ErrGEDZIPMultipleGedcom
	ErrGEDZIPInvalidEntry         = glxlib.ErrGEDZIPInvalidEntry
	ErrGEDZIPNotValidArchive      = errors.New("file is not a valid zip archive")
	ErrGEDZIPDuplicateEntry       = glxlib.ErrGEDZIPDuplicateEntry
	ErrGEDZIPTooManyEntries       = errors.New("gedzip archive entry count exceeds the per-archive limit")
	ErrGEDZIPEntryTooLarge        = errors.New("gedzip archive entry exceeds the per-entry decompressed size limit")
	ErrGEDZIPUnsupportedAlgorithm = glxlib.ErrGEDZIPUnsupportedAlgorithm

	// Person lookup errors, shared by the commands that take a person argument.
	// ErrNoPersonMatch is wrapped with the unresolved query so callers that
	// accept more than a person (e.g. `glx evidence`) can recognize the
	// no-match case and report their own wider vocabulary instead.
	ErrNoPersonMatch = errors.New("no person found matching")

	// `glx add` errors
	ErrAddEntityExists                     = errors.New("entity ID already exists (use --force to overwrite)")
	ErrAddInvalidID                        = errors.New("entity ID is not a safe filename")
	ErrAddVocabKeyUnknown                  = errors.New("value not present in vocabulary")
	ErrAddRefNotFound                      = errors.New("referenced entity does not exist in the archive")
	ErrAddParticipantFormat                = errors.New("--participant must be in the form person-id:role")
	ErrAddExternalIDFormat                 = errors.New("--external-id must be in the form type:value")
	ErrAddSubjectRequired                  = errors.New("exactly one of --subject-person, --subject-event, --subject-relationship, --subject-place is required")
	ErrAddSubjectConflict                  = errors.New("--subject-* flags are mutually exclusive")
	ErrAddAssertionPayloadRequired         = errors.New("an assertion needs --property and --value together, or --participant, or neither with at least one --source, --citation or --media (asserts that the subject exists)")
	ErrAddAssertionPayloadConflict         = errors.New("--property/--value and --participant are mutually exclusive")
	ErrAddAssertionEmptyEvidence           = errors.New("--source, --citation and --media must not be empty")
	ErrAddPersonNameRequired               = errors.New("at least one of --given, --surname, or --id is required")
	ErrAddRelationshipParticipantsRequired = errors.New("a relationship needs at least two participants (use --parent/--child or --participant)")
	ErrAddRelationshipDuplicate            = errors.New("duplicate relationship")
	ErrAddPlaceNameRequired                = errors.New("--name is required")
	ErrAddTemporalParentReplace            = errors.New("--parent cannot replace a dated parent history")
	ErrAddEventTypeRequired                = errors.New("--type is required")
	ErrAddEventPrincipalEmpty              = errors.New("--principal must name a person ID: empty value")
	ErrAddEventParticipantsRequired        = errors.New("an event needs at least one participant (use --principal or --participant)")
	ErrAddDateInvalid                      = errors.New("not a valid GLX date")
	ErrAddRepositoryNameRequired           = errors.New("--name is required")
	ErrAddSourceTitleRequired              = errors.New("--title is required")
	ErrAddCitationSourceRequired           = errors.New("--source is required")
	ErrAddCitationDistinguisherRequired    = errors.New("at least one of --url, --locator, --text-from-source, or --id is required (otherwise citation IDs would not be idempotent)")
	ErrAddRelationshipTypeRequired         = errors.New("--type is required")
	ErrAddResearchLogDescriptorRequired    = errors.New("at least one of --title, --subject-*, --objective, or --id is required")
	ErrAddSearchLogRequired                = errors.New("--log is required")
	ErrAddSearchWhatRequired               = errors.New("a search needs at least one of --source, --repository, --collection, --query, or --citation")
	ErrAddSearchLogAmbiguous               = errors.New("research log is defined in more than one file")
	ErrAddStudyTitleRequired               = errors.New("--title is required")
	ErrAddPropertyFormat                   = errors.New("--property must be in the form key=value")
	ErrAddPropertyUnknown                  = errors.New("property not defined in the vocabulary")
	ErrAddPropertyRepeated                 = errors.New("property given more than once but is not multi-value")
	ErrSetIDRequired                       = errors.New("an entity ID is required")
	ErrSetNothingToChange                  = errors.New("nothing to change: give at least one field flag")
	ErrSetPropertyNotSet                   = errors.New("--unset-property names a property the entity does not have")
	ErrSetPropertySetAndUnset              = errors.New("property both set and unset")
	ErrSetFieldNotSet                      = errors.New("flag removes a field the entity does not have")
	ErrSetEntityAmbiguous                  = errors.New("entity is defined in more than one file")
	ErrSetNoteBlank                        = errors.New("--note needs some text")

	// `glx evidence` errors
	ErrEvidenceUnknownFormat = errors.New("unknown output format (must be 'text' or 'json')")
	// ErrEvidenceNoSubject is wrapped with the unresolved query. It replaces the
	// old person-only "no person found matching" for `glx evidence`, which read
	// as "that person does not exist" rather than "this command takes a person"
	// and is now simply wrong: events, places, and relationships resolve too.
	ErrEvidenceNoSubject = errors.New("no person, event, place, or relationship found matching")
	// ErrEvidenceSubjectAmbiguous reports a query that is the entity ID of more
	// than one subject type, which only a hand-edited archive can produce.
	ErrEvidenceSubjectAmbiguous = errors.New("ID belongs to more than one entity")

	// `glx census add` errors
	ErrCensusNeighborUnknownPerson = errors.New("census neighbor references a person not in the archive or the template")

	// `glx households` errors
	ErrHouseholdsNoTarget      = errors.New("give a person, or --place to list every census household at a place")
	ErrHouseholdsUnknownFormat = errors.New("unknown output format (must be 'text' or 'json')")
	ErrHouseholdsPlaceNotFound = errors.New("place not found")

	// `glx migrations` errors
	ErrMigrationsUnknownFormat     = errors.New("unknown output format (must be 'text' or 'json')")
	ErrMigrationsPersonOrPattern   = errors.New("a person argument or --pattern is required")
	ErrMigrationsPersonAndPattern  = errors.New("a person argument and --pattern are mutually exclusive")
	ErrMigrationsFamilyWithPattern = errors.New("--family requires a person argument and cannot be combined with --pattern")
	ErrMigrationsPatternTooShort   = errors.New("--pattern needs at least two comma-separated place names")

	// `glx serve --edit` errors
	ErrServeEditNeedsDirectory       = errors.New("--edit needs a multi-file (directory) archive; run 'glx split' to convert a single-file archive")
	ErrServePersonNotStandalone      = errors.New("person is not stored alone in its own file, so the editor cannot rewrite it safely; edit it in a text editor or the CLI")
	ErrServeChangedOnDisk            = errors.New("this record changed on disk since it was loaded; reload the page and make the edit again")
	ErrServeTemporalName             = errors.New("person has more than one name (a temporal list); edit names in a text editor")
	ErrServePersonNameRequired       = errors.New("a given name or a surname is required")
	ErrServeRelationUnknown          = errors.New("relation must be parent, child, or spouse")
	ErrServeRelationshipSelfLink     = errors.New("a person cannot be related to themselves")
	ErrServeEventDuplicate           = errors.New("the archive already records an event with this type, date, place, people and notes")
	ErrServeParticipantEmpty         = errors.New("every participant needs a person and a role")
	ErrServeParticipantUnknown       = errors.New("the form names a participant this record does not have; reload the page and make the edit again")
	ErrServeParticipantRepeated      = errors.New("the same person is listed twice with the same role")
	ErrServeEventNoParticipants      = errors.New("an event needs at least one participant")
	ErrServeEventTypeRequired        = errors.New("an event type is required")
	ErrServeRelationshipTypeRequired = errors.New("a relationship type is required")
	ErrServeRelationshipTooFew       = errors.New("this type of relationship needs at least two people; only a couple may be recorded with one")
	ErrServeRelationshipDuplicate    = errors.New("the archive already records this relationship")
	ErrServePlaceNameRequired        = errors.New("a place name is required")
	ErrServePlaceDuplicate           = errors.New("the archive already has this place")
	ErrServeValueRequired            = errors.New("a row needs a value; fill it in or remove the row")
	ErrServeValueUnknown             = errors.New("the form names a row this person does not have; reload the page and make the edit again")
	ErrServeValuesNotEditable        = errors.New("property is stored in a shape the form cannot edit; edit it in a text editor")
	ErrServeRecordReferenced         = errors.New("other records still refer to this one; change or remove them first")
	ErrServePropertyNotSimple        = errors.New("property is not a single value; edit it in a text editor")
	ErrServeSerializePerson          = errors.New("serializing person")
	ErrServeCommitNeedsEdit          = errors.New("--commit records changes made in the browser, so it needs --edit")
	ErrServeCommitNoRepo             = errors.New("--commit needs an archive inside a Git repository; run 'git init' and commit the archive first")
	ErrServeCommitNoCommits          = errors.New("the Git repository has no commits yet; commit the archive first (git add . && git commit -m \"Initial archive\")")
	ErrServeCommitDetached           = errors.New("no Git branch is checked out (detached HEAD); switch to a branch first")
	ErrServeCommitNoIdentity         = errors.New("git does not know who you are; set user.name and user.email with 'git config'")
	ErrServeCommitSigning            = errors.New("commit.gpgSign is on and --commit cannot sign commits; serve without --commit and commit with git")
	ErrServeCommitUnfinished         = errors.New("a Git merge, rebase, cherry-pick or revert is unfinished; finish it first")
	ErrServeCommitConflicts          = errors.New("the Git index has unresolved conflicts; resolve them first")
	ErrServeCommitNotDirectory       = errors.New("directory is a symlink or submodule in Git, which --commit does not write through")
	ErrServeCommitLocked             = errors.New("another Git process is using the repository (index.lock exists)")
	ErrServeCommitIgnored            = errors.New("file is excluded by .gitignore")

	// `glx cache` errors
	ErrCacheNotDirectory = errors.New("binary cache is only supported for multi-file (directory) archives")
	ErrCacheNotFound     = errors.New("no binary cache found (run 'glx cache build' first)")
	ErrNotCacheFile      = errors.New("file is not a glx binary cache")
	ErrCacheVersion      = errors.New("binary cache uses an incompatible cache format version")
	ErrCacheTooLarge     = errors.New("binary cache file exceeds the maximum decodable size")

	// ErrRenameTargetFileExists is returned by glx rename when the entity's
	// file would be renamed onto a path that already exists in the archive.
	ErrRenameTargetFileExists = errors.New("target file already exists")

	// ErrRenameThroughSymlink is returned by glx rename when a file it would
	// rewrite or remove is a symlink; writing through it could clobber a file
	// outside the archive.
	ErrRenameThroughSymlink = errors.New("refusing to rewrite a symlinked archive file")

	// ErrRenamePathEscapesArchive is returned by glx rename when a planned
	// file path would resolve outside the archive root.
	ErrRenamePathEscapesArchive = errors.New("planned file path escapes the archive root")

	// ErrPathNotArchiveContent is returned when a planned write would land
	// where the archive loader does not read, such as under a directory
	// symlink that resolves into a dot-prefixed directory. The entities
	// written there would be missing from the next load.
	ErrPathNotArchiveContent = errors.New("planned file path resolves to a location the archive loader skips")

	// ErrRenameDuplicatePlanPath is returned by glx rename when its write plan
	// contains more than one operation for the same path. Applying both would
	// make the second overwrite the first, and rollback could not restore the
	// state in between, so the plan is refused before anything is written.
	ErrRenameDuplicatePlanPath = errors.New("write plan targets the same file twice")

	// ErrRenameFileChanged is returned by glx rename when a file it is about
	// to rewrite no longer holds the bytes that were loaded: it was edited
	// concurrently, or the loader resolved it through a Git symlink
	// placeholder (Windows, core.symlinks=false) and the on-disk file is
	// really the placeholder.
	ErrRenameFileChanged = errors.New("file changed on disk since the archive was loaded")

	// ErrInterruptedInPlaceWrite is returned by an in-place archive write
	// (glx merge, merge-persons, migrate) when the journal an earlier write
	// leaves while it runs is still present: that write stopped part way, so
	// some files may hold its result and others not. The journal records the
	// prior content of every file the write touched.
	ErrInterruptedInPlaceWrite = errors.New("an earlier in-place write to this archive was interrupted")
)

// ErrAmbiguousMediaFilesDirs marks multiple conventional binary directories.
var ErrAmbiguousMediaFilesDirs = errors.New("ambiguous media/files directory spellings")

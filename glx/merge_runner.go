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

	glxlib "github.com/genealogix/glx/go-glx"
)

const defaultMergeThreshold = 0.6

// mergeResult holds statistics from a merge operation.
type mergeResult struct {
	Conflicts           []string
	IdenticalVocabulary int
	IdenticalEntities   int
	// IdenticalMedia lists the Media IDs whose source entity was skipped as
	// identical, so the destination's entity is the one that stayed.
	IdenticalMedia    []string
	NewPersons        int
	NewEvents         int
	NewRelationships  int
	NewPlaces         int
	NewSources        int
	NewCitations      int
	NewRepositories   int
	NewAssertions     int
	NewResearchLogs   int
	NewStudies        int
	NewMedia          int
	MediaFilesPlanned int // binaries scheduled to copy from src into dest
	MediaFilesRenamed int // planned binaries that needed a dedup rename
	MediaFilesCopied  int // binaries actually copied after the save
	MediaFilesSkipped int // planned binaries dropped because their entity didn't merge
}

// TotalNew returns the total number of new entities merged.
func (r *mergeResult) TotalNew() int {
	return r.NewPersons + r.NewEvents + r.NewRelationships + r.NewPlaces +
		r.NewSources + r.NewCitations + r.NewRepositories + r.NewAssertions +
		r.NewResearchLogs + r.NewStudies + r.NewMedia
}

// mergeArchivesInMemory merges src into dest, returning statistics.
func mergeArchivesInMemory(dest, src *glxlib.GLXFile) *mergeResult {
	// Snapshot counts before merge
	before := entityCounts(dest)

	merged := dest.MergeArchive(src)

	// Compute new entities added
	after := entityCounts(dest)

	return &mergeResult{
		Conflicts:           merged.Conflicts,
		IdenticalVocabulary: merged.IdenticalVocabulary,
		IdenticalEntities:   merged.IdenticalEntities,
		IdenticalMedia:      merged.Identical["media"],
		NewPersons:          after.persons - before.persons,
		NewEvents:           after.events - before.events,
		NewRelationships:    after.relationships - before.relationships,
		NewPlaces:           after.places - before.places,
		NewSources:          after.sources - before.sources,
		NewCitations:        after.citations - before.citations,
		NewRepositories:     after.repositories - before.repositories,
		NewAssertions:       after.assertions - before.assertions,
		NewResearchLogs:     after.researchLogs - before.researchLogs,
		NewStudies:          after.studies - before.studies,
		NewMedia:            after.media - before.media,
	}
}

type counts struct {
	persons, events, relationships, places int
	sources, citations, repositories       int
	assertions, researchLogs, studies      int
	media                                  int
}

func entityCounts(g *glxlib.GLXFile) counts {
	return counts{
		persons:       len(g.Persons),
		events:        len(g.Events),
		relationships: len(g.Relationships),
		places:        len(g.Places),
		sources:       len(g.Sources),
		citations:     len(g.Citations),
		repositories:  len(g.Repositories),
		assertions:    len(g.Assertions),
		researchLogs:  len(g.ResearchLogs),
		studies:       len(g.Studies),
		media:         len(g.Media),
	}
}

// mergeOptions holds the flags of `glx merge`.
type mergeOptions struct {
	Preview   bool
	Threshold float64
	// SameIDs says that a shared ID always means the same entity, as in two
	// edited copies of one archive, so the destination's version is kept.
	SameIDs bool
}

// mergeArchives loads two archives, merges src into dest, and saves.
//
//nolint:gocognit,gocyclo // top-level orchestrator: load + path-resolve + preview branch + merge + media plan + save
func mergeArchives(srcPath, destPath string, opts mergeOptions) error {
	// Resolve to absolute paths so "." is reported, and compared by the media
	// planner, as the directory it names.
	var err error
	destPath, err = filepath.Abs(destPath)
	if err != nil {
		return fmt.Errorf("resolving destination path: %w", err)
	}
	srcPath, err = filepath.Abs(srcPath)
	if err != nil {
		return fmt.Errorf("resolving source path: %w", err)
	}

	// Load destination
	destInfo, err := os.Stat(destPath)
	if err != nil {
		return fmt.Errorf("cannot access destination: %w", err)
	}

	var dest *glxlib.GLXFile
	var destFiles map[string][]byte
	destIsDir := destInfo.IsDir()

	if destIsDir {
		// A directory holding a single-file archive would get multi-file
		// entity files written beside the single file, which silently lacks
		// them (#1356). Merging into the .glx file itself is supported.
		if err := refuseSingleFileArchive("merge", destPath); err != nil {
			return err
		}
		loaded, dupes, files, loadErr := loadArchiveForWrite(destPath)
		if loadErr != nil {
			return fmt.Errorf("failed to load destination archive: %w", loadErr)
		}
		for _, d := range dupes {
			termErrorf("Warning (dest): %s\n", d)
		}
		dest = loaded
		destFiles = files
	} else {
		loaded, loadErr := readSingleFileArchive(destPath, false)
		if loadErr != nil {
			return fmt.Errorf("failed to load destination archive: %w", loadErr)
		}
		dest = loaded
	}

	// Load source
	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return fmt.Errorf("cannot access source: %w", err)
	}

	var src *glxlib.GLXFile
	if srcInfo.IsDir() {
		loaded, dupes, loadErr := LoadArchiveWithOptions(srcPath, false)
		if loadErr != nil {
			return fmt.Errorf("failed to load source archive: %w", loadErr)
		}
		for _, d := range dupes {
			termErrorf("Warning (src): %s\n", d)
		}
		src = loaded
	} else {
		loaded, loadErr := readSingleFileArchive(srcPath, false)
		if loadErr != nil {
			return fmt.Errorf("failed to load source archive: %w", loadErr)
		}
		src = loaded
	}

	// Records of independent archives can share an ID by accident (#1668), so
	// the source's get their own before anything compares or merges the two.
	var reassigned []glxlib.ReassignedID
	var links []glxlib.PossibleDuplicateLink
	if !opts.SameIDs {
		differentMedia, mediaErr := mediaWithDifferentFiles(srcPath, destPath, src, dest)
		if mediaErr != nil {
			return fmt.Errorf("planning source media copies: %w", mediaErr)
		}
		src, reassigned, err = glxlib.SeparateSharedIDs(dest, src, differentMedia...)
		if err != nil {
			return fmt.Errorf("comparing entity IDs: %w", err)
		}
		links, err = glxlib.FindPossibleDuplicateLinks(dest, src)
		if err != nil {
			return fmt.Errorf("looking for people in both archives: %w", err)
		}
	}

	// Run cross-archive duplicate detection before merge (both archives still intact).
	// Snapshot dest person IDs so labels can attribute each person to the archive
	// it originated in — post-merge, dest contains src persons too, which would
	// collapse the dest/src distinction the label needs.
	var dupResult *glxlib.DuplicateResult
	var origDestPersonIDs map[string]struct{}
	if opts.Preview {
		var dupErr error
		dupResult, dupErr = glxlib.FindCrossArchiveDuplicates(dest, src, glxlib.DuplicateOptions{
			Threshold: opts.Threshold,
		})
		if dupErr != nil {
			return fmt.Errorf("failed to detect cross-archive duplicates: %w", dupErr)
		}
		origDestPersonIDs = make(map[string]struct{}, len(dest.Persons))
		for id := range dest.Persons {
			origDestPersonIDs[id] = struct{}{}
		}
	}

	// Merge
	result := mergeArchivesInMemory(dest, src)
	if err := glxlib.AddPossibleDuplicateLinks(dest, links); err != nil {
		return fmt.Errorf("linking people in both archives: %w", err)
	}
	result.NewRelationships += len(links)

	// Plan source media binary copies after the merge, so equality is judged
	// on the URIs the source archive wrote. A source entity the merge added is
	// the same pointer in dest, so the planner's name-collision URI rewrites
	// still reach the merged archive. Only multi-file destinations can hold
	// binaries; warn and skip the plan otherwise.
	var mediaPlan []plannedMediaCopy
	if destIsDir {
		plan, planErr := planSourceMediaCopies(srcPath, destPath, src)
		if planErr != nil {
			return fmt.Errorf("planning source media copies: %w", planErr)
		}
		mediaPlan = adoptIdenticalMedia(plan, dest, result.IdenticalMedia)
	} else if srcInfo.IsDir() {
		warnOrphanSourceMedia(srcPath, src)
	}
	for _, p := range mediaPlan {
		if !p.ReuseExisting {
			result.MediaFilesPlanned++
		}
	}
	for _, p := range mediaPlan {
		if !p.ReuseExisting && filepath.Base(p.SrcPath) != p.TargetName {
			result.MediaFilesRenamed++
		}
	}

	// Report
	termPrintf("Merging %s into %s\n\n", srcPath, destPath)
	printMergeReport(result)
	reassigned = printMissingReferences(reassigned)
	printReassignedIDs(reassigned, dest, opts.Preview)
	printPossibleDuplicateLinks(links, dest)

	// Show cross-archive duplicates in preview mode
	if opts.Preview && dupResult != nil {
		printCrossArchiveDuplicates(dupResult, dest, src, origDestPersonIDs)
	}

	if opts.Preview {
		if result.MediaFilesPlanned > 0 {
			termPrintf("\n  Would copy %d media file(s) into %s", result.MediaFilesPlanned, glxlib.MediaFilesDir)
			if result.MediaFilesRenamed > 0 {
				termPrintf(" (%d renamed to avoid name collisions)", result.MediaFilesRenamed)
			}
			termPrintln("")
		}
		termPrintln("\n(preview — no files written)")

		return nil
	}

	// Save — multi-file archives are rewritten in place, file by file, each
	// write atomic with rollback (#1247). Single-file archives use
	// atomic per-file writes.
	if destIsDir {
		copied, skipped, publishErr := publishMergedMultiFileArchive(destPath, destFiles, dest, mediaPlan)
		if publishErr != nil {
			return publishErr
		}
		result.MediaFilesCopied = copied
		result.MediaFilesSkipped = skipped
		printMediaCopyReport(result)

		return nil
	}

	return writeSingleFileArchive(destPath, dest, false)
}

// publishMergedMultiFileArchive commits binaries before metadata so an
// exclusive-copy collision cannot leave a newly written URI pointing at a
// different writer's bytes. A confirmed metadata rollback removes only our new files.
func publishMergedMultiFileArchive(destPath string, loaded map[string][]byte, archive *glxlib.GLXFile, plan []plannedMediaCopy) (copied, skipped int, err error) {
	if err := checkInPlaceJournal(destPath); err != nil {
		return 0, 0, err
	}
	if len(plan) == 0 {
		return 0, 0, writeArchiveInPlace(destPath, loaded, archive, rewriteChanged)
	}
	currentFiles, err := archiveMediaFilesDir(destPath)
	if err != nil {
		return 0, 0, fmt.Errorf("inspecting destination media/files: %w", err)
	}
	if len(plan) > 0 && plan[0].TargetDir != "" {
		plannedFiles := filepath.Join(destPath, filepath.FromSlash(plan[0].TargetDir))
		matches := currentFiles == plannedFiles || currentFiles == "" && plan[0].TargetDir == glxlib.MediaFilesDir
		if !matches {
			return 0, 0, fmt.Errorf("destination media/files changed after planning: %w", os.ErrInvalid)
		}
	}
	copied, skipped, rollback, err := executeMediaCopiesWithRollback(plan, destPath, archive)
	if err != nil {
		return copied, skipped, fmt.Errorf("copying source media binaries: %w", err)
	}
	if err := validateReusedMergeMedia(plan, destPath, archive); err != nil {
		rollback()

		return copied, skipped, err
	}
	if err := writeArchiveInPlace(destPath, loaded, archive, rewriteChanged); err != nil {
		if !errors.Is(err, errRollbackIncomplete) && mergeMetadataUnchanged(destPath, loaded) {
			rollback()
		}

		return copied, skipped, err
	}

	return copied, skipped, nil
}

// warnOrphanSourceMedia prints a warning when the source archive carries media
// binaries that a single-file destination cannot hold. Merged Media URIs will
// dangle in this case; the warning lets the user decide whether to convert the
// destination to multi-file or accept the dangling references. A source with no
// Media entity under media/files has nothing to dangle, so it stays silent.
func warnOrphanSourceMedia(srcPath string, src *glxlib.GLXFile) {
	if len(indexMediaByBasename(src.Media)) == 0 {
		return
	}
	srcFiles, err := archiveMediaFilesDir(srcPath)
	if err != nil {
		termErrorf("Warning: could not inspect source media/files: %v; single-file destination cannot hold binaries, so they will not be copied. Merged Media URIs may dangle.\n", err)

		return
	}
	if srcFiles == "" {
		return
	}
	entries, err := listMediaFilenames(srcFiles)
	if err != nil {
		termErrorf("Warning: could not read source media/files: %v; single-file destination cannot hold binaries, so they will not be copied. Merged Media URIs may dangle.\n", err)

		return
	}
	if len(entries) == 0 {
		return
	}
	termErrorf(
		"Warning: source has %d file(s) under %s; single-file destination cannot hold binaries, so they will not be copied. Merged Media URIs may dangle.\n",
		len(entries), glxlib.MediaFilesDir,
	)
}

// printMissingReferences lists the references to entities the source lacks,
// which need fixing by hand, and returns the entities it does have.
func printMissingReferences(reassigned []glxlib.ReassignedID) []glxlib.ReassignedID {
	var present, missing []glxlib.ReassignedID
	for _, entity := range reassigned {
		if entity.Missing {
			missing = append(missing, entity)
		} else {
			present = append(present, entity)
		}
	}
	if len(missing) > 0 {
		termPrintf("\n  Missing from the source (%d — the destination uses the ID, so references to it got a new one):\n", len(missing))
		for _, entity := range missing {
			termPrintf("    %s: %s → %s\n", entity.EntityType, entity.OldID, entity.NewID)
		}
	}

	return present
}

// printReassignedIDs says which source entities got a new ID: people by name,
// all of them in a preview, and the rest as counts.
func printReassignedIDs(reassigned []glxlib.ReassignedID, merged *glxlib.GLXFile, all bool) {
	if len(reassigned) == 0 {
		return
	}
	const shown = 20
	label := newPersonLabeler(merged)
	totals := make(map[glxlib.EntityType]int)
	termPrintf("\n  New IDs (%d — the destination uses the old ID for something else):\n", len(reassigned))
	for _, entity := range reassigned {
		totals[entity.EntityType]++
		if entity.EntityType == glxlib.EntityTypePersons && (all || totals[entity.EntityType] <= shown) {
			termPrintf("    %s → %s  %s\n", entity.OldID, entity.NewID, label(entity.NewID))
		}
	}
	if more := totals[glxlib.EntityTypePersons] - shown; more > 0 && !all {
		termPrintf("    and %d more persons (--preview lists all)\n", more)
	}
	for _, kind := range glxlib.AllEntityTypes {
		if kind != glxlib.EntityTypePersons && totals[kind] > 0 {
			termPrintf("    %d %s\n", totals[kind], kind)
		}
	}
	termPrintln("  If these are two copies of one archive, merge with --same-ids instead.")
	termPrintln("  Merging this source again would add these records again.")
}

// printPossibleDuplicateLinks names the people the merge links for review.
func printPossibleDuplicateLinks(links []glxlib.PossibleDuplicateLink, merged *glxlib.GLXFile) {
	if len(links) == 0 {
		return
	}
	label := newPersonLabeler(merged)
	termPrintf("\n  Possibly the same person (%d — linked with possibly_same_person for review):\n", len(links))
	for _, link := range links {
		termPrintf("    %s and %s  %s  (score: %.2f)\n", link.DestPerson, link.SourcePerson, label(link.SourcePerson), link.Score)
	}
}

func printMergeReport(result *mergeResult) {
	if result.TotalNew() > 0 {
		termPrintln("  New entities:")
		printEntityCount("persons", result.NewPersons)
		printEntityCount("events", result.NewEvents)
		printEntityCount("relationships", result.NewRelationships)
		printEntityCount("places", result.NewPlaces)
		printEntityCount("sources", result.NewSources)
		printEntityCount("citations", result.NewCitations)
		printEntityCount("repositories", result.NewRepositories)
		printEntityCount("assertions", result.NewAssertions)
		printEntityCount("research logs", result.NewResearchLogs)
		printEntityCount("studies", result.NewStudies)
		printEntityCount("media", result.NewMedia)
	} else {
		termPrintln("  No new entities to merge.")
	}

	if len(result.Conflicts) > 0 {
		termPrintf("\n  Conflicts (%d — skipped, destination kept):\n", len(result.Conflicts))
		for _, d := range result.Conflicts {
			termPrintf("    %s\n", d)
		}
	}

	if result.IdenticalEntities > 0 {
		termPrintf("\n  %d identical entities skipped\n", result.IdenticalEntities)
	}

	if result.IdenticalVocabulary > 0 {
		termPrintf("\n  %d identical vocabulary/property entries skipped\n", result.IdenticalVocabulary)
	}
}

func printEntityCount(name string, count int) {
	if count > 0 {
		termPrintf("    %d %s\n", count, name)
	}
}

// printMediaCopyReport reports the media-binary copy outcome of a non-preview
// merge. Silent when no source binaries were planned (single-file source or
// archive with no media/files/).
func printMediaCopyReport(result *mergeResult) {
	if result.MediaFilesPlanned == 0 {
		return
	}
	termPrintf("  Media files: %d copied", result.MediaFilesCopied)
	if result.MediaFilesRenamed > 0 {
		termPrintf(", %d renamed to avoid name collisions", result.MediaFilesRenamed)
	}
	if result.MediaFilesSkipped > 0 {
		termPrintf(", %d skipped (entity conflict)", result.MediaFilesSkipped)
	}
	termPrintln("")
}

// printCrossArchiveDuplicates renders potential duplicates found between two archives.
// origDestPersonIDs is the set of person IDs that originated in dest (captured
// before merge mutated it) so each label can be resolved against the person's
// origin archive.
func printCrossArchiveDuplicates(result *glxlib.DuplicateResult, dest, src *glxlib.GLXFile, origDestPersonIDs map[string]struct{}) {
	if len(result.Pairs) == 0 {
		termPrintf("\n  No potential cross-archive duplicates found (threshold: %.2f)\n", result.Threshold)

		return
	}

	termPrintf("\n  Potential cross-archive duplicates (%d, threshold: %.2f):\n", len(result.Pairs), result.Threshold)
	label := crossArchivePersonLabeler(dest, src, origDestPersonIDs)
	for _, pair := range result.Pairs {
		nameA, nameB := label(pair.PersonA), label(pair.PersonB)
		termPrintf("    %s ↔ %s  (score: %.2f)\n", nameA, nameB, pair.Score)
		for _, sig := range pair.Signals {
			if sig.Score > 0 {
				termPrintf("      %s: %.2f (%s)\n", sig.Name, sig.Score, sig.Detail)
			}
		}
	}
}

// crossArchivePersonLabeler returns a function that labels a person from their
// origin archive. origDestPersonIDs must be the pre-merge set of dest IDs;
// post-merge dest would contain src persons too, collapsing the distinction.
func crossArchivePersonLabeler(dest, src *glxlib.GLXFile, origDestPersonIDs map[string]struct{}) func(personID string) string {
	inDest, inSrc := newPersonLabeler(dest), newPersonLabeler(src)

	return func(personID string) string {
		if _, ok := origDestPersonIDs[personID]; ok {
			return inDest(personID)
		}

		return inSrc(personID)
	}
}

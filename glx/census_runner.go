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
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"

	glxlib "github.com/genealogix/glx/go-glx"
)

// censusAdd reads a census template, loads the archive, generates entities,
// and writes the new entity files to the archive directory.
func censusAdd(templatePath, archivePath string, dryRun, verbose bool) error {
	// Read and parse template
	template, err := readCensusTemplate(templatePath)
	if err != nil {
		return fmt.Errorf("failed to read template: %w", err)
	}

	// Load existing archive
	archive, err := loadArchiveForCensus(archivePath)
	if err != nil {
		return fmt.Errorf("failed to load archive: %w", err)
	}

	// Generate entities
	result, err := glxlib.BuildCensusEntities(template, archive)
	if err != nil {
		return fmt.Errorf("failed to generate census entities: %w", err)
	}

	// Validate cross-references before writing
	if err := validateCensusRefs(result, archive); err != nil {
		return fmt.Errorf("generated entities have invalid references: %w", err)
	}

	if verbose || dryRun {
		printCensusSummary(result)
	}

	if dryRun {
		termPrintln("\n(dry run — no files written)")

		return nil
	}

	// Serialize and write new entities
	count, err := writeCensusEntities(archivePath, result)
	if err != nil {
		return fmt.Errorf("failed to write entities: %w", err)
	}

	termPrintf("Wrote %d entity files to %s\n", count, archivePath)

	return nil
}

// readCensusTemplate reads and parses a census template YAML file.
func readCensusTemplate(path string) (*glxlib.CensusTemplate, error) {
	path = filepath.Clean(path)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %s: %w", path, err)
	}

	var tpl glxlib.CensusTemplate
	if err := yaml.Unmarshal(data, &tpl); err != nil {
		return nil, fmt.Errorf("failed to parse YAML: %w", err)
	}

	return &tpl, nil
}

// loadArchiveForCensus loads an archive from a directory path.
// Census import writes multi-file output, so single-file archives are not supported.
func loadArchiveForCensus(path string) (*glxlib.GLXFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot access path: %w", err)
	}

	// The single-file refusal comes first so `--archive archive.glx` gets the
	// glx split guidance too, not only the bare "not a directory" error.
	if err := refuseSingleFileArchive("census add", path); err != nil {
		return nil, err
	}

	if !info.IsDir() {
		return nil, fmt.Errorf("census requires an archive directory, but %s is not a directory", path)
	}

	archive, duplicates, loadErr := LoadArchiveWithOptions(path, false)
	if loadErr != nil {
		return nil, fmt.Errorf("failed to load archive: %w", loadErr)
	}
	for _, d := range duplicates {
		termErrorf("Warning: %s\n", d)
	}

	return archive, nil
}

// writeCensusEntities serializes the generated entities and writes them to
// the archive directory. Returns the number of entity files written (count
// reported in the success message).
//
// SerializeMultiFileToMap (called by writePartialArchive) derives filenames
// deterministically from entity IDs and rejects case-insensitive filename
// collisions with ErrCaseInsensitiveCollision. Cross-reference validity is
// checked separately by validateCensusRefs before this function runs.
func writeCensusEntities(archivePath string, result *glxlib.CensusResult) (int, error) {
	partial := &glxlib.GLXFile{
		Persons:    result.Persons,
		Events:     result.Event,
		Places:     result.Place,
		Sources:    result.Source,
		Citations:  result.Citation,
		Assertions: result.Assertions,
	}

	return writePartialArchive(archivePath, partial)
}

// validateCensusRefs checks that generated entity cross-references point to
// either newly created entities or entities in the existing archive.
func validateCensusRefs(result *glxlib.CensusResult, existing *glxlib.GLXFile) error {
	// Citation -> Source references
	for id, cit := range result.Citation {
		if _, ok := result.Source[cit.SourceID]; !ok {
			if existing.Sources == nil || existing.Sources[cit.SourceID] == nil {
				return fmt.Errorf("citation %s references unknown source %s", id, cit.SourceID)
			}
		}
	}

	// Event -> Place references
	for id, evt := range result.Event {
		if evt.PlaceID != "" {
			if _, ok := result.Place[evt.PlaceID]; !ok {
				if existing.Places == nil || existing.Places[evt.PlaceID] == nil {
					return fmt.Errorf("event %s references unknown place %s", id, evt.PlaceID)
				}
			}
		}
		// Event participant -> Person references
		for _, p := range evt.Participants {
			if p.Person == "" {
				continue
			}
			if _, ok := result.Persons[p.Person]; !ok {
				if existing.Persons == nil || existing.Persons[p.Person] == nil {
					return fmt.Errorf("event %s participant references unknown person %s", id, p.Person)
				}
			}
		}
		// Event neighbor -> Person references (#180)
		for _, n := range evt.Neighbors {
			if n.Person == "" {
				continue
			}
			if _, ok := result.Persons[n.Person]; !ok {
				if existing.Persons == nil || existing.Persons[n.Person] == nil {
					return fmt.Errorf("%w: event %s neighbor %s", ErrCensusNeighborUnknownPerson, id, n.Person)
				}
			}
		}
	}

	// Assertion -> Person, Citation, and Place references
	for id, a := range result.Assertions {
		if a.Subject.Person != "" {
			if _, ok := result.Persons[a.Subject.Person]; !ok {
				if existing.Persons == nil || existing.Persons[a.Subject.Person] == nil {
					return fmt.Errorf("assertion %s references unknown person %s", id, a.Subject.Person)
				}
			}
		}
		// Assertion -> Citation references
		for _, citID := range a.Citations {
			if _, ok := result.Citation[citID]; !ok {
				if existing.Citations == nil || existing.Citations[citID] == nil {
					return fmt.Errorf("assertion %s references unknown citation %s", id, citID)
				}
			}
		}
		// Assertion -> Place references (place, residence values are place IDs)
		if a.Property == "place" || a.Property == glxlib.PersonPropertyResidence {
			placeID := a.Value
			if _, ok := result.Place[placeID]; !ok {
				if existing.Places == nil || existing.Places[placeID] == nil {
					return fmt.Errorf("assertion %s references unknown place %s", id, placeID)
				}
			}
		}
	}

	// Check for ID collisions with existing archive entities.
	// Any existing key is treated as a collision, consistent with the
	// unique*ID functions in the library that use the same semantics.
	for id := range result.Persons {
		if existing.Persons != nil {
			if _, ok := existing.Persons[id]; ok {
				return fmt.Errorf("generated person ID %s collides with existing archive entity", id)
			}
		}
	}
	for id := range result.Event {
		if existing.Events != nil {
			if _, ok := existing.Events[id]; ok {
				return fmt.Errorf("generated event ID %s collides with existing archive entity", id)
			}
		}
	}
	for id := range result.Place {
		if existing.Places != nil {
			if _, ok := existing.Places[id]; ok {
				return fmt.Errorf("generated place ID %s collides with existing archive entity", id)
			}
		}
	}
	for id := range result.Source {
		if existing.Sources != nil {
			if _, ok := existing.Sources[id]; ok {
				return fmt.Errorf("generated source ID %s collides with existing archive entity", id)
			}
		}
	}
	for id := range result.Citation {
		if existing.Citations != nil {
			if _, ok := existing.Citations[id]; ok {
				return fmt.Errorf("generated citation ID %s collides with existing archive entity", id)
			}
		}
	}
	for id := range result.Assertions {
		if existing.Assertions != nil {
			if _, ok := existing.Assertions[id]; ok {
				return fmt.Errorf("generated assertion ID %s collides with existing archive entity", id)
			}
		}
	}

	return nil
}

// printCensusSummary prints a summary of what was generated.
func printCensusSummary(result *glxlib.CensusResult) {
	termPrintln("Census Import Summary")
	termPrintln("=====================")
	termPrintf("  Event:      %s\n", result.EventID)
	termPrintf("  Source:     %s\n", result.SourceID)
	termPrintf("  Citation:   %s\n", result.CitationID)
	termPrintf("  Place:      %s\n", result.PlaceID)

	if len(result.NewPersonIDs) > 0 {
		termPrintf("\n  New persons (%d):\n", len(result.NewPersonIDs))
		for _, id := range result.NewPersonIDs {
			termPrintf("    + %s  %s\n", id, glxlib.PersonDisplayName(result.Persons[id]))
		}
	}

	if len(result.MatchedIDs) > 0 {
		termPrintf("\n  Matched existing persons (%d):\n", len(result.MatchedIDs))
		for _, id := range result.MatchedIDs {
			termPrintf("    = %s\n", id)
		}
	}

	termPrintf("\n  New places:     %d\n", len(result.Place))
	termPrintf("  New sources:    %d\n", len(result.Source))
	termPrintf("  Assertions:     %d\n", len(result.Assertions))
}

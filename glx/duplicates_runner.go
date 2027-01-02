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
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

// errPersonNotInArchive reports a person filter that names no person.
var errPersonNotInArchive = errors.New("not found in archive")

// findDuplicates loads an archive and scans for potential duplicate persons.
func findDuplicates(archivePath string, threshold float64, personFilter string, jsonOutput, includeResolved bool) error {
	if threshold < 0.0 || threshold > 1.0 {
		return fmt.Errorf("--threshold must be between 0.0 and 1.0, got %.2f", threshold)
	}

	archive, err := loadArchiveForRead(SystemIOStreams(), archivePath)
	if err != nil {
		return err
	}

	if personFilter != "" {
		if _, ok := archive.Persons[personFilter]; !ok {
			return fmt.Errorf("person %q %w%s", personFilter, errPersonNotInArchive, archivePathHint("duplicates", personFilter))
		}
	}

	opts := glxlib.DuplicateOptions{
		Threshold:    threshold,
		PersonFilter: personFilter,
	}

	result, err2 := glxlib.FindDuplicates(archive, opts)
	if err2 != nil {
		return err2
	}

	if jsonOutput {
		return printDuplicatesJSON(result)
	}

	printDuplicatesText(result, archive, includeResolved)

	return nil
}

// printDuplicatesText prints duplicate pairs in a human-readable format. Pairs
// the archive has concluded are two people are only counted, unless
// includeResolved asks for them.
func printDuplicatesText(result *glxlib.DuplicateResult, archive *glxlib.GLXFile, includeResolved bool) {
	label := newPersonLabeler(archive)
	if len(result.Pairs) == 0 {
		termPrintf("No potential duplicates found (threshold: %.2f).\n", result.Threshold)
	} else {
		termPrintf("Potential duplicates (threshold: %.2f):\n", result.Threshold)
		for i := range result.Pairs {
			printDuplicatePair(&result.Pairs[i], label)
		}
		termPrintf("\nFound %d potential duplicate pair(s).\n", len(result.Pairs))
	}

	if len(result.Resolved) == 0 {
		return
	}
	if !includeResolved {
		termPrintf("%d more pair(s) already concluded to be different people (--include-resolved lists them).\n", len(result.Resolved))

		return
	}
	termPrintln("\nAlready concluded to be different people:")
	for i := range result.Resolved {
		printDuplicatePair(&result.Resolved[i], label)
	}
}

// printDuplicatePair prints one pair: the two people, what the archive has
// concluded about them, and the signals behind the score.
func printDuplicatePair(pair *glxlib.DuplicatePair, label func(string) string) {
	termPrintln()
	termPrintf("  %-38s  %s\n", pair.PersonA, label(pair.PersonA))
	termPrintf("  %-38s  %s\n", pair.PersonB, label(pair.PersonB))
	termPrintf("  Score: %.2f\n", pair.Score)
	if note := duplicateIdentityNote(pair); note != "" {
		termPrintf("  %s\n", note)
	}
	for _, sig := range pair.Signals {
		termPrintf("    %-26s  %.2f  (%s)\n", sig.Name+":", sig.Score, sig.Detail)
	}
}

// duplicateIdentityNote says what the pair's possibly_same_person
// relationships have concluded, or "" when it has none.
func duplicateIdentityNote(pair *glxlib.DuplicatePair) string {
	ids := strings.Join(pair.Relationships, ", ")
	switch pair.Identity {
	case glxlib.DuplicateIdentityOpen:
		return fmt.Sprintf("Already under review (%s)", ids)
	case glxlib.DuplicateIdentitySame:
		return fmt.Sprintf("Proven to be the same person (%s): merge them with glx merge-persons", ids)
	case glxlib.DuplicateIdentityDistinct:
		return fmt.Sprintf("Concluded to be different people (%s)", ids)
	default:
		return ""
	}
}

// newPersonLabeler returns a function that names a person with their life
// dates, "Name (1850 – 1920)" or "Name (bapt. 1656)". It indexes the archive
// once, so use one labeler for a whole listing.
func newPersonLabeler(archive *glxlib.GLXFile) func(personID string) string {
	evidence := glxlib.NewEventEvidenceIndex(archive)

	return func(personID string) string {
		person := archive.Persons[personID]
		if person == nil {
			return personID
		}
		name := glxlib.PersonDisplayName(person)
		if name == "" {
			return personID
		}
		if dates := glxlib.LifeDates(evidence.Birth(personID), evidence.Death(personID)); dates != "" {
			return fmt.Sprintf("%s (%s)", name, dates)
		}

		return name
	}
}

// printDuplicatesJSON outputs the result as JSON.
func printDuplicatesJSON(result *glxlib.DuplicateResult) error {
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}
	machinePrintln(string(data))

	return nil
}

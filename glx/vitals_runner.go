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
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

// vitalRecord holds one row in the vitals output.
type vitalRecord struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// showVitals loads an archive and displays vitals for a person.
func showVitals(archivePath, personQuery string, jsonOutput ...bool) error {
	archive, err := loadArchiveForRead(SystemIOStreams(), archivePath)
	if err != nil {
		return err
	}
	// A proven sex assertion fills a person record that lacks one (#1511).
	archive = glxlib.WithConcludedPersonProperties(archive)
	if explorationJSONEnabled(jsonOutput) {
		return printExplorationJSON(buildVitalsJSON(archive, personQuery))
	}

	personID, person, err := findPerson(archive, personQuery)
	if err != nil {
		return err
	}

	vitals := collectVitals(personID, person, archive)
	printVitals(personID, vitals)

	return nil
}

// findPerson looks up a person by exact ID or by name substring match.
// Returns the person ID, the Person, or an error.
func findPerson(archive *glxlib.GLXFile, query string) (string, *glxlib.Person, error) {
	// Try exact ID match first
	if person, ok := archive.Persons[query]; ok {
		if person == nil {
			return "", nil, fmt.Errorf("person %q exists in archive but has no data", query)
		}

		return query, person, nil
	}

	// Fall back to name search (case-insensitive substring)
	lowerQuery := strings.ToLower(query)
	var matches []string

	ids := sortedKeys(archive.Persons)
	for _, id := range ids {
		person := archive.Persons[id]
		if person == nil {
			continue
		}
		name := extractPersonName(person)
		if strings.Contains(strings.ToLower(name), lowerQuery) {
			matches = append(matches, id)
		}
	}

	switch len(matches) {
	case 0:
		return "", nil, fmt.Errorf("no person found matching %q", query)
	case 1:
		return matches[0], archive.Persons[matches[0]], nil
	default:
		var lines []string
		for _, id := range matches {
			name := extractPersonName(archive.Persons[id])
			lines = append(lines, fmt.Sprintf("  %s  %s", id, name))
		}

		return "", nil, fmt.Errorf("multiple persons match %q:\n%s\nUse an exact person ID to disambiguate", query, strings.Join(lines, "\n"))
	}
}

// collectVitals gathers vital records from person properties and events.
func collectVitals(personID string, person *glxlib.Person, archive *glxlib.GLXFile) []vitalRecord {
	var vitals []vitalRecord

	evidence := glxlib.NewEventEvidenceIndex(archive)

	// Name
	name := extractPersonName(person)
	vitals = append(vitals,
		vitalRecord{"Name", name},
		vitalRecord{"Sex", displayOrDash(personSex(person))},
	)

	// Gender identity — shown only when it adds information beyond the Sex
	// row. For pre-split archives carrying `gender: "male"`, the Sex row
	// already surfaces that value via legacy fallback, so the Gender row
	// is suppressed to avoid printing the same value twice.
	if identity := displayableGenderIdentity(person); identity != "" {
		vitals = append(vitals, vitalRecord{"Gender", identity})
	}

	// Birth — from events
	birth := lifeEventText(evidence.Find(personID, "birth"), archive)
	vitals = append(vitals, vitalRecord{"Birth", displayOrDash(birth)})

	// Christening/Baptism — from events
	christening := lifeEventText(evidence.Find(personID, "christening"), archive)
	if christening == "" {
		christening = lifeEventText(evidence.Find(personID, "baptism"), archive)
	}
	vitals = append(vitals, vitalRecord{"Christening", displayOrDash(christening)})

	// Death — from events
	death := lifeEventText(evidence.Find(personID, "death"), archive)
	vitals = append(vitals, vitalRecord{"Death", displayOrDash(death)})

	// Burial — check person properties first, then events
	burial := formatPropertyPlace(person.Properties, "buried_at", archive)
	if burial == "" {
		burial = lifeEventText(evidence.Find(personID, "burial"), archive)
	}
	if burial == "" {
		burial = lifeEventText(evidence.Find(personID, "cremation"), archive)
	}
	vitals = append(vitals, vitalRecord{"Burial", displayOrDash(burial)})
	fillDerivedVitals(vitals, personID, archive)

	return vitals
}

// printVitals prints the vitals in a formatted table.
func printVitals(personID string, vitals []vitalRecord) {
	// Find longest label for alignment
	maxLabel := 0
	for _, v := range vitals {
		if len(v.Label) > maxLabel {
			maxLabel = len(v.Label)
		}
	}

	termPrintf("\nVitals for %s:\n\n", personID)
	for _, v := range vitals {
		termPrintf("  %-*s  %s\n", maxLabel, v.Label, v.Value)
	}
	termPrintln()
}

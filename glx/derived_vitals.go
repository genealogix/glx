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

// derivedVitalText renders a birth or death worked out from a recorded age,
// marked as derived so it is never read as recorded (#1589):
// "on or before July 14, 1774 (derived: aged 80y 5m 14d at burial on
// 1774-07-17, counted from baptism)".
func derivedVitalText(d *glxlib.DerivedVital) string {
	return describeDerivedDate(d) + " (derived: " + d.Basis + ")"
}

// describeDerivedDate renders a derived date readably: a day, "between X and
// Y", or "on or before X".
func describeDerivedDate(d *glxlib.DerivedVital) string {
	if d.OnOrBefore {
		return "on or before " + formatReadableDate(d.Date)
	}
	if body, ok := strings.CutPrefix(d.Date, "BET "); ok {
		if first, last, ok := strings.Cut(body, " AND "); ok {
			return "between " + formatReadableDate(first) + " and " + formatReadableDate(last)
		}
	}

	return formatReadableDate(d.Date)
}

// fillDerivedVitals puts a derived birth or death into an empty Birth or
// Death row.
func fillDerivedVitals(vitals []vitalRecord, personID string, archive *glxlib.GLXFile) {
	birth, death := glxlib.DerivedVitals(archive, personID)
	for i := range vitals {
		switch {
		case vitals[i].Label == "Birth" && vitals[i].Value == "—" && birth != nil:
			vitals[i].Value = derivedVitalText(birth)
		case vitals[i].Label == "Death" && vitals[i].Value == "—" && death != nil:
			vitals[i].Value = derivedVitalText(death)
		}
	}
}

// checkAgeAtEvent reports a recorded age that cannot be squared with the
// person's birth or baptism, allowing for the age's own precision (#1589).
func checkAgeAtEvent(archive *glxlib.GLXFile) []AnalysisIssue {
	var issues []AnalysisIssue
	vitals := glxlib.NewPersonVitalsIndex(archive)
	for _, id := range sortedPersonIDs(archive.Persons) {
		for _, c := range vitals.AgeAtEventConflicts(id) {
			issues = append(issues, AnalysisIssue{
				Category: analysisConsistencyCategory, Severity: severityHigh, Person: id, Property: glxlib.ParticipantPropertyAgeAtEvent,
				Message: fmt.Sprintf("%s — age %s at %s [%s] (%s) implies birth %s, but %s is %s",
					personName(archive, id), c.Age, c.EventType, c.EventID, displayDate(c.EventDate),
					describeDerivedDate(&glxlib.DerivedVital{Date: c.ImpliedBirth}), c.Against, displayDate(c.AgainstDate)),
			})
		}
	}

	return issues
}

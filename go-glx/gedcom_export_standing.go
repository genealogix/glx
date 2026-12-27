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

package glx

import (
	"maps"
	"slices"
	"strings"
)

// GEDCOM has no assertion status, so a source, participant or parent the
// archive holds only as a hypothesis, or has rejected, would be exported
// looking like settled fact (#1501, #1576). The functions here say so in NOTEs.

const standingStatusProbable = "probable"

// assertionIsUnsettled reports whether an assertion claims less than a
// conclusion: it is hypothetical (AssertionIsHypothetical) or only probable.
func assertionIsUnsettled(a *Assertion) bool {
	return AssertionIsHypothetical(a) ||
		(a != nil && strings.EqualFold(strings.TrimSpace(a.Status), standingStatusProbable))
}

// assertionStandingLabel names an assertion's standing for a NOTE, such as
// "Speculative (confidence: medium)" or, with no status, "Confidence: low".
func assertionStandingLabel(a *Assertion) string {
	status, confidence := strings.TrimSpace(a.Status), strings.TrimSpace(a.Confidence)
	if status == "" {
		return "Confidence: " + confidence
	}
	label := strings.ToUpper(status[:1]) + status[1:]
	if confidence != "" {
		label += " (confidence: " + confidence + ")"
	}

	return label
}

// withAssertionNotes appends the assertion's own notes, which hold the
// researcher's argument, to a NOTE's text.
func withAssertionNotes(text string, a *Assertion) string {
	if a.Notes.IsEmpty() {
		return text
	}

	return text + ". " + strings.Join(a.Notes, "\n")
}

// rivalClaimNote returns the NOTE for a SOUR whose assertion is disproven or
// hypothetical, naming the value it gives, or nil when the source supports the
// exported value.
func rivalClaimNote(a *Assertion) *GEDCOMRecord {
	if !AssertionIsDisproven(a) && !AssertionIsHypothetical(a) {
		return nil
	}
	text := assertionStandingLabel(a)
	if a.Property != "" {
		text += ": gives " + a.Property + " " + a.Value
	}

	return &GEDCOMRecord{Tag: GedcomTagNote, Value: withAssertionNotes(text, a)}
}

// unsettledAssertions returns the assertions a NOTE should report: those not
// settled, unless a proven one settles the matter for all of them.
func unsettledAssertions(assertions []*Assertion) []*Assertion {
	var unsettled []*Assertion
	for _, a := range assertions {
		if a != nil && strings.EqualFold(strings.TrimSpace(a.Status), standingStatusProven) {
			return nil
		}
		if assertionIsUnsettled(a) {
			unsettled = append(unsettled, a)
		}
	}

	return unsettled
}

// eventParticipationNotes returns a NOTE for each participant of the event
// whose place in it is not settled, such as a child identified by inference in
// a burial entry that names only the father.
func eventParticipationNotes(eventID string, expCtx *ExportContext) []*GEDCOMRecord {
	if expCtx.eventParticipations == nil {
		expCtx.eventParticipations = make(map[string]map[string][]*Assertion)
		for _, id := range sortedKeys(expCtx.GLX.Assertions) {
			a := expCtx.GLX.Assertions[id]
			if a == nil || a.Subject.Event == "" || a.Participant == nil || a.Participant.Person == "" {
				continue
			}
			byPerson := expCtx.eventParticipations[a.Subject.Event]
			if byPerson == nil {
				byPerson = make(map[string][]*Assertion)
				expCtx.eventParticipations[a.Subject.Event] = byPerson
			}
			byPerson[a.Participant.Person] = append(byPerson[a.Participant.Person], a)
		}
	}

	var notes []*GEDCOMRecord
	byPerson := expCtx.eventParticipations[eventID]
	for _, personID := range slices.Sorted(maps.Keys(byPerson)) {
		for _, a := range unsettledAssertions(byPerson[personID]) {
			text := assertionStandingLabel(a) + ": " + PersonDisplayName(expCtx.GLX.Persons[personID]) + " in this event"
			if a.Participant.Role != "" {
				text += " as " + a.Participant.Role
			}
			notes = append(notes, &GEDCOMRecord{Tag: GedcomTagNote, Value: withAssertionNotes(text, a)})
		}
	}

	return notes
}

// parentageStandingRecords returns the FAMC subrecords that say a child's link
// to a family's parents is not settled: STAT challenged when it is disputed,
// and a NOTE per assertion with its status, argument and citations. FAMC takes
// PEDI, STAT and NOTE but no SOUR in both GEDCOM 5.5.1 (CHILD_TO_FAMILY_LINK)
// and 7.0, so the citations are named in the text.
func parentageStandingRecords(childID string, family *ExportFamily, relIDs []string, expCtx *ExportContext) []*GEDCOMRecord {
	var notes []*GEDCOMRecord
	disputed := false
	for _, relID := range relIDs {
		parentIDs, childIDs := extractParentChildIDs(expCtx.GLX.Relationships[relID])
		if !slices.Contains(childIDs, childID) {
			continue
		}
		// Weigh each parent alone: proof of one says nothing about the other.
		var unsettled []*Assertion
		openParents := make(map[*Assertion][]string)
		for _, parentID := range parentIDs {
			if parentID != family.HusbandID && parentID != family.WifeID {
				continue
			}
			if expCtx.standings.Link(relID, parentID, childID) == RelationshipStandingDisproven {
				continue
			}
			for _, a := range unsettledAssertions(expCtx.standings.LinkAssertions(relID, parentID, childID)) {
				if len(openParents[a]) == 0 {
					unsettled = append(unsettled, a)
				}
				openParents[a] = append(openParents[a], PersonDisplayName(expCtx.GLX.Persons[parentID]))
			}
		}
		for _, a := range unsettled {
			disputed = disputed || strings.EqualFold(strings.TrimSpace(a.Status), standingStatusDisputed)
			subject := strings.Join(openParents[a], " and ")
			text := withAssertionNotes(assertionStandingLabel(a)+": child of "+subject, a)
			if cited := assertionCitedTitles(a, expCtx); len(cited) > 0 {
				text += "\nCited: " + strings.Join(cited, "; ")
			}
			notes = append(notes, &GEDCOMRecord{Tag: GedcomTagNote, Value: text})
		}
	}
	if !disputed {
		return notes
	}
	status := "challenged"
	if expCtx.Version == GEDCOM70 {
		status = strings.ToUpper(status)
	}

	return append([]*GEDCOMRecord{{Tag: GedcomTagStat, Value: status}}, notes...)
}

// assertionCitedTitles names an assertion's sources and citations as
// "<source title>, <locator>".
func assertionCitedTitles(a *Assertion, expCtx *ExportContext) []string {
	var titles []string
	add := func(sourceID, locator string) {
		source := expCtx.GLX.Sources[sourceID]
		if source == nil || source.Title == "" {
			return
		}
		title := source.Title
		if locator != "" {
			title += ", " + locator
		}
		if !slices.Contains(titles, title) {
			titles = append(titles, title)
		}
	}
	for _, sourceID := range a.Sources {
		add(sourceID, "")
	}
	locatorKey := citationPropertyKey(citationPropertyKeysByTag(expCtx.GLX), GedcomTagPage, "locator")
	for _, citationID := range a.Citations {
		if citation := expCtx.GLX.Citations[citationID]; citation != nil {
			locator, _ := getStringProperty(citation.Properties, locatorKey)
			add(citation.SourceID, locator)
		}
	}

	return titles
}

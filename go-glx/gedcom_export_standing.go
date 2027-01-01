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
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// GEDCOM has no assertion status, so a source, participant or parent the
// archive holds only as a hypothesis, or has rejected, would be exported
// looking like settled fact (#1501, #1576). The functions here say so in NOTEs.

const standingStatusProbable = "probable"

// assertionIsProven reports whether the assertion's status is `proven`.
func assertionIsProven(a *Assertion) bool {
	return a != nil && strings.EqualFold(strings.TrimSpace(a.Status), standingStatusProven)
}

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
		return standingConfidence + confidence
	}
	first, size := utf8.DecodeRuneInString(status)
	label := string(unicode.ToUpper(first)) + status[size:]
	if confidence != "" {
		label += standingConfidenceIn + confidence + ")"
	}

	return label
}

// withAssertionNotes appends the assertion's own notes, which hold the
// researcher's argument, to a NOTE's text. Blank notes say nothing and add
// nothing.
func withAssertionNotes(text string, a *Assertion) string {
	if !assertionHasNotes(a) {
		return text
	}

	return text + assertionNotesSep + strings.Join(a.Notes, "\n")
}

// assertionHasNotes reports whether any of the assertion's notes has text.
func assertionHasNotes(a *Assertion) bool {
	return strings.TrimSpace(strings.Join(a.Notes, "")) != ""
}

// assertionIsRivalClaim reports whether an assertion is disproven or
// hypothetical, so its sources do not support the exported value.
func assertionIsRivalClaim(a *Assertion) bool {
	return AssertionIsDisproven(a) || AssertionIsHypothetical(a)
}

// assertionIsExistential reports whether an assertion attests its subject alone,
// naming no property or participant.
func assertionIsExistential(a *Assertion) bool {
	return a != nil && a.Property == "" && a.Participant == nil
}

// assertionNeedsNote reports whether a bare SOUR would misstate or lose what the
// assertion says: it is a rival claim, or an existential assertion whose date or
// notes have no other place in the export.
func assertionNeedsNote(a *Assertion) bool {
	return assertionIsRivalClaim(a) ||
		(assertionIsExistential(a) && (a.Date != "" || assertionHasNotes(a)))
}

// evidenceKey identifies a source or citation; the two may share an ID.
type evidenceKey struct {
	entityType EntityType
	id         string
}

// notedEvidenceIDs returns the keys of the sources and citations carried by the
// assertions, grouped by property, that are exported with a NOTE.
func notedEvidenceIDs(byProperty map[string][]*Assertion) map[evidenceKey]bool {
	ids := make(map[evidenceKey]bool)
	for _, assertions := range byProperty {
		for _, a := range assertions {
			if !assertionNeedsNote(a) {
				continue
			}
			for _, id := range a.Sources {
				ids[evidenceKey{EntityTypeSources, id}] = true
			}
			for _, id := range a.Citations {
				ids[evidenceKey{EntityTypeCitations, id}] = true
			}
		}
	}

	return ids
}

// assertedValueText returns an assertion's value as a GEDCOM reader can
// understand it: the name of the place or person a reference value points to,
// or the value itself when it is not a reference or has no name.
func assertedValueText(a *Assertion, expCtx *ExportContext) string {
	def := ConflictProperty(expCtx.GLX, a.Subject, a.Property)
	if def == nil {
		return a.Value
	}
	text := ""
	switch def.ReferenceType {
	case EntityTypePlaces.String():
		text = placeStringAt(a.Value, comparisonFact(a, expCtx.GLX).Date, expCtx)
	case EntityTypePersons.String():
		text = PersonDisplayName(expCtx.GLX.Persons[a.Value])
	}
	if text == "" {
		return a.Value
	}

	return text
}

// The fixed wording of an existential assertion's NOTE. Export writes it and
// parseExistentialNote reads it back, so the two cannot drift apart.
const (
	existentialClaim     = "existence of this person"
	existentialSupports  = "Supports "
	existentialDate      = ", date "
	standingConfidence   = "Confidence: "
	standingConfidenceIn = " (confidence: "
	assertionNotesSep    = ". "
)

// parseExistentialNote reads a NOTE that assertionNote wrote for an existential
// assertion and returns an assertion with its status, confidence, date and
// notes. It reports false for any other text. A supported assertion's status is
// not in the NOTE, so it comes back with none.
func parseExistentialNote(text string) (*Assertion, bool) {
	label, rest, found := strings.Cut(text, existentialClaim)
	if !found {
		return nil, false
	}
	a := &Assertion{}
	if label != existentialSupports {
		standing, isStanding := strings.CutSuffix(label, ": ")
		if !isStanding {
			return nil, false
		}
		if confidence, only := strings.CutPrefix(standing, standingConfidence); only {
			a.Confidence = confidence
		} else {
			status, confidence, _ := strings.Cut(standing, standingConfidenceIn)
			a.Status = strings.ToLower(status)
			a.Confidence = strings.TrimSuffix(confidence, ")")
		}
	}
	date, notes := splitExistentialClaim(rest)
	a.Date = DateString(date)
	if notes != "" {
		a.Notes = NoteList{notes}
	}
	// Only text that export would write for this assertion is its NOTE; anything
	// else, such as a researcher's own sentence, stays a note on the citation.
	if note := assertionNote(a, nil); note == nil || note.Value != text {
		return nil, false
	}

	return a, true
}

// existentialDateText returns an assertion's date as its NOTE gives it. A date
// that holds the separator itself, as in "c. 1900" or "INT 1900 (ca. 1900)", is
// quoted so that splitExistentialClaim can tell where it ends.
func existentialDateText(date DateString) string {
	text := string(date)
	if strings.Contains(text, assertionNotesSep) || strings.HasPrefix(text, `"`) {
		return strconv.Quote(text)
	}

	return text
}

// splitExistentialClaim separates the date from the notes in the text that
// follows existentialClaim. The date ends at its closing quote when
// existentialDateText quoted it, and at the first separator otherwise.
func splitExistentialClaim(text string) (date, notes string) {
	dated, isDated := strings.CutPrefix(text, existentialDate)
	if !isDated {
		claim, notes, _ := strings.Cut(text, assertionNotesSep)

		return claim, notes
	}
	if quoted, err := strconv.QuotedPrefix(dated); err == nil {
		if date, err = strconv.Unquote(quoted); err == nil {
			return date, strings.TrimPrefix(dated[len(quoted):], assertionNotesSep)
		}
	}
	date, notes, _ = strings.Cut(dated, assertionNotesSep)

	return date, notes
}

// assertionNote returns the NOTE for a SOUR whose assertion is disproven or
// hypothetical, naming the value it gives, or for an existential assertion with
// a date or notes. It is nil when a bare SOUR says all the assertion does.
func assertionNote(a *Assertion, expCtx *ExportContext) *GEDCOMRecord {
	if !assertionNeedsNote(a) {
		return nil
	}
	var claim string
	if assertionIsExistential(a) {
		claim = existentialClaim
		if a.Date != "" {
			claim += existentialDate + existentialDateText(a.Date)
		}
	} else {
		claim = "gives " + a.Property + " " + assertedValueText(a, expCtx)
	}
	text := existentialSupports + claim
	if assertionIsRivalClaim(a) {
		text = assertionStandingLabel(a) + ": " + claim
	}

	return &GEDCOMRecord{Tag: GedcomTagNote, Value: withAssertionNotes(text, a)}
}

// unsettledAssertions returns the assertions a NOTE should report: those not
// settled, unless a proven one settles the matter for all of them.
func unsettledAssertions(assertions []*Assertion) []*Assertion {
	var unsettled []*Assertion
	for _, a := range assertions {
		if assertionIsProven(a) {
			return nil
		}
		if assertionIsUnsettled(a) {
			unsettled = append(unsettled, a)
		}
	}

	return unsettled
}

// participationRoleKey groups participation assertions by role. The roles that
// make a person the event's subject (principal, subject or none) are one role.
func participationRoleKey(a *Assertion) string {
	role := strings.ToLower(strings.TrimSpace(a.Participant.Role))
	if isSubjectRole(role) {
		return ParticipantRolePrincipal
	}

	return role
}

// openParticipations returns the assertions about one person's part in an event
// that a NOTE should report, weighing each role alone: proof that someone was
// the informant does not prove they were the principal. A proven assertion that
// names no role settles them all. A role that every assertion disproves is
// reported too, because the event is still exported with that participant.
func openParticipations(assertions []*Assertion) []*Assertion {
	byRole := make(map[string][]*Assertion)
	for _, a := range assertions {
		if a.Participant.Role == "" && assertionIsProven(a) {
			return nil
		}
		key := participationRoleKey(a)
		byRole[key] = append(byRole[key], a)
	}

	var open []*Assertion
	for _, role := range slices.Sorted(maps.Keys(byRole)) {
		if StandingFromAssertions(byRole[role]) == RelationshipStandingDisproven {
			open = append(open, byRole[role]...)

			continue
		}
		open = append(open, unsettledAssertions(byRole[role])...)
	}

	return open
}

// eventParticipationNotes returns a NOTE for each participant of the event
// whose place in it is disproven or not settled, such as a child identified by
// inference in a burial entry that names only the father.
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
		for _, a := range openParticipations(byPerson[personID]) {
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
	notes := make([]*GEDCOMRecord, 0, len(relIDs))
	disputed := false
	// Several relationships can place the child in this family, so proof of a
	// parent in one settles that parent in all of them.
	linked := make(map[string][]string, len(relIDs))
	settled := make(map[string]bool)
	for _, relID := range relIDs {
		linked[relID] = parentsLinkedInFamily(relID, childID, family, expCtx)
		for _, parentID := range linked[relID] {
			if slices.ContainsFunc(expCtx.standings.LinkAssertions(relID, parentID, childID), assertionIsProven) {
				settled[parentID] = true
			}
		}
	}
	for _, relID := range relIDs {
		// Weigh each parent alone: proof of one says nothing about the other.
		var unsettled []*Assertion
		openParents := make(map[*Assertion][]string)
		for _, parentID := range linked[relID] {
			if settled[parentID] {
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

// parentsLinkedInFamily returns the parents through whom a relationship places
// the child in the family, or nil when it places the child elsewhere: a couple
// who share only one parent with this family are the child's other FAMC. A FAM
// holds two parents, so two matches are enough.
func parentsLinkedInFamily(relID, childID string, family *ExportFamily, expCtx *ExportContext) []string {
	parentIDs, _ := extractParentChildIDs(expCtx.GLX.Relationships[relID])
	linked := 0
	var inFamily []string
	for _, parentID := range parentIDs {
		if expCtx.standings.Link(relID, parentID, childID) == RelationshipStandingDisproven {
			continue
		}
		linked++
		if parentID == family.HusbandID || parentID == family.WifeID {
			inFamily = append(inFamily, parentID)
		}
	}
	if len(inFamily) < min(linked, 2) {
		return nil
	}

	return inFamily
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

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

// childLink is one parent-child relationship as seen from the child. parentsIn
// maps the index of each of the child's families it can belong to, to the
// parents it links there.
type childLink struct {
	relID     string
	notes     []string
	parentsIn map[int][]string
}

// isPlaceable reports whether the link's notes have a certain place: it is in
// some family, and in only one for each of its parents. Two step-parents named
// together are each in their own.
func (l *childLink) isPlaceable() bool {
	seen := make(map[string]bool)
	for _, parentIDs := range l.parentsIn {
		for _, parentID := range parentIDs {
			if seen[parentID] {
				return false
			}
			seen[parentID] = true
		}
	}

	return len(seen) > 0
}

// hasParent reports whether the link is to the given parent.
func (l *childLink) hasParent(parentID string) bool {
	for _, parentIDs := range l.parentsIn {
		if slices.Contains(parentIDs, parentID) {
			return true
		}
	}

	return false
}

// famcNote is a note to write under one FAMC, and the parents whose links to
// the child carry it.
type famcNote struct {
	text    string
	parents map[string]bool
}

// parentNote identifies a note text on the links to one parent.
type parentNote struct {
	parentID string
	text     string
}

// childLinks reads the child's parent-child relationships against its exported
// families.
func childLinks(childID string, families []*ExportFamily, relIDs []string, expCtx *ExportContext) []*childLink {
	links := make([]*childLink, 0, len(relIDs))
	for _, relID := range relIDs {
		link := &childLink{relID: relID, parentsIn: make(map[int][]string)}
		for _, text := range expCtx.GLX.Relationships[relID].Notes {
			if !slices.Contains(link.notes, text) {
				link.notes = append(link.notes, text)
			}
		}
		for i, family := range families {
			if parentIDs := parentsLinkedInFamily(relID, childID, family, expCtx); len(parentIDs) > 0 {
				link.parentsIn[i] = parentIDs
			}
		}
		links = append(links, link)
	}

	return links
}

// addParentageNotes writes the notes of a child's parent-child relationships as
// NOTEs under its FAMC records. families are the child's exported families, in
// the order of its PersonChildFamilies. A relationship does not say which family
// it came from, so its notes are written only where they can be placed, and a
// NOTE that is not about every link in its FAMC names the parent it is about.
// Notes that are left out, or that share a NOTE with another link to the same
// parent, are reported.
func addParentageNotes(childID string, families []*ExportFamily, relIDs []string, expCtx *ExportContext) {
	hasNotes := func(relID string) bool { return !expCtx.GLX.Relationships[relID].Notes.IsEmpty() }
	if !slices.ContainsFunc(relIDs, hasNotes) {
		return
	}
	links := childLinks(childID, families, relIDs, expCtx)
	placed := make([][]*famcNote, len(families))
	var unplaced []*childLink
	for _, link := range links {
		if !link.isPlaceable() {
			unplaced = append(unplaced, link)

			continue
		}
		repeated := false
		for i, parentIDs := range link.parentsIn {
			repeated = placeLinkNotes(&placed[i], link.notes, parentIDs) || repeated
		}
		if repeated {
			expCtx.addExportWarning(EntityTypeRelationships, link.relID,
				"notes not exported separately: another link to the same parent has the same note under this FAMC")
		}
	}
	lost := matchUnplacedNotes(placed, unplaced)
	isStepFamily := make([]bool, len(families))
	for i, family := range families {
		isStepFamily[i] = familyHasStepParent(childID, family, expCtx)
	}
	for _, link := range unplaced {
		if len(lost[link.relID]) == 0 {
			continue
		}
		if i, ok := familyBesideStepFamilies(link, links, isStepFamily); ok {
			texts := slices.DeleteFunc(slices.Clone(link.notes), func(text string) bool { return !lost[link.relID][text] })
			placeLinkNotes(&placed[i], texts, link.parentsIn[i])
		} else {
			expCtx.addExportWarning(EntityTypeRelationships, link.relID,
				"notes not exported: they fit no single FAMC link of the child")
		}
	}

	refs := expCtx.PersonChildFamilies[childID]
	for i, notes := range placed {
		for _, note := range notes {
			refs[i].Standing = append(refs[i].Standing, &GEDCOMRecord{
				Tag: GedcomTagNote, Value: famcNoteText(note, families[i], placed, links, expCtx),
			})
		}
	}
}

// familyBesideStepFamilies returns the one family of a link that the child did
// not join through a step-parent: a birth mother's link is about the birth
// family, though she is in the stepfather's too. It reports false when there is
// no such family or several, or when a parent has another link, which could be
// the one that belongs there.
func familyBesideStepFamilies(link *childLink, links []*childLink, isStepFamily []bool) (int, bool) {
	found := -1
	for i := range link.parentsIn {
		if isStepFamily[i] {
			continue
		}
		if found >= 0 {
			return 0, false
		}
		found = i
	}
	if found < 0 {
		return 0, false
	}
	for _, other := range links {
		if other != link && slices.ContainsFunc(link.parentsIn[found], other.hasParent) {
			return 0, false
		}
	}

	return found, true
}

// placeLinkNotes adds a link's notes to those of the one FAMC it belongs to. It
// reports whether an earlier link to the same parent already had one of them.
func placeLinkNotes(placed *[]*famcNote, texts, parentIDs []string) bool {
	repeated := false
	for _, text := range texts {
		note := findFamcNote(*placed, text)
		if note == nil {
			note = &famcNote{text: text, parents: make(map[string]bool)}
			*placed = append(*placed, note)
		}
		for _, parentID := range parentIDs {
			repeated = repeated || note.parents[parentID]
			note.parents[parentID] = true
		}
	}

	return repeated
}

// matchUnplacedNotes handles the links that could belong to several families,
// such as those of a mother with two husbands. Import puts a FAMC's notes on
// both parents' links, so such a link belongs where the other parent's link has
// placed the same text, provided there are enough links for all those families.
// It returns the notes it could not match, by relationship ID and text.
func matchUnplacedNotes(placed [][]*famcNote, unplaced []*childLink) map[string]map[string]bool {
	lost := make(map[string]map[string]bool)
	lose := func(link *childLink, texts ...string) {
		if lost[link.relID] == nil {
			lost[link.relID] = make(map[string]bool)
		}
		for _, text := range texts {
			lost[link.relID][text] = true
		}
	}
	waiting := make(map[parentNote][]*childLink)
	for _, link := range unplaced {
		if len(link.parentsIn) == 0 {
			lose(link, link.notes...)
		}
		parentIDs := make(map[string]bool)
		for _, inFamily := range link.parentsIn {
			for _, parentID := range inFamily {
				parentIDs[parentID] = true
			}
		}
		for parentID := range parentIDs {
			for _, text := range link.notes {
				key := parentNote{parentID, text}
				waiting[key] = append(waiting[key], link)
			}
		}
	}
	for key, links := range waiting {
		var open []*famcNote
		for i, notes := range placed {
			note := findFamcNote(notes, key.text)
			canHold := func(l *childLink) bool { return slices.Contains(l.parentsIn[i], key.parentID) }
			if note != nil && !note.parents[key.parentID] && slices.ContainsFunc(links, canHold) {
				open = append(open, note)
			}
		}
		matched := len(open)
		if len(links) < matched {
			matched = 0 // nothing says which of the families the links are about
		}
		for _, note := range open[:matched] {
			note.parents[key.parentID] = true
		}
		for _, link := range links[matched:] {
			lose(link, key.text)
		}
	}

	return lost
}

// famcNoteText returns the text of a FAMC NOTE. FAMC covers both parents, and
// export merges a child's one-parent families into the couple's, so a note that
// is not about every link the FAMC stands for says whose link it is about. Each
// parent is worded alone: one may have another link without the note when the
// other parent has only this one.
func famcNoteText(note *famcNote, family *ExportFamily, placed [][]*famcNote, links []*childLink, expCtx *ExportContext) string {
	const onlyLink, oneOfLinks = "the link to ", "one of the links to "
	var subjects []string
	everyLink, previous := true, ""
	for _, parent := range []struct{ id, tag string }{
		{family.HusbandID, GedcomTagHusb}, {family.WifeID, GedcomTagWife},
	} {
		if parent.id == "" {
			continue
		}
		if !note.parents[parent.id] {
			everyLink = false

			continue
		}
		wording := onlyLink
		if parentHasLinkWithoutNote(parent.id, note.text, placed, links) {
			wording, everyLink = oneOfLinks, false
		}
		name := famcParentName(parent.id, parent.tag, expCtx)
		if wording == previous {
			subjects = append(subjects, name) // the first parent's wording covers both
		} else {
			subjects = append(subjects, wording+name)
		}
		previous = wording
	}
	if everyLink {
		return note.text
	}

	return "For " + strings.Join(subjects, " and ") + ": " + note.text
}

// famcParentName returns a parent's name for a FAMC NOTE. A parent without one
// is identified by the tag that points to them in the exported FAM.
func famcParentName(parentID, tag string, expCtx *ExportContext) string {
	if name := PersonDisplayName(expCtx.GLX.Persons[parentID]); name != "" {
		return name
	}

	return "the unnamed parent (" + tag + ")"
}

// parentHasLinkWithoutNote reports whether the child has more links to the
// parent without this note than there are other families to hold them, so that
// one of them may share a FAMC with the note.
func parentHasLinkWithoutNote(parentID, text string, placed [][]*famcNote, links []*childLink) bool {
	without := 0
	for _, link := range links {
		if link.hasParent(parentID) && !slices.Contains(link.notes, text) {
			without++
		}
	}
	otherFamilies := 0
	for i, notes := range placed {
		inFamily := slices.ContainsFunc(links, func(l *childLink) bool { return slices.Contains(l.parentsIn[i], parentID) })
		note := findFamcNote(notes, text)
		if inFamily && (note == nil || !note.parents[parentID]) {
			otherFamilies++
		}
	}

	return without > otherFamilies
}

// findFamcNote returns the note with the given text, or nil.
func findFamcNote(notes []*famcNote, text string) *famcNote {
	for _, note := range notes {
		if note.text == text {
			return note
		}
	}

	return nil
}

// parentsLinkedInFamily returns the parents through whom a relationship places
// the child in the family, or nil when it places the child elsewhere: a couple
// who share only one parent with this family are the child's other FAMC. A FAM
// holds two parents, so two matches are enough. Step-parents named together are
// no couple: each is filed beside the parent they married, so one is enough.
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
	needed := min(linked, 2)
	if expCtx.GLX.Relationships[relID].Type == RelationshipTypeStepParent {
		needed = min(linked, 1)
	}
	if len(inFamily) < needed {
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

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
	"slices"
	"strings"
)

// UncertainMarker is what text output puts beside a fact the archive holds only
// as a hypothesis.
const UncertainMarker = "(?)"

// EventEvidenceIndex reads an archive's events together with the assertions
// about them, so that every command answers three questions the same way:
//
//   - who took part in an event, and how surely (Participants, Participation);
//   - what date an event has (Date);
//   - which event stands for a person's birth or death (Birth, Death).
//
// Build it once per command with NewEventEvidenceIndex; lookups are map reads.
// It reflects the archive as it was when built.
type EventEvidenceIndex struct {
	archive      *GLXFile
	claims       map[string][]*Assertion // event ID -> participant assertions, in assertion-ID order
	dateClaims   map[string]*Assertion   // event ID -> best surviving date assertion
	personEvents map[string][]string     // person ID -> events they are recorded or claimed in, in ID order
	lifeEvents   map[personEventKey][]LifeEvent
}

// EventParticipant is one person's place in an event, with what the archive's
// participant assertions make of it.
//
// A participant no assertion is about is accepted: the archive records them as
// fact. A person whom only an assertion names, and the event's own participant
// list does not, is a possible participant (Listed is false): that is how one
// place with two candidates is recorded (#1468, #1500).
type EventParticipant struct {
	Person string
	Role   string
	// Listed is true when the event's own participant list names the person in
	// this role.
	Listed bool
	// Standing is how far the participant assertions support the place.
	Standing RelationshipStanding
	// Status resolves those assertions as proof does (see ResolveProofStatus),
	// and is "" when there are none.
	Status string
	// probable is true when no assertion puts the place above `probable`.
	probable bool
}

// Uncertain reports whether the place should be shown as doubtful: a possible
// participant, or one whose surviving assertions are all hypotheses or no
// better than `probable`. Nobody doubts a ruled-out place: see Excluded.
func (p *EventParticipant) Uncertain() bool {
	return !p.Excluded() && (!p.Listed || p.probable || p.Standing == RelationshipStandingHypothetical)
}

// Excluded reports whether every assertion about the place is disproven.
func (p *EventParticipant) Excluded() bool {
	return p.Standing == RelationshipStandingDisproven
}

// Certainty describes an uncertain place in a word: its resolved status, or
// "possible" when the status alone (a proven claim the event does not list)
// would read as settled. It is "" for a place that is not uncertain.
func (p *EventParticipant) Certainty() string {
	switch {
	case !p.Uncertain():
		return ""
	case p.Status == "" || p.Status == ProofStatusProven:
		return "possible"
	default:
		return p.Status
	}
}

// LifeEvent is an event that is a record of the person themselves, as
// EventEvidenceIndex finds it.
type LifeEvent struct {
	ID    string
	Event *Event
	// Date is the event's date: its own, or the one an assertion gives it.
	Date DateString
	// DateClaim is the assertion Date comes from, nil for the event's own.
	DateClaim *Assertion
	// Participant is the person's place in the event.
	Participant EventParticipant
}

// StandIn reports whether the event stands in for a birth or a death it is not:
// a baptism or christening, a burial or cremation.
func (e *LifeEvent) StandIn() bool {
	return e != nil && (isBirthEventType(e.Event.Type) || isDeathEventType(e.Event.Type)) &&
		e.Event.Type != EventTypeBirth && e.Event.Type != EventTypeDeath
}

// Uncertain reports whether the event should be marked as doubtful: the
// person's place in it is (see EventParticipant.Uncertain), or it has only an
// asserted date, and that is a hypothesis.
func (e *LifeEvent) Uncertain() bool {
	return e != nil && (e.Participant.Uncertain() || AssertionIsHypothetical(e.DateClaim))
}

// birthStandInTypes and deathStandInTypes are the event types that date a
// person's birth or death, in order of preference. Before civil registration a
// register records the baptism and the burial, not the birth and the death.
var (
	birthStandInTypes = birthOrderEventTypes
	deathStandInTypes = []string{EventTypeDeath, EventTypeBurial, EventTypeCremation}
)

// NewEventEvidenceIndex indexes the archive's events and the assertions about
// them.
func NewEventEvidenceIndex(archive *GLXFile) *EventEvidenceIndex {
	idx := &EventEvidenceIndex{
		archive:      archive,
		claims:       map[string][]*Assertion{},
		dateClaims:   map[string]*Assertion{},
		personEvents: map[string][]string{},
		lifeEvents:   map[personEventKey][]LifeEvent{},
	}
	if archive == nil {
		return idx
	}
	for _, id := range sortedKeys(archive.Assertions) {
		a := archive.Assertions[id]
		if a == nil || archive.Events[a.Subject.Event] == nil {
			continue
		}
		eventID := a.Subject.Event
		switch {
		case a.Participant != nil && a.Participant.Person != "":
			idx.claims[eventID] = append(idx.claims[eventID], a)
		case a.Property == conflictDateType && strings.TrimSpace(a.Value) != "" && !AssertionIsDisproven(a):
			if best := idx.dateClaims[eventID]; best == nil || assertionOutranks(a, best) {
				idx.dateClaims[eventID] = a
			}
		}
	}
	for _, id := range sortedKeys(archive.Events) {
		event := archive.Events[id]
		if event == nil {
			continue
		}
		for _, p := range idx.Participants(id) {
			if p.Person == "" || p.Excluded() {
				continue
			}
			if held := idx.personEvents[p.Person]; len(held) == 0 || held[len(held)-1] != id {
				idx.personEvents[p.Person] = append(held, id)
			}
			if isPersonEventRole(event.Type, p.Role) {
				key := personEventKey{p.Person, event.Type}
				date, claim := idx.Date(id)
				idx.lifeEvents[key] = append(idx.lifeEvents[key], LifeEvent{ID: id, Event: event, Date: date, DateClaim: claim, Participant: p})
			}
		}
	}

	return idx
}

// assertionOutranks reports whether a is better supported than b: by resolved
// status, then by confidence.
func assertionOutranks(a, b *Assertion) bool {
	if ra, rb := proofStatusRank(AssertionProofStatus(a)), proofStatusRank(AssertionProofStatus(b)); ra != rb {
		return ra > rb
	}

	return researchConfidenceRank(a.Confidence) < researchConfidenceRank(b.Confidence)
}

// Participants returns everyone the archive puts in the event: its own
// participant list in order, then the people only assertions name, in
// assertion-ID order. Ruled-out places are included; see
// EventParticipant.Excluded.
//
// An assertion decides a listed place only when it is about that role. One that
// gives a listed person another role (a census `head` listed as `subject`)
// disagrees about the role, not about who took part, and is passed over.
func (idx *EventEvidenceIndex) Participants(eventID string) []EventParticipant {
	if idx == nil || idx.archive == nil {
		return nil
	}
	event := idx.archive.Events[eventID]
	if event == nil {
		return nil
	}
	claims := idx.claims[eventID]
	out := make([]EventParticipant, 0, len(event.Participants))
	listed := make(map[string]bool, len(event.Participants))
	for _, p := range event.Participants {
		listed[p.Person] = true
		out = append(out, newEventParticipant(event.Type, p.Person, p.Role, true, claims))
	}
	for _, a := range claims {
		p := a.Participant
		if listed[p.Person] || slices.ContainsFunc(out, func(held EventParticipant) bool {
			return held.Person == p.Person && sameEventRole(event.Type, held.Role, p.Role)
		}) {
			continue
		}
		out = append(out, newEventParticipant(event.Type, p.Person, p.Role, false, claims))
	}

	return out
}

func newEventParticipant(eventType, personID, role string, listed bool, claims []*Assertion) EventParticipant {
	p := EventParticipant{Person: personID, Role: role, Listed: listed, Standing: RelationshipStandingAccepted}
	var own []*Assertion
	p.probable = true
	for _, a := range claims {
		if a.Participant.Person != personID || !sameEventRole(eventType, role, a.Participant.Role) {
			continue
		}
		own = append(own, a)
		if !AssertionIsDisproven(a) && !AssertionIsHypothetical(a) && !strings.EqualFold(strings.TrimSpace(a.Status), statusProbable) {
			p.probable = false
		}
	}
	if len(own) == 0 {
		p.probable = false

		return p
	}
	p.Standing = StandingFromAssertions(own)
	p.Status = ResolveProofStatus(own)

	return p
}

// sameEventRole reports whether two roles put a person in the same place in an
// event of the given type: the same role, or two spellings of its principal.
func sameEventRole(eventType, a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) ||
		isPersonEventRole(eventType, a) && isPersonEventRole(eventType, b)
}

// Participation classifies personID's part in an event as the function
// EventParticipation does, over the recorded and the possible places that are
// not ruled out. A person with several places gets the union of them, and the
// most significant one is returned.
func (idx *EventEvidenceIndex) Participation(eventID, personID string) (Participation, EventParticipant, bool) {
	var (
		result   Participation
		best     EventParticipant
		bestRank = -1
	)
	if idx == nil || idx.archive == nil || idx.archive.Events[eventID] == nil {
		return result, best, false
	}
	eventType := idx.archive.Events[eventID].Type
	for _, p := range idx.Participants(eventID) {
		if p.Person != personID || p.Excluded() {
			continue
		}
		c := ClassifyParticipation(eventType, p.Role, idx.archive.ParticipantRoles)
		if rank := c.rank(); rank > bestRank {
			bestRank, best = rank, p
		}
		result.OwnRecord = result.OwnRecord || c.OwnRecord
		result.Present = result.Present || c.Present
		result.DeclaredPresent = result.DeclaredPresent || c.DeclaredPresent
	}

	return result, best, bestRank >= 0
}

// PersonEvents returns the IDs of the events the person is recorded in, or is a
// possible participant of, in ID order. Ruled-out places do not count.
func (idx *EventEvidenceIndex) PersonEvents(personID string) []string {
	if idx == nil {
		return nil
	}

	return slices.Clone(idx.personEvents[personID])
}

// Date returns the event's own date or, when it has none, the best supported
// date an assertion gives it, with that assertion (#1620).
func (idx *EventEvidenceIndex) Date(eventID string) (DateString, *Assertion) {
	if idx == nil || idx.archive == nil || idx.archive.Events[eventID] == nil {
		return "", nil
	}
	if date := idx.archive.Events[eventID].Date; date != "" {
		return date, nil
	}
	if a := idx.dateClaims[eventID]; a != nil {
		return DateString(strings.TrimSpace(a.Value)), a
	}

	return "", nil
}

// Find returns the person's own event of the given type, or nil. A certain
// place in an event is preferred to an uncertain one, and then the lowest event
// ID, which is what FindPersonEvent returns.
func (idx *EventEvidenceIndex) Find(personID, eventType string) *LifeEvent {
	if idx == nil {
		return nil
	}
	held := idx.lifeEvents[personEventKey{personID, eventType}]
	for i := range held {
		if !held[i].Participant.Uncertain() {
			return &held[i]
		}
	}
	if len(held) == 0 {
		return nil
	}

	return &held[0]
}

// Birth returns the event that dates the person's birth: the birth, or else
// the christening or baptism that stands in for it. Death does the same for the
// death, the burial and the cremation. A dated event is preferred to an undated
// one, and a certain place in an event to an uncertain one.
func (idx *EventEvidenceIndex) Birth(personID string) *LifeEvent {
	return idx.standing(personID, birthStandInTypes)
}

// Death returns the event that dates the person's death; see Birth.
func (idx *EventEvidenceIndex) Death(personID string) *LifeEvent {
	return idx.standing(personID, deathStandInTypes)
}

func (idx *EventEvidenceIndex) standing(personID string, types []string) *LifeEvent {
	var uncertain, undated *LifeEvent
	for _, eventType := range types {
		found := idx.Find(personID, eventType)
		switch {
		case found == nil:
		case found.Date == "":
			if undated == nil {
				undated = found
			}
		case !found.Participant.Uncertain():
			return found
		case uncertain == nil:
			uncertain = found
		}
	}
	if uncertain != nil {
		return uncertain
	}

	return undated
}

// lifeDateLabels are the abbreviations that say what a date beside a name
// records.
var lifeDateLabels = map[string]string{
	EventTypeBirth:       "b.",
	EventTypeBaptism:     "bapt.",
	EventTypeChristening: "bapt.",
	EventTypeDeath:       "d.",
	EventTypeBurial:      "bur.",
	EventTypeCremation:   "crem.",
}

// LifeDates renders a person's span from the events that date it: "1850 –
// 1920", "b. 1850", "bapt. 1656 – bur. 1702". A birth and a death given
// together need no label; a stand-in always says what it is, and an uncertain
// event is followed by UncertainMarker. It returns "" when neither is dated.
func LifeDates(birth, death *LifeEvent) string {
	dated := func(e *LifeEvent) bool { return e != nil && e.Date != "" }
	text := func(e *LifeEvent, labeled bool) string {
		out := string(e.Date)
		if labeled || e.StandIn() {
			out = lifeDateLabels[e.Event.Type] + " " + out
		}
		if e.Uncertain() {
			out += " " + UncertainMarker
		}

		return out
	}
	switch {
	case dated(birth) && dated(death):
		return text(birth, false) + " – " + text(death, false)
	case dated(birth):
		return text(birth, true)
	case dated(death):
		return text(death, true)
	default:
		return ""
	}
}

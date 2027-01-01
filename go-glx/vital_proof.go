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
	"sort"
	"strings"

	"github.com/genealogix/glx/go-glx/glxdate"
)

// Structural fields are denormalized copies. Once a field is asserted, only a
// surviving claim that agrees with the stored value permits that copy to answer
// a proof question. The assertions themselves can still supply a different value.
// A disproven claim of a different value rules out only that value, so it does
// not withdraw the stored one.
func structuralVitalFieldAvailable(archive *GLXFile, personID, eventID, property, value string) bool {
	if value == "" {
		return false
	}
	event := archive.Events[eventID]
	if event == nil {
		return false
	}
	asserted := false
	for _, claim := range archive.Assertions {
		direct, matches := claimTargetsVitalField(claim, personID, eventID, event.Type, property)
		if !matches {
			continue
		}
		definition := ConflictProperty(archive, claim.Subject, claim.Property)
		if !hasVitalSemantics(definition, property) {
			continue
		}
		stored := FactValue{Value: value}
		if property == eventFieldPlace {
			stored.Date = event.Date
		}
		comparison := compareFacts([]FactValue{{Value: claim.Value, Date: claim.Date}, stored}, definition, archive.Places, ComparisonOptions{})
		agrees := len(comparison) > 0 && comparison[0].Verdict == VerdictAgree
		disproven := AssertionIsDisproven(claim)
		// Disproving a value that certainly differs says nothing against the
		// stored one; disproving an overlapping value (the year of a stored
		// day) still withdraws it.
		ruledOutOther := disproven && len(comparison) > 0 && comparison[0].Verdict == VerdictDefinite
		// A legacy claim about a different value does not reject this
		// independent structural observation. Normal fact comparison handles it.
		if direct && !ruledOutOther || agrees {
			asserted = true
		}
		if agrees && !disproven {
			return true
		}
	}

	return !asserted
}

// claimTargetsVitalField reports whether claim speaks to the given field of
// the event, either directly on the event or through a legacy person-level
// vital property, and whether it did so directly.
func claimTargetsVitalField(claim *Assertion, personID, eventID, eventType, property string) (direct, matches bool) {
	if claim == nil || claim.Participant != nil {
		return false, false
	}
	if claim.Subject.Event == eventID && claim.Property == property {
		return true, true
	}
	if claim.Subject.Person != personID {
		return false, false
	}
	kind, field := legacyVitalProperty(claim.Property)

	return false, kind == eventType && field == property
}

// proofPrimaryEvent returns the person's own birth or death event, preferring one
// whose place in it nothing doubts, and never one that is ruled out as theirs.
func proofPrimaryEvent(archive *GLXFile, personID, eventType string) (string, *Event) {
	var doubtfulID string
	var doubtful *Event
	for _, id := range sortedKeys(archive.Events) {
		event := archive.Events[id]
		if event == nil || event.Type != eventType || !isEventVitalPrincipal(event, personID) {
			continue
		}
		place := vitalEventPlace(archive, id, personID)
		switch {
		case place.Excluded():
		case !place.Uncertain():
			return id, event
		case doubtful == nil:
			doubtfulID, doubtful = id, event
		}
	}

	return doubtfulID, doubtful
}

// isEventVitalPrincipal reports whether the event is personID's own vital
// record: they take part in it in a principal role for its type.
func isEventVitalPrincipal(event *Event, personID string) bool {
	for _, participant := range event.Participants {
		if participant.Person == personID && isVitalPrincipal(event.Type, participant.Role) {
			return true
		}
	}

	return false
}

func primaryStructuralVitalDate(archive *GLXFile, personID, topic string) bool {
	id, event := proofPrimaryEvent(archive, personID, topic)

	return event != nil && structuralVitalFieldAvailable(archive, personID, id, conflictDateType, string(event.Date))
}

func hasPrimaryVitalDateAssertion(relevant []proofAssertion, topic string) bool {
	for i := range relevant {
		if primaryVitalDateAssertion(&relevant[i], topic) {
			return true
		}
	}

	return false
}

func isProxyVitalType(topic, eventType string) bool {
	return topic == topicBirth && (eventType == EventTypeBaptism || eventType == EventTypeChristening) ||
		topic == topicDeath && (eventType == EventTypeBurial || eventType == EventTypeCremation)
}

// Legacy person properties retain their raw identity, but describe the same
// kind of observation as the corresponding vital event field.
func vitalProofObservation(claim *proofAssertion) (kind, field string) {
	if claim.a.Subject.Person != "" {
		return legacyVitalProperty(claim.a.Property)
	}

	return claim.eventType, claim.a.Property
}

// A rite's recorded data can describe a bound without supplying evidence or
// confidence. supportLevel continues to exclude every synthetic observation.
func proxyVitalAnswer(relevant []proofAssertion, archive *GLXFile, topic string) (string, bool) {
	var answers vitalAnswers
	hasDate := false
	for i := range relevant {
		claim := &relevant[i]
		kind, field := vitalProofObservation(claim)
		if !isProxyVitalType(topic, kind) || claim.a.Participant != nil || AssertionIsDisproven(claim.a) {
			continue
		}
		if field != conflictDateType && field != eventFieldPlace {
			continue
		}
		value := proofAssertionValue(claim.a, archive)
		if value == "" {
			continue
		}
		if field == conflictDateType {
			hasDate = true
		}
		answers.add(qualifyProxyVitalAnswer(topic, claim, value), vitalAnswerDate(claim, field), vitalEventDate(claim, archive))
	}
	if !hasDate {
		return "", false
	}
	values := answers.values
	sort.Strings(values)

	return strings.Join(values, "; ") + ".", true
}

// openVitalBound reports whether every date standing for a person's birth or
// death is an open bound: BEF or AFT, or a range open at one end. Such a date
// says the event happened before or after a day, not when it happened, so the
// question is not answered by it (#1601). The bound is returned for the
// summary. A rite's bound (born on or before the baptism) is reported by
// proxyVitalProofGap instead.
func openVitalBound(topic, personID string, archive *GLXFile, relevant []proofAssertion) (string, bool) {
	if topic != topicBirth && topic != topicDeath {
		return "", false
	}
	var dates []string
	if id, event := proofPrimaryEvent(archive, personID, topic); event != nil && structuralVitalFieldAvailable(archive, personID, id, conflictDateType, string(event.Date)) {
		dates = append(dates, string(event.Date))
	} else {
		for i := range relevant {
			if primaryVitalDateAssertion(&relevant[i], topic) {
				dates = append(dates, relevant[i].a.Value)
			}
		}
	}
	if len(dates) == 0 {
		return "", false
	}
	for _, value := range dates {
		if !openDateBound(value) {
			return "", false
		}
	}
	sort.Strings(dates)

	return strings.Join(slices.Compact(dates), ", "), true
}

// openDateBound reports whether a date value bounds its event on one side
// only: BEF 1765, AFT 1812-11-24, FROM 1800 or TO 1802.
func openDateBound(value string) bool {
	d, err := DateString(value).Parse()
	if err != nil || d.IsZero() {
		return false
	}
	q := d.Qualifier()

	return q == glxdate.QualifierBefore || q == glxdate.QualifierAfter || d.IsOpenStart() || d.IsOpenEnded()
}

// answerBody strips a "Birth: " or "Death: " label from an answer.
func answerBody(answer string) string {
	for _, label := range []string{"Birth: ", "Death: "} {
		if body, ok := strings.CutPrefix(answer, label); ok {
			return body
		}
	}

	return answer
}

// vitalAnswers collects the values a vital proof answer states, each once. Two
// dates that name one day in two calendars (JULIAN 1645-10-12 and 1645-10-22)
// are one value, stated in the calendar the event's own date is written in
// (#1551).
type vitalAnswers struct {
	values []string
	seen   map[string]bool
	dates  []vitalAnswerDateIndex
}

type vitalAnswerDateIndex struct {
	raw   string
	index int
}

// add records value. rawDate is the asserted date behind it ("" for a value
// that is not a date) and eventDate the date stored on the claim's event.
func (l *vitalAnswers) add(value, rawDate, eventDate string) {
	if value == "" {
		return
	}
	if l.seen == nil {
		l.seen = make(map[string]bool)
	}
	if rawDate != "" {
		for i := range l.dates {
			held := &l.dates[i]
			if !calendarEquivalentDates(held.raw, rawDate) {
				continue
			}
			if rawDate == eventDate && held.raw != eventDate && !l.seen[value] {
				delete(l.seen, l.values[held.index])
				l.values[held.index] = value
				l.seen[value] = true
				held.raw = rawDate
			}

			return
		}
	}
	if l.seen[value] {
		return
	}
	l.seen[value] = true
	if rawDate != "" {
		l.dates = append(l.dates, vitalAnswerDateIndex{raw: rawDate, index: len(l.values)})
	}
	l.values = append(l.values, value)
}

// vitalAnswerDate returns the raw date a claim asserts, or "" when the claim
// is about another field.
func vitalAnswerDate(claim *proofAssertion, field string) string {
	if field != conflictDateType {
		return ""
	}

	return claim.a.Value
}

// vitalEventDate returns the date stored on the event a claim is about.
func vitalEventDate(claim *proofAssertion, archive *GLXFile) string {
	if event := archive.Events[claim.a.Subject.Event]; event != nil {
		return string(event.Date)
	}

	return ""
}

// Proof can describe recorded proxy fields without adding them to the public
// evidence/claim index or promoting their confidence. Existing canonical fact
// keys stay intact for legacy comparisons; separate rites keep separate keys.
func appendProxyVitalProofFields(all []proofAssertion, archive *GLXFile, personID, topic string) []proofAssertion {
	if topic != topicBirth && topic != topicDeath {
		return all
	}
	all = slices.DeleteFunc(all, func(claim proofAssertion) bool {
		return claim.synthetic && claim.a.Subject.Event != "" &&
			!structuralVitalFieldAvailable(archive, personID, claim.a.Subject.Event, claim.a.Property, claim.a.Value)
	})
	for _, id := range sortedKeys(archive.Events) {
		event := archive.Events[id]
		if event == nil || !isProxyVitalType(topic, event.Type) {
			continue
		}
		if !isEventVitalPrincipal(event, personID) || vitalEventPlace(archive, id, personID).Excluded() {
			continue
		}
		for _, field := range []struct{ property, value string }{{conflictDateType, string(event.Date)}, {eventFieldPlace, event.PlaceID}} {
			seen := false
			for i := range all {
				claim := &all[i]
				if claim.a.Subject.Event == id && claim.a.Participant == nil && claim.a.Property == field.property {
					seen = true

					break
				}
			}
			if seen || !structuralVitalFieldAvailable(archive, personID, id, field.property, field.value) {
				continue
			}
			claim := &Assertion{Subject: EntityRef{Event: id}, Property: field.property, Value: field.value}
			all = append(all, proofAssertion{id: id + ":" + field.property, a: claim, subjectID: id, eventType: event.Type, factKey: "events:" + id, factProperty: field.property, synthetic: true})
		}
	}

	return all
}

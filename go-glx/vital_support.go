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
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/genealogix/glx/go-glx/glxdate"
)

// A birth or death answer is as strong as its weakest link. Two links hold it:
// that the event happened on the stated date, and that the event is this
// person's. Each is scored on the assertions about it (#1457, #1618).

// vitalEventPlace returns the person's principal place in one of the events
// that record them, read with the assertions about it. It looks at a single
// event without building an EventEvidenceIndex.
func vitalEventPlace(archive *GLXFile, eventID, personID string) EventParticipant {
	event := archive.Events[eventID]
	if event == nil {
		return EventParticipant{}
	}
	var claims []*Assertion
	for _, a := range archive.Assertions {
		if a != nil && a.Subject.Event == eventID && a.Participant != nil && a.Participant.Person == personID {
			claims = append(claims, a)
		}
	}
	role := ""
	for _, p := range event.Participants {
		if p.Person == personID && isVitalPrincipal(event.Type, p.Role) {
			role = p.Role

			break
		}
	}

	return newEventParticipant(event.Type, personID, role, true, claims)
}

// withoutExcludedVitalEvents drops the claims about birth and death events that
// are ruled out as the person's own. It returns claims itself when there are
// none.
func withoutExcludedVitalEvents(claims []proofAssertion, archive *GLXFile, personID string) []proofAssertion {
	excluded := map[string]bool{}
	for i := range claims {
		pa := &claims[i]
		if !isBirthEventType(pa.eventType) && !isDeathEventType(pa.eventType) || !isVitalPrincipal(pa.eventType, pa.personRole) {
			continue
		}
		if _, known := excluded[pa.subjectID]; !known {
			excluded[pa.subjectID] = excludedVitalPlace(archive, pa.subjectID, personID)
		}
	}
	drop := func(pa proofAssertion) bool { return pa.eventType != "" && excluded[pa.subjectID] }
	if !slices.ContainsFunc(claims, drop) {
		return claims
	}

	return slices.DeleteFunc(slices.Clone(claims), drop)
}

// placeSupport scores how far the person's place in an event can support an
// answer drawn from it. A place no assertion is about is the archive's own
// statement and limits nothing.
func placeSupport(place *EventParticipant) int {
	switch {
	case place.Excluded():
		return supportNone
	case place.Status == "":
		return supportStrong
	default:
		return max(proofStatusSupport(place.Status), supportWeak)
	}
}

// vitalClaim is one claim that bears on a birth or death answer, with its
// strength before and after the person's place in the event is weighed.
type vitalClaim struct {
	*proofAssertion
	score, capped int
}

// vitalSupport scores a birth or death answer, and explains a level that is
// lower than the evidence would suggest at a glance.
func vitalSupport(topic, personID string, archive *GLXFile, relevant []proofAssertion) (int, []string) {
	var claims []vitalClaim
	places := map[string]EventParticipant{}
	for i := range relevant {
		pa := &relevant[i]
		if pa.synthetic || AssertionIsDisproven(pa.a) || !proofAssertionSupportsQuestion(pa, topic, personID) {
			continue
		}
		score := assertionSupportScore(pa.a)
		capped := score
		if pa.a.Subject.Event != "" {
			place, known := places[pa.subjectID]
			if !known {
				place = vitalEventPlace(archive, pa.subjectID, personID)
				places[pa.subjectID] = place
			}
			capped = min(score, placeSupport(&place))
		}
		claims = append(claims, vitalClaim{proofAssertion: pa, score: score, capped: capped})
	}

	supporting, stronger := claimsForStatedDate(topic, personID, archive, claims)
	level, uncapped := supportNone, supportNone
	for _, c := range supporting {
		level, uncapped = max(level, c.capped), max(uncapped, c.score)
	}
	var notes []string
	if level < uncapped {
		notes = append(notes, doubtfulPlaceNotes(archive, personID, supporting, places, level)...)
	}
	var better []string
	for _, c := range stronger {
		if c.capped > level && !slices.Contains(better, c.a.Value) {
			better = append(better, c.a.Value)
		}
	}
	if len(better) > 0 {
		slices.Sort(better)
		notes = append(notes, "Stronger evidence says only "+strings.Join(better, ", ")+".")
	}

	return level, notes
}

// claimsForStatedDate returns the claims that support the date the answer
// states, and the date claims that do not.
//
// When the event has a date of its own and there are claims about that date,
// only those that agree with it count: a proven AFT 1826-05-16 does not prove
// 1826, and a proven place does not prove a guessed date (#1618). A rite that
// followed within a year counts too. With no claim about the date at all, every
// claim about the event does. A question answered from assertions alone is
// scored on its weakest stated date.
func claimsForStatedDate(topic, personID string, archive *GLXFile, claims []vitalClaim) (supporting, others []vitalClaim) {
	var dated []vitalClaim
	for _, c := range claims {
		if primaryVitalDateAssertion(c.proofAssertion, topic) {
			dated = append(dated, c)
		}
	}
	if len(dated) == 0 {
		return claims, nil
	}
	if !primaryStructuralVitalDate(archive, personID, topic) {
		return weakestStatedDate(topic, claims, dated)
	}
	_, event := proofPrimaryEvent(archive, personID, topic)
	supporting, others = splitByStatedDate(topic, string(event.Date), claims, dated)
	if len(supporting) > 0 {
		return supporting, others
	}
	// Every claim is vaguer than the stored date (1826-05-20 stored, 1826
	// asserted): they are consistent with it, and no more.
	for _, c := range dated {
		c.score, c.capped = min(c.score, supportWeak), min(c.capped, supportWeak)
		supporting = append(supporting, c)
	}

	return supporting, nil
}

// weakestStatedDate returns the claims behind the least supported of the dates
// that assertions state.
func weakestStatedDate(topic string, claims, dated []vitalClaim) (supporting, others []vitalClaim) {
	weakest := math.MaxInt
	for _, stated := range dated {
		agreeing, rest := splitByStatedDate(topic, stated.a.Value, claims, dated)
		best := supportNone
		for _, c := range agreeing {
			best = max(best, c.capped)
		}
		if best < weakest {
			weakest, supporting, others = best, agreeing, rest
		}
	}

	return supporting, others
}

func splitByStatedDate(topic, stated string, claims, dated []vitalClaim) (supporting, others []vitalClaim) {
	for _, c := range dated {
		if c.a.Value == stated || calendarEquivalentDates(c.a.Value, stated) || DateValueWithin(c.a.Value, stated, ComparisonOptions{}) {
			supporting = append(supporting, c)
		} else {
			others = append(others, c)
		}
	}
	for _, c := range claims {
		kind, field := vitalProofObservation(c.proofAssertion)
		if isProxyVitalType(topic, kind) && field == conflictDateType && riteFollows(stated, c.a.Value) {
			supporting = append(supporting, c)
		}
	}

	return supporting, others
}

// riteFollows reports whether a baptism or burial dated rite can be the one that
// followed a birth or death dated vital: on the day or within a year after it.
// An open bound (a stone raised AFT 1972) fixes neither.
func riteFollows(vital, rite string) bool {
	v, errV := glxdate.Parse(vital)
	r, errR := glxdate.Parse(rite)
	if errV != nil || errR != nil || openDateBound(vital) || openDateBound(rite) {
		return false
	}
	width := ComparisonOptions{}.approximationWidth()
	a, b := v.ValueBounds(width), r.ValueBounds(width)
	if !sameCalendar(v, r) {
		a, b = v.ChronologyBounds(width), r.ChronologyBounds(width)
	}

	return a.Known && b.Known && b.Outer.End > a.Outer.Start && b.Outer.Start < a.Outer.End+daysPerYear
}

// doubtfulPlaceNotes says which events hold the conclusion down because they may
// not be this person's.
func doubtfulPlaceNotes(archive *GLXFile, personID string, claims []vitalClaim, places map[string]EventParticipant, level int) []string {
	var notes []string
	seen := map[string]bool{}
	for _, c := range claims {
		if c.capped == c.score || c.score <= level || seen[c.subjectID] {
			continue
		}
		seen[c.subjectID] = true
		notes = append(notes, fmt.Sprintf("That this is the %s of %s (%s) is only %s.",
			strings.ReplaceAll(c.eventType, "_", " "), personName(archive, personID), c.subjectID, places[c.subjectID].Status))
	}

	return notes
}

// excludedVitalPlace reports whether the archive has ruled out that the event
// is the person's.
func excludedVitalPlace(archive *GLXFile, eventID, personID string) bool {
	place := vitalEventPlace(archive, eventID, personID)

	return place.Excluded()
}

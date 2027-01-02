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
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// vitalsArchive gives each of n invented people a birth, a death and a burial
// with a recorded age, asserted dates of every status, and the odd legacy date
// or guest at someone else's event. Some of it contradicts itself.
func vitalsArchive(tb testing.TB, n int) *GLXFile {
	tb.Helper()
	archive := &GLXFile{Persons: map[string]*Person{}, Events: map[string]*Event{}, Assertions: map[string]*Assertion{}}
	require.NoError(tb, LoadStandardVocabulariesIntoGLX(archive))
	statuses := []string{"proven", "disproven", "speculative", ""}
	for i := range n {
		person := fmt.Sprintf("p-%d", i)
		archive.Persons[person] = &Person{}
		birth := 1700 + i%150
		for k, eventType := range []string{EventTypeBirth, EventTypeDeath, EventTypeBurial} {
			year := birth
			participant := Participant{Person: person, Role: ParticipantRolePrincipal}
			if eventType != EventTypeBirth {
				year += 60
				participant.Properties = map[string]any{ParticipantPropertyAgeAtEvent: strconv.Itoa(60 - 20*(i%3/2))}
			}
			if eventType == EventTypeBurial && i%4 == 0 {
				year -= 5
			}
			id := fmt.Sprintf("ev-%s-%d", eventType, i)
			event := &Event{Type: eventType, Date: DateString(strconv.Itoa(year)), Participants: []Participant{participant}}
			if (i+k)%5 == 0 {
				roles := []string{"witness", ParticipantRolePrincipal}
				event.Participants = append(event.Participants, Participant{Person: fmt.Sprintf("p-%d", (i+1)%n), Role: roles[i%2]})
			}
			archive.Events[id] = event
			archive.Assertions["a-"+id] = &Assertion{
				Subject: EntityRef{Event: id}, Property: "date", Value: strconv.Itoa(year - 9*(i%2)), Status: statuses[(i+k)%4],
			}
		}
		if i%3 == 0 {
			archive.Assertions["a-legacy-"+person] = &Assertion{
				Subject: EntityRef{Person: person}, Property: DeprecatedPropertyDiedOn, Value: strconv.Itoa(birth + 70),
			}
		}
	}
	archive.Events["ev-empty"], archive.Assertions["a-empty"] = nil, nil

	return archive
}

func TestPersonVitalsIndex_MatchesWholeArchive(t *testing.T) {
	archive := vitalsArchive(t, 120)
	idx := NewPersonVitalsIndex(archive)
	chronology, ages := 0, 0
	for id := range archive.Persons {
		want := VitalChronologyConflicts(archive, id)
		assert.Equal(t, want, idx.VitalChronologyConflicts(id), id)
		chronology += len(want)

		wantAges := AgeAtEventConflicts(archive, id)
		assert.Equal(t, wantAges, idx.AgeAtEventConflicts(id), id)
		ages += len(wantAges)
	}
	assert.Positive(t, chronology, "the archive should hold chronology conflicts")
	assert.Positive(t, ages, "the archive should hold age conflicts")

	empty := NewPersonVitalsIndex(nil)
	assert.Empty(t, empty.VitalChronologyConflicts("p-0"))
	assert.Empty(t, empty.AgeAtEventConflicts("p-0"))
}

// A shared event with an assertion per participant must not give every
// participant a copy of every assertion.
func TestPersonVitalsIndex_LeavesOutParticipantAssertions(t *testing.T) {
	archive := vitalsArchive(t, 20)
	census := &Event{Type: "census", Date: "1800"}
	archive.Events["ev-census"] = census
	for id := range archive.Persons {
		census.Participants = append(census.Participants, Participant{Person: id, Role: ParticipantRoleSubject})
		for _, eventID := range []string{"ev-census", "ev-death-0"} {
			archive.Assertions["a-"+eventID+"-"+id] = &Assertion{
				Subject: EntityRef{Event: eventID}, Participant: &Participant{Person: id, Role: ParticipantRolePrincipal},
			}
		}
	}
	idx := NewPersonVitalsIndex(archive)
	for id := range archive.Persons {
		for _, assertionID := range idx.assertions[id] {
			assert.Nil(t, archive.Assertions[assertionID].Participant, assertionID)
		}
		assert.Equal(t, VitalChronologyConflicts(archive, id), idx.VitalChronologyConflicts(id), id)
		assert.Equal(t, AgeAtEventConflicts(archive, id), idx.AgeAtEventConflicts(id), id)
	}
}

// The time per person should stay level as the archive grows.
func BenchmarkPersonVitalsIndex(b *testing.B) {
	for _, n := range []int{500, 4000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			archive := vitalsArchive(b, n)
			for b.Loop() {
				idx := NewPersonVitalsIndex(archive)
				for id := range archive.Persons {
					idx.VitalChronologyConflicts(id)
					idx.AgeAtEventConflicts(id)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*n), "ns/person")
		})
	}
}

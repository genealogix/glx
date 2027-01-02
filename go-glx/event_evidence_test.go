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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// doubtArchive is one baptism whose principal, listed godfather and unlisted
// rival godfather are each known as well as their assertions say.
func doubtArchive(claims map[string]*Assertion) *GLXFile {
	return &GLXFile{
		Persons: map[string]*Person{"p-child": {}, "p-young": {}, "p-old": {}},
		Events: map[string]*Event{"ev": {Type: EventTypeBaptism, Date: "1652-02-15", Participants: []Participant{
			{Person: "p-child", Role: "principal"}, {Person: "p-young", Role: "godparent"},
		}}},
		Citations:  map[string]*Citation{"c": {SourceID: "s"}},
		Sources:    map[string]*Source{"s": {Title: "Register"}},
		Assertions: claims,
	}
}

func placeClaim(eventID, person, role, confidence, status string) *Assertion {
	return &Assertion{
		Subject: EntityRef{Event: eventID}, Participant: &Participant{Person: person, Role: role},
		Confidence: confidence, Status: status, Citations: []string{"c"},
	}
}

func TestEventEvidence_Participation(t *testing.T) {
	tests := []struct {
		name               string
		person, role       string
		confidence, status string
		present, uncertain bool
		certainty          string
	}{
		{"listed and proven", "p-young", "godparent", "high", "proven", true, false, ""},
		{"listed but speculative", "p-young", "godparent", "low", "speculative", true, true, "speculative"},
		{"listed but only probable", "p-young", "godparent", "medium", "probable", true, true, "probable"},
		{"listed but disproven", "p-young", "godparent", "high", "disproven", false, false, ""},
		{"unlisted and speculative", "p-old", "godparent", "low", "speculative", true, true, "speculative"},
		{"unlisted and proven", "p-old", "godparent", "high", "proven", true, true, "possible"},
		{"unlisted and disproven", "p-old", "godparent", "high", "disproven", false, false, ""},
		{"a claim about another role decides nothing", "p-young", "witness", "low", "speculative", true, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx := NewEventEvidenceIndex(doubtArchive(map[string]*Assertion{"a": placeClaim("ev", tt.person, tt.role, tt.confidence, tt.status)}))
			_, place, ok := idx.Participation("ev", tt.person)
			require.Equal(t, tt.present, ok)
			assert.Equal(t, tt.present, len(idx.PersonEvents(tt.person)) == 1)
			if ok {
				assert.Equal(t, tt.uncertain, place.Uncertain())
				assert.Equal(t, tt.certainty, place.Certainty())
			}
			_, child, _ := idx.Participation("ev", "p-child")
			assert.False(t, child.Uncertain(), "nobody doubts the child")
		})
	}
}

func TestEventEvidence_AssertedDate(t *testing.T) {
	archive := doubtArchive(map[string]*Assertion{
		"a1": {Subject: EntityRef{Event: "ev"}, Property: "date", Value: "1650", Confidence: "high", Status: "speculative"},
		"a2": {Subject: EntityRef{Event: "ev"}, Property: "date", Value: "1651", Confidence: "low", Status: "proven"},
		"a3": {Subject: EntityRef{Event: "ev"}, Property: "date", Value: "1640", Confidence: "high", Status: "disproven"},
	})
	date, claim := NewEventEvidenceIndex(archive).Date("ev")
	assert.Equal(t, DateString("1652-02-15"), date, "the event's own date wins")
	assert.Nil(t, claim)

	archive.Events["ev"].Date = ""
	idx := NewEventEvidenceIndex(archive)
	date, claim = idx.Date("ev")
	assert.Equal(t, DateString("1651"), date, "status outranks confidence")
	assert.Same(t, archive.Assertions["a2"], claim)
	assert.False(t, idx.Birth("p-child").Uncertain())

	delete(archive.Assertions, "a2")
	assert.True(t, NewEventEvidenceIndex(archive).Birth("p-child").Uncertain(), "a hypothetical date")
}

func TestEventEvidence_LifeDates(t *testing.T) {
	own := func(eventType, date string) *Event {
		return &Event{Type: eventType, Date: DateString(date), Participants: []Participant{{Person: "p", Role: "principal"}}}
	}
	tests := []struct {
		name   string
		events map[string]*Event
		want   string
	}{
		{"none", nil, ""},
		{"birth and death", map[string]*Event{"a": own("birth", "1850"), "b": own("death", "1920"), "c": own("burial", "1921")}, "1850 – 1920"},
		{"birth only", map[string]*Event{"a": own("birth", "1850")}, "b. 1850"},
		{"death only", map[string]*Event{"a": own("death", "1920")}, "d. 1920"},
		{"stand-ins", map[string]*Event{"a": own("baptism", "1656"), "b": own("burial", "1702")}, "bapt. 1656 – bur. 1702"},
		{"dated stand-in beats undated event", map[string]*Event{"a": own("birth", ""), "b": own("christening", "1656")}, "bapt. 1656"},
		{"cremation", map[string]*Event{"a": own("cremation", "1950")}, "crem. 1950"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx := NewEventEvidenceIndex(&GLXFile{Events: tt.events})
			assert.Equal(t, tt.want, LifeDates(idx.Birth("p"), idx.Death("p")))
		})
	}

	archive := doubtArchive(map[string]*Assertion{"a": placeClaim("ev", "p-child", "principal", "low", "speculative")})
	assert.Equal(t, "bapt. 1652-02-15 (?)", LifeDates(NewEventEvidenceIndex(archive).Birth("p-child"), nil))
}

func TestEventEvidence_NilSafe(t *testing.T) {
	var none *EventEvidenceIndex
	for _, idx := range []*EventEvidenceIndex{none, NewEventEvidenceIndex(nil)} {
		assert.Empty(t, idx.Participants("ev"))
		assert.Empty(t, idx.PersonEvents("p"))
		assert.Nil(t, idx.Birth("p"))
		assert.Nil(t, idx.Death("p"))
		date, claim := idx.Date("ev")
		assert.Empty(t, date)
		assert.Nil(t, claim)
		_, _, ok := idx.Participation("ev", "p")
		assert.False(t, ok)
	}
}

func TestStandingFromAssertions_Existence(t *testing.T) {
	exists := func(value, status string) []*Assertion {
		return []*Assertion{{Subject: EntityRef{Relationship: "r"}, Property: "exists", Value: value, Confidence: "high", Status: status}}
	}
	assert.Equal(t, RelationshipStandingDisproven, StandingFromAssertions(exists("false", "proven")))
	assert.Equal(t, RelationshipStandingAccepted, StandingFromAssertions(exists("false", "disproven")), "a double negative")
	assert.Equal(t, RelationshipStandingHypothetical, StandingFromAssertions(exists("false", "probable")))
	assert.Equal(t, RelationshipStandingAccepted, StandingFromAssertions(exists("true", "proven")))
	assert.Equal(t, RelationshipStandingDisproven, StandingFromAssertions(exists("true", "disproven")))
}

func TestValidate_AssertedParticipants(t *testing.T) {
	archive := doubtArchive(map[string]*Assertion{
		"a-listed":   placeClaim("ev", "p-young", "godparent", "high", "proven"),
		"a-unlisted": placeClaim("ev", "p-old", "godparent", "high", "proven"),
		"a-role":     placeClaim("ev", "p-young", "witness", "high", "proven"),
		"a-ruledout": placeClaim("ev", "p-old", "witness", "high", "disproven"),
		"a-double":   {Subject: EntityRef{Relationship: "r"}, Property: "exists", Value: "false", Status: "disproven"},
	})
	archive.Relationships = map[string]*Relationship{"r": {Type: "possibly_same_person", Participants: []Participant{{Person: "p-young"}, {Person: "p-old"}}}}

	result := &ValidationResult{}
	archive.validateAssertedParticipants(result)
	archive.validateDoubleNegatives(result)
	warnings := map[string]string{}
	for _, w := range result.Warnings {
		warnings[w.SourceID] = w.Message
	}
	assert.Len(t, warnings, 3)
	assert.Contains(t, warnings["a-unlisted"], "possible participant")
	assert.Contains(t, warnings["a-role"], "lists them")
	assert.Contains(t, warnings["a-double"], "did exist")
}

// A conclusion is no stronger than the claim that the event is the person's
// own (#1457), or than the evidence for the date it states (#1618).
func TestProof_VitalConclusionFollowsItsWeakestLink(t *testing.T) {
	dated := func(value, confidence, status string) *Assertion {
		return &Assertion{Subject: EntityRef{Event: "ev"}, Property: "date", Value: value, Confidence: confidence, Status: status, Citations: []string{"c"}}
	}
	strong := dated("1826", "high", "proven")
	tests := []struct {
		name   string
		claims map[string]*Assertion
		want   string
	}{
		{"proven date", map[string]*Assertion{"a": strong}, "PROVEN"},
		{"speculative place", map[string]*Assertion{"a": strong, "b": placeClaim("ev", "p-child", "principal", "low", "speculative")}, "POSSIBLE"},
		{"probable place", map[string]*Assertion{"a": strong, "b": placeClaim("ev", "p-child", "principal", "medium", "probable")}, "PROBABLE"},
		{"speculative date beside a proven bound", map[string]*Assertion{"a": dated("AFT 1826-05-16", "high", "proven"), "b": dated("1826", "low", "speculative")}, "POSSIBLE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			archive := doubtArchive(tt.claims)
			archive.Events["ev"] = &Event{Type: EventTypeDeath, Date: "1826", Participants: []Participant{{Person: "p-child", Role: "principal"}}}
			result, err := BuildProof(archive, "p-child", "death", ProofOptions{})
			require.NoError(t, err)
			assert.Equal(t, tt.want, result.Conclusion, result.Summary)
		})
	}
}

func TestAnalyzeConflicts_DisputedParticipantIsTheirsAlone(t *testing.T) {
	archive := doubtArchive(map[string]*Assertion{
		"a1": placeClaim("ev", "p-young", "godparent", "high", "proven"),
		"a2": placeClaim("ev", "p-young", "godparent", "medium", "disputed"),
	})
	findings, err := AnalyzeConflicts(archive, ConflictAnalysisOptions{})
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, "p-young", findings[0].PersonID)
}

func TestFindDuplicates_IdentityConclusions(t *testing.T) {
	named := func() *Person {
		return &Person{Properties: map[string]any{"name": map[string]any{"value": "Lewis Little", "fields": map[string]any{"given": "Lewis", "surname": "Little"}}}}
	}
	for status, want := range map[string]string{"": DuplicateIdentityOpen, "proven": DuplicateIdentitySame, "disproven": DuplicateIdentityDistinct} {
		t.Run("status "+status, func(t *testing.T) {
			archive := &GLXFile{
				Persons:       map[string]*Person{"p-a": named(), "p-b": named()},
				Relationships: map[string]*Relationship{"r": {Type: "possibly_same_person", Participants: []Participant{{Person: "p-a"}, {Person: "p-b"}}}},
			}
			if status != "" {
				archive.Assertions = map[string]*Assertion{"a": {Subject: EntityRef{Relationship: "r"}, Confidence: "high", Status: status}}
			}
			result, err := FindDuplicates(archive, DuplicateOptions{Threshold: 0.6})
			require.NoError(t, err)
			pairs := result.Pairs
			if want == DuplicateIdentityDistinct {
				assert.Empty(t, result.Pairs)
				pairs = result.Resolved
			}
			require.Len(t, pairs, 1)
			assert.Equal(t, want, pairs[0].Identity)
			assert.Equal(t, []string{"r"}, pairs[0].Relationships)
		})
	}
}

func TestBuildCoverage_StandInsAndDoubt(t *testing.T) {
	deathRecord := func(claims map[string]*Assertion) CoverageRecord {
		archive := doubtArchive(claims)
		archive.Events["ev-bur"] = &Event{Type: EventTypeBurial, Date: "1702", Participants: []Participant{{Person: "p-child", Role: "principal"}}}
		result, err := BuildCoverage(archive, "p-child", CoverageOptions{})
		require.NoError(t, err)
		for _, r := range result.Records {
			if r.Label == "Death record" {
				return r
			}
		}
		require.Fail(t, "no death record row")

		return CoverageRecord{}
	}
	burial := &Assertion{Subject: EntityRef{Event: "ev-bur"}, Property: "date", Value: "1702", Confidence: "high", Citations: []string{"c"}}
	assert.True(t, deathRecord(map[string]*Assertion{"a": burial}).Found, "a burial is the death record")

	doubtful := deathRecord(map[string]*Assertion{"a": burial, "b": placeClaim("ev-bur", "p-child", "principal", "low", "speculative")})
	assert.False(t, doubtful.Found)
	assert.Contains(t, doubtful.Description, "only speculative")
}

func TestEvidence_BestIsTheStrongestNotTheMostRepeated(t *testing.T) {
	dated := func(value, confidence, citation string) *Assertion {
		return &Assertion{Subject: EntityRef{Event: "ev"}, Property: "date", Value: value, Confidence: confidence, Citations: []string{citation}}
	}
	archive := doubtArchive(map[string]*Assertion{
		"a1": dated("1774", "low", "c"), "a2": dated("1774", "low", "c2"), "a3": dated("1781", "high", "c3"),
	})
	archive.Citations["c2"] = &Citation{SourceID: "s2"}
	archive.Citations["c3"] = &Citation{SourceID: "s3"}
	assert.Equal(t, "1781", collectEvidence(archive, EntityRef{Event: "ev"}, "date").BestEvidence)
}

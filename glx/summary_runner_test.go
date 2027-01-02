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
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	glxlib "github.com/genealogix/glx/go-glx"
)

func newTestArchive() *glxlib.GLXFile {
	return &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-john": {
				Properties: map[string]any{
					"name": []any{
						map[string]any{
							"value":  "John Smith",
							"fields": map[string]any{"type": "birth", "given": "John", "surname": "Smith"},
						},
						map[string]any{
							"value":  "Johnny Smith",
							"fields": map[string]any{"type": "nickname"},
						},
					},
					"sex": "male",
				},
			},
			"person-jane": {
				Properties: map[string]any{
					"name": []any{
						map[string]any{
							"value":  "Jane Doe",
							"fields": map[string]any{"type": "birth"},
						},
						map[string]any{
							"value":  "Jane Smith",
							"fields": map[string]any{"type": "married"},
						},
					},
					"sex": "female",
				},
			},
			"person-child": {
				Properties: map[string]any{
					"name": "Alice Smith",
					"sex":  "female",
				},
			},
			"person-child2": {
				Properties: map[string]any{
					"name": "Bob Smith",
					"sex":  "male",
				},
			},
			"person-neighbor": {
				Properties: map[string]any{
					"name": "Sam Wilson",
				},
			},
		},
		Events: map[string]*glxlib.Event{
			"event-birth-john": {
				Type:         "birth",
				Date:         "1850-03-15",
				PlaceID:      "place-ny",
				Participants: []glxlib.Participant{{Person: "person-john"}},
			},
			"event-marriage": {
				Type:    "marriage",
				Date:    "1875",
				PlaceID: "place-boston",
				Participants: []glxlib.Participant{
					{Person: "person-john"},
					{Person: "person-jane"},
				},
			},
			"event-census": {
				Type:    "census",
				Date:    "1880",
				PlaceID: "place-boston",
				Participants: []glxlib.Participant{
					{Person: "person-john"},
					{Person: "person-jane"},
				},
			},
			"event-immigration": {
				Type:         "immigration",
				Date:         "1848",
				PlaceID:      "place-ny",
				Participants: []glxlib.Participant{{Person: "person-john"}},
			},
			"event-death-john": {
				Type:         "death",
				Date:         "1920-06-01",
				PlaceID:      "place-boston",
				Participants: []glxlib.Participant{{Person: "person-john"}},
			},
		},
		Relationships: map[string]*glxlib.Relationship{
			"rel-marriage": {
				Type: "marriage",
				Participants: []glxlib.Participant{
					{Person: "person-john"},
					{Person: "person-jane"},
				},
				StartEvent: "event-marriage",
			},
			"rel-parent-child-1": {
				Type: "parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-john", Role: "parent"},
					{Person: "person-jane", Role: "parent"},
					{Person: "person-child", Role: "child"},
				},
			},
			"rel-parent-child-2": {
				Type: "parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-john", Role: "parent"},
					{Person: "person-jane", Role: "parent"},
					{Person: "person-child2", Role: "child"},
				},
			},
			"rel-neighbor": {
				Type: "neighbor",
				Participants: []glxlib.Participant{
					{Person: "person-john"},
					{Person: "person-neighbor"},
				},
			},
		},
		Places: map[string]*glxlib.Place{
			"place-ny":     {Name: "New York, New York"},
			"place-boston": {Name: "Boston, Massachusetts"},
		},
	}
}

// ============================================================================
// findPersonByQuery tests
// ============================================================================

func TestFindPersonByQuery_ExactID(t *testing.T) {
	archive := newTestArchive()

	id, person, err := findPersonByQuery(archive, "person-john")
	require.NoError(t, err)
	assert.Equal(t, "person-john", id)
	assert.NotNil(t, person)
}

func TestFindPersonByQuery_NameSearch(t *testing.T) {
	archive := newTestArchive()

	id, _, err := findPersonByQuery(archive, "Alice")
	require.NoError(t, err)
	assert.Equal(t, "person-child", id)
}

func TestFindPersonByQuery_AlternateNameSearch(t *testing.T) {
	archive := newTestArchive()

	// "Johnny Smith" is a nickname variant of person-john
	id, _, err := findPersonByQuery(archive, "Johnny")
	require.NoError(t, err)
	assert.Equal(t, "person-john", id)
}

func TestFindPersonByQuery_NotFound(t *testing.T) {
	archive := newTestArchive()

	_, _, err := findPersonByQuery(archive, "Nonexistent Person")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no person found")
}

func TestFindPersonByQuery_Ambiguous(t *testing.T) {
	archive := newTestArchive()

	// "Smith" matches multiple persons
	_, _, err := findPersonByQuery(archive, "Smith")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "multiple persons match")
}

// ============================================================================
// extractAllNameVariants tests
// ============================================================================

func TestExtractAllNameVariants_TemporalList(t *testing.T) {
	person := &glxlib.Person{
		Properties: map[string]any{
			"name": []any{
				map[string]any{"value": "Jane Miller", "fields": map[string]any{"type": "birth"}},
				map[string]any{"value": "Jane Webb", "fields": map[string]any{"type": "married"}},
			},
		},
	}

	variants := extractAllNameVariants(person)
	require.Len(t, variants, 2)
	assert.Equal(t, "Jane Miller", variants[0].Value)
	assert.Equal(t, "birth", variants[0].NameType)
	assert.Equal(t, "Jane Webb", variants[1].Value)
	assert.Equal(t, "married", variants[1].NameType)
}

func TestExtractAllNameVariants_SimpleString(t *testing.T) {
	person := &glxlib.Person{
		Properties: map[string]any{"name": "John Smith"},
	}

	variants := extractAllNameVariants(person)
	require.Len(t, variants, 1)
	assert.Equal(t, "John Smith", variants[0].Value)
	assert.Empty(t, variants[0].NameType)
}

func TestExtractAllNameVariants_StructuredMap(t *testing.T) {
	person := &glxlib.Person{
		Properties: map[string]any{
			"name": map[string]any{
				"value":  "Jane Doe",
				"fields": map[string]any{"type": "birth"},
			},
		},
	}

	variants := extractAllNameVariants(person)
	require.Len(t, variants, 1)
	assert.Equal(t, "Jane Doe", variants[0].Value)
	assert.Equal(t, "birth", variants[0].NameType)
}

func TestExtractAllNameVariants_NoName(t *testing.T) {
	person := &glxlib.Person{
		Properties: map[string]any{"sex": "male"},
	}

	variants := extractAllNameVariants(person)
	assert.Nil(t, variants)
}

// ============================================================================
// Relationship finders tests
// ============================================================================

func TestFindSpouses(t *testing.T) {
	archive := newTestArchive()

	spouses := findSpouses("person-john", archive)
	require.Len(t, spouses, 1)
	assert.Equal(t, "person-jane", spouses[0].PersonID)
	assert.Equal(t, "Jane Doe", spouses[0].PersonName)
	assert.Equal(t, "1875", spouses[0].MarriageDate)
	assert.Equal(t, "Boston, Massachusetts", spouses[0].MarriagePlace)
}

func TestFindSpouses_None(t *testing.T) {
	archive := newTestArchive()

	spouses := findSpouses("person-neighbor", archive)
	assert.Empty(t, spouses)
}

// A marriage recorded only as an event — the shape `glx add event --type
// marriage --participant a:bride --participant b:groom` produces, and the one
// `glx add event --help` gives as an example — must still yield a spouse.
// Before #1275 findSpouses read relationships only, so summary printed
// "Spouse: (none)" for a marriage timeline happily displayed.
func TestFindSpouses_EventOnlyMarriage(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-a": {Properties: map[string]any{"name": "Anna Test", "sex": "female"}},
			"person-b": {Properties: map[string]any{"name": "Bernd Test", "sex": "male"}},
		},
		Relationships: map[string]*glxlib.Relationship{},
		Events: map[string]*glxlib.Event{
			"event-m": {
				Type:    "marriage",
				Date:    "1800-01-01",
				PlaceID: "place-berlin",
				Participants: []glxlib.Participant{
					{Person: "person-a", Role: "bride"},
					{Person: "person-b", Role: "groom"},
				},
			},
		},
		Places: map[string]*glxlib.Place{
			"place-berlin": {Name: "Berlin"},
		},
	}

	spouses := findSpouses("person-b", archive)
	require.Len(t, spouses, 1)
	assert.Equal(t, "person-a", spouses[0].PersonID)
	assert.Equal(t, "Anna Test", spouses[0].PersonName)
	assert.Equal(t, "1800-01-01", spouses[0].MarriageDate)
	assert.Equal(t, "Berlin", spouses[0].MarriagePlace)

	// The view from the other side must match.
	reverse := findSpouses("person-a", archive)
	require.Len(t, reverse, 1)
	assert.Equal(t, "person-b", reverse[0].PersonID)
}

// An archive that models the same marriage both ways must not list the spouse
// twice.
func TestFindSpouses_EventAndRelationshipNotDoubled(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-a": {Properties: map[string]any{"name": "Anna Test", "sex": "female"}},
			"person-b": {Properties: map[string]any{"name": "Bernd Test", "sex": "male"}},
		},
		Relationships: map[string]*glxlib.Relationship{
			"rel-m": {
				Type: "marriage",
				Participants: []glxlib.Participant{
					{Person: "person-a", Role: "spouse"},
					{Person: "person-b", Role: "spouse"},
				},
			},
		},
		Events: map[string]*glxlib.Event{
			"event-m": {
				Type: "marriage",
				Date: "1800-01-01",
				Participants: []glxlib.Participant{
					{Person: "person-a", Role: "bride"},
					{Person: "person-b", Role: "groom"},
				},
			},
		},
		Places: map[string]*glxlib.Place{},
	}

	spouses := findSpouses("person-b", archive)
	require.Len(t, spouses, 1)
	assert.Equal(t, "person-a", spouses[0].PersonID)
	assert.Equal(t, "1800-01-01", spouses[0].MarriageDate)
}

// Two marriages recorded as events sort chronologically alongside each other,
// and a single-participant marriage event yields no spouse at all.
func TestFindSpouses_EventOnlyOrderingAndSoleParticipant(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-mary": {Properties: map[string]any{"name": "Mary", "sex": "female"}},
			"person-a":    {Properties: map[string]any{"name": "Spouse A", "sex": "male"}},
			"person-b":    {Properties: map[string]any{"name": "Spouse B", "sex": "male"}},
		},
		Relationships: map[string]*glxlib.Relationship{},
		Events: map[string]*glxlib.Event{
			"event-second": {
				Type: "marriage",
				Date: "1880",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "bride"},
					{Person: "person-b", Role: "groom"},
				},
			},
			"event-first": {
				Type: "marriage",
				Date: "1870",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "bride"},
					{Person: "person-a", Role: "groom"},
				},
			},
			"event-alone": {
				Type: "marriage",
				Date: "1890",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "bride"},
				},
			},
		},
		Places: map[string]*glxlib.Place{},
	}

	spouses := findSpouses("person-mary", archive)
	require.Len(t, spouses, 2)
	assert.Equal(t, "person-a", spouses[0].PersonID, "1870 marriage should come first")
	assert.Equal(t, "person-b", spouses[1].PersonID, "1880 marriage should come second")
}

// A marriage event may name a participant that has no person entity in the
// archive — a dangling reference. The spouse is still listed, under its ID.
func TestFindSpouses_EventOnlyUnknownPerson(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-b": {Properties: map[string]any{"name": "Bernd Test", "sex": "male"}},
		},
		Relationships: map[string]*glxlib.Relationship{},
		Events: map[string]*glxlib.Event{
			"event-m": {
				Type: "marriage",
				Date: "1800-01-01",
				Participants: []glxlib.Participant{
					{Person: "person-missing", Role: "bride"},
					{Person: "person-b", Role: "groom"},
				},
			},
		},
		Places: map[string]*glxlib.Place{},
	}

	spouses := findSpouses("person-b", archive)
	require.Len(t, spouses, 1)
	assert.Equal(t, "person-missing", spouses[0].PersonID)
	assert.Equal(t, "person-missing", spouses[0].PersonName, "an unresolvable participant falls back to its ID")
}

// Events that record intent or paperwork rather than a union are not marriages.
func TestFindSpouses_NonUnionMarriageEventsIgnored(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-a": {Properties: map[string]any{"name": "Anna Test", "sex": "female"}},
			"person-b": {Properties: map[string]any{"name": "Bernd Test", "sex": "male"}},
		},
		Relationships: map[string]*glxlib.Relationship{},
		Events: map[string]*glxlib.Event{
			"event-banns": {
				Type: "marriage_banns",
				Date: "1799-12-01",
				Participants: []glxlib.Participant{
					{Person: "person-a", Role: "bride"},
					{Person: "person-b", Role: "groom"},
				},
			},
			"event-engagement": {
				Type: "engagement",
				Date: "1799-06-01",
				Participants: []glxlib.Participant{
					{Person: "person-a", Role: "principal"},
					{Person: "person-b", Role: "principal"},
				},
			},
		},
		Places: map[string]*glxlib.Place{},
	}

	assert.Empty(t, findSpouses("person-b", archive))
}

func TestFindParentIDs(t *testing.T) {
	archive := newTestArchive()

	parents := findParentIDs("person-child", archive)
	require.Len(t, parents, 2)
	assert.Contains(t, parents, "person-john")
	assert.Contains(t, parents, "person-jane")
}

func TestFindParentIDs_None(t *testing.T) {
	archive := newTestArchive()

	parents := findParentIDs("person-john", archive)
	assert.Empty(t, parents)
}

func TestFindSiblingIDs(t *testing.T) {
	archive := newTestArchive()

	siblings := findSiblingIDs("person-child", archive)
	require.Len(t, siblings, 1)
	assert.Equal(t, "person-child2", siblings[0])
}

func TestFindSiblingIDs_NoParents(t *testing.T) {
	siblings := findSiblingIDs("person-john", newTestArchive())
	assert.Empty(t, siblings)
}

func TestFindOtherRelationships(t *testing.T) {
	archive := newTestArchive()

	rels := findOtherRelationships("person-john", archive)
	require.Len(t, rels, 1)
	assert.Equal(t, "neighbor", rels[0].RelType)
	assert.Equal(t, "Sam Wilson", rels[0].OtherName)
}

// ============================================================================
// Event helpers tests
// ============================================================================

func TestFindEventForPerson(t *testing.T) {
	archive := newTestArchive()

	result := findEventForPerson(glxlib.NewEventEvidenceIndex(archive), "person-john", "birth", archive)
	assert.Equal(t, "March 15, 1850, New York, New York", result)
}

func TestFindEventForPerson_NotFound(t *testing.T) {
	archive := newTestArchive()

	result := findEventForPerson(glxlib.NewEventEvidenceIndex(archive), "person-john", "christening", archive)
	assert.Empty(t, result)
}

func TestFindMarriageEvent(t *testing.T) {
	archive := newTestArchive()

	date, place := findMarriageEvent(glxlib.NewEventEvidenceIndex(archive), "person-john", "person-jane", archive)
	assert.Equal(t, "1875", date)
	assert.Equal(t, "Boston, Massachusetts", place)
}

func TestResolvePlaceName(t *testing.T) {
	archive := newTestArchive()

	assert.Equal(t, "New York, New York", resolvePlaceName("place-ny", archive))
	assert.Equal(t, "place-unknown", resolvePlaceName("place-unknown", archive))
	assert.Empty(t, resolvePlaceName("", archive))
}

// ============================================================================
// Narrative helpers tests
// ============================================================================

func TestNarrativeDate(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"1850", "in 1850"},
		{"ABT 1850", "about 1850"},
		{"BEF 1920", "before 1920"},
		{"AFT 1880", "after 1880"},
		{"BET 1880 AND 1890", "between 1880 and 1890"},
		{"1863-06-18", "on June 18, 1863"},
		{"1850-03-15", "on March 15, 1850"},
		{"ABT 1863-06-18", "about June 18, 1863"},
		{"BEF 1920-01-01", "before January 1, 1920"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			assert.Equal(t, tt.want, narrativeDate(tt.input))
		})
	}
}

func TestFormatReadableDate(t *testing.T) {
	assert.Equal(t, "June 18, 1863", formatReadableDate("1863-06-18"))
	assert.Equal(t, "January 1, 1920", formatReadableDate("1920-01-01"))
	assert.Equal(t, "December 25, 1900", formatReadableDate("1900-12-25"))
	assert.Equal(t, "March 1850", formatReadableDate("1850-03"))
	assert.Equal(t, "1850", formatReadableDate("1850"))
	assert.Equal(t, "ABT 1850", formatReadableDate("ABT 1850"))
	assert.Equal(t, "February 29, 1600", formatReadableDate("1600-02-29"))
	// An impossible day stays raw rather than reading as a real date (#1373).
	assert.Equal(t, "1643-02-30", formatReadableDate("1643-02-30"))
	assert.Equal(t, "1643-02-30", displayDate("1643-02-30"))
}

func TestDisplayDate(t *testing.T) {
	assert.Equal(t, "(no date)", displayDate(""))
	assert.Equal(t, "(no date)", displayDate("   "))
	assert.Equal(t, "June 18, 1863", displayDate("1863-06-18"))
	assert.Equal(t, "ABT 1850", displayDate("ABT 1850"))
	assert.Equal(t, "1850", displayDate("1850"))
}

func TestFindSpouses_ChronologicalOrder(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-mary": {Properties: map[string]any{"name": "Mary Green", "sex": "female"}},
			"person-dan":  {Properties: map[string]any{"name": "Daniel Lane", "sex": "male"}},
			"person-john": {Properties: map[string]any{"name": "John Babcock", "sex": "male"}},
		},
		Relationships: map[string]*glxlib.Relationship{
			"rel-marriage-babcock": {
				Type:       "marriage",
				StartEvent: "event-marriage-babcock",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-john", Role: "spouse"},
				},
			},
			"rel-marriage-lane": {
				Type: "marriage",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-dan", Role: "spouse"},
				},
			},
		},
		Events: map[string]*glxlib.Event{
			"event-marriage-babcock": {
				Type: "marriage",
				Date: "1863-06-18",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-john", Role: "spouse"},
				},
			},
			"event-marriage-lane": {
				Type: "marriage",
				Date: "1850",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-dan", Role: "spouse"},
				},
			},
		},
		Places: map[string]*glxlib.Place{},
	}

	spouses := findSpouses("person-mary", archive)
	require.Len(t, spouses, 2)
	// Daniel Lane (1850) should come before John Babcock (1863)
	assert.Equal(t, "person-dan", spouses[0].PersonID, "first spouse should be Daniel Lane (married ~1850)")
	assert.Equal(t, "person-john", spouses[1].PersonID, "second spouse should be John Babcock (married 1863)")
}

func TestFindSpouses_SameYearDifferentMonths(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-mary": {Properties: map[string]any{"name": "Mary", "sex": "female"}},
			"person-a":    {Properties: map[string]any{"name": "Spouse A", "sex": "male"}},
			"person-b":    {Properties: map[string]any{"name": "Spouse B", "sex": "male"}},
		},
		Relationships: map[string]*glxlib.Relationship{
			"rel-b": {
				Type:       "marriage",
				StartEvent: "event-marriage-b",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-b", Role: "spouse"},
				},
			},
			"rel-a": {
				Type:       "marriage",
				StartEvent: "event-marriage-a",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-a", Role: "spouse"},
				},
			},
		},
		Events: map[string]*glxlib.Event{
			"event-marriage-a": {
				Type: "marriage",
				Date: "1863-01-15",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-a", Role: "spouse"},
				},
			},
			"event-marriage-b": {
				Type: "marriage",
				Date: "1863-12-25",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-b", Role: "spouse"},
				},
			},
		},
		Places: map[string]*glxlib.Place{},
	}

	spouses := findSpouses("person-mary", archive)
	require.Len(t, spouses, 2)
	// Jan 1863 should come before Dec 1863
	assert.Equal(t, "person-a", spouses[0].PersonID, "Jan marriage should come first")
	assert.Equal(t, "person-b", spouses[1].PersonID, "Dec marriage should come second")
}

func TestFindSpouses_UndatedLast(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-mary": {Properties: map[string]any{"name": "Mary", "sex": "female"}},
			"person-a":    {Properties: map[string]any{"name": "Spouse A", "sex": "male"}},
			"person-b":    {Properties: map[string]any{"name": "Spouse B", "sex": "male"}},
		},
		Relationships: map[string]*glxlib.Relationship{
			"rel-a": {
				Type: "marriage",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-a", Role: "spouse"},
				},
			},
			"rel-b": {
				Type:       "marriage",
				StartEvent: "event-marriage-b",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-b", Role: "spouse"},
				},
			},
		},
		Events: map[string]*glxlib.Event{
			"event-marriage-b": {
				Type: "marriage",
				Date: "1870",
				Participants: []glxlib.Participant{
					{Person: "person-mary", Role: "spouse"},
					{Person: "person-b", Role: "spouse"},
				},
			},
		},
		Places: map[string]*glxlib.Place{},
	}

	spouses := findSpouses("person-mary", archive)
	require.Len(t, spouses, 2)
	// Dated (Spouse B, 1870) should come before undated (Spouse A)
	assert.Equal(t, "person-b", spouses[0].PersonID, "dated spouse should come first")
	assert.Equal(t, "person-a", spouses[1].PersonID, "undated spouse should come last")
}

func TestPronounFor(t *testing.T) {
	male := &glxlib.Person{Properties: map[string]any{"sex": "male"}}
	female := &glxlib.Person{Properties: map[string]any{"sex": "female"}}
	unknown := &glxlib.Person{Properties: map[string]any{}}

	subj, poss := pronounFor(male)
	assert.Equal(t, "He", subj)
	assert.Equal(t, "his", poss)

	subj, poss = pronounFor(female)
	assert.Equal(t, "She", subj)
	assert.Equal(t, "her", poss)

	subj, poss = pronounFor(unknown)
	assert.Equal(t, "They", subj)
	assert.Equal(t, "their", poss)
}

// TestPronounFor_IdentityTrumpsSex locks in the load-bearing contract of the
// two-field split: when self-identified `gender` is present, it wins over
// recorded `sex` for pronoun selection. Pronouns are an identity concern.
func TestPronounFor_IdentityTrumpsSex(t *testing.T) {
	// Nonbinary identity with male-recorded sex should fall through to they/their.
	nonbinary := &glxlib.Person{Properties: map[string]any{
		"sex":    "male",
		"gender": "nonbinary",
	}}
	subj, poss := pronounFor(nonbinary)
	assert.Equal(t, "They", subj)
	assert.Equal(t, "their", poss)

	// Female identity with male-recorded sex (e.g., a trans woman) uses she/her.
	transFemale := &glxlib.Person{Properties: map[string]any{
		"sex":    "male",
		"gender": "female",
	}}
	subj, poss = pronounFor(transFemale)
	assert.Equal(t, "She", subj)
	assert.Equal(t, "her", poss)

	// Male identity with female-recorded sex uses he/his.
	transMale := &glxlib.Person{Properties: map[string]any{
		"sex":    "female",
		"gender": "male",
	}}
	subj, poss = pronounFor(transMale)
	assert.Equal(t, "He", subj)
	assert.Equal(t, "his", poss)

	// `gender: other` is identity-only with no he/she mapping → they/their.
	other := &glxlib.Person{Properties: map[string]any{
		"sex":    "female",
		"gender": "other",
	}}
	subj, poss = pronounFor(other)
	assert.Equal(t, "They", subj)
	assert.Equal(t, "their", poss)
}

// TestPronounFor_LegacyGenderFallback covers the pre-split archive shape:
// a person with only `gender: male/female` (no `sex` yet) should still get
// gendered pronouns. The pronounFor helper reads gender first, so this works
// naturally — lock it in.
func TestPronounFor_LegacyGenderFallback(t *testing.T) {
	legacyMale := &glxlib.Person{Properties: map[string]any{"gender": "male"}}
	subj, poss := pronounFor(legacyMale)
	assert.Equal(t, "He", subj)
	assert.Equal(t, "his", poss)

	legacyFemale := &glxlib.Person{Properties: map[string]any{"gender": "female"}}
	subj, poss = pronounFor(legacyFemale)
	assert.Equal(t, "She", subj)
	assert.Equal(t, "her", poss)
}

// TestPronounFor_TemporalShapes covers the round-6 Copilot catch: `sex` and
// `gender` are both `temporal: true`, so pronounFor must extract the scalar
// from map/list shapes. Before the fix, fmt.Sprint produced strings like
// "map[date:1850 value:male]" that never matched male/female and silently
// fell through to they/their.
func TestPronounFor_TemporalShapes(t *testing.T) {
	// Temporal map on gender → identity wins.
	temporalGenderMap := &glxlib.Person{Properties: map[string]any{
		"gender": map[string]any{"value": "male", "date": "2020"},
	}}
	subj, poss := pronounFor(temporalGenderMap)
	assert.Equal(t, "He", subj)
	assert.Equal(t, "his", poss)

	// Temporal list on sex, no gender → sex fallback picks first entry.
	temporalSexList := &glxlib.Person{Properties: map[string]any{
		"sex": []any{
			map[string]any{"value": "female", "date": "1850"},
			map[string]any{"value": "male", "date": "1860"},
		},
	}}
	subj, poss = pronounFor(temporalSexList)
	assert.Equal(t, "She", subj)
	assert.Equal(t, "her", poss)

	// Temporal gender:nonbinary → they/their.
	temporalNonbinary := &glxlib.Person{Properties: map[string]any{
		"sex":    "male",
		"gender": map[string]any{"value": "nonbinary"},
	}}
	subj, poss = pronounFor(temporalNonbinary)
	assert.Equal(t, "They", subj)
	assert.Equal(t, "their", poss)
}

func TestJoinNames(t *testing.T) {
	assert.Empty(t, joinNames(nil))
	assert.Equal(t, "Alice", joinNames([]string{"Alice"}))
	assert.Equal(t, "Alice and Bob", joinNames([]string{"Alice", "Bob"}))
	assert.Equal(t, "Alice, Bob, and Carol", joinNames([]string{"Alice", "Bob", "Carol"}))
}

func TestGenerateLifeHistory(t *testing.T) {
	archive := newTestArchive()

	history := generateLifeHistory("person-john", archive.Persons["person-john"], archive)
	assert.Contains(t, history, "John Smith was born")
	assert.Contains(t, history, "New York")
	assert.Contains(t, history, "married Jane Doe")
	assert.Contains(t, history, "died")
}

func TestGenerateLifeHistory_IncludesChildren(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-jane":     {Properties: map[string]any{"name": "Jane Miller", "sex": "female"}},
			"person-harriett": {Properties: map[string]any{"name": "Harriett Webb"}},
			"person-elijah":   {Properties: map[string]any{"name": "Elijah Webb"}},
			"person-mary":     {Properties: map[string]any{"name": "Mary Ellen Webb"}},
		},
		Relationships: map[string]*glxlib.Relationship{
			"rel-child-1": {
				Type: "parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-jane", Role: "parent"},
					{Person: "person-harriett", Role: "child"},
				},
			},
			"rel-child-2": {
				Type: "parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-jane", Role: "parent"},
					{Person: "person-elijah", Role: "child"},
				},
			},
			"rel-child-3": {
				Type: "parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-jane", Role: "parent"},
					{Person: "person-mary", Role: "child"},
				},
			},
		},
		Events: map[string]*glxlib.Event{
			"event-birth-jane":     {Type: "birth", Date: "ABT 1832", Participants: []glxlib.Participant{{Person: "person-jane", Role: "principal"}}},
			"event-death-jane":     {Type: "death", Date: "1941-04-17", Participants: []glxlib.Participant{{Person: "person-jane", Role: "principal"}}},
			"event-birth-harriett": {Type: "birth", Date: "1852", Participants: []glxlib.Participant{{Person: "person-harriett", Role: "principal"}}},
			"event-birth-elijah":   {Type: "birth", Date: "1856", Participants: []glxlib.Participant{{Person: "person-elijah", Role: "principal"}}},
			"event-birth-mary":     {Type: "birth", Date: "1858", Participants: []glxlib.Participant{{Person: "person-mary", Role: "principal"}}},
		},
		Places: map[string]*glxlib.Place{},
	}

	history := generateLifeHistory("person-jane", archive.Persons["person-jane"], archive)
	assert.Contains(t, history, "three children")
	assert.Contains(t, history, "Harriett")
	assert.Contains(t, history, "Elijah")
	assert.Contains(t, history, "Mary")
}

func TestFindChildIDs(t *testing.T) {
	archive := newTestArchive()
	children := findChildIDs("person-john", archive)
	assert.Contains(t, children, "person-child")
	assert.Contains(t, children, "person-child2")
}

func TestNumberWord(t *testing.T) {
	assert.Equal(t, "one", numberWord(1))
	assert.Equal(t, "five", numberWord(5))
	assert.Equal(t, "twelve", numberWord(12))
	assert.Equal(t, "13", numberWord(13))
}

// ============================================================================
// Display helpers tests
// ============================================================================

func TestFormatNameType(t *testing.T) {
	assert.Equal(t, "Birth Name", formatNameType("birth"))
	assert.Equal(t, "Married Name", formatNameType("married"))
	assert.Equal(t, "Maiden Name", formatNameType("maiden"))
	assert.Equal(t, "As Recorded", formatNameType("as_recorded"))
	assert.Equal(t, "Also Known As", formatNameType("aka"))
	assert.Equal(t, "Nickname", formatNameType("nickname"))
}

func TestSnakeCaseToTitle(t *testing.T) {
	assert.Equal(t, "Bar Mitzvah", snakeCaseToTitle("bar_mitzvah"))
	assert.Equal(t, "Military Service", snakeCaseToTitle("military_service"))
	assert.Equal(t, "Census", snakeCaseToTitle("census"))
	assert.Empty(t, snakeCaseToTitle(""))
}

func TestDisplayOrDash(t *testing.T) {
	assert.Equal(t, "—", displayOrDash(""))
	assert.Equal(t, "hello", displayOrDash("hello"))
}

func TestSectionHeader(t *testing.T) {
	header := sectionHeader("Test")
	assert.Contains(t, header, "── Test ")
	assert.Contains(t, header, "───")
}

// ============================================================================
// Integration test
// ============================================================================

func TestShowSummary_Integration(t *testing.T) {
	// Capture stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	err := showSummary("../docs/examples/complete-family", "John")

	w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	io.Copy(&buf, r)
	output := buf.String()

	require.NoError(t, err)
	assert.Contains(t, output, "===")
	assert.Contains(t, output, "Name:")
	assert.Contains(t, output, "Vital Events")
}

func TestShowSummary_NotFound(t *testing.T) {
	err := showSummary("../docs/examples/complete-family", "ZZZ_NONEXISTENT_ZZZ")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no person found")
}

// ============================================================================
// Place-reference property resolution (issue #897)
// ============================================================================

// residenceArchive builds a minimal archive with a person carrying the given
// residence property value, the referenced place entities, and a vocabulary
// that declares residence as a place reference (mirroring a vocab-merged load).
func residenceArchive(residence any) *glxlib.GLXFile {
	return &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-johannes": {Properties: map[string]any{"residence": residence}},
		},
		Places: map[string]*glxlib.Place{
			"place-pohlgoens": {Name: "Pohl-Göns"},
			"place-leeds":     {Name: "Leeds"},
		},
		PersonProperties: map[string]*glxlib.PropertyDefinition{
			"residence": {ReferenceType: "places"},
		},
	}
}

func TestPrintLifeEventsSection_ResidenceResolvesPlaceName(t *testing.T) {
	archive := residenceArchive("place-pohlgoens")

	out := captureStdout(t, func() {
		printLifeEventsSection("person-johannes", archive.Persons["person-johannes"], archive)
	})

	assert.Contains(t, out, "Residence:")
	assert.Contains(t, out, "Pohl-Göns")
	assert.NotContains(t, out, "place-pohlgoens")
}

func TestPrintLifeEventsSection_ResidenceTemporalList(t *testing.T) {
	archive := residenceArchive([]any{
		map[string]any{"value": "place-pohlgoens", "date": "1813"},
		map[string]any{"value": "place-leeds", "date": "1850"},
	})

	out := captureStdout(t, func() {
		printLifeEventsSection("person-johannes", archive.Persons["person-johannes"], archive)
	})

	// Each entry resolves to its place name and keeps the temporal "(date)" annotation.
	assert.Contains(t, out, "Pohl-Göns (1813)")
	assert.Contains(t, out, "Leeds (1850)")
	assert.NotContains(t, out, "place-pohlgoens")
	assert.NotContains(t, out, "place-leeds")
}

func TestPrintLifeEventsSection_ResidenceSingleMap(t *testing.T) {
	// Single {value, date} map shape (not wrapped in a list).
	archive := residenceArchive(map[string]any{"value": "place-pohlgoens", "date": "1850"})

	out := captureStdout(t, func() {
		printLifeEventsSection("person-johannes", archive.Persons["person-johannes"], archive)
	})

	assert.Contains(t, out, "Pohl-Göns")
	assert.NotContains(t, out, "place-pohlgoens")
}

func TestPrintLifeEventsSection_ResidenceMissingPlaceFallsBackToID(t *testing.T) {
	archive := residenceArchive("place-unknown")

	out := captureStdout(t, func() {
		printLifeEventsSection("person-johannes", archive.Persons["person-johannes"], archive)
	})

	// resolvePlaceName returns the raw ID when the referenced place is absent.
	assert.Contains(t, out, "place-unknown")
}

// TestPrintLifeEventsSection_NonPlacePropertyNotResolved proves the resolution
// is vocabulary-driven, not a value-shape heuristic: a non-place property whose
// value happens to equal a real place ID is still shown verbatim.
func TestPrintLifeEventsSection_NonPlacePropertyNotResolved(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-johannes": {Properties: map[string]any{"occupation": "place-pohlgoens"}},
		},
		Places: map[string]*glxlib.Place{
			"place-pohlgoens": {Name: "Pohl-Göns"},
		},
		PersonProperties: map[string]*glxlib.PropertyDefinition{
			"occupation": {ValueType: "string"},
		},
	}

	out := captureStdout(t, func() {
		printLifeEventsSection("person-johannes", archive.Persons["person-johannes"], archive)
	})

	assert.Contains(t, out, "place-pohlgoens")
	assert.NotContains(t, out, "Pohl-Göns")
}

// TestPrintLifeEventsSection_ResidenceNoVocab covers an archive whose vocabulary
// wasn't loaded (nil PersonProperties): residence is shown verbatim without
// panicking on the nil-map lookup.
func TestPrintLifeEventsSection_ResidenceNoVocab(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-johannes": {Properties: map[string]any{"residence": "place-pohlgoens"}},
		},
		Places: map[string]*glxlib.Place{
			"place-pohlgoens": {Name: "Pohl-Göns"},
		},
	}

	out := captureStdout(t, func() {
		printLifeEventsSection("person-johannes", archive.Persons["person-johannes"], archive)
	})

	assert.Contains(t, out, "place-pohlgoens")
}

func TestIsPlaceReferenceProperty(t *testing.T) {
	archive := &glxlib.GLXFile{
		PersonProperties: map[string]*glxlib.PropertyDefinition{
			"residence":  {ReferenceType: "places"},
			"occupation": {ValueType: "string"},
		},
	}

	assert.True(t, isPlaceReferenceProperty("residence", archive))
	assert.False(t, isPlaceReferenceProperty("occupation", archive))
	assert.False(t, isPlaceReferenceProperty("unknown", archive))

	// Nil vocabulary map must not panic.
	assert.False(t, isPlaceReferenceProperty("residence", &glxlib.GLXFile{}))
}

// TestShowSummary_SingleFileResolvesResidence exercises loadArchiveForSummary's
// single-file path: standard vocabularies are merged on load, so the residence
// place reference resolves the same as in a directory archive (issue #897).
func TestShowSummary_SingleFileResolvesResidence(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "archive.glx")
	content := `persons:
  person-johannes-schepp:
    properties:
      name: "Johannes Schepp"
      residence: place-pohlgoens
places:
  place-pohlgoens:
    name: "Pohl-Göns"
    type: town
`
	require.NoError(t, os.WriteFile(archivePath, []byte(content), 0o644))

	out := captureStdout(t, func() {
		require.NoError(t, showSummary(archivePath, "person-johannes-schepp"))
	})

	assert.Contains(t, out, "Pohl-Göns")
	assert.NotContains(t, out, "place-pohlgoens")
}

// TestLoadArchiveForSummary_SingleFileReadError covers the error path of the
// single-file branch: a file that exists (so os.Stat succeeds) but holds
// invalid YAML, so readSingleFileArchive fails and the error propagates.
func TestLoadArchiveForSummary_SingleFileReadError(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "archive.glx")
	require.NoError(t, os.WriteFile(bad, []byte("persons: [unterminated\n"), 0o644))

	_, err := loadArchiveForRead(SystemIOStreams(), bad)
	require.Error(t, err)
}

// Only the couple of a marriage event are each other's spouses. The bride's
// father (role parent) is not a spouse of either, and has none himself; a
// husband named as spouse on his wife's death did not die that day (#1362).
func TestSummary_MarriageEventNonCoupleParticipants(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"p-groom":  {Properties: map[string]any{"name": "Johann Groom", "sex": "male"}},
			"p-bride":  {Properties: map[string]any{"name": "Anna Bride", "sex": "female"}},
			"p-father": {Properties: map[string]any{"name": "Woerner Bride", "sex": "male"}},
		},
		Relationships: map[string]*glxlib.Relationship{},
		Events: map[string]*glxlib.Event{
			"ev-marr": {
				Type: "marriage", Date: "1644-02-26",
				Participants: []glxlib.Participant{
					{Person: "p-groom", Role: "groom"},
					{Person: "p-bride", Role: "bride"},
					{Person: "p-father", Role: "parent"},
				},
			},
			"ev-death-bride": {
				Type: "death", Date: "1688-05-04",
				Participants: []glxlib.Participant{
					{Person: "p-bride", Role: "principal"},
					{Person: "p-groom", Role: "spouse"},
				},
			},
			"ev-death-groom": {
				Type: "death", Date: "1689-12-27",
				Participants: []glxlib.Participant{{Person: "p-groom", Role: "principal"}},
			},
		},
		Places: map[string]*glxlib.Place{},
	}

	spouses := findSpouses("p-groom", archive)
	require.Len(t, spouses, 1)
	assert.Equal(t, "p-bride", spouses[0].PersonID)
	assert.Equal(t, "1644-02-26", spouses[0].MarriageDate)
	assert.Empty(t, findSpouses("p-father", archive))

	date, _ := findMarriageEvent(glxlib.NewEventEvidenceIndex(archive), "p-groom", "p-father", archive)
	assert.Empty(t, date)

	history := generateLifeHistory("p-groom", archive.Persons["p-groom"], archive)
	assert.Contains(t, history, "He married Anna Bride on February 26, 1644.")
	assert.NotContains(t, history, "Woerner")
	assert.Contains(t, history, "He died on December 27, 1689.")
	assert.NotContains(t, history, "1688")
}

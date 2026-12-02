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
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseAge(t *testing.T) {
	cases := map[string]Age{
		"80y 5m 14d": {Years: 80, Months: 5, Days: 14, Unit: AgeUnitDay},
		"80y":        {Years: 80},
		"80":         {Years: 80},
		"3m":         {Months: 3, Unit: AgeUnitMonth},
		"2w":         {Days: 14, Unit: AgeUnitDay},
		"> 21y":      {Years: 21, Greater: true},
		"< 1y":       {Years: 1, Less: true},
		"about 80":   {Years: 80, Approximate: true},
		"ABT 60y":    {Years: 60, Approximate: true},
	}
	for in, want := range cases {
		got, ok := ParseAge(in)
		require.True(t, ok, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"", "CHILD", "stillborn", "80 years", "y"} {
		_, ok := ParseAge(in)
		assert.False(t, ok, in)
	}
	age, _ := ParseAge("80y 5m 14d")
	assert.Equal(t, "80y 5m 14d", age.String())
}

func TestAddAgeClampsToMonthEnd(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	// 31 January plus five months is 30 June, then fourteen days: 14 July.
	assert.Equal(t, day(1774, time.July, 14), addAge(day(1694, time.January, 31), 80, 5, 14))
	assert.Equal(t, day(1693, time.February, 28), addAge(day(1694, time.March, 31), -1, -1, 0))
}

func TestDateWindowConvertsJulian(t *testing.T) {
	w, ok := dateWindow("JULIAN 1694-01-21")
	require.True(t, ok)
	assert.Equal(t, "1694-01-31", isoDay(w.first))
	assert.Equal(t, w.first, w.last)
	_, ok = dateWindow("BEF 1700")
	assert.False(t, ok, "an open date has no window")
}

func TestDateValueWithin(t *testing.T) {
	opts := ComparisonOptions{}
	assert.True(t, DateValueWithin("1697-07-17", "BEF 1697-07-18", opts))
	assert.False(t, DateValueWithin("1697-07-18", "BEF 1697-07-18", opts))
	assert.False(t, DateValueWithin("1697-07-20", "BEF 1697-07-18", opts))
	assert.True(t, DateValueWithin("BET 1676-11-12 AND 1676-11-26", "1676", opts))
	assert.False(t, DateValueWithin("1676", "1676", opts))
	assert.False(t, DateValueWithin("1676", "BET 1676-11-12 AND 1676-11-26", opts))
	assert.True(t, DateValueWithin("JULIAN 1645-10-12", "1645-10", opts), "compared on one day axis")
	assert.False(t, DateValueWithin("JULIAN 1645-10-12", "1645-10-22", opts), "the same day in two calendars is equal, not within")
	assert.False(t, DateValueWithin("not a date", "1676", opts))
}

func TestCalendarEquivalentDates(t *testing.T) {
	assert.True(t, calendarEquivalentDates("JULIAN 1645-10-12", "1645-10-22"))
	assert.False(t, calendarEquivalentDates("1645-10-22", "1645-10-22"), "one calendar")
	assert.False(t, calendarEquivalentDates("JULIAN 1645-10-12", "1645-10-23"))
	assert.False(t, calendarEquivalentDates("JULIAN ABT 1645", "1645"))
}

func TestCensusAgeFromBoundedBirth(t *testing.T) {
	us := censusSchedulesByCountry[CensusCountryUnitedStates]
	before := censusBirthOf("BEF 1765")
	assert.Equal(t, censusBirth{year: 1765, bound: censusAgeAtLeast}, before)
	assert.Equal(t, "1790 US Census (age 25 or over)", us.coverageLabel(1790, 25, before.bound))
	assert.Equal(t, "age under 25", censusAgeText(25, censusBirthOf("AFT 1765").bound))
	assert.Equal(t, "1790 US Census (age ~25)", us.CoverageLabel(1790, 25))

	rec := CoverageRecord{}
	setCensusPriority(&rec, CensusYearNote{}, 25, censusAgeAtLeast)
	assert.Equal(t, severityHigh, rec.Priority)
	assert.NotContains(t, rec.Description, "parents' household", "a man at least 25 is not looked for in his parents' household")
}

func TestOpenDateBound(t *testing.T) {
	for _, v := range []string{"BEF 1765", "AFT 1812-11-24", "FROM 1800", "TO 1802", "JULIAN BEF 1700"} {
		assert.True(t, openDateBound(v), v)
	}
	for _, v := range []string{"1765", "ABT 1765", "BET 1760 AND 1765", "", "nonsense"} {
		assert.False(t, openDateBound(v), v)
	}
}

func TestRelationshipExistenceAssertion(t *testing.T) {
	archive := &GLXFile{Relationships: map[string]*Relationship{"r": {Type: RelationshipTypeMarriage}}}
	is := func(property, value string) bool {
		return relationshipExistenceAssertion(&Assertion{Subject: EntityRef{Relationship: "r"}, Property: property, Value: value}, archive)
	}
	assert.True(t, is("exists", "true"))
	assert.True(t, is("Exists", "YES"))
	assert.False(t, is("exists", "false"))
	assert.True(t, is("type", "marriage"))
	assert.False(t, is("type", "partner"))
	assert.False(t, is("date", "1800"))
}

func TestConcludedPersonProperties(t *testing.T) {
	archive := &GLXFile{
		Persons: map[string]*Person{
			"p": {Properties: map[string]any{"name": "Hans", "religion": "Lutheran"}},
		},
		PersonProperties: map[string]*PropertyDefinition{"occupation": {Temporal: new(true)}},
		Assertions: map[string]*Assertion{
			"a-occ":      {Subject: EntityRef{Person: "p"}, Property: "occupation", Value: "Brewer", Status: "proven", Date: "FROM 1740 TO 1774"},
			"a-office":   {Subject: EntityRef{Person: "p"}, Property: "occupation", Value: "Kirchenältester", Status: "probable", Date: "1762-01-31"},
			"a-guess":    {Subject: EntityRef{Person: "p"}, Property: "nickname", Value: "der Alte", Status: "speculative"},
			"a-carried":  {Subject: EntityRef{Person: "p"}, Property: "religion", Value: "Reformed", Status: "proven"},
			"a-vital":    {Subject: EntityRef{Person: "p"}, Property: DeprecatedPropertyBornOn, Value: "1700", Status: "proven"},
			"a-title-1":  {Subject: EntityRef{Person: "p"}, Property: "title", Value: "Schultheiß", Status: "proven"},
			"a-title-2":  {Subject: EntityRef{Person: "p"}, Property: "title", Value: "Greve", Status: "proven"},
			"a-disprove": {Subject: EntityRef{Person: "p"}, Property: "caste", Value: "x", Status: "disproven"},
		},
	}
	got := ConcludedPersonProperties(archive, "p")
	require.Len(t, got, 2, "only the temporal occupation: the carried, speculative, disproven, vital and rival single values are left out")
	assert.Equal(t, ConcludedProperty{Property: "occupation", Value: "Brewer", Date: "FROM 1740 TO 1774", Status: ProofStatusProven, AssertionIDs: []string{"a-occ"}}, got[0])
	assert.Equal(t, "Kirchenältester", got[1].Value)
	assert.Equal(t, ProofStatusProbable, got[1].Status)

	with := WithConcludedPersonProperties(archive)
	assert.NotContains(t, archive.Persons["p"].Properties, "occupation", "the archive passed in is not modified")
	assert.Equal(t, []any{
		map[string]any{"value": "Brewer", "date": "FROM 1740 TO 1774"},
		map[string]any{"value": "Kirchenältester", "date": "1762-01-31"},
	}, with.Persons["p"].Properties["occupation"])

	single := &GLXFile{
		Persons:    map[string]*Person{"p": {}},
		Assertions: map[string]*Assertion{"a": {Subject: EntityRef{Person: "p"}, Property: "occupation", Value: "Brewer", Status: "proven"}},
	}
	assert.Equal(t, "Brewer", WithConcludedPersonProperties(single).Persons["p"].Properties["occupation"])
}

func TestDerivedVitals(t *testing.T) {
	burialAt := func(age string) *Event {
		return &Event{Type: EventTypeBurial, Date: "1774-07-17", Participants: []Participant{{Person: "p", Role: ParticipantRolePrincipal, Properties: map[string]any{ParticipantPropertyAgeAtEvent: age}}}}
	}
	archive := &GLXFile{
		Persons: map[string]*Person{"p": {}},
		Events: map[string]*Event{
			"bapt": {Type: EventTypeBaptism, Date: "JULIAN 1694-01-21", Participants: []Participant{{Person: "p", Role: ParticipantRolePrincipal}}},
			"bur":  burialAt("80y 5m 14d"),
		},
	}
	birth, death := DerivedVitals(archive, "p")
	assert.Nil(t, birth, "a baptism is recorded")
	require.NotNil(t, death)
	assert.Equal(t, &DerivedVital{Date: "1774-07-14", OnOrBefore: true, Basis: "aged 80y 5m 14d at burial on 1774-07-17, counted from baptism"}, death)
	assert.Empty(t, AgeAtEventConflicts(archive, "p"), "the death came days before the burial")

	archive.Events["bur"] = burialAt("60y")
	conflicts := AgeAtEventConflicts(archive, "p")
	require.Len(t, conflicts, 1)
	assert.Equal(t, "baptism", conflicts[0].Against)

	noBirth := &GLXFile{Persons: map[string]*Person{"p": {}}, Events: map[string]*Event{"bur": burialAt("80y")}}
	birth, death = DerivedVitals(noBirth, "p")
	assert.Nil(t, death, "nothing to count the age from")
	require.NotNil(t, birth)
	assert.Equal(t, "BET 1693-06-17 AND 1694-07-17", birth.Date)
}

func TestPlaceLabelPathAt(t *testing.T) {
	c := &Place{Name: "County C"}
	c.SetParentHistory([]PlaceParentPeriod{{Value: "a", Date: "TO 1816"}, {Value: "b", Date: "FROM 1816"}})
	archive := &GLXFile{Places: map[string]*Place{"a": {Name: "Territory A"}, "b": {Name: "State B"}, "c": c}}

	assert.Equal(t, []string{"c"}, archive.PlacePathAt("c", "1816-10-21"), "proof keeps the doubt")
	assert.Equal(t, []string{"c", "b"}, archive.PlaceLabelPathAt("c", "1816-10-21"), "a label takes the later period")
	assert.Equal(t, []string{"c", "b"}, archive.PlaceLabelPathAt("c", "BEF 1820-05-09"))
	assert.Equal(t, []string{"c", "a"}, archive.PlaceLabelPathAt("c", "1815-06-01"))
	assert.Equal(t, []string{"c"}, archive.PlaceLabelPathAt("c", "BET 1800 AND 1830"), "a long span keeps the doubt")
}

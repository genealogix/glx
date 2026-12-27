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

func intPtr(v int) *int { return &v }

func TestBuildCensusEntities_Minimal(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane", Age: intPtr(30), Sex: "male"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)

	// Should create: 1 place, 1 source, 1 citation, 2 events (census + birth), 1 person
	assert.Len(t, result.Place, 1)
	assert.Len(t, result.Source, 1)
	assert.Len(t, result.Citation, 1)
	assert.Len(t, result.Event, 2)
	assert.Len(t, result.Persons, 1)
	assert.Len(t, result.NewPersonIDs, 1)
	assert.Empty(t, result.MatchedIDs)

	// Check person
	person := result.Persons[result.NewPersonIDs[0]]
	require.NotNil(t, person)
	assert.Equal(t, "Daniel Lane", person.Properties[PersonPropertyName])
	assert.Equal(t, "male", person.Properties[PersonPropertySex])

	// Check event
	event := result.Event[result.EventID]
	require.NotNil(t, event)
	assert.Equal(t, EventTypeCensus, event.Type)
	assert.Equal(t, "1860 Census — Lane Household", event.Title)
	assert.Equal(t, DateString("1860"), event.Date)
	assert.Len(t, event.Participants, 1)
	assert.Equal(t, "subject", event.Participants[0].Role)

	// Check assertions exist
	assert.NotEmpty(t, result.Assertions)
}

func TestBuildCensusEntities_MultipleMembers(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1870,
			Date:     "1870-06-15",
			Location: CensusLocation{Place: "Sumter County, Florida"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "William Clark", Age: intPtr(45), Sex: "male", Occupation: "Farmer", Birthplace: "Virginia"},
					{Name: "Mary Clark", Age: intPtr(38), Sex: "female", Birthplace: "Virginia"},
					{Name: "John Clark", Age: intPtr(12), Sex: "male", Birthplace: "Florida"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)

	assert.Len(t, result.Persons, 3)
	assert.Len(t, result.NewPersonIDs, 3)
	assert.Len(t, result.Event[result.EventID].Participants, 3)

	// Check date uses the specific date
	event := result.Event[result.EventID]
	assert.Equal(t, DateString("1870-06-15"), event.Date)
}

func TestBuildCensusEntities_ExistingPerson(t *testing.T) {
	existing := &GLXFile{
		Persons: map[string]*Person{
			"person-daniel-lane": {
				Properties: map[string]any{
					PersonPropertyName: "Daniel Lane",
				},
			},
		},
	}

	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane", PersonID: "person-daniel-lane"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, existing)
	require.NoError(t, err)

	assert.Empty(t, result.Persons, "should not create new person for existing ID")
	assert.Empty(t, result.NewPersonIDs)
	assert.Equal(t, []string{"person-daniel-lane"}, result.MatchedIDs)
}

func TestBuildCensusEntities_ExistingPlace(t *testing.T) {
	existing := &GLXFile{
		Places: map[string]*Place{
			"place-marion-county-florida": {
				Name: "Marion County, Florida",
			},
		},
	}

	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, existing)
	require.NoError(t, err)

	assert.Empty(t, result.Place, "should not create new place if existing matches")
	assert.Equal(t, "place-marion-county-florida", result.PlaceID)
}

func TestBuildCensusEntities_ExistingSource(t *testing.T) {
	existing := &GLXFile{
		Sources: map[string]*Source{
			"source-1860-census": {
				Title: "1860 Census — Marion County, Florida",
				Type:  SourceTypeCensus,
			},
		},
	}

	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, existing)
	require.NoError(t, err)

	assert.Empty(t, result.Source, "should not create new source if existing matches")
	assert.Equal(t, "source-1860-census", result.SourceID)
}

func TestBuildCensusEntities_ExplicitSourceID(t *testing.T) {
	existing := &GLXFile{
		Sources: map[string]*Source{
			"source-my-census": {
				Title: "My Census Source",
				Type:  SourceTypeCensus,
			},
		},
	}

	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Source:   CensusSourceRef{SourceID: "source-my-census"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, existing)
	require.NoError(t, err)

	assert.Equal(t, "source-my-census", result.SourceID)
	assert.Empty(t, result.Source)
}

func TestBuildCensusEntities_ExplicitSourceID_NotFound(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Source:   CensusSourceRef{SourceID: "source-does-not-exist"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	_, err := BuildCensusEntities(tpl, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestBuildCensusEntities_ExplicitPlaceID(t *testing.T) {
	existing := &GLXFile{
		Places: map[string]*Place{
			"place-marion-county": {Name: "Marion County"},
		},
	}

	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{PlaceID: "place-marion-county"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, existing)
	require.NoError(t, err)

	assert.Equal(t, "place-marion-county", result.PlaceID)
	assert.Empty(t, result.Place, "should not create place when explicit ID given")
}

func TestBuildCensusEntities_ExplicitPlaceID_NotFound(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{PlaceID: "place-does-not-exist"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	_, err := BuildCensusEntities(tpl, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "does not exist")
}

func TestBuildCensusEntities_Citation(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Citation: CensusCitationData{
				Locator:        "Page 42, Line 12",
				TextFromSource: "Daniel Lane, age 30, farmer",
				URL:            "https://example.com/census",
				Accessed:       "2025-01-15",
			},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)

	cit := result.Citation[result.CitationID]
	require.NotNil(t, cit)
	assert.Equal(t, result.SourceID, cit.SourceID)
	assert.Equal(t, "Page 42, Line 12", cit.Properties["locator"])
	assert.Equal(t, "Daniel Lane, age 30, farmer", cit.Properties["text_from_source"])
	assert.Equal(t, "https://example.com/census", cit.Properties["url"])
	assert.Equal(t, "2025-01-15", cit.Properties["accessed"])
}

func TestBuildCensusEntities_FANNotes(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
			FAN: &CensusFAN{Notes: "Previous page: John Smith. Next page: Robert Brown."},
		},
	}

	result, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)

	event := result.Event[result.EventID]
	assert.Contains(t, event.Notes.String(), "FAN — Previous page: John Smith. Next page: Robert Brown.")
}

func TestBuildCensusEntities_Assertions(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{
						Name:       "Daniel Lane",
						Age:        intPtr(30),
						Sex:        "male",
						Birthplace: "Virginia",
						Occupation: "Farmer",
						Properties: map[string]any{"race": "white"},
					},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)

	// Should have assertions for: birth year, birthplace, sex, occupation, residence, race
	assert.GreaterOrEqual(t, len(result.Assertions), 6)

	// Check birth year assertion
	birthAssertion := censusAssertion(result, result.NewPersonIDs[0], "date")
	require.NotNil(t, birthAssertion, "should have birth year assertion")
	assert.Equal(t, "date", birthAssertion.Property)
	assert.Equal(t, "ABT 1830", birthAssertion.Value)
	assert.Equal(t, ConfidenceLevelLow, birthAssertion.Confidence)
	assert.Contains(t, birthAssertion.Notes.String(), "age 30")

	// Check sex assertion
	sexAssertion := censusAssertion(result, result.NewPersonIDs[0], PersonPropertySex)
	require.NotNil(t, sexAssertion, "should have sex assertion")
	assert.Equal(t, PersonPropertySex, sexAssertion.Property)
	assert.Equal(t, "male", sexAssertion.Value)
	assert.Equal(t, ConfidenceLevelHigh, sexAssertion.Confidence)

	// Check occupation assertion
	occAssertion := censusAssertion(result, result.NewPersonIDs[0], PersonPropertyOccupation)
	require.NotNil(t, occAssertion, "should have occupation assertion")
	assert.Equal(t, "occupation", occAssertion.Property)
	assert.Equal(t, "Farmer", occAssertion.Value)
	assert.Equal(t, ConfidenceLevelHigh, occAssertion.Confidence)
	assert.Equal(t, DateString("1860"), occAssertion.Date)

	// Check residence assertion
	resAssertion := censusAssertion(result, result.NewPersonIDs[0], PersonPropertyResidence)
	require.NotNil(t, resAssertion, "should have residence assertion")
	assert.Equal(t, PersonPropertyResidence, resAssertion.Property)
	assert.Equal(t, ConfidenceLevelHigh, resAssertion.Confidence)

	// Check custom property (race) assertion
	raceAssertion := censusAssertion(result, result.NewPersonIDs[0], "race")
	require.NotNil(t, raceAssertion, "should have race assertion")
	assert.Equal(t, "race", raceAssertion.Property)
	assert.Equal(t, "white", raceAssertion.Value)
	assert.Equal(t, ConfidenceLevelHigh, raceAssertion.Confidence)
}

func TestBuildCensusEntities_MemberWithExplicitPersonID(t *testing.T) {
	existing := &GLXFile{
		Persons: map[string]*Person{
			"person-d-lane": {
				Properties: map[string]any{
					PersonPropertyName: "Daniel Lane",
				},
			},
		},
	}

	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane", PersonID: "person-d-lane", Age: intPtr(30)},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, existing)
	require.NoError(t, err)

	// Birth assertion should target a birth event, not a person property.
	// Assertion ID uses the resolved personID slug.
	birthAssertion := censusAssertion(result, "person-d-lane", "date")
	require.NotNil(t, birthAssertion)
	assert.NotEmpty(t, birthAssertion.Subject.Event,
		"birth assertion should target a birth event")
	assert.Equal(t, "date", birthAssertion.Property)
}

func TestBuildCensusEntities_PersonIDNotFound(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Unknown", PersonID: "person-does-not-exist"},
				},
			},
		},
	}

	_, err := BuildCensusEntities(tpl, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestBuildCensusEntities_NameMatchExisting(t *testing.T) {
	existing := &GLXFile{
		Persons: map[string]*Person{
			"person-daniel-lane": {
				Properties: map[string]any{
					PersonPropertyName: "Daniel Lane",
				},
			},
		},
	}

	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, existing)
	require.NoError(t, err)

	assert.Empty(t, result.Persons, "should not create new person when name matches")
	assert.Equal(t, []string{"person-daniel-lane"}, result.MatchedIDs)
}

func TestBuildCensusEntities_NameMatchUsesResolvedIDInAssertions(t *testing.T) {
	// The existing person ID ("person-abc123") differs from what Slugify would
	// produce ("person-daniel-lane"). Name matching should find this person,
	// and assertions must use the resolved ID, not the slugified name.
	existing := &GLXFile{
		Persons: map[string]*Person{
			"person-abc123": {
				Properties: map[string]any{
					PersonPropertyName: "Daniel Lane",
				},
			},
		},
	}

	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane", Age: intPtr(30)},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, existing)
	require.NoError(t, err)

	// Should match existing person by name, not create a new one
	assert.Empty(t, result.Persons, "should not create new person when name matches")
	assert.Equal(t, []string{"person-abc123"}, result.MatchedIDs)

	// Birth assertion should target a birth event (created by census), not a person property.
	// Assertion IDs use the resolved personID slug for uniqueness.
	birthAssertion := censusAssertion(result, "person-abc123", "date")
	require.NotNil(t, birthAssertion)
	assert.NotEmpty(t, birthAssertion.Subject.Event,
		"birth assertion should target a birth event")
	assert.Empty(t, birthAssertion.Subject.Person,
		"birth assertion should not target person directly")
	assert.Equal(t, "date", birthAssertion.Property)

	resAssertion := censusAssertion(result, "person-abc123", PersonPropertyResidence)
	require.NotNil(t, resAssertion)
	assert.Equal(t, "person-abc123", resAssertion.Subject.Person)
}

func TestBuildCensusEntities_ParticipantAge(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane", Age: intPtr(30)},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)

	event := result.Event[result.EventID]
	require.Len(t, event.Participants, 1)
	// A string, matching age_at_event's value_type in the standard vocabulary.
	assert.Equal(t, "30", event.Participants[0].Properties["age_at_event"])
}

func TestValidateCensusTemplate_MissingYear(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Location: CensusLocation{Place: "Marion County"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	_, err := BuildCensusEntities(tpl, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "year")
}

func TestValidateCensusTemplate_MissingLocation(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year: 1860,
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	_, err := BuildCensusEntities(tpl, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "location")
}

func TestValidateCensusTemplate_NoMembers(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County"},
		},
	}

	_, err := BuildCensusEntities(tpl, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "members")
}

func TestValidateCensusTemplate_MemberMissingName(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: ""},
				},
			},
		},
	}

	_, err := BuildCensusEntities(tpl, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "name")
}

func TestBuildCensusEntities_CustomEventTitle(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{
				Title: "1860 Census — Lane Household (Ocala)",
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)

	event := result.Event[result.EventID]
	assert.Equal(t, "1860 Census — Lane Household (Ocala)", event.Title)
}

func TestBuildCensusEntities_SourceWithRepository(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Source: CensusSourceRef{
				Title:        "1860 Census, Marston",
				RepositoryID: "repo-nara",
				CallNumber:   "M653, Roll 108",
			},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)

	require.Len(t, result.Source, 1)
	source := result.Source[result.SourceID]
	assert.Equal(t, "1860 Census, Marston", source.Title)
	assert.Equal(t, "repo-nara", source.RepositoryID)
	assert.Equal(t, "M653, Roll 108", source.Properties["call_number"])
}

func TestBuildCensusEntities_NoAgeSkipsBirthYearAssertion(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane"}, // No age
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)

	// Should NOT have a birth year assertion
	birth := censusAssertion(result, result.NewPersonIDs[0], "date")
	assert.Nil(t, birth, "should not have birth year assertion without age")

	// Should still have residence assertion
	residence := censusAssertion(result, result.NewPersonIDs[0], PersonPropertyResidence)
	assert.NotNil(t, residence, "should have residence assertion regardless")
}

func TestBuildCensusEntities_NilTemplate(t *testing.T) {
	_, err := BuildCensusEntities(nil, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "census template is required")
}

func TestBuildCensusEntities_DuplicateNamesInBatch(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1850,
			Location: CensusLocation{Place: "Ironton, Ohio"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "John Smith", Age: intPtr(40), Sex: "male"},
					{Name: "John Smith", Age: intPtr(12), Sex: "male"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)

	// Should create 2 distinct persons, not merge them
	assert.Len(t, result.Persons, 2)
	assert.Len(t, result.NewPersonIDs, 2)
	assert.NotEqual(t, result.NewPersonIDs[0], result.NewPersonIDs[1],
		"duplicate names should get distinct person IDs")
}

func TestBuildCensusEntities_PersonIDCollisionWithExisting(t *testing.T) {
	// Archive has person-john-smith but it's a DIFFERENT John Smith
	// (name search won't match because it's "Jonathan Smith")
	existing := &GLXFile{
		Persons: map[string]*Person{
			"person-john-smith": {
				Properties: map[string]any{
					PersonPropertyName: "Jonathan Smith",
				},
			},
		},
	}

	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1850,
			Location: CensusLocation{Place: "Ironton, Ohio"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "John Smith"},
				},
			},
		},
	}

	result, err := BuildCensusEntitiesWithOptions(tpl, existing, CensusOptions{IDs: nameIDs{}})
	require.NoError(t, err)

	// Should create a new person with a disambiguated ID
	assert.Len(t, result.Persons, 1)
	assert.Equal(t, []string{"person-john-smith-2"}, result.NewPersonIDs,
		"should not reuse existing person ID for a different individual")
}

func TestBuildCensusEntities_ResolveBirthplaceFromExisting(t *testing.T) {
	existing := &GLXFile{
		Places: map[string]*Place{
			"place-virginia": {Name: "Virginia"},
		},
	}

	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{
					{Name: "Daniel Lane", Birthplace: "Virginia"},
				},
			},
		},
	}

	result, err := BuildCensusEntities(tpl, existing)
	require.NoError(t, err)

	// Birthplace assertion should reference the existing place ID
	bpAssertion := censusAssertion(result, result.NewPersonIDs[0], "place")
	require.NotNil(t, bpAssertion)
	assert.Equal(t, "place-virginia", bpAssertion.Value,
		"should resolve birthplace against existing archive places")
}

func TestBuildCensusEntities_HexIDs(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:     1860,
			Location: CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{
				Members: []CensusHouseholdMember{{Name: "Daniel Lane", Age: new(30)}},
			},
		},
	}
	first, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)
	assert.Regexp(t, `^person-[0-9a-f]{8}$`, first.NewPersonIDs[0])
	assert.Regexp(t, `^place-[0-9a-f]{8}$`, first.PlaceID)
	assert.Regexp(t, `^source-[0-9a-f]{8}$`, first.SourceID)
	assert.Regexp(t, `^citation-[0-9a-f]{8}$`, first.CitationID)
	assert.Regexp(t, `^event-[0-9a-f]{8}$`, first.EventID)
	assert.Len(t, first.Event, 2, "the census and the birth")
	for id := range first.Assertions {
		assert.Regexp(t, `^assertion-[0-9a-f]{8}$`, id)
	}

	second, err := BuildCensusEntities(tpl, nil)
	require.NoError(t, err)
	assert.NotEqual(t, first.NewPersonIDs, second.NewPersonIDs, "two branches must not give the same ID to different people")
}

func TestBuildCensusEntitiesWithOptions_FailingGenerator(t *testing.T) {
	tpl := &CensusTemplate{
		Census: CensusData{
			Year:      1860,
			Location:  CensusLocation{Place: "Marion County, Florida"},
			Household: CensusHousehold{Members: []CensusHouseholdMember{{Name: "Daniel Lane"}}},
		},
	}
	_, err := BuildCensusEntitiesWithOptions(tpl, nil, CensusOptions{IDs: NewHexIDGenerator(failingReader{})})
	require.ErrorIs(t, err, errNoRandom)
}

// censusAssertion returns the assertion about property whose subject is the
// person or the person's birth event, or nil.
func censusAssertion(result *CensusResult, personID, property string) *Assertion {
	for _, a := range result.Assertions {
		if a.Property != property {
			continue
		}
		if a.Subject.Person == personID {
			return a
		}
		if event := result.Event[a.Subject.Event]; event != nil && event.Participants[0].Person == personID {
			return a
		}
	}

	return nil
}

func TestFindOrCreateBirthEvent_DeduplicatesAcrossBatch(t *testing.T) {
	existing := &GLXFile{Events: map[string]*Event{}}
	result := &CensusResult{
		Event:      map[string]*Event{},
		Assertions: map[string]*Assertion{},
		Persons:    map[string]*Person{},
		ids:        NewEntityIDAllocator(nil, existing),
	}

	// First call creates a birth event.
	id1 := findOrCreateBirthEvent("person-dan", existing, result)
	assert.NotEmpty(t, id1)
	assert.Len(t, result.Event, 1)

	// Second call for the same person reuses the existing batch event.
	id2 := findOrCreateBirthEvent("person-dan", existing, result)
	assert.Equal(t, id1, id2, "should reuse birth event from current batch")
	assert.Len(t, result.Event, 1, "should not create a duplicate birth event")
}

func TestFindOrCreateBirthEvent_ReusesExistingArchiveEvent(t *testing.T) {
	existing := &GLXFile{
		Events: map[string]*Event{
			"event-birth-dan": {
				Type: EventTypeBirth,
				Date: "1830",
				Participants: []Participant{
					{Person: "person-dan", Role: ParticipantRolePrincipal},
				},
			},
		},
	}
	result := &CensusResult{
		Event:      map[string]*Event{},
		Assertions: map[string]*Assertion{},
		Persons:    map[string]*Person{},
	}

	id := findOrCreateBirthEvent("person-dan", existing, result)
	assert.Equal(t, "event-birth-dan", id, "should reuse archive birth event")
	assert.Empty(t, result.Event, "should not create new event when archive has one")
}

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

func TestRenameEntity_PersonMapKey(t *testing.T) {
	glx := &GLXFile{
		Persons: map[string]*Person{
			"person-old": {Properties: map[string]any{"name": "Test"}},
		},
	}

	result, err := RenameEntity(glx, "person-old", "person-new")
	require.NoError(t, err)
	assert.Contains(t, glx.Persons, "person-new")
	assert.NotContains(t, glx.Persons, "person-old")
	assert.Positive(t, result.RefsUpdated)
}

func TestRenameEntity_PersonRefsInEvents(t *testing.T) {
	glx := &GLXFile{
		Persons: map[string]*Person{
			"person-old": {Properties: map[string]any{"name": "Test"}},
		},
		Events: map[string]*Event{
			"event-1": {
				Type: "census",
				Participants: []Participant{
					{Person: "person-old", Role: "subject"},
				},
			},
		},
	}

	_, err := RenameEntity(glx, "person-old", "person-new")
	require.NoError(t, err)
	assert.Equal(t, "person-new", glx.Events["event-1"].Participants[0].Person)
}

func TestRenameEntity_PersonRefsInRelationships(t *testing.T) {
	glx := &GLXFile{
		Persons: map[string]*Person{
			"person-old":   {},
			"person-other": {},
		},
		Relationships: map[string]*Relationship{
			"rel-1": {
				Type: "parent_child",
				Participants: []Participant{
					{Person: "person-old", Role: "parent"},
					{Person: "person-other", Role: "child"},
				},
			},
		},
	}

	_, err := RenameEntity(glx, "person-old", "person-new")
	require.NoError(t, err)
	assert.Equal(t, "person-new", glx.Relationships["rel-1"].Participants[0].Person)
	assert.Equal(t, "person-other", glx.Relationships["rel-1"].Participants[1].Person)
}

func TestRenameEntity_PersonRefsInAssertions(t *testing.T) {
	glx := &GLXFile{
		Persons: map[string]*Person{
			"person-old": {},
		},
		Assertions: map[string]*Assertion{
			"a-1": {
				Subject:  EntityRef{Person: "person-old"},
				Property: "occupation",
				Value:    "blacksmith",
			},
			"a-2": {
				Participant: &Participant{Person: "person-old", Role: "witness"},
			},
		},
	}

	_, err := RenameEntity(glx, "person-old", "person-new")
	require.NoError(t, err)
	assert.Equal(t, "person-new", glx.Assertions["a-1"].Subject.Person)
	assert.Equal(t, "person-new", glx.Assertions["a-2"].Participant.Person)
}

func TestRenameEntity_PlaceRefs(t *testing.T) {
	glx := &GLXFile{
		Places: map[string]*Place{
			"place-old":   {Name: "Old Place"},
			"place-child": {Name: "Child", ParentID: "place-old"},
		},
		Events: map[string]*Event{
			"event-1": {Type: "birth", PlaceID: "place-old"},
		},
		Assertions: map[string]*Assertion{
			"a-1": {Subject: EntityRef{Place: "place-old"}},
		},
	}

	_, err := RenameEntity(glx, "place-old", "place-new")
	require.NoError(t, err)
	assert.Contains(t, glx.Places, "place-new")
	assert.Equal(t, "place-new", glx.Places["place-child"].ParentID)
	assert.Equal(t, "place-new", glx.Events["event-1"].PlaceID)
	assert.Equal(t, "place-new", glx.Assertions["a-1"].Subject.Place)
}

func TestRenameEntity_SourceRefs(t *testing.T) {
	glx := &GLXFile{
		Sources: map[string]*Source{
			"source-old": {Title: "Test Source"},
		},
		Citations: map[string]*Citation{
			"cit-1": {SourceID: "source-old"},
		},
		Assertions: map[string]*Assertion{
			"a-1": {Sources: []string{"source-old", "source-other"}},
		},
		Media: map[string]*Media{
			"media-1": {Source: "source-old"},
		},
	}

	_, err := RenameEntity(glx, "source-old", "source-new")
	require.NoError(t, err)
	assert.Contains(t, glx.Sources, "source-new")
	assert.Equal(t, "source-new", glx.Citations["cit-1"].SourceID)
	assert.Equal(t, "source-new", glx.Assertions["a-1"].Sources[0])
	assert.Equal(t, "source-new", glx.Media["media-1"].Source)
}

func TestRenameEntity_EventRefs(t *testing.T) {
	glx := &GLXFile{
		Events: map[string]*Event{
			"event-old": {Type: "marriage"},
		},
		Relationships: map[string]*Relationship{
			"rel-1": {StartEvent: "event-old", EndEvent: "event-old"},
		},
		Assertions: map[string]*Assertion{
			"a-1": {Subject: EntityRef{Event: "event-old"}},
		},
	}

	_, err := RenameEntity(glx, "event-old", "event-new")
	require.NoError(t, err)
	assert.Contains(t, glx.Events, "event-new")
	assert.Equal(t, "event-new", glx.Relationships["rel-1"].StartEvent)
	assert.Equal(t, "event-new", glx.Relationships["rel-1"].EndEvent)
	assert.Equal(t, "event-new", glx.Assertions["a-1"].Subject.Event)
}

func TestRenameEntity_NotFound(t *testing.T) {
	glx := &GLXFile{}

	_, err := RenameEntity(glx, "nonexistent", "new-id")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestRenameEntity_TargetExists(t *testing.T) {
	glx := &GLXFile{
		Persons: map[string]*Person{
			"person-old": {},
			"person-new": {},
		},
	}

	_, err := RenameEntity(glx, "person-old", "person-new")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "already exists")
}

func TestRenameEntity_CitationAndRepoRefs(t *testing.T) {
	glx := &GLXFile{
		Citations: map[string]*Citation{
			"cit-old": {SourceID: "src-1"},
		},
		Assertions: map[string]*Assertion{
			"a-1": {Citations: []string{"cit-old"}},
		},
		Repositories: map[string]*Repository{
			"repo-old": {Name: "Archive"},
		},
		Sources: map[string]*Source{
			"src-1": {RepositoryID: "repo-old"},
		},
	}

	// Rename citation
	_, err := RenameEntity(glx, "cit-old", "cit-new")
	require.NoError(t, err)
	assert.Contains(t, glx.Citations, "cit-new")
	assert.Equal(t, "cit-new", glx.Assertions["a-1"].Citations[0])

	// Rename repository
	_, err = RenameEntity(glx, "repo-old", "repo-new")
	require.NoError(t, err)
	assert.Contains(t, glx.Repositories, "repo-new")
	assert.Equal(t, "repo-new", glx.Sources["src-1"].RepositoryID)
}

func TestRenameEntity_MediaRefs(t *testing.T) {
	glx := &GLXFile{
		Media: map[string]*Media{
			"media-old": {Type: "photo"},
		},
		Sources: map[string]*Source{
			"src-1": {Media: []string{"media-old", "media-other"}},
		},
		Citations: map[string]*Citation{
			"cit-1": {Media: []string{"media-old"}},
		},
		Assertions: map[string]*Assertion{
			"a-1": {Media: []string{"media-old"}},
		},
	}

	_, err := RenameEntity(glx, "media-old", "media-new")
	require.NoError(t, err)
	assert.Contains(t, glx.Media, "media-new")
	assert.Equal(t, "media-new", glx.Sources["src-1"].Media[0])
	assert.Equal(t, "media-new", glx.Citations["cit-1"].Media[0])
	assert.Equal(t, "media-new", glx.Assertions["a-1"].Media[0])
}

func TestRenameEntity_PropertyBasedRefs(t *testing.T) {
	glx := &GLXFile{
		Persons: map[string]*Person{
			"person-1": {Properties: map[string]any{
				"name":      "Jane",
				"residence": "place-old",
				"workplace": map[string]any{"value": "place-old"},
			}},
		},
		Places: map[string]*Place{
			"place-old": {Name: "Old Place"},
		},
	}

	_, err := RenameEntity(glx, "place-old", "place-new")
	require.NoError(t, err)
	assert.Equal(t, "place-new", glx.Persons["person-1"].Properties["residence"], "residence is declared reference_type: places")
	workplace := glx.Persons["person-1"].Properties["workplace"].(map[string]any)
	assert.Equal(t, "place-old", workplace["value"], "workplace is defined nowhere, so its value is opaque text")
}

// glx rename rewrites only typed references (#1440): a free-text property
// equal to the old ID, and a reference of another entity type to a same-ID
// entity, both stay as they are.
func TestRenameEntity_OnlyTypedReferences(t *testing.T) {
	glx := &GLXFile{
		Persons: map[string]*Person{
			"smith": {Properties: map[string]any{
				"occupation": "smith",                                                 // free text, equal to the old ID
				"residence":  []any{map[string]any{"value": "smith", "date": "1851"}}, // a place named smith
			}},
			"person-2": {Properties: map[string]any{"name": "smith"}},
		},
		Places: map[string]*Place{"smith": {Name: "Smith"}},
		Events: map[string]*Event{"event-1": {
			Type:         EventTypeBirth,
			PlaceID:      "smith",
			Participants: []Participant{{Person: "smith"}},
		}},
		Assertions: map[string]*Assertion{
			"a-1": {Subject: EntityRef{Person: "smith"}, Property: "occupation", Value: "smith"},
			"a-2": {Subject: EntityRef{Person: "person-2"}, Property: "residence", Value: "smith"},
		},
	}
	glx.PersonProperties = map[string]*PropertyDefinition{
		"occupation": {Label: "Occupation", ValueType: "string"},
		"name":       {Label: "Name", ValueType: "string"},
		"residence":  {Label: "Residence", ReferenceType: "places"},
	}

	// The person and the place share an ID, so name the type, as glx rename
	// does after resolving it against the whole archive.
	require.Positive(t, RenameInFragment(glx, glx, EntityTypePersons, "smith", "person-smith"))

	person := glx.Persons["person-smith"]
	require.NotNil(t, person)
	assert.Equal(t, "smith", person.Properties["occupation"], "free text is not a reference")
	assert.Equal(t, "smith", glx.Persons["person-2"].Properties["name"])
	residence := person.Properties["residence"].([]any)[0].(map[string]any)
	assert.Equal(t, "smith", residence["value"], "a reference to the place smith is not a reference to the person")
	assert.Equal(t, "smith", glx.Events["event-1"].PlaceID)
	assert.Equal(t, "person-smith", glx.Events["event-1"].Participants[0].Person)
	assert.Equal(t, "person-smith", glx.Assertions["a-1"].Subject.Person)
	assert.Equal(t, "smith", glx.Assertions["a-1"].Value, "occupation is not a reference property")
	assert.Equal(t, "smith", glx.Assertions["a-2"].Value, "residence references places, not persons")
	assert.Contains(t, glx.Places, "smith")
}

func TestRenameEntity_AssertionValue(t *testing.T) {
	glx := &GLXFile{
		Places: map[string]*Place{
			"place-old": {Name: "Old Place"},
		},
		Assertions: map[string]*Assertion{
			"a-1": {
				Subject:  EntityRef{Person: "person-1"},
				Property: "residence",
				Value:    "place-old",
			},
		},
	}

	_, err := RenameEntity(glx, "place-old", "place-new")
	require.NoError(t, err)
	assert.Equal(t, "place-new", glx.Assertions["a-1"].Value)
}

func TestRenameEntity_ResearchLogMapKey(t *testing.T) {
	glx := &GLXFile{
		ResearchLogs: map[string]*ResearchLog{
			"rl-old": {Title: "Find John's parents"},
		},
	}

	result, err := RenameEntity(glx, "rl-old", "rl-new")
	require.NoError(t, err)
	assert.Contains(t, glx.ResearchLogs, "rl-new")
	assert.NotContains(t, glx.ResearchLogs, "rl-old")
	assert.Positive(t, result.RefsUpdated)
	assert.Equal(t, EntityTypeResearchLogs, result.EntityType)
}

func TestRenameEntity_ResearchLogSubjectRef(t *testing.T) {
	glx := &GLXFile{
		Persons: map[string]*Person{
			"person-old": {Properties: map[string]any{"name": "Test"}},
		},
		ResearchLogs: map[string]*ResearchLog{
			"rl-1": {
				Title:   "Investigate Test",
				Subject: &EntityRef{Person: "person-old"},
			},
		},
	}

	_, err := RenameEntity(glx, "person-old", "person-new")
	require.NoError(t, err)
	assert.Equal(t, "person-new", glx.ResearchLogs["rl-1"].Subject.Person)
}

func TestRenameEntity_ResearchLogSearchRefs(t *testing.T) {
	glx := &GLXFile{
		Repositories: map[string]*Repository{
			"repo-old": {Name: "Archive"},
		},
		Sources: map[string]*Source{
			"src-old": {Title: "Census"},
		},
		Citations: map[string]*Citation{
			"cit-old": {SourceID: "src-old"},
		},
		ResearchLogs: map[string]*ResearchLog{
			"rl-1": {
				Searches: []Search{
					{RepositoryID: "repo-old", SourceID: "src-old", CitationID: "cit-old"},
					{RepositoryID: "repo-old"},
				},
				Citations: []string{"cit-old"},
			},
		},
	}

	_, err := RenameEntity(glx, "repo-old", "repo-new")
	require.NoError(t, err)
	assert.Equal(t, "repo-new", glx.ResearchLogs["rl-1"].Searches[0].RepositoryID)
	assert.Equal(t, "repo-new", glx.ResearchLogs["rl-1"].Searches[1].RepositoryID)

	_, err = RenameEntity(glx, "src-old", "src-new")
	require.NoError(t, err)
	assert.Equal(t, "src-new", glx.ResearchLogs["rl-1"].Searches[0].SourceID)

	_, err = RenameEntity(glx, "cit-old", "cit-new")
	require.NoError(t, err)
	assert.Equal(t, "cit-new", glx.ResearchLogs["rl-1"].Searches[0].CitationID)
	assert.Equal(t, "cit-new", glx.ResearchLogs["rl-1"].Citations[0])
}

func TestRenameEntity_ResearchLogNilSubject(t *testing.T) {
	// A log with no Subject must not panic when an unrelated rename runs.
	glx := &GLXFile{
		Persons: map[string]*Person{
			"person-old": {},
		},
		ResearchLogs: map[string]*ResearchLog{
			"rl-1": {Title: "No subject", Subject: nil},
		},
	}

	_, err := RenameEntity(glx, "person-old", "person-new")
	require.NoError(t, err)
	assert.Nil(t, glx.ResearchLogs["rl-1"].Subject)
}

func TestRenameInFragment_RefsOnlyWhenEntityAbsent(t *testing.T) {
	// A fragment (one file of a multi-file archive) that references the
	// entity without defining it: only the references change, no error.
	fragment := &GLXFile{
		Events: map[string]*Event{
			"event-birth": {Participants: []Participant{{Person: "person-old", Role: "subject"}}},
		},
	}

	changes := RenameInFragment(fragment, fragment, EntityTypePersons, "person-old", "person-new")

	assert.Equal(t, 1, changes)
	assert.Equal(t, "person-new", fragment.Events["event-birth"].Participants[0].Person)
	assert.False(t, fragment.HasEntity("person-old"))
	assert.False(t, fragment.HasEntity("person-new"))
}

func TestRenameInFragment_MovesKeyWhenEntityPresent(t *testing.T) {
	fragment := &GLXFile{
		Persons: map[string]*Person{
			"person-old": {Properties: map[string]any{"name": "Test"}},
		},
	}

	changes := RenameInFragment(fragment, fragment, EntityTypePersons, "person-old", "person-new")

	assert.Equal(t, 1, changes)
	assert.True(t, fragment.HasEntity("person-new"))
	assert.False(t, fragment.HasEntity("person-old"))
}

func TestRenameInFragment_ZeroWhenUntouched(t *testing.T) {
	fragment := &GLXFile{
		Places: map[string]*Place{
			"place-x": {Name: "X"},
		},
	}

	assert.Equal(t, 0, RenameInFragment(fragment, fragment, EntityTypePersons, "person-old", "person-new"))
	assert.Equal(t, "X", fragment.Places["place-x"].Name)
}

func TestEntityIDIgnoringCase(t *testing.T) {
	glx := &GLXFile{
		Persons: map[string]*Person{
			"person-mary": {Properties: map[string]any{"name": "Mary"}},
		},
		Events: map[string]*Event{
			"event-x": {Type: "birth"},
		},
	}

	existing, ok := glx.EntityIDIgnoringCase(EntityTypePersons, "Person-Mary")
	require.True(t, ok)
	assert.Equal(t, "person-mary", existing)

	existing, ok = glx.EntityIDIgnoringCase(EntityTypeEvents, "EVENT-X")
	require.True(t, ok)
	assert.Equal(t, "event-x", existing)

	// Scoped to the type: persons and events live in separate directories.
	_, ok = glx.EntityIDIgnoringCase(EntityTypePersons, "EVENT-X")
	assert.False(t, ok)

	// The exact ID is never reported, only a different colliding key; the
	// answer must not depend on map iteration order when both are present.
	_, ok = glx.EntityIDIgnoringCase(EntityTypePersons, "person-mary")
	assert.False(t, ok)
	glx.Persons["Person-Mary"] = &Person{}
	for range 20 {
		existing, ok := glx.EntityIDIgnoringCase(EntityTypePersons, "Person-Mary")
		require.True(t, ok)
		assert.Equal(t, "person-mary", existing)
	}
	delete(glx.Persons, "Person-Mary")

	_, ok = glx.EntityIDIgnoringCase(EntityTypePersons, "person-nobody")
	assert.False(t, ok)

	// Lowercase, not EqualFold: "ſ" folds to "s" but lowercases to itself,
	// and EntityIDToFilename would give the two distinct filenames.
	glx.Persons["person-ſ"] = &Person{}
	_, ok = glx.EntityIDIgnoringCase(EntityTypePersons, "person-s")
	assert.False(t, ok)

	// RenameEntity itself is storage-agnostic and allows case-distinct keys.
	_, err := RenameEntity(glx, "event-x", "Person-Mary")
	require.NoError(t, err)
}

func TestRenameEntity_AllowsCaseOnlyChangeOfOwnID(t *testing.T) {
	glx := &GLXFile{
		Persons: map[string]*Person{
			"person-old": {Properties: map[string]any{"name": "Old"}},
		},
	}

	result, err := RenameEntity(glx, "person-old", "Person-Old")

	require.NoError(t, err)
	assert.Equal(t, EntityTypePersons, result.EntityType)
	assert.Contains(t, glx.Persons, "Person-Old")
	assert.NotContains(t, glx.Persons, "person-old")
}

func TestRenameInFragment_OnlyMovesSelectedType(t *testing.T) {
	// The same ID defined under two entity types: only the selected type's
	// key moves, references are updated regardless.
	fragment := &GLXFile{
		Persons: map[string]*Person{"shared-id": {Properties: map[string]any{"name": "P"}}},
		Events: map[string]*Event{
			"shared-id":   {Type: "birth"},
			"event-other": {Participants: []Participant{{Person: "shared-id", Role: "subject"}}},
		},
	}

	changes := RenameInFragment(fragment, fragment, EntityTypePersons, "shared-id", "person-renamed")

	assert.Equal(t, 2, changes, "key move plus one reference")
	assert.Contains(t, fragment.Persons, "person-renamed")
	assert.NotContains(t, fragment.Persons, "shared-id")
	assert.Contains(t, fragment.Events, "shared-id", "event with the same ID must be untouched")
	assert.Equal(t, "person-renamed", fragment.Events["event-other"].Participants[0].Person)
}

func TestRenameEntity_AssertionParticipantUsesSubjectVocabulary(t *testing.T) {
	for _, relationship := range []bool{false, true} {
		subject := EntityRef{Event: "subject"}
		name := "event"
		if relationship {
			subject = EntityRef{Relationship: "subject"}
			name = "relationship"
		}
		t.Run(name, func(t *testing.T) {
			archive := &GLXFile{
				Persons: map[string]*Person{"person-old": {}},
				EventProperties: map[string]*PropertyDefinition{
					"linked_person": {Label: "Text", ValueType: "string"},
					"event_ref":     {Label: "Person", ReferenceType: "persons"},
				},
				RelationshipProperties: map[string]*PropertyDefinition{
					"linked_person": {Label: "Person", ReferenceType: "persons"},
					"event_ref":     {Label: "Text", ValueType: "string"},
				},
				Assertions: map[string]*Assertion{"assertion": {
					Subject: subject,
					Participant: &Participant{Person: "person-old", Properties: map[string]any{
						"linked_person": "person-old", "event_ref": "person-old",
					}},
				}},
			}
			_, err := RenameEntity(archive, "person-old", "person-new")
			require.NoError(t, err)
			participant := archive.Assertions["assertion"].Participant
			assert.Equal(t, "person-new", participant.Person)
			reference, text := "event_ref", "linked_person"
			if relationship {
				reference, text = text, reference
			}
			assert.Equal(t, "person-new", participant.Properties[reference])
			assert.Equal(t, "person-old", participant.Properties[text])
			assert.NotContains(t, archive.Persons, "person-old")
			assert.Contains(t, archive.Persons, "person-new")
		})
	}
}

// An undefined property that is a participant role names a person (#1642).
func TestRenameEntity_ParticipantRoleAssertionValue(t *testing.T) {
	claim := func(subject EntityRef, property string) *Assertion {
		return &Assertion{Subject: subject, Property: property, Value: "p-b"}
	}
	relationship := EntityRef{Relationship: "r-1"}
	archive := &GLXFile{
		Persons:       map[string]*Person{"p-a": {}, "p-b": {}},
		Relationships: map[string]*Relationship{"r-1": {Type: "parent_child"}},
		Assertions: map[string]*Assertion{
			"as-role":   claim(relationship, "parent"),
			"as-text":   claim(relationship, "remark"),
			"as-person": claim(EntityRef{Person: "p-a"}, "parent"),
		},
		ParticipantRoles: map[string]*VocabularyEntry{"parent": {Label: "Parent"}},
	}

	_, err := RenameEntity(archive, "p-b", "p-z")

	require.NoError(t, err)
	assert.Equal(t, "p-z", archive.Assertions["as-role"].Value)
	assert.Equal(t, "p-b", archive.Assertions["as-text"].Value, "not a role")
	assert.Equal(t, "p-b", archive.Assertions["as-person"].Value, "a person has no participants")
}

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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mergeTestPerson(name string) *Person {
	return &Person{Properties: map[string]any{"name": name}}
}

func mergeTestEvent(kind, date, place, person string) *Event {
	return &Event{Type: kind, Date: DateString(date), PlaceID: place, Participants: []Participant{{Person: person, Role: "principal"}}}
}

func TestSeparateSharedIDs_FollowsEveryReference(t *testing.T) {
	dest := &GLXFile{
		Persons: map[string]*Person{"person-1": mergeTestPerson("Eve Reed"), "person-ada": mergeTestPerson("Ada Reed"), "person-40": mergeTestPerson("Last")},
		Places:  map[string]*Place{"place-1": {Name: "Leeds"}, "place-2": {Name: "York"}},
		Sources: map[string]*Source{"source-1": {Title: "Parish register"}, "source-census-1850": {Title: "One"}},
	}
	source := &GLXFile{
		Persons: map[string]*Person{
			"person-1":   {Properties: map[string]any{"name": "Ada Finch", "residence": []any{map[string]any{"value": "place-1", "date": "1850"}}}},
			"person-ada": mergeTestPerson("Ada Finch Jr"),
			"person-3":   {Properties: map[string]any{"name": "person-1"}},
		},
		Places: map[string]*Place{
			"place-1": {Name: "Boston"},
			"place-2": {Name: "Salem"},
			"place-3": {Name: "Ward", ParentHistory: []PlaceParentPeriod{{Value: "place-1", Date: "TO 1816"}, {Value: "place-2", Date: "FROM 1816"}}},
		},
		Sources: map[string]*Source{"source-1": {Title: "Census"}, "source-census-1850": {Title: "Two"}},
		Relationships: map[string]*Relationship{"relationship-1": {Type: "parent_child", Participants: []Participant{
			{Person: "person-1", Role: "parent"}, {Person: "person-3", Role: "child"},
		}}},
		Assertions: map[string]*Assertion{"assertion-1": {
			Subject: EntityRef{Person: "person-1"}, Property: "residence", Value: "place-1", Sources: []string{"source-1"},
		}},
	}

	got, reassigned, err := SeparateSharedIDs(dest, source)

	require.NoError(t, err)
	assert.ElementsMatch(t, []ReassignedID{
		{EntityType: EntityTypePersons, OldID: "person-1", NewID: "person-1-2"},
		{EntityType: EntityTypePersons, OldID: "person-ada", NewID: "person-ada-2"},
		{EntityType: EntityTypePlaces, OldID: "place-1", NewID: "place-1-2"},
		{EntityType: EntityTypePlaces, OldID: "place-2", NewID: "place-2-2"},
		{EntityType: EntityTypeSources, OldID: "source-1", NewID: "source-1-2"},
		{EntityType: EntityTypeSources, OldID: "source-census-1850", NewID: "source-census-1850-2"},
	}, reassigned)
	assert.Equal(t, "Ada Finch", PersonDisplayName(got.Persons["person-1-2"]))
	assert.Equal(t, []any{map[string]any{"value": "place-1-2", "date": "1850"}}, got.Persons["person-1-2"].Properties["residence"])
	assert.Equal(t, "person-1", got.Persons["person-3"].Properties["name"], "free text is not a reference")
	assert.Equal(t, []string{"place-2-2", "place-1-2"}, got.Places["place-3"].ParentIDs())
	assert.Equal(t, "person-1-2", got.Relationships["relationship-1"].Participants[0].Person)
	assert.Equal(t, "person-1-2", got.Assertions["assertion-1"].Subject.Person)
	assert.Equal(t, "place-1-2", got.Assertions["assertion-1"].Value)
	assert.Equal(t, []string{"source-1-2"}, got.Assertions["assertion-1"].Sources)
	assert.Equal(t, "person-1", source.Relationships["relationship-1"].Participants[0].Person, "the source is not modified")
	assert.Empty(t, dest.MergeArchive(got).Conflicts)
}

// An assertion value under a participant-role property names a person (#1642),
// so it follows that person to a new ID.
func TestSeparateSharedIDs_ParticipantRoleAssertionValue(t *testing.T) {
	claim := func(subject EntityRef, property, value string) *Assertion {
		return &Assertion{Subject: subject, Property: property, Value: value}
	}
	relationship, event := EntityRef{Relationship: "r-1"}, EntityRef{Event: "e-1"}
	dest := &GLXFile{Persons: map[string]*Person{
		"p-b": mergeTestPerson("Eve Reed"), "p-gone": mergeTestPerson("Ann Reed"),
	}}
	source := &GLXFile{
		Persons:       map[string]*Person{"p-b": mergeTestPerson("Ada Finch"), "p-c": mergeTestPerson("Tom Finch")},
		Events:        map[string]*Event{"e-1": mergeTestEvent("baptism", "1850", "", "p-c")},
		Relationships: map[string]*Relationship{"r-1": {Type: "parent_child"}},
		Assertions: map[string]*Assertion{
			"as-parent":  claim(relationship, "parent", "p-b"),
			"as-witness": claim(event, "witness", "p-b"),
			"as-missing": claim(relationship, "parent", "p-gone"),
			"as-text":    claim(relationship, "description", "p-b"),
			"as-person":  claim(EntityRef{Person: "p-c"}, "parent", "p-b"),
		},
	}

	got, reassigned, err := SeparateSharedIDs(dest, source)

	require.NoError(t, err)
	assert.ElementsMatch(t, []ReassignedID{
		{EntityType: EntityTypePersons, OldID: "p-b", NewID: "p-b-2"},
		{EntityType: EntityTypePersons, OldID: "p-gone", NewID: "p-gone-2", Missing: true},
	}, reassigned)
	assert.Equal(t, "p-b-2", got.Assertions["as-parent"].Value)
	assert.Equal(t, "p-b-2", got.Assertions["as-witness"].Value)
	assert.Equal(t, "p-gone-2", got.Assertions["as-missing"].Value, "must not name the destination's person")
	assert.Equal(t, "p-b", got.Assertions["as-text"].Value, "free text is not a reference")
	assert.Equal(t, "p-b", got.Assertions["as-person"].Value, "a person has no participants")
	assert.Equal(t, "p-b", source.Assertions["as-parent"].Value, "the input is not modified")
}

func TestSeparateSharedIDs_IdenticalEntities(t *testing.T) {
	marriage := func() *Relationship {
		return &Relationship{Type: "marriage", Participants: []Participant{{Person: "person-1"}, {Person: "person-2"}}}
	}
	archive := func(wife string) *GLXFile {
		return &GLXFile{
			Persons:       map[string]*Person{"person-1": mergeTestPerson("John Smith"), "person-2": mergeTestPerson(wife)},
			Places:        map[string]*Place{"place-1": {Name: "England"}},
			Relationships: map[string]*Relationship{"relationship-1": marriage()},
		}
	}

	source := archive("Ann")
	source.Persons["person-3"] = mergeTestPerson("New child")
	source.Relationships["relationship-2"] = &Relationship{Type: "parent_child", Participants: []Participant{{Person: "person-1", Role: "parent"}, {Person: "person-3", Role: "child"}}}
	got, reassigned, err := SeparateSharedIDs(archive("Ann"), source)
	require.NoError(t, err)
	assert.Empty(t, reassigned, "a copy that only adds records merges into the original")
	assert.Same(t, source, got)

	// The same marriage record joins different people, so it is another
	// marriage, and nothing is left to say that the two John Smiths are one.
	_, reassigned, err = SeparateSharedIDs(archive("Ann"), archive("Mary"))
	require.NoError(t, err)
	assert.ElementsMatch(t, []ReassignedID{
		{EntityType: EntityTypePersons, OldID: "person-1", NewID: "person-1-2"},
		{EntityType: EntityTypePersons, OldID: "person-2", NewID: "person-2-2"},
		{EntityType: EntityTypeRelationships, OldID: "relationship-1", NewID: "relationship-1-2"},
	}, reassigned)

	_, _, err = SeparateSharedIDs(nil, source)
	require.ErrorIs(t, err, ErrNilArchive)
	_, _, err = SeparateSharedIDs(source, nil)
	require.ErrorIs(t, err, ErrNilArchive)
}

// Every entity type can collide, whatever its IDs look like, and whatever
// refers to the entity has to follow.
func TestSeparateSharedIDs_EveryTypeAndIDStyle(t *testing.T) {
	archive := func(id, origin string) *GLXFile {
		return &GLXFile{
			Persons: map[string]*Person{id: mergeTestPerson(origin)},
			Events:  map[string]*Event{id: {Type: "birth", Title: origin, PlaceID: id, Participants: []Participant{{Person: id}}}},
			Relationships: map[string]*Relationship{id: {
				Type: "marriage", Participants: []Participant{{Person: id}}, StartEvent: id, EndEvent: id, Notes: NoteList{origin},
			}},
			Places:       map[string]*Place{id: {Name: origin}, "child-" + origin: {Name: "Child", ParentID: id}},
			Sources:      map[string]*Source{id: {Title: origin, RepositoryID: id, Media: []string{id}}},
			Citations:    map[string]*Citation{id: {SourceID: id, RepositoryID: id, Media: []string{id}, Notes: NoteList{origin}}},
			Repositories: map[string]*Repository{id: {Name: origin}},
			Media:        map[string]*Media{id: {URI: origin, Source: id}},
			Assertions: map[string]*Assertion{
				id:                    {Subject: EntityRef{Event: id}, Property: "place", Value: id, Citations: []string{id}, Sources: []string{id}, Media: []string{id}, Notes: NoteList{origin}},
				"by-person-" + origin: {Subject: EntityRef{Relationship: id}, Participant: &Participant{Person: id}},
			},
			ResearchLogs: map[string]*ResearchLog{id: {
				Title: origin, Citations: []string{id},
				Searches: []Search{{RepositoryID: id, SourceID: id, CitationID: id}},
				Leads:    []ResearchLead{{Persons: []string{id}, Citations: []string{id}, Assertions: []string{id}}},
			}},
			Studies: map[string]*Study{id: {Title: origin, Places: []string{id}, Sources: []string{id}}},
		}
	}
	for _, tc := range []struct{ name, destID, sourceID string }{
		{"imported", "person-1", "person-1"},
		{"bare number", "1", "1"},
		{"GEDCOM pointer", "I1", "I1"},
		{"bare hex", "a1b2c3d4", "a1b2c3d4"},
		{"name", "john-smith-1850", "john-smith-1850"},
		{"name ending in the suffix", "john-smith-2", "john-smith-2"},
		{"trailing hyphen", "smith-", "smith-"},
		{"case only", "John-Smith", "john-smith"},
		{"longest", strings.Repeat("a", MaxEntityIDLength), strings.Repeat("a", MaxEntityIDLength)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest, source := archive(tc.destID, "dest"), archive(tc.sourceID, "source")
			destBefore := cloneMergeArchive(dest)

			got, reassigned, err := SeparateSharedIDs(dest, source)

			require.NoError(t, err)
			require.Len(t, reassigned, len(AllEntityTypes))
			newIDs := make(map[EntityType]string)
			for _, entity := range reassigned {
				assert.LessOrEqual(t, len(entity.NewID), MaxEntityIDLength)
				newIDs[entity.EntityType] = entity.NewID
			}
			prepared, err := researchArchive(source)
			require.NoError(t, err)
			references := func(archive *GLXFile) (all []mergeEntityKey) {
				forMergeEntities(archive, prepared, func(entity mergeEntity) {
					walkMergeEntityReferences(entity, prepared, func(kind EntityType, id string) {
						if _, entityReference := newIDs[kind]; entityReference {
							all = append(all, mergeEntityKey{kind, id})
						}
					})
				})

				return all
			}
			var want []mergeEntityKey
			for _, reference := range references(source) {
				want = append(want, mergeEntityKey{reference.kind, newIDs[reference.kind]})
			}
			assert.ElementsMatch(t, want, references(got))

			require.Empty(t, dest.MergeArchive(got).Conflicts)
			for _, kind := range AllEntityTypes {
				kept := mergeEntityByID(dest, kind, tc.destID)
				require.True(t, kept.IsValid(), kind)
				assert.True(t, yamlEqual(mergeEntityByID(destBefore, kind, tc.destID).Interface(), kept.Interface()), kind)
				assert.True(t, mergeEntityByID(dest, kind, newIDs[kind]).IsValid(), kind)
			}
			_, err = NewSerializer(&SerializerOptions{Validate: false}).SerializeMultiFileToMap(dest)
			require.NoError(t, err, "no two entities share a file name")
		})
	}
}

// GEDCOM import lists evidence in properties that no vocabulary declares.
func TestSeparateSharedIDs_FollowsImportedEvidence(t *testing.T) {
	archive := func(origin string) *GLXFile {
		evidence := func() map[string]any {
			return map[string]any{"citations": []string{"citation-1"}, "sources": []any{"source-1"}, "media": []string{"media-1"}}
		}
		person := mergeTestPerson(origin)
		person.Properties["media"] = []any{"media-1"}
		event := mergeTestEvent(EventTypeBirth, "1850", "", "person-1")
		event.Properties = evidence()

		return &GLXFile{
			Persons:       map[string]*Person{"person-1": person},
			Events:        map[string]*Event{"event-1": event},
			Relationships: map[string]*Relationship{"relationship-1": {Type: "marriage", Participants: []Participant{{Person: "person-1"}}, Properties: evidence()}},
			Sources:       map[string]*Source{"source-1": {Title: origin}},
			Citations:     map[string]*Citation{"citation-1": {SourceID: "source-1"}},
			Media:         map[string]*Media{"media-1": {URI: origin}},
		}
	}

	got, _, err := SeparateSharedIDs(archive("dest"), archive("source"))

	require.NoError(t, err)
	want := map[string]any{"citations": []string{"citation-1-2"}, "sources": []any{"source-1-2"}, "media": []string{"media-1-2"}}
	assert.Equal(t, want, got.Events["event-1-2"].Properties)
	assert.Equal(t, want, got.Relationships["relationship-1-2"].Properties)
	assert.Equal(t, []any{"media-1-2"}, got.Persons["person-1-2"].Properties["media"])
}

func TestSeparateSharedIDs_SameNameWithoutSharedRecords(t *testing.T) {
	dest := &GLXFile{
		Persons: map[string]*Person{"person-1": mergeTestPerson("John Smith")},
		Events:  map[string]*Event{"event-1": mergeTestEvent(EventTypeBirth, "1700", "", "person-1")},
	}
	source := &GLXFile{
		Persons: map[string]*Person{"person-1": mergeTestPerson("John Smith"), "person-2": mergeTestPerson("Al")},
		Events: map[string]*Event{
			"event-1": mergeTestEvent(EventTypeBirth, "1901", "", "person-2"),
			"event-2": mergeTestEvent(EventTypeBirth, "1900", "", "person-1"),
		},
	}

	got, _, err := SeparateSharedIDs(dest, source)

	require.NoError(t, err)
	assert.Contains(t, got.Persons, "person-1-2")
	assert.Equal(t, "person-1-2", got.Events["event-2"].Participants[0].Person)
}

// A reference the source cannot resolve must not name dest's entity (#1668).
func TestSeparateSharedIDs_MissingEntityStaysMissing(t *testing.T) {
	dest := &GLXFile{Persons: map[string]*Person{"person-9": mergeTestPerson("Eve Reed")}}
	source := &GLXFile{
		Persons: map[string]*Person{"person-3": mergeTestPerson("Bea Brook")},
		Relationships: map[string]*Relationship{"relationship-1": {Type: "parent_child", Participants: []Participant{
			{Person: "person-9", Role: "parent"}, {Person: "person-3", Role: "child"},
		}}},
	}

	got, reassigned, err := SeparateSharedIDs(dest, source)

	require.NoError(t, err)
	assert.Equal(t, []ReassignedID{{EntityType: EntityTypePersons, OldID: "person-9", NewID: "person-9-2", Missing: true}}, reassigned)
	assert.Equal(t, "person-9-2", got.Relationships["relationship-1"].Participants[0].Person)
	assert.Len(t, got.Persons, 1, "no entity is made up for it")
}

func TestSeparateSharedIDs_NewIDsAvoidUnresolvedReferences(t *testing.T) {
	dest := &GLXFile{
		Persons: map[string]*Person{"person-1": mergeTestPerson("Eve Reed")},
		Events:  map[string]*Event{"event-a": mergeTestEvent("birth", "1850", "", "Person-1-2")},
	}
	source := &GLXFile{
		Persons: map[string]*Person{"person-1": mergeTestPerson("Ada Finch")},
		Events:  map[string]*Event{"event-b": mergeTestEvent("birth", "1900", "", "person-1-3")},
	}

	got, reassigned, err := SeparateSharedIDs(dest, source)

	require.NoError(t, err)
	assert.Equal(t, []ReassignedID{{EntityType: EntityTypePersons, OldID: "person-1", NewID: "person-1-4"}}, reassigned)
	assert.Equal(t, "person-1-3", got.Events["event-b"].Participants[0].Person)
}

func TestSeparateSharedIDs_NewIDsAreFreeAndShort(t *testing.T) {
	long := "person-" + strings.Repeat("a", MaxEntityIDLength-len("person-"))
	dest := &GLXFile{
		Persons: map[string]*Person{long: mergeTestPerson("One"), "ada": mergeTestPerson("One"), "ADA-2": mergeTestPerson("Taken")},
		Events:  map[string]*Event{"ada-3": {Type: "birth"}},
	}
	source := &GLXFile{Persons: map[string]*Person{long: mergeTestPerson("Two"), "ada": mergeTestPerson("Two")}}

	got, _, err := SeparateSharedIDs(dest, source)

	require.NoError(t, err)
	assert.Contains(t, got.Persons, "ada-4", "IDs that differ only in case share a file name")
	assert.Contains(t, got.Persons, long[:MaxEntityIDLength-2]+"-2")
}

func TestPossibleDuplicateLinks(t *testing.T) {
	dest := &GLXFile{
		Persons: map[string]*Person{"person-1": mergeTestPerson("Ada Finch"), "person-2": mergeTestPerson("John Smith"), "person-3": mergeTestPerson("Hal Brook")},
		Places:  map[string]*Place{"place-1": {Name: "Leeds"}, "place-9": {Name: "Hull"}},
		Events: map[string]*Event{
			"event-1": mergeTestEvent(EventTypeBirth, "1850", "place-1", "person-1"),
			"event-2": mergeTestEvent(EventTypeBirth, "1850", "place-9", "person-3"),
			"event-3": mergeTestEvent(EventTypeDeath, "1901", "place-1", "person-1"),
		},
	}
	source := &GLXFile{
		Persons: map[string]*Person{"person-11": mergeTestPerson("Ada Finch"), "person-12": mergeTestPerson("John Smith"), "person-13": mergeTestPerson("Hal Brook")},
		Places:  map[string]*Place{"place-5": {Name: "Leeds, Yorkshire"}, "place-6": {Name: "Boston"}},
		Events: map[string]*Event{
			"event-11": mergeTestEvent(EventTypeBirth, "1850", "place-5", "person-11"),
			"event-12": mergeTestEvent(EventTypeBirth, "1850", "place-6", "person-13"),
			"event-13": mergeTestEvent(EventTypeDeath, "1901", "place-5", "person-11"),
		},
	}

	links, err := FindPossibleDuplicateLinks(dest, source)
	require.NoError(t, err)
	require.Len(t, links, 1, "John Smith has only a name in common, and Hal Brook was born elsewhere")
	assert.Equal(t, "person-1", links[0].DestPerson)
	assert.Equal(t, "person-11", links[0].SourcePerson)

	dest.MergeArchive(source)
	require.NoError(t, AddPossibleDuplicateLinks(dest, links))
	relationship := dest.Relationships[links[0].RelationshipID]
	require.NotNil(t, relationship)
	assert.Equal(t, RelationshipTypePossiblySamePerson, relationship.Type)
	assert.Contains(t, relationship.Notes[0], "birth year")
	assert.Contains(t, dest.RelationshipTypes, RelationshipTypePossiblySamePerson)

	found, err := FindDuplicates(dest, DuplicateOptions{Threshold: possibleDuplicateCandidate, PersonFilter: "person-11"})
	require.NoError(t, err)
	assert.NotEmpty(t, found.Pairs, "a linked pair is still a possible duplicate")

	// The link is what merge-persons removes when the two are joined.
	merged, err := MergePersons(dest, "person-1", "person-11", MergePersonsOptions{})
	require.NoError(t, err)
	assert.Equal(t, []string{links[0].RelationshipID}, merged.RemovedRelationships)

	_, err = FindPossibleDuplicateLinks(nil, source)
	require.ErrorIs(t, err, ErrNilArchive)
	require.NoError(t, AddPossibleDuplicateLinks(nil, nil))
	require.ErrorIs(t, AddPossibleDuplicateLinks(nil, links), ErrNilArchive)
}

// Relatives and events with IDs of their own hold the first score down, which
// must not hide a pair whose names, dates and places agree.
func TestPossibleDuplicateLinks_SeparateRelativesDoNotHideAMatch(t *testing.T) {
	archive := func(person, relative, birth, death string) *GLXFile {
		return &GLXFile{
			Persons: map[string]*Person{person: mergeTestPerson("Ada Finch"), relative: mergeTestPerson(relative)},
			Places:  map[string]*Place{"born-" + person: {Name: "Leeds"}, "died-" + person: {Name: "Hull"}},
			Events: map[string]*Event{
				"birth-" + person: mergeTestEvent(EventTypeBirth, birth, "born-"+person, person),
				"death-" + person: mergeTestEvent(EventTypeDeath, death, "died-"+person, person),
			},
			Relationships: map[string]*Relationship{"marriage-" + person: {
				Type:         RelationshipTypeMarriage,
				Participants: []Participant{{Person: person, Role: "spouse"}, {Person: relative, Role: "spouse"}},
			}},
		}
	}
	dest, source := archive("ada-a", "tom", "1850", "1900"), archive("ada-b", "will", "1852", "1902")

	found, err := FindCrossArchiveDuplicates(dest, source, DuplicateOptions{Threshold: 0.5})
	require.NoError(t, err)
	require.Empty(t, found.Pairs, "the first score is below an even one")

	links, err := FindPossibleDuplicateLinks(dest, source)
	require.NoError(t, err)
	require.Len(t, links, 1)
	assert.Equal(t, "ada-b", links[0].SourcePerson)
}

func TestPossibleDuplicateLinks_TwinsAreNotLinked(t *testing.T) {
	archive := func(id, name string) *GLXFile {
		return &GLXFile{
			Persons: map[string]*Person{id: mergeTestPerson(name)},
			Places:  map[string]*Place{"place-" + id: {Name: "Leeds"}},
			Events: map[string]*Event{
				"event-1-" + id: mergeTestEvent(EventTypeBirth, "1850", "place-"+id, id),
				"event-2-" + id: mergeTestEvent(EventTypeDeath, "1850", "place-"+id, id),
			},
		}
	}

	links, err := FindPossibleDuplicateLinks(archive("person-1", "John Smith"), archive("person-2", "William Smith"))
	require.NoError(t, err)
	assert.Empty(t, links)
}

func TestPossibleDuplicateLinks_BaptismAndBurialPlaces(t *testing.T) {
	archive := func(person, place string) *GLXFile {
		return &GLXFile{
			Persons: map[string]*Person{person: mergeTestPerson("Hal Brook")},
			Places:  map[string]*Place{"place-" + person: {Name: place}},
			Events: map[string]*Event{
				"event-1-" + person: mergeTestEvent(EventTypeBaptism, "1850", "place-"+person, person),
				"event-2-" + person: mergeTestEvent(EventTypeBurial, "1901", "place-"+person, person),
			},
		}
	}

	links, err := FindPossibleDuplicateLinks(archive("person-1", "Hull"), archive("person-2", "Boston"))
	require.NoError(t, err)
	assert.Empty(t, links, "the places disagree")

	links, err = FindPossibleDuplicateLinks(archive("person-1", "Hull"), archive("person-2", "Hull, Yorkshire"))
	require.NoError(t, err)
	assert.Len(t, links, 1)
}

func TestPossibleDuplicateLinks_SameTownNameElsewhere(t *testing.T) {
	archive := func(person, date, place, parent string) *GLXFile {
		result := &GLXFile{
			Persons: map[string]*Person{person: mergeTestPerson("John Smith")},
			Places:  map[string]*Place{"place-" + person: {Name: place}},
			Events:  map[string]*Event{"event-" + person: mergeTestEvent(EventTypeBirth, date, "place-"+person, person)},
		}
		if parent != "" {
			result.Places["parent-"+person] = &Place{Name: parent}
			result.Places["place-"+person].ParentID = "parent-" + person
		}

		return result
	}
	for _, tc := range []struct {
		name, placeA, parentA, placeB, parentB string
		links                                  int
	}{
		{"other state in the name", "Springfield, Illinois", "", "Springfield, Massachusetts", "", 0},
		{"other state, one country", "Springfield, Illinois, USA", "", "Springfield, Massachusetts, USA", "", 0},
		{"other state as parent", "Springfield", "Illinois", "Springfield", "Massachusetts", 0},
		{"state in the name and as parent", "Springfield, Illinois", "", "Springfield", "illinois", 1},
		{"more levels", "Springfield, Illinois", "", "Springfield, Illinois, USA", "", 1},
		{"no state on one side", "Springfield", "", "Springfield, Illinois", "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			links, err := FindPossibleDuplicateLinks(archive("person-1", "1850", tc.placeA, tc.parentA), archive("person-2", "1852", tc.placeB, tc.parentB))
			require.NoError(t, err)
			assert.Len(t, links, tc.links)
		})
	}
}

func TestAddPossibleDuplicateLinks_KeepsStandardRelationshipTypes(t *testing.T) {
	links := []PossibleDuplicateLink{{RelationshipID: "relationship-1", DestPerson: "a", SourcePerson: "b"}}
	archive := &GLXFile{RelationshipTypes: map[string]*VocabularyEntry{}}
	require.NoError(t, AddPossibleDuplicateLinks(archive, links))
	assert.Contains(t, archive.RelationshipTypes, RelationshipTypeMarriage)
	assert.Contains(t, archive.RelationshipTypes, RelationshipTypePossiblySamePerson)

	custom := &GLXFile{RelationshipTypes: map[string]*VocabularyEntry{"custom": {Label: "Custom"}}}
	require.NoError(t, AddPossibleDuplicateLinks(custom, links))
	assert.Len(t, custom.RelationshipTypes, 2, "a vocabulary of the archive's own only gains the link's type")
}

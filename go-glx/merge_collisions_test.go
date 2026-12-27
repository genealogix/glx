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

func TestFindMergeIDCollisions(t *testing.T) {
	named := func(name string) *Person { return &Person{Properties: map[string]any{"name": name}} }
	dest := &GLXFile{
		Persons: map[string]*Person{"person-1": named("Eve Reed"), "person-2": named("Same Person"), "person-9": named("Dest Nine")},
		Places:  map[string]*Place{"place-1": {Name: "Leeds"}, "place-2": {Name: "York"}},
		Sources: map[string]*Source{"source-1": {Title: "Parish register"}},
	}
	source := &GLXFile{
		Persons: map[string]*Person{"person-1": named("Ada Finch"), "person-2": named("Same Person"), "person-3": named("Bea Brook"), "person-9": named("Source Nine")},
		Places: map[string]*Place{
			"place-1": {Name: "Boston"},
			"place-2": {Name: "Salem"},
			"place-3": {Name: "Ward", ParentHistory: []PlaceParentPeriod{{Value: "place-1", Date: "TO 1816"}, {Value: "place-2", Date: "FROM 1816"}}},
		},
		Sources: map[string]*Source{"source-1": {Title: "Census"}},
		Relationships: map[string]*Relationship{"relationship-1": {Type: "parent_child", Participants: []Participant{
			{Person: "person-1", Role: "parent"}, {Person: "person-2", Role: "parent"}, {Person: "person-3", Role: "child"},
		}}},
		Assertions: map[string]*Assertion{"assertion-1": {
			Subject: EntityRef{Person: "person-3"}, Property: "residence", Value: "place-1", Sources: []string{"source-1"},
		}},
	}

	got, err := FindMergeIDCollisions(dest, source)

	require.NoError(t, err)
	assert.ElementsMatch(t, []MergeIDCollision{
		{EntityType: EntityTypePersons, ID: "person-1", Referrers: []string{"relationships[relationship-1]"}},
		{EntityType: EntityTypePlaces, ID: "place-1", Referrers: []string{"places[place-3]", "assertions[assertion-1]"}},
		{EntityType: EntityTypePlaces, ID: "place-2", Referrers: []string{"places[place-3]"}},
		{EntityType: EntityTypeSources, ID: "source-1", Referrers: []string{"assertions[assertion-1]"}},
	}, got, "person-2 is identical and nothing new refers to person-9")
	assert.Len(t, dest.Persons, 3, "neither archive is modified")

	_, err = FindMergeIDCollisions(nil, source)
	require.ErrorIs(t, err, ErrNilArchive)
}

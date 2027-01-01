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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	glxlib "github.com/genealogix/glx/go-glx"
)

// threeGenArchive builds a small family: grandparent → parent → child.
func threeGenArchive() *glxlib.GLXFile {
	return &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-grandpa": {Properties: map[string]any{"name": "Grandpa Smith"}},
			"person-grandma": {Properties: map[string]any{"name": "Grandma Jones"}},
			"person-father":  {Properties: map[string]any{"name": "Father Smith"}},
			"person-mother":  {Properties: map[string]any{"name": "Mother Brown"}},
			"person-child":   {Properties: map[string]any{"name": "Child Smith"}},
			"person-adopted": {Properties: map[string]any{"name": "Adopted Child"}},
		},
		Events: map[string]*glxlib.Event{
			"event-birth-grandpa": {Type: glxlib.EventTypeBirth, Date: "1820", Participants: []glxlib.Participant{{Person: "person-grandpa", Role: "principal"}}},
			"event-birth-grandma": {Type: glxlib.EventTypeBirth, Date: "1825", Participants: []glxlib.Participant{{Person: "person-grandma", Role: "principal"}}},
			"event-birth-father":  {Type: glxlib.EventTypeBirth, Date: "1850", Participants: []glxlib.Participant{{Person: "person-father", Role: "principal"}}},
			"event-death-father":  {Type: glxlib.EventTypeDeath, Date: "1920", Participants: []glxlib.Participant{{Person: "person-father", Role: "principal"}}},
			"event-birth-mother":  {Type: glxlib.EventTypeBirth, Date: "1855", Participants: []glxlib.Participant{{Person: "person-mother", Role: "principal"}}},
			"event-birth-child":   {Type: glxlib.EventTypeBirth, Date: "1880", Participants: []glxlib.Participant{{Person: "person-child", Role: "principal"}}},
			"event-birth-adopted": {Type: glxlib.EventTypeBirth, Date: "1885", Participants: []glxlib.Participant{{Person: "person-adopted", Role: "principal"}}},
		},
		Relationships: map[string]*glxlib.Relationship{
			"rel-gp-father": {
				Type: "parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-grandpa", Role: "parent"},
					{Person: "person-father", Role: "child"},
				},
			},
			"rel-gm-father": {
				Type: "biological_parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-grandma", Role: "parent"},
					{Person: "person-father", Role: "child"},
				},
			},
			"rel-father-child": {
				Type: "parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-father", Role: "parent"},
					{Person: "person-child", Role: "child"},
				},
			},
			"rel-mother-child": {
				Type: "parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-mother", Role: "parent"},
					{Person: "person-child", Role: "child"},
				},
			},
			"rel-father-adopted": {
				Type: "adoptive_parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-father", Role: "parent"},
					{Person: "person-adopted", Role: "child"},
				},
			},
		},
	}
}

func TestFindParents(t *testing.T) {
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	parents := findParents(tc, "person-child")
	assert.Len(t, parents, 2)

	ids := []string{parents[0].personID, parents[1].personID}
	assert.Contains(t, ids, "person-father")
	assert.Contains(t, ids, "person-mother")
}

func TestFindParents_NoParents(t *testing.T) {
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	parents := findParents(tc, "person-grandpa")
	assert.Empty(t, parents)
}

func TestFindChildren(t *testing.T) {
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	children := findChildren(tc, "person-father")
	assert.Len(t, children, 2)

	ids := []string{children[0].personID, children[1].personID}
	assert.Contains(t, ids, "person-child")
	assert.Contains(t, ids, "person-adopted")
}

func TestFindChildren_NoChildren(t *testing.T) {
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	children := findChildren(tc, "person-child")
	assert.Empty(t, children)
}

func TestFindChildren_AdoptiveRelType(t *testing.T) {
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	children := findChildren(tc, "person-father")
	for _, c := range children {
		if c.personID == "person-adopted" {
			assert.Equal(t, "adoptive_parent_child", c.relType)

			return
		}
	}
	t.Fatal("expected to find adopted child")
}

func TestBuildAncestorTree(t *testing.T) {
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	root := buildAncestorTree(tc, "person-child", 0, 0, make(map[string]bool))

	assert.Equal(t, "person-child", root.PersonID)
	assert.Equal(t, "Child Smith", root.Name)
	assert.Len(t, root.Children, 2) // father, mother

	// Find father node
	var fatherNode *treeNode
	for _, c := range root.Children {
		if c.PersonID == "person-father" {
			fatherNode = c
		}
	}
	require.NotNil(t, fatherNode)
	assert.Len(t, fatherNode.Children, 2) // grandpa, grandma
}

func TestBuildAncestorTree_MaxGen(t *testing.T) {
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	root := buildAncestorTree(tc, "person-child", 1, 0, make(map[string]bool))

	assert.Equal(t, "person-child", root.PersonID)
	assert.Len(t, root.Children, 2) // father, mother

	// Parents should have no children (generation limit reached)
	for _, c := range root.Children {
		assert.Empty(t, c.Children)
	}
}

func TestBuildDescendantTree(t *testing.T) {
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	root := buildDescendantTree(tc, "person-grandpa", 0, 0, make(map[string]bool))

	assert.Equal(t, "person-grandpa", root.PersonID)
	assert.Len(t, root.Children, 1) // father

	fatherNode := root.Children[0]
	assert.Equal(t, "person-father", fatherNode.PersonID)
	assert.Len(t, fatherNode.Children, 2) // child, adopted
}

func TestBuildDescendantTree_MaxGen(t *testing.T) {
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	root := buildDescendantTree(tc, "person-grandpa", 1, 0, make(map[string]bool))

	assert.Len(t, root.Children, 1)
	assert.Empty(t, root.Children[0].Children) // generation limit
}

func TestBuildAncestorTree_CycleDetection(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-a": {Properties: map[string]any{"name": "Person A"}},
			"person-b": {Properties: map[string]any{"name": "Person B"}},
		},
		Relationships: map[string]*glxlib.Relationship{
			"rel-1": {
				Type: "parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-a", Role: "parent"},
					{Person: "person-b", Role: "child"},
				},
			},
			"rel-2": {
				Type: "parent_child",
				Participants: []glxlib.Participant{
					{Person: "person-b", Role: "parent"},
					{Person: "person-a", Role: "child"},
				},
			},
		},
	}

	tc := newTreeContext(archive)

	// Should terminate without infinite loop
	root := buildAncestorTree(tc, "person-a", 0, 0, make(map[string]bool))
	assert.Equal(t, "person-a", root.PersonID)
}

func TestMakeTreeNode(t *testing.T) {
	archive := threeGenArchive()

	node := makeTreeNode(archive, glxlib.NewEventEvidenceIndex(archive), "person-father")
	assert.Equal(t, "Father Smith", node.Name)
	assert.Equal(t, "(1850 – 1920)", node.Dates)

	node = makeTreeNode(archive, glxlib.NewEventEvidenceIndex(archive), "person-grandpa")
	assert.Equal(t, "Grandpa Smith", node.Name)
	assert.Equal(t, "(b. 1820)", node.Dates)
}

func TestMakeTreeNode_UnknownPerson(t *testing.T) {
	archive := threeGenArchive()

	node := makeTreeNode(archive, glxlib.NewEventEvidenceIndex(archive), "person-nonexistent")
	assert.Equal(t, "(unknown)", node.Name)
	assert.Empty(t, node.Dates)
}

func TestFormatRelType(t *testing.T) {
	assert.Equal(t, "biological", formatRelType("biological_parent_child"))
	assert.Equal(t, "adoptive", formatRelType("adoptive_parent_child"))
	assert.Equal(t, "foster", formatRelType("foster_parent_child"))
	assert.Equal(t, "step", formatRelType("step_parent"))
	assert.Equal(t, "parent_child", formatRelType("parent_child"))
}

func TestShowAncestors_CompleteFamily(t *testing.T) {
	err := showAncestors("../docs/examples/complete-family", "person-jane-smith-1876", 0)
	require.NoError(t, err)
}

func TestShowDescendants_CompleteFamily(t *testing.T) {
	err := showDescendants("../docs/examples/complete-family", "person-john-smith-1850", 0)
	require.NoError(t, err)
}

func TestShowAncestors_PersonNotFound(t *testing.T) {
	err := showAncestors("../docs/examples/complete-family", "person-nonexistent", 0)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestShowDescendants_PersonNotFound(t *testing.T) {
	err := showDescendants("../docs/examples/complete-family", "person-nonexistent", 0)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestFindParents_IgnoresNonParentChild(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-a": {Properties: map[string]any{"name": "A"}},
			"person-b": {Properties: map[string]any{"name": "B"}},
		},
		Relationships: map[string]*glxlib.Relationship{
			"rel-marriage": {
				Type: "marriage",
				Participants: []glxlib.Participant{
					{Person: "person-a", Role: "spouse"},
					{Person: "person-b", Role: "spouse"},
				},
			},
		},
	}

	tc := newTreeContext(archive)
	parents := findParents(tc, "person-a")
	assert.Empty(t, parents)
}

func TestFormatNodeLabel(t *testing.T) {
	node := &treeNode{
		PersonID: "person-abc",
		Name:     "John Smith",
		Dates:    "(b. 1850)",
	}
	assert.Equal(t, "John Smith  (b. 1850)  person-abc", formatNodeLabel(node))

	node.Dates = ""
	assert.Equal(t, "John Smith  person-abc", formatNodeLabel(node))
}

// --- Ancestor research suggestions ---

func TestAncestorSuggestions_NoParents(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-orphan": {Properties: map[string]any{
				"name": "Jane Miller",
			}},
		},
		Relationships: map[string]*glxlib.Relationship{},
		Events: map[string]*glxlib.Event{
			"event-birth-orphan": {
				Type:    glxlib.EventTypeBirth,
				Date:    "ABT 1832",
				PlaceID: "place-va",
				Participants: []glxlib.Participant{
					{Person: "person-orphan", Role: "principal"},
				},
			},
		},
		Places: map[string]*glxlib.Place{
			"place-us": {Name: "United States", Type: glxlib.PlaceTypeCountry},
			"place-va": {Name: "Virginia", Type: glxlib.PlaceTypeState, ParentID: "place-us"},
		},
		Sources:    map[string]*glxlib.Source{},
		Citations:  map[string]*glxlib.Citation{},
		Assertions: map[string]*glxlib.Assertion{},
	}

	tc := newTreeContext(archive)
	suggestions := buildAncestorSuggestions(tc, "person-orphan", archive)

	require.NotEmpty(t, suggestions, "should suggest research when no parents found")

	hasParentGap := false
	for _, s := range suggestions {
		if s.Category == "gap" {
			hasParentGap = true
		}
	}
	assert.True(t, hasParentGap, "should flag missing parents as a gap")
}

func TestAncestorSuggestions_SuggestsCensus(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-orphan": {Properties: map[string]any{
				"name": "Jane Miller",
			}},
		},
		Relationships: map[string]*glxlib.Relationship{},
		Events: map[string]*glxlib.Event{
			"event-birth-orphan": {
				Type:    glxlib.EventTypeBirth,
				Date:    "ABT 1832",
				PlaceID: "place-boston",
				Participants: []glxlib.Participant{
					{Person: "person-orphan", Role: "principal"},
				},
			},
		},
		Places: map[string]*glxlib.Place{
			"place-us":     {Name: "United States", Type: glxlib.PlaceTypeCountry},
			"place-boston": {Name: "Boston", Type: glxlib.PlaceTypeCity, ParentID: "place-us"},
		},
		Sources:    map[string]*glxlib.Source{},
		Citations:  map[string]*glxlib.Citation{},
		Assertions: map[string]*glxlib.Assertion{},
	}

	tc := newTreeContext(archive)
	suggestions := buildAncestorSuggestions(tc, "person-orphan", archive)

	hasCensus := false
	for _, s := range suggestions {
		if s.Category == "census" {
			hasCensus = true
		}
	}
	assert.True(t, hasCensus, "should suggest census searches")
}

func TestAncestorSuggestions_WithParents_FlagsGrandparents(t *testing.T) {
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	// person-mother has no parents in the archive
	suggestions := buildAncestorSuggestions(tc, "person-child", archive)

	hasMotherGap := false
	for _, s := range suggestions {
		if s.Category == "gap" && s.PersonID == "person-mother" {
			hasMotherGap = true
		}
	}
	assert.True(t, hasMotherGap, "should flag missing parents for mother (grandparent gap)")
}

func TestAncestorSuggestions_Highlights1880(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-a": {Properties: map[string]any{
				"name": "Person A",
			}},
		},
		Relationships: map[string]*glxlib.Relationship{},
		Events: map[string]*glxlib.Event{
			"event-birth-a": {
				Type:    glxlib.EventTypeBirth,
				Date:    "1850",
				PlaceID: "place-boston",
				Participants: []glxlib.Participant{
					{Person: "person-a", Role: "principal"},
				},
			},
		},
		Places: map[string]*glxlib.Place{
			"place-us":     {Name: "United States", Type: glxlib.PlaceTypeCountry},
			"place-boston": {Name: "Boston", Type: glxlib.PlaceTypeCity, ParentID: "place-us"},
		},
		Sources:    map[string]*glxlib.Source{},
		Citations:  map[string]*glxlib.Citation{},
		Assertions: map[string]*glxlib.Assertion{},
	}

	tc := newTreeContext(archive)
	suggestions := buildAncestorSuggestions(tc, "person-a", archive)

	has1880 := false
	for _, s := range suggestions {
		if s.Category == "census" && s.Priority == "high" && s.Year == 1880 {
			has1880 = true
		}
	}
	assert.True(t, has1880, "should highlight 1880 census as high priority for parent research")
}

func TestAncestorSuggestions_BirthEventWithPlace(t *testing.T) {
	archive := &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"person-orphan": {Properties: map[string]any{
				"name": "Jane Miller",
			}},
		},
		Relationships: map[string]*glxlib.Relationship{},
		Events: map[string]*glxlib.Event{
			"event-birth-orphan": {
				Type:    glxlib.EventTypeBirth,
				Date:    "ABT 1832",
				PlaceID: "place-va",
				Participants: []glxlib.Participant{
					{Person: "person-orphan", Role: "principal"},
				},
			},
		},
		Places: map[string]*glxlib.Place{
			"place-us": {Name: "United States", Type: glxlib.PlaceTypeCountry},
			"place-va": {Name: "Virginia", Type: glxlib.PlaceTypeState, ParentID: "place-us"},
		},
		Sources:    map[string]*glxlib.Source{},
		Citations:  map[string]*glxlib.Citation{},
		Assertions: map[string]*glxlib.Assertion{},
	}

	tc := newTreeContext(archive)
	suggestions := buildAncestorSuggestions(tc, "person-orphan", archive)

	require.NotEmpty(t, suggestions, "should generate suggestions from birth event")

	hasCensus := false
	hasLocation := false
	for _, s := range suggestions {
		if s.Category == "census" {
			hasCensus = true
			if s.Year == 1850 {
				// Should include Virginia in the message
				assert.Contains(t, s.Message, "Virginia")
				hasLocation = true
			}
		}
	}
	assert.True(t, hasCensus, "should suggest census from birth event")
	assert.True(t, hasLocation, "should resolve place name from birth event PlaceID")
}

func TestAncestorSuggestions_PersonWithAllAncestors(t *testing.T) {
	// person-father has parents (grandpa, grandma) — no gap for father
	archive := threeGenArchive()
	tc := newTreeContext(archive)

	suggestions := buildAncestorSuggestions(tc, "person-father", archive)

	hasFatherGap := false
	for _, s := range suggestions {
		if s.Category == "gap" && s.PersonID == "person-father" {
			hasFatherGap = true
		}
	}
	assert.False(t, hasFatherGap, "should not flag gap for person who has parents")
}

// TestBuildAncestorTree_DuplicateRelationship checks that two relationships
// recording the same parent-child link draw the parent once (#1506).
func TestBuildAncestorTree_DuplicateRelationship(t *testing.T) {
	archive := threeGenArchive()
	archive.Relationships["rel-father-child-again"] = &glxlib.Relationship{
		Type: "parent_child",
		Participants: []glxlib.Participant{
			{Person: "person-father", Role: "parent"},
			{Person: "person-child", Role: "child"},
		},
	}
	tc := newTreeContext(archive)

	assert.Len(t, findParents(tc, "person-child"), 2)
	assert.Len(t, findChildren(tc, "person-father"), 2)

	root := buildAncestorTree(tc, "person-child", 0, 0, make(map[string]bool))
	require.Len(t, root.Children, 2)
	assert.Equal(t, "person-father", root.Children[0].PersonID)
	assert.Equal(t, "person-mother", root.Children[1].PersonID)
}

// TestDedupeRelatedPersons_AcceptedWins checks that when two copies of one
// link differ in standing, the collapsed edge is accepted whichever copy
// comes first (#1506).
func TestDedupeRelatedPersons_AcceptedWins(t *testing.T) {
	accepted := treeRelPerson{personID: "person-father", relType: "parent_child"}
	hypo := treeRelPerson{personID: "person-father", relType: "Parent_Child", hypothetical: true}
	other := treeRelPerson{personID: "person-mother", relType: "parent_child", hypothetical: true}

	for name, in := range map[string][]treeRelPerson{
		"hypothetical first": {hypo, other, accepted},
		"accepted first":     {accepted, other, hypo},
	} {
		t.Run(name, func(t *testing.T) {
			out := dedupeRelatedPersons(in)
			require.Len(t, out, 2)
			assert.Equal(t, "person-father", out[0].personID)
			assert.False(t, out[0].hypothetical)
			assert.True(t, out[1].hypothetical, "a distinct person keeps its own standing")
		})
	}

	both := dedupeRelatedPersons([]treeRelPerson{hypo, hypo})
	require.Len(t, both, 1)
	assert.True(t, both[0].hypothetical, "two hypothetical copies stay hypothetical")
}

// TestDedupeRelatedPersons_GenericBesideSpecific checks that a generic
// parent_child edge beside a specific one for the same person is drawn once,
// with the specific type, while two specific types stay apart (#1506).
func TestDedupeRelatedPersons_GenericBesideSpecific(t *testing.T) {
	generic := treeRelPerson{personID: "person-father", relType: "parent_child"}
	bio := treeRelPerson{personID: "person-father", relType: "biological_parent_child"}
	adoptive := treeRelPerson{personID: "person-father", relType: "adoptive_parent_child"}

	for name, in := range map[string][]treeRelPerson{
		"generic first":  {generic, bio},
		"specific first": {bio, generic},
	} {
		t.Run(name, func(t *testing.T) {
			out := dedupeRelatedPersons(in)
			require.Len(t, out, 1)
			assert.Equal(t, "biological_parent_child", out[0].relType)
		})
	}

	assert.Len(t, dedupeRelatedPersons([]treeRelPerson{bio, adoptive}), 2,
		"biological and adoptive links are different facts")
}

// TestDedupeRelatedPersons_StandingDecidesType checks that when an accepted
// generic parent_child edge meets a hypothetical specific one, the accepted
// generic type is shown, not the hypothetical specific type, in either order;
// and that with equal standing the specific type is kept (#1506).
func TestDedupeRelatedPersons_StandingDecidesType(t *testing.T) {
	generic := treeRelPerson{personID: "person-father", relType: "parent_child"}
	hypoBio := treeRelPerson{personID: "person-father", relType: "biological_parent_child", hypothetical: true}

	for name, in := range map[string][]treeRelPerson{
		"generic first":  {generic, hypoBio},
		"specific first": {hypoBio, generic},
	} {
		t.Run(name, func(t *testing.T) {
			out := dedupeRelatedPersons(in)
			require.Len(t, out, 1)
			assert.Equal(t, "parent_child", out[0].relType)
			assert.False(t, out[0].hypothetical)
		})
	}

	bio := treeRelPerson{personID: "person-father", relType: "biological_parent_child"}
	for name, in := range map[string][]treeRelPerson{
		"generic first":  {generic, bio},
		"specific first": {bio, generic},
	} {
		t.Run("tie "+name, func(t *testing.T) {
			out := dedupeRelatedPersons(in)
			require.Len(t, out, 1)
			assert.Equal(t, "biological_parent_child", out[0].relType)
		})
	}
}

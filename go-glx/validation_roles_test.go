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

// roleContextWarnings returns the applies_to warnings from validating archive.
func roleContextWarnings(t *testing.T, archive *GLXFile) []ValidationWarning {
	t.Helper()
	result := archive.Validate()
	require.Empty(t, result.Errors)

	var out []ValidationWarning
	for _, w := range result.Warnings {
		if strings.Contains(w.Message, "applies_to") {
			out = append(out, w)
		}
	}

	return out
}

func roleContextArchive() *GLXFile {
	return &GLXFile{
		Persons: map[string]*Person{"person-a": {}, "person-b": {}},
		ParticipantRoles: map[string]*VocabularyEntry{
			"principal": {Label: "Principal", AppliesTo: []string{RoleContextEvent}},
			"sibling":   {Label: "Sibling", AppliesTo: []string{RoleContextRelationship}},
			"guardian":  {Label: "Guardian", AppliesTo: []string{RoleContextEvent, RoleContextRelationship}},
			"anything":  {Label: "Custom role without applies_to"},
			"empty":     {Label: "Custom role with empty applies_to", AppliesTo: []string{}},
		},
	}
}

func TestValidateParticipantRoleContexts(t *testing.T) {
	t.Run("event-only role on a relationship warns", func(t *testing.T) {
		archive := roleContextArchive()
		archive.Relationships = map[string]*Relationship{
			"rel-1": {Participants: []Participant{
				{Person: "person-a", Role: "principal"},
				{Person: "person-b", Role: "sibling"},
			}},
		}

		warnings := roleContextWarnings(t, archive)
		require.Len(t, warnings, 1)
		assert.Equal(t, EntityTypeRelationships, warnings[0].SourceType)
		assert.Equal(t, "rel-1", warnings[0].SourceID)
		assert.Equal(t, "participants[0].role", warnings[0].Field)
		assert.Contains(t, warnings[0].Message, "role 'principal' is used on a relationship, but its applies_to is [event]")
	})

	t.Run("relationship-only role on an event warns", func(t *testing.T) {
		archive := roleContextArchive()
		archive.Events = map[string]*Event{
			"event-1": {Participants: []Participant{
				{Person: "person-a", Role: "principal"},
				{Person: "person-b", Role: "sibling"},
			}},
		}

		warnings := roleContextWarnings(t, archive)
		require.Len(t, warnings, 1)
		assert.Equal(t, EntityTypeEvents, warnings[0].SourceType)
		assert.Equal(t, "participants[1].role", warnings[0].Field)
		assert.Contains(t, warnings[0].Message, "used on an event")
	})

	t.Run("roles valid in both contexts, omitted applies_to and no role do not warn", func(t *testing.T) {
		archive := roleContextArchive()
		archive.Events = map[string]*Event{
			"event-1": {Participants: []Participant{
				{Person: "person-a", Role: "guardian"},
				{Person: "person-b", Role: "anything"},
				{Person: "person-b", Role: "empty"},
				{Person: "person-b"},
			}},
		}
		archive.Relationships = map[string]*Relationship{
			"rel-1": {Participants: []Participant{
				{Person: "person-a", Role: "guardian"},
				{Person: "person-b", Role: "anything"},
				{Person: "person-b", Role: "empty"},
			}},
		}

		assert.Empty(t, roleContextWarnings(t, archive))
	})

	t.Run("assertion participant takes its subject's context", func(t *testing.T) {
		archive := roleContextArchive()
		archive.Events = map[string]*Event{
			"event-1": {Participants: []Participant{{Person: "person-a", Role: "principal"}}},
		}
		archive.Relationships = map[string]*Relationship{
			"rel-1": {Participants: []Participant{
				{Person: "person-a", Role: "sibling"},
				{Person: "person-b", Role: "sibling"},
			}},
		}
		archive.Assertions = map[string]*Assertion{
			"assertion-on-event": {
				Subject:     EntityRef{Event: "event-1"},
				Participant: &Participant{Person: "person-b", Role: "sibling"},
			},
			"assertion-on-rel": {
				Subject:     EntityRef{Relationship: "rel-1"},
				Participant: &Participant{Person: "person-b", Role: "sibling"},
			},
		}

		warnings := roleContextWarnings(t, archive)
		require.Len(t, warnings, 1)
		assert.Equal(t, EntityTypeAssertions, warnings[0].SourceType)
		assert.Equal(t, "assertion-on-event", warnings[0].SourceID)
		assert.Equal(t, "participant.role", warnings[0].Field)
	})

	t.Run("unknown role is an error, not an applies_to warning", func(t *testing.T) {
		archive := roleContextArchive()
		archive.Events = map[string]*Event{
			"event-1": {Participants: []Participant{{Person: "person-a", Role: "no_such_role"}}},
		}

		result := archive.Validate()
		require.Len(t, result.Errors, 1)
		for _, w := range result.Warnings {
			assert.NotContains(t, w.Message, "applies_to")
		}
	})
}

// TestStandardParticipantRolesDeclareAppliesTo pins the decisions made for
// #499 and #526: every standard role declares applies_to, and roles that glx
// itself or common records place on events (GEDCOM import writes spouse on
// marriage events and parent/child from ASSO ROLE; a census names its head)
// accept the event context.
func TestStandardParticipantRolesDeclareAppliesTo(t *testing.T) {
	archive := &GLXFile{}
	require.NoError(t, LoadStandardVocabulariesIntoGLX(archive))

	for key, entry := range archive.ParticipantRoles {
		assert.NotEmpty(t, entry.AppliesTo, "standard role %q must declare applies_to", key)
	}

	both := []string{RoleContextEvent, RoleContextRelationship}
	want := map[string][]string{
		ParticipantRoleSpouse:             both,
		ParticipantRoleParent:             both,
		ParticipantRoleChild:              both,
		ParticipantRoleGuardian:           both,
		ParticipantRoleWard:               both,
		ParticipantRoleHouseholdHead:      both,
		ParticipantRoleBoarder:            both,
		ParticipantRoleGodparent:          both,
		ParticipantRoleWitness:            {RoleContextEvent},
		ParticipantRoleSubject:            {RoleContextEvent},
		ParticipantRoleEnumerator:         {RoleContextEvent},
		ParticipantRoleAttendingPhysician: {RoleContextEvent},
		ParticipantRoleRegistrar:          {RoleContextEvent},
		ParticipantRoleBondsman:           {RoleContextEvent},
		ParticipantRoleTestator:           {RoleContextEvent},
		ParticipantRoleExecutor:           {RoleContextEvent},
		ParticipantRoleLegatee:            {RoleContextEvent},
		ParticipantRoleBeneficiary:        {RoleContextEvent},
		ParticipantRoleGrantor:            {RoleContextEvent},
		ParticipantRoleGrantee:            {RoleContextEvent},
		ParticipantRoleAdjoiningOwner:     {RoleContextEvent},
		ParticipantRoleSibling:            {RoleContextRelationship},
		ParticipantRoleFosterParent:       {RoleContextRelationship},
		ParticipantRoleFosterChild:        {RoleContextRelationship},
		ParticipantRoleStepParent:         {RoleContextRelationship},
		ParticipantRoleStepChild:          {RoleContextRelationship},
	}
	for role, contexts := range want {
		entry, ok := archive.ParticipantRoles[role]
		if assert.True(t, ok, "standard vocabulary must define role %q", role) {
			assert.ElementsMatch(t, contexts, entry.AppliesTo, "applies_to of %q", role)
		}
	}
}

func TestStandardVocabulariesLandTerritorySearchResults(t *testing.T) {
	archive := &GLXFile{}
	require.NoError(t, LoadStandardVocabulariesIntoGLX(archive))

	assert.Contains(t, archive.EventTypes, EventTypeLandTransaction)
	assert.Equal(t, "legal", archive.EventTypes[EventTypeLandTransaction].Category)
	assert.Empty(t, archive.EventTypes[EventTypeLandTransaction].GEDCOM, "land_transaction has no dedicated GEDCOM tag; export support is tracked in #1320/#1321")
	assert.Contains(t, archive.PlaceTypes, PlaceTypeTerritory)
	assert.Contains(t, archive.SearchResultTypes, SearchResultUnavailable)
	assert.Contains(t, archive.SearchResultTypes, SearchResultRequiresVisit)
}

// Only a couple relationship may leave its other participant out (#1243).
func TestValidateSingleParticipantRelationships(t *testing.T) {
	one := func(relType string) *Relationship {
		return &Relationship{Type: relType, Participants: []Participant{{Person: "p-a"}}}
	}
	archive := &GLXFile{Relationships: map[string]*Relationship{
		"rel-child":    one(RelationshipTypeParentChild),
		"rel-same":     one(RelationshipTypePossiblySamePerson),
		"rel-marriage": one(RelationshipTypeMarriage),
		"rel-partner":  one(RelationshipTypePartner),
	}}
	result := &ValidationResult{}
	archive.validateSingleParticipantRelationships(result)

	ids := make([]string, 0, len(result.Errors))
	for _, e := range result.Errors {
		ids = append(ids, e.SourceID)
	}
	assert.ElementsMatch(t, []string{"rel-child", "rel-same"}, ids)
}

func TestValidateDuplicateParticipants(t *testing.T) {
	archive := &GLXFile{
		Persons: map[string]*Person{"person-a": {}, "person-b": {}},
		Events: map[string]*Event{"event-1": {Type: EventTypeBirth, Participants: []Participant{
			{Person: "person-a", Role: "principal"},
			{Person: "person-b", Role: "witness"},
			{Person: "person-b", Role: "witness"},
			{Person: "person-a", Role: "witness"},
			// Same person and role, different notes: a distinct appearance.
			{Person: "person-a", Role: "witness", Notes: NoteList{"Second signature"}},
		}}},
		Relationships: map[string]*Relationship{"rel-1": {Type: RelationshipTypeAssociate, Participants: []Participant{
			{Person: "person-a"}, {Person: "person-b"}, {Person: "person-a"},
		}}},
	}
	require.NoError(t, MergeStandardVocabularies(archive))

	var warnings []ValidationWarning
	for _, warning := range archive.Validate().Warnings {
		if strings.Contains(warning.Message, "already appears") {
			warnings = append(warnings, warning)
		}
	}
	require.Len(t, warnings, 2)
	assert.Equal(t, EntityTypeEvents, warnings[0].SourceType)
	assert.Equal(t, "participants[2]", warnings[0].Field)
	assert.Contains(t, warnings[0].Message, "person 'person-b' already appears with role 'witness' at participants[1]")
	assert.Equal(t, EntityTypeRelationships, warnings[1].SourceType)
	assert.Contains(t, warnings[1].Message, "person 'person-a' already appears with no role at participants[0]")
}

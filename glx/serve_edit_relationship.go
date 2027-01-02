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
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

// YAML keys of the relationship fields only the relationship form edits.
const (
	relationshipStartEventKey = "start_event"
	relationshipEndEventKey   = "end_event"
)

// maxEventLabelNames bounds the people named in an event's picker label, so a
// census does not list its whole household.
const maxEventLabelNames = 3

// relationshipRowDTO is one relationship on a person's page.
type relationshipRowDTO struct {
	ID           string           `json:"id"`
	TypeLabel    string           `json:"typeLabel"`
	Participants []participantDTO `json:"participants"`
}

// handlePersonRelationships lists the relationships a person is in. The
// profile's family section names relatives, not the records that link them,
// and leaves out relationships that are not family.
func (s *viewerServer) handlePersonRelationships(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.archive.Persons[id] == nil {
		writeJSONError(w, http.StatusNotFound, "person not found: "+id)

		return
	}
	rows := []relationshipRowDTO{}
	for _, relID := range sortedKeys(s.archive.Relationships) {
		rel := s.archive.Relationships[relID]
		if rel == nil || participantRole(id, rel.Participants) == roleAbsent {
			continue
		}
		label := rel.Type
		if entry := s.archive.RelationshipTypes[rel.Type]; entry != nil && entry.Label != "" {
			label = entry.Label
		}
		rows = append(rows, relationshipRowDTO{
			ID: relID, TypeLabel: label, Participants: s.participantDTOs(rel.Participants),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{glxlib.EntityTypeRelationships.String(): rows})
}

type eventOptionDTO struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Label string `json:"label"`
}

// handleEditEvents lists the archive's events for the relationship form's
// pickers, e.g. "Marriage, 1845: Robert Webb, Mary Lane".
func (s *viewerServer) handleEditEvents(w http.ResponseWriter, _ *http.Request) {
	events := make([]eventOptionDTO, 0, len(s.archive.Events))
	for _, id := range sortedKeys(s.archive.Events) {
		event := s.archive.Events[id]
		if event == nil {
			continue
		}
		title := strings.TrimSpace(event.Title)
		events = append(events, eventOptionDTO{ID: id, Name: title, Label: s.eventOptionLabel(event, title)})
	}
	sort.SliceStable(events, func(i, j int) bool {
		return strings.ToLower(events[i].Label) < strings.ToLower(events[j].Label)
	})
	writeJSON(w, http.StatusOK, map[string]any{glxlib.EntityTypeEvents.String(): events})
}

func (s *viewerServer) eventOptionLabel(event *glxlib.Event, title string) string {
	if title == "" {
		title = eventLabel(event.Type)
	}
	label := strings.Join(nonEmpty(title, string(event.Date)), ", ")

	names := make([]string, 0, maxEventLabelNames)
	for i, p := range event.Participants {
		if i == maxEventLabelNames {
			names = append(names, fmt.Sprintf("and %d more", len(event.Participants)-i))

			break
		}
		names = append(names, personName(s.archive, p.Person))
	}
	if len(names) == 0 {
		return label
	}

	return label + ": " + strings.Join(names, ", ")
}

// relationshipEditDTO is the relationship form's current state. Its fields work
// as they do in eventEditDTO.
type relationshipEditDTO struct {
	ID           string           `json:"id"`
	File         string           `json:"file"`
	Version      string           `json:"version"`
	Type         string           `json:"type"`
	StartEventID string           `json:"startEventId"`
	EndEventID   string           `json:"endEventId"`
	Participants []participantDTO `json:"participants"`
	Notes        []string         `json:"notes"`
	Assertions   int              `json:"assertions"`
}

type relationshipUpdateRequest struct {
	Version      string            `json:"version"`
	Type         string            `json:"type"`
	StartEventID string            `json:"startEventId"`
	EndEventID   string            `json:"endEventId"`
	Participants []participantEdit `json:"participants"`
	Notes        []string          `json:"notes"`
}

func (s *viewerServer) handleRelationshipEditForm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.archive.Relationships[id] == nil {
		writeJSONError(w, http.StatusNotFound, "relationship not found: "+id)

		return
	}
	stored, err := s.readRecordFile(glxlib.EntityTypeRelationships, id, holdsRelationship(id))
	if err != nil {
		writeEditError(w, err)

		return
	}
	rel := stored.fragment.Relationships[id]

	form := relationshipEditDTO{
		ID: id, File: stored.relPath, Version: stored.version,
		Type: rel.Type, StartEventID: rel.StartEvent, EndEventID: rel.EndEvent,
		Participants: s.participantDTOs(rel.Participants),
		Notes:        notesToStrings(rel.Notes),
	}
	for _, assertion := range s.archive.Assertions {
		if assertion != nil && assertion.Subject.Relationship == id {
			form.Assertions++
		}
	}
	writeJSON(w, http.StatusOK, form)
}

func (s *viewerServer) handleUpdateRelationship(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.archive.Relationships[id] == nil {
		writeJSONError(w, http.StatusNotFound, "relationship not found: "+id)

		return
	}
	var req relationshipUpdateRequest
	if err := decodeEditRequest(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())

		return
	}
	relPath, err := s.updateRelationship(id, &req)
	if err != nil {
		writeEditError(w, err)

		return
	}
	s.finishWrite(w, http.StatusOK, glxlib.EntityTypeRelationships, id, relPath, "Edit")
}

// holdsRelationship reports whether a file's fragment defines the relationship.
func holdsRelationship(id string) func(*glxlib.GLXFile) bool {
	return func(frag *glxlib.GLXFile) bool { return frag.Relationships[id] != nil }
}

// updateRelationship applies a form edit to the file that holds the
// relationship and returns that file's path. The whole archive is validated
// with the change in place.
func (s *viewerServer) updateRelationship(id string, req *relationshipUpdateRequest) (string, error) {
	stored, archive, err := s.loadRecordForUpdate(
		glxlib.EntityTypeRelationships, id, req.Version, holdsRelationship(id),
	)
	if err != nil {
		return "", err
	}
	rel := stored.fragment.Relationships[id]
	updated, err := applyRelationshipEdit(archive, rel, req)
	if err != nil {
		return "", err
	}
	if err := refuseNewDuplicate(archive, id, rel, updated); err != nil {
		return "", err
	}
	partial := &glxlib.GLXFile{Relationships: map[string]*glxlib.Relationship{id: updated}}
	if err := runWholeArchiveValidate(archive, partial); err != nil {
		return "", err
	}

	stored.fragment.Relationships[id] = updated

	return stored.relPath, s.saveRecord(stored, &recordChange{
		entityType: glxlib.EntityTypeRelationships, id: id,
		fields: []fieldChange{
			{recordTypeKey, rel.Type, updated.Type},
			{relationshipStartEventKey, rel.StartEvent, updated.StartEvent},
			{relationshipEndEventKey, rel.EndEvent, updated.EndEvent},
		},
		oldNotes: rel.Notes, notes: updated.Notes,
		participants: updated.Participants, participantEdits: req.Participants,
	})
}

// applyRelationshipEdit returns a copy of rel with the form's changes applied.
// As for an event, only what changed is checked here.
func applyRelationshipEdit(
	archive *glxlib.GLXFile, rel *glxlib.Relationship, req *relationshipUpdateRequest,
) (*glxlib.Relationship, error) {
	updated := *rel
	if typ := strings.TrimSpace(req.Type); typ != rel.Type {
		if typ == "" {
			return nil, ErrServeRelationshipTypeRequired
		}
		if err := validateVocabKey(archive, glxlib.VocabRelationshipTypes, typ); err != nil {
			return nil, err
		}
		updated.Type = typ
	}
	for _, field := range []struct {
		value string
		dst   *string
	}{
		{req.StartEventID, &updated.StartEvent},
		{req.EndEventID, &updated.EndEvent},
	} {
		event := strings.TrimSpace(field.value)
		if event == *field.dst {
			continue
		}
		if err := validateRefExists(archive, glxlib.EntityTypeEvents, event); err != nil {
			return nil, err
		}
		*field.dst = event
	}
	updated.Notes = editedNotes(rel.Notes, req.Notes)

	var err error
	updated.Participants, err = editedParticipants(archive, rel.Participants, req.Participants)
	if err != nil {
		return nil, err
	}
	if err := checkRelationshipPeople(rel, &updated, req.Participants); err != nil {
		return nil, err
	}

	return &updated, nil
}

// checkRelationshipPeople refuses an edit that leaves too few people or adds
// someone already in the relationship. A flaw already recorded is not this
// edit's doing and does not block a change to something else.
func checkRelationshipPeople(old, updated *glxlib.Relationship, edits []participantEdit) error {
	// The JSON schema's rule: a couple may be recorded with one partner unknown.
	need := 2
	if glxlib.IsCoupleRelationshipType(updated.Type) {
		need = 1
	}
	if have := len(updated.Participants); have < need &&
		(have < len(old.Participants) || updated.Type != old.Type) {
		return ErrServeRelationshipTooFew
	}

	for i, edit := range edits {
		if edit.Index != nil {
			continue
		}
		person := updated.Participants[i].Person
		for j, other := range updated.Participants {
			if i != j && other.Person == person {
				return ErrServeRelationshipSelfLink
			}
		}
	}

	return nil
}

// refuseNewDuplicate refuses an edit that makes the relationship repeat one it
// did not repeat before. One that was already a duplicate can still be edited,
// because an edit is how it is corrected.
func refuseNewDuplicate(archive *glxlib.GLXFile, id string, old, updated *glxlib.Relationship) error {
	before := glxlib.FindDuplicateRelationship(archive, old, id)
	for _, other := range glxlib.FindDuplicateRelationship(archive, updated, id) {
		if !slices.Contains(before, other) {
			return fmt.Errorf("%w: %s has the same type and the same people in the same roles",
				ErrServeRelationshipDuplicate, other)
		}
	}

	return nil
}

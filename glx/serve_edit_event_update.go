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
	"net/http"
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

// YAML keys of the event fields only the event form edits.
const (
	eventTitleKey = "title"
	eventDateKey  = "date"
	eventPlaceKey = "place"
)

// eventEditDTO is the event form's current state. Version works as it does in
// personEditDTO. File is where the event is stored. Assertions counts the claims made about the event, which an
// edit does not change.
type eventEditDTO struct {
	ID           string           `json:"id"`
	File         string           `json:"file"`
	Version      string           `json:"version"`
	Title        string           `json:"title"`
	Type         string           `json:"type"`
	Date         string           `json:"date"`
	PlaceID      string           `json:"placeId"`
	Participants []participantDTO `json:"participants"`
	Notes        []string         `json:"notes"`
	Assertions   int              `json:"assertions"`
}

type eventUpdateRequest struct {
	Version      string            `json:"version"`
	Title        string            `json:"title"`
	Type         string            `json:"type"`
	Date         string            `json:"date"`
	PlaceID      string            `json:"placeId"`
	Participants []participantEdit `json:"participants"`
	Notes        []string          `json:"notes"`
}

func (s *viewerServer) handleEventEditForm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.archive.Events[id] == nil {
		writeJSONError(w, http.StatusNotFound, "event not found: "+id)

		return
	}
	stored, err := s.readRecordFile(glxlib.EntityTypeEvents, id, holdsEvent(id))
	if err != nil {
		writeEditError(w, err)

		return
	}
	event := stored.fragment.Events[id]

	form := eventEditDTO{
		ID: id, File: stored.relPath, Version: stored.version,
		Title: event.Title, Type: event.Type, Date: string(event.Date), PlaceID: event.PlaceID,
		Participants: s.participantDTOs(event.Participants),
		Notes:        notesToStrings(event.Notes),
	}
	for _, assertion := range s.archive.Assertions {
		if assertion != nil && assertion.Subject.Event == id {
			form.Assertions++
		}
	}
	writeJSON(w, http.StatusOK, form)
}

func (s *viewerServer) handleUpdateEvent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.archive.Events[id] == nil {
		writeJSONError(w, http.StatusNotFound, "event not found: "+id)

		return
	}
	var req eventUpdateRequest
	if err := decodeEditRequest(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())

		return
	}
	relPath, err := s.updateEvent(id, &req)
	if err != nil {
		writeEditError(w, err)

		return
	}
	s.finishWrite(w, http.StatusOK, glxlib.EntityTypeEvents, id, relPath, "Edit")
}

// holdsEvent reports whether a file's fragment defines the event.
func holdsEvent(id string) func(*glxlib.GLXFile) bool {
	return func(frag *glxlib.GLXFile) bool { return frag.Events[id] != nil }
}

// updateEvent applies a form edit to the file that holds the event and returns
// that file's path. The whole archive is validated with the change in place.
func (s *viewerServer) updateEvent(id string, req *eventUpdateRequest) (string, error) {
	stored, archive, err := s.loadRecordForUpdate(glxlib.EntityTypeEvents, id, req.Version, holdsEvent(id))
	if err != nil {
		return "", err
	}
	event := stored.fragment.Events[id]
	updated, err := applyEventEdit(archive, event, req)
	if err != nil {
		return "", err
	}
	partial := &glxlib.GLXFile{Events: map[string]*glxlib.Event{id: updated}}
	if err := runWholeArchiveValidate(archive, partial); err != nil {
		return "", err
	}

	stored.fragment.Events[id] = updated

	return stored.relPath, s.saveRecord(stored, &recordChange{
		entityType: glxlib.EntityTypeEvents, id: id,
		fields: []fieldChange{
			{eventTitleKey, event.Title, updated.Title},
			{recordTypeKey, event.Type, updated.Type},
			{eventDateKey, string(event.Date), string(updated.Date)},
			{eventPlaceKey, event.PlaceID, updated.PlaceID},
		},
		oldNotes: event.Notes, notes: updated.Notes,
		participants: updated.Participants, participantEdits: req.Participants,
	})
}

// applyEventEdit returns a copy of event with the form's changes applied. Only
// a changed field is checked here, so a date recorded as a source wrote it
// does not block an edit to something else.
func applyEventEdit(archive *glxlib.GLXFile, event *glxlib.Event, req *eventUpdateRequest) (*glxlib.Event, error) {
	updated := *event
	if title := strings.TrimSpace(req.Title); title != strings.TrimSpace(event.Title) {
		updated.Title = title
	}
	if typ := strings.TrimSpace(req.Type); typ != event.Type {
		if typ == "" {
			return nil, ErrServeEventTypeRequired
		}
		if err := validateVocabKey(archive, glxlib.VocabEventTypes, typ); err != nil {
			return nil, err
		}
		updated.Type = typ
	}
	if date := strings.TrimSpace(req.Date); date != strings.TrimSpace(string(event.Date)) {
		if err := validateDateFlag("date", date); err != nil {
			return nil, err
		}
		updated.Date = glxlib.DateString(date)
	}
	if place := strings.TrimSpace(req.PlaceID); place != event.PlaceID {
		if err := validateRefExists(archive, glxlib.EntityTypePlaces, place); err != nil {
			return nil, err
		}
		updated.PlaceID = place
	}
	updated.Notes = editedNotes(event.Notes, req.Notes)

	if len(req.Participants) == 0 {
		return nil, ErrServeEventNoParticipants
	}
	var err error
	updated.Participants, err = editedParticipants(archive, event.Participants, req.Participants)
	if err != nil {
		return nil, err
	}

	return &updated, nil
}

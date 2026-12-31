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
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

// participantContextEvent is the applies_to value of roles meant for events.
const participantContextEvent = "event"

type placeOptionDTO struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// handleEditPlaces lists the archive's places for the event form's picker,
// each with its full hierarchy ("Springfield, Sangamon County, Illinois") so
// that places sharing a name can be told apart.
func (s *viewerServer) handleEditPlaces(w http.ResponseWriter, _ *http.Request) {
	places := make([]placeOptionDTO, 0, len(s.archive.Places))
	for _, id := range sortedKeys(s.archive.Places) {
		places = append(places, placeOptionDTO{ID: id, Label: s.placeLabel(id)})
	}
	sort.SliceStable(places, func(i, j int) bool {
		return strings.ToLower(places[i].Label) < strings.ToLower(places[j].Label)
	})

	writeJSON(w, http.StatusOK, map[string]any{glxlib.EntityTypePlaces.String(): places})
}

func (s *viewerServer) placeLabel(id string) string {
	var names []string
	for _, ancestor := range s.archive.PlacePathAt(id, "") {
		if place := s.archive.Places[ancestor]; place != nil && strings.TrimSpace(place.Name) != "" {
			names = append(names, strings.TrimSpace(place.Name))
		}
	}
	if len(names) == 0 {
		return id
	}

	return strings.Join(names, ", ")
}

// eventRoles returns the participant roles that fit an event. A role without
// applies_to fits every context, as `glx validate` reads it.
func eventRoles(roles map[string]*glxlib.VocabularyEntry) map[string]*glxlib.VocabularyEntry {
	out := make(map[string]*glxlib.VocabularyEntry, len(roles))
	for key, entry := range roles {
		if entry == nil || len(entry.AppliesTo) == 0 || slices.Contains(entry.AppliesTo, participantContextEvent) {
			out[key] = entry
		}
	}

	return out
}

type eventParticipantRequest struct {
	PersonID string `json:"personId"`
	Role     string `json:"role"`
}

type eventCreateRequest struct {
	Type         string                    `json:"type"`
	Date         string                    `json:"date"`
	PlaceID      string                    `json:"placeId"`
	Participants []eventParticipantRequest `json:"participants"`
	Notes        string                    `json:"notes"`
}

func (s *viewerServer) handleCreateEvent(w http.ResponseWriter, r *http.Request) {
	var req eventCreateRequest
	if err := decodeEditRequest(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())

		return
	}

	opts, err := eventOptions(&req)
	if err != nil {
		writeEditError(w, err)

		return
	}
	opts.ArchivePath = s.archivePath

	if id := s.identicalEvent(&req); id != "" {
		writeEditError(w, fmt.Errorf("%w: %s", ErrServeEventDuplicate, id))

		return
	}

	s.finishCreate(w, glxlib.EntityTypeEvents, func(streams *IOStreams) error { return addEvent(streams, opts) })
}

// eventOptions trims the form in place and turns it into `glx add event`
// options.
func eventOptions(req *eventCreateRequest) (*addEventOptions, error) {
	req.Type = strings.TrimSpace(req.Type)
	req.Date = strings.TrimSpace(req.Date)
	req.PlaceID = strings.TrimSpace(req.PlaceID)
	req.Notes = strings.TrimSpace(req.Notes)

	// addEvent checks the date too, but its message names the CLI flag.
	if err := validateDateFlag("date", req.Date); err != nil {
		return nil, err
	}

	opts := &addEventOptions{Type: req.Type, Date: req.Date, Place: req.PlaceID}
	for i := range req.Participants {
		p := &req.Participants[i]
		p.PersonID = strings.TrimSpace(p.PersonID)
		p.Role = strings.TrimSpace(p.Role)
		if p.PersonID == "" || p.Role == "" {
			return nil, ErrServeParticipantEmpty
		}
		opts.Participants = append(opts.Participants, p.PersonID+":"+p.Role)
	}
	if req.Notes != "" {
		opts.Notes = []string{req.Notes}
	}

	return opts, nil
}

// identicalEvent returns the ID of an event that already records exactly what
// the form says, or "". Event IDs are random, so without this check a form
// submitted twice would record the event twice. Any difference, a note
// included, makes it a separate event.
func (s *viewerServer) identicalEvent(req *eventCreateRequest) string {
	want := make([]glxlib.Participant, 0, len(req.Participants))
	for _, p := range req.Participants {
		want = append(want, glxlib.Participant{Person: p.PersonID, Role: p.Role})
	}
	for _, id := range sortedKeys(s.archive.Events) {
		event := s.archive.Events[id]
		if event == nil || event.Type != req.Type || string(event.Date) != req.Date || event.PlaceID != req.PlaceID {
			continue
		}
		if strings.Join(notesToStrings(event.Notes), "\n") == req.Notes &&
			maps.Equal(participantSet(event.Participants), participantSet(want)) {
			return id
		}
	}

	return ""
}

// participantSet keys participants by person and role, so lists compare
// without regard to order.
func participantSet(participants []glxlib.Participant) map[[2]string]bool {
	set := make(map[[2]string]bool, len(participants))
	for _, p := range participants {
		set[[2]string{p.Person, p.Role}] = true
	}

	return set
}

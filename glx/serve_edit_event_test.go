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
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	glxlib "github.com/genealogix/glx/go-glx"
)

func momBirth() eventCreateRequest {
	return eventCreateRequest{
		Type: "birth", Date: " ABT 1825 ", PlaceID: "place-town",
		Participants: []eventParticipantRequest{{PersonID: "person-mom", Role: "principal"}},
		Notes:        "Age 25 in 1850.",
	}
}

func TestServeCreateEvent(t *testing.T) {
	srv := newEditTestServer(t)

	rec := doEditRequest(t, srv, http.MethodPost, "/api/events", momBirth())
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var saved savedDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saved))

	event := srv.archive.Events[saved.ID]
	require.NotNil(t, event)
	assert.Equal(t, glxlib.DateString("ABT 1825"), event.Date)
	assert.Equal(t, "place-town", event.PlaceID)
	assert.Equal(t, []glxlib.Participant{{Person: "person-mom", Role: "principal"}}, event.Participants)
	assert.Equal(t, []string{"Age 25 in 1850."}, notesToStrings(event.Notes))

	// The profile shows it as her birth at once, lifespan included.
	var detail personDetailDTO
	doServeRequest(t, srv, "/api/persons/person-mom", &detail)
	require.Len(t, detail.Vitals, 1)
	assert.Equal(t, "Springfield", detail.Vitals[0].Place)
	assert.Contains(t, srv.personLifespan("person-mom"), "1825")
}

func TestServeCreateEventTwiceIsConflict(t *testing.T) {
	srv := newEditTestServer(t)
	marriage := eventCreateRequest{Type: "marriage", Participants: []eventParticipantRequest{
		{PersonID: "person-dad", Role: "groom"}, {PersonID: "person-mom", Role: "bride"},
	}}
	rec := doEditRequest(t, srv, http.MethodPost, "/api/events", marriage)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	before := len(srv.archive.Events)

	// The same marriage entered from the other spouse's page.
	marriage.Participants[0], marriage.Participants[1] = marriage.Participants[1], marriage.Participants[0]
	rec = doEditRequest(t, srv, http.MethodPost, "/api/events", marriage)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Len(t, srv.archive.Events, before)

	// Anything that differs is another event.
	marriage.Date = "1850"
	rec = doEditRequest(t, srv, http.MethodPost, "/api/events", marriage)
	assert.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}

// The check reads the archive on disk, not the snapshot the server holds, so it
// follows changes made outside the browser.
func TestServeCreateEventDuplicateCheckReadsDisk(t *testing.T) {
	srv := newEditTestServer(t)
	rec := doEditRequest(t, srv, http.MethodPost, "/api/events", momBirth())
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var saved savedDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saved))

	// Deleted outside the browser, then added again.
	require.NoError(t, os.Remove(filepath.Join(srv.archivePath, "events", saved.ID+".glx")))
	rec = doEditRequest(t, srv, http.MethodPost, "/api/events", momBirth())
	assert.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	// Added by the CLI, with a title the form does not show, then in the browser.
	cli := &addEventOptions{
		Type: "census", Date: "1850", Title: "1850 census", Participants: []string{"person-mom:principal"},
	}
	cli.ArchivePath = srv.archivePath
	require.NoError(t, addEvent(&IOStreams{Out: io.Discard, MachineOut: io.Discard, ErrOut: io.Discard}, cli))
	rec = doEditRequest(t, srv, http.MethodPost, "/api/events", eventCreateRequest{
		Type: "census", Date: "1850",
		Participants: []eventParticipantRequest{{PersonID: "person-mom", Role: "principal"}},
	})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
}

func TestServeCreateEventRejectsInput(t *testing.T) {
	srv := newEditTestServer(t)
	before := len(srv.archive.Events)

	for name, change := range map[string]func(*eventCreateRequest){
		"no type":         func(r *eventCreateRequest) { r.Type = "" },
		"unknown type":    func(r *eventCreateRequest) { r.Type = "abduction" },
		"bad date":        func(r *eventCreateRequest) { r.Date = "around 1825" },
		"reversed range":  func(r *eventCreateRequest) { r.Date = "BET 1830 AND 1820" },
		"unknown place":   func(r *eventCreateRequest) { r.PlaceID = "place-nowhere" },
		"no participants": func(r *eventCreateRequest) { r.Participants = nil },
		"no role":         func(r *eventCreateRequest) { r.Participants[0].Role = " " },
		"unknown role":    func(r *eventCreateRequest) { r.Participants[0].Role = "bystander" },
		"unknown person":  func(r *eventCreateRequest) { r.Participants[0].PersonID = "person-nobody" },
	} {
		t.Run(name, func(t *testing.T) {
			req := momBirth()
			change(&req)
			rec := doEditRequest(t, srv, http.MethodPost, "/api/events", req)
			assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "--date")
		})
	}
	rec := doEditRequest(t, srv, http.MethodPost, "/api/events", map[string]any{"kind": "birth"})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Len(t, srv.archive.Events, before)
}

func TestServeEventFormOptions(t *testing.T) {
	srv := newEditTestServer(t)
	srv.archive.ParticipantRoles["heir"] = &glxlib.VocabularyEntry{Label: "Heir"}
	srv.archive.ParticipantRoles["in_law"] = &glxlib.VocabularyEntry{Label: "In-law", AppliesTo: []string{"relationship"}}
	srv.archive.Places["place-state"] = &glxlib.Place{Name: "Illinois"}
	srv.archive.Places["place-town"].ParentID = "place-state"
	srv.archive.Places["place-unnamed"] = &glxlib.Place{}

	var opts editOptionsDTO
	doServeRequest(t, srv, "/api/edit/options", &opts)
	assert.Contains(t, optionKeys(opts.EventTypes), "birth")
	assert.Contains(t, optionKeys(opts.EventRoles), "principal")
	assert.Contains(t, optionKeys(opts.EventRoles), "heir")
	assert.NotContains(t, optionKeys(opts.EventRoles), "in_law")

	var body struct {
		Places []placeOptionDTO `json:"places"`
	}
	doServeRequest(t, srv, "/api/edit/places", &body)
	assert.Equal(t, []placeOptionDTO{
		{ID: "place-state", Name: "Illinois", Label: "Illinois"},
		{ID: "place-unnamed", Label: "place-unnamed"},
		{ID: "place-town", Name: "Springfield", Label: "Springfield, Illinois"},
	}, body.Places)
}

func TestServeCommitRecordsEvent(t *testing.T) {
	srv := newHistoryTestServer(t)

	rec := doEditRequest(t, srv, http.MethodPost, "/api/events", momBirth())
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var saved savedDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saved))
	assert.Empty(t, saved.HistoryError)
	assert.Equal(t, "Add event: Mary Lane (birth)", historyGit(t, srv.archivePath, "log", "-1", "--format=%s"))
	assert.Equal(t, "events/"+saved.ID+".glx", historyGit(t, srv.archivePath, "show", "--name-only", "--format=", "HEAD"))
}

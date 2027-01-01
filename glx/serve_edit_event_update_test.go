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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	glxlib "github.com/genealogix/glx/go-glx"
)

const censusEventURL = "/api/events/event-census"

// annotatedCensus has everything an edit must leave alone: comments, quoting,
// key order, and fields the form does not show.
const annotatedCensus = `# Transcribed from the microfilm.
events:
  event-census:
    type: census
    place: place-town
    date: "1860" # enumerated in June
    participants:
      - person: person-self
        properties:
          age_at_event: 10
      # Head of the household.
      - person: person-dad
        role: principal
    notes: |
      Line one.
      Line two.
    neighbors:
      - name: John Doe
`

func writeCensusFile(t *testing.T, srv *viewerServer, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(censusFile(srv), []byte(content), 0o600))
	require.NoError(t, srv.reloadArchive())
}

func readCensusFile(t *testing.T, srv *viewerServer) string {
	t.Helper()
	data, err := os.ReadFile(censusFile(srv))
	require.NoError(t, err)

	return string(data)
}

func censusFile(srv *viewerServer) string {
	return filepath.Join(srv.archivePath, "events", "event-census.glx")
}

func eventForm(t *testing.T, srv *viewerServer, path string) eventEditDTO {
	t.Helper()
	var form eventEditDTO
	rec := doServeRequest(t, srv, path+"/edit", &form)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	return form
}

// unchangedEdit is what the UI sends when the form is saved as it was loaded.
func unchangedEdit(form *eventEditDTO) eventUpdateRequest {
	req := eventUpdateRequest{
		Version: form.Version, Title: form.Title, Type: form.Type, Date: form.Date,
		PlaceID: form.PlaceID, Notes: form.Notes,
	}
	for i, p := range form.Participants {
		req.Participants = append(req.Participants, eventParticipantEdit{Index: &i, Role: p.Role})
	}

	return req
}

func TestServeEventEditForm(t *testing.T) {
	srv := newEditTestServer(t)
	writeCensusFile(t, srv, annotatedCensus)
	srv.archive.Assertions["assertion-census"] = &glxlib.Assertion{Subject: glxlib.EntityRef{Event: "event-census"}}

	form := eventForm(t, srv, censusEventURL)
	assert.Equal(t, "census", form.Type)
	assert.Equal(t, "1860", form.Date)
	assert.Equal(t, "place-town", form.PlaceID)
	assert.Equal(t, []string{"Line one.\nLine two."}, form.Notes)
	assert.Equal(t, 1, form.Assertions)
	assert.Equal(t, []eventParticipantDTO{
		{PersonID: "person-self", Name: "Jane Webb", HasDetails: true},
		{PersonID: "person-dad", Name: "Robert Webb", Role: "principal"},
	}, form.Participants)

	assert.Equal(t, http.StatusNotFound, doServeRequest(t, srv, "/api/events/event-none/edit", nil).Code)
}

func TestServeUpdateEventUnchangedKeepsTheFile(t *testing.T) {
	srv := newEditTestServer(t)
	writeCensusFile(t, srv, annotatedCensus)
	form := eventForm(t, srv, censusEventURL)

	rec := doEditRequest(t, srv, http.MethodPut, censusEventURL, unchangedEdit(&form))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, annotatedCensus, readCensusFile(t, srv))
}

func TestServeUpdateEventChangesOnlyWhatWasEdited(t *testing.T) {
	srv := newEditTestServer(t)
	writeCensusFile(t, srv, annotatedCensus)
	form := eventForm(t, srv, censusEventURL)

	req := unchangedEdit(&form)
	req.Date = " 1860-06-12 "
	req.PlaceID = ""
	req.Title = "1860 census"
	req.Participants[0].Role = "subject"
	req.Participants = append(req.Participants, eventParticipantEdit{PersonID: "person-mom", Role: "principal"})
	req.Notes = append(req.Notes, "Page 12.", " ")
	rec := doEditRequest(t, srv, http.MethodPut, censusEventURL, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	assert.Equal(t, `# Transcribed from the microfilm.
events:
  event-census:
    type: census
    date: "1860-06-12" # enumerated in June
    participants:
      - person: person-self
        properties:
          age_at_event: 10
        role: subject
      # Head of the household.
      - person: person-dad
        role: principal
      - person: person-mom
        role: principal
    notes:
      - |
        Line one.
        Line two.
      - Page 12.
    neighbors:
      - name: John Doe
    title: 1860 census
`, readCensusFile(t, srv))

	// The profile shows the new date at once.
	assert.Equal(t, glxlib.DateString("1860-06-12"), srv.archive.Events["event-census"].Date)
}

func TestServeUpdateEventNotes(t *testing.T) {
	for name, tc := range map[string]struct {
		stored string
		notes  []string
		want   string
	}{
		"added":              {"", []string{"New."}, "    notes: New.\n"},
		"several added":      {"", []string{"One.", "Two."}, "    notes:\n      - One.\n      - Two.\n"},
		"changed":            {"    notes: 'Old.'\n", []string{"New."}, "    notes: 'New.'\n"},
		"removed":            {"    notes: Old.\n", []string{" "}, ""},
		"one of a list":      {"    notes:\n      - 'One.'\n      - Two.\n", []string{"One."}, "    notes:\n      - 'One.'\n"},
		"all of a list":      {"    notes:\n      - One.\n      - Two.\n", nil, ""},
		"first one replaced": {"    notes:\n      - One.\n      - 'Two.'\n", []string{"1.", "Two."}, "    notes:\n      - \"1.\"\n      - 'Two.'\n"},
	} {
		t.Run(name, func(t *testing.T) {
			const head = "events:\n  event-census:\n    type: census\n    participants:\n      - person: person-self\n"
			srv := newEditTestServer(t)
			writeCensusFile(t, srv, head+tc.stored)
			form := eventForm(t, srv, censusEventURL)
			req := unchangedEdit(&form)
			req.Notes = tc.notes
			rec := doEditRequest(t, srv, http.MethodPut, censusEventURL, req)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Equal(t, head+tc.want, readCensusFile(t, srv))
		})
	}
}

func TestServeUpdateEventRemovesParticipant(t *testing.T) {
	srv := newEditTestServer(t)
	form := eventForm(t, srv, censusEventURL)
	req := unchangedEdit(&form)
	req.Participants = req.Participants[1:]

	rec := doEditRequest(t, srv, http.MethodPut, censusEventURL, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []glxlib.Participant{{Person: "person-dad"}}, srv.archive.Events["event-census"].Participants)
}

// A flow-style event cannot be edited node by node, so it is written afresh.
func TestServeUpdateEventFlowStyle(t *testing.T) {
	srv := newEditTestServer(t)
	writeCensusFile(t, srv,
		"events: {event-census: {type: census, date: '1860', participants: [{person: person-self, properties: {age_at_event: 10}}]}}\n")
	form := eventForm(t, srv, censusEventURL)
	req := unchangedEdit(&form)
	req.Date = "1861"

	rec := doEditRequest(t, srv, http.MethodPut, censusEventURL, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	event := srv.archive.Events["event-census"]
	assert.Equal(t, glxlib.DateString("1861"), event.Date)
	assert.Contains(t, event.Participants[0].Properties, "age_at_event")
}

func TestServeUpdateEventRejectsInput(t *testing.T) {
	srv := newEditTestServer(t)
	form := eventForm(t, srv, censusEventURL)
	before := readCensusFile(t, srv)
	outOfRange := 2

	for name, change := range map[string]func(*eventUpdateRequest){
		"no type":         func(r *eventUpdateRequest) { r.Type = "" },
		"unknown type":    func(r *eventUpdateRequest) { r.Type = "abduction" },
		"bad date":        func(r *eventUpdateRequest) { r.Date = "around 1860" },
		"unknown place":   func(r *eventUpdateRequest) { r.PlaceID = "place-nowhere" },
		"no participants": func(r *eventUpdateRequest) { r.Participants = nil },
		"unknown role":    func(r *eventUpdateRequest) { r.Participants[0].Role = "bystander" },
		"no such row":     func(r *eventUpdateRequest) { r.Participants[0].Index = &outOfRange },
		"row used twice":  func(r *eventUpdateRequest) { r.Participants[0].Index = r.Participants[1].Index },
		"row and person":  func(r *eventUpdateRequest) { r.Participants[0].PersonID = "person-mom" },
		"new person without role": func(r *eventUpdateRequest) {
			r.Participants = append(r.Participants, eventParticipantEdit{PersonID: "person-mom"})
		},
		"unknown person": func(r *eventUpdateRequest) {
			r.Participants = append(r.Participants, eventParticipantEdit{PersonID: "person-nobody", Role: "principal"})
		},
		"repeated person": func(r *eventUpdateRequest) {
			r.Participants[0].Role = "principal"
			r.Participants = append(r.Participants, eventParticipantEdit{PersonID: "person-self", Role: "principal"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			req := unchangedEdit(&form)
			change(&req)
			rec := doEditRequest(t, srv, http.MethodPut, censusEventURL, req)
			assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "--")
		})
	}
	rec := doEditRequest(t, srv, http.MethodPut, censusEventURL, map[string]any{"kind": "census"})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec = doEditRequest(t, srv, http.MethodPut, "/api/events/event-none", unchangedEdit(&form))
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, before, readCensusFile(t, srv))
}

func TestServeUpdateEventConflicts(t *testing.T) {
	srv := newEditTestServer(t)
	form := eventForm(t, srv, censusEventURL)
	writeCensusFile(t, srv, annotatedCensus)

	rec := doEditRequest(t, srv, http.MethodPut, censusEventURL, unchangedEdit(&form))
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Equal(t, annotatedCensus, readCensusFile(t, srv))

	// An event recorded in two files: neither can be taken for the right one.
	copied := filepath.Join(srv.archivePath, "events", "copy.glx")
	require.NoError(t, os.WriteFile(copied, []byte(annotatedCensus), 0o600))
	assert.Equal(t, http.StatusConflict, doServeRequest(t, srv, censusEventURL+"/edit", nil).Code)
}

// Several events may share a hand-named file. Only the edited one changes, and
// the commit holds the file it is really in.
func TestServeUpdateEventInSharedFile(t *testing.T) {
	srv := newHistoryTestServer(t)
	shared := annotatedCensus + `
  event-other: # kept
    type: census
    participants:
      - person: person-mom
`
	path := filepath.Join(srv.archivePath, "events", "censuses.glx")
	require.NoError(t, os.Remove(censusFile(srv)))
	require.NoError(t, os.WriteFile(path, []byte(shared), 0o600))
	require.NoError(t, srv.reloadArchive())
	historyGit(t, srv.archivePath, "add", "-A")
	historyGit(t, srv.archivePath, "commit", "-m", "Share a file")

	form := eventForm(t, srv, censusEventURL)
	assert.Equal(t, "events/censuses.glx", form.File)
	req := unchangedEdit(&form)
	req.Type = "residence"
	rec := doEditRequest(t, srv, http.MethodPut, censusEventURL, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "historyError")

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	// Re-encoding drops the blank line between the two events, nothing else.
	want := strings.Replace(strings.Replace(shared, "type: census", "type: residence", 1), "\n\n", "\n", 1)
	assert.Equal(t, want, string(data))
	assert.Equal(t, "events/censuses.glx", historyGit(t, srv.archivePath, "show", "--name-only", "--format=", "HEAD"))
}

func TestServeCommitRecordsEventEdit(t *testing.T) {
	srv := newHistoryTestServer(t)
	form := eventForm(t, srv, "/api/events/event-marriage")
	req := unchangedEdit(&form)
	req.Date = "1846"

	rec := doEditRequest(t, srv, http.MethodPut, "/api/events/event-marriage", req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "historyError")
	assert.Equal(t, "Edit event: Robert Webb, Mary Lane (marriage)",
		historyGit(t, srv.archivePath, "log", "-1", "--format=%s"))
	assert.Equal(t, "events/event-marriage.glx", historyGit(t, srv.archivePath, "show", "--name-only", "--format=", "HEAD"))
}

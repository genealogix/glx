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

const (
	marriageURL = "/api/relationships/relationship-marriage"
	parentsURL  = "/api/relationships/relationship-parents"
)

// annotatedMarriage has what an edit must leave alone: comments, quoting, and
// properties the form does not show.
const annotatedMarriage = `# From the parish register.
relationships:
  relationship-marriage:
    type: marriage # by banns
    participants:
      - person: person-dad
        role: spouse
        properties:
          name_as_recorded: Robt. Webb
      # Her second marriage.
      - person: person-mom
        role: spouse
    properties:
      number_of_children: 2
    notes: 'Banns read thrice.'
`

func marriageFile(srv *viewerServer) string {
	return filepath.Join(srv.archivePath, "relationships", "relationship-marriage.glx")
}

func writeMarriageFile(t *testing.T, srv *viewerServer) {
	t.Helper()
	require.NoError(t, os.WriteFile(marriageFile(srv), []byte(annotatedMarriage), 0o600))
	require.NoError(t, srv.reloadArchive())
}

func readMarriageFile(t *testing.T, srv *viewerServer) string {
	t.Helper()
	data, err := os.ReadFile(marriageFile(srv))
	require.NoError(t, err)

	return string(data)
}

func relationshipForm(t *testing.T, srv *viewerServer, path string) relationshipEditDTO {
	t.Helper()
	var form relationshipEditDTO
	rec := doServeRequest(t, srv, path+"/edit", &form)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	return form
}

// unchangedRelationship is what the UI sends when the form is saved as it was
// loaded.
func unchangedRelationship(form *relationshipEditDTO) relationshipUpdateRequest {
	req := relationshipUpdateRequest{
		Version: form.Version, Type: form.Type, StartEventID: form.StartEventID, EndEventID: form.EndEventID,
		Notes: form.Notes,
	}
	for i, p := range form.Participants {
		req.Participants = append(req.Participants, participantEdit{Index: &i, Role: p.Role})
	}

	return req
}

func TestServePersonRelationships(t *testing.T) {
	srv := newEditTestServer(t)
	srv.archive.Relationships["relationship-boarder"] = &glxlib.Relationship{
		Type: "lodger", Participants: []glxlib.Participant{{Person: "person-self"}, {Person: "person-mom"}},
	}

	var got struct {
		Relationships []relationshipRowDTO `json:"relationships"`
	}
	rec := doServeRequest(t, srv, "/api/persons/person-self/relationships", &got)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	ids := make([]string, 0, len(got.Relationships))
	for _, row := range got.Relationships {
		ids = append(ids, row.ID)
	}
	assert.Equal(t, []string{"relationship-boarder", "relationship-kid", "relationship-parents"}, ids)
	assert.Equal(t, "lodger", got.Relationships[0].TypeLabel, "a type without a label shows its key")
	assert.Equal(t, srv.archive.RelationshipTypes["parent_child"].Label, got.Relationships[1].TypeLabel)
	assert.Equal(t, []participantDTO{
		{PersonID: "person-self", Name: "Jane Webb", Role: "parent"},
		{PersonID: "person-kid", Name: "Baby Smith", Role: "child"},
	}, got.Relationships[1].Participants)

	assert.Equal(t, http.StatusNotFound, doServeRequest(t, srv, "/api/persons/person-nobody/relationships", nil).Code)
}

func TestServeEditEvents(t *testing.T) {
	srv := newEditTestServer(t)
	srv.archive.Events["event-big"] = &glxlib.Event{Title: "A reunion", Type: "census", Participants: []glxlib.Participant{
		{Person: "person-dad"}, {Person: "person-mom"}, {Person: "person-sib"}, {Person: "person-kid"}, {Person: "person-grandpa"},
	}}
	srv.archive.Events["event-alone"] = &glxlib.Event{Type: "marriage"}

	var got struct {
		Events []eventOptionDTO `json:"events"`
	}
	rec := doServeRequest(t, srv, "/api/edit/events", &got)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, got.Events, len(srv.archive.Events))
	assert.Equal(t, eventOptionDTO{
		ID: "event-big", Name: "A reunion", Label: "A reunion: Robert Webb, Mary Lane, Tom Webb, and 2 more",
	}, got.Events[0])
	assert.Contains(t, got.Events, eventOptionDTO{ID: "event-marriage", Label: "Marriage, 1845: Robert Webb, Mary Lane"})
	assert.Contains(t, got.Events, eventOptionDTO{ID: "event-alone", Label: "Marriage"})
}

func TestServeRelationshipEditForm(t *testing.T) {
	srv := newEditTestServer(t)
	writeMarriageFile(t, srv)
	srv.archive.Assertions["assertion-marriage"] = &glxlib.Assertion{
		Subject: glxlib.EntityRef{Relationship: "relationship-marriage"},
	}

	form := relationshipForm(t, srv, marriageURL)
	assert.Equal(t, "marriage", form.Type)
	assert.Equal(t, "relationships/relationship-marriage.glx", form.File)
	assert.Equal(t, []string{"Banns read thrice."}, form.Notes)
	assert.Equal(t, 1, form.Assertions)
	assert.Equal(t, []participantDTO{
		{PersonID: "person-dad", Name: "Robert Webb", Role: "spouse", HasDetails: true},
		{PersonID: "person-mom", Name: "Mary Lane", Role: "spouse"},
	}, form.Participants)

	assert.Equal(t, http.StatusNotFound, doServeRequest(t, srv, "/api/relationships/relationship-none/edit", nil).Code)
}

func TestServeUpdateRelationshipUnchangedKeepsTheFile(t *testing.T) {
	srv := newEditTestServer(t)
	writeMarriageFile(t, srv)
	form := relationshipForm(t, srv, marriageURL)

	rec := doEditRequest(t, srv, http.MethodPut, marriageURL, unchangedRelationship(&form))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, annotatedMarriage, readMarriageFile(t, srv))
}

func TestServeUpdateRelationshipChangesOnlyWhatWasEdited(t *testing.T) {
	srv := newEditTestServer(t)
	writeMarriageFile(t, srv)
	form := relationshipForm(t, srv, marriageURL)

	req := unchangedRelationship(&form)
	req.Type = "common_law_marriage"
	req.StartEventID = " event-marriage "
	req.EndEventID = "event-death-grandpa"
	req.Notes = append(req.Notes, "No license found.")
	rec := doEditRequest(t, srv, http.MethodPut, marriageURL, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, `# From the parish register.
relationships:
  relationship-marriage:
    type: common_law_marriage # by banns
    participants:
      - person: person-dad
        role: spouse
        properties:
          name_as_recorded: Robt. Webb
      # Her second marriage.
      - person: person-mom
        role: spouse
    properties:
      number_of_children: 2
    notes:
      - 'Banns read thrice.'
      - No license found.
    start_event: event-marriage
    end_event: event-death-grandpa
`, readMarriageFile(t, srv))
	assert.Equal(t, "event-marriage", srv.archive.Relationships["relationship-marriage"].StartEvent)

	// Clearing an event removes its key.
	form = relationshipForm(t, srv, marriageURL)
	req = unchangedRelationship(&form)
	req.EndEventID = ""
	rec = doEditRequest(t, srv, http.MethodPut, marriageURL, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, readMarriageFile(t, srv), "end_event")
}

func TestServeUpdateRelationshipPeople(t *testing.T) {
	srv := newEditTestServer(t)
	form := relationshipForm(t, srv, parentsURL)
	req := unchangedRelationship(&form)
	// Tom turns out to be someone else's son, and Baby Smith theirs.
	req.Participants = append(req.Participants[:3], participantEdit{PersonID: "person-kid", Role: "child"})

	rec := doEditRequest(t, srv, http.MethodPut, parentsURL, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []glxlib.Participant{
		{Person: "person-dad", Role: "parent"},
		{Person: "person-mom", Role: "parent"},
		{Person: "person-self", Role: "child"},
		{Person: "person-kid", Role: "child"},
	}, srv.archive.Relationships["relationship-parents"].Participants)
}

// The JSON schema lets a couple, and only a couple, be recorded with one
// person, for a partner who is not known.
func TestServeUpdateRelationshipOnePerson(t *testing.T) {
	srv := newEditTestServer(t)
	form := relationshipForm(t, srv, marriageURL)
	req := unchangedRelationship(&form)
	req.Participants = req.Participants[:1]
	rec := doEditRequest(t, srv, http.MethodPut, marriageURL, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	form = relationshipForm(t, srv, marriageURL)
	req = unchangedRelationship(&form)
	req.Type = "sibling"
	rec = doEditRequest(t, srv, http.MethodPut, marriageURL, req)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
}

func TestServeUpdateRelationshipRejectsInput(t *testing.T) {
	srv := newEditTestServer(t)
	form := relationshipForm(t, srv, parentsURL)
	path := filepath.Join(srv.archivePath, "relationships", "relationship-parents.glx")
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	outOfRange := 9

	for name, change := range map[string]func(*relationshipUpdateRequest){
		"no type":             func(r *relationshipUpdateRequest) { r.Type = " " },
		"unknown type":        func(r *relationshipUpdateRequest) { r.Type = "betrothal" },
		"unknown start event": func(r *relationshipUpdateRequest) { r.StartEventID = "event-none" },
		"unknown end event":   func(r *relationshipUpdateRequest) { r.EndEventID = "event-none" },
		"nobody":              func(r *relationshipUpdateRequest) { r.Participants = nil },
		"one person":          func(r *relationshipUpdateRequest) { r.Participants = r.Participants[:1] },
		"no such row":         func(r *relationshipUpdateRequest) { r.Participants[0].Index = &outOfRange },
		"role removed":        func(r *relationshipUpdateRequest) { r.Participants[0].Role = "" },
		"unknown role":        func(r *relationshipUpdateRequest) { r.Participants[0].Role = "bystander" },
		"unknown person": func(r *relationshipUpdateRequest) {
			r.Participants = append(r.Participants, participantEdit{PersonID: "person-nobody", Role: "child"})
		},
		"own parent": func(r *relationshipUpdateRequest) {
			r.Participants = append(r.Participants, participantEdit{PersonID: "person-self", Role: "parent"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			req := unchangedRelationship(&form)
			change(&req)
			rec := doEditRequest(t, srv, http.MethodPut, parentsURL, req)
			assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "--")
		})
	}
	rec := doEditRequest(t, srv, http.MethodPut, parentsURL, map[string]any{"kind": "marriage"})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec = doEditRequest(t, srv, http.MethodPut, "/api/relationships/relationship-none", unchangedRelationship(&form))
	assert.Equal(t, http.StatusNotFound, rec.Code)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
}

func TestServeUpdateRelationshipConflicts(t *testing.T) {
	srv := newEditTestServer(t)
	form := relationshipForm(t, srv, marriageURL)
	writeMarriageFile(t, srv)

	rec := doEditRequest(t, srv, http.MethodPut, marriageURL, unchangedRelationship(&form))
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Equal(t, annotatedMarriage, readMarriageFile(t, srv))
}

func TestServeUpdateRelationshipRefusesOnlyANewDuplicate(t *testing.T) {
	srv := newEditTestServer(t)
	second := strings.NewReplacer("relationship-marriage", "relationship-second", "type: marriage", "type: partner").
		Replace(annotatedMarriage)
	secondURL := "/api/relationships/relationship-second"
	secondFile := filepath.Join(srv.archivePath, "relationships", "relationship-second.glx")
	require.NoError(t, os.WriteFile(secondFile, []byte(second), 0o600))
	writeMarriageFile(t, srv)

	form := relationshipForm(t, srv, secondURL)
	req := unchangedRelationship(&form)
	req.Type = "marriage"
	rec := doEditRequest(t, srv, http.MethodPut, secondURL, req)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "relationship-marriage")

	// One that already repeats another can still be edited.
	second = strings.Replace(second, "type: partner", "type: marriage", 1)
	require.NoError(t, os.WriteFile(secondFile, []byte(second), 0o600))
	require.NoError(t, srv.reloadArchive())
	form = relationshipForm(t, srv, secondURL)
	req = unchangedRelationship(&form)
	req.Notes = []string{"Same as the other?"}
	rec = doEditRequest(t, srv, http.MethodPut, secondURL, req)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

// A relationship may share a hand-named file, with entities of any type. The
// rest of the file stays, and the commit holds the file it is really in.
func TestServeCommitRecordsRelationshipEditInSharedFile(t *testing.T) {
	srv := newHistoryTestServer(t)
	shared := annotatedMarriage + `places:
  place-chapel: # kept
    name: Chapel
`
	path := filepath.Join(srv.archivePath, "webb-family.glx")
	require.NoError(t, os.Remove(marriageFile(srv)))
	require.NoError(t, os.WriteFile(path, []byte(shared), 0o600))
	require.NoError(t, srv.reloadArchive())
	historyGit(t, srv.archivePath, "add", "-A")
	historyGit(t, srv.archivePath, "commit", "-m", "Share a file")

	form := relationshipForm(t, srv, marriageURL)
	req := unchangedRelationship(&form)
	req.Type = "civil_union"
	rec := doEditRequest(t, srv, http.MethodPut, marriageURL, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "historyError")

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, strings.Replace(shared, "type: marriage", "type: civil_union", 1), string(data))
	assert.Equal(t, "Edit relationship: Robert Webb, Mary Lane (civil_union)",
		historyGit(t, srv.archivePath, "log", "-1", "--format=%s"))
	assert.Equal(t, "webb-family.glx", historyGit(t, srv.archivePath, "show", "--name-only", "--format=", "HEAD"))
}

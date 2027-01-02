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
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	glxlib "github.com/genealogix/glx/go-glx"
)

func createPlace(t *testing.T, srv *viewerServer, req placeCreateRequest) savedDTO {
	t.Helper()
	rec := doEditRequest(t, srv, http.MethodPost, "/api/places", req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var saved savedDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saved))

	return saved
}

func TestServeCreatePlace(t *testing.T) {
	srv := newEditTestServer(t)

	saved := createPlace(t, srv, placeCreateRequest{Name: " Ward 3 ", Type: "district", ParentID: "place-town"})

	place := srv.archive.Places[saved.ID]
	require.NotNil(t, place)
	assert.Equal(t, "Ward 3", place.Name)
	assert.Equal(t, "district", place.Type)
	assert.Equal(t, "place-town", place.ParentID)
	assert.FileExists(t, filepath.Join(srv.archivePath, "places", saved.ID+".glx"))

	// The event form can use it at once, with its hierarchy in the label.
	var listed struct {
		Places []placeOptionDTO `json:"places"`
	}
	doServeRequest(t, srv, "/api/edit/places", &listed)
	assert.Contains(t, listed.Places, placeOptionDTO{ID: saved.ID, Name: "Ward 3", Label: "Ward 3, Springfield"})
	event := momBirth()
	event.PlaceID = saved.ID
	rec := doEditRequest(t, srv, http.MethodPost, "/api/events", event)
	assert.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}

func TestServeCreatePlace_Rejected(t *testing.T) {
	tests := map[string]struct {
		body    any
		status  int
		message string
	}{
		"no name":        {placeCreateRequest{Name: "  ", Type: "town"}, http.StatusUnprocessableEntity, "a place name is required"},
		"unknown type":   {placeCreateRequest{Name: "Chatham", Type: "burg"}, http.StatusUnprocessableEntity, "burg"},
		"unknown parent": {placeCreateRequest{Name: "Chatham", ParentID: "place-nowhere"}, http.StatusUnprocessableEntity, "place-nowhere"},
		"already there":  {placeCreateRequest{Name: "springfield"}, http.StatusConflict, "place-town"},
		"unknown field":  {map[string]any{"name": "Chatham", "latitude": 39.6}, http.StatusBadRequest, "latitude"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			srv := newEditTestServer(t)
			rec := doEditRequest(t, srv, http.MethodPost, "/api/places", tt.body)
			assert.Equal(t, tt.status, rec.Code)
			assert.Contains(t, rec.Body.String(), tt.message)

			files, err := os.ReadDir(filepath.Join(srv.archivePath, "places"))
			require.NoError(t, err)
			assert.Len(t, files, 1, "a refused place must not be written")
		})
	}
}

func TestSimilarPlace(t *testing.T) {
	moved := &glxlib.Place{Name: "Kaskaskia", Type: "town"}
	moved.SetParentHistory([]glxlib.PlaceParentPeriod{
		{Value: "place-nw", Date: "TO 1809"}, {Value: "place-il", Date: "FROM 1809"},
	})
	archive := &glxlib.GLXFile{Places: map[string]*glxlib.Place{
		"place-il":       {Name: "Illinois", Type: "state"},
		"place-nw":       {Name: "Northwest Territory", Type: "territory"},
		"place-chatham":  {Name: "Chatham", Type: "village", ParentID: "place-il"},
		"place-kaskaska": moved,
		"place-empty":    nil,
	}}

	tests := map[string]struct {
		place glxlib.Place
		want  string
	}{
		"same name, type and parent": {glxlib.Place{Name: "Chatham", Type: "village", ParentID: "place-il"}, "place-chatham"},
		"different case":             {glxlib.Place{Name: "CHATHAM", Type: "village", ParentID: "place-il"}, "place-chatham"},
		"type left out":              {glxlib.Place{Name: "Chatham", ParentID: "place-il"}, "place-chatham"},
		"different type":             {glxlib.Place{Name: "Chatham", Type: "township", ParentID: "place-il"}, ""},
		"different parent":           {glxlib.Place{Name: "Chatham", Type: "village", ParentID: "place-nw"}, ""},
		"no parent given":            {glxlib.Place{Name: "Chatham", Type: "village"}, ""},
		"an earlier parent":          {glxlib.Place{Name: "Kaskaskia", ParentID: "place-nw"}, "place-kaskaska"},
		"neither has a parent":       {glxlib.Place{Name: "Illinois"}, "place-il"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.want, similarPlace(archive, &tt.place))
		})
	}
}

func TestServeEditOptions_PlaceTypes(t *testing.T) {
	srv := newEditTestServer(t)

	var options editOptionsDTO
	doServeRequest(t, srv, "/api/edit/options", &options)
	assert.Contains(t, options.PlaceTypes, vocabOptionDTO{Key: "township", Label: "Township"})
}

func TestServeCommitRecordsPlace(t *testing.T) {
	srv := newHistoryTestServer(t)

	saved := createPlace(t, srv, placeCreateRequest{Name: "Ward 3", ParentID: "place-town"})

	assert.Empty(t, saved.HistoryError)
	assert.Equal(t, "Add place: Ward 3, Springfield", historyGit(t, srv.archivePath, "log", "-1", "--format=%s"))
	assert.Equal(t, "places/"+saved.ID+".glx", historyGit(t, srv.archivePath, "show", "--name-only", "--format=", "HEAD"))
}

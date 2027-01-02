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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	glxlib "github.com/genealogix/glx/go-glx"
)

// recordedRows are the edits that leave n recorded rows as they are.
func recordedRows(values []datedValueDTO) []datedValueEdit {
	edits := make([]datedValueEdit, 0, len(values))
	for i, v := range values {
		edits = append(edits, datedValueEdit{Index: &i, Value: v.Value, Date: v.Date})
	}

	return edits
}

func TestServeEditPersonDetails(t *testing.T) {
	srv := newEditTestServer(t)
	form := editForm(t, srv, "person-dad")
	assert.Equal(t, datedValuesDTO{Values: []datedValueDTO{}, Editable: true}, form.Occupation)

	rec := doEditRequest(t, srv, http.MethodPut, "/api/persons/person-dad", personUpdateRequest{
		Version: form.Version, Name: form.Name, Sex: form.Sex,
		Occupation: &[]datedValueEdit{{Value: " Farmer "}, {}},
		Residence:  &[]datedValueEdit{{Value: "place-town", Date: "FROM 1850 TO 1870"}, {Value: "place-town", Date: "1880"}},
		Notes:      &[]string{"Called Bob.", " "},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	dad := srv.archive.Persons["person-dad"]
	assert.Equal(t, "Farmer", dad.Properties[glxlib.PersonPropertyOccupation])
	assert.Equal(t, glxlib.NoteList{"Called Bob."}, dad.Notes)
	assert.Equal(t, "Robert Webb", dad.Properties[glxlib.PersonPropertyName])

	var detail personDetailDTO
	doServeRequest(t, srv, "/api/persons/person-dad", &detail)
	assert.Equal(t, []personFactDTO{
		{Label: "Occupation", Value: "Farmer"},
		{Label: "Residence", Value: "Springfield", Date: "FROM 1850 TO 1870"},
		{Label: "Residence", Value: "Springfield", Date: "1880"},
	}, detail.Facts)

	// Saving the form as it was loaded leaves the file as it is.
	before := readPersonFile(t, srv, "person-dad")
	form = editForm(t, srv, "person-dad")
	occupation, residence := recordedRows(form.Occupation.Values), recordedRows(form.Residence.Values)
	rec = doEditRequest(t, srv, http.MethodPut, "/api/persons/person-dad", personUpdateRequest{
		Version: form.Version, Name: form.Name, Sex: form.Sex,
		Occupation: &occupation, Residence: &residence, Notes: &form.Notes,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, before, readPersonFile(t, srv, "person-dad"))

	// A request that leaves the details out does not clear them.
	rec = doEditRequest(t, srv, http.MethodPut, "/api/persons/person-dad", personUpdateRequest{
		Version: form.Version, Name: form.Name, Sex: form.Sex,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, before, readPersonFile(t, srv, "person-dad"))

	// Empty lists do.
	rec = doEditRequest(t, srv, http.MethodPut, "/api/persons/person-dad", personUpdateRequest{
		Version: form.Version, Name: form.Name, Sex: form.Sex,
		Occupation: &[]datedValueEdit{}, Residence: &[]datedValueEdit{}, Notes: &[]string{""},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	dad = srv.archive.Persons["person-dad"]
	assert.NotContains(t, dad.Properties, glxlib.PersonPropertyOccupation)
	assert.NotContains(t, dad.Properties, glxlib.PersonPropertyResidence)
	assert.Empty(t, dad.Notes)
}

func TestServeEditPersonDetails_Rejected(t *testing.T) {
	seven := 7
	tests := map[string]struct {
		req     personUpdateRequest
		message string
	}{
		"unknown place": {personUpdateRequest{Residence: &[]datedValueEdit{{Value: "Atlantis"}}}, "Atlantis"},
		"bad date":      {personUpdateRequest{Occupation: &[]datedValueEdit{{Value: "Farmer", Date: "someday"}}}, "someday"},
		"no value":      {personUpdateRequest{Occupation: &[]datedValueEdit{{Date: "1870"}}}, "a row needs a value"},
		"unknown row":   {personUpdateRequest{Occupation: &[]datedValueEdit{{Index: &seven, Value: "Farmer"}}}, "reload the page"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			srv := newEditTestServer(t)
			form := editForm(t, srv, "person-dad")
			before := readPersonFile(t, srv, "person-dad")
			tt.req.Version, tt.req.Name, tt.req.Sex = form.Version, form.Name, form.Sex

			rec := doEditRequest(t, srv, http.MethodPut, "/api/persons/person-dad", tt.req)
			assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
			assert.Contains(t, rec.Body.String(), tt.message)
			assert.Equal(t, before, readPersonFile(t, srv, "person-dad"))
		})
	}
}

// An unquoted year or day in a hand-written file is not a string once parsed,
// and must come through an unrelated edit unchanged.
func TestServeEditPersonDetails_UnquotedDates(t *testing.T) {
	srv := newEditTestServer(t)
	path := filepath.Join(srv.archivePath, "persons", "person-dad.glx")
	require.NoError(t, os.WriteFile(path, []byte(`persons:
  person-dad:
    properties:
      name: Robert Webb
      occupation:
        - value: Farmer
          date: 1850
        - value: Miller
          date: 1860-05-01
`), 0o644))
	require.NoError(t, srv.reloadArchive())

	form := editForm(t, srv, "person-dad")
	assert.Equal(t, []datedValueDTO{{"Farmer", "1850"}, {"Miller", "1860-05-01"}}, form.Occupation.Values)
	occupation := recordedRows(form.Occupation.Values)
	rec := doEditRequest(t, srv, http.MethodPut, "/api/persons/person-dad", personUpdateRequest{
		Version: form.Version, Name: form.Name, Occupation: &occupation, Notes: &[]string{"Moved west."},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, form.Occupation, editForm(t, srv, "person-dad").Occupation)
	assert.NotContains(t, readPersonFile(t, srv, "person-dad"), "T00:00:00")
}

func TestEditedDatedValues(t *testing.T) {
	first, second := 0, 1
	noted := map[string]any{"value": "Farmer", "date": "1850", "notes": "From the census."}
	miller := map[string]any{"value": "Miller", "date": "1860"}

	tests := map[string]struct {
		raw   any
		edits []datedValueEdit
		want  any
	}{
		"a plain value gains a date": {
			"Farmer",
			[]datedValueEdit{{Index: &first, Value: "Farmer", Date: "1850"}},
			map[string]any{"value": "Farmer", "date": "1850"},
		},
		"an only entry loses its date": {
			miller, []datedValueEdit{{Index: &first, Value: "Miller"}}, "Miller",
		},
		"a second row makes a list": {
			"Farmer",
			[]datedValueEdit{{Index: &first, Value: "Farmer"}, {Value: "Miller", Date: "1860"}},
			[]any{map[string]any{"value": "Farmer"}, miller},
		},
		"what the form does not show is kept": {
			[]any{noted, miller},
			[]datedValueEdit{{Index: &first, Value: "Farmer", Date: "1851"}, {Index: &second, Value: "Miller", Date: "1860"}},
			[]any{map[string]any{"value": "Farmer", "date": "1851", "notes": "From the census."}, miller},
		},
		"a removed row leaves the list a list": {
			[]any{noted, miller}, []datedValueEdit{{Index: &second, Value: "Miller", Date: "1860"}}, []any{miller},
		},
		"the last row removed": {miller, nil, nil},
		"an unquoted date left alone": {
			map[string]any{"value": "Miller", "date": time.Date(1860, 5, 1, 0, 0, 0, 0, time.UTC)},
			[]datedValueEdit{{Index: &first, Value: "Miller", Date: "1860-05-01"}},
			map[string]any{"value": "Miller", "date": time.Date(1860, 5, 1, 0, 0, 0, 0, time.UTC)},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := editedDatedValues(tt.raw, tt.edits, func(string) error { return nil })
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
	assert.Equal(t, "1850", noted["date"], "the stored entry is not modified in place")
}

func TestEditedDatedValues_OddShapes(t *testing.T) {
	for name, raw := range map[string]any{
		"a list of plain values": []any{"Farmer", "Miller"},
		"no value":               map[string]any{"date": "1850"},
		"a nested date":          map[string]any{"value": "Farmer", "date": []any{"1850"}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.False(t, datedValuesForm(raw).Editable)
			_, err := editedDatedValues(raw, nil, func(string) error { return assert.AnError })
			assert.ErrorIs(t, err, ErrServeValuesNotEditable)
		})
	}
}

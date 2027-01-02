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
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addArchiveFile writes one more file into the archive and reloads it.
func addArchiveFile(t *testing.T, srv *viewerServer, relPath, content string) string {
	t.Helper()
	path := filepath.Join(srv.archivePath, filepath.FromSlash(relPath))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	require.NoError(t, srv.reloadArchive())

	return path
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	return string(data)
}

// removeLoaded loads the record's form and removes the record with its version.
func removeLoaded(t *testing.T, srv *viewerServer, url string) *httptest.ResponseRecorder {
	t.Helper()
	var form struct {
		Version string `json:"version"`
	}
	rec := doServeRequest(t, srv, url+"/edit", &form)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	return doEditRequest(t, srv, http.MethodDelete, url, recordRemoveRequest{Version: form.Version})
}

// spareEvent is an event nothing refers to.
const spareEvent = `events:
  event-spare:
    type: census
    participants:
      - person: person-mom
        role: principal
`

const spareEventURL = "/api/events/event-spare"

func TestServeRemoveDeletesAFileWithNothingElseInIt(t *testing.T) {
	srv := newEditTestServer(t)
	path := addArchiveFile(t, srv, "events/event-spare.glx", spareEvent)
	rec := removeLoaded(t, srv, spareEventURL)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NoFileExists(t, path)
	assert.NotContains(t, srv.archive.Events, "event-spare")

	writeMarriageFile(t, srv)
	rec = removeLoaded(t, srv, marriageURL)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NoFileExists(t, marriageFile(srv))
	assert.NotContains(t, srv.archive.Relationships, "relationship-marriage")
	assert.Contains(t, srv.archive.Persons, "person-dad", "the people stay")
}

func TestServeRemoveKeepsTheRestOfTheFile(t *testing.T) {
	const places = `places:
  # By the river.
  place-chapel: # kept
    name: 'Chapel'
`
	const other = `  # The next census.
  event-other: # kept
    type: census
    date: "1870"
    participants:
      - person: person-mom
`
	for name, tc := range map[string]struct{ content, want string }{
		"another record in the section": {
			content: "# Shared.\n" + spareEvent + other + places,
			want:    "# Shared.\nevents:\n" + other + places,
		},
		"the section's last record": {
			content: places + spareEvent,
			want:    places,
		},
		"the first section, under the file's comment": {
			content: "# Shared.\n" + spareEvent + places,
			want:    "# Shared.\n" + places,
		},
		"Windows line endings": {
			content: strings.ReplaceAll(spareEvent+other, "\n", "\r\n"),
			want:    strings.ReplaceAll("events:\n"+other, "\n", "\r\n"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := newEditTestServer(t)
			path := addArchiveFile(t, srv, "shared.glx", tc.content)
			rec := removeLoaded(t, srv, spareEventURL)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Equal(t, tc.want, readFileString(t, path))
		})
	}
}

// The node edit cannot remove an anchor that the rest of the file uses, so the
// file is written afresh, with the same records.
func TestServeRemoveRecordWithAnAnchorUsedElsewhere(t *testing.T) {
	srv := newEditTestServer(t)
	path := addArchiveFile(t, srv, "shared.glx", `events:
  event-spare:
    type: census
    participants: &household
      - person: person-mom
        role: principal
  event-other:
    type: census
    participants: *household
`)
	rec := removeLoaded(t, srv, spareEventURL)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, readFileString(t, path), "event-spare")
	require.Contains(t, srv.archive.Events, "event-other")
	assert.Equal(t, "person-mom", srv.archive.Events["event-other"].Participants[0].Person)
}

func TestServeRemoveRefusesAReferencedRecord(t *testing.T) {
	srv := newEditTestServer(t)
	path := addArchiveFile(t, srv, "events/event-spare.glx", spareEvent)
	const assertion = `assertions:
  assertion-spare-%d:
    subject:
      event: event-spare
    property: date
    value: "1860"
    confidence: low
`
	addArchiveFile(t, srv, "assertions/assertion-spare-0.glx", fmt.Sprintf(assertion, 0))
	addArchiveFile(t, srv, "relationships/relationship-spare.glx", `relationships:
  relationship-spare:
    type: marriage
    start_event: event-spare
    end_event: event-spare
    participants:
      - person: person-mom
        role: spouse
`)
	rec := removeLoaded(t, srv, spareEventURL)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "assertion assertion-spare-0, relationship relationship-spare\"")
	assert.Equal(t, spareEvent, readFileString(t, path))

	for i := 1; i <= maxReferrersNamed; i++ {
		addArchiveFile(t, srv, fmt.Sprintf("assertions/assertion-spare-%d.glx", i), fmt.Sprintf(assertion, i))
	}
	rec = removeLoaded(t, srv, spareEventURL)
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "assertion-spare-4, and 2 more")
}

// An error elsewhere in the archive does not stand in the way, and a removal
// may be how it is put right.
func TestServeRemoveFromAnInvalidArchive(t *testing.T) {
	srv := newEditTestServer(t)
	path := addArchiveFile(t, srv, "events/event-spare.glx",
		strings.Replace(spareEvent, "person-mom", "person-nobody", 1))
	rec := removeLoaded(t, srv, spareEventURL)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NoFileExists(t, path)
}

func TestServeRemoveRefusals(t *testing.T) {
	srv := newEditTestServer(t)
	path := addArchiveFile(t, srv, "events/event-spare.glx", spareEvent)

	rec := doEditRequest(t, srv, http.MethodDelete, spareEventURL, recordRemoveRequest{Version: "stale"})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	rec = doEditRequest(t, srv, http.MethodDelete, spareEventURL, map[string]any{})
	assert.Equal(t, http.StatusConflict, rec.Code, "a version is required")
	rec = doEditRequest(t, srv, http.MethodDelete, spareEventURL, map[string]any{"force": true})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	for _, url := range []string{"/api/events/event-none", "/api/relationships/event-spare"} {
		rec = doEditRequest(t, srv, http.MethodDelete, url, recordRemoveRequest{})
		assert.Equal(t, http.StatusNotFound, rec.Code, url)
	}

	srv.editable = false
	rec = doEditRequest(t, srv, http.MethodDelete, spareEventURL, recordRemoveRequest{})
	assert.NotEqual(t, http.StatusOK, rec.Code)
	assert.Equal(t, spareEvent, readFileString(t, path))
}

func TestServeCommitRecordsRemoval(t *testing.T) {
	srv := newHistoryTestServer(t)
	dir := srv.archivePath
	addArchiveFile(t, srv, "households/1860/spare.glx", spareEvent)
	historyGit(t, dir, "add", "-A")
	historyGit(t, dir, "commit", "-m", "Add a census")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "staged.txt"), []byte("staged\n"), 0o600))
	historyGit(t, dir, "add", "staged.txt")

	rec := removeLoaded(t, srv, spareEventURL)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "historyError")
	assert.Equal(t, "Remove event: Mary Lane (census)", historyGit(t, dir, "log", "-1", "--format=%s"))
	assert.Equal(t, "D\thouseholds/1860/spare.glx", historyGit(t, dir, "show", "--name-status", "--format=", "HEAD"))
	assert.Empty(t, historyGit(t, dir, "ls-tree", "HEAD", "households"), "no empty directory is recorded")

	rec = removeLoaded(t, srv, marriageURL)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "Remove relationship: Robert Webb, Mary Lane (marriage)", historyGit(t, dir, "log", "-1", "--format=%s"))
	assert.Equal(t, "D\trelationships/relationship-marriage.glx",
		historyGit(t, dir, "show", "--name-status", "--format=", "HEAD"))

	assert.Equal(t, "A  staged.txt", historyGit(t, dir, "status", "--porcelain"))
	historyGit(t, dir, "fsck", "--strict")
}

// Removing a file Git never had makes no commit, and one that was only staged
// does not stay staged.
func TestServeCommitRemovalOfAnUncommittedFile(t *testing.T) {
	for _, stage := range []bool{false, true} {
		t.Run(fmt.Sprintf("staged=%t", stage), func(t *testing.T) {
			srv := newHistoryTestServer(t)
			dir := srv.archivePath
			before := commitCount(t, dir)
			addArchiveFile(t, srv, "events/event-spare.glx", spareEvent)
			if stage {
				historyGit(t, dir, "add", "-A")
			}

			rec := removeLoaded(t, srv, spareEventURL)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "historyError")
			assert.Equal(t, before, commitCount(t, dir))
			assert.Empty(t, historyGit(t, dir, "status", "--porcelain"))
		})
	}
}

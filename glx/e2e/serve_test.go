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

package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var serveURLPattern = regexp.MustCompile(`Open this URL in your browser: (http://\S+)`)

// lockedBuffer is a bytes.Buffer safe to write from one goroutine while the
// test reads it from another: the scanner goroutine appends serve's stdout,
// and os/exec copies its stderr from a goroutine of its own.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// servedViewer is a running `glx serve` process.
type servedViewer struct {
	url    string
	cmd    *exec.Cmd
	stdout *lockedBuffer
	// done receives cmd.Wait's result once serve has exited and its stdout
	// is fully read. Only the scanner goroutine calls Wait.
	done chan error
	// exited is closed alongside done, so cleanup can tell whether a test
	// already consumed the result.
	exited chan struct{}
}

// startServe launches `glx serve --port 0 args...` in workDir and waits for
// the URL it prints. The process is stopped when the test ends.
func startServe(t *testing.T, workDir string, args ...string) *servedViewer {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), cliBinary(), append([]string{"serve", "--port", "0"}, args...)...) //nolint:gosec // test-controlled args
	cmd.Dir = workDir
	cmd.Env = envWithout(os.Environ(), "GLX_CACHE")
	pipe, err := cmd.StdoutPipe()
	require.NoError(t, err)
	stderr := &lockedBuffer{}
	cmd.Stderr = stderr
	require.NoError(t, cmd.Start())

	v := &servedViewer{cmd: cmd, stdout: &lockedBuffer{}, done: make(chan error, 1), exited: make(chan struct{})}
	urls := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(pipe)
		for scanner.Scan() {
			line := scanner.Text()
			_, _ = v.stdout.Write([]byte(line + "\n"))
			if m := serveURLPattern.FindStringSubmatch(line); m != nil {
				select {
				case urls <- strings.TrimSuffix(m[1], "/"):
				default:
				}
			}
		}
		v.done <- cmd.Wait()
		close(v.exited)
	}()
	t.Cleanup(func() {
		select {
		case <-v.exited:
		default:
			_ = cmd.Process.Kill()
			<-v.exited
		}
	})

	select {
	case v.url = <-urls:
	case err := <-v.done:
		t.Fatalf("glx serve exited before printing a URL: %v\nstderr:\n%s", err, stderr.String())
	case <-time.After(30 * time.Second):
		t.Fatalf("glx serve printed no URL within 30s\nstdout:\n%s\nstderr:\n%s", v.stdout.String(), stderr.String())
	}

	return v
}

// getJSON fetches path from the viewer and decodes the JSON body.
func (v *servedViewer) getJSON(t *testing.T, path string) (int, any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, v.url+path, nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var decoded any
	if resp.StatusCode == http.StatusOK {
		require.NoError(t, json.Unmarshal(body, &decoded), "%s returned non-JSON:\n%s", path, body)
	}

	return resp.StatusCode, decoded
}

func TestServe_ServesArchiveAPIAndStops(t *testing.T) {
	archive := copyExample(t, "basic-family")
	before := snapshotTree(t, archive)

	v := startServe(t, archive)

	assert.Contains(t, v.stdout.String(), "4 persons, 1 sources, 5 events")
	for _, path := range []string{
		"/api/overview",
		"/api/persons",
		"/api/persons/person-robert-thompson",
		"/api/persons/person-alice-thompson/tree",
		"/api/sources",
		"/api/sources/source-sangamon-births",
	} {
		status, body := v.getJSON(t, path)
		assert.Equal(t, http.StatusOK, status, path)
		assert.NotEmpty(t, body, path)
	}
	status, _ := v.getJSON(t, "/api/persons/person-nobody")
	assert.Equal(t, http.StatusNotFound, status)
	// Serving is read-only on every platform, checked before the
	// platform-specific shutdown below.
	assertTreeUnchanged(t, before, archive)

	if runtime.GOOS == "windows" {
		// No SIGINT for a child process on Windows; cleanup kills it.
		return
	}
	require.NoError(t, v.cmd.Process.Signal(os.Interrupt))
	select {
	case err := <-v.done:
		require.NoError(t, err, "serve must exit 0 on Ctrl-C")
	case <-time.After(15 * time.Second):
		t.Fatal("glx serve did not stop within 15s of SIGINT")
	}
	assert.Contains(t, v.stdout.String(), "Viewer stopped.")
}

func TestServe_PathArgumentFromOutside(t *testing.T) {
	archive := copyExample(t, "single-file")

	v := startServe(t, t.TempDir(), filepath.Join(archive, "archive.glx"))

	status, _ := v.getJSON(t, "/api/overview")
	assert.Equal(t, http.StatusOK, status)
}

func TestServe_Errors(t *testing.T) {
	work := t.TempDir()

	assertExitWithStderr(t, runGLX(t, work, "serve", "does-not-exist"), "cannot access path")
	assertExitWithStderr(t, runGLX(t, work, "serve", "a", "b"), "accepts at most 1 arg(s), received 2")
}

// sendJSON makes a same-origin JSON write request, as the editor UI does, and
// decodes the response.
func (v *servedViewer) sendJSON(t *testing.T, method, path string, payload any) (int, map[string]any) {
	t.Helper()
	data, err := json.Marshal(payload)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), method, v.url+path, bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Set("Origin", v.url)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var decoded map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&decoded))

	return resp.StatusCode, decoded
}

func TestServe_EditWritesOnlyTheTouchedFiles(t *testing.T) {
	archive := copyExample(t, "basic-family")
	before := snapshotTree(t, archive)

	v := startServe(t, archive, "--edit")
	assert.Contains(t, v.stdout.String(), "Editing enabled")

	_, form := v.getJSON(t, "/api/persons/person-robert-thompson/edit")
	status, body := v.sendJSON(t, http.MethodPut, "/api/persons/person-robert-thompson", map[string]any{
		"version": form.(map[string]any)["version"],
		"name":    map[string]any{"given": "Robert", "surname": "Thompson", "suffix": "Sr."},
		"sex":     "male",
	})
	require.Equal(t, http.StatusOK, status, body)

	status, body = v.sendJSON(t, http.MethodPost, "/api/persons", map[string]any{
		"name": map[string]any{"given": "Eliza", "surname": "Thompson"},
		"sex":  "female",
	})
	require.Equal(t, http.StatusCreated, status, body)
	newID, _ := body["id"].(string)
	require.NotEmpty(t, newID)

	status, body = v.sendJSON(t, http.MethodPost, "/api/relationships", map[string]any{
		"type": "biological_parent_child", "personId": "person-robert-thompson",
		"relativeId": newID, "relation": "child",
	})
	require.Equal(t, http.StatusCreated, status, body)
	relID, _ := body["id"].(string)

	_, form = v.getJSON(t, "/api/relationships/"+relID+"/edit")
	status, body = v.sendJSON(t, http.MethodPut, "/api/relationships/"+relID, map[string]any{
		"version": form.(map[string]any)["version"],
		"type":    "adoptive_parent_child",
		"participants": []any{
			map[string]any{"index": 0, "role": "adoptive_parent"}, map[string]any{"index": 1, "role": "adopted_child"},
		},
		"notes": []any{"Adopted in infancy."},
	})
	require.Equal(t, http.StatusOK, status, body)

	status, body = v.sendJSON(t, http.MethodPost, "/api/places", map[string]any{
		"name": "Ward 3", "type": "district", "parentId": "place-springfield",
	})
	require.Equal(t, http.StatusCreated, status, body)
	placeID, _ := body["id"].(string)

	status, body = v.sendJSON(t, http.MethodPost, "/api/events", map[string]any{
		"type": "birth", "date": "ABT 1880", "placeId": placeID,
		"participants": []any{map[string]any{"personId": newID, "role": "principal"}},
	})
	require.Equal(t, http.StatusCreated, status, body)
	eventID, _ := body["id"].(string)

	_, form = v.getJSON(t, "/api/events/"+eventID+"/edit")
	status, body = v.sendJSON(t, http.MethodPut, "/api/events/"+eventID, map[string]any{
		"version": form.(map[string]any)["version"],
		"type":    "birth", "date": "1881-02-03", "placeId": "place-springfield",
		"participants": []any{map[string]any{"index": 0, "role": "principal"}},
	})
	require.Equal(t, http.StatusOK, status, body)

	// An event added by mistake and removed again leaves nothing behind.
	status, body = v.sendJSON(t, http.MethodPost, "/api/events", map[string]any{
		"type": "death", "date": "1900",
		"participants": []any{map[string]any{"personId": newID, "role": "principal"}},
	})
	require.Equal(t, http.StatusCreated, status, body)
	mistakeID, _ := body["id"].(string)
	_, form = v.getJSON(t, "/api/events/"+mistakeID+"/edit")
	status, body = v.sendJSON(t, http.MethodDelete, "/api/events/"+mistakeID, map[string]any{
		"version": form.(map[string]any)["version"],
	})
	require.Equal(t, http.StatusOK, status, body)

	// snapshotTree keys are slash-separated on every OS.
	diff := diffTrees(before, snapshotTree(t, archive))
	assert.Equal(t, []string{"persons/person-robert-thompson.glx"}, diff.changed)
	assert.ElementsMatch(t, []string{
		"persons/" + newID + ".glx",
		"relationships/" + relID + ".glx",
		"events/" + eventID + ".glx",
		"places/" + placeID + ".glx",
	}, diff.created)
	assert.Empty(t, diff.removed)

	// The served snapshot reflects the writes without a restart.
	_, detail := v.getJSON(t, "/api/persons/person-robert-thompson")
	assert.Equal(t, "Robert Thompson Sr.", detail.(map[string]any)["names"].([]any)[0])

	// The CLI reads the edited archive as valid.
	assertArchiveValid(t, archive)
}

func TestServe_EditRefusesSingleFileArchive(t *testing.T) {
	archive := copyExample(t, "single-file")

	assertExitWithStderr(t, runGLX(t, archive, "serve", "--edit", "archive.glx"), "needs a multi-file (directory) archive")
}

func TestServe_CommitRecordsEditsInGit(t *testing.T) {
	archive := copyExample(t, "basic-family")
	gitIn := func(args ...string) string {
		out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", archive}, args...)...).CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, out)

		return strings.TrimSpace(string(out))
	}
	gitIn("init")
	gitIn("config", "user.name", "Test Researcher")
	gitIn("config", "user.email", "researcher@example.com")
	gitIn("config", "commit.gpgsign", "false")
	gitIn("config", "core.autocrlf", "false")
	gitIn("add", ".")
	gitIn("commit", "-m", "Initial archive")

	assertExitWithStderr(t, runGLX(t, archive, "serve", "--commit"), "needs --edit")

	v := startServe(t, archive, "--edit", "--commit")
	assert.Contains(t, v.stdout.String(), "as Test Researcher <researcher@example.com>")

	status, body := v.sendJSON(t, http.MethodPost, "/api/persons", map[string]any{
		"name": map[string]any{"given": "Eliza", "surname": "Thompson"},
	})
	require.Equal(t, http.StatusCreated, status, body)
	assert.NotContains(t, body, "historyError")
	assert.Equal(t, "Add person: Eliza Thompson", gitIn("log", "-1", "--format=%s"))
	assert.Empty(t, gitIn("status", "--porcelain"))
}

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
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// historyGit runs the real git binary in dir, so the tests check that git
// itself accepts what go-git wrote.
func historyGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)

	return strings.TrimSpace(string(out))
}

// isolateGitConfig keeps the developer's own gitconfig out of a test.
func isolateGitConfig(t *testing.T) {
	t.Helper()
	original := loadGitConfig
	loadGitConfig = func(config.Scope) (*config.Config, error) { return config.NewConfig(), nil }
	t.Cleanup(func() { loadGitConfig = original })
}

func commitAll(t *testing.T, repo string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Test Researcher"},
		{"config", "user.email", "researcher@example.com"},
		{"config", "commit.gpgsign", "false"},
		{"config", "core.autocrlf", "false"},
		{"add", "."},
		{"commit", "-m", "Initial archive"},
	} {
		historyGit(t, repo, args...)
	}
}

// newHistoryTestServer is newEditTestServer with its archive committed to a
// Git repository and history on.
func newHistoryTestServer(t *testing.T) *viewerServer {
	t.Helper()
	isolateGitConfig(t)
	srv := newEditTestServer(t)
	commitAll(t, srv.archivePath)
	openTestHistory(t, srv)

	return srv
}

func openTestHistory(t *testing.T, srv *viewerServer) {
	t.Helper()
	history, err := openEditHistory(srv.archivePath)
	require.NoError(t, err)
	srv.history = history
}

// addTestPerson adds a person through the API and returns the response.
func addTestPerson(t *testing.T, srv *viewerServer) savedDTO {
	t.Helper()
	rec := doEditRequest(t, srv, http.MethodPost, "/api/persons", map[string]any{
		"name": map[string]any{"given": "Eliza", "surname": "Webb"},
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var saved savedDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saved))
	require.FileExists(t, filepath.Join(srv.archivePath, "persons", saved.ID+".glx"))

	return saved
}

func commitCount(t *testing.T, dir string) string {
	t.Helper()

	return historyGit(t, dir, "rev-list", "--count", "HEAD")
}

func TestServeCommitRecordsEachChange(t *testing.T) {
	srv := newHistoryTestServer(t)
	dir := srv.archivePath

	saved := addTestPerson(t, srv)
	assert.Empty(t, saved.HistoryError)
	assert.Equal(t, "Add person: Eliza Webb", historyGit(t, dir, "log", "-1", "--format=%s"))
	assert.Equal(t, "Test Researcher <researcher@example.com>", historyGit(t, dir, "log", "-1", "--format=%an <%ae>"))
	assert.Equal(t, "persons/"+saved.ID+".glx", historyGit(t, dir, "show", "--name-only", "--format=", "HEAD"))

	form := editForm(t, srv, saved.ID)
	update := map[string]any{"version": form.Version, "name": map[string]any{"given": "Eliza Ann", "surname": "Webb"}}
	rec := doEditRequest(t, srv, http.MethodPut, "/api/persons/"+saved.ID, update)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "Edit person: Eliza Ann Webb", historyGit(t, dir, "log", "-1", "--format=%s"))

	rec = doEditRequest(t, srv, http.MethodPost, "/api/relationships", map[string]any{
		"type": "biological_parent_child", "personId": "person-dad", "relativeId": saved.ID, "relation": "child",
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	subject := historyGit(t, dir, "log", "-1", "--format=%s")
	assert.True(t, strings.HasPrefix(subject, "Add relationship: "), subject)
	assert.Contains(t, subject, "Eliza Ann Webb")
	assert.Contains(t, subject, "(biological_parent_child)")

	// Saving a form with nothing changed adds no commit.
	form = editForm(t, srv, saved.ID)
	update["version"] = form.Version
	rec = doEditRequest(t, srv, http.MethodPut, "/api/persons/"+saved.ID, update)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "4", commitCount(t, dir))

	assert.Empty(t, historyGit(t, dir, "status", "--porcelain"))
	historyGit(t, dir, "fsck", "--strict")
}

func TestServeCommitLeavesOtherChangesAlone(t *testing.T) {
	srv := newHistoryTestServer(t)
	dir := srv.archivePath
	require.NoError(t, os.WriteFile(filepath.Join(dir, "staged.txt"), []byte("staged\n"), 0o600))
	historyGit(t, dir, "add", "staged.txt")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "loose.txt"), []byte("loose\n"), 0o600))

	saved := addTestPerson(t, srv)

	assert.Empty(t, saved.HistoryError)
	assert.Equal(t, "persons/"+saved.ID+".glx", historyGit(t, dir, "show", "--name-only", "--format=", "HEAD"))
	assert.Equal(t, "A  staged.txt\n?? loose.txt", historyGit(t, dir, "status", "--porcelain"))
}

func TestServeCommitArchiveInsideLargerRepository(t *testing.T) {
	isolateGitConfig(t)
	srv := newEditTestServer(t)
	repo := t.TempDir()
	nested := filepath.Join(repo, "research", "webb")
	require.NoError(t, os.MkdirAll(filepath.Dir(nested), 0o750))
	require.NoError(t, os.CopyFS(nested, os.DirFS(srv.archivePath)))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "research.txt"), []byte("notes\n"), 0o600))
	commitAll(t, repo)

	t.Run("subdirectory", func(t *testing.T) {
		srv.archivePath = nested
		openTestHistory(t, srv)
		saved := addTestPerson(t, srv)
		assert.Empty(t, saved.HistoryError)
		assert.Equal(t, "research/webb/persons/"+saved.ID+".glx",
			historyGit(t, repo, "show", "--name-only", "--format=", "HEAD"))
		assert.Empty(t, historyGit(t, repo, "status", "--porcelain"))
		historyGit(t, repo, "fsck", "--strict")
	})

	t.Run("linked worktree", func(t *testing.T) {
		linked := filepath.Join(t.TempDir(), "linked")
		historyGit(t, repo, "worktree", "add", "-b", "hypothesis", linked)
		mainBefore := historyGit(t, repo, "rev-parse", "main")
		srv.archivePath = filepath.Join(linked, "research", "webb")
		openTestHistory(t, srv)
		saved := addTestPerson(t, srv)
		assert.Empty(t, saved.HistoryError)
		assert.Equal(t, "Add person: Eliza Webb", historyGit(t, repo, "log", "-1", "--format=%s", "hypothesis"))
		assert.Equal(t, mainBefore, historyGit(t, repo, "rev-parse", "main"))
		assert.Empty(t, historyGit(t, linked, "status", "--porcelain"))
	})
}

// A change that cannot be committed is still saved, and the answer says why.
func TestServeCommitFailureKeepsTheSave(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  error
	}{
		{"unfinished merge", func(t *testing.T, dir string) {
			t.Helper()
			sha := historyGit(t, dir, "rev-parse", "HEAD")
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".git", "MERGE_HEAD"), []byte(sha+"\n"), 0o600))
		}, ErrServeCommitUnfinished},
		{"index locked", func(t *testing.T, dir string) {
			t.Helper()
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".git", "index.lock"), nil, 0o600))
		}, ErrServeCommitLocked},
		{"unresolved stash conflict", func(t *testing.T, dir string) {
			t.Helper()
			blob := historyGit(t, dir, "hash-object", "-w", "--stdin")
			cmd := exec.CommandContext(t.Context(), "git", "-C", dir, "update-index", "--index-info")
			cmd.Stdin = strings.NewReader("100644 " + blob + " 2\tnotes.txt\n100644 " + blob + " 3\tnotes.txt\n")
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
		}, ErrServeCommitConflicts},
		{"detached", func(t *testing.T, dir string) {
			t.Helper()
			historyGit(t, dir, "checkout", "--detach")
		}, ErrServeCommitDetached},
		{"ignored by .gitignore", func(t *testing.T, dir string) {
			t.Helper()
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("persons/\n"), 0o600))
		}, ErrServeCommitIgnored},
		{"ignored by info/exclude", func(t *testing.T, dir string) {
			t.Helper()
			require.NoError(t, os.MkdirAll(filepath.Join(dir, ".git", "info"), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("*.glx\n"), 0o600))
		}, ErrServeCommitIgnored},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newHistoryTestServer(t)
			tt.setup(t, srv.archivePath)

			saved := addTestPerson(t, srv)

			assert.Contains(t, saved.HistoryError, tt.want.Error())
			assert.Equal(t, "1", commitCount(t, srv.archivePath))
		})
	}

	t.Run("works again once the merge is finished", func(t *testing.T) {
		srv := newHistoryTestServer(t)
		marker := filepath.Join(srv.archivePath, ".git", "MERGE_HEAD")
		require.NoError(t, os.WriteFile(marker, nil, 0o600))
		assert.NotEmpty(t, addTestPerson(t, srv).HistoryError)
		require.NoError(t, os.Remove(marker))
		assert.Empty(t, addTestPerson(t, srv).HistoryError)
	})
}

// Git tracks a symlink or a submodule as one entry. A commit must not replace
// it with a directory holding only the edited file.
func TestServeCommitKeepsLinkedDirectories(t *testing.T) {
	t.Run("symlink", func(t *testing.T) {
		isolateGitConfig(t)
		srv := newEditTestServer(t)
		persons := filepath.Join(srv.archivePath, "persons")
		require.NoError(t, os.Rename(persons, filepath.Join(srv.archivePath, "people")))
		if err := os.Symlink("people", persons); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		commitAll(t, srv.archivePath)
		openTestHistory(t, srv)

		err := srv.history.commitFile("persons/person-dad.glx", "Edit person: Dad")

		require.ErrorIs(t, err, ErrServeCommitNotDirectory)
		assert.Equal(t, "1", commitCount(t, srv.archivePath))
	})
	t.Run("submodule", func(t *testing.T) {
		srv := newHistoryTestServer(t)
		dir := srv.archivePath
		head := historyGit(t, dir, "rev-parse", "HEAD")
		historyGit(t, dir, "rm", "-r", "-q", "--cached", "persons")
		historyGit(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+head+",persons")
		historyGit(t, dir, "commit", "-q", "-m", "Move persons to a submodule")

		saved := addTestPerson(t, srv)

		assert.Contains(t, saved.HistoryError, ErrServeCommitNotDirectory.Error())
		assert.Equal(t, "2", commitCount(t, dir))
	})
}

// An index go-git cannot write must stop the commit before the branch moves,
// and must be left as it was.
func TestServeCommitFailedIndexWriteChangesNothing(t *testing.T) {
	srv := newHistoryTestServer(t)
	dir := srv.archivePath
	saved := addTestPerson(t, srv)
	require.Empty(t, saved.HistoryError)
	before, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	require.NoError(t, err)

	// The index format has no room for a time before 1970.
	file := filepath.Join(dir, "persons", saved.ID+".glx")
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(file, append(data, "# note\n"...), 0o600))
	old := time.Date(1960, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(file, old, old))

	require.Error(t, srv.history.commitFile("persons/"+saved.ID+".glx", "Edit person"))

	after, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
	require.NoError(t, err)
	assert.Equal(t, before, after)
	assert.Equal(t, "2", commitCount(t, dir))
	assert.NoFileExists(t, filepath.Join(dir, ".git", "index.lock"))
}

func TestOpenEditHistoryRefusals(t *testing.T) {
	isolateGitConfig(t)

	t.Run("no repository", func(t *testing.T) {
		_, err := openEditHistory(t.TempDir())
		require.ErrorIs(t, err, ErrServeCommitNoRepo)
	})
	t.Run("no commits", func(t *testing.T) {
		dir := t.TempDir()
		historyGit(t, dir, "init")
		_, err := openEditHistory(dir)
		require.ErrorIs(t, err, ErrServeCommitNoCommits)
	})

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o600))
	commitAll(t, dir)

	t.Run("signing", func(t *testing.T) {
		historyGit(t, dir, "config", "commit.gpgsign", "true")
		_, err := openEditHistory(dir)
		require.ErrorIs(t, err, ErrServeCommitSigning)
		historyGit(t, dir, "config", "commit.gpgsign", "false")
	})
	t.Run("identity", func(t *testing.T) {
		historyGit(t, dir, "config", "--unset", "user.email")
		_, err := openEditHistory(dir)
		require.ErrorIs(t, err, ErrServeCommitNoIdentity)

		// The user's own gitconfig supplies what the repository does not.
		loadGitConfig = func(scope config.Scope) (*config.Config, error) {
			cfg := config.NewConfig()
			if scope == config.GlobalScope {
				cfg.Raw.Section("user").SetOption("email", "global@example.com")
			}

			return cfg, nil
		}
		history, err := openEditHistory(dir)
		require.NoError(t, err)
		assert.Contains(t, history.describe(), "on main as Test Researcher <global@example.com>")
	})
	t.Run("commit without edit", func(t *testing.T) {
		require.ErrorIs(t, serveArchive(SystemIOStreams(), serveOptions{ArchivePath: dir, Commit: true}), ErrServeCommitNeedsEdit)
	})
}

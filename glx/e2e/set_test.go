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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// glx set research-log edits one log in place: only its file changes, the
// searches survive, --status "" removes the status, and the archive stays
// valid throughout.
func TestSetResearchLog_EditsInPlace(t *testing.T) {
	archive := copyExample(t, "complete-family")
	logPath := filepath.Join(archive, "research_logs", "research-log-john-smith-birth.glx")
	before := snapshotTree(t, archive)
	original, err := os.ReadFile(logPath)
	require.NoError(t, err)

	res := runGLX(t, archive, "set", "research-log", "research-log-john-smith-birth",
		"--status", "blocked", "--property", "recheck_after=2027-06",
		"--note", "Waiting on the county clerk")
	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Equal(t, "research-log-john-smith-birth\n", res.stdout)
	assert.Contains(t, res.stderr, "Setting research-log: research-log-john-smith-birth (status, properties.recheck_after, +1 note(s)")

	diff := diffTrees(before, snapshotTree(t, archive))
	assert.Equal(t, []string{"research_logs/research-log-john-smith-birth.glx"}, diff.changed)
	assert.Empty(t, diff.created)

	updated, err := os.ReadFile(logPath)
	require.NoError(t, err)
	body := string(updated)
	assert.Contains(t, body, "status: blocked")
	assert.Contains(t, body, "recheck_after: 2027-06")
	assert.Contains(t, body, "Waiting on the county clerk")
	assert.Equal(t, strings.Count(string(original), "repository:"), strings.Count(body, "repository:"), "searches are kept")
	assertArchiveValid(t, archive)

	cleared := runGLX(t, archive, "set", "research-log", "research-log-john-smith-birth",
		"--status", "", "--unset-property", "recheck_after")
	require.Equal(t, 0, cleared.exitCode, cleared.stderr)
	after, err := os.ReadFile(logPath)
	require.NoError(t, err)
	assert.NotContains(t, string(after), "status: blocked")
	assert.NotContains(t, string(after), "recheck_after")
	assertArchiveValid(t, archive)
}

func TestSetResearchLog_RejectsWithoutWriting(t *testing.T) {
	archive := copyExample(t, "complete-family")
	before := snapshotTree(t, archive)

	for _, args := range [][]string{
		{"set", "research-log", "research-log-john-smith-birth"},
		{"set", "research-log", "research-log-john-smith-birth", "--status", "bogus"},
		{"set", "research-log", "research-log-nope", "--status", "open"},
		{"set", "research-log", "research-log-john-smith-birth", "--unset-property", "nope"},
		{"set", "research-log"},
	} {
		res := runGLX(t, archive, args...)
		assert.NotEqual(t, 0, res.exitCode, "%v should fail", args)
	}
	diff := diffTrees(before, snapshotTree(t, archive))
	assert.Empty(t, diff.changed)
	assert.Empty(t, diff.created)
}

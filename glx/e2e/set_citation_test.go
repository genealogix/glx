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

// glx set citation edits one citation in place: only its file changes, and
// only the lines of the named fields; the other properties and the notes
// survive, a value equal to the current one leaves the file byte-identical,
// and the archive stays valid throughout.
func TestSetCitation_EditsInPlace(t *testing.T) {
	archive := copyExample(t, "complete-family")
	citPath := filepath.Join(archive, "citations", "citation-census-john.glx")
	before := snapshotTree(t, archive)
	original, err := os.ReadFile(citPath)
	require.NoError(t, err)

	corrected := "John Smith, age 1, born Leeds. Father: William Smith, smith"
	res := runGLX(t, archive, "set", "citation", "citation-census-john",
		"--text-from-source", corrected, "--accessed", "2026-04-20",
		"--note", "Re-read from the original image")
	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Equal(t, "citation-census-john\n", res.stdout)
	assert.Contains(t, res.stderr, "Setting citation: citation-census-john (properties.text_from_source, properties.accessed, +1 note(s)")

	diff := diffTrees(before, snapshotTree(t, archive))
	assert.Equal(t, []string{"citations/citation-census-john.glx"}, diff.changed)
	assert.Empty(t, diff.created)

	updated, err := os.ReadFile(citPath)
	require.NoError(t, err)
	body := string(updated)
	assert.Contains(t, body, `text_from_source: "`+corrected+`"`, "the transcription keeps its double quotes")
	assert.Contains(t, body, `locator: "District: Leeds, Piece: 2319, Folio: 234, Page: 23"`, "the locator is kept as written")
	assert.Contains(t, body, "source: source-census-1851")
	assert.Contains(t, body, "accessed:")
	assert.Contains(t, body, "Secondary source - census enumeration")
	assert.Contains(t, body, "Re-read from the original image")
	assert.NotContains(t, body, "blacksmith")
	assertArchiveValid(t, archive)

	// The same value again changes nothing on disk.
	same, err := os.ReadFile(citPath)
	require.NoError(t, err)
	again := runGLX(t, archive, "set", "citation", "citation-census-john", "--text-from-source", corrected)
	require.Equal(t, 0, again.exitCode, again.stderr)
	after, err := os.ReadFile(citPath)
	require.NoError(t, err)
	assert.Equal(t, string(same), string(after))

	// An empty value removes the property.
	cleared := runGLX(t, archive, "set", "citation", "citation-census-john", "--accessed", "")
	require.Equal(t, 0, cleared.exitCode, cleared.stderr)
	final, err := os.ReadFile(citPath)
	require.NoError(t, err)
	assert.NotContains(t, string(final), "accessed:")
	assert.Equal(t, strings.Count(string(original), "\n")+2, strings.Count(string(final), "\n"),
		"the only lines added are the note list's")
	assertArchiveValid(t, archive)
}

func TestSetCitation_RejectsWithoutWriting(t *testing.T) {
	archive := copyExample(t, "complete-family")
	before := snapshotTree(t, archive)

	for _, args := range [][]string{
		{"set", "citation", "citation-census-john"},
		{"set", "citation", "citation-nope", "--locator", "p. 1"},
		{"set", "citation", "citation-census-john", "--source", "source-nope"},
		{"set", "citation", "citation-census-john", "--source", ""},
		{"set", "citation", "citation-census-john", "--repository", "repository-nope"},
		{"set", "citation", "citation-census-john", "--url", ""},
		{"set", "citation", "citation-census-john", "--accessed", "yesterday-ish"},
		{"set", "citation"},
	} {
		res := runGLX(t, archive, args...)
		assert.NotEqual(t, 0, res.exitCode, "%v should fail", args)
	}
	diff := diffTrees(before, snapshotTree(t, archive))
	assert.Empty(t, diff.changed)
	assert.Empty(t, diff.created)
}

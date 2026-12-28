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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The minimal example holds exactly one person, person-abc123, which
// basic-family does not have, so merging it in adds one entity.
const mergeNewPerson = "persons/person-abc123.glx"

func TestMerge_IdenticalMediaRestoresMissingDestinationBinary(t *testing.T) {
	source, dest := copyExample(t, "minimal"), copyExample(t, "minimal")
	metadata := "media:\n  media-shared:\n    uri: media/files/photo.jpg\n    title: Shared photograph\n    mime_type: image/jpeg\n"
	for _, root := range []string{source, dest} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, "media"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, "media/shared.glx"), []byte(metadata), 0o600))
	}
	require.NoError(t, os.MkdirAll(filepath.Join(source, "media/files"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(source, "media/files/photo.jpg"), []byte("source photo"), 0o600))
	sourceBefore, destBefore := snapshotTree(t, source), snapshotTree(t, dest)
	preview := runGLX(t, dest, "merge", source, "--preview")
	require.Zero(t, preview.exitCode, preview.stderr)
	assert.Contains(t, preview.stdout, "Would copy 1 media file(s)")
	assertTreeUnchanged(t, destBefore, dest)
	result := runGLX(t, dest, "merge", source)
	require.Zero(t, result.exitCode, result.stderr)
	assert.Contains(t, result.stdout, "2 identical entities skipped")
	assert.Contains(t, result.stdout, "Media files: 1 copied")
	assert.NotContains(t, result.stdout, "skipped (entity conflict)")
	data, err := os.ReadFile(filepath.Join(dest, "media/files/photo.jpg"))
	require.NoError(t, err)
	assert.Equal(t, "source photo", string(data))
	assert.Equal(t, "media/files/photo.jpg", importedMediaEntity(t, dest, "multi", "media-shared").URI)
	assertTreeUnchanged(t, sourceBefore, source)
	assertArchiveValid(t, dest)
}

// In two copies of one archive a media ID means one item, whatever its file.
func TestMerge_IdenticalMediaKeepsDifferentDestinationBinary(t *testing.T) {
	source, dest := copyExample(t, "minimal"), copyExample(t, "minimal")
	metadata := "media:\n  media-shared:\n    uri: media/files/photo.jpg\n    title: Shared photograph\n    mime_type: image/jpeg\n"
	for root, photo := range map[string]string{source: "source photo", dest: "destination photo"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, "media/files"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, "media/shared.glx"), []byte(metadata), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "media/files/photo.jpg"), []byte(photo), 0o600))
	}
	sourceBefore := snapshotTree(t, source)
	preview := runGLX(t, dest, "merge", source, "--same-ids", "--preview")
	require.Zero(t, preview.exitCode, preview.stderr)
	assert.Contains(t, preview.stdout, "2 identical entities skipped")
	assert.NotContains(t, preview.stdout, "Conflicts (")
	assert.NotContains(t, preview.stdout, "Would copy")
	result := runGLX(t, dest, "merge", source, "--same-ids")
	require.Zero(t, result.exitCode, result.stderr)
	assert.NotContains(t, result.stdout, "Conflicts (")
	assert.NotContains(t, result.stdout, "skipped (entity conflict)")
	entries, err := os.ReadDir(filepath.Join(dest, "media/files"))
	require.NoError(t, err)
	require.Len(t, entries, 1, "no orphan copy of the source binary")
	data, err := os.ReadFile(filepath.Join(dest, "media/files/photo.jpg"))
	require.NoError(t, err)
	assert.Equal(t, "destination photo", string(data))
	assert.Equal(t, "media/files/photo.jpg", importedMediaEntity(t, dest, "multi", "media-shared").URI)
	assertTreeUnchanged(t, sourceBefore, source)
	assertArchiveValid(t, dest)
}

func TestMerge_FromInsideDestination_DefaultIntoFlag(t *testing.T) {
	// cwd is the destination and --into defaults to ".": the #1192 shape.
	dest := copyExample(t, "basic-family")
	src := copyExample(t, "minimal")
	dirBefore := statDir(t, dest)
	readme, err := os.ReadFile(filepath.Join(dest, "README.md"))
	require.NoError(t, err)

	res := runGLX(t, dest, "merge", src)

	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Contains(t, res.stdout, "New entities:")
	assert.Contains(t, res.stdout, "1 persons")
	assertSameDirectory(t, dirBefore, dest)
	assert.FileExists(t, filepath.Join(dest, mergeNewPerson))
	after, err := os.ReadFile(filepath.Join(dest, "README.md"))
	require.NoError(t, err)
	assert.Equal(t, readme, after, "a non-archive file must survive the merge untouched")
	assertArchiveValid(t, dest)
}

func TestMerge_IntoFlagFromOutside(t *testing.T) {
	dest := copyExample(t, "basic-family")
	src := copyExample(t, "minimal")
	srcBefore := snapshotTree(t, src)

	res := runGLX(t, t.TempDir(), "merge", src, "--into", dest)

	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.FileExists(t, filepath.Join(dest, mergeNewPerson))
	assertTreeUnchanged(t, srcBefore, src)
	assertArchiveValid(t, dest)
}

func TestMerge_PreviewWritesNothing(t *testing.T) {
	dest := copyExample(t, "basic-family")
	src := copyExample(t, "minimal")
	before := snapshotTree(t, dest)

	res := runGLX(t, dest, "merge", src, "--preview")

	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Contains(t, res.stdout, "preview — no files written")
	assert.Contains(t, res.stdout, "cross-archive duplicates")
	assertTreeUnchanged(t, before, dest)
}

func TestMerge_ArchiveIntoItselfAddsNothing(t *testing.T) {
	dest := copyExample(t, "basic-family")
	src := copyExample(t, "basic-family")

	res := runGLX(t, dest, "merge", src)

	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.NotContains(t, res.stdout, "New entities:")
	assertArchiveValid(t, dest)
}

func TestMerge_ArgumentCountIsEnforced(t *testing.T) {
	dest := copyExample(t, "basic-family")

	assertExitWithStderr(t, runGLX(t, dest, "merge"), "accepts 1 arg(s), received 0")
	assertExitWithStderr(t, runGLX(t, dest, "merge", "a", "b"), "accepts 1 arg(s), received 2")
}

func TestMerge_MissingPathsFail(t *testing.T) {
	dest := copyExample(t, "basic-family")
	before := snapshotTree(t, dest)

	assertExitWithStderr(t, runGLX(t, dest, "merge", "does-not-exist"), "cannot access source")
	assertExitWithStderr(t, runGLX(t, t.TempDir(), "merge", dest, "--into", "does-not-exist"), "cannot access destination")
	assertTreeUnchanged(t, before, dest)
}

func TestMerge_RejectsCaseVariantIntermediateMediaSymlink(t *testing.T) {
	for _, spelling := range []string{"media", "MEDIA", "Media"} {
		t.Run(spelling, func(t *testing.T) {
			source := t.TempDir()
			dest := copyExample(t, "minimal")
			media := "media:\n  media-source:\n    uri: " + spelling + "/files/photo.jpg\n"
			require.NoError(t, os.WriteFile(filepath.Join(source, "archive.glx"), []byte(media), 0o600))
			require.NoError(t, os.MkdirAll(filepath.Join(source, "assets", "files"), 0o755))
			photo := filepath.Join(source, "assets", "files", "photo.jpg")
			require.NoError(t, os.WriteFile(photo, []byte("source photo"), 0o600))
			if err := os.Symlink("assets", filepath.Join(source, spelling)); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			before := snapshotTree(t, dest)

			result := runGLX(t, dest, "merge", source)

			require.NotZero(t, result.exitCode)
			assert.Contains(t, result.stderr, "symlink")
			assert.Contains(t, result.stderr, "planning source media copies")
			assertTreeUnchanged(t, before, dest)
			actual, err := os.ReadFile(photo)
			require.NoError(t, err)
			assert.Equal(t, "source photo", string(actual))
		})
	}
}

func TestMerge_SingleFileWarnsAboutAmbiguousMediaDirectories(t *testing.T) {
	source := t.TempDir()
	for _, spelling := range []string{"media", "MEDIA"} {
		files := filepath.Join(source, spelling, "files")
		require.NoError(t, os.MkdirAll(files, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(files, "photo.jpg"), []byte(spelling), 0o600))
	}
	lower, err := os.Stat(filepath.Join(source, "media"))
	require.NoError(t, err)
	upper, err := os.Stat(filepath.Join(source, "MEDIA"))
	require.NoError(t, err)
	if os.SameFile(lower, upper) {
		t.Skip("requires a case-sensitive filesystem")
	}
	metadata := "media:\n  media-source:\n    uri: media/files/photo.jpg\n"
	require.NoError(t, os.WriteFile(filepath.Join(source, "archive.glx"), []byte(metadata), 0o600))
	destDir := t.TempDir()
	dest := filepath.Join(destDir, "archive.glx")
	require.NoError(t, os.WriteFile(dest, []byte("persons: {}\n"), 0o600))
	sourceBefore := snapshotTree(t, source)

	result := runGLX(t, destDir, "merge", source, "--into", dest)

	require.Zero(t, result.exitCode, result.stderr)
	assert.Contains(t, result.stderr, "could not inspect source media/files")
	assert.Contains(t, result.stderr, "ambiguous media/files directory spellings")
	assert.Contains(t, result.stderr, "Merged Media URIs may dangle")
	assert.Equal(t, "media/files/photo.jpg", importedMediaEntity(t, dest, "single", "media-source").URI)
	assert.NoDirExists(t, filepath.Join(destDir, "media", "files"))
	assertTreeUnchanged(t, sourceBefore, source)
}

func TestMerge_IdenticalEntitiesAreQuiet(t *testing.T) {
	dest := copyExample(t, "minimal")
	src := copyExample(t, "minimal")
	before := snapshotTree(t, dest)
	preview := runGLX(t, t.TempDir(), "merge", src, "--into", dest, "--preview")
	require.Equal(t, 0, preview.exitCode, preview.stderr)
	assert.Contains(t, preview.stdout, "1 identical entities skipped")
	assert.NotContains(t, preview.stdout, "Conflicts (")
	assertTreeUnchanged(t, before, dest)
	merged := runGLX(t, t.TempDir(), "merge", src, "--into", dest)
	require.Equal(t, 0, merged.exitCode, merged.stderr)
	assert.Contains(t, merged.stdout, "1 identical entities skipped")
	assertArchiveValid(t, dest)
}

// TestMerge_KeepsPeopleWithReusedIDs guards #1668: two archives that both
// number their people from person-1 name different people, and the merge used
// to give one family's child the other's person as a parent.
func TestMerge_KeepsPeopleWithReusedIDs(t *testing.T) {
	root := t.TempDir()
	parentOf := func(id, parent, child string) string {
		return "  " + id + ":\n    type: parent_child\n    participants:\n" +
			"      - person: " + parent + "\n        role: parent\n      - person: " + child + "\n        role: child\n"
	}
	for name, records := range map[string]string{
		"a": "persons:\n  person-1:\n    properties:\n      name: Eve Reed\n",
		"b": "persons:\n  person-1:\n    properties:\n      name: Ada Finch\n" +
			"  person-2:\n    properties:\n      name: Hal Brook\n  person-3:\n    properties:\n      name: Bea Brook\n" +
			"relationships:\n" + parentOf("relationship-1", "person-1", "person-3") + parentOf("relationship-2", "person-2", "person-3"),
	} {
		dir := filepath.Join(root, name)
		res := runGLX(t, root, "init", dir)
		require.Zero(t, res.exitCode, res.stderr)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "family.glx"), []byte(records), 0o600))
	}
	dest, source := filepath.Join(root, "a"), filepath.Join(root, "b")
	same := filepath.Join(root, "same")
	require.NoError(t, os.CopyFS(same, os.DirFS(dest)))
	before, sourceBefore := snapshotTree(t, dest), snapshotTree(t, source)

	preview := runGLX(t, root, "merge", "b", "--into", "a", "--preview")
	require.Zero(t, preview.exitCode, preview.stderr)
	assert.Contains(t, preview.stdout, "Ada Finch")
	assertTreeUnchanged(t, before, dest)

	merged := runGLX(t, root, "merge", "b", "--into", "a")
	require.Zero(t, merged.exitCode, merged.stderr)
	assert.Contains(t, merged.stdout, "New IDs (1")
	assert.Contains(t, merged.stdout, "3 persons")
	assertArchiveValid(t, dest)
	assertTreeUnchanged(t, sourceBefore, source)

	ancestors := runGLX(t, root, "ancestors", "person-3", "-a", "a")
	require.Zero(t, ancestors.exitCode, ancestors.stderr)
	assert.Contains(t, ancestors.stdout, "Ada Finch")
	assert.Contains(t, ancestors.stdout, "Hal Brook")
	assert.NotContains(t, ancestors.stdout, "Eve Reed")
	eve := runGLX(t, root, "descendants", "person-1", "-a", "a")
	require.Zero(t, eve.exitCode, eve.stderr)
	assert.Contains(t, eve.stdout, "Eve Reed")
	assert.NotContains(t, eve.stdout, "Bea Brook")

	// Saying the IDs match keeps the destination's person, as before.
	sameIDs := runGLX(t, root, "merge", "b", "--into", "same", "--same-ids")
	require.Zero(t, sameIDs.exitCode, sameIDs.stderr)
	assert.Contains(t, sameIDs.stdout, "2 persons")
	assert.NotContains(t, sameIDs.stdout, "New IDs")
}

// A media file kept outside the destination archive cannot be compared, which
// must not stop the merge.
func TestMerge_SharedMediaLinkedOutsideDestination(t *testing.T) {
	source, dest := copyExample(t, "minimal"), copyExample(t, "minimal")
	metadata := "media:\n  media-shared:\n    uri: media/files/photo.jpg\n    title: Shared photograph\n"
	for _, root := range []string{source, dest} {
		require.NoError(t, os.WriteFile(filepath.Join(root, "media.glx"), []byte(metadata), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(root, "media/files"), 0o755))
	}
	require.NoError(t, os.WriteFile(filepath.Join(source, "media/files/photo.jpg"), []byte("photo"), 0o600))
	outside := filepath.Join(t.TempDir(), "photo.jpg")
	require.NoError(t, os.WriteFile(outside, []byte("outside"), 0o600))
	if err := os.Symlink(outside, filepath.Join(dest, "media/files/photo.jpg")); err != nil {
		t.Skipf("cannot create symlinks: %v", err)
	}

	result := runGLX(t, dest, "merge", source, "--preview")

	require.Zero(t, result.exitCode, result.stderr)
	assert.Contains(t, result.stdout, "No new entities to merge.")
}

func TestMerge_LinkIsCountedAndKeepsSingleFileValid(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"one", "two"} {
		records := "persons:\n  p-" + name + ": {properties: {name: John Smith}}\n  q-" + name + ": {properties: {name: Ann " + name + "}}\n" +
			"events:\n  e-" + name + ": {type: birth, date: '1850', participants: [{person: p-" + name + ", role: principal}]}\n" +
			"relationships:\n  r-" + name + ": {type: marriage, participants: [{person: p-" + name + "}, {person: q-" + name + "}]}\n"
		require.NoError(t, os.WriteFile(filepath.Join(root, name+".glx"), []byte(records), 0o600))
	}

	merged := runGLX(t, root, "merge", "two.glx", "--into", "one.glx")
	require.Zero(t, merged.exitCode, merged.stderr)
	assert.Contains(t, merged.stdout, "2 relationships", "the marriage and the link")
	validated := runGLX(t, root, "validate", "one.glx")
	assert.Zero(t, validated.exitCode, validated.stdout+validated.stderr)
}

func TestMerge_ReportsReferencesMissingFromSource(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "dest.glx"), []byte("persons:\n  person-9: {properties: {name: Eve Reed}}\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "source.glx"), []byte("persons:\n  person-3: {properties: {name: Bea Brook}}\n"+
		"relationships:\n  relationship-1: {type: parent_child, participants: [{person: person-9, role: parent}, {person: person-3, role: child}]}\n"), 0o600))

	merged := runGLX(t, root, "merge", "source.glx", "--into", "dest.glx")

	require.Zero(t, merged.exitCode, merged.stderr)
	assert.Contains(t, merged.stdout, "Missing from the source (1")
	assert.Contains(t, merged.stdout, "persons: person-9 → person-9-2")
	assert.NotContains(t, merged.stdout, "New IDs")
}

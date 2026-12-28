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
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAtomicWriteFile_NewFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.glx")

	require.NoError(t, atomicWriteFile(path, []byte("content"), 0o644))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "content", string(data))
}

func TestAtomicWriteFile_OverwriteExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.glx")

	// Write initial content
	require.NoError(t, atomicWriteFile(path, []byte("original"), 0o644))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "original", string(data))

	// Overwrite atomically
	require.NoError(t, atomicWriteFile(path, []byte("updated"), 0o644))
	data, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "updated", string(data))
}

func TestAtomicWriteFile_Permissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not support POSIX file permission granularity")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "perms.glx")

	require.NoError(t, atomicWriteFile(path, []byte("data"), 0o644))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o644), info.Mode().Perm())
}

func TestAtomicWriteFile_NoTempFileLeftOnSuccess(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "clean.glx")

	require.NoError(t, atomicWriteFile(path, []byte("data"), 0o644))

	// Only the target file should exist, no .glx-tmp-* leftovers
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
	assert.Equal(t, "clean.glx", entries[0].Name())
}

func TestAtomicWriteFile_InvalidDir(t *testing.T) {
	err := atomicWriteFile("/nonexistent/dir/file.glx", []byte("data"), 0o644)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "creating temp file")
}

// openTestRoot opens dir as an os.Root for placeholder tests and closes it
// when the test ends.
func openTestRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })

	return root
}

func TestResolveSymlinkPlaceholder_ResolvesTargetContent(t *testing.T) {
	dir := t.TempDir()
	targetPath := filepath.Join(dir, "target.glx")
	require.NoError(t, os.WriteFile(targetPath, []byte("resolved"), 0o644))

	got, _ := resolveSymlinkPlaceholder(openTestRoot(t, dir), "link.glx", []byte("./target.glx"))

	assert.Equal(t, []byte("resolved"), got)
}

func TestResolveSymlinkPlaceholder_ResolvesNestedRelativeTarget(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "persons"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "shared"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared", "p.glx"), []byte("shared"), 0o644))

	got, _ := resolveSymlinkPlaceholder(openTestRoot(t, dir), "persons/link.glx", []byte("../shared/p.glx"))

	assert.Equal(t, []byte("shared"), got)
}

func TestResolveSymlinkPlaceholder_RejectsTargetOutsideRoot(t *testing.T) {
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret.glx"), []byte("secret"), 0o644))
	dir := filepath.Join(outside, "archive")
	require.NoError(t, os.MkdirAll(dir, 0o755))

	content := "../secret.glx"
	got, _ := resolveSymlinkPlaceholder(openTestRoot(t, dir), "link.glx", []byte(content))

	assert.Equal(t, []byte(content), got, "placeholder escaping the archive root must not be followed")
}

func TestResolveSymlinkPlaceholder_RejectsLongPlaceholderContent(t *testing.T) {
	dir := t.TempDir()
	longContent := "a/" + strings.Repeat("b", maxSymlinkPlaceholderLength)

	got, _ := resolveSymlinkPlaceholder(openTestRoot(t, dir), "link.glx", []byte(longContent))

	assert.Equal(t, []byte(longContent), got)
}

func TestResolveSymlinkPlaceholder_RejectsInvalidCharacters(t *testing.T) {
	dir := t.TempDir()
	content := "nested/\nfile.glx"

	got, _ := resolveSymlinkPlaceholder(openTestRoot(t, dir), "link.glx", []byte(content))

	assert.Equal(t, []byte(content), got)
}

func TestCollectGLXFilesFromDir_ReadsNestedFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "persons"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "persons", "p1.glx"), []byte("persons: {}"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("not glx"), 0o644))

	files, err := collectGLXFilesFromDir(dir)
	require.NoError(t, err)

	assert.Len(t, files, 1)
	assert.Equal(t, []byte("persons: {}"), files[filepath.Join("persons", "p1.glx")])
}

func TestCollectGLXFilesFromDir_MissingDir(t *testing.T) {
	_, err := collectGLXFilesFromDir(filepath.Join(t.TempDir(), "nope"))
	assert.Error(t, err)
}

func TestCollectGLXFilesFromDir_RejectsSymlinkEscapingArchive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation is privilege-gated on Windows")
	}
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.glx")
	require.NoError(t, os.WriteFile(secret, []byte("persons: {leaked: {}}"), 0o644))

	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "persons"), 0o755))
	require.NoError(t, os.Symlink(secret, filepath.Join(dir, "persons", "p1.glx")))

	files, err := collectGLXFilesFromDir(dir)

	require.Error(t, err, "an archive symlink pointing outside the archive must fail containment")
	assert.Contains(t, err.Error(), "p1.glx")
	for _, data := range files {
		assert.NotContains(t, string(data), "leaked", "target contents must not be read")
	}
}

// TestCollectGLXFilesFromDir_EscapeErrorIsTerminalSafeAfterSanitize covers
// the path a containment failure takes to the user: the error embeds the
// archive-controlled filename verbatim (it must, so the user can find the
// offending link), and Execute sanitizes the message before printing it.
func TestCollectGLXFilesFromDir_EscapeErrorIsTerminalSafeAfterSanitize(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation is privilege-gated on Windows")
	}
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.glx")
	require.NoError(t, os.WriteFile(secret, []byte("persons: {}"), 0o644))

	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "persons"), 0o755))
	require.NoError(t, os.Symlink(secret, filepath.Join(dir, "persons", "bad\x1b[2J.glx")))

	_, err := collectGLXFilesFromDir(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "\x1b[2J", "the raw error carries the filename as-is")

	printed := sanitizeForTerminal(err.Error())
	assert.NotContains(t, printed, "\x1b")
	assert.Contains(t, printed, `bad\x1b[2J.glx`)
}

func TestCollectGLXFilesFromDir_FollowsSymlinkInsideArchive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation is privilege-gated on Windows")
	}
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "persons"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "shared"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared", "p.glx"), []byte("persons: {}"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join("..", "shared", "p.glx"), filepath.Join(dir, "persons", "link.glx")))

	files, err := collectGLXFilesFromDir(dir)
	require.NoError(t, err)

	assert.Equal(t, []byte("persons: {}"), files[filepath.Join("persons", "link.glx")])
	assert.Equal(t, []byte("persons: {}"), files[filepath.Join("shared", "p.glx")])
}

// A placeholder whose target lies under a dot-prefixed directory must be
// reported as excluded so the walk skips the entry, not handed back as raw
// placeholder text that the caller would then parse as a GLX file.
func TestResolveSymlinkPlaceholder_ExcludesDotDirectoryTarget(t *testing.T) {
	dir := t.TempDir()
	writeSkipTestFile(t, filepath.Join(dir, ".worktrees", "copy", "persons", "p.glx"), "persons: {}")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "persons"), 0o755))

	got, excluded := resolveSymlinkPlaceholder(openTestRoot(t, dir), "persons/alias.glx", []byte("../.worktrees/copy/persons/p.glx"))

	assert.True(t, excluded, "target under a dot-prefixed directory must be excluded")
	assert.Nil(t, got)
}

func TestEnsureGLXExtension_CaseInsensitive(t *testing.T) {
	assert.Equal(t, "ARCHIVE.GLX", ensureGLXExtension("ARCHIVE.GLX"))
	assert.Equal(t, "archive.glx", ensureGLXExtension("archive"))
}

// These are sequential checks of the publication contract, independent of
// scheduling: the first publication wins and later attempts leave it intact.
func TestAtomicCreateFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "entity.glx")
	require.NoError(t, atomicCreateFile(path, []byte("first"), 0o600))
	require.ErrorIs(t, atomicCreateFile(path, []byte("second"), filePermissions), os.ErrExist)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "first", string(data))
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "temporary files must be cleaned on success and refusal")
}

func TestAtomicCreateFile_RefusesOccupiedEntries(t *testing.T) {
	for _, kind := range []string{"directory", "symlink", "dangling symlink"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "entity.glx")
			target := filepath.Join(dir, "target")
			if kind == "directory" {
				require.NoError(t, os.Mkdir(path, dirPermissions))
			} else {
				if kind == "symlink" {
					require.NoError(t, os.WriteFile(target, []byte("original"), filePermissions))
				}
				if err := os.Symlink(target, path); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			require.Error(t, atomicCreateFile(path, []byte("replacement"), filePermissions))
			if kind == "directory" {
				assert.DirExists(t, path)
			} else {
				link, err := os.Readlink(path)
				require.NoError(t, err)
				assert.Equal(t, target, link)
				data, err := os.ReadFile(target)
				if kind == "symlink" {
					require.NoError(t, err)
					assert.Equal(t, "original", string(data))
				} else {
					require.ErrorIs(t, err, os.ErrNotExist)
				}
			}
			temps, err := filepath.Glob(filepath.Join(dir, ".glx-tmp-*"))
			require.NoError(t, err)
			assert.Empty(t, temps)
		})
	}
}

// Without hard links the file is still created, and still never replaces one.
func TestAtomicCreateFile_WithoutHardLinks(t *testing.T) {
	noLinks := func(string, string) error { return errors.ErrUnsupported }
	dir := t.TempDir()
	path := filepath.Join(dir, "entity.glx")
	require.NoError(t, atomicCreateFileWithLink(path, []byte("first"), filePermissions, noLinks))
	require.ErrorIs(t, atomicCreateFileWithLink(path, []byte("second"), filePermissions, noLinks), os.ErrExist)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "first", string(data))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "temporary files must be cleaned up")
}

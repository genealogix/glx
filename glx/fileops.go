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
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// File extension constants
const (
	FileExtGLX    = ".glx"
	FileExtGEDZIP = ".gdz"

	// maxSymlinkPlaceholderLength limits candidate Git symlink placeholder
	// content to short path-like strings. Real placeholders are typically
	// small single-line relative paths; larger content is likely regular file data.
	maxSymlinkPlaceholderLength = 200

	// symlinkPlaceholderInvalidChars rejects multiline or structured-looking
	// content when detecting Windows Git symlink placeholders.
	symlinkPlaceholderInvalidChars = "\n\r{["
)

// File permission constants
const (
	dirPermissions  = 0o755
	filePermissions = 0o644
)

// ensureGLXExtension adds the .glx extension if not present, in any letter
// case, so ARCHIVE.GLX is not turned into ARCHIVE.GLX.glx.
func ensureGLXExtension(path string) string {
	if !isGLXFile(path) {
		return path + FileExtGLX
	}

	return path
}

// isGLXFile checks if a file has the .glx extension. The match is
// case-insensitive because user-supplied filenames vary by platform: on a
// case-insensitive filesystem a file the user created as PERSON.GLX is the
// same file the archive refers to as person.glx, and a case-sensitive
// comparison would make it silently invisible to every command.
func isGLXFile(filename string) bool {
	return strings.EqualFold(filepath.Ext(filename), FileExtGLX)
}

// isDotName reports whether a directory or file name starts with ".".
//
// Dot-prefixed entries are not archive content. Directories carry tool state
// that frequently contains whole copies of the archive (git worktrees, the
// .glx cache, editor and sync-client scratch dirs), and loading those copies
// produces duplicate entity IDs for every entity in the archive — see
// genealogix/glx#1212. Dot-prefixed *files* are editor and filesystem
// droppings (._foo.glx AppleDouble sidecars, .#foo.glx Emacs lock symlinks)
// that are not valid GLX and fail the whole archive load when read.
//
// Every enumerator that decides what belongs to an archive uses this
// predicate: walkGLXFiles (and so collectGLXFilesFromDir, which is where
// validatePaths now gets its file count), computeFSFingerprint, and
// validateSingleFileSemantics. Keep them in agreement — when they drift, the
// cache, the loader, and the validator disagree about what the archive is.
func isDotName(name string) bool {
	return strings.HasPrefix(name, ".")
}

// pathHasDotComponent reports whether any component of relPath (a
// slash-separated path relative to the archive root) is dot-prefixed.
//
// walkGLXFiles skips dot directories during traversal, but a relative symlink
// at a visible path can still point *into* one, and following it would read
// back exactly the duplicate entities the skip exists to exclude. This
// predicate is applied to a symlink's resolved target so the skip governs
// reads as well as traversal.
func pathHasDotComponent(relPath string) bool {
	for part := range strings.SplitSeq(filepath.ToSlash(relPath), "/") {
		if part == "" || part == "." {
			continue
		}
		if isDotName(part) {
			return true
		}
	}

	return false
}

// isGEDZIPPath reports whether the given file path has the .gdz extension.
// Match is case-insensitive because user-supplied filenames vary by platform.
func isGEDZIPPath(p string) bool {
	return strings.EqualFold(filepath.Ext(p), FileExtGEDZIP)
}

// fileExists checks if a file exists
func fileExists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

// dirExists checks if a directory exists
func dirExists(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.IsDir()
}

// isDirectoryEmpty checks if a directory is empty
func isDirectoryEmpty(path string) error {
	path = filepath.Clean(path)
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("could not check directory: %w", err)
	}
	defer func() { _ = f.Close() }()

	// Read up to 6 entries: display at most 5, use the 6th to detect truncation.
	// Readdirnames may return a non-empty slice AND io.EOF when the directory
	// has fewer than n entries, so we must check len(names) before treating
	// io.EOF as "empty directory".
	const displayLimit = 5
	names, err := f.Readdirnames(displayLimit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("error reading directory: %w", err)
	}

	if len(names) == 0 {
		return nil
	}

	// Show what files were found to help diagnose unexpected blockers
	// (e.g., .DS_Store, OneDrive sync files, hidden files)
	truncated := len(names) > displayLimit
	display := names
	if truncated {
		display = names[:displayLimit]
	}
	listing := strings.Join(display, ", ")
	if truncated {
		listing += ", ..."
	}

	return fmt.Errorf("%w (found: %s)", ErrNonEmptyDirectory, listing)
}

// collectGLXFilesFromDir recursively collects all GLX files from a directory
// into a map with relative paths as keys and file contents as values.
// Only files with the .glx extension are included. Reads are contained to
// rootDir (see walkGLXFiles): a symlink inside the archive that points outside
// it fails the load rather than pulling the target's contents in.
func collectGLXFilesFromDir(rootDir string) (map[string][]byte, error) {
	files := make(map[string][]byte)

	err := walkGLXFiles(rootDir, func(relPath string, data []byte, readErr error) error {
		if readErr != nil {
			return fmt.Errorf("failed to read %s: %w", filepath.Join(rootDir, relPath), readErr)
		}
		files[relPath] = data

		return nil
	})

	return files, err
}

// resolveSymlinkPlaceholder detects Git symlink placeholders on Windows.
// Git stores symlinks as small text files containing the target path when
// core.symlinks is false (the default on Windows). This function detects
// such files and reads the actual target content. relPath is the
// placeholder's slash-separated path relative to root; the target is read
// through the same root, so a placeholder whose target escapes the archive
// directory is left unresolved instead of being followed.
//
// The second result is true when the placeholder points into a dot-prefixed
// directory. That is the Windows equivalent of the symlink case walkGLXFiles
// rejects: the walk has already declared that subtree not to be archive
// content, so the caller must skip the entry entirely rather than parse the
// placeholder text (or the target) as a GLX file.
func resolveSymlinkPlaceholder(root *os.Root, relPath string, data []byte) ([]byte, bool) {
	target, ok := placeholderTarget(relPath, data)
	if !ok {
		return data, false
	}
	if pathHasDotComponent(target) {
		return nil, true
	}
	targetData, err := root.ReadFile(target)
	if err != nil {
		return data, false // Not a valid symlink placeholder; return original content
	}

	return targetData, false
}

// placeholderTarget reports whether data looks like a Git symlink placeholder
// (a short, single-line relative path) and, if so, returns the slash-separated
// archive-relative path it points at, resolved against the placeholder's own
// directory. Absolute targets and targets that climb out of the archive root
// are not placeholders the archive can act on and return false; a leading ".."
// would otherwise read as a dot-directory component.
func placeholderTarget(relPath string, data []byte) (string, bool) {
	content := strings.TrimSpace(string(data))
	if len(content) > maxSymlinkPlaceholderLength || strings.ContainsAny(content, symlinkPlaceholderInvalidChars) {
		return "", false
	}
	if !strings.Contains(content, "/") && !strings.Contains(content, "\\") {
		return "", false
	}
	if filepath.IsAbs(filepath.FromSlash(content)) || filepath.VolumeName(filepath.FromSlash(content)) != "" {
		return "", false
	}
	target := path.Join(path.Dir(filepath.ToSlash(relPath)), filepath.ToSlash(content))
	if target == ".." || strings.HasPrefix(target, "../") {
		return "", false
	}

	return target, true
}

// writeFilesToDir writes a map of files (relative path -> content) to a directory
func writeFilesToDir(rootDir string, files map[string][]byte) error {
	// Create root directory
	if err := os.MkdirAll(rootDir, dirPermissions); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	// Write all files
	for relPath, content := range files {
		absPath := filepath.Join(rootDir, relPath)

		// Create parent directory
		parentDir := filepath.Dir(absPath)
		if err := os.MkdirAll(parentDir, dirPermissions); err != nil {
			return fmt.Errorf("failed to create directory %s: %w", parentDir, err)
		}

		// Write file
		if err := os.WriteFile(absPath, content, filePermissions); err != nil {
			return fmt.Errorf("failed to write file %s: %w", absPath, err)
		}
	}

	return nil
}

// atomicCreateFile publishes a complete new file without replacing any existing
// directory entry. A hard link from a staged file provides both guarantees. On
// a filesystem without hard links an exclusive create still never replaces an
// entry, but a crash during the copy can leave a partial file. As with
// os.WriteFile, perm is subject to the umask.
func atomicCreateFile(path string, data []byte, perm os.FileMode) error {
	return atomicCreateFileWithLink(path, data, perm, os.Link)
}

func atomicCreateFileWithLink(path string, data []byte, perm os.FileMode, link func(oldname, newname string) error) error {
	tmpPath := filepath.Join(filepath.Dir(path), ".glx-tmp-"+rand.Text())
	defer trackTemp(tmpPath)()
	if err := writeExclusive(tmpPath, data, perm); err != nil {
		return fmt.Errorf("staging new file: %w", err)
	}
	defer func() { _ = os.Remove(tmpPath) }()

	err := link(tmpPath, path)
	if err != nil && !errors.Is(err, os.ErrExist) {
		err = writeExclusive(path, data, perm)
	}
	if err != nil {
		return fmt.Errorf("publishing new file: %w", err)
	}

	return nil
}

// writeExclusive creates path, which must not exist, with data. A file it
// created but could not finish writing is removed.
func writeExclusive(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(filepath.Clean(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
	}

	return err
}

// atomicWriteFile writes data to a file atomically using a temp file + rename.
// The target file either has the old content or the new content, never a partial
// write. The temp file is created in the same directory to ensure same-filesystem
// rename.
func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	return atomicWriteStream(path, perm, func(w io.Writer) error {
		_, err := w.Write(data)

		return err
	})
}

// atomicWriteStream atomically writes to path by streaming through write into a
// temp file (created in the same directory for a same-filesystem rename), then
// renaming it into place. The writer passed to write is buffered, so callers
// that emit a large payload incrementally (e.g. a gob encoder) never have to
// hold the whole serialized form in memory. The target file ends up with either
// the old content or the new content, never a partial write.
func atomicWriteStream(path string, perm os.FileMode, write func(w io.Writer) error) error {
	return atomicWriteStreamChecked(path, perm, write, nil)
}

// atomicWriteStreamChecked can reject a stale plan after staging is complete.
// The check does not provide exclusion against concurrent external writers.
func atomicWriteStreamChecked(path string, perm os.FileMode, write func(w io.Writer) error, beforeReplace func() error) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".glx-tmp-*")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer trackTemp(tmpPath)()

	// Clean up temp file on any failure
	success := false
	defer func() {
		if !success {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	bw := bufio.NewWriter(tmp)
	if err := write(bw); err != nil {
		return fmt.Errorf("writing temp file: %w", err)
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("flushing temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("syncing temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing temp file: %w", err)
	}
	if err := os.Chmod(tmpPath, perm); err != nil {
		return fmt.Errorf("setting file permissions: %w", err)
	}
	if beforeReplace != nil {
		if err := beforeReplace(); err != nil {
			return err
		}
	}
	if err := robustRename(tmpPath, path); err != nil {
		return fmt.Errorf("replacing target file: %w", err)
	}

	success = true

	return nil
}

// createDirectoryStructure creates a list of directories
func createDirectoryStructure(dirs []string) error {
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, dirPermissions); err != nil {
			return fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	return nil
}

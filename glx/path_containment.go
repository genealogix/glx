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
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// ErrPathEscapesDir is returned when a path that must stay inside a base
// directory resolves outside it, either lexically (absolute or "../"
// traversal) or through a symbolic link.
var ErrPathEscapesDir = errors.New("path escapes base directory")

// goosWindows is the runtime.GOOS value for Windows, where Git checkouts
// without core.symlinks store symlinks as placeholder text files.
const goosWindows = "windows"

// relWithin returns child's path relative to parent when child is lexically
// contained in parent (after cleaning and making both absolute). The parent
// directory itself is not considered contained. This is a lexical check only:
// it does not resolve symbolic links, so callers that read the file must go
// through openWithin / readFileWithin, which enforce containment at open time.
func relWithin(child, parent string) (string, bool) {
	absChild, err := filepath.Abs(filepath.Clean(child))
	if err != nil {
		return "", false
	}
	absParent, err := filepath.Abs(filepath.Clean(parent))
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(absParent, absChild)
	if err != nil {
		return "", false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}

	return rel, true
}

// isPathWithin checks whether child is contained within the parent directory.
// Uses filepath.Rel to handle edge cases like parent being "." or "/".
func isPathWithin(child, parent string) bool {
	_, ok := relWithin(child, parent)

	return ok
}

// openWithin opens path for reading, refusing any path that does not stay
// inside baseDir. Containment is enforced both lexically (via relWithin) and
// at the filesystem level: the file is opened through an os.Root scoped to
// baseDir, so a symbolic link inside baseDir whose target lies outside it is
// rejected rather than followed. Relative symlinks that stay inside baseDir
// are followed. Absolute symlinks are always refused, even when their target
// resolves inside baseDir: os.Root rejects any absolute link target, and
// resolving the target ourselves to re-check containment would reopen the
// TOCTOU window this helper closes. Such links must be rewritten as relative.
// baseDir itself may be a symlink to a directory; only escapes from the
// resolved base are rejected. Lexical escapes return ErrPathEscapesDir.
func openWithin(baseDir, path string) (*os.File, error) {
	rel, ok := relWithin(path, baseDir)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrPathEscapesDir, path)
	}
	root, err := os.OpenRoot(baseDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	return root.Open(rel)
}

// readFileWithin reads the file at path with the same containment guarantees
// as openWithin.
func readFileWithin(baseDir, path string) ([]byte, error) {
	rel, ok := relWithin(path, baseDir)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrPathEscapesDir, path)
	}
	root, err := os.OpenRoot(baseDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	return root.ReadFile(rel)
}

// walkGLXFiles calls visit for every .glx file under rootDir with the file's
// path relative to rootDir (OS separators) and its contents. Reads go through
// an os.Root scoped to rootDir, so a symlink in the tree whose target lies
// outside rootDir yields a read error instead of the target's contents, and a
// path swapped for a symlink between the directory listing and the read
// (CWE-367) cannot redirect the read outside the root either. As with
// openWithin, an absolute symlink is refused even when it resolves inside
// rootDir; only relative in-root links are followed. A read failure
// is passed to visit as err (with nil data); visit decides whether it aborts
// the walk. On Windows, Git symlink placeholders are resolved within the same
// root before visit is called.
//
// Dot-prefixed directories and files are not archive content and are skipped
// (see isDotName). The skip governs reads as well as traversal: a symlink at a
// visible path whose target resolves inside a dot directory is skipped too,
// because following it would read back the very entities the skip excludes.
func walkGLXFiles(rootDir string, visit func(relPath string, data []byte, err error) error) error {
	return walkGLXFilesUnder(rootDir, ".", visit)
}

// walkGLXFilesUnder is walkGLXFiles restricted to the subtree at start (slash
// separated, relative to rootDir; "." is the whole archive). Containment and
// the dot-target check stay relative to rootDir, so a subset walk such as
// `glx validate persons/ events/` applies exactly the membership rules the
// whole-archive walk does: a link from persons/ into ../.drafts/ is skipped
// rather than reported as an escape, and a start that is itself a link out of
// the archive is refused. Paths passed to visit are relative to rootDir.
func walkGLXFilesUnder(rootDir, start string, visit func(relPath string, data []byte, err error) error) error {
	return walkGLXFilesUnderReading(rootDir, start, (*os.Root).ReadFile, visit)
}

// A custom reader lets long-running watchers reject special files without
// duplicating the archive membership, symlink containment and exclusion rules.
func walkGLXFilesUnderReading(rootDir, start string, readFile func(*os.Root, string) ([]byte, error), visit func(string, []byte, error) error) error {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	return walkGLXFilesUnderRootReading(root, rootDir, start, readFile, visit)
}

// An already-open root keeps a writer's final snapshot anchored to the archive
// it staged, even if an ancestor directory is renamed during the operation.
func walkGLXFilesUnderRoot(root *os.Root, rootDir, start string, visit func(relPath string, data []byte, err error) error) error {
	return walkGLXFilesUnderRootReading(root, rootDir, start, (*os.Root).ReadFile, visit)
}

func walkGLXFilesUnderRootReading(root *os.Root, rootDir, start string, readFile func(*os.Root, string) ([]byte, error), visit func(string, []byte, error) error) error {
	// Resolved root for symlink-target containment checks. If the root itself
	// cannot be resolved, fall back to the literal path: os.Root still
	// enforces containment at read time, so the only thing lost is the
	// dot-directory check on symlink targets.
	resolvedRoot, err := filepath.EvalSymlinks(rootDir)
	if err != nil {
		resolvedRoot = rootDir
	}

	// The walk lists the archive's files first and reads them afterwards, in
	// parallel. A large archive is tens of thousands of small files, and read
	// one at a time the per-file open cost dominates every command that loads
	// it (on Windows about a second for 15,000 files, against a quarter of a
	// second to parse them). visit still sees every file in walk order, and a
	// walk error is still returned after the files listed before it were
	// visited, so callers observe exactly what the sequential walk gave them.
	var paths []string
	walkErr := fs.WalkDir(root.FS(), start, func(entryPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if entryPath != start && isDotName(d.Name()) {
				return fs.SkipDir
			}

			return nil
		}
		if isDotName(d.Name()) || !isGLXFile(d.Name()) {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 && symlinkTargetIsExcluded(resolvedRoot, entryPath) {
			return nil
		}
		paths = append(paths, entryPath)

		return nil
	})

	results := readWalkedFiles(root, paths, readFile)
	for i, entryPath := range paths {
		if results[i].excluded {
			continue
		}
		if err := visit(filepath.FromSlash(entryPath), results[i].data, results[i].err); err != nil {
			return err
		}
	}

	return walkErr
}

// walkedFile is one file's read result in walkGLXFilesUnderRootReading.
type walkedFile struct {
	data     []byte
	err      error
	excluded bool
}

// maxWalkReaders caps the goroutines reading archive files at once: enough to
// hide the per-file open latency, few enough not to exhaust file handles.
const maxWalkReaders = 16

// readWalkedFiles reads paths through root with a bounded pool of goroutines
// (os.Root is safe for concurrent use) and returns the results in the order of
// paths. On Windows, Git symlink placeholders are resolved as each file is
// read: Git stores a symlink as a text file holding the target path, so the
// target is read instead, and a placeholder pointing into a dot-prefixed
// directory is marked excluded, matching the real-symlink case.
func readWalkedFiles(root *os.Root, paths []string, readFile func(*os.Root, string) ([]byte, error)) []walkedFile {
	results := make([]walkedFile, len(paths))
	dirs := newDirRoots(root)
	defer dirs.close()
	read := func(i int) {
		data, err := dirs.read(readFile, paths[i])
		if err == nil && runtime.GOOS == goosWindows {
			var excluded bool
			data, excluded = resolveSymlinkPlaceholder(root, paths[i], data)
			if excluded {
				results[i] = walkedFile{excluded: true}

				return
			}
		}
		results[i] = walkedFile{data: data, err: err}
	}

	workers := min(maxWalkReaders, runtime.GOMAXPROCS(0)*2, len(paths))
	if workers <= 1 {
		for i := range paths {
			read(i)
		}

		return results
	}

	next := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := range next {
				read(i)
			}
		})
	}
	for i := range paths {
		next <- i
	}
	close(next)
	wg.Wait()

	return results
}

// dirRoots opens each directory of the walk as its own os.Root once, so a
// read opens only the file instead of every directory on its path again.
// Containment is unchanged: a sub-root is opened through root, and a read that
// fails through a sub-root (or a directory that cannot be opened as one) is
// made again through root, so errors and symlink handling are exactly those of
// reading through root.
//
// At most maxDirRoots directories are held open. Files in the directories
// after that are read through root, which costs the extra opens but keeps an
// archive with more directories than the process may have open files loadable.
type dirRoots struct {
	root *os.Root
	mu   sync.Mutex
	subs map[string]*os.Root
}

// maxDirRoots caps the directories held open at once. The standard layout uses
// about a dozen, and the lowest common open-file limit is 256 (macOS shells).
const maxDirRoots = 64

func newDirRoots(root *os.Root) *dirRoots {
	return &dirRoots{root: root, subs: map[string]*os.Root{}}
}

func (d *dirRoots) read(readFile func(*os.Root, string) ([]byte, error), rel string) ([]byte, error) {
	dir, base := path.Split(rel)
	if dir != "" {
		if sub := d.sub(strings.TrimSuffix(dir, "/")); sub != nil {
			if data, err := readFile(sub, base); err == nil {
				return data, nil
			}
		}
	}

	return readFile(d.root, rel)
}

func (d *dirRoots) sub(dir string) *os.Root {
	d.mu.Lock()
	defer d.mu.Unlock()
	sub, ok := d.subs[dir]
	if !ok && len(d.subs) < maxDirRoots {
		sub, _ = d.root.OpenRoot(dir)
		d.subs[dir] = sub
	}

	return sub
}

func (d *dirRoots) close() {
	for _, sub := range d.subs {
		if sub != nil {
			_ = sub.Close()
		}
	}
}

// symlinkTargetIsExcluded reports whether the symlink at entryRel (slash
// separated, relative to resolvedRoot) resolves to a path inside the archive
// that lives under a dot-prefixed directory.
//
// EvalSymlinks follows the whole chain, so a link pointing at another link
// pointing into .git is caught too. Two cases deliberately return false: an
// unresolvable link (let the subsequent read report the real error) and a
// target outside the root (os.Root refuses that read already, and reporting it
// as an error rather than silently skipping it is the established behavior).
func symlinkTargetIsExcluded(resolvedRoot, entryRel string) bool {
	resolved, err := filepath.EvalSymlinks(filepath.Join(resolvedRoot, filepath.FromSlash(entryRel)))
	if err != nil {
		return false
	}
	rel, ok := relWithin(resolved, resolvedRoot)
	if !ok {
		return false
	}

	return pathHasDotComponent(rel)
}

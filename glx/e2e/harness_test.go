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

// Package e2e exercises the glx CLI as users run it: the real binary, real
// arguments, a real working directory, real exit codes. Runner-level unit
// tests in package main call the function one layer below cobra and cannot
// see flag parsing, argument validation, default flag values, or anything
// that depends on the process's cwd — which is exactly where bugs like
// "rename leaves the shell in a deleted directory" (#1192) live.
//
// TestMain builds the CLI once into a temp dir; each test then runs it via
// runGLX with an explicit working directory and inspects the result.
package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// glxBinary is the path of the CLI built by TestMain. Tests reach it through
// cliBinary, never directly, so the build inputs are recorded first.
var glxBinary string

// buildInputs lists every file the CLI binary is built from inside this
// module: Go sources and embedded files of each main-module package the CLI
// imports, plus go.mod and go.sum. Third-party dependencies are left out:
// go.sum fixes their sources, so a change to one is a go.sum change. TestMain
// fills it in before building.
var buildInputs []string

// embedRoots lists the directories the //go:embed patterns of those packages
// name. Every directory under each is listed on first use, so a file added in
// a new subdirectory of an embedded tree forces a rerun too.
var embedRoots []string

var recordBuildInputsOnce sync.Once

// errNoBuildInputs means go list named no file for the CLI to depend on.
var errNoBuildInputs = errors.New("listing CLI build inputs: go list returned no files")

// cliBinary returns the path of the CLI built by TestMain, after reading every
// build input once. The e2e package does not import the CLI, so without the
// reads the Go test cache would not know the binary depends on those files
// and would replay a cached pass after a CLI change (#1309). The test cache
// only records files a test reads once the suite is running, which is why
// this happens here, on first use, and not in TestMain.
//
// Reading the files covers an edit; it does not cover an addition, which
// changes no file already listed. So each directory holding a build input is
// listed as well: the test cache hashes a directory's entry names when a test
// opens it, so a new Go file in a package, or a new file beside an embedded
// one, changes a recorded input and forces a rerun. Every directory under an
// embedded tree is listed, not only those already holding an input, so a new
// subdirectory there is caught as well.
func cliBinary() string {
	recordBuildInputsOnce.Do(func() {
		dirs := map[string]bool{}
		for _, p := range buildInputs {
			_, _ = os.ReadFile(p) //nolint:gosec // paths come from go list over this module
			dirs[filepath.Dir(p)] = true
		}
		for _, root := range embedRoots {
			_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if err == nil && d.IsDir() {
					dirs[p] = true
				}

				return nil
			})
		}
		for _, d := range slices.Sorted(maps.Keys(dirs)) {
			_, _ = os.ReadDir(d)
		}
	})

	return glxBinary
}

// listBuildInputs asks go list for the module-local files the CLI package
// ".." is built from, and the roots of its embedded directory trees.
func listBuildInputs() (inputs, roots []string, err error) {
	// For each main-module package: one "<dir>\t<file>" line per Go, cgo and
	// embedded file, one "<dir>\t<pattern>\tembed" line per //go:embed
	// pattern, and the module's go.mod alone on its line.
	const format = `{{with .Module}}{{if .Main}}{{$d := $.Dir}}` +
		`{{range $.GoFiles}}{{$d}}{{"\t"}}{{.}}{{"\n"}}{{end}}` +
		`{{range $.CgoFiles}}{{$d}}{{"\t"}}{{.}}{{"\n"}}{{end}}` +
		`{{range $.EmbedFiles}}{{$d}}{{"\t"}}{{.}}{{"\n"}}{{end}}` +
		`{{range $.EmbedPatterns}}{{$d}}{{"\t"}}{{.}}{{"\tembed\n"}}{{end}}` +
		`{{.GoMod}}{{"\n"}}{{end}}{{end}}`
	out, err := exec.CommandContext(context.Background(), "go", "list", "-deps", "-f", format, "..").Output()
	if err != nil {
		return nil, nil, fmt.Errorf("listing CLI build inputs: %w", err)
	}

	seen := map[string]bool{}
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			inputs = append(inputs, p)
		}
	}
	for line := range strings.Lines(string(out)) {
		line = strings.TrimRight(line, "\r\n")
		if entry, isEmbed := strings.CutSuffix(line, "\tembed"); isEmbed {
			dir, pattern, _ := strings.Cut(entry, "\t")
			pattern = strings.TrimPrefix(pattern, "all:")
			matches, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(pattern)))
			for _, m := range matches {
				if info, statErr := os.Stat(m); statErr == nil && info.IsDir() && !seen[m] {
					seen[m] = true
					roots = append(roots, m)
				}
			}

			continue
		}
		dir, name, found := strings.Cut(line, "\t")
		if !found {
			// The main module's go.mod; go.sum sits beside it.
			add(dir)
			add(filepath.Join(filepath.Dir(dir), "go.sum"))

			continue
		}
		add(filepath.Join(dir, name))
	}
	if len(inputs) == 0 {
		return nil, nil, errNoBuildInputs
	}

	return inputs, roots, nil
}

func TestMain(m *testing.M) {
	code, err := buildAndRun(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code)
}

// buildAndRun compiles the glx CLI from the parent package into a temp dir,
// runs the test suite against it, and cleans up. Kept separate from TestMain
// so deferred cleanup runs before os.Exit.
func buildAndRun(m *testing.M) (int, error) {
	dir, err := os.MkdirTemp("", "glx-e2e-")
	if err != nil {
		return 0, fmt.Errorf("creating temp dir for binary: %w", err)
	}
	defer os.RemoveAll(dir)

	bin := filepath.Join(dir, "glx")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}

	// The test's cwd is this package's directory (glx/e2e), so ".." is the
	// CLI's package main.
	if buildInputs, embedRoots, err = listBuildInputs(); err != nil {
		return 0, err
	}
	build := exec.CommandContext(context.Background(), "go", "build", "-o", bin, "..")
	build.Stdout = os.Stderr
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		return 0, fmt.Errorf("building glx for e2e tests: %w", err)
	}
	glxBinary = bin

	return m.Run(), nil
}

// result is the observable outcome of one CLI invocation.
type result struct {
	stdout   string
	stderr   string
	exitCode int
}

// runGLX runs the built CLI with the given working directory and arguments.
// It never fails the test on a non-zero exit — callers assert on exitCode —
// but does fail if the process could not be started at all.
func runGLX(t *testing.T, workDir string, args ...string) result {
	t.Helper()

	return runGLXWithEnv(t, nil, workDir, args...)
}

// runGLXWithEnv is runGLX with extra environment assignments ("KEY=value")
// applied on top of the inherited environment, e.g. GLX_CACHE=auto or TZ.
func runGLXWithEnv(t *testing.T, extraEnv []string, workDir string, args ...string) result {
	t.Helper()

	return runGLXWithIO(t, extraEnv, nil, workDir, args...)
}

// runGLXWithStdin supplies YAML to commands that validate a piped entity.
func runGLXWithStdin(t *testing.T, workDir, input string, args ...string) result {
	t.Helper()

	return runGLXWithIO(t, nil, strings.NewReader(input), workDir, args...)
}

func runGLXWithIO(t *testing.T, extraEnv []string, in io.Reader, workDir string, args ...string) result {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), cliBinary(), args...) //nolint:gosec // args come from the test, not user input
	cmd.Dir = workDir
	cmd.Stdin = in
	// Pin the cache mode. Without this the subprocess inherits whatever
	// GLX_CACHE the developer or CI runner happens to export, so the same test
	// exercises the cached loader on one machine and the uncached one on
	// another. Tests that want the cache set it explicitly via extraEnv.
	//
	// Each extraEnv key is removed from the inherited environment first:
	// os/exec keeps the first of duplicate assignments, so an inherited TZ=UTC
	// would otherwise silently win over a test's TZ=Pacific/Kiritimati.
	env := envWithout(os.Environ(), "GLX_CACHE")
	for _, kv := range extraEnv {
		name, _, _ := strings.Cut(kv, "=")
		env = envWithout(env, name)
	}
	env = append(env, extraEnv...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := result{stdout: stdout.String(), stderr: stderr.String()}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		res.exitCode = 0
	case errors.As(err, &exitErr):
		res.exitCode = exitErr.ExitCode()
	default:
		t.Fatalf("running %s %s: %v", glxBinary, strings.Join(args, " "), err)
	}

	t.Logf("$ glx %s (cwd %s) -> exit %d\n--- stdout ---\n%s--- stderr ---\n%s",
		strings.Join(args, " "), workDir, res.exitCode, res.stdout, res.stderr)

	return res
}

// envWithout returns env with every assignment to the named variable removed.
// Windows environment names are case-insensitive, so the match is too there.
func envWithout(env []string, name string) []string {
	prefix := name + "="
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) || (runtime.GOOS == "windows" && len(kv) >= len(prefix) && strings.EqualFold(kv[:len(prefix)], prefix)) {
			continue
		}
		out = append(out, kv)
	}

	return out
}

// examplesDir is the repository's docs/examples directory, resolved from
// this package's location so the tests work from any cwd `go test` picks.
func examplesDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	require.NoError(t, err)

	return filepath.Join(wd, "..", "..", "docs", "examples")
}

// copyExample copies docs/examples/<name> into a fresh temp dir and returns
// the copy's path. Symlinks are dereferenced: the examples link their
// vocabularies into specification/, and a raw copy would carry dangling
// relative links.
func copyExample(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join(examplesDir(t), name)
	dst := filepath.Join(t.TempDir(), name)
	copyTreeFollowingSymlinks(t, src, dst)

	return dst
}

// copyTreeFollowingSymlinks copies a directory tree, reading through any
// symlinked files so the destination holds real content.
func copyTreeFollowingSymlinks(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := os.Stat(path) // follows symlinks
		if err != nil {
			return err
		}
		if info.IsDir() {
			// A symlink to a directory: WalkDir does not follow it, so walk
			// the resolved target instead. Recursing on the link path itself
			// would hit this branch again forever.
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			copyTreeFollowingSymlinks(t, resolved, target)

			return nil
		}
		data, err := os.ReadFile(path) //nolint:gosec // test fixture path
		if err != nil {
			return err
		}

		return os.WriteFile(target, data, 0o644) //nolint:gosec // test fixture, world-readable is fine
	})
	require.NoError(t, err)
}

// snapshotTree returns every regular file under root (relative slash paths)
// mapped to its content, so a test can assert exactly which files a command
// changed, created, or removed.
func snapshotTree(t *testing.T, root string) map[string][]byte {
	t.Helper()
	files := make(map[string][]byte)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // test fixture path
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = data

		return nil
	})
	require.NoError(t, err)

	return files
}

// treePaths returns the sorted relative paths of every regular file under root.
func treePaths(t *testing.T, root string) []string {
	t.Helper()

	return slices.Sorted(maps.Keys(snapshotTree(t, root)))
}

// treeDiff classifies the differences between two snapshots.
type treeDiff struct {
	changed []string
	created []string
	removed []string
}

// diffTrees compares two snapshots and returns the sorted sets of paths that
// changed content, appeared, or disappeared.
func diffTrees(before, after map[string][]byte) treeDiff {
	var d treeDiff
	for path, data := range before {
		newData, ok := after[path]
		switch {
		case !ok:
			d.removed = append(d.removed, path)
		case !bytes.Equal(data, newData):
			d.changed = append(d.changed, path)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			d.created = append(d.created, path)
		}
	}
	sort.Strings(d.changed)
	sort.Strings(d.created)
	sort.Strings(d.removed)

	return d
}

// assertTreeUnchanged asserts that no file under root was changed, created,
// or removed since before was taken.
func assertTreeUnchanged(t *testing.T, before map[string][]byte, root string) {
	t.Helper()
	diff := diffTrees(before, snapshotTree(t, root))
	assert.Empty(t, diff.changed, "files changed")
	assert.Empty(t, diff.created, "files created")
	assert.Empty(t, diff.removed, "files removed")
}

// statDir returns path's FileInfo for a later assertSameDirectory.
func statDir(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.True(t, info.IsDir(), "%s is not a directory", path)

	return info
}

// assertSameDirectory asserts that path is still the directory captured in
// before. A command that swaps the archive directory for a new one leaves a
// shell sitting in it on a deleted inode (#1192); the path still resolves, so
// only an identity check catches it.
func assertSameDirectory(t *testing.T, before os.FileInfo, path string) {
	t.Helper()
	after, err := os.Stat(path)
	require.NoError(t, err)
	assert.True(t, os.SameFile(before, after), "%s was replaced by a new directory (#1192)", path)
}

// assertArchiveValid runs `glx validate` on archive and asserts it passes.
func assertArchiveValid(t *testing.T, archive string) {
	t.Helper()
	res := runGLX(t, archive, "validate", ".")
	assert.Equal(t, 0, res.exitCode, "archive no longer validates:\n%s%s", res.stdout, res.stderr)
}

// assertExitWithStderr asserts res failed and its stderr mentions want.
func assertExitWithStderr(t *testing.T, res result, want string) {
	t.Helper()
	assert.NotEqual(t, 0, res.exitCode, "expected a non-zero exit")
	assert.Contains(t, res.stderr, want)
}

func TestCopyTreeFollowingSymlinks_DirectorySymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs elevated privileges on Windows")
	}
	// src/linked -> elsewhere/, containing a file. The copy must contain the
	// file under linked/ as a real directory, and must terminate.
	src := t.TempDir()
	elsewhere := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(elsewhere, "inner.glx"), []byte("x\n"), 0o644))
	require.NoError(t, os.Symlink(elsewhere, filepath.Join(src, "linked")))
	require.NoError(t, os.WriteFile(filepath.Join(src, "top.glx"), []byte("y\n"), 0o644))
	dst := filepath.Join(t.TempDir(), "copy")

	copyTreeFollowingSymlinks(t, src, dst)

	info, err := os.Lstat(filepath.Join(dst, "linked"))
	require.NoError(t, err)
	assert.True(t, info.IsDir())
	assert.Zero(t, info.Mode()&os.ModeSymlink, "copied directory must not be a symlink")
	data, err := os.ReadFile(filepath.Join(dst, "linked", "inner.glx"))
	require.NoError(t, err)
	assert.Equal(t, "x\n", string(data))
	assert.FileExists(t, filepath.Join(dst, "top.glx"))
}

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
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// gitIndexLock is the file the `git` binary creates while it changes the
// index. Holding it keeps a concurrent `git add` or `git commit` out. As git
// does, the new index is written to it and then renamed over gitIndex.
const (
	gitIndex     = "index"
	gitIndexLock = "index.lock"
)

// gitUnfinishedMarkers are the files and directories git keeps in .git while
// an operation waits for the user. A commit made meanwhile would become part
// of that operation, so none is made.
var gitUnfinishedMarkers = []string{
	"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply",
}

// editHistory records each change the browser editor makes as one Git commit
// (`glx serve --edit --commit`, issue #93 Phase 2). A commit holds exactly the
// one file the edit wrote: other changes in the work tree, staged or not, stay
// as the user left them. That is `git commit --only <file>`, which go-git does
// not offer (its Commit takes the whole index), so the tree is built here.
// Nothing is ever pushed.
type editHistory struct {
	repo *git.Repository
	// storage is repo's storage; its Filesystem is the .git directory.
	storage *filesystem.Storage
	// worktree is the work tree's root; prefix is the archive's slash-separated
	// path below it with a trailing slash, "" when the archive is the root.
	worktree string
	prefix   string

	author    object.Signature
	committer object.Signature
	// excludesFile is the user's own gitignore file (core.excludesFile).
	excludesFile string
}

// openEditHistory prepares history for the archive at archivePath, refusing at
// startup whatever would make every later commit fail or surprise the user.
func openEditHistory(archivePath string) (*editHistory, error) {
	repo, err := git.PlainOpenWithOptions(archivePath, &git.PlainOpenOptions{
		DetectDotGit:          true,
		EnableDotGitCommonDir: true, // linked worktrees keep objects and refs elsewhere
	})
	if errors.Is(err, git.ErrRepositoryNotExists) {
		return nil, ErrServeCommitNoRepo
	}
	if err != nil {
		return nil, fmt.Errorf("opening the Git repository: %w", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		return nil, fmt.Errorf("opening the Git work tree: %w", err)
	}
	storage, ok := repo.Storer.(*filesystem.Storage)
	if !ok {
		return nil, ErrServeCommitNoRepo
	}

	h := &editHistory{repo: repo, storage: storage}
	if h.worktree, err = resolvedPath(wt.Filesystem.Root()); err != nil {
		return nil, err
	}
	archive, err := resolvedPath(archivePath)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(h.worktree, archive)
	if err != nil {
		return nil, fmt.Errorf("locating the archive in its Git repository: %w", err)
	}
	if rel != "." {
		h.prefix = filepath.ToSlash(rel) + "/"
	}

	if _, err := h.head(); err != nil {
		return nil, err
	}
	if err := h.loadSettings(); err != nil {
		return nil, err
	}

	return h, nil
}

// resolvedPath is path made absolute with symlinks resolved, so the archive
// and the work tree root compare as the same location.
func resolvedPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", path, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", path, err)
	}

	return resolved, nil
}

// head returns the checked-out branch. An unborn branch is refused because its
// first commit would hold one file and leave the rest of the archive out; a
// detached HEAD because commits made there are on no branch and easily lost.
func (h *editHistory) head() (*plumbing.Reference, error) {
	head, err := h.repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, ErrServeCommitNoCommits
	}
	if err != nil {
		return nil, fmt.Errorf("reading Git HEAD: %w", err)
	}
	if !head.Name().IsBranch() {
		return nil, ErrServeCommitDetached
	}

	return head, nil
}

// loadSettings reads who commits are recorded as and the user's gitignore file
// from the repository's, the user's and the system's gitconfig, and requires
// an identity. It refuses commit.gpgSign: the commits
// made here are unsigned, which is not what that setting asks for.
func (h *editHistory) loadSettings() error {
	local, err := h.repo.Config()
	if err != nil {
		return fmt.Errorf("reading the Git configuration: %w", err)
	}
	scopes := []*config.Config{local}
	for _, scope := range []config.Scope{config.GlobalScope, config.SystemScope} {
		if cfg, err := loadGitConfig(scope); err == nil {
			scopes = append(scopes, cfg)
		}
	}
	// lookup returns the value from the narrowest scope that sets it.
	lookup := func(section, option string) string {
		for _, cfg := range scopes {
			if s := cfg.Raw.Section(section); s.HasOption(option) {
				return strings.TrimSpace(s.Option(option))
			}
		}

		return ""
	}

	switch strings.ToLower(lookup("commit", "gpgsign")) {
	case "", "false", "no", "off", "0":
	default:
		return ErrServeCommitSigning
	}

	h.excludesFile = userExcludesFile(lookup("core", "excludesfile"))

	signature := func(section string) object.Signature {
		sig := object.Signature{Name: lookup(section, "name"), Email: lookup(section, "email")}
		if sig.Name == "" {
			sig.Name = lookup("user", "name")
		}
		if sig.Email == "" {
			sig.Email = lookup("user", "email")
		}

		return sig
	}
	h.author, h.committer = signature("author"), signature("committer")
	for _, sig := range []object.Signature{h.author, h.committer} {
		if sig.Name == "" || sig.Email == "" {
			return ErrServeCommitNoIdentity
		}
	}

	return nil
}

// userExcludesFile resolves core.excludesFile, expanding a leading "~/" and
// falling back to git's default location when it is not set.
func userExcludesFile(configured string) string {
	home, err := os.UserHomeDir()
	if rest, ok := strings.CutPrefix(configured, "~/"); ok && err == nil {
		return filepath.Join(home, rest)
	}
	if configured != "" {
		return configured
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "git", "ignore")
	}

	return filepath.Join(home, ".config", "git", "ignore")
}

// describe is the startup line naming the branch and the identity, so a wrong
// one is noticed before anything is recorded.
func (h *editHistory) describe() string {
	branch := "the current branch"
	if head, err := h.head(); err == nil {
		branch = head.Name().Short()
	}

	return fmt.Sprintf("Each change is committed to Git on %s as %s <%s>; nothing is pushed.",
		branch, h.author.Name, h.author.Email)
}

// commitFile commits archive file relPath (slash-separated, relative to the
// archive) as it is on disk now. A file that already matches HEAD makes no
// commit. A file that is gone is committed as removed.
func (h *editHistory) commitFile(relPath, message string) (err error) {
	lock, err := h.lockIndex()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.release()) }()

	for _, marker := range gitUnfinishedMarkers {
		if _, statErr := h.storage.Filesystem().Stat(marker); statErr == nil {
			return ErrServeCommitUnfinished
		}
	}
	head, err := h.head()
	if err != nil {
		return err
	}
	parent, err := h.repo.CommitObject(head.Hash())
	if err != nil {
		return fmt.Errorf("reading the last commit: %w", err)
	}
	root, err := parent.Tree()
	if err != nil {
		return fmt.Errorf("reading the last commit: %w", err)
	}
	// Read the index before writing anything: if go-git cannot, the commit
	// must not be made, because the index would then appear to revert it.
	idx, err := h.repo.Storer.Index()
	if err != nil {
		return fmt.Errorf("reading the Git index: %w", err)
	}
	// A conflict from `git stash pop` leaves no marker file, only entries with
	// a stage. (go-git's index.Merged is 1, not the 0 git uses.)
	if slices.ContainsFunc(idx.Entries, func(e *index.Entry) bool { return e.Stage != 0 }) {
		return ErrServeCommitConflicts
	}

	path := h.prefix + relPath
	if err := h.requireRealDirs(path); err != nil {
		return err
	}
	absPath := filepath.Join(h.worktree, filepath.FromSlash(path))
	if _, statErr := os.Lstat(absPath); errors.Is(statErr, os.ErrNotExist) {
		return h.commitRemoval(lock, head, root, idx, path, message)
	}
	mode := filemode.Regular
	if entry, findErr := root.FindEntry(path); findErr == nil {
		// Saving replaced a symlink with a regular file.
		if entry.Mode != filemode.Symlink {
			mode = entry.Mode
		}
	} else if h.ignored(path) {
		return fmt.Errorf("%w: %s", ErrServeCommitIgnored, path)
	}

	blob, err := h.storeBlob(absPath)
	if err != nil {
		return err
	}
	tree, err := h.treeWithFile(root, strings.Split(path, "/"), object.TreeEntry{Mode: mode, Hash: blob})
	if err != nil {
		return err
	}
	if tree == root.Hash {
		return nil
	}
	// Everything that can fail on the index's content is done before the
	// branch moves, which leaves only the rename for afterwards.
	if err := stageFile(idx, path, absPath, mode, blob); err != nil {
		return err
	}
	if err := lock.write(idx); err != nil {
		return err
	}
	if err := h.advanceBranch(head, tree, message); err != nil {
		return err
	}

	return lock.commit()
}

// commitRemoval is the rest of commitFile for a file that no longer exists. One
// that was staged but never committed only leaves the index.
func (h *editHistory) commitRemoval(
	lock *indexLock, head *plumbing.Reference, root *object.Tree, idx *index.Index, path, message string,
) error {
	_, indexErr := idx.Remove(path)
	_, headErr := root.FindEntry(path)
	inIndex, inHead := indexErr == nil, headErr == nil
	if !inIndex && !inHead {
		return nil
	}
	if err := lock.write(idx); err != nil {
		return err
	}
	if inHead {
		entries, err := h.entriesWithoutFile(root, strings.Split(path, "/"))
		if err != nil {
			return err
		}
		tree, err := h.storeObject((&object.Tree{Entries: entries}).Encode)
		if err != nil {
			return err
		}
		if err := h.advanceBranch(head, tree, message); err != nil {
			return err
		}
	}

	return lock.commit()
}

// requireRealDirs refuses a file below a symlinked directory, as `git add`
// does: git tracks the link, so the file is not part of this work tree.
func (h *editHistory) requireRealDirs(path string) error {
	parts := strings.Split(path, "/")
	for depth := 1; depth < len(parts); depth++ {
		dir := filepath.Join(parts[:depth]...)
		info, err := os.Lstat(filepath.Join(h.worktree, dir))
		if err != nil {
			return fmt.Errorf("reading %s: %w", dir, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%w: %s", ErrServeCommitNotDirectory, filepath.ToSlash(dir))
		}
	}

	return nil
}

// indexLock is git's own index lock, held for the length of one commit.
type indexLock struct {
	fs   billy.Filesystem
	file billy.File
	// closed is set once file is closed, renamed once it became the index.
	closed, renamed bool
}

func (h *editHistory) lockIndex() (*indexLock, error) {
	fs := h.storage.Filesystem()
	file, err := fs.OpenFile(gitIndexLock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filePermissions)
	if errors.Is(err, os.ErrExist) {
		return nil, ErrServeCommitLocked
	}
	if err != nil {
		return nil, fmt.Errorf("locking the Git index: %w", err)
	}

	return &indexLock{fs: fs, file: file}, nil
}

// write stores idx in the lock file. The index itself is unchanged until
// commit, so a failure or a crash never leaves it half written, which go-git's
// own SetIndex, writing in place, could.
func (l *indexLock) write(idx *index.Index) error {
	var buf bytes.Buffer
	if err := index.NewEncoder(&buf).Encode(idx); err != nil {
		return fmt.Errorf("updating the Git index: %w", err)
	}
	_, err := l.file.Write(buf.Bytes())
	l.closed = true
	if err := errors.Join(err, l.file.Close()); err != nil {
		return fmt.Errorf("updating the Git index: %w", err)
	}

	return nil
}

// commit makes the written lock file the index, which also releases the lock.
func (l *indexLock) commit() error {
	if err := l.fs.Rename(gitIndexLock, gitIndex); err != nil {
		return fmt.Errorf("updating the Git index: %w", err)
	}
	l.renamed = true

	return nil
}

// release drops the lock unless commit already did.
func (l *indexLock) release() error {
	if l.renamed {
		return nil
	}
	var err error
	if !l.closed {
		err = l.file.Close()
	}

	return errors.Join(err, l.fs.Remove(gitIndexLock))
}

// ignored reports whether gitignore rules exclude a new file, which `git add`
// would refuse. Only the .gitignore files on the way to it can apply, so the
// rest of the work tree is not walked. Later patterns take precedence.
func (h *editHistory) ignored(path string) bool {
	var patterns []gitignore.Pattern
	if data, err := os.ReadFile(h.excludesFile); err == nil {
		patterns = append(patterns, parseIgnorePatterns(data, nil)...)
	}
	if exclude, err := h.storage.Filesystem().Open("info/exclude"); err == nil {
		data, _ := io.ReadAll(exclude)
		_ = exclude.Close()
		patterns = append(patterns, parseIgnorePatterns(data, nil)...)
	}

	parts := strings.Split(path, "/")
	for depth := range parts {
		dir := parts[:depth]
		file := filepath.Join(h.worktree, filepath.Join(dir...), ".gitignore")
		if data, err := os.ReadFile(file); err == nil { // #nosec G304 -- a .gitignore between the work tree root and the archive
			patterns = append(patterns, parseIgnorePatterns(data, dir)...)
		}
	}

	return gitignore.NewMatcher(patterns).Match(parts, false)
}

// parseIgnorePatterns parses a gitignore file found in directory domain.
func parseIgnorePatterns(data []byte, domain []string) []gitignore.Pattern {
	var patterns []gitignore.Pattern
	for line := range strings.Lines(string(data)) {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#") {
			patterns = append(patterns, gitignore.ParsePattern(line, domain))
		}
	}

	return patterns
}

func (h *editHistory) storeBlob(absPath string) (plumbing.Hash, error) {
	data, err := os.ReadFile(absPath) // #nosec G304 -- the entity file the editor just wrote, named from its validated ID
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("reading the saved file: %w", err)
	}

	return h.storeObject(func(obj plumbing.EncodedObject) error {
		obj.SetType(plumbing.BlobObject)
		w, err := obj.Writer()
		if err != nil {
			return err
		}
		_, err = w.Write(data)

		return errors.Join(err, w.Close())
	})
}

// treeWithFile stores a copy of base in which the file at parts is entry, and
// returns its hash. A nil base is an empty directory.
func (h *editHistory) treeWithFile(base *object.Tree, parts []string, entry object.TreeEntry) (plumbing.Hash, error) {
	var entries []object.TreeEntry
	if base != nil {
		entries = slices.Clone(base.Entries)
	}
	at := slices.IndexFunc(entries, func(e object.TreeEntry) bool { return e.Name == parts[0] })

	entry.Name = parts[0]
	if len(parts) > 1 {
		var child *object.Tree
		if at >= 0 {
			// Replacing a submodule, link or file with a directory would
			// drop it from the commit.
			if entries[at].Mode != filemode.Dir {
				return plumbing.ZeroHash, fmt.Errorf("%w: %s", ErrServeCommitNotDirectory, parts[0])
			}
			var err error
			if child, err = h.repo.TreeObject(entries[at].Hash); err != nil {
				return plumbing.ZeroHash, fmt.Errorf("reading the last commit: %w", err)
			}
		}
		hash, err := h.treeWithFile(child, parts[1:], entry)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		entry = object.TreeEntry{Name: parts[0], Mode: filemode.Dir, Hash: hash}
	}
	if at >= 0 {
		entries[at] = entry
	} else {
		entries = append(entries, entry)
	}
	sort.Sort(object.TreeEntrySorter(entries))

	return h.storeObject((&object.Tree{Entries: entries}).Encode)
}

// entriesWithoutFile returns base's entries without the file at parts, which
// must be in it. A directory left empty goes too, as Git does not record one.
func (h *editHistory) entriesWithoutFile(base *object.Tree, parts []string) ([]object.TreeEntry, error) {
	entries := slices.Clone(base.Entries)
	at := slices.IndexFunc(entries, func(e object.TreeEntry) bool { return e.Name == parts[0] })
	if len(parts) > 1 {
		child, err := h.repo.TreeObject(entries[at].Hash)
		if err != nil {
			return nil, fmt.Errorf("reading the last commit: %w", err)
		}
		left, err := h.entriesWithoutFile(child, parts[1:])
		if err != nil {
			return nil, err
		}
		if len(left) > 0 {
			entries[at].Hash, err = h.storeObject((&object.Tree{Entries: left}).Encode)

			return entries, err
		}
	}

	return slices.Delete(entries, at, at+1), nil
}

// storeObject writes the object encode produces and returns its hash.
func (h *editHistory) storeObject(encode func(plumbing.EncodedObject) error) (plumbing.Hash, error) {
	obj := h.repo.Storer.NewEncodedObject()
	if err := encode(obj); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("writing to the Git repository: %w", err)
	}
	hash, err := h.repo.Storer.SetEncodedObject(obj)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("writing to the Git repository: %w", err)
	}

	return hash, nil
}

// advanceBranch commits tree on top of head and moves the branch to it, unless
// the branch moved in the meantime.
func (h *editHistory) advanceBranch(head *plumbing.Reference, tree plumbing.Hash, message string) error {
	commit := &object.Commit{
		Author:       h.author,
		Committer:    h.committer,
		Message:      message + "\n",
		TreeHash:     tree,
		ParentHashes: []plumbing.Hash{head.Hash()},
	}
	now := time.Now()
	commit.Author.When, commit.Committer.When = now, now

	hash, err := h.storeObject(commit.Encode)
	if err != nil {
		return err
	}
	if err := h.repo.Storer.CheckAndSetReference(plumbing.NewHashReference(head.Name(), hash), head); err != nil {
		return fmt.Errorf("updating the Git branch: %w", err)
	}

	return nil
}

// stageFile records the committed file in idx, leaving every other entry
// alone, so `git status` does not show it as changed.
func stageFile(idx *index.Index, path, absPath string, mode filemode.FileMode, blob plumbing.Hash) error {
	info, err := os.Stat(absPath)
	if err != nil {
		return fmt.Errorf("updating the Git index: %w", err)
	}
	entry, err := idx.Entry(path)
	if err != nil {
		entry = idx.Add(path)
	}
	entry.Hash = blob
	entry.Mode = mode
	entry.ModifiedAt = info.ModTime()
	entry.Size = uint32(info.Size()) //#nosec G115 -- git stores the size modulo 2^32
	entry.IntentToAdd = false

	return nil
}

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
	"sort"
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

// plannedMediaCopy describes one binary file to copy from the source archive
// into the destination archive before the merge is published. Several Media
// entities may reference the same binary, so the plan is keyed by source
// file: SrcMedia captures the src.Media entries by ID at planning time so
// execution can use pointer identity, rather than a URI coincidence, to detect
// entities that survived the merge. adoptIdenticalMedia swaps in the
// destination's pointer where the merge kept an identical destination entity
// that names this very file.
type plannedMediaCopy struct {
	SrcPath       string                   // absolute path of the source binary
	SrcRoot       string                   // source archive root for confined reads
	TargetDir     string                   // actual destination media/files spelling, relative to destPath
	TargetName    string                   // basename to write under TargetDir
	SrcMedia      map[string]*glxlib.Media // src.Media entries by ID at planning time
	ReuseExisting bool                     // retain and revalidate an existing matching binary before publication
}

// planSourceMediaCopies inspects the source's case-equivalent media/files/
// directory and builds a plan for carrying referenced binaries into destPath, with
// name dedup against the destination's existing media/files/. Source files
// whose contents match an identically-named file already in the destination
// are retained for publication-time validation without copying. Source files whose name collides with a
// different-content destination file are scheduled with a "<stem>-N<ext>"
// rename, and the corresponding src.Media URIs are rewritten in memory so the
// merged archive will reference the new name.
//
// srcPath and destPath must be absolute. A single-file archive (or any
// archive with no media/files/ directory) produces an empty plan.
func planSourceMediaCopies(srcPath, destPath string, src *glxlib.GLXFile) ([]plannedMediaCopy, error) {
	mediaByBasename := indexMediaByBasename(src.Media)
	if len(mediaByBasename) == 0 {
		return nil, nil
	}
	info, err := os.Stat(srcPath)
	if err != nil {
		return nil, fmt.Errorf("inspecting source archive: %w", err)
	}
	if !info.IsDir() {
		return nil, nil
	}
	srcFiles, err := archiveMediaFilesDir(srcPath)
	if err != nil {
		return nil, fmt.Errorf("inspecting source media/files: %w", err)
	}
	if srcFiles == "" {
		// archiveMediaFilesDir has already refused a linked media directory,
		// so an absent media/files means there is nothing to copy.
		return nil, nil
	}
	if err := checkMediaDirectory(srcFiles); err != nil {
		return nil, fmt.Errorf("inspecting source media/files: %w", err)
	}

	destFiles, err := archiveMediaFilesDir(destPath)
	if err != nil {
		return nil, fmt.Errorf("inspecting destination media/files: %w", err)
	}
	if destFiles == "" {
		destFiles = filepath.Join(destPath, glxlib.MediaFilesDir)
	}
	targetDir, err := filepath.Rel(destPath, destFiles)
	if err != nil {
		return nil, fmt.Errorf("resolving destination media/files: %w", err)
	}
	taken, err := listMediaFilenames(destFiles)
	if err != nil {
		return nil, err
	}
	existingNames := make([]string, 0, len(taken))
	for name := range taken {
		existingNames = append(existingNames, name)
	}
	sort.Strings(existingNames)
	allocator := glxlib.NewFilenameAllocator(existingNames...)
	byKey := make(map[string][]string, len(existingNames))
	for _, name := range existingNames {
		key := glxlib.FilenameCollisionKey(name)
		byKey[key] = append(byKey[key], name)
	}

	entries, err := os.ReadDir(srcFiles)
	if err != nil {
		return nil, fmt.Errorf("reading source media/files: %w", err)
	}

	var plan []plannedMediaCopy
	for _, entry := range entries {
		if entry.IsDir() {
			// Nested subdirectories under media/files/ aren't part of the GLX
			// convention; skip them rather than guess at their semantics.

			continue
		}
		name := entry.Name()
		srcFile := filepath.Join(srcFiles, name)

		mediaIDs := mediaByBasename[name]
		if len(mediaIDs) == 0 {
			// Binary isn't referenced by any src Media entity. Don't copy
			// orphan binaries — only carry what the merged archive needs.

			continue
		}

		requested := glxlib.PortableFilename(name)
		target, err := matchingMergeMediaName(srcPath, srcFile, destPath, destFiles, requested, byKey[glxlib.FilenameCollisionKey(requested)])
		if err != nil {
			return nil, err
		}
		reuse := target != ""
		if !reuse {
			target = allocator.Allocate(name)
		}
		for _, id := range mediaIDs {
			if m := src.Media[id]; m != nil {
				m.URI = filepath.ToSlash(targetDir) + "/" + target
			}
		}
		srcMedia := make(map[string]*glxlib.Media, len(mediaIDs))
		for _, id := range mediaIDs {
			srcMedia[id] = src.Media[id]
		}
		plan = append(plan, plannedMediaCopy{
			SrcPath:       srcFile,
			SrcRoot:       srcPath,
			TargetDir:     filepath.ToSlash(targetDir),
			TargetName:    target,
			ReuseExisting: reuse,
			SrcMedia:      srcMedia,
		})
	}

	return plan, nil
}

// matchingMergeMediaName prefers the exact destination spelling, then other
// portable equivalents, and reuses only a regular file with current source bytes.
func matchingMergeMediaName(sourceRoot, sourceFile, destRoot, destDir, requested string, variants []string) (string, error) {
	for pass := range 2 {
		for _, name := range variants {
			if (pass == 0) != (name == requested) {
				continue
			}
			target := filepath.Join(destDir, name)
			info, err := os.Lstat(target)
			if err != nil {
				return "", fmt.Errorf("inspecting media file %s: %w", name, err)
			}
			if !info.Mode().IsRegular() {
				continue
			}
			same, err := filesIdenticalWithin(sourceRoot, sourceFile, destRoot, target)
			if err != nil {
				return "", fmt.Errorf("comparing media file %s: %w", name, err)
			}
			if same {
				return name, nil
			}
		}
	}

	return "", nil
}

// mediaFilesDirsIn resolves conventional media/files directories while keeping
// their actual spelling. Intermediate directory symlinks are rejected, not followed;
// callers reject ambiguous spellings before writing.
func mediaFilesDirsIn(dir string) ([]string, error) {
	parts := strings.Split(filepath.ToSlash(glxlib.MediaFilesDir), "/")
	dirs := []string{dir}
	for i, part := range parts {
		var next []string
		for _, d := range dirs {
			names, err := childDirsCaseInsensitive(d, part, i == len(parts)-1)
			if err != nil {
				return nil, err
			}
			for _, name := range names {
				next = append(next, filepath.Join(d, name))
			}
		}
		dirs = next
	}

	return dirs, nil
}

// childDirsCaseInsensitive returns the names of dir's real subdirectories that
// match name case-insensitively, the exact match first when present. With
// allowLink set, a symlink of that name is matched as well, so a linked final
// media/files component is resolved here and then refused by
// openMediaDirectory: imports and merges do not read or write through
// media-directory symlinks. A missing dir yields no names; any other listing
// failure is returned. Matching intermediate symlinks are rejected even when
// their spelling differs, rather than being mistaken for absent media.
func childDirsCaseInsensitive(dir, name string, allowLink bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, fmt.Errorf("listing %s: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		isLink := e.Type()&fs.ModeSymlink != 0
		if isLink && !allowLink && strings.EqualFold(e.Name(), name) {
			relevant, err := linkedMediaDirRelevant(dir, e.Name(), name)
			if err != nil {
				return nil, err
			}
			if relevant {
				return nil, fmt.Errorf("media directory %s is a symlink; imports and merges do not follow media-directory symlinks, so replace it with a real directory: %w", filepath.Join(dir, e.Name()), os.ErrInvalid)
			}

			continue
		}
		if !e.Type().IsDir() && (!allowLink || !isLink) {
			continue
		}
		switch {
		case e.Name() == name:
			names = append([]string{name}, names...)
		case strings.EqualFold(e.Name(), name):
			names = append(names, e.Name())
		}
	}

	return names, nil
}

// linkedMediaDirRelevant reports whether the symlink dir/linkName (a case
// variant of name) is one an import or merge could read or write through. It
// is when the canonical spelling resolves to the link itself (an exact match,
// or any spelling on a case-insensitive filesystem), and when it leads to a
// files directory that media references could address. An unrelated
// case-variant link on a case-sensitive filesystem, such as a "Media" share
// beside the archive, is ignored like any other sibling.
func linkedMediaDirRelevant(dir, linkName, name string) (bool, error) {
	link, err := os.Lstat(filepath.Join(dir, linkName))
	if err != nil {
		return false, fmt.Errorf("inspecting %s: %w", filepath.Join(dir, linkName), err)
	}
	canonical, err := os.Lstat(filepath.Join(dir, name))
	switch {
	case err == nil && os.SameFile(link, canonical):
		return true, nil
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return false, fmt.Errorf("inspecting %s: %w", filepath.Join(dir, name), err)
	}
	for _, e := range readDirOrNil(filepath.Join(dir, linkName)) {
		if strings.EqualFold(e.Name(), path.Base(glxlib.MediaFilesDir)) {
			return true, nil
		}
	}

	return false, nil
}

// readDirOrNil lists a directory reached through a symlink, treating any
// failure (a dangling link, a link to a file) as holding nothing.
func readDirOrNil(dir string) []os.DirEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	return entries
}

// archiveMediaFilesDir finds the one real media/files directory, preserving its
// on-disk spelling. A case-ambiguous archive cannot be safely written.
func archiveMediaFilesDir(archivePath string) (string, error) {
	dirs, err := mediaFilesDirsIn(archivePath)
	if err != nil {
		return "", err
	}
	if len(dirs) > 1 {
		return "", fmt.Errorf("%w: %s and %s", ErrAmbiguousMediaFilesDirs, dirs[0], dirs[1])
	}
	if len(dirs) == 0 {
		return "", nil
	}

	return dirs[0], nil
}

// executeMediaCopiesWithRollback leaves metadata publication to its caller and
// returns a rollback for only the new binaries it successfully created.
func executeMediaCopiesWithRollback(plan []plannedMediaCopy, destPath string, merged *glxlib.GLXFile) (copied, skipped int, rollback func(), err error) {
	if len(plan) == 0 {
		return 0, 0, func() {}, nil
	}
	root, err := os.OpenRoot(destPath)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("opening destination archive: %w", err)
	}
	defer func() { _ = root.Close() }()
	targetDir := plannedMediaTargetDir(&plan[0])
	if err := root.MkdirAll(targetDir, dirPermissions); err != nil {
		return 0, 0, nil, fmt.Errorf("creating media/files dir: %w", err)
	}
	committed := make([]committedMediaFile, 0, len(plan))
	defer func() {
		if err != nil {
			rollbackCommittedMedia(root, committed)
		}
	}()
	for i := range plan {
		p := &plan[i]
		// A reused binary never needed copying, so it is neither copied nor
		// skipped; MediaFilesPlanned excludes it too.
		if p.ReuseExisting {
			continue
		}
		if !plannedMediaIsReferenced(p, merged) {
			skipped++

			continue
		}
		file, err := copyPlannedMedia(root, p)
		if err != nil {
			return copied, skipped, nil, err
		}
		committed = append(committed, file)
		copied++
	}

	return copied, skipped, func() {
		root, openErr := os.OpenRoot(destPath)
		if openErr != nil {
			return
		}
		defer func() { _ = root.Close() }()
		rollbackCommittedMedia(root, committed)
	}, nil
}

// plannedMediaIsReferenced reports whether a Media entity this plan entry
// serves is the one the merged archive holds under its ID.
func plannedMediaIsReferenced(p *plannedMediaCopy, merged *glxlib.GLXFile) bool {
	for id, source := range p.SrcMedia {
		if destination := merged.Media[id]; source != nil && destination == source {
			return true
		}
	}

	return false
}

// adoptIdenticalMedia runs after MergeArchive, which keeps the destination's
// entity wherever the source's was identical. When that kept entity names
// exactly the file this entry would write, the entry serves it: its pointer
// replaces the source's, so the binary is copied (destination file missing) or
// its reuse revalidated. An identical entity naming any other file already has
// the destination's own binary, so it drops out of the entry, and an entry left
// serving nobody is removed rather than reported as an entity conflict.
func adoptIdenticalMedia(plan []plannedMediaCopy, merged *glxlib.GLXFile, identicalIDs []string) []plannedMediaCopy {
	if len(identicalIDs) == 0 {
		return plan
	}
	identical := make(map[string]bool, len(identicalIDs))
	for _, id := range identicalIDs {
		identical[id] = true
	}
	kept := plan[:0]
	for _, p := range plan {
		target := path.Join(plannedMediaTargetDir(&p), p.TargetName)
		shared := false
		for id := range p.SrcMedia {
			if !identical[id] {
				continue
			}
			shared = true
			if destination := merged.Media[id]; destination != nil && destination.URI == target {
				p.SrcMedia[id] = destination
			} else {
				delete(p.SrcMedia, id)
			}
		}
		if shared && len(p.SrcMedia) == 0 {
			continue
		}
		kept = append(kept, p)
	}

	return kept
}

func copyPlannedMedia(root *os.Root, p *plannedMediaCopy) (committedMediaFile, error) {
	dst := path.Join(plannedMediaTargetDir(p), p.TargetName)
	srcRoot := p.SrcRoot
	if srcRoot == "" {
		srcRoot = filepath.Dir(p.SrcPath)
	}
	src, err := openWithin(srcRoot, p.SrcPath)
	if err != nil {
		return committedMediaFile{}, fmt.Errorf("opening source media %s: %w", p.SrcPath, err)
	}
	defer func() { _ = src.Close() }()
	info, err := copyExclusive(root, dst, src)
	if err != nil {
		return committedMediaFile{}, fmt.Errorf("copying %s to %s: %w", p.SrcPath, dst, err)
	}

	return committedMediaFile{dst, info}, nil
}

// validateReusedMergeMedia compares current bytes through confined roots at
// publication, because allocation-time matches may be changed by another writer.
func validateReusedMergeMedia(plan []plannedMediaCopy, destPath string, merged *glxlib.GLXFile) error {
	for i := range plan {
		p := &plan[i]
		if !p.ReuseExisting {
			continue
		}
		if !plannedMediaIsReferenced(p, merged) {
			continue
		}
		dir := filepath.Join(destPath, filepath.FromSlash(plannedMediaTargetDir(p)))
		if err := checkMediaDirectory(dir); err != nil {
			return err
		}
		same, err := filesIdenticalWithin(p.SrcRoot, p.SrcPath, destPath, filepath.Join(dir, p.TargetName))
		if err != nil {
			return fmt.Errorf("rechecking reused media %s: %w", p.TargetName, err)
		}
		if !same {
			return fmt.Errorf("reused media %s changed before archive publication: %w", p.TargetName, os.ErrInvalid)
		}
	}

	return nil
}

func plannedMediaTargetDir(p *plannedMediaCopy) string {
	if p.TargetDir != "" {
		return p.TargetDir
	}

	return glxlib.MediaFilesDir
}

// indexMediaByBasename maps each Media entity's URI basename to the list of
// entity IDs that reference it. Entities whose URI isn't a flat
// media/files/<name> reference (URLs, absolute paths, nested paths, empty
// URIs) are excluded.
func indexMediaByBasename(media map[string]*glxlib.Media) map[string][]string {
	out := make(map[string][]string, len(media))
	for id, m := range media {
		if m == nil {
			continue
		}
		base := mediaURIBasename(m.URI)
		if base == "" {
			continue
		}
		out[base] = append(out[base], id)
	}

	return out
}

// mediaURIBasename returns the filename portion of a URI of the form
// "media/files/<name>", or "" for URIs that don't point at a local flat-path
// binary (URLs, absolute paths, nested subpaths).
func mediaURIBasename(uri string) string {
	prefix := glxlib.MediaFilesDir + "/"
	if len(uri) < len(prefix) || !strings.EqualFold(uri[:len(prefix)], prefix) {
		return ""
	}
	rest := uri[len(prefix):]
	if rest == "" || strings.ContainsRune(rest, '/') {
		return ""
	}

	return rest
}

// mediaWithDifferentFiles returns the media IDs that both archives use for
// files under media/files/ whose contents differ. A file that either archive
// lacks says nothing, nor does a destination file that is not a regular one,
// which the copy planner does not compare either.
func mediaWithDifferentFiles(srcPath, destPath string, src, dest *glxlib.GLXFile) ([]string, error) {
	for _, archivePath := range []string{srcPath, destPath} {
		if info, err := os.Stat(archivePath); err != nil || !info.IsDir() {
			return nil, err
		}
	}
	srcFiles, err := archiveMediaFilesDir(srcPath)
	if err != nil {
		return nil, err
	}
	destFiles, err := archiveMediaFilesDir(destPath)
	if err != nil {
		return nil, err
	}
	if srcFiles == "" || destFiles == "" {
		return nil, nil
	}
	var different []string
	for id, media := range src.Media {
		existing := dest.Media[id]
		if media == nil || existing == nil {
			continue
		}
		srcName, destName := mediaURIBasename(media.URI), mediaURIBasename(existing.URI)
		if srcName == "" || destName == "" {
			continue
		}
		destFile := filepath.Join(destFiles, destName)
		if info, err := os.Lstat(destFile); err == nil && !info.Mode().IsRegular() {
			continue
		}
		same, err := filesIdenticalWithin(srcPath, filepath.Join(srcFiles, srcName), destPath, destFile)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("comparing the files of media %s: %w", id, err)
		}
		if !same {
			different = append(different, id)
		}
	}

	return different, nil
}

func checkMediaDirectory(dir string) error {
	f, err := openMediaDirectory(dir)
	if f != nil {
		_ = f.Close()
	}

	return err
}

// listMediaFilenames returns the set of names in dir. Directories and symlinks
// also occupy a destination name and must never be replaced. A missing
// directory is treated as empty; an occupied non-directory path is an error.
// Imports and merges reject directory symlinks before writing through this path.
func listMediaFilenames(dir string) (map[string]struct{}, error) {
	opened, err := openMediaDirectory(dir)
	if err != nil {
		return nil, err
	}
	if opened == nil {
		return map[string]struct{}{}, nil
	}
	names, readErr := opened.Readdirnames(-1)
	closeErr := opened.Close()
	if readErr != nil {
		return nil, fmt.Errorf("reading %s: %w", dir, readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("closing %s: %w", dir, closeErr)
	}
	out := make(map[string]struct{}, len(names))
	for _, name := range names {
		out[name] = struct{}{}
	}

	return out, nil
}

func openMediaDirectory(dir string) (*os.File, error) {
	base := filepath.Dir(dir)
	rel := filepath.Base(dir)
	parts := []string{rel}
	// For archive media, anchor at the archive root so a swapped media
	// directory cannot redirect even the listing outside the archive. Keep
	// the actual spelling for case-sensitive MEDIA/files variants.
	if strings.EqualFold(filepath.Base(base), "media") && strings.EqualFold(rel, "files") {
		mediaName := filepath.Base(base)
		base = filepath.Dir(base)
		rel = path.Join(mediaName, rel)
		parts = []string{mediaName, rel}
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, fmt.Errorf("opening media parent %s: %w", base, err)
	}
	defer func() { _ = root.Close() }()
	var checked os.FileInfo
	for _, current := range parts {
		info, err := root.Lstat(current)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}

			return nil, fmt.Errorf("inspecting %s: %w", filepath.Join(base, current), err)
		}
		if !info.IsDir() {
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("media directory %s is a symlink; imports and merges do not follow media-directory symlinks, so replace it with a real directory: %w", filepath.Join(base, current), os.ErrInvalid)
			}

			return nil, fmt.Errorf("media path %s is not a directory: %w", filepath.Join(base, current), os.ErrInvalid)
		}
		checked = info
	}
	opened, err := root.Open(rel)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", dir, err)
	}
	openedInfo, statErr := opened.Stat()
	if statErr != nil || !os.SameFile(checked, openedInfo) {
		_ = opened.Close()

		return nil, fmt.Errorf("media directory %s changed while listing: %w", dir, os.ErrInvalid)
	}

	return opened, nil
}

// filesIdenticalWithin compares two archive media files through confined roots.
func filesIdenticalWithin(rootA, a, rootB, b string) (bool, error) {
	fa, err := openWithin(rootA, a)
	if err != nil {
		return false, err
	}
	defer func() { _ = fa.Close() }()
	fb, err := openWithin(rootB, b)
	if err != nil {
		return false, err
	}
	defer func() { _ = fb.Close() }()
	sa, err := fa.Stat()
	if err != nil {
		return false, err
	}
	sb, err := fb.Stat()
	if err != nil {
		return false, err
	}
	if !sa.Mode().IsRegular() || !sb.Mode().IsRegular() || sa.Size() != sb.Size() {
		return false, nil
	}
	ha, err := hashReader(fa)
	if err != nil {
		return false, err
	}
	hb, err := hashReader(fb)
	if err != nil {
		return false, err
	}

	return ha == hb, nil
}

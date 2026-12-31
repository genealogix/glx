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
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	glxlib "github.com/genealogix/glx/go-glx"
)

// =============================================================================
// set citation
// =============================================================================

const (
	citationSourceKey     = "source"
	citationRepositoryKey = "repository"
)

// citationPropertyFlag ties a `glx set citation` flag to the citation
// property it changes. The flag is the property name with "-" for "_", and
// the help text matches `glx add citation`.
type citationPropertyFlag struct {
	key   string
	usage string
	date  bool
}

// flag returns the command-line flag name for the property.
func (pf citationPropertyFlag) flag() string {
	return strings.ReplaceAll(pf.key, "_", "-")
}

// setCitationPropertyFlags lists the property flags in the order their
// changes are reported.
var setCitationPropertyFlags = []citationPropertyFlag{
	{key: "text_from_source", usage: "Verbatim transcription from the source"},
	{key: "locator", usage: "Locator (page number, entry, etc.)"},
	{key: glxlib.CitationPropertyURL, usage: "Canonical URL"},
	{key: "accessed", usage: "Date the source was accessed (YYYY-MM-DD)", date: true},
	{key: "source_date", usage: "Date carried by the source itself", date: true},
}

// setCitationOptions holds the flags for `glx set citation`. Properties holds
// only the property flags that were given, keyed by property name, so an
// explicit empty value ("remove it") is told apart from "leave it alone";
// SourceSet and RepositorySet do the same for --source and --repository.
type setCitationOptions struct {
	ArchivePath  string
	SkipValidate bool
	DryRun       bool

	ID            string
	Source        string
	SourceSet     bool
	Repository    string
	RepositorySet bool
	Properties    map[string]string
	Notes         []string
}

// setCitationChange is the validated edit: what to write, and a short
// description of each changed field for the progress line.
type setCitationChange struct {
	opts    *setCitationOptions
	setKeys map[string]string
	unset   []string
	changed []string
}

// setCitation changes fields of an existing citation in place. Only the file
// that holds the citation is rewritten; every other file is untouched. The
// edit is made at the YAML node level so the file keeps its quoting, key
// order, comments and indentation, falling back to re-serializing the
// fragment for a file shape the node edit does not handle.
func setCitation(io *IOStreams, opts *setCitationOptions) error {
	if strings.TrimSpace(opts.ID) == "" {
		return ErrSetIDRequired
	}
	files, err := collectGLXFilesFromDir(opts.ArchivePath)
	if err != nil {
		return fmt.Errorf("loading archive: %w", err)
	}
	archive, duplicates, err := loadArchiveFromFiles(opts.ArchivePath, files, false)
	if err != nil {
		return fmt.Errorf("loading archive: %w", err)
	}
	for _, d := range duplicates {
		io.Errorf("Warning: %s\n", d)
	}

	existing, ok := archive.Citations[opts.ID]
	if !ok {
		return fmt.Errorf("%w: %s %q", ErrAddRefNotFound, glxlib.EntityTypeCitations, opts.ID)
	}
	change, err := buildSetCitationChange(archive, existing, opts)
	if err != nil {
		return err
	}
	updated := change.apply(existing)

	if !opts.SkipValidate {
		partial := &glxlib.GLXFile{Citations: map[string]*glxlib.Citation{opts.ID: updated}}
		if err := runWholeArchiveValidate(archive, partial); err != nil {
			return err
		}
	}

	relPath, fragment, oldData, err := findEntityFile(files, glxlib.EntityTypeCitations, opts.ID, ErrSetEntityAmbiguous,
		func(frag *glxlib.GLXFile) bool {
			_, ok := frag.Citations[opts.ID]

			return ok
		})
	if err != nil {
		return err
	}
	fragment.Citations[opts.ID] = change.apply(fragment.Citations[opts.ID])
	serializer := createSerializer(false, "  ")
	newData, ok := setCitationPreservingLayout(serializer, oldData, change, fragment)
	if !ok {
		newData, err = serializer.SerializeSingleFileBytes(fragment)
		if err != nil {
			return fmt.Errorf("failed to serialize %s: %w", relPath, err)
		}
	}
	ops := []fileOp{{relPath: relPath, oldData: oldData, newData: newData}}
	if err := preflightFileOps(opts.ArchivePath, ops); err != nil {
		return err
	}

	io.Printf("Setting %s: %s (%s; %s)\n", glxlib.EntityTypeCitations.Singular(), opts.ID,
		strings.Join(change.changed, ", "), filepath.ToSlash(relPath))
	if opts.DryRun {
		io.Println("(dry run — no files written)")
		fmt.Fprintln(io.MachineOut, opts.ID)

		return nil
	}
	if err := executeFileOps(opts.ArchivePath, ops); err != nil {
		return err
	}
	fmt.Fprintln(io.MachineOut, opts.ID)

	return nil
}

// buildSetCitationChange validates the flags against the archive and the
// citation as it stands, with the same checks `glx add citation` makes, and
// returns the edit to make.
func buildSetCitationChange(archive *glxlib.GLXFile, existing *glxlib.Citation, opts *setCitationOptions) (*setCitationChange, error) {
	change := &setCitationChange{opts: opts, setKeys: map[string]string{}}
	if opts.SourceSet {
		if strings.TrimSpace(opts.Source) == "" {
			return nil, ErrAddCitationSourceRequired
		}
		if err := validateRefExists(archive, glxlib.EntityTypeSources, opts.Source); err != nil {
			return nil, err
		}
		change.changed = append(change.changed, citationSourceKey)
	}
	if opts.RepositorySet {
		if opts.Repository == "" {
			if existing.RepositoryID == "" {
				return nil, fmt.Errorf("%w: --repository", ErrSetFieldNotSet)
			}
			change.changed = append(change.changed, "-"+citationRepositoryKey)
		} else {
			if err := validateRefExists(archive, glxlib.EntityTypeRepositories, opts.Repository); err != nil {
				return nil, err
			}
			change.changed = append(change.changed, citationRepositoryKey)
		}
	}
	for _, pf := range setCitationPropertyFlags {
		value, given := opts.Properties[pf.key]
		if !given {
			continue
		}
		if isBlank(value) {
			if _, has := existing.Properties[pf.key]; !has {
				return nil, fmt.Errorf("%w: --%s", ErrSetFieldNotSet, pf.flag())
			}
			change.unset = append(change.unset, pf.key)
			change.changed = append(change.changed, "-properties."+pf.key)

			continue
		}
		if pf.date {
			if err := validateDateFlag("--"+pf.flag(), value); err != nil {
				return nil, err
			}
		}
		change.setKeys[pf.key] = value
		change.changed = append(change.changed, "properties."+pf.key)
	}
	if slices.ContainsFunc(opts.Notes, isBlank) {
		return nil, ErrSetNoteBlank
	}
	if len(opts.Notes) > 0 {
		change.changed = append(change.changed, fmt.Sprintf("+%d note(s)", len(opts.Notes)))
	}
	if len(change.changed) == 0 {
		return nil, ErrSetNothingToChange
	}

	return change, nil
}

// apply returns a copy of citation with the change made. The input is not
// mutated, so the loaded archive keeps matching what is on disk.
func (c *setCitationChange) apply(citation *glxlib.Citation) *glxlib.Citation {
	updated := *citation
	if c.opts.SourceSet {
		updated.SourceID = c.opts.Source
	}
	if c.opts.RepositorySet {
		updated.RepositoryID = c.opts.Repository
	}
	if len(c.setKeys) > 0 || len(c.unset) > 0 {
		props := maps.Clone(citation.Properties)
		if props == nil {
			props = map[string]any{}
		}
		for k, v := range c.setKeys {
			props[k] = v
		}
		for _, k := range c.unset {
			delete(props, k)
		}
		if len(props) == 0 {
			props = nil
		}
		updated.Properties = props
	}
	if len(c.opts.Notes) > 0 {
		updated.Notes = append(slices.Clone(citation.Notes), c.opts.Notes...)
	}

	return &updated
}

// setCitationPreservingLayout makes the change at the YAML node level and
// returns the new file bytes, or ok=false when the file has a shape the node
// edit does not handle or the result does not parse to want.
func setCitationPreservingLayout(serializer *glxlib.DefaultSerializer, data []byte, change *setCitationChange, want *glxlib.GLXFile) ([]byte, bool) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, false
	}
	citations := mappingValue(doc.Content[0], string(glxlib.EntityTypeCitations))
	citationNode := mappingValue(citations, change.opts.ID)
	if citationNode == nil || citationNode.Kind != yaml.MappingNode || citationNode.Style&yaml.FlowStyle != 0 {
		return nil, false
	}

	if change.opts.SourceSet {
		setMappingScalar(citationNode, citationSourceKey, change.opts.Source)
	}
	if change.opts.RepositorySet {
		setMappingScalar(citationNode, citationRepositoryKey, change.opts.Repository)
	}
	if len(change.setKeys) > 0 || len(change.unset) > 0 {
		if !editPropertiesNode(citationNode, change.setKeys, change.unset) {
			return nil, false
		}
	}
	for _, note := range change.opts.Notes {
		if !appendNoteNode(citationNode, note) {
			return nil, false
		}
	}

	return encodeEditedYAML(serializer, data, &doc, want)
}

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
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	glxlib "github.com/genealogix/glx/go-glx"
)

// =============================================================================
// set research-log
// =============================================================================

const (
	yamlMapTag               = "!!map"
	yamlSeqTag               = "!!seq"
	researchLogPropertiesKey = "properties"
)

// setResearchLogOptions holds the flags for `glx set research-log`. StatusSet
// and ConclusionsSet record whether the flag was given at all, so that an
// explicit empty value ("remove it") is told apart from "leave it alone".
type setResearchLogOptions struct {
	ArchivePath  string
	SkipValidate bool
	DryRun       bool

	ID              string
	Status          string
	StatusSet       bool
	Conclusions     string
	ConclusionsSet  bool
	Properties      []string
	UnsetProperties []string
	Notes           []string
}

// setResearchLogChange is the validated edit: what to write, and a short
// description of each changed field for the progress line.
type setResearchLogChange struct {
	opts    *setResearchLogOptions
	setKeys map[string]string
	unset   []string
	changed []string
}

// setResearchLog changes fields of an existing research log in place. Only
// the file that holds the log is rewritten; every other file is untouched.
// The edit is made at the YAML node level so the file keeps its quoting, key
// order, comments and indentation, falling back to re-serializing the
// fragment for a file shape the node edit does not handle.
func setResearchLog(io *IOStreams, opts *setResearchLogOptions) error {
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

	existing, ok := archive.ResearchLogs[opts.ID]
	if !ok {
		return fmt.Errorf("%w: %s %q", ErrAddRefNotFound, glxlib.EntityTypeResearchLogs, opts.ID)
	}
	change, err := buildSetResearchLogChange(archive, existing, opts)
	if err != nil {
		return err
	}
	updated := change.apply(existing)

	if !opts.SkipValidate {
		partial := &glxlib.GLXFile{ResearchLogs: map[string]*glxlib.ResearchLog{opts.ID: updated}}
		if err := runWholeArchiveValidate(archive, partial); err != nil {
			return err
		}
	}

	relPath, fragment, oldData, err := findResearchLogFile(files, opts.ID)
	if err != nil {
		return err
	}
	fragment.ResearchLogs[opts.ID] = change.apply(fragment.ResearchLogs[opts.ID])
	serializer := createSerializer(false, "  ")
	newData, ok := setResearchLogPreservingLayout(serializer, oldData, change, fragment)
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

	io.Printf("Setting %s: %s (%s; %s)\n", glxlib.EntityTypeResearchLogs.Singular(), opts.ID,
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

// buildSetResearchLogChange validates the flags against the archive and the
// log as it stands, and returns the edit to make.
func buildSetResearchLogChange(archive *glxlib.GLXFile, existing *glxlib.ResearchLog, opts *setResearchLogOptions) (*setResearchLogChange, error) {
	change := &setResearchLogChange{opts: opts, setKeys: map[string]string{}}
	if opts.StatusSet {
		if err := validateVocabKey(archive, glxlib.VocabResearchLogStatusTypes, opts.Status); err != nil {
			return nil, err
		}
		change.changed = append(change.changed, "status")
	}
	if opts.ConclusionsSet {
		change.changed = append(change.changed, "conclusions")
	}
	for _, flag := range opts.Properties {
		key, value, err := parsePropertyFlag(flag)
		if err != nil {
			return nil, err
		}
		if _, seen := change.setKeys[key]; seen {
			return nil, fmt.Errorf("%w: %s", ErrAddPropertyRepeated, key)
		}
		change.setKeys[key] = value
		change.changed = append(change.changed, "properties."+key)
	}
	for _, key := range opts.UnsetProperties {
		key = strings.TrimSpace(key)
		if _, setToo := change.setKeys[key]; setToo {
			return nil, fmt.Errorf("%w: %s", ErrSetPropertySetAndUnset, key)
		}
		if _, has := existing.Properties[key]; !has {
			return nil, fmt.Errorf("%w: %s", ErrSetPropertyNotSet, key)
		}
		if slices.Contains(change.unset, key) {
			return nil, fmt.Errorf("%w: %s", ErrAddPropertyRepeated, key)
		}
		change.unset = append(change.unset, key)
		change.changed = append(change.changed, "-properties."+key)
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

// isBlank reports whether a flag value holds nothing but whitespace.
func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

// apply returns a copy of log with the change made. The input is not
// mutated, so the loaded archive keeps matching what is on disk.
func (c *setResearchLogChange) apply(log *glxlib.ResearchLog) *glxlib.ResearchLog {
	updated := *log
	if c.opts.StatusSet {
		updated.Status = c.opts.Status
	}
	if c.opts.ConclusionsSet {
		updated.Conclusions = strings.TrimSpace(c.opts.Conclusions)
	}
	if len(c.setKeys) > 0 || len(c.unset) > 0 {
		props := maps.Clone(log.Properties)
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
		updated.Notes = append(slices.Clone(log.Notes), c.opts.Notes...)
	}

	return &updated
}

// findResearchLogFile returns the one archive file that defines the research
// log, its parsed fragment and its bytes. A log defined in no file, or in
// more than one, is an error.
func findResearchLogFile(files map[string][]byte, logID string) (string, *glxlib.GLXFile, []byte, error) {
	return findEntityFile(files, glxlib.EntityTypeResearchLogs, logID, ErrAddSearchLogAmbiguous,
		func(frag *glxlib.GLXFile) bool {
			_, ok := frag.ResearchLogs[logID]

			return ok
		})
}

// findEntityFile returns the one archive file whose fragment defines the
// entity (has reports whether a fragment does), the parsed fragment and its
// bytes. An entity defined in no file is ErrAddRefNotFound; one defined in
// more than one file is the ambiguous error.
func findEntityFile(files map[string][]byte, entityType glxlib.EntityType, id string, ambiguous error,
	has func(*glxlib.GLXFile) bool,
) (string, *glxlib.GLXFile, []byte, error) {
	serializer := createSerializer(false, "  ")
	relPaths := slices.Sorted(maps.Keys(files))

	var (
		found    []string
		fragment *glxlib.GLXFile
		oldData  []byte
	)
	for _, relPath := range relPaths {
		data := files[relPath]
		frag, err := serializer.DeserializeSingleFileBytes(data)
		if err != nil {
			return "", nil, nil, fmt.Errorf("failed to parse %s: %w", relPath, err)
		}
		if !has(frag) {
			continue
		}
		found = append(found, relPath)
		fragment, oldData = frag, data
	}
	switch len(found) {
	case 0:
		return "", nil, nil, fmt.Errorf("%w: %s %q", ErrAddRefNotFound, entityType, id)
	case 1:
		return found[0], fragment, oldData, nil
	default:
		return "", nil, nil, fmt.Errorf("%w: %q is defined in %s", ambiguous, id, strings.Join(found, ", "))
	}
}

// setResearchLogPreservingLayout makes the change at the YAML node level and
// returns the new file bytes. The result is re-read and compared with the
// whole expected fragment; any difference (an alias, a flow-style mapping, a
// shape the edit does not handle) reports ok=false so the caller falls back
// to re-serializing the fragment.
func setResearchLogPreservingLayout(serializer *glxlib.DefaultSerializer, data []byte, change *setResearchLogChange, want *glxlib.GLXFile) ([]byte, bool) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, false
	}
	logs := mappingValue(doc.Content[0], string(glxlib.EntityTypeResearchLogs))
	logNode := mappingValue(logs, change.opts.ID)
	if logNode == nil || logNode.Kind != yaml.MappingNode || logNode.Style&yaml.FlowStyle != 0 {
		return nil, false
	}

	if change.opts.StatusSet {
		setMappingScalar(logNode, "status", change.opts.Status)
	}
	if change.opts.ConclusionsSet {
		setMappingScalar(logNode, "conclusions", strings.TrimSpace(change.opts.Conclusions))
	}
	if len(change.setKeys) > 0 || len(change.unset) > 0 {
		if !editPropertiesNode(logNode, change.setKeys, change.unset) {
			return nil, false
		}
	}
	for _, note := range change.opts.Notes {
		if !appendNoteNode(logNode, note) {
			return nil, false
		}
	}

	return encodeEditedYAML(serializer, data, &doc, want)
}

// encodeEditedYAML encodes a document edited at the node level with the
// original file's indentation and line endings, and re-reads it: ok=false
// unless the result parses to exactly the expected fragment, so a caller can
// fall back to re-serializing the fragment. When the edit changes no value the
// original bytes are returned, because encoding alone would drop blank lines
// and rewrap folded text.
func encodeEditedYAML(serializer *glxlib.DefaultSerializer, data []byte, doc *yaml.Node, want *glxlib.GLXFile) ([]byte, bool) {
	if original, err := serializer.DeserializeSingleFileBytes(data); err == nil && reflect.DeepEqual(original, want) {
		return data, true
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(detectYAMLIndent(data))
	if err := enc.Encode(doc); err != nil {
		return nil, false
	}
	if err := enc.Close(); err != nil {
		return nil, false
	}
	out := buf.Bytes()
	if bytes.Contains(data, []byte("\r\n")) {
		out = bytes.ReplaceAll(out, []byte("\n"), []byte("\r\n"))
	}

	check, err := serializer.DeserializeSingleFileBytes(out)
	if err != nil || !reflect.DeepEqual(check, want) {
		return nil, false
	}

	return out, true
}

// setMappingScalar sets key to a string scalar in a block mapping, replacing
// the existing value in place (so the key keeps its position) or appending
// the key. An existing string scalar that already holds the value is left
// untouched, and a replaced scalar keeps its quoting style and comments. An
// empty value removes the key.
func setMappingScalar(mapping *yaml.Node, key, value string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		if value == "" {
			mapping.Content = slices.Delete(mapping.Content, i, i+2)

			return
		}
		old := mapping.Content[i+1]
		if old.Kind == yaml.ScalarNode && old.ShortTag() == yamlStringTag && old.Value == value {
			return
		}
		replacement := &yaml.Node{Kind: yaml.ScalarNode, Tag: yamlStringTag, Value: value}
		if old.Kind == yaml.ScalarNode {
			replacement.Style = old.Style &^ yaml.TaggedStyle
			replacement.HeadComment, replacement.LineComment, replacement.FootComment = old.HeadComment, old.LineComment, old.FootComment
		}
		mapping.Content[i+1] = replacement

		return
	}
	if value == "" {
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: yamlStringTag, Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: yamlStringTag, Value: value})
}

// editPropertiesNode sets and removes keys in the log's properties mapping,
// creating it when absent and dropping it when the last key goes. Keys are
// set in sorted order so the result does not depend on map iteration.
// Reports false for a properties value that is not a block mapping.
func editPropertiesNode(logNode *yaml.Node, set map[string]string, unset []string) bool {
	props := mappingValue(logNode, researchLogPropertiesKey)
	if props == nil {
		props = &yaml.Node{Kind: yaml.MappingNode, Tag: yamlMapTag}
		logNode.Content = append(logNode.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: yamlStringTag, Value: researchLogPropertiesKey}, props)
	}
	if props.Kind != yaml.MappingNode || props.Style&yaml.FlowStyle != 0 {
		return false
	}
	for _, key := range slices.Sorted(maps.Keys(set)) {
		setMappingScalar(props, key, set[key])
	}
	for _, key := range unset {
		setMappingScalar(props, key, "")
	}
	if len(props.Content) == 0 {
		setMappingScalar(logNode, researchLogPropertiesKey, "")
	}

	return true
}

// appendNoteNode appends one note to the log's notes, which may be absent, a
// single string, or a block sequence. A single string becomes a sequence of
// the old note and the new one. Reports false for any other shape.
func appendNoteNode(logNode *yaml.Node, note string) bool {
	item := &yaml.Node{Kind: yaml.ScalarNode, Tag: yamlStringTag, Value: note}
	for i := 0; i+1 < len(logNode.Content); i += 2 {
		if logNode.Content[i].Value != "notes" {
			continue
		}
		value := logNode.Content[i+1]
		switch {
		case value.Kind == yaml.ScalarNode:
			logNode.Content[i+1] = &yaml.Node{Kind: yaml.SequenceNode, Tag: yamlSeqTag, Content: []*yaml.Node{value, item}}

			return true
		case value.Kind == yaml.SequenceNode && value.Style&yaml.FlowStyle == 0:
			value.Content = append(value.Content, item)

			return true
		default:
			return false
		}
	}

	return appendToSequence(logNode, "notes", item)
}

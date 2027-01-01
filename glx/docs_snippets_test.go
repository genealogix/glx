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
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// docsNotChecked are the parts of docs/ whose YAML is not a description of the
// current format: generated CLI pages, historical decisions, and RFCs, which
// show fields that do not exist yet.
var docsNotChecked = map[string]bool{
	"cli":         true,
	"decisions":   true,
	"gedcom-spec": true,
	"rfcs":        true,
}

// snippetException identifies a YAML block by its file and one of its lines.
type snippetException struct{ file, line string }

// notArchiveSnippets lists the YAML blocks that are deliberately not complete
// GLX, each identified by its file and a line that valid blocks there lack. Every
// other block must validate, so a new excerpt fails until it is listed here.
var notArchiveSnippets = []snippetException{
	{"examples/assertion-workflow/README.md", "source-nyc-birth-records: # the birth certificate"},
	{"examples/westeros/README.md", "# From person-eddard-stark.glx"},
	{"examples/westeros/README.md", "# From event-red-wedding.glx"},
	{"guides/git-workflow.md", "name: Validate archive"},                            // GitHub Actions workflow
	{"guides/git-workflow.md", "<<<<<<< HEAD"},                                      // unresolved merge conflict
	{"guides/hands-on-cli-guide.md", "census:"},                                     // glx census add templates
	{"guides/migration-from-gedcom.md", `value: "Dr. John \"Jack\" von Smith Jr."`}, // one person's name
}

// notEntitySnippets lists the YAML blocks in specification/ that are neither
// valid GLX nor part of one entity: blocks that repeat a key
// to show alternatives, and a fragment of another entity.
var notEntitySnippets = []snippetException{
	{"2-core-concepts.md", "# Precise dates on an event"},
	{"2-core-concepts.md", "# Gregorian dates (default — no prefix)"},
	{"4-entity-types/assertion.md", "# Asserting about a person"},
	{"4-entity-types/assertion.md", "# Person's temporal property"},
	{"4-entity-types/assertion.md", "# High confidence but not yet verified"},
	{"4-entity-types/media.md", "# ✅ Good: Relative path from archive root"},
	{"4-entity-types/media.md", "# Cloud storage"},
	{"4-entity-types/source.md", "# Personal author"},
}

var (
	yamlFenceOpen  = regexp.MustCompile("^\\s*```(?:yaml|yml|glx)\\b")
	yamlFenceClose = regexp.MustCompile("^\\s*```\\s*$")
)

type docSnippet struct {
	line int
	body string
}

// yamlSnippets returns the YAML-tagged fenced blocks of a markdown document,
// each with the 1-based line of its opening fence.
func yamlSnippets(markdown string) []docSnippet {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	var snippets []docSnippet
	open := 0
	for i, line := range lines {
		switch {
		case open == 0 && yamlFenceOpen.MatchString(line):
			open = i + 1
		case open > 0 && yamlFenceClose.MatchString(line):
			snippets = append(snippets, docSnippet{line: open, body: strings.Join(lines[open:i], "\n") + "\n"})
			open = 0
		}
	}

	return snippets
}

// exceptionIndex returns the index of the entry that covers a block, or -1.
func exceptionIndex(exceptions []snippetException, file, body string) int {
	for i, entry := range exceptions {
		if entry.file != file {
			continue
		}
		for line := range strings.Lines(body) {
			if strings.TrimSpace(line) == entry.line {
				return i
			}
		}
	}

	return -1
}

// TestDocsYAMLSnippets runs `glx validate` over every YAML block in the
// hand-written pages under docs/, so an example cannot drift from the schema
// (#300). Like validating any single file, it does not check cross-references.
func TestDocsYAMLSnippets(t *testing.T) {
	checkYAMLSnippets(t, "docs", docsNotChecked, notArchiveSnippets, validateArchiveSnippet)
}

// TestSpecYAMLSnippets does the same for specification/, where a block may also
// show part of one entity.
func TestSpecYAMLSnippets(t *testing.T) {
	notChecked := map[string]bool{"node_modules": true}
	checkYAMLSnippets(t, "specification", notChecked, notEntitySnippets, validateSpecSnippet)
}

// checkYAMLSnippets validates every YAML block in the markdown files under a
// top-level directory of the repository, except the listed ones.
func checkYAMLSnippets(
	t *testing.T, dir string, notChecked map[string]bool, exceptions []snippetException,
	validate func(t *testing.T, file, body string) error,
) {
	t.Helper()
	root := filepath.Join("..", dir)
	used := make([]bool, len(exceptions))
	checked := 0

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if notChecked[rel] {
				return filepath.SkipDir
			}

			return nil
		}
		if filepath.Ext(path) != ".md" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		for _, snippet := range yamlSnippets(string(data)) {
			if i := exceptionIndex(exceptions, rel, snippet.body); i >= 0 {
				used[i] = true

				continue
			}
			checked++
			t.Run(fmt.Sprintf("%s:%d", rel, snippet.line), func(t *testing.T) {
				if err := validate(t, rel, snippet.body); err != nil {
					t.Errorf("%s/%s:%d does not validate: %v", dir, rel, snippet.line, err)
				}
			})
		}

		return nil
	})
	require.NoError(t, err)
	require.NotZero(t, checked, "no YAML blocks found under %s/", dir)
	for i, entry := range exceptions {
		require.True(t, used[i], "exception matches no block, remove it: %+v", entry)
	}
}

// validateArchiveSnippet runs `glx validate` on a block saved as a file.
func validateArchiveSnippet(t *testing.T, _, body string) error {
	t.Helper()
	file := filepath.Join(t.TempDir(), "snippet.glx")
	require.NoError(t, os.WriteFile(file, []byte(body), 0o600))
	streams, out, errOut := TestIOStreams()
	if err := validatePaths(streams, []string{file}); err != nil {
		return fmt.Errorf("%w\n%s%s", err, out, errOut)
	}

	return nil
}

// missingFromExcerpt matches the errors for required fields that an excerpt of
// an entity leaves out. Required fields of nested objects are still checked.
var missingFromExcerpt = regexp.MustCompile(`^/\w+/stdin: (?:missing propert|'(?:allOf|anyOf)' failed)`)

// validateSpecSnippet accepts a block that is valid GLX, or one that is part of
// the entity its page describes. Pages that describe no single entity show
// excerpts of a person.
func validateSpecSnippet(t *testing.T, file, body string) error {
	t.Helper()
	archiveErr := validateArchiveSnippet(t, file, body)
	if archiveErr == nil {
		return nil
	}
	entityType := strings.TrimSuffix(filepath.Base(file), ".md")
	if _, ok := collectionForEntityType(entityType); !ok {
		entityType = "person"
	}
	issues, err := validateEntitySnippet(entityType, []byte(body))
	if err != nil {
		return err
	}
	issues = slices.DeleteFunc(issues, missingFromExcerpt.MatchString)
	if len(issues) > 0 {
		return fmt.Errorf("%w\nor as part of a %s:\n%s", archiveErr, entityType, strings.Join(issues, "\n"))
	}

	return nil
}

func TestValidateSpecSnippet(t *testing.T) {
	tests := []struct {
		name, file, body string
		valid            bool
	}{
		{"archive", "2-core-concepts.md", "persons:\n  person-a: {}\n", true},
		{"excerpt without required fields", "4-entity-types/event.md", "date: \"1850\"\n", true},
		{"excerpt with unknown field", "4-entity-types/event.md", "dates: \"1850\"\n", false},
		{"excerpt with wrong type", "4-entity-types/event.md", "participants: person-a\n", false},
		{"nested object without required field", "4-entity-types/event.md", "participants:\n  - role: witness\n", false},
		{"archive with incomplete entity", "4-entity-types/event.md", "events:\n  event-a:\n    type: birth\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSpecSnippet(t, tt.file, tt.body)
			require.Equal(t, tt.valid, err == nil, "%v", err)
		})
	}
}

func TestYAMLSnippets(t *testing.T) {
	markdown := "text\r\n```yaml\r\na: 1\r\n```\r\n```bash\r\nglx init\r\n```\r\n  ```yml\r\n  b: 2\r\n  ```\r\n"

	require.Equal(t, []docSnippet{
		{line: 2, body: "a: 1\n"},
		{line: 8, body: "  b: 2\n"},
	}, yamlSnippets(markdown))
}

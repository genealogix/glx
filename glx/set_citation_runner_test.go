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
	"reflect"
	"strings"
	"testing"

	glxlib "github.com/genealogix/glx/go-glx"
)

const setTestCitation = `citations:
  cit-x:
    # the 1851 return
    source: src-a
    properties:
      accessed: "2026-12-05"
      locator: vol. 1, p. 232
      text_from_source: 'Full name of husband: Daniel Lane. Residence: Sauk Co.'
      url: https://example.org/img/45638
      external_ids:
        - value: "45638"
          type: example
    notes: first
`

const setTestCitationSources = `sources:
  src-a:
    title: Register A
  src-b:
    title: Register B
repositories:
  repo-x:
    name: County Clerk
`

func setCitationTestArchive(t *testing.T) string {
	t.Helper()
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "sources/sources.glx", setTestCitationSources)
	writeAddTestFile(t, dir, "citations/cit-x.glx", setTestCitation)

	return dir
}

func readSetCitationFile(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "citations", "cit-x.glx"))
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestSetCitation_ChangesOnlyTheNamedField(t *testing.T) {
	dir := setCitationTestArchive(t)
	io, out, _ := TestIOStreams()

	err := setCitation(io, &setCitationOptions{
		ArchivePath: dir, ID: "cit-x",
		Properties: map[string]string{"text_from_source": "Full name of husband: Danil Lane. Residence: Sauk Co."},
	})
	if err != nil {
		t.Fatalf("setCitation: %v", err)
	}
	if got := trailingLine(out.String()); got != "cit-x" {
		t.Errorf("trailing stdout line: got %q, want cit-x", got)
	}

	// Exactly one line changes, and it keeps its single quotes.
	want := strings.Replace(setTestCitation, "Daniel Lane", "Danil Lane", 1)
	if got := readSetCitationFile(t, dir); got != want {
		t.Errorf("file:\n%s\nwant:\n%s", got, want)
	}
	cit := readBackArchive(t, dir).Citations["cit-x"]
	if cit.Properties["url"] != "https://example.org/img/45638" || cit.Properties["accessed"] != "2026-12-05" {
		t.Errorf("other properties lost: %v", cit.Properties)
	}
	if _, ok := cit.Properties["external_ids"]; !ok {
		t.Errorf("external_ids lost: %v", cit.Properties)
	}
}

func TestSetCitation_SameValueLeavesFileByteIdentical(t *testing.T) {
	dir := setCitationTestArchive(t)
	io, _, _ := TestIOStreams()

	err := setCitation(io, &setCitationOptions{
		ArchivePath: dir, ID: "cit-x",
		Properties: map[string]string{
			"text_from_source": "Full name of husband: Daniel Lane. Residence: Sauk Co.",
			"accessed":         "2026-12-05",
		},
	})
	if err != nil {
		t.Fatalf("setCitation: %v", err)
	}
	if got := readSetCitationFile(t, dir); got != setTestCitation {
		t.Errorf("an unchanged value rewrote the file:\n%s", got)
	}
}

func TestSetCitation_EveryField(t *testing.T) {
	dir := setCitationTestArchive(t)
	io, _, _ := TestIOStreams()

	err := setCitation(io, &setCitationOptions{
		ArchivePath: dir, ID: "cit-x",
		Source: "src-b", SourceSet: true,
		Repository: "repo-x", RepositorySet: true,
		Properties: map[string]string{
			"locator":     "vol. 1, p. 233",
			"url":         "",
			"accessed":    "2026-12-06",
			"source_date": "1851-05-21",
		},
		Notes: []string{"second", "third"},
	})
	if err != nil {
		t.Fatalf("setCitation: %v", err)
	}
	cit := readBackArchive(t, dir).Citations["cit-x"]
	if cit.SourceID != "src-b" || cit.RepositoryID != "repo-x" {
		t.Errorf("source/repository: %+v", cit)
	}
	for key, want := range map[string]any{"locator": "vol. 1, p. 233", "accessed": "2026-12-06", "source_date": "1851-05-21"} {
		if cit.Properties[key] != want {
			t.Errorf("%s: got %v, want %v", key, cit.Properties[key], want)
		}
	}
	if _, ok := cit.Properties["url"]; ok {
		t.Errorf(`--url "" should remove the url: %v`, cit.Properties)
	}
	if !strings.HasPrefix(cit.Properties["text_from_source"].(string), "Full name of husband: Daniel") {
		t.Errorf("text_from_source changed: %v", cit.Properties["text_from_source"])
	}
	if !reflect.DeepEqual([]string(cit.Notes), []string{"first", "second", "third"}) {
		t.Errorf("notes: got %v", cit.Notes)
	}
	body := readSetCitationFile(t, dir)
	if !strings.Contains(body, "# the 1851 return") {
		t.Errorf("file lost its comment:\n%s", body)
	}

	// --repository "" removes the override again.
	if err := setCitation(io, &setCitationOptions{ArchivePath: dir, ID: "cit-x", RepositorySet: true}); err != nil {
		t.Fatalf("setCitation: %v", err)
	}
	if got := readBackArchive(t, dir).Citations["cit-x"].RepositoryID; got != "" {
		t.Errorf("repository not removed: %q", got)
	}
}

func TestSetCitation_CitationInSharedFileLeavesOthers(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "sources/sources.glx", setTestCitationSources)
	writeAddTestFile(t, dir, "citations/shared.glx",
		"citations:\n  cit-a:\n    source: src-a\n    properties:\n      locator: p. 1\n  cit-b:\n    source: src-a\n    properties:\n      locator: p. 2\n")
	io, _, _ := TestIOStreams()

	if err := setCitation(io, &setCitationOptions{ArchivePath: dir, ID: "cit-a", Properties: map[string]string{"locator": "p. 3"}}); err != nil {
		t.Fatalf("setCitation: %v", err)
	}
	cits := readBackArchive(t, dir).Citations
	if cits["cit-a"].Properties["locator"] != "p. 3" || cits["cit-b"].Properties["locator"] != "p. 2" {
		t.Errorf("citations: a=%v b=%v", cits["cit-a"].Properties, cits["cit-b"].Properties)
	}
}

func TestSetCitation_FlowStyleFallsBackToSerializer(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "sources/sources.glx", setTestCitationSources)
	writeAddTestFile(t, dir, "citations/cit-x.glx", "citations:\n  cit-x: {source: src-a, properties: {locator: p. 1}}\n")
	io, _, _ := TestIOStreams()

	if err := setCitation(io, &setCitationOptions{ArchivePath: dir, ID: "cit-x", Properties: map[string]string{"url": "https://example.org"}}); err != nil {
		t.Fatalf("setCitation: %v", err)
	}
	cit := readBackArchive(t, dir).Citations["cit-x"]
	want := map[string]any{"locator": "p. 1", "url": "https://example.org"}
	if cit.SourceID != "src-a" || !reflect.DeepEqual(cit.Properties, want) {
		t.Errorf("citation: %+v", cit)
	}
}

func TestSetCitation_Rejections(t *testing.T) {
	dir := setCitationTestArchive(t)

	cases := []struct {
		name string
		opts setCitationOptions
		want error
	}{
		{"no id", setCitationOptions{Notes: []string{"n"}}, ErrSetIDRequired},
		{"unknown citation", setCitationOptions{ID: "cit-nope", Notes: []string{"n"}}, ErrAddRefNotFound},
		{"nothing to change", setCitationOptions{ID: "cit-x"}, ErrSetNothingToChange},
		{"empty properties map", setCitationOptions{ID: "cit-x", Properties: map[string]string{}}, ErrSetNothingToChange},
		{"remove source", setCitationOptions{ID: "cit-x", SourceSet: true}, ErrAddCitationSourceRequired},
		{"unknown source", setCitationOptions{ID: "cit-x", Source: "src-nope", SourceSet: true}, ErrAddRefNotFound},
		{"unknown repository", setCitationOptions{ID: "cit-x", Repository: "repo-nope", RepositorySet: true}, ErrAddRefNotFound},
		{"remove absent repository", setCitationOptions{ID: "cit-x", RepositorySet: true}, ErrSetFieldNotSet},
		{"remove absent property", setCitationOptions{ID: "cit-x", Properties: map[string]string{"source_date": ""}}, ErrSetFieldNotSet},
		{"blank value counts as removal", setCitationOptions{ID: "cit-x", Properties: map[string]string{"source_date": " "}}, ErrSetFieldNotSet},
		{"blank note", setCitationOptions{ID: "cit-x", Notes: []string{""}}, ErrSetNoteBlank},
		{"bad accessed", setCitationOptions{ID: "cit-x", Properties: map[string]string{"accessed": "not a date"}}, ErrAddDateInvalid},
		{"bad source date", setCitationOptions{ID: "cit-x", Properties: map[string]string{"source_date": "31 Febtober"}}, ErrAddDateInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			io, _, _ := TestIOStreams()
			tc.opts.ArchivePath = dir
			if err := setCitation(io, &tc.opts); !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
		})
	}
	if got := readSetCitationFile(t, dir); got != setTestCitation {
		t.Errorf("a rejected set modified the file:\n%s", got)
	}
}

func TestSetCitation_DryRunWritesNothing(t *testing.T) {
	dir := setCitationTestArchive(t)
	io, out, _ := TestIOStreams()

	if err := setCitation(io, &setCitationOptions{ArchivePath: dir, ID: "cit-x", Properties: map[string]string{"locator": "p. 9"}, DryRun: true}); err != nil {
		t.Fatalf("setCitation: %v", err)
	}
	if !strings.Contains(out.String(), "dry run") || trailingLine(out.String()) != "cit-x" {
		t.Errorf("dry-run output: %q", out.String())
	}
	if got := readSetCitationFile(t, dir); got != setTestCitation {
		t.Errorf("dry run modified the file:\n%s", got)
	}
}

func TestFindEntityFile_AmbiguousCitation(t *testing.T) {
	files := map[string][]byte{
		"a.glx": []byte("citations:\n  cit-x:\n    source: s\n"),
		"b.glx": []byte("citations:\n  cit-x:\n    source: s\n"),
	}
	has := func(frag *glxlib.GLXFile) bool {
		_, ok := frag.Citations["cit-x"]

		return ok
	}
	_, _, _, err := findEntityFile(files, glxlib.EntityTypeCitations, "cit-x", ErrSetEntityAmbiguous, has)
	if !errors.Is(err, ErrSetEntityAmbiguous) {
		t.Errorf("got %v, want ErrSetEntityAmbiguous", err)
	}
}

func TestSetCitation_CobraWrapperReadsChangedFlags(t *testing.T) {
	dir := setCitationTestArchive(t)
	setCitationOpts = setCitationOptions{}
	t.Cleanup(func() { setCitationOpts = setCitationOptions{} })
	cmd := setCitationCmd
	for name, value := range map[string]string{"archive": dir, "url": "", "locator": "p. 7"} {
		if err := cmd.Flags().Set(name, value); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, name := range []string{"archive", "url", "locator"} {
			cmd.Flags().Lookup(name).Changed = false
		}
	})
	if err := runSetCitation(cmd, []string{"cit-x"}); err != nil {
		t.Fatalf("runSetCitation: %v", err)
	}
	cit := readBackArchive(t, dir).Citations["cit-x"]
	if _, ok := cit.Properties["url"]; ok || cit.Properties["locator"] != "p. 7" {
		t.Errorf(`--url "" should remove the url and --locator set the locator: %v`, cit.Properties)
	}
	if cit.Properties["text_from_source"] == nil {
		t.Errorf("an unnamed flag changed the citation: %v", cit.Properties)
	}
}

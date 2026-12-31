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
)

const setTestLog = `research_logs:
  rl-x:
    # the investigation
    objective: "Locate John Doe"
    status: open
    searches:
      - collection: 1850 census
        result: not_found
    properties:
      keep: this
`

func readSetTestFile(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "research_logs", "rl-x.glx"))
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestSetResearchLog_ChangesOnlyTheNamedFields(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "research_logs/rl-x.glx", setTestLog)
	io, out, _ := TestIOStreams()

	err := setResearchLog(io, &setResearchLogOptions{
		ArchivePath: dir, ID: "rl-x",
		Status: "complete", StatusSet: true,
		Conclusions: "Absent from the 1850 census", ConclusionsSet: true,
		Properties: []string{"recheck_after=2027-06"},
		Notes:      []string{"index still growing"},
	})
	if err != nil {
		t.Fatalf("setResearchLog: %v", err)
	}
	if got := trailingLine(out.String()); got != "rl-x" {
		t.Errorf("trailing stdout line: got %q, want rl-x", got)
	}

	log := readBackArchive(t, dir).ResearchLogs["rl-x"]
	if log.Status != "complete" || log.Conclusions != "Absent from the 1850 census" {
		t.Errorf("status/conclusions: %+v", log)
	}
	wantProps := map[string]any{"keep": "this", "recheck_after": "2027-06"}
	if !reflect.DeepEqual(log.Properties, wantProps) {
		t.Errorf("properties: got %v, want %v", log.Properties, wantProps)
	}
	if len(log.Searches) != 1 || log.Searches[0].Result != "not_found" {
		t.Errorf("searches changed: %+v", log.Searches)
	}
	if len(log.Notes) != 1 || log.Notes[0] != "index still growing" {
		t.Errorf("notes: %v", log.Notes)
	}

	// The node-level edit keeps the comment, the quoting and the key order.
	body := readSetTestFile(t, dir)
	for _, want := range []string{"# the investigation", `objective: "Locate John Doe"`, "status: complete"} {
		if !strings.Contains(body, want) {
			t.Errorf("file lost %q:\n%s", want, body)
		}
	}
	if strings.Index(body, "status:") > strings.Index(body, "searches:") {
		t.Errorf("status moved after searches:\n%s", body)
	}
}

func TestSetResearchLog_KeepsCommentOnTheChangedLine(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "research_logs/rl-x.glx", strings.Replace(setTestLog, "status: open", "status: open # since May", 1))
	io, _, _ := TestIOStreams()

	if err := setResearchLog(io, &setResearchLogOptions{ArchivePath: dir, ID: "rl-x", Status: "blocked", StatusSet: true}); err != nil {
		t.Fatalf("setResearchLog: %v", err)
	}
	if body := readSetTestFile(t, dir); !strings.Contains(body, "status: blocked # since May") {
		t.Errorf("comment on the changed line lost:\n%s", body)
	}
}

func TestSetResearchLog_SameValueKeepsBlankLinesAndFolding(t *testing.T) {
	dir := initArchiveDir(t)
	content := "research_logs:\n  rl-x:\n    objective: >-\n      folded\n      text\n\n    status: open\n"
	writeAddTestFile(t, dir, "research_logs/rl-x.glx", content)
	io, _, _ := TestIOStreams()

	if err := setResearchLog(io, &setResearchLogOptions{ArchivePath: dir, ID: "rl-x", Status: "open", StatusSet: true}); err != nil {
		t.Fatalf("setResearchLog: %v", err)
	}
	if got := readSetTestFile(t, dir); got != content {
		t.Errorf("setting the current value rewrote the file:\n%s", got)
	}
}

func TestSetResearchLog_EmptyValuesRemoveFields(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "research_logs/rl-x.glx", setTestLog)
	io, _, _ := TestIOStreams()

	err := setResearchLog(io, &setResearchLogOptions{
		ArchivePath: dir, ID: "rl-x", StatusSet: true, UnsetProperties: []string{"keep"},
	})
	if err != nil {
		t.Fatalf("setResearchLog: %v", err)
	}
	log := readBackArchive(t, dir).ResearchLogs["rl-x"]
	if log.Status != "" || log.Properties != nil {
		t.Errorf("want status and properties removed, got %+v", log)
	}
	body := readSetTestFile(t, dir)
	if strings.Contains(body, "status:") || strings.Contains(body, "properties:") {
		t.Errorf("removed keys still in file:\n%s", body)
	}
}

func TestSetResearchLog_NoteOnAScalarNotesBecomesAList(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "research_logs/rl-x.glx", "research_logs:\n  rl-x:\n    objective: x\n    notes: first\n")
	io, _, _ := TestIOStreams()

	if err := setResearchLog(io, &setResearchLogOptions{ArchivePath: dir, ID: "rl-x", Notes: []string{"second"}}); err != nil {
		t.Fatalf("setResearchLog: %v", err)
	}
	log := readBackArchive(t, dir).ResearchLogs["rl-x"]
	if !reflect.DeepEqual([]string(log.Notes), []string{"first", "second"}) {
		t.Errorf("notes: got %v", log.Notes)
	}
}

func TestSetResearchLog_LogInSharedFileLeavesOthers(t *testing.T) {
	dir := initArchiveDir(t)
	shared := "research_logs:\n  rl-a:\n    objective: a\n  rl-b:\n    objective: b\n    status: open\n"
	writeAddTestFile(t, dir, "research_logs/shared.glx", shared)
	io, _, _ := TestIOStreams()

	if err := setResearchLog(io, &setResearchLogOptions{ArchivePath: dir, ID: "rl-a", Status: "blocked", StatusSet: true}); err != nil {
		t.Fatalf("setResearchLog: %v", err)
	}
	logs := readBackArchive(t, dir).ResearchLogs
	if logs["rl-a"].Status != "blocked" || logs["rl-b"].Status != "open" || logs["rl-b"].Objective != "b" {
		t.Errorf("logs: a=%+v b=%+v", logs["rl-a"], logs["rl-b"])
	}
}

func TestSetResearchLog_KeepsCRLF(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "research_logs/rl-x.glx", strings.ReplaceAll(setTestLog, "\n", "\r\n"))
	io, _, _ := TestIOStreams()

	if err := setResearchLog(io, &setResearchLogOptions{ArchivePath: dir, ID: "rl-x", Status: "complete", StatusSet: true}); err != nil {
		t.Fatalf("setResearchLog: %v", err)
	}
	body := readSetTestFile(t, dir)
	if strings.Count(body, "\n") != strings.Count(body, "\r\n") {
		t.Errorf("line endings mixed:\n%q", body)
	}
}

func TestSetResearchLog_FlowStyleFallsBackToSerializer(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "research_logs/rl-x.glx", "research_logs:\n  rl-x: {objective: x, status: open}\n")
	io, _, _ := TestIOStreams()

	if err := setResearchLog(io, &setResearchLogOptions{ArchivePath: dir, ID: "rl-x", Properties: []string{"k=v"}}); err != nil {
		t.Fatalf("setResearchLog: %v", err)
	}
	log := readBackArchive(t, dir).ResearchLogs["rl-x"]
	if log.Status != "open" || !reflect.DeepEqual(log.Properties, map[string]any{"k": "v"}) {
		t.Errorf("log: %+v", log)
	}
}

func TestSetResearchLog_Rejections(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "research_logs/rl-x.glx", setTestLog)

	cases := []struct {
		name string
		opts setResearchLogOptions
		want error
	}{
		{"no id", setResearchLogOptions{StatusSet: true}, ErrSetIDRequired},
		{"unknown log", setResearchLogOptions{ID: "rl-nope", StatusSet: true}, ErrAddRefNotFound},
		{"nothing to change", setResearchLogOptions{ID: "rl-x"}, ErrSetNothingToChange},
		{"bad status", setResearchLogOptions{ID: "rl-x", Status: "bogus", StatusSet: true}, ErrAddVocabKeyUnknown},
		{"bad property", setResearchLogOptions{ID: "rl-x", Properties: []string{"k"}}, ErrAddPropertyFormat},
		{"repeated property", setResearchLogOptions{ID: "rl-x", Properties: []string{"k=a", "k=b"}}, ErrAddPropertyRepeated},
		{"unset missing", setResearchLogOptions{ID: "rl-x", UnsetProperties: []string{"nope"}}, ErrSetPropertyNotSet},
		{"blank note", setResearchLogOptions{ID: "rl-x", Notes: []string{"ok", " "}}, ErrSetNoteBlank},
		{"set and unset", setResearchLogOptions{ID: "rl-x", Properties: []string{"keep=x"}, UnsetProperties: []string{"keep"}}, ErrSetPropertySetAndUnset},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			io, _, _ := TestIOStreams()
			tc.opts.ArchivePath = dir
			if err := setResearchLog(io, &tc.opts); !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
		})
	}
	if got := readSetTestFile(t, dir); got != setTestLog {
		t.Errorf("a rejected set modified the file:\n%s", got)
	}
}

func TestSetResearchLog_DryRunWritesNothing(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "research_logs/rl-x.glx", setTestLog)
	io, out, _ := TestIOStreams()

	if err := setResearchLog(io, &setResearchLogOptions{ArchivePath: dir, ID: "rl-x", Status: "complete", StatusSet: true, DryRun: true}); err != nil {
		t.Fatalf("setResearchLog: %v", err)
	}
	if !strings.Contains(out.String(), "dry run") || trailingLine(out.String()) != "rl-x" {
		t.Errorf("dry-run output: %q", out.String())
	}
	if got := readSetTestFile(t, dir); got != setTestLog {
		t.Errorf("dry run modified the file:\n%s", got)
	}
}

func TestFindResearchLogFile_Ambiguous(t *testing.T) {
	files := map[string][]byte{
		"a.glx": []byte("research_logs:\n  rl-x:\n    objective: a\n"),
		"b.glx": []byte("research_logs:\n  rl-x:\n    objective: b\n"),
	}
	if _, _, _, err := findResearchLogFile(files, "rl-x"); !errors.Is(err, ErrAddSearchLogAmbiguous) {
		t.Errorf("got %v, want ErrAddSearchLogAmbiguous", err)
	}
	if _, _, _, err := findResearchLogFile(files, "rl-y"); !errors.Is(err, ErrAddRefNotFound) {
		t.Errorf("got %v, want ErrAddRefNotFound", err)
	}
}

func TestSetResearchLog_CobraWrapperReadsChangedFlags(t *testing.T) {
	dir := initArchiveDir(t)
	writeAddTestFile(t, dir, "research_logs/rl-x.glx", setTestLog)
	setResearchLogOpts = setResearchLogOptions{}
	t.Cleanup(func() { setResearchLogOpts = setResearchLogOptions{} })
	cmd := setResearchLogCmd
	if err := cmd.Flags().Set("archive", dir); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Flags().Set("status", ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, name := range []string{"archive", "status"} {
			cmd.Flags().Lookup(name).Changed = false
		}
	})
	if err := runSetResearchLog(cmd, []string{"rl-x"}); err != nil {
		t.Fatalf("runSetResearchLog: %v", err)
	}
	if got := readBackArchive(t, dir).ResearchLogs["rl-x"].Status; got != "" {
		t.Errorf(`--status "" should remove the status, got %q`, got)
	}
}

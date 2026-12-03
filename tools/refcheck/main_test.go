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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The section from the skill's own worked example: an Added bullet (#681)
// and a Fixed bullet (#688, Fixes #687) about the same feature.
const beforeSection = `## [0.0.0-beta.13] - 2026-12-01

### Added

- glx households lists every household (#681)
- Cache warmer (#700)

### Removed

- Cache warmer (#701)

### Fixed

- glx households no longer skips boarders (#688, Fixes #687)
`

// A correct consolidation: the two households bullets fold into one carrying
// the union of their references, and the cache warmer pair (#700, #701)
// cancels out under Rule 1.
const goodAfter = `## [0.0.0-beta.13] - 2026-12-01

### Added

- glx households lists every household, boarders included (#681, #687, #688)
`

type fixture struct {
	dir, before, after string
}

func writeFixture(t *testing.T, before, after string) fixture {
	t.Helper()
	dir := t.TempDir()
	f := fixture{
		dir:    dir,
		before: filepath.Join(dir, "0.0.0-beta.13.md"),
		after:  filepath.Join(dir, "0.0.0-beta.13.md.proposed"),
	}
	if err := os.WriteFile(f.before, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.after, []byte(after), 0o600); err != nil {
		t.Fatal(err)
	}

	return f
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)

	return code, out.String(), errOut.String()
}

func TestExtract(t *testing.T) {
	got := extract("- a (#681)\n- b (#688, Fixes #687) (PR #456)\nsha 1a2b3c ed25519 #681 #681\n")
	want := map[string][]int{
		"#681": {1, 3},
		"#688": {2},
		"#687": {2},
		"#456": {2},
	}
	if len(got) != len(want) {
		t.Fatalf("extract: got %v, want %v", got, want)
	}
	for r, lines := range want {
		if !slices.Equal(got[r], lines) {
			t.Errorf("%s: got lines %v, want %v", r, got[r], lines)
		}
	}
}

func TestParseRefs(t *testing.T) {
	got, err := parseRefs([]string{"700", "#701 #700", " 0099 "})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"#0099", "#700", "#701"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for _, bad := range []string{"#", "PR#1", "12a", "#-3"} {
		if _, err := parseRefs([]string{bad}); err == nil {
			t.Errorf("parseRefs(%q): expected an error", bad)
		}
	}
}

func TestSortRefsIsNumeric(t *testing.T) {
	refs := []string{"#100", "#99", "#1000", "#9"}
	sortRefs(refs)
	if want := []string{"#9", "#99", "#100", "#1000"}; !slices.Equal(refs, want) {
		t.Errorf("got %v, want %v", refs, want)
	}
}

func TestRun_PassesWithDeclaredDrops(t *testing.T) {
	f := writeFixture(t, beforeSection, goodAfter)
	code, out, errOut := runCLI(t, f.before, f.after, "--drop", "700,701")
	if code != exitOK {
		t.Fatalf("exit %d, out:\n%s\nerr:\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "3/3 preserved, 0 invented, 2 dropped on purpose (#700, #701)") {
		t.Errorf("summary missing, got:\n%s", out)
	}
}

func TestRun_UndeclaredRemovalFails(t *testing.T) {
	// Without --drop, the self-canceling pair's references count as lost.
	f := writeFixture(t, beforeSection, goodAfter)
	code, out, _ := runCLI(t, f.before, f.after)
	if code != exitFailed {
		t.Fatalf("exit %d, want %d; out:\n%s", code, exitFailed, out)
	}
	for _, want := range []string{"DROPPED #700:", "DROPPED #701:", "3/5 preserved"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestRun_SwappedReferenceFailsBothWays(t *testing.T) {
	// #687 swapped for #689: one dropped, one invented.
	swapped := strings.Replace(goodAfter, "#687", "#689", 1)
	f := writeFixture(t, beforeSection, swapped)
	code, out, _ := runCLI(t, f.before, f.after, "--drop", "#700 #701")
	if code != exitFailed {
		t.Fatalf("exit %d, want %d; out:\n%s", code, exitFailed, out)
	}
	for _, want := range []string{
		"DROPPED #687: in " + f.before + " at line 14",
		"INVENTED #689: in " + f.after + " at line 5",
		"2/3 preserved, 1 invented",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestRun_ApprovedAddition(t *testing.T) {
	backfilled := strings.Replace(goodAfter, "#688)", "#688, #699)", 1)
	f := writeFixture(t, beforeSection, backfilled)
	code, out, _ := runCLI(t, f.before, f.after, "--drop", "700,701")
	if code != exitFailed || !strings.Contains(out, "INVENTED #699") {
		t.Fatalf("unapproved addition should fail; exit %d, out:\n%s", code, out)
	}
	code, out, _ = runCLI(t, f.before, f.after, "--drop", "700,701", "--add", "699")
	if code != exitOK {
		t.Fatalf("approved addition should pass; exit %d, out:\n%s", code, out)
	}
	if !strings.Contains(out, "1 approved addition(s) (#699)") {
		t.Errorf("summary lacks the approved addition:\n%s", out)
	}
}

func TestRun_DropStillPresentIsNoted(t *testing.T) {
	f := writeFixture(t, beforeSection, goodAfter+"- Cache warmer (#700)\n")
	code, out, _ := runCLI(t, f.before, f.after, "--drop", "700,701")
	if code != exitOK {
		t.Fatalf("exit %d; out:\n%s", code, out)
	}
	if !strings.Contains(out, "note: --drop #700 is still in") {
		t.Errorf("expected a note on the kept reference:\n%s", out)
	}
}

func TestRun_ApplyMovesOnlyOnPass(t *testing.T) {
	f := writeFixture(t, beforeSection, goodAfter)

	code, out, _ := runCLI(t, f.before, f.after, "--apply")
	if code != exitFailed || !strings.Contains(out, "Not applied") {
		t.Fatalf("exit %d; out:\n%s", code, out)
	}
	if got, _ := os.ReadFile(f.before); string(got) != beforeSection {
		t.Fatal("a failed check must leave <before.md> untouched")
	}
	if _, err := os.Stat(f.after); err != nil {
		t.Fatal("a failed check must keep <after.md> for the next attempt")
	}

	code, out, _ = runCLI(t, f.before, f.after, "--drop", "700,701", "--apply")
	if code != exitOK || !strings.Contains(out, "Applied:") {
		t.Fatalf("exit %d; out:\n%s", code, out)
	}
	if got, _ := os.ReadFile(f.before); string(got) != goodAfter {
		t.Errorf("<before.md> should now hold the rewrite, got:\n%s", got)
	}
	if _, err := os.Stat(f.after); !os.IsNotExist(err) {
		t.Errorf("<after.md> should be gone after --apply, stat err: %v", err)
	}
}

func TestRun_Misuse(t *testing.T) {
	f := writeFixture(t, beforeSection, goodAfter)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no args", nil, "usage:"},
		{"one arg", []string{f.before}, "usage:"},
		{"same file", []string{f.before, f.before}, "same file"},
		{"missing file", []string{f.before, filepath.Join(f.dir, "nope.md")}, "reading"},
		{"bad ref", []string{f.before, f.after, "--drop", "seven"}, "not a reference"},
		{"drop not in before", []string{f.before, f.after, "--drop", "702"}, "--drop #702: not in"},
		{"add already in before", []string{f.before, f.after, "--add", "681"}, "--add #681: already in"},
		{"unknown flag", []string{f.before, f.after, "--waive", "1"}, "unknown flag"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, _, errOut := runCLI(t, c.args...)
			if code != exitMisuse {
				t.Errorf("exit %d, want %d", code, exitMisuse)
			}
			if !strings.Contains(errOut, c.want) {
				t.Errorf("stderr lacks %q:\n%s", c.want, errOut)
			}
		})
	}
}

// TestRun_CommittedVersionFiles runs the check over each released section
// against an unchanged copy of itself: every reference must be preserved,
// so a regression in extraction shows up on real changelog text.
func TestRun_CommittedVersionFiles(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", ".changes", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, path := range files {
		if filepath.Base(path) == "header.tpl.md" {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f := writeFixture(t, string(data), string(data))
		code, out, errOut := runCLI(t, f.before, f.after)
		if code != exitOK {
			t.Errorf("%s: exit %d\n%s%s", path, code, out, errOut)
		}
		checked++
	}
	if checked == 0 {
		t.Skip("no committed version files found")
	}
}

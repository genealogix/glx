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

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// export was the only archive-taking command with a required positional, so
// the obvious invocation from inside an archive failed on argument count
// before any export ran (#1274). The archive now defaults to ".", matching
// stats / serve / validate / places.
func TestExport_DefaultsArchiveToCurrentDirectory(t *testing.T) {
	archive := copyExample(t, "basic-family")

	res := runGLX(t, archive, "export", "-f", "70", "-o", "out.ged")

	require.Equal(t, 0, res.exitCode, res.stdout+res.stderr)
	data, err := os.ReadFile(filepath.Join(archive, "out.ged"))
	require.NoError(t, err)
	assert.Contains(t, string(data), "0 HEAD")
	assert.Contains(t, string(data), "2 VERS 7.0")
}

// The default must not change what an explicit archive argument does: every
// invocation that worked before keeps working, and both spellings produce
// byte-identical output.
func TestExport_ExplicitArchiveMatchesDefault(t *testing.T) {
	archive := copyExample(t, "basic-family")

	implicit := runGLX(t, archive, "export", "-f", "70", "-o", "implicit.ged")
	require.Equal(t, 0, implicit.exitCode, implicit.stdout+implicit.stderr)

	explicit := runGLX(t, archive, "export", ".", "-f", "70", "-o", "explicit.ged")
	require.Equal(t, 0, explicit.exitCode, explicit.stdout+explicit.stderr)

	fromImplicit, err := os.ReadFile(filepath.Join(archive, "implicit.ged"))
	require.NoError(t, err)
	fromExplicit, err := os.ReadFile(filepath.Join(archive, "explicit.ged"))
	require.NoError(t, err)
	assert.Equal(t, string(fromImplicit), string(fromExplicit))
}

// A named archive one directory up still resolves relative to the cwd.
func TestExport_NamedArchiveFromParentDirectory(t *testing.T) {
	archive := copyExample(t, "basic-family")
	parent := filepath.Dir(archive)

	res := runGLX(t, parent, "export", filepath.Base(archive), "-f", "551", "-o", "family.ged")

	require.Equal(t, 0, res.exitCode, res.stdout+res.stderr)
	assert.FileExists(t, filepath.Join(parent, "family.ged"))
}

// --output is still required, and its absence is still reported as a missing
// flag rather than silently writing somewhere.
func TestExport_StillRequiresOutputFlag(t *testing.T) {
	archive := copyExample(t, "basic-family")

	res := runGLX(t, archive, "export", "-f", "70")

	assert.NotEqual(t, 0, res.exitCode)
	assert.Contains(t, res.stderr, `required flag(s) "output" not set`)
}

// Passing a second positional is a mistake worth reporting, not an argument
// the command quietly ignores.
func TestExport_RejectsSecondPositional(t *testing.T) {
	archive := copyExample(t, "basic-family")

	res := runGLX(t, archive, "export", ".", "extra", "-o", "out.ged")

	assert.NotEqual(t, 0, res.exitCode)
	assert.Contains(t, res.stderr, "accepts at most 1 arg(s), received 2")
	assert.NoFileExists(t, filepath.Join(archive, "out.ged"))
}

// join and split keep both positionals — an output path cannot default — but
// cobra's "accepts 2 arg(s), received 0" never said which argument was owed
// (#1274).
func TestJoinSplit_NameTheMissingPositional(t *testing.T) {
	dir := t.TempDir()

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"join with none", []string{"join"}, "glx join: missing required argument(s): <input-directory> <output-file>"},
		{"join with one", []string{"join", "family-archive"}, "glx join: missing required argument(s): <output-file>"},
		{"split with none", []string{"split"}, "glx split: missing required argument(s): <input-file> <output-directory>"},
		{"split with one", []string{"split", "family.glx"}, "glx split: missing required argument(s): <output-directory>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := runGLX(t, dir, tt.args...)

			assert.NotEqual(t, 0, res.exitCode)
			assert.Contains(t, res.stderr, tt.want)
		})
	}
}

// Too many positionals are named too, so the count in the message can be
// matched against the argument list the user typed.
func TestJoin_NamesPositionalsWhenTooMany(t *testing.T) {
	dir := t.TempDir()

	res := runGLX(t, dir, "join", "a", "b", "c")

	assert.NotEqual(t, 0, res.exitCode)
	assert.Contains(t, res.stderr, "glx join: too many arguments: accepts 2 (<input-directory> <output-file>), received 3")
}

// Evidence recorded as an event-subject assertion used to vanish on export:
// the exporter only indexed assertions whose subject was a person, so a birth
// or marriage date cited through `subject.event` produced a bare BIRT or MARR
// and the evidence chain was lost on the way out of GLX (#1269).
func TestExport_EventSubjectAssertionsCarrySOUR(t *testing.T) {
	for _, version := range []string{"70", "551"} {
		t.Run(version, func(t *testing.T) {
			archive := copyExample(t, "complete-family")
			out := filepath.Join(archive, "out.ged")

			res := runGLX(t, archive, "export", ".", "-f", version, "-o", out)
			require.Equal(t, 0, res.exitCode, res.stdout+res.stderr)

			data, err := os.ReadFile(out)
			require.NoError(t, err)
			ged := string(data)

			// John's birth date cites the parish register and the census; his
			// birth place cites the parish register again, so the parish page
			// is expected once, not twice.
			birth := eventBlock(t, ged, "@I2@", "BIRT")
			assert.Contains(t, birth, "2 SOUR")
			assert.Contains(t, birth, "3 PAGE Entry 145, Page 23, January 1850")
			assert.Contains(t, birth, "3 PAGE District: Leeds, Piece: 2319, Folio: 234, Page: 23")
			assert.Equal(t, 2, strings.Count(birth, "2 SOUR"),
				"one SOUR per cited page, deduplicated across the date and place assertions")

			marriage := eventBlock(t, ged, "@F1@", "MARR")
			assert.Contains(t, marriage, "3 PAGE Entry 89, Page 67, May 1875")
			assert.Equal(t, 1, strings.Count(marriage, "2 SOUR"))
		})
	}
}

var gedcomIndividual = regexp.MustCompile(`(?m)^0 @[^@]+@ INDI`)

// Exporting to each GEDCOM version and importing the result back yields the
// same four people in an archive that validates. The export never touches
// the archive it reads.
func TestExport_GEDCOMRoundTrip(t *testing.T) {
	for _, tc := range []struct{ format, vers string }{
		{"551", "2 VERS 5.5.1"},
		{"70", "2 VERS 7.0"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			archive := copyExample(t, "basic-family")
			before := snapshotTree(t, archive)
			work := t.TempDir()

			res := runGLX(t, work, "export", archive, "-o", "family.ged", "--format", tc.format)

			require.Equal(t, 0, res.exitCode, res.stderr)
			assert.Contains(t, res.stdout, "Persons:       4")
			assertTreeUnchanged(t, before, archive)
			ged, err := os.ReadFile(filepath.Join(work, "family.ged"))
			require.NoError(t, err)
			assert.Contains(t, string(ged), tc.vers)
			assert.Len(t, gedcomIndividual.FindAllIndex(ged, -1), 4)

			back := runGLX(t, work, "import", "family.ged", "-o", "back")
			require.Equal(t, 0, back.exitCode, back.stderr)
			persons, err := filepath.Glob(filepath.Join(work, "back", "persons", "*.glx"))
			require.NoError(t, err)
			assert.Len(t, persons, 4)
			assertArchiveValid(t, filepath.Join(work, "back"))
		})
	}
}

// eventBlock returns the level-1 event structure with the given tag inside the
// level-0 record with the given XREF, as the lines below `1 <tag>` up to the
// next level-0 or level-1 line.
func eventBlock(t *testing.T, ged, xref, tag string) string {
	t.Helper()

	var (
		block   []string
		inRec   bool
		inEvent bool
	)
	for line := range strings.SplitSeq(ged, "\n") {
		switch {
		case strings.HasPrefix(line, "0 "):
			if inEvent {
				return strings.Join(block, "\n")
			}
			inRec = strings.HasPrefix(line, "0 "+xref+" ")
		case inRec && strings.HasPrefix(line, "1 "):
			if inEvent {
				return strings.Join(block, "\n")
			}
			inEvent = line == "1 "+tag
		case inEvent:
			block = append(block, line)
		}
	}
	require.True(t, inEvent, "no %s under %s in the exported file", tag, xref)

	return strings.Join(block, "\n")
}

func TestExport_JSONLD(t *testing.T) {
	archive := copyExample(t, "basic-family")
	out := filepath.Join(t.TempDir(), "family.jsonld")

	res := runGLX(t, archive, "export", ".", "-o", out, "--format", "jsonld")

	require.Equal(t, 0, res.exitCode, res.stderr)
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(data, &doc))
	assert.Contains(t, doc, "@context")
	assert.Contains(t, string(data), "Robert Thompson")
}

func TestExport_SingleFileArchive(t *testing.T) {
	archive := copyExample(t, "single-file")
	out := filepath.Join(t.TempDir(), "family.ged")

	res := runGLX(t, archive, "export", "archive.glx", "-o", out)

	require.Equal(t, 0, res.exitCode, res.stderr)
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.NotEmpty(t, gedcomIndividual.FindAllIndex(data, -1))
}

func TestExport_PrivatizeLiving(t *testing.T) {
	archive := copyExample(t, "basic-family")
	require.Equal(t, 0, runGLX(t, archive, "add", "person", "--id", "person-recent-person", "--given", "Recent", "--surname", "Person").exitCode)
	require.Equal(t, 0, runGLX(t, archive, "add", "event", "--type", "birth", "--date", "2001-05-01", "--principal", "person-recent-person").exitCode)
	work := t.TempDir()

	plain := runGLX(t, archive, "export", ".", "-o", filepath.Join(work, "plain.ged"))
	require.Equal(t, 0, plain.exitCode, plain.stderr)
	plainGed, err := os.ReadFile(filepath.Join(work, "plain.ged"))
	require.NoError(t, err)
	require.Contains(t, string(plainGed), "Recent", "control: the person is exported without --privatize-living")

	res := runGLX(t, archive, "export", ".", "-o", filepath.Join(work, "private.ged"), "--privatize-living")

	require.Equal(t, 0, res.exitCode, res.stderr)
	ged, err := os.ReadFile(filepath.Join(work, "private.ged"))
	require.NoError(t, err)
	assert.NotContains(t, string(ged), "Recent")
	assert.NotContains(t, string(ged), "2001")
	assert.Contains(t, string(ged), "Robert", "people born over a century ago are exported")
}

func TestExport_Errors(t *testing.T) {
	archive := copyExample(t, "basic-family")
	work := t.TempDir()

	assertExitWithStderr(t, runGLX(t, work, "export", archive), `required flag(s) "output" not set`)
	assertExitWithStderr(t, runGLX(t, work, "export", "does-not-exist", "-o", "x.ged"), "input path not found")
	assertExitWithStderr(t, runGLX(t, work, "export", archive, "-o", "x.ged", "--format", "bogus"), "use '551', '70', or 'jsonld'")
	entries, err := os.ReadDir(work)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	assert.Empty(t, names, "a failed export must not leave output behind: %s", strings.Join(names, ", "))
}

// TestExport_UnsettledClaimsSaySo guards #1501 and #1576: GEDCOM has no
// assertion status, so rejected sources, inferred participants and speculative
// parents carry a NOTE instead of reading as fact.
func TestExport_UnsettledClaimsSaySo(t *testing.T) {
	archive := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		res := runGLX(t, archive, args...)
		require.Zero(t, res.exitCode, res.stderr)
	}
	run("init", "--no-git")
	run("add", "person", "--id", "p-f", "--given", "Hans", "--surname", "Pusch", "--sex", "male")
	run("add", "person", "--id", "p-m", "--given", "Catharina", "--surname", "Roth", "--sex", "female")
	run("add", "person", "--id", "p-c", "--given", "Anna", "--surname", "Pusch", "--sex", "female")
	run("add", "source", "--id", "s-reg", "--title", "Parish register")
	run("add", "source", "--id", "s-trans", "--title", "Transcription")
	run("add", "citation", "--id", "c-reg", "--source", "s-reg", "--locator", "p. 30")
	run("add", "citation", "--id", "c-trans", "--source", "s-trans", "--locator", "row 12")
	run("add", "event", "--id", "ev-b", "--type", "birth", "--date", "1700-03-04", "--principal", "p-c")
	run("add", "assertion", "--id", "a-1", "--subject-event", "ev-b", "--property", "date", "--value", "1700-03-04", "--status", "proven", "--citation", "c-reg")
	run("add", "assertion", "--id", "a-2", "--subject-event", "ev-b", "--property", "date", "--value", "1700-02-14",
		"--confidence", "low", "--status", "disproven", "--citation", "c-trans", "--note", "Wrong: a Wednesday")
	run("add", "event", "--id", "ev-bur", "--type", "burial", "--date", "1701", "--principal", "p-c")
	run("add", "assertion", "--id", "a-3", "--subject-event", "ev-bur", "--participant", "p-c:principal",
		"--confidence", "medium", "--status", "probable", "--citation", "c-reg", "--note", "Entry names only the father")
	run("add", "relationship", "--id", "rel-pc", "--type", "parent_child", "--parent", "p-f", "--parent", "p-m", "--child", "p-c")
	link := func(status string) {
		run("add", "assertion", "--id", "a-4", "--force", "--subject-relationship", "rel-pc", "--participant", "p-c:child",
			"--confidence", "medium", "--status", status, "--citation", "c-reg", "--note", "Two men of that name")
	}

	for format, challenged := range map[string]string{"551": "2 STAT challenged", "70": "2 STAT CHALLENGED"} {
		t.Run(format, func(t *testing.T) {
			export := func() string {
				t.Helper()
				out := filepath.Join(t.TempDir(), "out.ged")
				run("export", "-o", out, "--format", format)
				data, err := os.ReadFile(out)
				require.NoError(t, err)

				return string(data)
			}

			link("speculative")
			out := export()
			assert.Contains(t, out, "2 SOUR @S1@\n3 PAGE p. 30\n2 SOUR @S2@\n3 PAGE row 12\n"+
				"3 NOTE Disproven (confidence: low): gives date 1700-02-14. Wrong: a Wednesday\n")
			assert.Contains(t, out, "2 NOTE Probable (confidence: medium): Anna Pusch in this event as principal. Entry names only the father\n")
			assert.Contains(t, out, "1 FAMC @F1@\n2 NOTE Speculative (confidence: medium): child of Hans Pusch and Catharina Roth. Two men of that name\n"+
				"3 CONT Cited: Parish register, p. 30\n")
			assert.NotContains(t, out, "2 STAT")

			link("disputed")
			assert.Contains(t, export(), "1 FAMC @F1@\n"+challenged+"\n2 NOTE Disputed")

			link("proven")
			out = export()
			assert.Contains(t, out, "1 FAMC @F1@\n0 ", "a proven link carries no note")
		})
	}
}

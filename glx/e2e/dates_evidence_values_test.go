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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// archiveFile writes a single-file archive and returns its directory and path.
func archiveFile(t *testing.T, yaml string) (dir, path string) {
	t.Helper()
	dir = writeSingleFileArchive(t, yaml)

	return dir, filepath.Join(dir, "archive.glx")
}

// runOK runs glx against the archive and requires a zero exit.
func runOK(t *testing.T, dir, path string, args ...string) string {
	t.Helper()
	res := runGLX(t, dir, append(args, "--archive", path)...)
	require.Equal(t, 0, res.exitCode, res.stderr)

	return res.stdout
}

const registerSources = `sources:
  src-reg: {title: Parish register 1, type: church_register}
`

// #1374: a Julian date reads like a Gregorian one, with a calendar label, and
// the timeline still orders it by its Gregorian equivalent.
func TestJulianDatesAreHumanised(t *testing.T) {
	dir, path := archiveFile(t, `persons:
  pa: {properties: {name: A}}
events:
  e5: {type: baptism, date: "JULIAN 1643-02-20", participants: [{person: pa, role: principal}]}
  e6: {type: burial, date: "1643-03-01", participants: [{person: pa, role: principal}]}
`)
	timeline := runOK(t, dir, path, "timeline", "pa")
	require.Contains(t, timeline, "February 20, 1643 (Julian)  Baptism")
	require.Less(t, strings.Index(timeline, "March 1, 1643"), strings.Index(timeline, "February 20, 1643 (Julian)"),
		"Julian 20 Feb 1643 is Gregorian 2 Mar, after the 1 Mar burial")
	require.NotContains(t, timeline, "JULIAN")
	require.Contains(t, runOK(t, dir, path, "vitals", "pa"), "Christening  February 20, 1643 (Julian)")
}

// #1551: proof treats a Julian date and its Gregorian equivalent as one value.
func TestProofMergesCalendarEquivalentDates(t *testing.T) {
	dir, path := archiveFile(t, `persons:
  p: {properties: {name: Michell}}
`+registerSources+`citations:
  cit-bapt: {source: src-reg, properties: {locator: "Baptisms p. 21"}}
events:
  ev-bapt: {type: baptism, date: "JULIAN 1645-10-12", participants: [{person: p, role: principal}]}
assertions:
  a-julian: {subject: {event: ev-bapt}, property: date, value: "JULIAN 1645-10-12", citations: [cit-bapt], confidence: high, status: proven}
  a-gregorian: {subject: {event: ev-bapt}, property: date, value: "1645-10-22", citations: [cit-bapt], confidence: high, status: proven}
  a-wrong: {subject: {event: ev-bapt}, property: date, value: "1645-10-29", citations: [cit-bapt], confidence: high, status: disproven}
`)
	out := runOK(t, dir, path, "proof", "p", "--question", "birth")
	require.Contains(t, out, "JULIAN 1645-10-12 = 1645-10-22 [high, proven] vs 1645-10-29 [high, disproven]")
	require.Contains(t, out, "born on or before JULIAN 1645-10-12 (baptism).")
	require.NotContains(t, out, "born on or before 1645-10-22")
}

// #1590 and #1485: a date inside another value refines it; it is not a rival.
func TestEvidenceShowsRefinementsWithinABroaderValue(t *testing.T) {
	dir, path := archiveFile(t, `persons:
  p: {properties: {name: Conrad}}
`+registerSources+`citations:
  cit-bapt: {source: src-reg, properties: {locator: "Baptisms p. 64"}}
  cit-bur: {source: src-reg, properties: {locator: "Burials p. 689"}}
events:
  ev-birth: {type: birth, date: "BEF 1697-07-18", participants: [{person: p, role: principal}]}
  ev-eng: {type: engagement, date: "1676", participants: [{person: p, role: groom}]}
assertions:
  a-bound: {subject: {event: ev-birth}, property: date, value: "BEF 1697-07-18", citations: [cit-bapt], confidence: high, status: proven}
  a-day: {subject: {event: ev-birth}, property: date, value: "1697-07-17", citations: [cit-bur], confidence: low, status: speculative}
  a-year: {subject: {event: ev-eng}, property: date, value: "1676", citations: [cit-bapt], confidence: high, status: proven}
  a-fortnight: {subject: {event: ev-eng}, property: date, value: "BET 1676-11-12 AND 1676-11-26", citations: [cit-bapt], confidence: low, status: speculative}
`)
	out := runOK(t, dir, path, "evidence", "ev-birth", "date")
	require.Contains(t, out, "lies within BEF 1697-07-18")
	require.Contains(t, out, "No rival values: 1697-07-17 lies within BEF 1697-07-18")
	require.NotContains(t, out, "Best evidence:")

	out = runOK(t, dir, path, "evidence", "ev-eng", "date")
	require.Contains(t, out, "No rival values: BET 1676-11-12 AND 1676-11-26 lies within 1676")

	json := runOK(t, dir, path, "evidence", "ev-birth", "date", "--format", "json")
	require.Contains(t, json, `"within": "BEF 1697-07-18"`)
}

// #1601: an open bound is not a birth or death date.
func TestProofOpenBoundIsNotAnAnswer(t *testing.T) {
	dir, path := archiveFile(t, `persons:
  p-mary: {properties: {name: Mary}}
sources:
  s-will: {title: "Will of Jacob Little, 1812", type: probate}
citations:
  c-will: {source: s-will, properties: {locator: "pp. 2-4"}}
events:
  ev-d: {type: death, date: "AFT 1812-11-24", participants: [{person: p-mary, role: principal}]}
assertions:
  a-d: {subject: {event: ev-d}, property: date, value: "AFT 1812-11-24", citations: [c-will], confidence: high}
`)
	out := runOK(t, dir, path, "proof", "p-mary", "--question", "death")
	require.Contains(t, out, "Conclusion: INSUFFICIENT EVIDENCE")
	require.Contains(t, out, "Recorded only as an open bound: AFT 1812-11-24.")
	require.Contains(t, out, "Death date not established")
}

// #1593: a proven exists=true assertion on a marriage establishes it.
func TestProofMarriageFromExistsAssertion(t *testing.T) {
	dir, path := archiveFile(t, `persons:
  p-a: {properties: {name: Rachel}}
  p-b: {properties: {name: Jacob Persell}}
relationships:
  rel-m: {type: marriage, participants: [{person: p-a, role: spouse}, {person: p-b, role: spouse}]}
sources:
  src-stone: {title: Gravestone of Rachel, type: other}
citations:
  cit-stone: {source: src-stone, properties: {locator: Inscription}}
assertions:
  a-m: {subject: {relationship: rel-m}, property: exists, value: "true", citations: [cit-stone], confidence: high, status: proven}
`)
	out := runOK(t, dir, path, "proof", "p-a", "--question", "marriage")
	require.Contains(t, out, "Conclusion: PROVEN")
	require.Contains(t, out, "Married: Jacob Persell.")
}

// #1549: readings of one register entry are one report.
func TestEvidenceCountsReadingsOfOneRecordOnce(t *testing.T) {
	dir, path := archiveFile(t, `persons:
  p-anna: {properties: {name: Anna}}
`+registerSources+`citations:
  cit-reading-1: {source: src-reg, properties: {locator: "Baptisms p. 24, entry 3"}}
  cit-reading-2: {source: src-reg, properties: {locator: "Baptisms p. 24, entry 3"}}
  cit-reading-3: {source: src-reg, properties: {locator: "Baptisms  p. 24, Entry 3"}}
events:
  ev-bapt: {type: baptism, date: "1648-12-26", participants: [{person: p-anna, role: principal}]}
assertions:
  a-bapt-date: {subject: {event: ev-bapt}, property: date, value: "1648-12-26", citations: [cit-reading-1, cit-reading-2, cit-reading-3], confidence: high}
`)
	out := runOK(t, dir, path, "evidence", "ev-bapt", "date")
	require.Contains(t, out, "1 report across 1 value")
	require.Contains(t, out, "1648-12-26 — 1 report (3 readings)")
	require.Contains(t, runOK(t, dir, path, "proof", "p-anna", "--question", "birth"), "(cit-reading-1), 3 readings")
}

// #1494: the participation view has a name, and a property with no
// assertions points to it.
func TestEvidenceParticipationViewIsNamed(t *testing.T) {
	dir, path := archiveFile(t, `persons:
  p-child: {properties: {name: Anna}}
  p-god: {properties: {name: Elisabeth}}
sources:
  s1: {title: Register}
citations:
  c1: {source: s1, properties: {locator: "p. 18"}}
events:
  ev-bapt: {type: baptism, date: "1641-07-11", participants: [{person: p-child, role: principal}, {person: p-god, role: godparent}]}
assertions:
  a-god: {subject: {event: ev-bapt}, participant: {person: p-god, role: godparent}, citations: [c1]}
`)
	for _, args := range [][]string{{"evidence", "ev-bapt"}, {"evidence", "ev-bapt", "participants"}, {"evidence", "ev-bapt", "participant"}} {
		out := runOK(t, dir, path, args...)
		require.Contains(t, out, "Evidence for participation and existence of")
		require.Contains(t, out, "1 report across 1 participant")
		require.Contains(t, out, "Elisabeth (p-god) — godparent")
	}
	out := runOK(t, dir, path, "evidence", "ev-bapt", "date")
	require.Contains(t, out, "No assertions found for date of")
	require.Contains(t, out, "glx evidence ev-bapt participants")
}

// #1502: disproven claims are listed, not hidden.
func TestEvidenceListsDisprovenClaims(t *testing.T) {
	dir, path := archiveFile(t, `persons:
  p-a: {properties: {name: Johann}}
`+registerSources+`citations:
  cit-web: {source: src-reg, properties: {locator: web transcription}}
events:
  ev-birth: {type: birth, date: "BEF 1661-07-21", participants: [{person: p-a, role: principal}]}
assertions:
  a-wrong: {subject: {event: ev-birth}, property: date, value: "1661-02-05", citations: [cit-web], confidence: high, status: disproven, notes: "transcriber's date"}
`)
	out := runOK(t, dir, path, "evidence", "ev-birth", "date")
	require.Contains(t, out, "No supported value for date of")
	require.Contains(t, out, "Disproven (1):")
	require.Contains(t, out, "1661-02-05 — 1 report")
	require.Contains(t, out, "Note: transcriber's date")
	require.Contains(t, runOK(t, dir, path, "evidence", "ev-birth", "date", "--format", "json"), `"disproven": [`)
}

// #1511: a proven assertion of a property the person lacks is shown and
// exported.
func TestAssertedPersonPropertyIsShownAndExported(t *testing.T) {
	dir, path := archiveFile(t, `persons:
  p-a: {properties: {name: Hans Brau}}
sources:
  s1: {title: Register}
citations:
  c1: {source: s1, properties: {locator: "p. 1"}}
assertions:
  a1: {subject: {person: p-a}, property: occupation, value: Brewer, citations: [c1], confidence: high, status: proven}
`)
	require.Contains(t, runOK(t, dir, path, "summary", "p-a"), "Occupation:       Brewer [proven assertion a1]")
	ged := filepath.Join(dir, "x.ged")
	res := runGLX(t, dir, "export", path, "-o", ged)
	require.Equal(t, 0, res.exitCode, res.stderr)
	data, err := os.ReadFile(ged)
	require.NoError(t, err)
	require.Contains(t, string(data), "1 OCCU Brewer")
}

// #1589: an age at burial is checked against the baptism and gives a death
// bound, counted across the Julian calendar.
func TestAgeAtEventIsCheckedAndCounted(t *testing.T) {
	archive := func(age string) string {
		return `persons:
  p-a: {properties: {name: Johann Dinges Schepp}}
events:
  ev-bapt: {type: baptism, date: "JULIAN 1694-01-21", participants: [{person: p-a, role: principal}]}
  ev-bur:
    type: burial
    date: "1774-07-17"
    participants:
      - person: p-a
        role: principal
        properties: {age_at_event: "` + age + `"}
`
	}
	dir, path := archiveFile(t, archive("80y 5m 14d"))
	require.Contains(t, runOK(t, dir, path, "vitals", "p-a"),
		"Death        on or before July 14, 1774 (derived: aged 80y 5m 14d at burial on 1774-07-17, counted from baptism)")
	require.NotContains(t, runOK(t, dir, path, "analyze", "p-a"), "age 80y 5m 14d")

	dir, path = archiveFile(t, archive("60y"))
	require.Contains(t, runOK(t, dir, path, "analyze", "p-a"), "age 60y at burial [ev-bur]")
}

// #1592: a father and a mother asserted on one parent_child are not a conflict.
func TestAnalyzeParentAssertionsAreNotRivals(t *testing.T) {
	dir, path := archiveFile(t, `persons:
  p-father: {properties: {name: John}}
  p-mother: {properties: {name: Mary}}
  p-child: {properties: {name: Ann}}
relationships:
  rel-pc: {type: biological_parent_child, participants: [{person: p-father, role: parent}, {person: p-mother, role: parent}, {person: p-child, role: child}]}
sources:
  src-1: {title: Town book, type: vital_record}
citations:
  cit-1: {source: src-1, properties: {locator: "p. 1"}}
assertions:
  a-father: {subject: {relationship: rel-pc}, property: parent, value: p-father, citations: [cit-1], confidence: high, status: proven}
  a-mother: {subject: {relationship: rel-pc}, property: parent, value: p-mother, citations: [cit-1], confidence: low, status: probable}
`)
	require.NotContains(t, runOK(t, dir, path, "analyze", "p-child", "--check", "conflicts"), "conflicting values")
}

// #1566: a BEF date and a date in the year a parent changed keep their
// jurisdiction in labels.
func TestPlaceLabelsKeepJurisdiction(t *testing.T) {
	dir, path := archiveFile(t, `places:
  place-a: {name: Territory A, type: country}
  place-b: {name: State B, type: country}
  place-c:
    name: County C
    type: county
    parent:
      - {value: place-a, date: TO 1816}
      - {value: place-b, date: FROM 1816}
persons:
  p-x: {properties: {name: Anna}}
events:
  e-death: {type: death, date: "BEF 1820-05-09", place: place-c, participants: [{person: p-x, role: principal}]}
  e-1815: {type: baptism, date: "1815-06-01", place: place-c, participants: [{person: p-x, role: principal}]}
  e-1816: {type: christening, date: "1816-10-21", place: place-c, participants: [{person: p-x, role: principal}]}
`)
	ged := filepath.Join(dir, "x.ged")
	res := runGLX(t, dir, "export", path, "-o", ged, "--format", "70")
	require.Equal(t, 0, res.exitCode, res.stderr)
	data, err := os.ReadFile(ged)
	require.NoError(t, err)
	require.NotRegexp(t, `PLAC County C\r?\n`, string(data))
	require.Contains(t, string(data), "2 DATE BEF 9 MAY 1820\n2 PLAC County C, State B")
	require.Contains(t, string(data), "2 DATE 21 OCT 1816\n2 PLAC County C, State B")
	require.Contains(t, string(data), "2 DATE 1 JUN 1815\n2 PLAC County C, Territory A")

	out := runOK(t, dir, path, "migrations", "p-x")
	require.Contains(t, out, "October 21, 1816    County C, State B")
}

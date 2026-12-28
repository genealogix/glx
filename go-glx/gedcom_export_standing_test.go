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

package glx

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExportGEDCOM_UnsettledClaims(t *testing.T) {
	named := func(name string) *Person { return &Person{Properties: map[string]any{"name": name}} }
	archive := func(linkStatus string) *GLXFile {
		return &GLXFile{
			Persons:   map[string]*Person{"p-c": named("Anna Pusch"), "p-f": named("Hans Pusch"), "p-m": named("Catharina Roth")},
			Sources:   map[string]*Source{"s-reg": {Title: "Parish register"}, "s-tree": {Title: "Family tree"}},
			Citations: map[string]*Citation{"c-reg": {SourceID: "s-reg", Properties: map[string]any{"locator": "p. 30"}}},
			Events: map[string]*Event{
				"ev-b": {Type: "birth", Date: "1700-03-04", Participants: []Participant{{Person: "p-c", Role: "principal"}}},
			},
			Relationships: map[string]*Relationship{"rel-pc": {Type: "parent_child", Participants: []Participant{
				{Person: "p-f", Role: "parent"}, {Person: "p-m", Role: "parent"}, {Person: "p-c", Role: "child"},
			}}},
			Assertions: map[string]*Assertion{
				"a-1": {Subject: EntityRef{Event: "ev-b"}, Property: "date", Value: "1700-03-04", Status: "proven", Citations: []string{"c-reg"}},
				"a-2": {Subject: EntityRef{Event: "ev-b"}, Property: "date", Value: "1700-02-14", Status: "disproven", Sources: []string{"s-tree"}, Notes: NoteList{"A Wednesday"}},
				"a-3": {Subject: EntityRef{Event: "ev-b"}, Participant: &Participant{Person: "p-c"}, Confidence: "low", Citations: []string{"c-reg"}},
				"a-4": {
					Subject: EntityRef{Relationship: "rel-pc"}, Participant: &Participant{Person: "p-f", Role: "parent"},
					Status: linkStatus, Confidence: "medium", Citations: []string{"c-reg"}, Sources: []string{"s-tree"}, Notes: NoteList{"Two men of that name"},
				},
			},
		}
	}
	export := func(version GEDCOMVersion, linkStatus string) string {
		t.Helper()
		data, _, err := ExportGEDCOM(archive(linkStatus), version, nil)
		require.NoError(t, err)

		return string(data)
	}

	out := export(GEDCOM551, "speculative")
	assert.Contains(t, out, "3 NOTE Disproven: gives date 1700-02-14. A Wednesday\n")
	assert.Contains(t, out, "2 NOTE Confidence: low: Anna Pusch in this event\n")
	assert.Contains(t, out, "2 NOTE Speculative (confidence: medium): child of Hans Pusch. Two men of that name\n"+
		"3 CONT Cited: Family tree; Parish register, p. 30\n", "names only the parent the assertion is about")
	assert.NotContains(t, out, " STAT ")

	assert.Contains(t, export(GEDCOM551, "disputed"), "2 STAT challenged\n2 NOTE Disputed")
	assert.Contains(t, export(GEDCOM70, "disputed"), "2 STAT CHALLENGED\n2 NOTE Disputed")
	assert.NotContains(t, export(GEDCOM70, "proven"), "child of")
}

func TestParentageStandingRecords_EachParentOnItsOwn(t *testing.T) {
	named := func(name string) *Person { return &Person{Properties: map[string]any{"name": name}} }
	about := func(person, status string) *Assertion {
		return &Assertion{Subject: EntityRef{Relationship: "rel"}, Participant: &Participant{Person: person}, Status: status, Citations: []string{"c"}}
	}
	export := func(assertions map[string]*Assertion) string {
		t.Helper()
		archive := &GLXFile{
			Persons:   map[string]*Person{"p-c": named("Anna Pusch"), "p-f": named("Hans Pusch"), "p-m": named("Catharina Roth")},
			Sources:   map[string]*Source{"s": {Title: "Register"}},
			Citations: map[string]*Citation{"c": {SourceID: "s", Properties: map[string]any{"folio": "p. 30"}}},
			Relationships: map[string]*Relationship{"rel": {Type: "parent_child", Participants: []Participant{
				{Person: "p-f", Role: "parent"}, {Person: "p-m", Role: "parent"}, {Person: "p-c", Role: "child"},
			}}},
			Assertions: assertions,
		}
		require.NoError(t, LoadStandardVocabulariesIntoGLX(archive))
		archive.CitationProperties = map[string]*PropertyDefinition{"folio": {GEDCOM: "PAGE"}}
		data, _, err := ExportGEDCOM(archive, GEDCOM551, nil)
		require.NoError(t, err)

		return string(data)
	}

	assert.Contains(t, export(map[string]*Assertion{"a-1": about("p-f", "disputed"), "a-2": about("p-m", "proven")}),
		"2 STAT challenged\n2 NOTE Disputed: child of Hans Pusch\n3 CONT Cited: Register, p. 30\n",
		"proof of the mother does not settle the father, and the locator follows the vocabulary")
	assert.Contains(t, export(map[string]*Assertion{"a-1": about("p-c", "speculative"), "a-2": about("p-m", "proven")}),
		"2 NOTE Speculative: child of Hans Pusch\n", "a claim about the child still leaves the unproven parent open")
	assert.NotContains(t, export(map[string]*Assertion{"a-1": about("p-c", "proven"), "a-2": about("p-m", "speculative")}),
		"child of", "proof of the child's place settles both links")
}

// A child of two couples who share a parent has two FAMC links, and a dispute
// about one couple must not mark the other.
func TestParentageStandingRecords_CouplesSharingAParent(t *testing.T) {
	named := func(name string) *Person { return &Person{Properties: map[string]any{"name": name}} }
	couple := func(father string) *Relationship {
		return &Relationship{Type: "parent_child", Participants: []Participant{
			{Person: father, Role: "parent"}, {Person: "p-m", Role: "parent"}, {Person: "p-c", Role: "child"},
		}}
	}
	data, _, err := ExportGEDCOM(&GLXFile{
		Persons:       map[string]*Person{"p-c": named("Child"), "p-f1": named("Father One"), "p-f2": named("Father Two"), "p-m": named("Mother")},
		Relationships: map[string]*Relationship{"rel-1": couple("p-f1"), "rel-2": couple("p-f2")},
		Assertions: map[string]*Assertion{
			"a-1": {Subject: EntityRef{Relationship: "rel-1"}, Status: "proven"},
			"a-2": {Subject: EntityRef{Relationship: "rel-2"}, Status: "disputed"},
		},
	}, GEDCOM551, nil)
	require.NoError(t, err)

	assert.Contains(t, string(data), "1 FAMC @F1@\n1 FAMC @F2@\n2 STAT challenged\n2 NOTE Disputed: child of Father Two and Mother\n")
}

func TestAssertionStandingLabel(t *testing.T) {
	assert.Equal(t, "Ébauche (confidence: low)", assertionStandingLabel(&Assertion{Status: "ébauche", Confidence: "low"}))
}

func exportStandingArchive(t *testing.T, archive *GLXFile) string {
	t.Helper()
	require.NoError(t, LoadStandardVocabulariesIntoGLX(archive))
	data, _, err := ExportGEDCOM(archive, GEDCOM551, nil)
	require.NoError(t, err)

	return string(data)
}

// Evidence on the event itself must not be repeated bare beside the copy that
// carries the NOTE, and a rejected place is named rather than given by ID.
func TestExportGEDCOM_RivalEventEvidence(t *testing.T) {
	archive := func(status string) *GLXFile {
		return &GLXFile{
			Persons: map[string]*Person{"p": {}},
			Sources: map[string]*Source{"s-1": {Title: "Register"}, "s-2": {Title: "Tree"}},
			Citations: map[string]*Citation{
				"c-1": {SourceID: "s-1", Properties: map[string]any{"locator": "row 12"}},
			},
			Places: map[string]*Place{"place-leeds": {Name: "Leeds", ParentID: "place-yorks"}, "place-yorks": {Name: "Yorkshire"}},
			Events: map[string]*Event{"ev": {
				Type: "birth", Participants: []Participant{{Person: "p", Role: "principal"}},
				Properties: map[string]any{"citations": []string{"c-1"}, "sources": []string{"s-2"}},
			}},
			Assertions: map[string]*Assertion{
				"a": {Subject: EntityRef{Event: "ev"}, Property: "place", Value: "place-leeds", Status: status, Citations: []string{"c-1"}, Sources: []string{"s-2"}},
			},
		}
	}

	out := exportStandingArchive(t, archive("disproven"))
	note := "3 NOTE Disproven: gives place Leeds, Yorkshire\n"
	assert.Contains(t, out, "2 SOUR @S2@\n"+note+"2 SOUR @S1@\n3 PAGE row 12\n"+note)
	assert.Equal(t, 1, strings.Count(out, "2 SOUR @S1@"))
	assert.Equal(t, 1, strings.Count(out, "2 SOUR @S2@"))

	assert.NotContains(t, exportStandingArchive(t, archive("proven")), "NOTE")
}

func TestExportGEDCOM_ParticipationWeighedByRole(t *testing.T) {
	claim := func(role, status string) *Assertion {
		return &Assertion{Subject: EntityRef{Event: "ev"}, Participant: &Participant{Person: "p", Role: role}, Status: status}
	}
	for name, tc := range map[string]struct {
		assertions map[string]*Assertion
		want       string
	}{
		"disproven": {
			map[string]*Assertion{"a": claim("principal", "disproven")},
			"2 NOTE Disproven: Anna in this event as principal\n",
		},
		"proof of another role": {
			map[string]*Assertion{"a": claim("informant", "proven"), "b": claim("principal", "speculative")},
			"2 NOTE Speculative: Anna in this event as principal\n",
		},
		"proof of the same role": {
			map[string]*Assertion{"a": claim("subject", "proven"), "b": claim("principal", "disproven")}, "",
		},
		"proof without a role": {
			map[string]*Assertion{"a": claim("", "proven"), "b": claim("informant", "speculative")}, "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			out := exportStandingArchive(t, &GLXFile{
				Persons:    map[string]*Person{"p": {Properties: map[string]any{"name": "Anna"}}},
				Events:     map[string]*Event{"ev": {Type: "burial", Participants: []Participant{{Person: "p", Role: "principal"}}}},
				Assertions: tc.assertions,
			})
			if tc.want == "" {
				assert.NotContains(t, out, "in this event")

				return
			}
			assert.Contains(t, out, tc.want)
		})
	}
}

// Two relationships can feed one FAMC; proof in either settles the parent.
func TestParentageStandingRecords_ProofInAnotherRelationship(t *testing.T) {
	out := exportStandingArchive(t, &GLXFile{
		Persons: map[string]*Person{"p-c": {}, "p-f": {}, "p-m": {}},
		Relationships: map[string]*Relationship{
			"rel-1": {Type: "biological_parent_child", Participants: []Participant{
				{Person: "p-f", Role: "parent"}, {Person: "p-m", Role: "parent"}, {Person: "p-c", Role: "child"},
			}},
			"rel-2": {Type: "parent_child", Participants: []Participant{{Person: "p-f", Role: "parent"}, {Person: "p-c", Role: "child"}}},
		},
		Assertions: map[string]*Assertion{
			"a-1": {Subject: EntityRef{Relationship: "rel-1"}, Status: "proven"},
			"a-2": {Subject: EntityRef{Relationship: "rel-2"}, Status: "disputed"},
		},
	})
	assert.Contains(t, out, "1 FAMC @F1@\n2 PEDI birth\n")
	assert.NotContains(t, out, "STAT")
	assert.NotContains(t, out, "Disputed")
}

func TestExportGEDCOM_PrivatizedParentageCarriesNoNotes(t *testing.T) {
	archive := &GLXFile{
		Persons: map[string]*Person{
			"p-c": {Properties: map[string]any{"name": "Anna", PersonPropertyLiving: true}},
			"p-f": {Properties: map[string]any{"name": "Hans", PersonPropertyLiving: false}},
		},
		Sources: map[string]*Source{"s": {Title: "Family letter"}},
		Relationships: map[string]*Relationship{"rel": {Type: "parent_child", Participants: []Participant{
			{Person: "p-f", Role: "parent"}, {Person: "p-c", Role: "child"},
		}}},
		Assertions: map[string]*Assertion{
			"a-1": {Subject: EntityRef{Relationship: "rel"}, Status: "speculative", Sources: []string{"s"}, Notes: NoteList{"Private reasoning"}},
			"a-2": {
				Subject: EntityRef{Relationship: "rel"}, Participant: &Participant{Person: "p-f", Role: "parent"},
				Status: "disputed", Sources: []string{"s"}, Notes: NoteList{"Private reasoning"},
			},
		},
	}
	PrivatizeLiving(archive, fixedNow, LivingThresholdYears)
	assert.Empty(t, archive.Assertions)

	out := exportStandingArchive(t, archive)
	assert.Contains(t, out, "1 FAMC @F1@\n")
	assert.NotContains(t, out, "Private reasoning")
	assert.NotContains(t, out, "Cited:")
}

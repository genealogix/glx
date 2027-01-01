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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	glxlib "github.com/genealogix/glx/go-glx"
)

// registerArchive is a mother with one certain and one hypothetical child, and
// a baptism whose godfather is one of two men.
func registerArchive() *glxlib.GLXFile {
	person := func(given, surname string) *glxlib.Person {
		return &glxlib.Person{Properties: map[string]any{"name": map[string]any{
			"value": given + " " + surname, "fields": map[string]any{"given": given, "surname": surname},
		}}}
	}
	own := func(eventType, date, place, id string) *glxlib.Event {
		return &glxlib.Event{Type: eventType, Date: glxlib.DateString(date), PlaceID: place, Participants: []glxlib.Participant{{Person: id, Role: "principal"}}}
	}
	parentOf := func(child string) *glxlib.Relationship {
		return &glxlib.Relationship{Type: glxlib.RelationshipTypeParentChild, Participants: []glxlib.Participant{{Person: "p-mom", Role: "parent"}, {Person: child, Role: "child"}}}
	}
	baptism := own("baptism", "1740-07-01", "pl-town", "p-kurt")
	baptism.Participants = append(baptism.Participants, glxlib.Participant{Person: "p-hans", Role: "godparent"}, glxlib.Participant{Person: "p-not", Role: "witness"})
	claim := func(id, role, confidence, status string) *glxlib.Assertion {
		return &glxlib.Assertion{Subject: glxlib.EntityRef{Event: "ev-bapt"}, Participant: &glxlib.Participant{Person: id, Role: role}, Confidence: confidence, Status: status}
	}

	return &glxlib.GLXFile{
		Persons: map[string]*glxlib.Person{
			"p-mom": person("Anna", "Brau"), "p-kurt": person("Kurt", "Brau"), "p-eva": person("Eva", "Brau"),
			"p-hans": person("Hans", "Roth"), "p-johann": person("Johann", "Roth"), "p-not": person("Georg", "Roth"),
		},
		Places: map[string]*glxlib.Place{"pl-town": {Name: "Town"}, "pl-far": {Name: "Far"}},
		Events: map[string]*glxlib.Event{
			"ev-mom":  own("birth", "1710", "pl-town", "p-mom"),
			"ev-bapt": baptism,
			"ev-bur":  own("burial", "1741-02-10", "pl-town", "p-kurt"),
			"ev-eva":  own("birth", "", "pl-far", "p-eva"),
		},
		Relationships: map[string]*glxlib.Relationship{"r-kurt": parentOf("p-kurt"), "r-eva": parentOf("p-eva")},
		Assertions: map[string]*glxlib.Assertion{
			"a-eva":      {Subject: glxlib.EntityRef{Relationship: "r-eva"}, Confidence: "low", Status: "speculative"},
			"a-eva-date": {Subject: glxlib.EntityRef{Event: "ev-eva"}, Property: "date", Value: "1745", Status: "probable"},
			"a-hans":     claim("p-hans", "godparent", "low", "speculative"),
			"a-johann":   claim("p-johann", "godparent", "low", "speculative"),
			"a-not":      claim("p-not", "witness", "high", "disproven"),
		},
	}
}

func TestTimeline_StandInsAndDoubt(t *testing.T) {
	archive := registerArchive()

	mother := collectTimelineEntries("p-mom", archive, true)
	labels := make([]string, 0, len(mother))
	for i := range mother {
		labels = append(labels, mother[i].Label)
	}
	require.Equal(t, []string{"Birth", "Baptism of child (Kurt Brau)", "Burial of child (Kurt Brau)", "Birth of child (Eva Brau) (?)"}, labels)
	assert.Equal(t, "hypothetical", mother[3].Certainty)
	assert.Equal(t, "1745", mother[3].Date)
	assert.Equal(t, "Far [asserted date, probable]", mother[3].detailText())

	for _, id := range []string{"p-hans", "p-johann"} {
		candidate := collectTimelineEntries(id, archive, true)
		require.Len(t, candidate, 1, id)
		assert.Equal(t, "Baptism of Kurt Brau (godparent) (?)", candidate[0].Label)
		assert.Equal(t, "speculative", candidate[0].Certainty)
	}
	assert.Empty(t, collectTimelineEntries("p-not", archive, true), "a disproven witness was not there")
}

func TestFindRelatedPersons_SecondRelationshipSettlesTheFirst(t *testing.T) {
	archive := registerArchive()
	archive.Relationships["r-eva-2"] = archive.Relationships["r-eva"]
	for _, rel := range findRelatedPersons("p-mom", archive) {
		assert.False(t, rel.Hypothetical, rel.Name)
	}
}

func TestVitalsAndNarrative_StandInsAndDoubt(t *testing.T) {
	archive := registerArchive()
	values := map[string]string{}
	for _, v := range collectVitals("p-eva", archive.Persons["p-eva"], archive) {
		values[v.Label] = v.Value
	}
	assert.Equal(t, "1745, Far [asserted date, probable]", values["Birth"])

	history := generateLifeHistory("p-kurt", archive.Persons["p-kurt"], archive)
	assert.Contains(t, history, "Kurt Brau was baptized on July 1, 1740 in Town.")
	assert.Contains(t, history, "was buried on February 10, 1741 in Town.")

	archive.Assertions["a-kurt"] = &glxlib.Assertion{Subject: glxlib.EntityRef{Event: "ev-bapt"}, Participant: &glxlib.Participant{Person: "p-kurt", Role: "principal"}, Status: "speculative"}
	assert.Contains(t, generateLifeHistory("p-kurt", archive.Persons["p-kurt"], archive), "1740 in Town (?).")
	evidence := glxlib.NewEventEvidenceIndex(archive)
	assert.Equal(t, "July 1, 1740, Town (?)", findEventForPerson(evidence, "p-kurt", "baptism", archive))
	assert.Equal(t, "(bapt. 1740-07-01 (?) – bur. 1741-02-10)", makeTreeNode(archive, evidence, "p-kurt").Dates)
}

func TestAssertedDateNote(t *testing.T) {
	assert.Empty(t, assertedDateNote(nil))
	assert.Equal(t, "asserted date", assertedDateNote(&glxlib.Assertion{}))
	assert.Equal(t, "asserted date, low confidence", assertedDateNote(&glxlib.Assertion{Confidence: "low"}))
	assert.Equal(t, "asserted date, proven", assertedDateNote(&glxlib.Assertion{Confidence: "low", Status: "proven"}))
}

func TestEventOnlySpouses_Doubt(t *testing.T) {
	archive := registerArchive()
	archive.Events["ev-wed"] = &glxlib.Event{Type: "marriage", Date: "1735", Participants: []glxlib.Participant{{Person: "p-mom", Role: "bride"}, {Person: "p-hans", Role: "groom"}}}
	claim := &glxlib.Assertion{Subject: glxlib.EntityRef{Event: "ev-wed"}, Participant: &glxlib.Participant{Person: "p-hans", Role: "groom"}, Status: "speculative"}
	archive.Assertions["a-groom"] = claim
	spouses := findSpouses("p-mom", archive)
	require.Len(t, spouses, 1)
	assert.True(t, spouses[0].Hypothetical)
	assert.Contains(t, generateLifeHistory("p-mom", archive.Persons["p-mom"], archive), "married Hans Roth (?)")

	claim.Status = "disproven"
	assert.Empty(t, findSpouses("p-mom", archive))
}

func TestCluster_DoubtfulParticipants(t *testing.T) {
	archive := registerArchive()
	found := map[string]associate{}
	for _, a := range buildCluster("p-kurt", archive, "", 0, 0).Associates {
		found[a.PersonID] = a
	}
	assert.NotContains(t, found, "p-not")
	for _, id := range []string{"p-hans", "p-johann"} {
		require.Len(t, found[id].Links, 1, id)
		assert.Equal(t, "speculative", found[id].Links[0].Certainty)
		assert.Equal(t, 1, found[id].Score)
	}
	for _, a := range buildCluster("p-hans", archive, "", 0, 0).Associates {
		for _, link := range a.Links {
			assert.False(t, a.PersonID == "p-johann" && link.Type == linkEventCoparticipant, "rivals for one place did not meet")
			assert.NotEmpty(t, link.Certainty, a.PersonID)
		}
	}
	assert.Equal(t, "speculative", weakerCertainty("probable", "speculative"))
	assert.Equal(t, "speculative", weakerCertainty("speculative", "probable"))
	assert.Equal(t, "probable", weakerCertainty("", "probable"))
}

func TestMigrations_HypothesesAreNotMoves(t *testing.T) {
	archive := registerArchive()
	evidence := glxlib.NewEventEvidenceIndex(archive)
	report := buildMigrationReport(evidence, archive, "p-mom", "")
	assert.Empty(t, report.Movements)
	require.Len(t, report.Entries, 2)
	assert.Equal(t, "Birth of child (Eva Brau) (?)", report.Entries[1].Label)
	assert.Contains(t, report.Entries[1].Note, "hypothesis")

	godfather := collectMigrationEntries(evidence, "p-johann", archive)
	require.Len(t, godfather, 1)
	assert.True(t, godfather[0].Excluded)
	assert.Contains(t, godfather[0].Note, "only speculative")
}

func TestQuery_BaptismDatesTheBirth(t *testing.T) {
	archive := registerArchive()
	match := func(opts *queryOpts) bool {
		return personMatchesQuery(archive, nil, "p-kurt", archive.Persons["p-kurt"], opts)
	}
	assert.True(t, match(&queryOpts{BornAfter: 1730, BornBefore: 1745}))
	assert.False(t, match(&queryOpts{BornAfter: 1745}))
	assert.False(t, match(&queryOpts{Birthplace: "town"}), "a baptism place is not a birthplace")
}

func TestAnalyzeGaps_StandInsAndPossibleParticipants(t *testing.T) {
	archive := registerArchive()
	evidence := glxlib.NewEventEvidenceIndex(archive)
	assert.Empty(t, checkMissingDeath(evidence, "p-kurt", "Kurt"), "the burial is the death")
	assert.NotEmpty(t, checkMissingDeath(evidence, "p-mom", "Anna"))
	assert.Empty(t, checkNoEvents(evidence, "p-johann", "Johann"))
	assert.NotEmpty(t, checkNoEvents(evidence, "p-not", "Georg"))

	siblings := []siblingInfo{{id: "p-kurt"}, {id: "p-eva"}}
	assert.True(t, allReplacementPattern(siblings, evidence), "buried before the next was born")
	archive.Events["ev-bur"].Date = "1750"
	assert.False(t, allReplacementPattern(siblings, glxlib.NewEventEvidenceIndex(archive)))
}

func TestDroppedParticipants(t *testing.T) {
	archive := registerArchive()
	partial := &glxlib.GLXFile{
		Events:        map[string]*glxlib.Event{"ev-bapt": {Participants: []glxlib.Participant{{Person: "p-kurt", Role: "principal"}}}},
		Relationships: map[string]*glxlib.Relationship{"r-kurt": {Participants: []glxlib.Participant{{Person: "p-kurt", Role: "child"}}}},
	}
	assert.Equal(t, []string{"p-hans:godparent", "p-not:witness"}, droppedParticipants(archive, partial, glxlib.EntityTypeEvents, "ev-bapt"))
	assert.Equal(t, []string{"p-mom:parent"}, droppedParticipants(archive, partial, glxlib.EntityTypeRelationships, "r-kurt"))
	assert.Empty(t, droppedParticipants(archive, partial, glxlib.EntityTypePersons, "p-kurt"))
	assert.Empty(t, droppedParticipants(archive, partial, glxlib.EntityTypeEvents, "ev-new"))
}

func TestPrintDuplicatesText_Identity(t *testing.T) {
	archive := registerArchive()
	pair := func(identity string) glxlib.DuplicatePair {
		return glxlib.DuplicatePair{PersonA: "p-kurt", PersonB: "p-hans", Identity: identity, Relationships: []string{"rel-x"}}
	}
	result := &glxlib.DuplicateResult{
		Pairs:    []glxlib.DuplicatePair{pair(glxlib.DuplicateIdentityOpen), pair(glxlib.DuplicateIdentitySame), {PersonA: "p-kurt", PersonB: "p-hans"}},
		Resolved: []glxlib.DuplicatePair{pair(glxlib.DuplicateIdentityDistinct)},
	}
	out := captureStdout(t, func() { printDuplicatesText(result, archive, false) })
	assert.Contains(t, out, "Kurt Brau (bapt. 1740-07-01 – bur. 1741-02-10)")
	assert.Contains(t, out, "Already under review (rel-x)")
	assert.Contains(t, out, "merge them with glx merge-persons")
	assert.Contains(t, out, "1 more pair(s) already concluded")
	assert.NotContains(t, out, "Concluded to be different people (rel-x)")

	out = captureStdout(t, func() { printDuplicatesText(result, archive, true) })
	assert.Contains(t, out, "Concluded to be different people (rel-x)")
}

func TestCoverageLifeText(t *testing.T) {
	record := func(eventType, participation string) *glxlib.CoverageLifeEvent {
		return &glxlib.CoverageLifeEvent{EventType: eventType, Date: "1702", Place: "Town", Participation: participation}
	}
	assert.Empty(t, coverageLifeText("Born", "", "", nil))
	assert.Equal(t, "Born: 1656", coverageLifeText("Born", "1656", "", nil))
	assert.Equal(t, "Buried: 1702, Town", coverageLifeText("Died", "", "", record("burial", "")))
	assert.Equal(t, "Died: 1701, Far (?)", coverageLifeText("Died", "1701", "Far", record("death", "speculative")))

	out := captureStdout(t, func() {
		printCoverageAppearances([]coverageAppearance{{Label: "Baptism of Kurt Brau", Role: "godparent", EventID: "ev-bapt", Date: "1740", Participation: "speculative"}})
	})
	assert.Contains(t, out, "Baptism of Kurt Brau (godparent) -- ev-bapt, 1740 -- speculative (?)")
}

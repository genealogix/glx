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
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	glxlib "github.com/genealogix/glx/go-glx"
)

// readBackArchive returns the loaded archive for assertion. Helper used by
// every TestAdd_* test so the table-driven assertions can read from disk.
func readBackArchive(t *testing.T, dir string) *glxlib.GLXFile {
	t.Helper()
	archive, _, err := LoadArchiveWithOptions(dir, false)
	if err != nil {
		t.Fatalf("LoadArchiveWithOptions: %v", err)
	}

	return archive
}

// trailingLine returns the last non-empty line written to out — the
// invariant from finalizeAdd is that the new entity ID is the final line of
// stdout so $(glx add …) substitution works.
func trailingLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) == 0 {
		return ""
	}

	return lines[len(lines)-1]
}

// =============================================================================
// add person
// =============================================================================

func TestAdd_PersonHappyPath(t *testing.T) {
	dir := initArchiveDir(t)
	io, out, _ := TestIOStreams()

	err := addPerson(io, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-johann-peter-jungk",
		Given:   "Johann Peter",
		Surname: "Jungk",
		Sex:     "male",
	})
	if err != nil {
		t.Fatalf("addPerson: %v", err)
	}

	want := "person-johann-peter-jungk"
	if got := trailingLine(out.String()); got != want {
		t.Errorf("trailing stdout line: got %q, want %q", got, want)
	}

	archive := readBackArchive(t, dir)
	person, ok := archive.Persons[want]
	if !ok {
		t.Fatalf("person %s missing from archive", want)
	}
	if got := person.Properties[glxlib.PersonPropertySex]; got != "male" {
		t.Errorf("sex property: got %v, want male", got)
	}
	name, ok := person.Properties[glxlib.PersonPropertyName].(map[string]any)
	if !ok {
		t.Fatalf("name property: got %T, want map", person.Properties[glxlib.PersonPropertyName])
	}
	if got := name["value"]; got != "Johann Peter Jungk" {
		t.Errorf("name.value: got %v, want %q", got, "Johann Peter Jungk")
	}
	fields, _ := name["fields"].(map[string]any)
	if fields["given"] != "Johann Peter" {
		t.Errorf("name.fields.given: got %v", fields["given"])
	}
}

func TestAdd_PersonRequiresAName(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	err := addPerson(io, &addPersonOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
	})
	if !errors.Is(err, ErrAddPersonNameRequired) {
		t.Errorf("expected ErrAddPersonNameRequired, got %v", err)
	}
}

func TestAdd_PersonBadVocabRejected(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	err := addPerson(io, &addPersonOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Given:            "Jane",
		Sex:              "bogus",
	})
	if !errors.Is(err, ErrAddVocabKeyUnknown) {
		t.Errorf("expected ErrAddVocabKeyUnknown, got %v", err)
	}
}

// TestAdd_BadVocabErrorNamesValidValues covers the rejection message itself:
// a caller who guessed wrong needs the accepted keys and the file that holds
// them, not just the value that was refused.
func TestAdd_BadVocabErrorNamesValidValues(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	common := addCommonOptions{ArchivePath: dir}

	if err := addPerson(io, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-jane-doe",
		Given:   "Jane",
		Surname: "Doe",
	}); err != nil {
		t.Fatalf("addPerson: %v", err)
	}

	// Short vocabulary: every key is listed.
	err := addAssertion(io, &addAssertionOptions{
		addCommonOptions: common,
		SubjectPerson:    "person-jane-doe",
		Property:         "occupation",
		Value:            "Laborer",
		Confidence:       "0",
	})
	if !errors.Is(err, ErrAddVocabKeyUnknown) {
		t.Fatalf("expected ErrAddVocabKeyUnknown, got %v", err)
	}
	for _, want := range []string{"high", "medium", "low", "vocabularies/confidence-levels.glx"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("confidence rejection %q does not mention %q", err, want)
		}
	}

	// Long vocabulary: the list is truncated but still points at the file.
	err = addEvent(io, &addEventOptions{
		addCommonOptions: common,
		Type:             "bogus",
	})
	if !errors.Is(err, ErrAddVocabKeyUnknown) {
		t.Fatalf("expected ErrAddVocabKeyUnknown, got %v", err)
	}
	if !strings.Contains(err.Error(), "more in vocabularies/event-types.glx") {
		t.Errorf("event-type rejection %q does not defer to the vocabulary file", err)
	}

	// A vocabulary with no entries names the file rather than an empty list.
	// Not reachable through the CLI — loading an archive merges the standard
	// defaults in — so the hint is exercised directly.
	empty := vocabKeyHint(glxlib.VocabConfidenceLevels, map[string]*glxlib.VocabularyEntry{})
	if want := "no values defined in vocabularies/confidence-levels.glx"; empty != want {
		t.Errorf("empty-vocabulary hint = %q, want %q", empty, want)
	}
}

// =============================================================================
// add place
// =============================================================================

func TestAdd_PlaceWithParent(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	if err := addPlace(io, &addPlaceOptions{
		ArchivePath: dir, OverrideID: "place-germany",
		Name: "Germany",
		Type: "country",
	}); err != nil {
		t.Fatalf("addPlace germany: %v", err)
	}
	if err := addPlace(io, &addPlaceOptions{
		ArchivePath: dir, OverrideID: "place-enkirch",
		Name:   "Enkirch",
		Type:   "city",
		Parent: "place-germany",
	}); err != nil {
		t.Fatalf("addPlace enkirch: %v", err)
	}

	archive := readBackArchive(t, dir)
	enkirch, ok := archive.Places["place-enkirch"]
	if !ok {
		t.Fatalf("place-enkirch missing")
	}
	if enkirch.ParentID != "place-germany" {
		t.Errorf("parent: got %q, want place-germany", enkirch.ParentID)
	}
}

func TestAdd_PlaceUnknownParentRejected(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	err := addPlace(io, &addPlaceOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Name:             "Enkirch",
		Parent:           "place-nope",
	})
	if !errors.Is(err, ErrAddRefNotFound) {
		t.Errorf("expected ErrAddRefNotFound, got %v", err)
	}
}

// =============================================================================
// add event
// =============================================================================

func TestAdd_EventWithPrincipalAndPlace(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	if err := addPerson(io, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-johann-jungk",
		Given:   "Johann",
		Surname: "Jungk",
	}); err != nil {
		t.Fatalf("addPerson: %v", err)
	}
	if err := addPlace(io, &addPlaceOptions{
		ArchivePath: dir, OverrideID: "place-enkirch",
		Name: "Enkirch",
	}); err != nil {
		t.Fatalf("addPlace: %v", err)
	}
	if err := addEvent(io, &addEventOptions{
		ArchivePath: dir, OverrideID: "event-christening-johann-jungk",
		Type:       "christening",
		Date:       "1725-02-25",
		Place:      "place-enkirch",
		Principals: []string{"person-johann-jungk"},
	}); err != nil {
		t.Fatalf("addEvent: %v", err)
	}

	archive := readBackArchive(t, dir)
	event, ok := archive.Events["event-christening-johann-jungk"]
	if !ok {
		t.Fatalf("event-christening-johann-jungk missing")
	}
	if event.Type != "christening" || event.PlaceID != "place-enkirch" {
		t.Errorf("event fields wrong: %+v", event)
	}
	if got := string(event.Date); got != "1725-02-25" {
		t.Errorf("date: got %q", got)
	}
	if len(event.Participants) != 1 || event.Participants[0].Person != "person-johann-jungk" ||
		event.Participants[0].Role != glxlib.ParticipantRolePrincipal {
		t.Errorf("participants: %+v", event.Participants)
	}
}

func TestAdd_EventRequiresType(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	err := addEvent(io, &addEventOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
	})
	if !errors.Is(err, ErrAddEventTypeRequired) {
		t.Errorf("expected ErrAddEventTypeRequired, got %v", err)
	}
}

func TestAdd_EventRejectsBadParticipantFlag(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	err := addEvent(io, &addEventOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Type:             "marriage",
		Participants:     []string{""},
	})
	if !errors.Is(err, ErrAddParticipantFormat) {
		t.Errorf("expected ErrAddParticipantFormat, got %v", err)
	}
}

// An event with no participant fails the schema's minItems, so `glx validate`
// would refuse the whole archive; add must refuse it and write nothing (#1373).
func TestAdd_EventRequiresParticipant(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	err := addEvent(io, &addEventOptions{
		ArchivePath: dir,
		Type:        "baptism",
		Date:        "1643",
	})
	if !errors.Is(err, ErrAddEventParticipantsRequired) {
		t.Fatalf("expected ErrAddEventParticipantsRequired, got %v", err)
	}
	if n := len(readBackArchive(t, dir).Events); n != 0 {
		t.Errorf("rejected add wrote %d event(s)", n)
	}
}

// Every date flag on every add subcommand is parsed with the GLX date grammar,
// and a value it rejects (or a reversed range) fails the add, writing nothing,
// rather than landing as a `glx validate` warning (#1373).
func TestAdd_RejectsInvalidDates(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addPerson(io, &addPersonOptions{ArchivePath: dir, OverrideID: "pa", Given: "A"}); err != nil {
		t.Fatalf("addPerson: %v", err)
	}
	if err := addSource(io, &addSourceOptions{ArchivePath: dir, OverrideID: "s1", Title: "Register"}); err != nil {
		t.Fatalf("addSource: %v", err)
	}
	if err := addResearchLog(io, &addResearchLogOptions{ArchivePath: dir, OverrideID: "log1", Title: "Log"}); err != nil {
		t.Fatalf("addResearchLog: %v", err)
	}
	before := readBackArchive(t, dir)
	counts := func(a *glxlib.GLXFile) [6]int {
		searches := 0
		for _, l := range a.ResearchLogs {
			searches += len(l.Searches)
		}

		return [6]int{len(a.Events), len(a.Sources), len(a.Citations), len(a.Assertions), len(a.Studies), len(a.ResearchLogs) + searches}
	}
	want := counts(before)

	event := func(date string) func() error {
		return func() error {
			return addEvent(io, &addEventOptions{ArchivePath: dir, Type: "baptism", Date: date, Principals: []string{"pa"}})
		}
	}
	cases := map[string]func() error{
		"event church-day text":   event("Dom. 12 Trin 1643"),
		"event impossible day":    event("1643-02-30"),
		"event julian impossible": event("JULIAN 1643-02-30"),
		"event calendar suffix":   event("1702-01-02 JULIAN"),
		"event reversed range":    event("BET 1700 AND 1650"),
		"source --date":           func() error { return addSource(io, &addSourceOptions{ArchivePath: dir, Title: "Bad", Date: "1643-13"}) },
		"citation --source-date": func() error {
			return addCitation(io, &addCitationOptions{ArchivePath: dir, Source: "s1", Locator: "p. 1", SourceDate: "1643-02-30"})
		},
		"citation --accessed": func() error {
			return addCitation(io, &addCitationOptions{ArchivePath: dir, Source: "s1", Locator: "p. 2", Accessed: "yesterday"})
		},
		"assertion --date": func() error {
			return addAssertion(io, &addAssertionOptions{ArchivePath: dir, SubjectPerson: "pa", Property: "occupation", Value: "smith", Sources: []string{"s1"}, AssertionDate: "1643-02-30"})
		},
		"research-log --date": func() error {
			return addResearchLog(io, &addResearchLogOptions{ArchivePath: dir, Title: "Bad", Date: "1643-02-30"})
		},
		"search --date": func() error {
			return addSearch(io, &addSearchOptions{ArchivePath: dir, Log: "log1", Query: "Schepp", Date: "1643-02-30"})
		},
		"study --date-range": func() error {
			return addStudy(io, &addStudyOptions{ArchivePath: dir, Title: "Bad", DateRange: "FROM 1822 TO 1750"})
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			if err := run(); !errors.Is(err, ErrAddDateInvalid) {
				t.Errorf("expected ErrAddDateInvalid, got %v", err)
			}
		})
	}
	if got := counts(readBackArchive(t, dir)); got != want {
		t.Errorf("rejected adds wrote entities: before %v, after %v", want, got)
	}

	// The error names the flag, the value and the grammar's reason.
	err := event("1643-02-30")()
	if msg := err.Error(); !strings.Contains(msg, `--date "1643-02-30"`) || !strings.Contains(msg, "day is not valid for the month") {
		t.Errorf("error message: %q", msg)
	}
	// A valid Julian date is still accepted.
	if err := event("JULIAN 1643-02-28")(); err != nil {
		t.Errorf("valid JULIAN date rejected: %v", err)
	}
}

// =============================================================================
// add repository / source / citation
// =============================================================================

func TestAdd_RepositorySourceCitationChain(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	if err := addRepository(io, &addRepositoryOptions{
		ArchivePath: dir, OverrideID: "repository-familysearch",
		Name:    "FamilySearch",
		Type:    "database",
		Website: "https://www.familysearch.org",
	}); err != nil {
		t.Fatalf("addRepository: %v", err)
	}
	if err := addSource(io, &addSourceOptions{
		ArchivePath: dir, OverrideID: "source-deutschland-geburten",
		Title:      "Deutschland Geburten",
		Type:       "database",
		Repository: "repository-familysearch",
	}); err != nil {
		t.Fatalf("addSource: %v", err)
	}
	if err := addCitation(io, &addCitationOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Source:           "source-deutschland-geburten",
		URL:              "https://www.familysearch.org/ark:/61903/1:1:C4H8-2DW2",
		Accessed:         "2026-04-20",
		ExternalIDs:      []string{"familysearch:ark:/61903/1:1:C4H8-2DW2"},
	}); err != nil {
		t.Fatalf("addCitation: %v", err)
	}

	archive := readBackArchive(t, dir)
	if _, ok := archive.Repositories["repository-familysearch"]; !ok {
		t.Errorf("repository missing")
	}
	src, ok := archive.Sources["source-deutschland-geburten"]
	if !ok {
		t.Fatalf("source missing")
	}
	if src.RepositoryID != "repository-familysearch" {
		t.Errorf("source repository: got %q", src.RepositoryID)
	}

	var foundCitation *glxlib.Citation
	for _, c := range archive.Citations {
		foundCitation = c
	}
	if foundCitation == nil {
		t.Fatalf("citation missing; archive citations=%+v", archive.Citations)
	}
	if foundCitation.SourceID != "source-deutschland-geburten" {
		t.Errorf("citation source: got %q", foundCitation.SourceID)
	}
	if got := foundCitation.Properties["url"]; got != "https://www.familysearch.org/ark:/61903/1:1:C4H8-2DW2" {
		t.Errorf("citation url: got %v", got)
	}
	extIDs, ok := foundCitation.Properties["external_ids"].([]any)
	if !ok || len(extIDs) != 1 {
		t.Fatalf("external_ids: got %T (%v)", foundCitation.Properties["external_ids"], foundCitation.Properties["external_ids"])
	}
	entry, ok := extIDs[0].(map[string]any)
	if !ok {
		t.Fatalf("external_ids[0] not a structured entry: %T", extIDs[0])
	}
	if entry["value"] != "ark:/61903/1:1:C4H8-2DW2" {
		t.Errorf("external_ids[0].value: got %v", entry["value"])
	}
	fields, _ := entry["fields"].(map[string]any)
	if fields["type"] != "familysearch" {
		t.Errorf("external_ids[0].fields.type: got %v", fields["type"])
	}
}

func TestAdd_PersonRequiresResidencePlaceRef(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	err := addPerson(io, &addPersonOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Given:            "Jane",
		Residence:        "place-nonexistent",
	})
	if !errors.Is(err, ErrAddRefNotFound) {
		t.Errorf("expected ErrAddRefNotFound, got %v", err)
	}
}

func TestAdd_CitationRequiresDistinguisher(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addSource(io, &addSourceOptions{
		ArchivePath: dir, OverrideID: "source-s",
		Title: "S",
	}); err != nil {
		t.Fatalf("setup source: %v", err)
	}
	err := addCitation(io, &addCitationOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Source:           "source-s",
	})
	if !errors.Is(err, ErrAddCitationDistinguisherRequired) {
		t.Errorf("expected ErrAddCitationDistinguisherRequired, got %v", err)
	}
}

func TestAdd_CitationRequiresSource(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	err := addCitation(io, &addCitationOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
	})
	if !errors.Is(err, ErrAddCitationSourceRequired) {
		t.Errorf("expected ErrAddCitationSourceRequired, got %v", err)
	}
}

func TestAdd_CitationBadExternalIDFlag(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addRepository(io, &addRepositoryOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Name:             "R",
	}); err != nil {
		t.Fatalf("setup repo: %v", err)
	}
	if err := addSource(io, &addSourceOptions{
		ArchivePath: dir, OverrideID: "source-s",
		Title: "S",
	}); err != nil {
		t.Fatalf("setup source: %v", err)
	}
	err := addCitation(io, &addCitationOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Source:           "source-s",
		ExternalIDs:      []string{"missing-colon"},
	})
	if !errors.Is(err, ErrAddExternalIDFormat) {
		t.Errorf("expected ErrAddExternalIDFormat, got %v", err)
	}
}

// =============================================================================
// add relationship / assertion
// =============================================================================

func TestAdd_RelationshipParentChild(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	for _, given := range []string{"Father", "Son"} {
		if err := addPerson(io, &addPersonOptions{
			ArchivePath: dir, OverrideID: glxlib.EntityID("person-", given+" Smith"),
			Given:   given,
			Surname: "Smith",
		}); err != nil {
			t.Fatalf("addPerson %s: %v", given, err)
		}
	}
	if err := addRelationship(io, &addRelationshipOptions{
		ArchivePath: dir, OverrideID: "relationship-biological-parent-child-father-smith-son-smith",
		Type:     "biological_parent_child",
		Parents:  []string{"person-father-smith"},
		Children: []string{"person-son-smith"},
	}); err != nil {
		t.Fatalf("addRelationship: %v", err)
	}

	archive := readBackArchive(t, dir)
	rel, ok := archive.Relationships["relationship-biological-parent-child-father-smith-son-smith"]
	if !ok {
		t.Fatalf("relationship missing; have keys: %v", relKeys(archive))
	}
	if rel.Type != "biological_parent_child" {
		t.Errorf("type: %q", rel.Type)
	}
	if len(rel.Participants) != 2 {
		t.Fatalf("participants: %+v", rel.Participants)
	}
}

func relKeys(archive *glxlib.GLXFile) []string {
	out := make([]string, 0, len(archive.Relationships))
	for k := range archive.Relationships {
		out = append(out, k)
	}

	return out
}

func TestAdd_RelationshipRequiresTwoParticipants(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addPerson(io, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-lonely",
		Given: "Lonely",
	}); err != nil {
		t.Fatalf("addPerson: %v", err)
	}
	err := addRelationship(io, &addRelationshipOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Type:             "marriage",
		Spouses:          []string{"person-lonely"},
	})
	if !errors.Is(err, ErrAddRelationshipParticipantsRequired) {
		t.Errorf("expected ErrAddRelationshipParticipantsRequired, got %v", err)
	}
}

func TestAdd_AssertionFactOnEvent(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	if err := addPerson(io, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-johann",
		Given: "Johann",
	}); err != nil {
		t.Fatalf("addPerson: %v", err)
	}
	if err := addEvent(io, &addEventOptions{
		ArchivePath: dir, OverrideID: "event-christening-johann",
		Type:       "christening",
		Principals: []string{"person-johann"},
	}); err != nil {
		t.Fatalf("addEvent: %v", err)
	}
	if err := addAssertion(io, &addAssertionOptions{
		ArchivePath: dir, OverrideID: "assertion-christening-johann-date",
		SubjectEvent: "event-christening-johann",
		Property:     "date",
		Value:        "1725-02-18",
		Confidence:   "medium",
	}); err != nil {
		t.Fatalf("addAssertion: %v", err)
	}

	archive := readBackArchive(t, dir)
	assertion, ok := archive.Assertions["assertion-christening-johann-date"]
	if !ok {
		t.Fatalf("assertion missing; have keys: %v", assertionKeys(archive))
	}
	if assertion.Subject.Event != "event-christening-johann" {
		t.Errorf("subject.event: %q", assertion.Subject.Event)
	}
	if assertion.Property != "date" || assertion.Value != "1725-02-18" {
		t.Errorf("assertion fields: %+v", assertion)
	}
}

func assertionKeys(archive *glxlib.GLXFile) []string {
	out := make([]string, 0, len(archive.Assertions))
	for k := range archive.Assertions {
		out = append(out, k)
	}

	return out
}

func TestAdd_AssertionParticipantPayload(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	for _, given := range []string{"Subject", "Godparent"} {
		if err := addPerson(io, &addPersonOptions{
			ArchivePath: dir, OverrideID: glxlib.EntityID("person-", given),
			Given: given,
		}); err != nil {
			t.Fatalf("addPerson %s: %v", given, err)
		}
	}
	if err := addEvent(io, &addEventOptions{
		ArchivePath: dir, OverrideID: "event-christening-subject",
		Type:       "christening",
		Principals: []string{"person-subject"},
	}); err != nil {
		t.Fatalf("addEvent: %v", err)
	}
	if err := addAssertion(io, &addAssertionOptions{
		ArchivePath: dir, OverrideID: "assertion-christening-subject-godparent",
		SubjectEvent: "event-christening-subject",
		Participant:  "person-godparent:godparent",
	}); err != nil {
		t.Fatalf("addAssertion: %v", err)
	}

	archive := readBackArchive(t, dir)
	assertion, ok := archive.Assertions["assertion-christening-subject-godparent"]
	if !ok {
		t.Fatalf("expected assertion-christening-subject-godparent; have %v", assertionKeys(archive))
	}
	if assertion.Participant == nil {
		t.Fatalf("participant is nil")
	}
	if got := assertion.Participant.Person; got != "person-godparent" {
		t.Errorf("participant.person: %q", got)
	}
	if got := assertion.Participant.Role; got != "godparent" {
		t.Errorf("participant.role: %q", got)
	}
	if assertion.Property != "" || assertion.Value != "" {
		t.Errorf("participant-only assertion should not have property/value; got prop=%q val=%q", assertion.Property, assertion.Value)
	}
}

// An assertion with evidence and no payload says its subject exists (#1376).
func TestAdd_AssertionExistential(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	common := addCommonOptions{ArchivePath: dir}
	if err := addPerson(io, &addPersonOptions{ArchivePath: dir, OverrideID: "person-p", Given: "P"}); err != nil {
		t.Fatalf("addPerson: %v", err)
	}
	if err := addSource(io, &addSourceOptions{ArchivePath: dir, OverrideID: "source-register", Title: "Register"}); err != nil {
		t.Fatalf("addSource: %v", err)
	}

	err := addAssertion(io, &addAssertionOptions{addCommonOptions: common, SubjectPerson: "person-p"})
	if !errors.Is(err, ErrAddAssertionPayloadRequired) {
		t.Errorf("without evidence: expected ErrAddAssertionPayloadRequired, got %v", err)
	}

	err = addAssertion(io, &addAssertionOptions{ArchivePath: dir, OverrideID: "assertion-p-exists", SubjectPerson: "person-p", Sources: []string{"source-register"}})
	if err != nil {
		t.Fatalf("addAssertion: %v", err)
	}
	archive := readBackArchive(t, dir)
	assertion, ok := archive.Assertions["assertion-p-exists"]
	if !ok {
		t.Fatalf("expected assertion-p-exists; have %v", assertionKeys(archive))
	}
	if assertion.Property != "" || assertion.Value != "" || assertion.Participant != nil {
		t.Errorf("existential assertion has a payload: %+v", assertion)
	}
}

// A payload flag given an empty value, as from an unset shell variable, must not
// be read as an existential assertion, and an empty evidence ID cites nothing.
func TestAdd_AssertionRejectsEmptyFlagValues(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts addAssertionOptions
	}{
		{"empty payload flag", addAssertionOptions{PayloadFlagSet: true, Sources: []string{"source-register"}}},
		{"empty source", addAssertionOptions{Sources: []string{""}}},
		{"empty citation", addAssertionOptions{Citations: []string{""}}},
		{"empty media", addAssertionOptions{Media: []string{""}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateAssertionPayload(&tc.opts); !errors.Is(err, ErrAddAssertionPayloadRequired) {
				t.Errorf("expected ErrAddAssertionPayloadRequired, got %v", err)
			}
		})
	}
}

// An empty evidence ID is refused even when another evidence flag has a value.
func TestAdd_AssertionRejectsEmptyEvidenceBesideValidID(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts addAssertionOptions
	}{
		{"empty source", addAssertionOptions{Sources: []string{"source-register", ""}}},
		{"empty citation", addAssertionOptions{Sources: []string{"source-register"}, Citations: []string{""}}},
		{"empty media", addAssertionOptions{Sources: []string{"source-register"}, Media: []string{""}}},
		{"fact payload", addAssertionOptions{Property: "occupation", Value: "smith", Sources: []string{"source-register"}, Citations: []string{""}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateAssertionPayload(&tc.opts); !errors.Is(err, ErrAddAssertionEmptyEvidence) {
				t.Errorf("expected ErrAddAssertionEmptyEvidence, got %v", err)
			}
		})
	}
}

func TestAddAssertionCmd_RecordsEmptyPayloadFlags(t *testing.T) {
	for _, name := range []string{"property", "value", "participant"} {
		t.Run(name, func(t *testing.T) {
			flag := addAssertionCmd.Flags().Lookup(name)
			t.Cleanup(func() {
				flag.Changed = false
				addAssertionOpts.PayloadFlagSet = false
			})
			if err := addAssertionCmd.PreRunE(addAssertionCmd, nil); err != nil {
				t.Fatalf("PreRunE: %v", err)
			}
			if addAssertionOpts.PayloadFlagSet {
				t.Fatal("PayloadFlagSet is true before any payload flag was given")
			}
			if err := addAssertionCmd.Flags().Set(name, ""); err != nil {
				t.Fatalf("set --%s: %v", name, err)
			}
			if err := addAssertionCmd.PreRunE(addAssertionCmd, nil); err != nil {
				t.Fatalf("PreRunE: %v", err)
			}
			if !addAssertionOpts.PayloadFlagSet {
				t.Errorf("an empty --%s was not recorded", name)
			}
		})
	}
}

func TestAdd_AssertionRejectsPartialFactPayload(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addPerson(io, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-p",
		Given: "P",
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	for _, tc := range []struct {
		name     string
		property string
		value    string
	}{
		{"property only", "date", ""},
		{"value only", "", "1850"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := addAssertion(io, &addAssertionOptions{
				addCommonOptions: addCommonOptions{ArchivePath: dir},
				SubjectPerson:    "person-p",
				Property:         tc.property,
				Value:            tc.value,
			})
			if !errors.Is(err, ErrAddAssertionPayloadRequired) {
				t.Errorf("expected ErrAddAssertionPayloadRequired, got %v", err)
			}
		})
	}
}

func TestAdd_AssertionRequiresExactlyOneSubject(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	// Missing
	err := addAssertion(io, &addAssertionOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Property:         "p",
		Value:            "v",
	})
	if !errors.Is(err, ErrAddSubjectRequired) {
		t.Errorf("missing: expected ErrAddSubjectRequired, got %v", err)
	}

	// Two
	if err := addPerson(io, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-p",
		Given: "P",
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := addEvent(io, &addEventOptions{
		ArchivePath: dir, OverrideID: "event-birth-p",
		Type:       "birth",
		Principals: []string{"person-p"},
	}); err != nil {
		t.Fatalf("setup event: %v", err)
	}
	err = addAssertion(io, &addAssertionOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		SubjectPerson:    "person-p",
		SubjectEvent:     "event-birth-p",
		Property:         "p",
		Value:            "v",
	})
	if !errors.Is(err, ErrAddSubjectConflict) {
		t.Errorf("two: expected ErrAddSubjectConflict, got %v", err)
	}
}

func TestAdd_AssertionPayloadConflict(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addPerson(io, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-p",
		Given: "P",
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	err := addAssertion(io, &addAssertionOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		SubjectPerson:    "person-p",
		Property:         "name",
		Value:            "P",
		Participant:      "person-p:witness",
	})
	if !errors.Is(err, ErrAddAssertionPayloadConflict) {
		t.Errorf("expected ErrAddAssertionPayloadConflict, got %v", err)
	}
}

// =============================================================================
// shared behaviors (ID override, --force, --dry-run, --skip-validate)
// =============================================================================

func TestAdd_ExplicitIDCollisionErrorsWithoutForce(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	for i, given := range []string{"A", "B"} {
		opts := &addPersonOptions{
			addCommonOptions: addCommonOptions{ArchivePath: dir, OverrideID: "person-shared"},
			Given:            given,
		}
		err := addPerson(io, opts)
		if i == 0 {
			if err != nil {
				t.Fatalf("first add: %v", err)
			}
		} else {
			if !errors.Is(err, ErrAddEntityExists) {
				t.Errorf("second add: expected ErrAddEntityExists, got %v", err)
			}
		}
	}
}

func TestAdd_ExplicitIDCollisionForceOverwrites(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addPerson(io, &addPersonOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir, OverrideID: "person-shared"},
		Given:            "A",
	}); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := addPerson(io, &addPersonOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir, OverrideID: "person-shared", Force: true},
		Given:            "B",
	}); err != nil {
		t.Fatalf("force: %v", err)
	}
	archive := readBackArchive(t, dir)
	name, ok := archive.Persons["person-shared"].Properties[glxlib.PersonPropertyName].(map[string]any)
	if !ok {
		t.Fatalf("name not a map: %T", archive.Persons["person-shared"].Properties[glxlib.PersonPropertyName])
	}
	if name["value"] != "B" {
		t.Errorf("expected overwrite to B, got %v", name["value"])
	}
}

// TestAdd_GeneratedIDsAreHex checks that every add without --id gives its
// entity an 8-character hex ID, also when the same thing is added twice.
func TestAdd_GeneratedIDsAreHex(t *testing.T) {
	dir := initArchiveDir(t)
	common := addCommonOptions{ArchivePath: dir}
	newID := func(prefix string, add func(*IOStreams) error) string {
		t.Helper()
		io, out, _ := TestIOStreams()
		if err := add(io); err != nil {
			t.Fatalf("add %s: %v", prefix, err)
		}
		id := trailingLine(out.String())
		if !regexp.MustCompile("^" + prefix + "-[0-9a-f]{8}$").MatchString(id) {
			t.Errorf("got ID %q, want %s-<8 hex characters>", id, prefix)
		}

		return id
	}

	jane := func(io *IOStreams) error {
		return addPerson(io, &addPersonOptions{addCommonOptions: common, Given: "Jane"})
	}
	person, other := newID("person", jane), newID("person", jane)
	if person == other {
		t.Errorf("two people share the ID %s", person)
	}
	newID("place", func(io *IOStreams) error {
		return addPlace(io, &addPlaceOptions{addCommonOptions: common, Name: "Leeds"})
	})
	newID("event", func(io *IOStreams) error {
		return addEvent(io, &addEventOptions{addCommonOptions: common, Type: "birth", Principals: []string{person}})
	})
	newID("relationship", func(io *IOStreams) error {
		return addRelationship(io, &addRelationshipOptions{addCommonOptions: common, Type: "marriage", Spouses: []string{person, other}})
	})
	newID("repository", func(io *IOStreams) error {
		return addRepository(io, &addRepositoryOptions{addCommonOptions: common, Name: "Archive"})
	})
	source := newID("source", func(io *IOStreams) error {
		return addSource(io, &addSourceOptions{addCommonOptions: common, Title: "Register"})
	})
	newID("citation", func(io *IOStreams) error {
		return addCitation(io, &addCitationOptions{addCommonOptions: common, Source: source, Locator: "p. 1"})
	})
	newID("assertion", func(io *IOStreams) error {
		return addAssertion(io, &addAssertionOptions{addCommonOptions: common, SubjectPerson: person, Property: "sex", Value: "female", Sources: []string{source}})
	})
	newID("research-log", func(io *IOStreams) error {
		return addResearchLog(io, &addResearchLogOptions{addCommonOptions: common, Title: "Search"})
	})
	newID("study", func(io *IOStreams) error {
		return addStudy(io, &addStudyOptions{addCommonOptions: common, Title: "Study"})
	})
}

func TestAdd_DryRunWritesNothing(t *testing.T) {
	dir := initArchiveDir(t)
	io, out, _ := TestIOStreams()
	before := countFiles(t, filepath.Join(dir, "persons"))

	if err := addPerson(io, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-dryrun", DryRun: true,
		Given: "Dryrun",
	}); err != nil {
		t.Fatalf("addPerson dry: %v", err)
	}

	after := countFiles(t, filepath.Join(dir, "persons"))
	if before != after {
		t.Errorf("dry-run wrote files: before=%d after=%d", before, after)
	}
	if !strings.Contains(out.String(), "(dry run") {
		t.Errorf("output should mention dry-run; got %q", out.String())
	}
	if got := trailingLine(out.String()); got != "person-dryrun" {
		t.Errorf("trailing line: got %q, want person-dryrun", got)
	}
}

// TestAdd_ProgressLineUsesSingularWithSeparator pins the shape of the "Adding"
// line printed by finalizeAdd. The plural EntityType value is the YAML key and
// directory name, not an English noun, and running it straight into the ID read
// as a list ("Adding assertions assertion-death-1807-date"). See issue #1276.
func TestAdd_ProgressLineUsesSingularWithSeparator(t *testing.T) {
	cases := []struct {
		name string
		add  func(*IOStreams, string) error
		want string
	}{
		{
			name: "person",
			add: func(io *IOStreams, dir string) error {
				return addPerson(io, &addPersonOptions{
					ArchivePath: dir,
					OverrideID:  "person-michael-david-hollnagel",
					Given:       "Michael David",
					Surname:     "Hollnagel",
				})
			},
			want: "Adding person: person-michael-david-hollnagel\n",
		},
		{
			name: "place",
			add: func(io *IOStreams, dir string) error {
				return addPlace(io, &addPlaceOptions{
					ArchivePath: dir,
					OverrideID:  "place-liepen",
					Name:        "Liepen",
					Type:        "locality",
				})
			},
			want: "Adding place: place-liepen\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := initArchiveDir(t)
			io, out, _ := TestIOStreams()

			if err := tc.add(io, dir); err != nil {
				t.Fatalf("add %s: %v", tc.name, err)
			}

			if !strings.Contains(out.String(), tc.want) {
				t.Errorf("progress line: got %q, want it to contain %q", out.String(), tc.want)
			}
		})
	}
}

// TestAdd_EveryEntityTypeHasADisplayableSingular guards the label source used by
// finalizeAdd: an EntityType with no Singular() entry would print
// "Adding : person-x". See issue #1276.
func TestAdd_EveryEntityTypeHasADisplayableSingular(t *testing.T) {
	for _, et := range glxlib.AllEntityTypes {
		if et.Singular() == "" {
			t.Errorf("EntityType %s has no Singular(); finalizeAdd would print an empty label", et)
		}
	}
}

func TestAdd_QuietSuppressesDiagnosticsButKeepsIDEcho(t *testing.T) {
	dir := initArchiveDir(t)

	machineOut := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	// Mirror the SystemIOStreams shape when --quiet is set: Out discarded,
	// MachineOut still routed to a real writer.
	streams := &IOStreams{Out: io.Discard, MachineOut: machineOut, ErrOut: errOut}

	if err := addPerson(streams, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-quiet-person",
		Given:   "Quiet",
		Surname: "Person",
	}); err != nil {
		t.Fatalf("addPerson: %v", err)
	}

	if got := strings.TrimSpace(machineOut.String()); got != "person-quiet-person" {
		t.Errorf("MachineOut: got %q, want person-quiet-person", got)
	}
}

func TestAdd_RejectsUnsafeOverrideID(t *testing.T) {
	dir := initArchiveDir(t)
	cases := map[string]string{
		"path traversal":      "../escape",
		"control char":        "person-x\x00bad",
		"too long":            "person-" + strings.Repeat("a", glxlib.MaxEntityIDLength),
		"leading hyphen":      "-leading-hyphen",
		"forbidden character": "person@bad",
	}
	for name, badID := range cases {
		t.Run(name, func(t *testing.T) {
			io, _, _ := TestIOStreams()
			err := addPerson(io, &addPersonOptions{
				addCommonOptions: addCommonOptions{ArchivePath: dir, OverrideID: badID},
				Given:            "Jane",
			})
			if !errors.Is(err, ErrAddInvalidID) {
				t.Errorf("%s: expected ErrAddInvalidID, got %v", name, err)
			}
		})
	}
}

func TestAdd_SkipValidateAllowsStaleArchive(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	// Hand-craft a stale assertion file pointing at a non-existent event so
	// the whole-archive validation pass fails. Without --skip-validate the
	// add must error; with --skip-validate it must succeed.
	stale := "" +
		"assertions:\n" +
		"  assertion-stale:\n" +
		"    subject:\n" +
		"      event: event-missing\n" +
		"    property: date\n" +
		"    value: \"1850\"\n"
	staleDir := filepath.Join(dir, "assertions")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staleDir, "assertion-stale.glx"), []byte(stale), 0o644); err != nil {
		t.Fatalf("write stale: %v", err)
	}

	// Without skip-validate: should fail because the archive doesn't validate
	// post-merge (the new place is fine; the stale assertion is the problem).
	err := addPlace(io, &addPlaceOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Name:             "WithValidate",
	})
	if err == nil {
		t.Errorf("expected whole-archive validation to surface the stale assertion")
	}

	// With skip-validate: should succeed.
	err = addPlace(io, &addPlaceOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir, SkipValidate: true},
		Name:             "SkipValidate",
	})
	if err != nil {
		t.Errorf("with --skip-validate: %v", err)
	}
}

// =============================================================================
// helpers
// =============================================================================

func TestParseParticipantFlag(t *testing.T) {
	tests := []struct {
		in         string
		wantPerson string
		wantRole   string
		wantErr    bool
	}{
		{"person-x:role", "person-x", "role", false},
		{"person-x", "person-x", "", false},
		{"  person-x : role  ", "person-x", "role", false},
		{":role", "", "", true},
		{"person-x:", "", "", true}, // trailing colon == empty role, rejected
		{"", "", "", true},
	}
	for _, tc := range tests {
		gotPerson, gotRole, err := parseParticipantFlag(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%q: expected error", tc.in)
			}

			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tc.in, err)

			continue
		}
		if gotPerson != tc.wantPerson || gotRole != tc.wantRole {
			t.Errorf("%q: got (%q,%q), want (%q,%q)", tc.in, gotPerson, gotRole, tc.wantPerson, tc.wantRole)
		}
	}
}

func TestParseExternalIDFlag(t *testing.T) {
	tests := []struct {
		in      string
		wantT   string
		wantV   string
		wantErr bool
	}{
		{"familysearch:ark:/61903/1:1:C4H8-2DW2", "familysearch", "ark:/61903/1:1:C4H8-2DW2", false},
		{"type:value", "type", "value", false},
		{"missing-colon", "", "", true},
		{":value", "", "", true},
		{"type:", "", "", true},
	}
	for _, tc := range tests {
		gotT, gotV, err := parseExternalIDFlag(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%q: expected error", tc.in)
			}

			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tc.in, err)

			continue
		}
		if gotT != tc.wantT || gotV != tc.wantV {
			t.Errorf("%q: got (%q,%q), want (%q,%q)", tc.in, gotT, gotV, tc.wantT, tc.wantV)
		}
	}
}

func TestAdd_RepositoryHappyPath(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addRepository(io, &addRepositoryOptions{
		ArchivePath: dir, OverrideID: "repository-virginia-state-library",
		Name:       "Virginia State Library",
		Type:       "library",
		Address:    "800 E. Broad St",
		City:       "Richmond",
		State:      "VA",
		PostalCode: "23219",
		Country:    "USA",
		Website:    "https://lva.virginia.gov",
	}); err != nil {
		t.Fatalf("addRepository: %v", err)
	}
	archive := readBackArchive(t, dir)
	repo, ok := archive.Repositories["repository-virginia-state-library"]
	if !ok {
		t.Fatalf("repository missing")
	}
	if repo.Type != "library" || repo.City != "Richmond" || repo.State != "VA" {
		t.Errorf("repository fields wrong: %+v", repo)
	}
}

func TestAdd_SourceHappyPath(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addRepository(io, &addRepositoryOptions{
		ArchivePath: dir, OverrideID: "repository-familysearch",
		Name: "FamilySearch",
		Type: "database",
	}); err != nil {
		t.Fatalf("setup repo: %v", err)
	}
	if err := addSource(io, &addSourceOptions{
		ArchivePath: dir, OverrideID: "source-virginia-marriage-records",
		Title:       "Virginia Marriage Records",
		Type:        "database",
		Repository:  "repository-familysearch",
		Authors:     []string{"FamilySearch"},
		Date:        "1850",
		Description: "Indexed VA marriages",
		Language:    "en",
	}); err != nil {
		t.Fatalf("addSource: %v", err)
	}
	archive := readBackArchive(t, dir)
	source, ok := archive.Sources["source-virginia-marriage-records"]
	if !ok {
		t.Fatalf("source missing")
	}
	if source.RepositoryID != "repository-familysearch" || source.Properties["description"] != "Indexed VA marriages" {
		t.Errorf("source fields wrong: %+v", source)
	}
}

func TestAdd_AssertionSubjects(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	// Seed: person, event, relationship (between two persons), place.
	for _, given := range []string{"A", "B"} {
		if err := addPerson(io, &addPersonOptions{
			ArchivePath: dir, OverrideID: glxlib.EntityID("person-", given),
			Given: given,
		}); err != nil {
			t.Fatalf("addPerson %s: %v", given, err)
		}
	}
	if err := addEvent(io, &addEventOptions{
		ArchivePath: dir, OverrideID: "event-marriage-1850",
		Type:         "marriage",
		Date:         "1850",
		Participants: []string{"person-a:groom", "person-b:bride"},
	}); err != nil {
		t.Fatalf("addEvent: %v", err)
	}
	if err := addRelationship(io, &addRelationshipOptions{
		ArchivePath: dir, OverrideID: "relationship-marriage-a-b",
		Type:    "marriage",
		Spouses: []string{"person-a", "person-b"},
	}); err != nil {
		t.Fatalf("addRelationship: %v", err)
	}
	if err := addPlace(io, &addPlaceOptions{
		ArchivePath: dir, OverrideID: "place-richmond",
		Name: "Richmond",
	}); err != nil {
		t.Fatalf("addPlace: %v", err)
	}

	type subjectCase struct {
		name, subjectPerson, subjectEvent, subjectRelationship, subjectPlace string
		wantPersonField, wantEventField                                      string
		wantRelField, wantPlaceField                                         string
	}
	cases := []subjectCase{
		{name: "subject-person", subjectPerson: "person-a", wantPersonField: "person-a"},
		{name: "subject-event", subjectEvent: "event-marriage-1850", wantEventField: "event-marriage-1850"},
		{name: "subject-relationship", subjectRelationship: "relationship-marriage-a-b", wantRelField: "relationship-marriage-a-b"},
		{name: "subject-place", subjectPlace: "place-richmond", wantPlaceField: "place-richmond"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := addAssertion(io, &addAssertionOptions{
				addCommonOptions:    addCommonOptions{ArchivePath: dir},
				SubjectPerson:       tc.subjectPerson,
				SubjectEvent:        tc.subjectEvent,
				SubjectRelationship: tc.subjectRelationship,
				SubjectPlace:        tc.subjectPlace,
				Property:            "note",
				Value:               tc.name,
			}); err != nil {
				t.Fatalf("addAssertion: %v", err)
			}
			archive := readBackArchive(t, dir)
			var found *glxlib.Assertion
			for _, a := range archive.Assertions {
				if a.Value == tc.name {
					found = a

					break
				}
			}
			if found == nil {
				t.Fatalf("assertion missing for %s", tc.name)
			}
			if found.Subject.Person != tc.wantPersonField {
				t.Errorf("subject.person: got %q, want %q", found.Subject.Person, tc.wantPersonField)
			}
			if found.Subject.Event != tc.wantEventField {
				t.Errorf("subject.event: got %q, want %q", found.Subject.Event, tc.wantEventField)
			}
			if found.Subject.Relationship != tc.wantRelField {
				t.Errorf("subject.relationship: got %q, want %q", found.Subject.Relationship, tc.wantRelField)
			}
			if found.Subject.Place != tc.wantPlaceField {
				t.Errorf("subject.place: got %q, want %q", found.Subject.Place, tc.wantPlaceField)
			}
		})
	}
}

func TestAdd_AssertionRefValidation(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addPerson(io, &addPersonOptions{
		ArchivePath: dir, OverrideID: "person-p",
		Given: "P",
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	for _, tc := range []struct {
		name      string
		sources   []string
		citations []string
		media     []string
	}{
		{name: "bad source", sources: []string{"source-nope"}},
		{name: "bad citation", citations: []string{"citation-nope"}},
		{name: "bad media", media: []string{"media-nope"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := addAssertion(io, &addAssertionOptions{
				addCommonOptions: addCommonOptions{ArchivePath: dir},
				SubjectPerson:    "person-p",
				Property:         "note",
				Value:            "x",
				Sources:          tc.sources,
				Citations:        tc.citations,
				Media:            tc.media,
			})
			if !errors.Is(err, ErrAddRefNotFound) {
				t.Errorf("expected ErrAddRefNotFound, got %v", err)
			}
		})
	}
}

func TestAdd_RequiredFlagErrors(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	type call func() error
	cases := []struct {
		name  string
		run   call
		errIs error
	}{
		{
			name: "place without --name",
			run: func() error {
				return addPlace(io, &addPlaceOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}})
			},
			errIs: ErrAddPlaceNameRequired,
		},
		{
			name: "repository without --name",
			run: func() error {
				return addRepository(io, &addRepositoryOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}})
			},
			errIs: ErrAddRepositoryNameRequired,
		},
		{
			name: "source without --title",
			run: func() error {
				return addSource(io, &addSourceOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}})
			},
			errIs: ErrAddSourceTitleRequired,
		},
		{
			name: "relationship without --type",
			run: func() error {
				return addRelationship(io, &addRelationshipOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}})
			},
			errIs: ErrAddRelationshipTypeRequired,
		},
		{
			name: "citation without --source",
			run: func() error {
				return addCitation(io, &addCitationOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}})
			},
			errIs: ErrAddCitationSourceRequired,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run()
			if !errors.Is(err, tc.errIs) {
				t.Errorf("expected %v, got %v", tc.errIs, err)
			}
		})
	}
}

func TestAdd_BadVocabKeys(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	cases := []struct {
		name string
		run  func() error
	}{
		{name: "place bad type", run: func() error {
			return addPlace(io, &addPlaceOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Name: "X", Type: "bogus"})
		}},
		{name: "repository bad type", run: func() error {
			return addRepository(io, &addRepositoryOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Name: "X", Type: "bogus"})
		}},
		{name: "source bad type", run: func() error {
			return addSource(io, &addSourceOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Title: "X", Type: "bogus"})
		}},
		{name: "event bad type", run: func() error {
			return addEvent(io, &addEventOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Type: "bogus"})
		}},
		{name: "relationship bad type", run: func() error {
			return addRelationship(io, &addRelationshipOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Type: "bogus"})
		}},
		{name: "person bad gender", run: func() error {
			return addPerson(io, &addPersonOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Given: "X", Gender: "bogus"})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run()
			if !errors.Is(err, ErrAddVocabKeyUnknown) {
				t.Errorf("expected ErrAddVocabKeyUnknown, got %v", err)
			}
		})
	}
}

func TestAdd_BadReferences(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	cases := []struct {
		name string
		run  func() error
	}{
		{name: "event bad place", run: func() error {
			return addEvent(io, &addEventOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Type: "birth", Place: "place-nope"})
		}},
		{name: "event bad principal", run: func() error {
			return addEvent(io, &addEventOptions{ArchivePath: dir, Type: "birth", Principals: []string{"person-nope"}})
		}},
		{name: "event bad participant ref", run: func() error {
			return addEvent(io, &addEventOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Type: "birth", Participants: []string{"person-nope:principal"}})
		}},
		{name: "source bad repository", run: func() error {
			return addSource(io, &addSourceOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Title: "X", Repository: "repository-nope"})
		}},
		{name: "citation bad source", run: func() error {
			return addCitation(io, &addCitationOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Source: "source-nope", URL: "x"})
		}},
		{name: "relationship bad start-event", run: func() error {
			return addRelationship(io, &addRelationshipOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Type: "marriage", StartEvent: "event-nope"})
		}},
		{name: "relationship bad parent person", run: func() error {
			return addRelationship(io, &addRelationshipOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Type: "biological_parent_child", Parents: []string{"person-nope"}, Children: []string{"person-nope2"}})
		}},
		{name: "assertion bad subject person", run: func() error {
			return addAssertion(io, &addAssertionOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, SubjectPerson: "person-nope", Property: "p", Value: "v"})
		}},
		{name: "assertion participant bad person", run: func() error {
			// Seed a real subject so subject resolution passes.
			if err := addPerson(io, &addPersonOptions{ArchivePath: dir, OverrideID: "person-real", Given: "Real"}); err != nil {
				return err
			}

			return addAssertion(io, &addAssertionOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, SubjectPerson: "person-real", Participant: "person-nope:witness"})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run()
			if !errors.Is(err, ErrAddRefNotFound) {
				t.Errorf("expected ErrAddRefNotFound, got %v", err)
			}
		})
	}
}

func TestAdd_RelationshipParticipantFlagAndBadRole(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	for _, given := range []string{"X", "Y"} {
		if err := addPerson(io, &addPersonOptions{ArchivePath: dir, OverrideID: glxlib.EntityID("person-", given), Given: given}); err != nil {
			t.Fatalf("setup person %s: %v", given, err)
		}
	}

	// Happy path: --participant person-id:role twice.
	if err := addRelationship(io, &addRelationshipOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Type:             "sibling",
		Participants:     []string{"person-x:sibling", "person-y:sibling"},
	}); err != nil {
		t.Fatalf("addRelationship via participants: %v", err)
	}

	// Bad role rejected.
	err := addRelationship(io, &addRelationshipOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Type:             "sibling",
		Participants:     []string{"person-x:bogusrole", "person-y:bogusrole"},
	})
	if !errors.Is(err, ErrAddVocabKeyUnknown) {
		t.Errorf("expected ErrAddVocabKeyUnknown for bad role, got %v", err)
	}
}

func TestAdd_PlaceWithCoordinates(t *testing.T) {
	dir := initArchiveDir(t)

	addPlaceLat = 49.97
	addPlaceLng = 7.13
	addPlaceLatSet = true
	addPlaceLngSet = true
	addPlaceOpts = addPlaceOptions{
		ArchivePath: dir, OverrideID: "place-enkirch", SkipValidate: true,
		Name: "Enkirch",
		Type: "city",
	}
	t.Cleanup(func() {
		addPlaceLat, addPlaceLng = 0, 0
		addPlaceLatSet, addPlaceLngSet = false, false
		addPlaceOpts = addPlaceOptions{}
	})

	if err := runAddPlace(nil, nil); err != nil {
		t.Fatalf("runAddPlace: %v", err)
	}

	archive := readBackArchive(t, dir)
	place, ok := archive.Places["place-enkirch"]
	if !ok {
		t.Fatalf("place-enkirch missing")
	}
	if place.Latitude == nil || *place.Latitude != 49.97 {
		t.Errorf("latitude: %v", place.Latitude)
	}
	if place.Longitude == nil || *place.Longitude != 7.13 {
		t.Errorf("longitude: %v", place.Longitude)
	}
}

func TestAdd_AssertionWithEvidence(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()

	if err := addPerson(io, &addPersonOptions{ArchivePath: dir, OverrideID: "person-p", Given: "P"}); err != nil {
		t.Fatalf("setup person: %v", err)
	}
	if err := addRepository(io, &addRepositoryOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Name: "R"}); err != nil {
		t.Fatalf("setup repo: %v", err)
	}
	if err := addSource(io, &addSourceOptions{ArchivePath: dir, OverrideID: "source-s", Title: "S"}); err != nil {
		t.Fatalf("setup source: %v", err)
	}
	if err := addCitation(io, &addCitationOptions{addCommonOptions: addCommonOptions{ArchivePath: dir}, Source: "source-s", URL: "https://x"}); err != nil {
		t.Fatalf("setup citation: %v", err)
	}
	citationID := ""
	for id := range readBackArchive(t, dir).Citations {
		citationID = id

		break
	}

	if err := addAssertion(io, &addAssertionOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir, Notes: []string{"researcher note"}},
		SubjectPerson:    "person-p",
		Property:         "note",
		Value:            "evidence",
		Sources:          []string{"source-s"},
		Citations:        []string{citationID},
		Confidence:       "high",
		Status:           "accepted",
	}); err != nil {
		t.Fatalf("addAssertion: %v", err)
	}

	archive := readBackArchive(t, dir)
	var a *glxlib.Assertion
	for _, ent := range archive.Assertions {
		if ent.Property == "note" && ent.Value == "evidence" {
			a = ent

			break
		}
	}
	if a == nil {
		t.Fatalf("evidence assertion missing")
	}
	if len(a.Sources) != 1 || a.Sources[0] != "source-s" {
		t.Errorf("sources: %v", a.Sources)
	}
	if len(a.Citations) != 1 || a.Citations[0] != citationID {
		t.Errorf("citations: %v", a.Citations)
	}
	if a.Confidence != "high" || a.Status != "accepted" {
		t.Errorf("confidence/status: %q / %q", a.Confidence, a.Status)
	}
	if len(a.Notes) != 1 || a.Notes[0] != "researcher note" {
		t.Errorf("notes: %v", a.Notes)
	}
}

func TestAdd_CitationWithRepository(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, _ := TestIOStreams()
	if err := addRepository(io, &addRepositoryOptions{
		ArchivePath: dir, OverrideID: "repository-r",
		Name: "R",
	}); err != nil {
		t.Fatalf("setup repo: %v", err)
	}
	if err := addSource(io, &addSourceOptions{
		ArchivePath: dir, OverrideID: "source-s",
		Title: "S",
	}); err != nil {
		t.Fatalf("setup source: %v", err)
	}
	if err := addCitation(io, &addCitationOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir},
		Source:           "source-s",
		Repository:       "repository-r",
		Locator:          "p. 42",
		SourceDate:       "1850",
	}); err != nil {
		t.Fatalf("addCitation: %v", err)
	}
	archive := readBackArchive(t, dir)
	var cit *glxlib.Citation
	for _, c := range archive.Citations {
		cit = c

		break
	}
	if cit == nil {
		t.Fatalf("citation missing")
	}
	if cit.RepositoryID != "repository-r" {
		t.Errorf("citation.repository: got %q", cit.RepositoryID)
	}
	if cit.Properties["locator"] != "p. 42" || cit.Properties["source_date"] != "1850" {
		t.Errorf("citation properties wrong: %+v", cit.Properties)
	}
}

// TestAdd_CobraWrappersDelegateCleanly drives each of the eight runAdd* cobra
// handlers end-to-end so they aren't dead weight in coverage. Each handler is
// a thin pass-through to its addX runner; this test sets the package-level
// option vars and invokes the handler directly. The actual entity-add
// behavior is covered by the TestAdd_* tests above; this test only asserts
// that no handler returns an error on a valid invocation, locking in the
// "thin wrapper" contract from glx/AGENTS.md.
func TestAdd_CobraWrappersDelegateCleanly(t *testing.T) {
	dir := initArchiveDir(t)

	addPersonOpts = addPersonOptions{
		ArchivePath: dir, OverrideID: "person-wrapper", SkipValidate: true,
		Given: "Wrapper",
	}
	if err := runAddPerson(nil, nil); err != nil {
		t.Fatalf("runAddPerson: %v", err)
	}

	addPlaceOpts = addPlaceOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir, SkipValidate: true},
		Name:             "Wrapperville",
	}
	if err := runAddPlace(nil, nil); err != nil {
		t.Fatalf("runAddPlace: %v", err)
	}

	addEventOpts = addEventOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir, SkipValidate: true},
		Type:             "birth",
		Principals:       []string{"person-wrapper"},
	}
	if err := runAddEvent(nil, nil); err != nil {
		t.Fatalf("runAddEvent: %v", err)
	}

	addRepoOpts = addRepositoryOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir, SkipValidate: true},
		Name:             "Wrapper Repo",
	}
	if err := runAddRepository(nil, nil); err != nil {
		t.Fatalf("runAddRepository: %v", err)
	}

	addSourceOpts = addSourceOptions{
		ArchivePath: dir, OverrideID: "source-wrapper-source", SkipValidate: true,
		Title: "Wrapper Source",
	}
	if err := runAddSource(nil, nil); err != nil {
		t.Fatalf("runAddSource: %v", err)
	}

	addCitationOpts = addCitationOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir, SkipValidate: true},
		Source:           "source-wrapper-source",
		Locator:          "p. 1",
	}
	if err := runAddCitation(nil, nil); err != nil {
		t.Fatalf("runAddCitation: %v", err)
	}

	// Need a second person for the relationship.
	addPersonOpts = addPersonOptions{
		ArchivePath: dir, OverrideID: "person-other", SkipValidate: true,
		Given: "Other",
	}
	if err := runAddPerson(nil, nil); err != nil {
		t.Fatalf("runAddPerson (second): %v", err)
	}

	addRelOpts = addRelationshipOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir, SkipValidate: true},
		Type:             "sibling",
		Participants:     []string{"person-wrapper:sibling", "person-other:sibling"},
	}
	if err := runAddRelationship(nil, nil); err != nil {
		t.Fatalf("runAddRelationship: %v", err)
	}

	addAssertionOpts = addAssertionOptions{
		addCommonOptions: addCommonOptions{ArchivePath: dir, SkipValidate: true},
		SubjectPerson:    "person-wrapper",
		Property:         "note",
		Value:            "wrapped",
	}
	if err := runAddAssertion(nil, nil); err != nil {
		t.Fatalf("runAddAssertion: %v", err)
	}

	// Reset package-level option vars so subsequent tests start clean.
	t.Cleanup(func() {
		addPersonOpts = addPersonOptions{}
		addPlaceOpts = addPlaceOptions{}
		addEventOpts = addEventOptions{}
		addRepoOpts = addRepositoryOptions{}
		addSourceOpts = addSourceOptions{}
		addCitationOpts = addCitationOptions{}
		addRelOpts = addRelationshipOptions{}
		addAssertionOpts = addAssertionOptions{}
	})
}

// TestAdd_RelationshipRefusesDuplicate checks that a second relationship of
// the same type between the same participants in the same roles is refused
// naming the existing one, and accepted with --force (#1506).
func TestAdd_RelationshipRefusesDuplicate(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, errOut := TestIOStreams()
	for _, given := range []string{"Hans", "Ann"} {
		if err := addPerson(io, &addPersonOptions{
			ArchivePath: dir, OverrideID: glxlib.EntityID("person-", given),
			Given: given,
		}); err != nil {
			t.Fatalf("addPerson: %v", err)
		}
	}
	opts := func(id string, force bool) *addRelationshipOptions {
		return &addRelationshipOptions{
			ArchivePath: dir,
			OverrideID:  id,
			Force:       force,
			Type:        "parent_child",
			Parents:     []string{"person-hans"},
			Children:    []string{"person-ann"},
		}
	}
	if err := addRelationship(io, opts("rel-1", false)); err != nil {
		t.Fatalf("first addRelationship: %v", err)
	}

	err := addRelationship(io, opts("rel-2", false))
	if !errors.Is(err, ErrAddRelationshipDuplicate) {
		t.Fatalf("expected ErrAddRelationshipDuplicate, got %v", err)
	}
	if !strings.Contains(err.Error(), "rel-1") {
		t.Errorf("error should name rel-1: %v", err)
	}

	// Replacing rel-1 in place with --force is not a duplicate of itself.
	if err := addRelationship(io, opts("rel-1", true)); err != nil {
		t.Fatalf("overwrite rel-1: %v", err)
	}

	if err := addRelationship(io, opts("rel-2", true)); err != nil {
		t.Fatalf("addRelationship --force: %v", err)
	}
	if !strings.Contains(errOut.String(), "rel-2 duplicates rel-1") {
		t.Errorf("expected a duplicate warning on stderr, got %q", errOut.String())
	}
}

// TestAdd_RelationshipRefusesRecordedLinks checks that a parent-child
// relationship whose every link another relationship already records is
// refused, and one that adds a new link beside a recorded one is accepted
// with a warning (#1506).
func TestAdd_RelationshipRefusesRecordedLinks(t *testing.T) {
	dir := initArchiveDir(t)
	io, _, errOut := TestIOStreams()
	for _, given := range []string{"Hans", "Maria", "Ann", "Kurt"} {
		if err := addPerson(io, &addPersonOptions{ArchivePath: dir, OverrideID: glxlib.EntityID("person-", given), Given: given}); err != nil {
			t.Fatalf("addPerson: %v", err)
		}
	}
	if err := addRelationship(io, &addRelationshipOptions{
		ArchivePath: dir, OverrideID: "rel-family", Type: "parent_child",
		Parents: []string{"person-hans", "person-maria"}, Children: []string{"person-ann"},
	}); err != nil {
		t.Fatalf("family addRelationship: %v", err)
	}

	err := addRelationship(io, &addRelationshipOptions{
		ArchivePath: dir, OverrideID: "rel-father", Type: "parent_child",
		Parents: []string{"person-hans"}, Children: []string{"person-ann"},
	})
	if !errors.Is(err, ErrAddRelationshipDuplicate) {
		t.Fatalf("expected ErrAddRelationshipDuplicate, got %v", err)
	}
	if !strings.Contains(err.Error(), "rel-family") {
		t.Errorf("error should name rel-family: %v", err)
	}

	if err := addRelationship(io, &addRelationshipOptions{
		ArchivePath: dir, OverrideID: "rel-father", Type: "parent_child",
		Parents: []string{"person-hans"}, Children: []string{"person-ann", "person-kurt"},
	}); err != nil {
		t.Fatalf("partly new addRelationship: %v", err)
	}
	if !strings.Contains(errOut.String(), "person-hans to person-ann in rel-family") {
		t.Errorf("expected a recorded-link warning on stderr, got %q", errOut.String())
	}
}

func TestFinalizeAdd_RefusesOccupiedDestination(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(strconv.FormatBool(force), func(t *testing.T) {
			dir := initArchiveDir(t)
			streams, out, _ := TestIOStreams()
			streams.Out = io.Discard
			loaded, err := loadAddContext(streams, dir)
			require.NoError(t, err)
			partial := &glxlib.GLXFile{Places: map[string]*glxlib.Place{"place-new": {Name: "New"}}}
			// An occupied destination is supplied directly to the writer; no
			// concurrent process or timing-dependent reproduction is needed.
			path := filepath.Join(dir, "places", "place-new.glx")
			require.NoError(t, os.MkdirAll(filepath.Dir(path), dirPermissions))
			require.NoError(t, os.WriteFile(path, []byte("original"), filePermissions))
			err = finalizeAdd(streams, &addCommonOptions{ArchivePath: dir, OverrideID: "place-new", Force: force}, loaded, glxlib.EntityTypePlaces, "place-new", partial)
			require.ErrorIs(t, err, ErrAddEntityExists)
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, "original", string(data))
			assert.Empty(t, out.String(), "a failed add must not echo an ID")
		})
	}
}

func TestFinalizeAdd_ForceRefusesChangedFile(t *testing.T) {
	dir := initArchiveDir(t)
	streams, _, _ := TestIOStreams()
	require.NoError(t, addPlace(streams, &addPlaceOptions{ArchivePath: dir, OverrideID: "place-x", Name: "Original"}))
	loaded, err := loadAddContext(streams, dir)
	require.NoError(t, err)
	path := filepath.Join(dir, "places", "place-x.glx")
	changed := []byte("places:\n  place-x:\n    name: Changed\n")
	require.NoError(t, os.WriteFile(path, changed, filePermissions))
	partial := &glxlib.GLXFile{Places: map[string]*glxlib.Place{"place-x": {Name: "Replacement"}}}
	err = finalizeAdd(streams, &addCommonOptions{ArchivePath: dir, OverrideID: "place-x", Force: true}, loaded, glxlib.EntityTypePlaces, "place-x", partial)
	require.ErrorIs(t, err, ErrRenameFileChanged)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, changed, data)
}

func TestAdd_PlaceForcePreservesDatedValues(t *testing.T) {
	dir := initArchiveDir(t)
	streams, _, _ := TestIOStreams()
	original := temporalParentArchive()
	original.Places["place-wayne-in"].Properties = map[string]any{
		"population": []any{map[string]any{"value": 100, "date": "1814"}},
	}
	require.NoError(t, writeMultiFileArchive(dir, original, false))
	before := readBackArchive(t, dir).Places["place-wayne-in"]
	err := addPlace(streams, &addPlaceOptions{
		ArchivePath: dir, OverrideID: "place-wayne-in", Force: true, Notes: []string{"Updated description"},
		Name: "Updated County",
	})
	require.NoError(t, err)
	after := readBackArchive(t, dir).Places["place-wayne-in"]
	assert.Equal(t, "Updated County", after.Name)
	assert.Equal(t, before.ParentHistory, after.ParentHistory)
	assert.Equal(t, before.Properties, after.Properties)
	assert.Equal(t, before.Type, after.Type)
	assert.Equal(t, before.EffectiveParentID(), after.EffectiveParentID())
	assert.Equal(t, glxlib.NoteList{"Updated description"}, after.Notes)
}

func TestAdd_PlaceForceRefusesTemporalParentReplacement(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		t.Run(strconv.FormatBool(dryRun), func(t *testing.T) {
			dir := initArchiveDir(t)
			streams, _, _ := TestIOStreams()
			require.NoError(t, writeMultiFileArchive(dir, temporalParentArchive(), false))
			before, err := collectGLXFilesFromDir(dir)
			require.NoError(t, err)
			err = addPlace(streams, &addPlaceOptions{
				ArchivePath: dir, OverrideID: "place-wayne-in", Force: true, DryRun: dryRun, SkipValidate: true,
				Name: "Updated County", Parent: "place-indiana",
			})
			require.ErrorIs(t, err, ErrAddTemporalParentReplace)
			after, err := collectGLXFilesFromDir(dir)
			require.NoError(t, err)
			assert.Equal(t, before, after)
		})
	}
}

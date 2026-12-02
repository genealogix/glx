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
	"os"
	"sort"
	"strings"
	"unicode/utf8"

	glxlib "github.com/genealogix/glx/go-glx"
	"github.com/genealogix/glx/go-glx/glxdate"
)

// timelineEntry represents a single row in the timeline output.
type timelineEntry struct {
	Date         string `json:"date"`      // Raw date string for display
	SortKey      string `json:"sort_key"`  // Normalized string for chronological sorting
	Label        string `json:"label"`     // e.g., "Birth", "Marriage", "Birth of child (Jane)"
	Detail       string `json:"detail"`    // Place or other context
	EventID      string `json:"event_id"`  // For deduplication
	IsFamily     bool   `json:"is_family"` // Whether this came from relationship traversal
	EventType    string `json:"event_type,omitempty"`
	EventSubtype string `json:"event_subtype,omitempty"`
	Title        string `json:"title,omitempty"`
}

// familyRelationshipTypes defines which relationship types count as "family"
// for the purpose of timeline event collection.
var familyRelationshipTypes = map[string]bool{
	glxlib.RelationshipTypeMarriage:              true,
	glxlib.RelationshipTypeCivilUnion:            true,
	glxlib.RelationshipTypeCommonLawMarriage:     true,
	glxlib.RelationshipTypePartner:               true,
	glxlib.RelationshipTypeParentChild:           true,
	glxlib.RelationshipTypeBiologicalParentChild: true,
	glxlib.RelationshipTypeAdoptiveParentChild:   true,
	glxlib.RelationshipTypeFosterParentChild:     true,
	glxlib.RelationshipTypeStepParent:            true,
	glxlib.RelationshipTypeGuardian:              true,
}

// showTimeline loads an archive and displays a chronological timeline for a person.
func showTimeline(archivePath, personQuery string, includeFamily bool, jsonOutput ...bool) error {
	archive, err := loadArchiveForTimeline(archivePath)
	if err != nil {
		return err
	}
	if explorationJSONEnabled(jsonOutput) {
		return printExplorationJSON(buildTimelineJSON(archive, personQuery, includeFamily))
	}

	personID, _, err := findPersonForTimeline(archive, personQuery)
	if err != nil {
		return err
	}

	entries := collectTimelineEntries(personID, archive, includeFamily)
	printTimeline(personID, extractPersonName(archive.Persons[personID]), entries)

	return nil
}

// loadArchiveForTimeline loads an archive from a path (directory or single file).
func loadArchiveForTimeline(path string) (*glxlib.GLXFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot access path: %w", err)
	}

	if info.IsDir() {
		archive, duplicates, err := LoadArchiveCached(path)
		if err != nil {
			return nil, fmt.Errorf("failed to load archive: %w", err)
		}
		for _, d := range duplicates {
			fmt.Fprintf(os.Stderr, "Warning: %s\n", d)
		}

		return archive, nil
	}

	return readSingleFileArchive(path, false)
}

// findPersonForTimeline looks up a person by exact ID or name substring.
func findPersonForTimeline(archive *glxlib.GLXFile, query string) (string, *glxlib.Person, error) {
	// Exact ID match
	if person, ok := archive.Persons[query]; ok {
		if person == nil {
			return "", nil, fmt.Errorf("person %q exists in archive but has no data", query)
		}

		return query, person, nil
	}

	// Name substring search (case-insensitive)
	lowerQuery := strings.ToLower(query)
	var matches []string

	for id, person := range archive.Persons {
		name := extractPersonName(person)
		if strings.Contains(strings.ToLower(name), lowerQuery) {
			matches = append(matches, id)
		}
	}

	sort.Strings(matches)

	switch len(matches) {
	case 0:
		return "", nil, fmt.Errorf("no person found matching %q", query)
	case 1:
		return matches[0], archive.Persons[matches[0]], nil
	default:
		var lines []string
		for _, id := range matches {
			name := extractPersonName(archive.Persons[id])
			lines = append(lines, fmt.Sprintf("  %s  %s", id, name))
		}

		return "", nil, fmt.Errorf("multiple persons match %q:\n%s\nUse an exact person ID to disambiguate", query, strings.Join(lines, "\n"))
	}
}

// collectTimelineEntries gathers all timeline events for a person.
func collectTimelineEntries(personID string, archive *glxlib.GLXFile, includeFamily bool) []timelineEntry {
	direct := collectDirectEvents(personID, archive)

	var family []timelineEntry
	if includeFamily {
		family = collectFamilyEvents(personID, archive)
	}

	entries := deduplicateEntries(direct, family)
	sortTimelineEntries(entries)

	return entries
}

// collectDirectEvents finds all events where the person is a participant.
// An event that is someone else's record (a child's burial with the person as
// parent, a godchild's baptism, a wife's death with the person as spouse) is
// labeled with whose record it is and the person's role, "Burial of Michell
// Father (parent)", so it never reads as the person's own (#1363).
func collectDirectEvents(personID string, archive *glxlib.GLXFile) []timelineEntry {
	var entries []timelineEntry

	ids := sortedKeys(archive.Events)
	for _, id := range ids {
		event := archive.Events[id]
		if event == nil {
			continue
		}

		participation, role, ok := glxlib.EventParticipation(event, personID, archive.ParticipantRoles)
		if !ok {
			continue
		}

		date := string(event.Date)
		label := formatEventTypeLabel(event.Type)
		subtype, _ := event.Properties["event_subtype"].(string)
		if strings.TrimSpace(subtype) != "" {
			label += ": " + subtype
		}
		if !participation.OwnRecord {
			label = glxlib.AppearanceLabel(event, archive) + " (" + role + ")"
		}
		detail := timelineResolvePlaceName(event.PlaceID, archive)

		entries = append(entries, timelineEntry{
			Date:      date,
			SortKey:   dateSortKey(date),
			Label:     label,
			Detail:    detail,
			EventID:   id,
			IsFamily:  false,
			EventType: event.Type, EventSubtype: subtype, Title: event.Title,
		})
	}

	return entries
}

// collectFamilyEvents finds events for related persons via relationship traversal.
func collectFamilyEvents(personID string, archive *glxlib.GLXFile) []timelineEntry {
	var entries []timelineEntry

	related := findRelatedPersons(personID, archive)
	for _, rel := range related {
		relEntries := relatedPersonTimelineEvents(rel, archive)
		entries = append(entries, relEntries...)
	}

	return entries
}

// relatedPerson describes a person related to the target through a relationship.
type relatedPerson struct {
	PersonID string // The related person's ID
	Name     string // Display name
	Relation string // one of the relation* constants
}

// findRelatedPersons traverses relationships to find family members.
func findRelatedPersons(personID string, archive *glxlib.GLXFile) []relatedPerson {
	var related []relatedPerson
	seen := make(map[string]bool) // Avoid duplicate related persons
	standings := glxlib.NewRelationshipStandingIndex(archive)

	relIDs := sortedKeys(archive.Relationships)
	for _, relID := range relIDs {
		rel := archive.Relationships[relID]
		if rel == nil || !familyRelationshipTypes[rel.Type] {
			continue
		}

		// Check if target person is a participant
		targetIdx := -1
		for i, p := range rel.Participants {
			if p.Person == personID {
				targetIdx = i

				break
			}
		}
		if targetIdx < 0 {
			continue
		}

		targetRole := rel.Participants[targetIdx].Role

		// Determine relation type based on relationship type and target's role
		for i, p := range rel.Participants {
			if i == targetIdx || p.Person == "" {
				continue
			}
			if seen[p.Person] {
				continue
			}

			relation := inferRelation(rel.Type, targetRole, p.Role)
			if relation == "" {
				continue
			}
			// A relationship the archive has disproven is a rejected
			// alternative; its events don't belong on this timeline.
			if standings.Link(relID, personID, p.Person) == glxlib.RelationshipStandingDisproven {
				continue
			}

			name := "(unknown)"
			if person, ok := archive.Persons[p.Person]; ok && person != nil {
				name = extractPersonName(person)
			}

			seen[p.Person] = true
			related = append(related, relatedPerson{
				PersonID: p.Person,
				Name:     name,
				Relation: relation,
			})
		}
	}

	return related
}

// Relations findRelatedPersons can report, which select the family events a
// timeline borrows from the related person.
const (
	relationSpouse     = "spouse"
	relationChild      = "child"
	relationParent     = "parent"
	relationStepchild  = "stepchild"
	relationStepparent = "stepparent"
	relationWard       = "ward"
	relationGuardian   = "guardian"
)

// Guardianship participant-role keys. They are matched by key so archives that
// define them (or a standard vocabulary that adds them) work unchanged.
const (
	roleKeyGuardian = "guardian"
	roleKeyWard     = "ward"
)

// inferRelation determines how the other participant relates to the target
// person, from the relationship type and both roles. It returns "" when the
// roles don't say which way the relationship runs.
func inferRelation(relType, targetRole, otherRole string) string {
	switch {
	case isMarriageType(relType):
		return relationSpouse
	case relType == glxlib.RelationshipTypeGuardian:
		return guardianRelation(targetRole, otherRole)
	case isParentChildType(relType):
		relation := parentChildRelation(targetRole, otherRole)
		if relation == "" {
			return ""
		}
		if relType == glxlib.RelationshipTypeStepParent || glxlib.IsStepRole(targetRole) || glxlib.IsStepRole(otherRole) {
			if relation == relationChild {
				return relationStepchild
			}

			return relationStepparent
		}

		return relation
	default:
		return ""
	}
}

// parentChildRelation reads a parent-child relationship's roles: the target's
// own role decides when it is a parent- or child-side role, otherwise the
// other person's role does, otherwise the direction is ambiguous ("").
func parentChildRelation(targetRole, otherRole string) string {
	switch {
	case glxlib.IsParentSideRole(targetRole):
		return relationChild
	case glxlib.IsChildSideRole(targetRole):
		return relationParent
	case glxlib.IsParentSideRole(otherRole):
		return relationParent
	case glxlib.IsChildSideRole(otherRole):
		return relationChild
	default:
		return ""
	}
}

// guardianRelation reads a guardian relationship's roles. guardian/ward are
// the guardianship roles; parent/child are accepted too, since archives
// written before guardianship roles existed used them. Any other role pair is
// ambiguous and yields "" rather than guessing a direction.
func guardianRelation(targetRole, otherRole string) string {
	isGuardian := func(role string) bool {
		return strings.EqualFold(role, roleKeyGuardian) || strings.EqualFold(role, glxlib.ParticipantRoleParent)
	}
	isWard := func(role string) bool {
		return strings.EqualFold(role, roleKeyWard) || strings.EqualFold(role, glxlib.ParticipantRoleChild)
	}
	switch {
	case isGuardian(targetRole):
		return relationWard
	case isWard(targetRole):
		return relationGuardian
	case isGuardian(otherRole):
		return relationGuardian
	case isWard(otherRole):
		return relationWard
	default:
		return ""
	}
}

func isMarriageType(relType string) bool {
	return glxlib.IsCoupleRelationshipType(relType)
}

func isParentChildType(relType string) bool {
	switch relType {
	case glxlib.RelationshipTypeParentChild, glxlib.RelationshipTypeBiologicalParentChild,
		glxlib.RelationshipTypeAdoptiveParentChild, glxlib.RelationshipTypeFosterParentChild,
		glxlib.RelationshipTypeStepParent:
		return true
	}

	return false
}

// relatedPersonTimelineEvents selects which events to include for a related person.
func relatedPersonTimelineEvents(rel relatedPerson, archive *glxlib.GLXFile) []timelineEntry {
	var entries []timelineEntry

	// Determine which event types to include based on the relation
	var includeTypes map[string]string // event type -> label template
	switch rel.Relation {
	case relationSpouse:
		includeTypes = map[string]string{
			"birth": "Birth of spouse (%s)",
			"death": "Death of spouse (%s)",
		}
	case relationChild:
		includeTypes = map[string]string{
			"birth": "Birth of child (%s)",
			"death": "Death of child (%s)",
		}
	case relationParent:
		includeTypes = map[string]string{
			"death": "Death of parent (%s)",
		}
	case relationStepchild:
		includeTypes = map[string]string{
			"death": "Death of stepchild (%s)",
		}
	case relationStepparent:
		includeTypes = map[string]string{
			"death": "Death of stepparent (%s)",
		}
	case relationWard:
		includeTypes = map[string]string{
			"death": "Death of ward (%s)",
		}
	case relationGuardian:
		includeTypes = map[string]string{
			"death": "Death of guardian (%s)",
		}
	default:
		return nil
	}

	ids := sortedKeys(archive.Events)
	for _, id := range ids {
		event := archive.Events[id]
		// Only the relative's own birth or death: a wife entered as spouse on
		// her husband's death is not "Death of spouse" (#1363).
		if participation, _, ok := glxlib.EventParticipation(event, rel.PersonID, archive.ParticipantRoles); !ok || !participation.OwnRecord {
			continue
		}

		eventType := strings.ToLower(event.Type)
		labelTemplate, ok := includeTypes[eventType]
		if !ok {
			continue
		}

		date := string(event.Date)
		label := fmt.Sprintf(labelTemplate, rel.Name)
		subtype, _ := event.Properties["event_subtype"].(string)
		detail := timelineResolvePlaceName(event.PlaceID, archive)

		entries = append(entries, timelineEntry{
			Date:      date,
			SortKey:   dateSortKey(date),
			Label:     label,
			Detail:    detail,
			EventID:   id,
			IsFamily:  true,
			EventType: event.Type, EventSubtype: subtype, Title: event.Title,
		})
	}

	return entries
}

// deduplicateEntries merges direct and family entries, preferring direct over family
// when both reference the same event.
func deduplicateEntries(direct, family []timelineEntry) []timelineEntry {
	seen := make(map[string]bool)
	result := make([]timelineEntry, 0, len(direct)+len(family))

	for i := range direct {
		e := &direct[i]
		if e.EventID != "" {
			seen[e.EventID] = true
		}
		result = append(result, *e)
	}

	for i := range family {
		e := &family[i]
		if e.EventID != "" && seen[e.EventID] {
			continue
		}
		result = append(result, *e)
	}

	return result
}

// timelineDateColumnWidth is the narrowest date column the timeline prints,
// wide enough for "September 30, 1850".
const timelineDateColumnWidth = 18

// sortTimelineEntries sorts entries chronologically, with undated entries last.
func sortTimelineEntries(entries []timelineEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].SortKey < entries[j].SortKey
	})
}

// dateSortKey orders Gregorian and Julian observations on one day axis. A
// BEF bound sorts before the date it bounds; an AFT observation sorts after
// its written precision. A calendar with no conversion to that axis cannot be
// placed among those dates, so its observations follow every Gregorian and
// Julian one, ordered among themselves by their own civil date. An undated
// observation sorts last.
func dateSortKey(dateStr string) string {
	d, _ := glxlib.DateString(dateStr).Parse()
	year := d.Year()
	if year == 0 {
		return "\xff"
	}

	point := d.Start()
	if d.IsOpenStart() {
		point = d.End()
	}
	bounds := point.ChronologyBounds(0)
	if bounds.Known {
		rank := 1
		sortPoint := bounds.Outer.Start
		switch d.Qualifier() {
		case glxdate.QualifierBefore:
			sortPoint = bounds.Outer.End
			rank = 0
		case glxdate.QualifierAfter:
			bounds = d.ChronologyBounds(0)
			sortPoint = bounds.Outer.Start
			rank = 0 // after the entire written day/month/year, before the next observation
		}

		return fmt.Sprintf("%s%09d:%d", dateSortChronologyPrefix, sortPoint+dateSortDayOffset, rank)
	}

	key := dateSortCivilPrefix + fmt.Sprintf("%05d", year)
	if year < 0 {
		key = dateSortCivilPrefix + fmt.Sprintf("-%05d", dateSortKeyMaxYear+year)
	}
	if month, ok := d.Month(); ok {
		key += fmt.Sprintf("-%02d", month)
		if day, ok := d.Day(); ok {
			key += fmt.Sprintf("-%02d", day)
		}
	}

	return key
}

// dateSortChronologyPrefix and dateSortCivilPrefix keep the two key spaces
// apart: a Julian-day number and a civil year in another calendar are not
// comparable as strings. Both sort before the undated key "ÿ".
const (
	dateSortChronologyPrefix = "0"
	dateSortCivilPrefix      = "1"
)

// dateSortDayOffset keeps supported BCE and CE Julian-day keys positive.
const dateSortDayOffset = 100000000

// dateSortKeyMaxYear bounds the civil-key fallback for unsupported calendars;
// its BCE keys count down so that 100 BCE sorts before 44 BCE.
const dateSortKeyMaxYear = 99999

// formatEventTypeLabel converts an event type string to a display label.
func formatEventTypeLabel(eventType string) string {
	if eventType == "" {
		return "Event"
	}

	// Capitalize first letter, replace underscores with spaces
	label := strings.ReplaceAll(eventType, "_", " ")

	return strings.ToUpper(label[:1]) + label[1:]
}

// timelineResolvePlaceName looks up a place ID and returns its display name.
func timelineResolvePlaceName(placeID string, archive *glxlib.GLXFile) string {
	if placeID == "" {
		return ""
	}
	if place, ok := archive.Places[placeID]; ok {
		return place.Name
	}

	return placeID
}

// printTimeline prints the timeline in a formatted table.
func printTimeline(personID, personName string, entries []timelineEntry) {
	fmt.Printf("\nTimeline for %s (%s):\n\n", personID, personName)

	if len(entries) == 0 {
		fmt.Println("  No events found.")
		fmt.Println()

		return
	}

	// Find longest label for alignment
	maxLabel := 0
	for i := range entries {
		e := &entries[i]
		if len(e.Label) > maxLabel {
			maxLabel = len(e.Label)
		}
	}

	// Cap label width at a reasonable max
	if maxLabel > 40 {
		maxLabel = 40
	}

	// The date column fits its longest date, so a calendar label such as
	// "(Julian)" does not push its row out of line (#1374).
	dateWidth := timelineDateColumnWidth
	for i := range entries {
		dateWidth = max(dateWidth, utf8.RuneCountInString(displayDate(entries[i].Date)))
	}

	var undated []timelineEntry

	for i := range entries {
		e := &entries[i]
		if e.SortKey == "\xff" {
			undated = append(undated, *e)

			continue
		}

		date := displayDate(e.Date)

		if e.Detail != "" {
			fmt.Printf("  %-*s  %-*s  %s\n", dateWidth, date, maxLabel, e.Label, e.Detail)
		} else {
			fmt.Printf("  %-*s  %-*s\n", dateWidth, date, maxLabel, e.Label)
		}
	}

	if len(undated) > 0 {
		fmt.Println()
		fmt.Println("  Undated:")
		for i := range undated {
			e := &undated[i]
			date := displayDate(e.Date)
			if e.Detail != "" {
				fmt.Printf("  %-*s  %-*s  %s\n", dateWidth, date, maxLabel, e.Label, e.Detail)
			} else {
				fmt.Printf("  %-*s  %-*s\n", dateWidth, date, maxLabel, e.Label)
			}
		}
	}

	fmt.Printf("\n  %d event(s) shown\n\n", len(entries))
}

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
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

// Associate link types, in display order.
const (
	linkCensusHousehold    = "census_household"
	linkCensusNeighbor     = "census_neighbor"
	linkEventCoparticipant = "event_coparticipant"
	linkPlaceOverlap       = "place_overlap"
)

// associate represents a person connected to the target through shared context.
type associate struct {
	PersonID   string          `json:"person_id"`
	PersonName string          `json:"person_name"`
	Score      int             `json:"score"`
	Links      []associateLink `json:"links"`
}

// associateLink describes one connection between the target and an associate.
type associateLink struct {
	Type    string `json:"type"` // linkCensusHousehold, linkCensusNeighbor, linkEventCoparticipant, linkPlaceOverlap
	EventID string `json:"event_id,omitempty"`
	PlaceID string `json:"place_id,omitempty"`
	Label   string `json:"label"`
	Role    string `json:"role,omitempty"`
	Year    int    `json:"year,omitempty"`
	// Certainty is set when the link rests on a doubtful place in an event, the
	// person's own or the associate's: "probable", "speculative", "possible", …
	Certainty string `json:"certainty,omitempty"`
}

// clusterSearch is one search for a person's associates: what is looked for,
// and the links found so far by associate.
type clusterSearch struct {
	personID    string
	archive     *glxlib.GLXFile
	evidence    *glxlib.EventEvidenceIndex
	filterPlace string
	beforeYear  int
	afterYear   int
	links       map[string][]associateLink
}

func newClusterSearch(personID string, archive *glxlib.GLXFile, filterPlace string, beforeYear, afterYear int) *clusterSearch {
	return &clusterSearch{
		personID:    personID,
		archive:     archive,
		evidence:    glxlib.NewEventEvidenceIndex(archive),
		filterPlace: filterPlace,
		beforeYear:  beforeYear,
		afterYear:   afterYear,
		links:       make(map[string][]associateLink),
	}
}

// year returns the year of an event, from its own date or an asserted one.
func (c *clusterSearch) year(eventID string) int {
	date, _ := c.evidence.Date(eventID)

	return extractDateYear(string(date))
}

// covers reports whether the event is inside the requested years and place.
func (c *clusterSearch) covers(event *glxlib.Event, year int) bool {
	return yearInRange(year, c.beforeYear, c.afterYear) && eventInPlace(event, c.filterPlace, c.archive)
}

// linkCoparticipants links the person to everyone else who took part in the
// event, if the person did. Ruled-out places are left out, and a doubtful one
// on either side marks the link (#1457, #1500).
func (c *clusterSearch) linkCoparticipants(eventID, linkType, label string, year int) {
	_, own, ok := c.evidence.Participation(eventID, c.personID)
	if !ok {
		return
	}
	for _, p := range c.evidence.Participants(eventID) {
		if p.Person == "" || p.Person == c.personID || p.Excluded() || rivalCandidates(&own, &p) {
			continue
		}
		c.links[p.Person] = append(c.links[p.Person], associateLink{
			Type:      linkType,
			EventID:   eventID,
			PlaceID:   c.archive.Events[eventID].PlaceID,
			Label:     label,
			Role:      p.Role,
			Year:      year,
			Certainty: weakerCertainty(own.Certainty(), p.Certainty()),
		})
	}
}

// rivalCandidates reports whether two people are candidates for one place in an
// event: both doubtful in the same role, and at least one of them named only by
// an assertion. Only one of them was there, so they did not meet.
func rivalCandidates(a, b *glxlib.EventParticipant) bool {
	return a.Uncertain() && b.Uncertain() && strings.EqualFold(a.Role, b.Role) && (!a.Listed || !b.Listed)
}

// weakerCertainty returns the more doubtful of two certainties, "" being none
// at all and "probable" the mildest doubt.
func weakerCertainty(a, b string) string {
	if a == "" || a == glxlib.ProofStatusProbable && b != "" {
		return b
	}

	return a
}

// clusterResult holds the full output.
type clusterResult struct {
	PersonID   string      `json:"person_id"`
	PersonName string      `json:"person_name"`
	Associates []associate `json:"associates"`
}

// showCluster loads an archive and displays FAN club analysis for a person.
func showCluster(archivePath, personQuery, filterPlace string, beforeYear, afterYear int, jsonOutput bool) error {
	archive, err := loadArchiveForRead(SystemIOStreams(), archivePath)
	if err != nil {
		return err
	}

	personID, err := resolvePersonForCluster(archive, personQuery)
	if err != nil {
		return err
	}

	result := buildCluster(personID, archive, filterPlace, beforeYear, afterYear)

	if jsonOutput {
		return printClusterJSON(result)
	}

	printClusterText(result)

	return nil
}

// resolvePersonForCluster finds a person by exact ID or name substring.
func resolvePersonForCluster(archive *glxlib.GLXFile, query string) (string, error) {
	if person, ok := archive.Persons[query]; ok && person != nil {
		return query, nil
	}

	lowerQuery := strings.ToLower(query)
	var matches []string

	for id, person := range archive.Persons {
		if person == nil {
			continue
		}
		name := extractPersonName(person)
		if strings.Contains(strings.ToLower(name), lowerQuery) {
			matches = append(matches, id)
		}
	}

	sort.Strings(matches)

	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no person found matching %q", query)
	case 1:
		return matches[0], nil
	default:
		var lines []string
		for _, id := range matches {
			name := extractPersonName(archive.Persons[id])
			lines = append(lines, fmt.Sprintf("  %s  %s", id, name))
		}

		return "", fmt.Errorf("multiple persons match %q:\n%s\nUse exact person ID", query, strings.Join(lines, "\n"))
	}
}

// buildCluster performs FAN club analysis for a person.
func buildCluster(personID string, archive *glxlib.GLXFile, filterPlace string, beforeYear, afterYear int) *clusterResult {
	result, _ := buildClusterContext(context.Background(), personID, archive, filterPlace, beforeYear, afterYear)

	return result
}

func buildClusterContext(ctx context.Context, personID string, archive *glxlib.GLXFile, filterPlace string, beforeYear, afterYear int) (*clusterResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	person := archive.Persons[personID]
	personName := "(unknown)"
	if person != nil {
		personName = extractPersonName(person)
	}

	search := newClusterSearch(personID, archive, filterPlace, beforeYear, afterYear)

	var associates []associate
	if err := runContextPhases(
		ctx,
		search.collectCensusLinks,
		search.collectCensusNeighborLinks,
		search.collectEventLinks,
		search.collectPlaceLinks,
		func() { associates = buildAssociateList(search.links, archive) },
	); err != nil {
		return nil, err
	}

	return &clusterResult{
		PersonID:   personID,
		PersonName: personName,
		Associates: associates,
	}, nil
}

// collectCensusLinks finds people in the same census events.
func (c *clusterSearch) collectCensusLinks() {
	for _, eventID := range c.evidence.PersonEvents(c.personID) {
		event := c.archive.Events[eventID]
		year := c.year(eventID)
		if event.Type != glxlib.EventTypeCensus || !c.covers(event, year) {
			continue
		}
		c.linkCoparticipants(eventID, linkCensusHousehold, censusEventLabel(event, year), year)
	}
}

// collectCensusNeighborLinks links the target to households recorded as their
// census page neighbors (#180), in both directions: a neighbor listed on a
// census event the target is enumerated in, and the head of any census event
// that lists the target as its neighbor. Only neighbors linked to a Person
// entity can be scored; name-only neighbors are shown by glx households.
func (c *clusterSearch) collectCensusNeighborLinks() {
	for _, eventID := range sortedKeys(c.archive.Events) {
		event := c.archive.Events[eventID]
		if event == nil || event.Type != glxlib.EventTypeCensus || len(event.Neighbors) == 0 {
			continue
		}
		year := c.year(eventID)
		if !c.covers(event, year) {
			continue
		}

		label := censusEventLabel(event, year)
		link := func(otherID, position, certainty string) {
			if otherID == "" || otherID == c.personID {
				return
			}
			c.links[otherID] = append(c.links[otherID], associateLink{
				Type:      linkCensusNeighbor,
				EventID:   eventID,
				PlaceID:   event.PlaceID,
				Label:     label,
				Role:      position,
				Year:      year,
				Certainty: certainty,
			})
		}

		if participation, own, _ := c.evidence.Participation(eventID, c.personID); participation.OwnRecord {
			for _, n := range event.Neighbors {
				link(n.Person, neighborPositionLabel(n.Position), own.Certainty())
			}

			continue
		}
		for _, n := range event.Neighbors {
			if n.Person != c.personID {
				continue
			}
			// The position is recorded relative to the event's household;
			// seen from the target's side it runs the other way.
			if head := censusHeadIndex(event); head >= 0 {
				if _, place, ok := c.evidence.Participation(eventID, event.Participants[head].Person); ok {
					link(event.Participants[head].Person, neighborPositionLabel(invertNeighborPosition(n.Position)), place.Certainty())
				}
			}

			break
		}
	}
}

// censusEventLabel is the display label for a census event: its title, or
// "<year> Census" when untitled.
func censusEventLabel(event *glxlib.Event, year int) string {
	if event.Title != "" {
		return event.Title
	}
	if year == 0 {
		return "Census"
	}

	return fmt.Sprintf("%d Census", year)
}

// invertNeighborPosition turns a position recorded from one household's side
// into the other's: previous becomes next and vice versa. Other positions
// (same_page, free text) are symmetric and returned unchanged.
func invertNeighborPosition(position string) string {
	switch {
	case strings.HasPrefix(position, "previous_"):
		return "next_" + strings.TrimPrefix(position, "previous_")
	case strings.HasPrefix(position, "next_"):
		return "previous_" + strings.TrimPrefix(position, "next_")
	}

	return position
}

// neighborPositionLabel renders a neighbor position such as
// "previous_household" as "neighbor (previous household)".
func neighborPositionLabel(position string) string {
	if position == "" {
		return "neighbor"
	}

	return "neighbor (" + strings.ReplaceAll(position, "_", " ") + ")"
}

// collectEventLinks finds people co-participating in non-census events.
func (c *clusterSearch) collectEventLinks() {
	for _, eventID := range c.evidence.PersonEvents(c.personID) {
		event := c.archive.Events[eventID]
		year := c.year(eventID)
		if event.Type == glxlib.EventTypeCensus || !c.covers(event, year) {
			continue
		}

		label := event.Title
		if label == "" {
			eventLabel := strings.ReplaceAll(event.Type, "_", " ")
			if eventLabel != "" {
				eventLabel = strings.ToUpper(eventLabel[:1]) + eventLabel[1:]
			}
			if year > 0 {
				label = fmt.Sprintf("%s (%d)", eventLabel, year)
			} else {
				label = eventLabel
			}
		}
		c.linkCoparticipants(eventID, linkEventCoparticipant, label, year)
	}
}

// collectPlaceLinks finds people associated with the same places in overlapping
// time periods. An overlap that needs a doubtful appearance, the person's or
// the other's, is marked.
func (c *clusterSearch) collectPlaceLinks() {
	index := c.placeYears()
	// Years outside the requested window are not considered.
	target := filterPlaceYears(index.all[c.personID], c.beforeYear, c.afterYear)
	sureTarget := index.sure[c.personID]

	// Iterate in sorted order for deterministic output
	for _, otherID := range slices.Sorted(maps.Keys(index.all)) {
		if otherID == c.personID {
			continue
		}
		for _, placeID := range slices.Sorted(maps.Keys(target)) {
			otherYears := filterYears(index.all[otherID][placeID], c.beforeYear, c.afterYear)
			// Skip if already linked via a census or event at this specific place
			if !yearsOverlap(target[placeID], otherYears) || hasEventLinkAtPlace(otherID, placeID, c.links) {
				continue
			}
			link := associateLink{
				Type:    linkPlaceOverlap,
				PlaceID: placeID,
				Label:   fmt.Sprintf("Same place: %s (%s)", clusterResolvePlaceName(placeID, c.archive), formatYearRange(otherYears)),
			}
			sureYears := filterYears(index.sure[otherID][placeID], c.beforeYear, c.afterYear)
			if !yearsOverlap(filterYears(sureTarget[placeID], c.beforeYear, c.afterYear), sureYears) {
				link.Certainty = certaintyPossible
			}
			c.links[otherID] = append(c.links[otherID], link)
		}
	}
}

// certaintyPossible is the certainty of a place overlap that needs a doubtful
// appearance; several assertions can be behind it, so it names no status.
const certaintyPossible = "possible"

// placeYearIndex holds everyone's places with the years they appear there, in
// all appearances and in the ones nobody doubts.
type placeYearIndex struct {
	all  map[string]placeYearSet
	sure map[string]placeYearSet
}

// placeYears indexes every dated and placed event in one pass, so that
// collectPlaceLinks does not rescan the events for each person.
func (c *clusterSearch) placeYears() placeYearIndex {
	index := placeYearIndex{all: make(map[string]placeYearSet), sure: make(map[string]placeYearSet)}
	record := func(byPerson map[string]placeYearSet, personID, placeID string, year int) {
		if byPerson[personID] == nil {
			byPerson[personID] = make(placeYearSet)
		}
		byPerson[personID][placeID] = append(byPerson[personID][placeID], year)
	}
	for eventID, event := range c.archive.Events {
		if event == nil || event.PlaceID == "" || !eventInPlace(event, c.filterPlace, c.archive) {
			continue
		}
		year := c.year(eventID)
		if year <= 0 {
			continue
		}
		for _, p := range c.evidence.Participants(eventID) {
			if p.Person == "" || p.Excluded() {
				continue
			}
			record(index.all, p.Person, event.PlaceID, year)
			if !p.Uncertain() {
				record(index.sure, p.Person, event.PlaceID, year)
			}
		}
	}

	return index
}

// filterPlaceYears returns a placeYearSet with only years in range.
// When no filters are active, returns the original set unchanged.
func filterPlaceYears(pys placeYearSet, beforeYear, afterYear int) placeYearSet {
	if beforeYear == 0 && afterYear == 0 {
		return pys
	}
	filtered := make(placeYearSet)
	for placeID, years := range pys {
		fy := filterYears(years, beforeYear, afterYear)
		if len(fy) > 0 {
			filtered[placeID] = fy
		}
	}

	return filtered
}

// filterYears returns only years that pass the before/after filter.
func filterYears(years []int, beforeYear, afterYear int) []int {
	if beforeYear == 0 && afterYear == 0 {
		return years
	}
	var filtered []int
	for _, y := range years {
		if yearInRange(y, beforeYear, afterYear) {
			filtered = append(filtered, y)
		}
	}

	return filtered
}

// placeYearSet maps place IDs to the years a person was associated with them.
type placeYearSet map[string][]int

// yearsOverlap checks if two year sets have any values within 10 years of each other.
func yearsOverlap(a, b []int) bool {
	for _, ya := range a {
		for _, yb := range b {
			diff := ya - yb
			if diff < 0 {
				diff = -diff
			}
			if diff <= 10 {
				return true
			}
		}
	}

	return false
}

// hasEventLinkAtPlace checks if an associate already has a census/event link
// at the given place, to avoid redundant place_overlap entries.
func hasEventLinkAtPlace(personID, placeID string, linkMap map[string][]associateLink) bool {
	for _, link := range linkMap[personID] {
		if (link.Type == linkCensusHousehold || link.Type == linkCensusNeighbor || link.Type == linkEventCoparticipant) && link.PlaceID == placeID {
			return true
		}
	}

	return false
}

// buildAssociateList converts the link map to a sorted list ranked by score.
func buildAssociateList(linkMap map[string][]associateLink, archive *glxlib.GLXFile) []associate {
	associates := make([]associate, 0, len(linkMap))

	for personID, links := range linkMap {
		name := "(unknown)"
		if person, ok := archive.Persons[personID]; ok && person != nil {
			name = extractPersonName(person)
		}

		score := computeScore(links)

		associates = append(associates, associate{
			PersonID:   personID,
			PersonName: name,
			Score:      score,
			Links:      links,
		})
	}

	sort.Slice(associates, func(i, j int) bool {
		if associates[i].Score != associates[j].Score {
			return associates[i].Score > associates[j].Score
		}

		return associates[i].PersonID < associates[j].PersonID
	})

	return associates
}

// computeScore calculates connection strength. Census and event links are
// weighted higher than place-only overlaps. Multiple connections compound. A
// doubtful link counts for one.
func computeScore(links []associateLink) int {
	score := 0
	for i := range links {
		switch link := &links[i]; {
		case link.Certainty != "":
			score++
		case link.Type == linkCensusHousehold:
			score += 3
		case link.Type == linkCensusNeighbor, link.Type == linkEventCoparticipant:
			score += 2
		case link.Type == linkPlaceOverlap:
			score++
		}
	}

	return score
}

// eventInPlace filters observations before they are reduced to years. A
// partial date can match more than one jurisdiction, but an impossible
// historical path cannot put a dated event in that jurisdiction.
func eventInPlace(event *glxlib.Event, placeID string, archive *glxlib.GLXFile) bool {
	return placeID == "" || event.PlaceID == placeID || archive.PlaceMayHaveAncestorAt(event.PlaceID, placeID, event.Date)
}

// yearInRange checks if a year falls within the filter range.
// A zero year always passes (undated events are included).
func yearInRange(year, beforeYear, afterYear int) bool {
	if year == 0 {
		return true
	}
	if beforeYear > 0 && year >= beforeYear {
		return false
	}
	if afterYear > 0 && year <= afterYear {
		return false
	}

	return true
}

func formatYearRange(years []int) string {
	if len(years) == 0 {
		return "?"
	}
	sorted := make([]int, len(years))
	copy(sorted, years)
	sort.Ints(sorted)
	if sorted[0] == sorted[len(sorted)-1] {
		return strconv.Itoa(sorted[0])
	}

	return fmt.Sprintf("%d–%d", sorted[0], sorted[len(sorted)-1])
}

func clusterResolvePlaceName(placeID string, archive *glxlib.GLXFile) string {
	if place, ok := archive.Places[placeID]; ok && place != nil {
		return place.Name
	}

	return placeID
}

// printClusterText prints the cluster in human-readable format.
func printClusterText(result *clusterResult) {
	termPrintf("\nAssociates of %s (%s):\n", result.PersonName, result.PersonID)

	if len(result.Associates) == 0 {
		termPrintln("\n  No associates found.")

		return
	}

	// Group by link type
	type groupEntry struct {
		key   string
		label string
	}
	groups := []groupEntry{
		{linkCensusHousehold, "Census Households"},
		{linkCensusNeighbor, "Census Neighbors"},
		{linkEventCoparticipant, "Shared Events"},
		{linkPlaceOverlap, "Same Place, Same Period"},
	}

	for _, group := range groups {
		var entries []string
		for _, assoc := range result.Associates {
			for _, link := range assoc.Links {
				if link.Type == group.key {
					line := fmt.Sprintf("    %s (%s)", assoc.PersonName, assoc.PersonID)
					if link.Role != "" {
						line += " — " + link.Role
					}
					if link.Certainty != "" {
						line += " " + glxlib.UncertainMarker
					}
					line += fmt.Sprintf("  [%s]", link.Label)
					if assoc.Score > 0 {
						line += fmt.Sprintf("  (score: %d)", assoc.Score)
					}
					entries = append(entries, line)
				}
			}
		}
		if len(entries) > 0 {
			termPrintf("\n  %s:\n", group.label)
			for _, e := range entries {
				termPrintln(e)
			}
		}
	}

	termPrintf("\n  %d associate(s) found\n\n", len(result.Associates))
}

// printClusterJSON outputs the result as JSON.
func printClusterJSON(result *clusterResult) error {
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}
	machinePrintln(string(data))

	return nil
}

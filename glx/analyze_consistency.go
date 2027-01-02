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
	"slices"
	"sort"
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
	"github.com/genealogix/glx/go-glx/glxdate"
)

// extractEventYear looks up a person's event (e.g. birth or death) and returns
// the first year from its date, or 0 if no matching event exists.
func extractEventYear(archive *glxlib.GLXFile, personID, eventType string) int {
	_, event := glxlib.FindPersonEvent(archive, personID, eventType)
	if event == nil {
		return 0
	}

	return glxlib.ExtractFirstYear(string(event.Date))
}

// lifeEventYear returns the first year of the event's date, or 0 when there is
// no event or no date.
func lifeEventYear(e *glxlib.LifeEvent) int {
	if e == nil {
		return 0
	}

	return glxlib.ExtractFirstYear(string(e.Date))
}

// analyzeConsistency checks for cross-record consistency issues — chronological
// (birth-after-death, parent-younger-than-child, event-after-death, implausible
// lifespan, marriage-before-birth), naming (duplicate sibling given names), and
// geographic (sibling birthplace outliers).
func analyzeConsistency(archive *glxlib.GLXFile) []AnalysisIssue {
	var issues []AnalysisIssue
	for _, check := range consistencyChecks() {
		issues = append(issues, check(archive)...)
	}

	return issues
}

// consistencyChecks lists the consistency checks in report order. The CLI and the MCP server both run this list,
// so a new check reaches both.
func consistencyChecks() []func(*glxlib.GLXFile) []AnalysisIssue {
	return []func(*glxlib.GLXFile) []AnalysisIssue{
		checkBirthAfterDeath,
		checkParentYoungerThanChild,
		checkEventAfterDeath,
		checkVitalChronology,
		checkAgeAtEvent,
		checkImplausibleLifespan,
		checkMarriageBeforeBirth,
		checkDuplicateSiblingNames,
		checkSiblingBirthplaceOutlier,
	}
}

// indexedEventYear is extractEventYear for a check that looks up many people.
func indexedEventYear(events *glxlib.PersonEventIndex, personID, eventType string) int {
	_, event := events.Find(personID, eventType)
	if event == nil {
		return 0
	}

	return glxlib.ExtractFirstYear(string(event.Date))
}

// checkBirthAfterDeath reports persons whose death year precedes their birth year.
func checkBirthAfterDeath(archive *glxlib.GLXFile) []AnalysisIssue {
	events := glxlib.NewPersonEventIndex(archive)
	var issues []AnalysisIssue

	for _, id := range sortedPersonIDs(archive.Persons) {
		person := archive.Persons[id]
		if person == nil {
			continue
		}

		birthYear := indexedEventYear(events, id, glxlib.EventTypeBirth)
		deathYear := indexedEventYear(events, id, glxlib.EventTypeDeath)
		if birthYear == 0 || deathYear == 0 {
			continue
		}

		if deathYear < birthYear {
			name := personName(archive, id)
			issues = append(issues, AnalysisIssue{
				Category: "consistency",
				Severity: "high",
				Person:   id,
				Message:  fmt.Sprintf("%s — death year (%d) before birth year (%d)", name, deathYear, birthYear),
			})
		}
	}

	return issues
}

// checkParentYoungerThanChild reports parent-child relationships where the
// parent was born after the child.
func checkParentYoungerThanChild(archive *glxlib.GLXFile) []AnalysisIssue {
	events := glxlib.NewPersonEventIndex(archive)
	var issues []AnalysisIssue

	for _, rel := range archive.Relationships {
		if rel == nil {
			continue
		}
		if !isParentChildType(rel.Type) {
			continue
		}

		var parentIDs, childIDs []string
		for _, p := range rel.Participants {
			switch p.Role {
			case glxlib.ParticipantRoleParent:
				parentIDs = append(parentIDs, p.Person)
			case glxlib.ParticipantRoleChild:
				childIDs = append(childIDs, p.Person)
			}
		}

		for _, parentID := range parentIDs {
			parent := archive.Persons[parentID]
			if parent == nil {
				continue
			}
			parentBirth := indexedEventYear(events, parentID, glxlib.EventTypeBirth)
			if parentBirth == 0 {
				continue
			}

			for _, childID := range childIDs {
				child := archive.Persons[childID]
				if child == nil {
					continue
				}
				childBirth := indexedEventYear(events, childID, glxlib.EventTypeBirth)
				if childBirth == 0 {
					continue
				}

				if parentBirth > childBirth {
					parentName := personName(archive, parentID)
					childName := personName(archive, childID)
					issues = append(issues, AnalysisIssue{
						Category: "consistency",
						Severity: "high",
						Person:   childID,
						Message: fmt.Sprintf("Parent %s (born %d) born after child %s (born %d)",
							parentName, parentBirth, childName, childBirth),
					})
				}
			}
		}
	}

	return issues
}

// checkEventAfterDeath reports persons who participate in events dated after
// their death, accounting for roles and posthumous records.
func checkEventAfterDeath(archive *glxlib.GLXFile) []AnalysisIssue {
	events := glxlib.NewPersonEventIndex(archive)
	type deathObservation struct {
		event  *glxlib.Event
		bounds glxdate.Bounds
		axis   string
	}
	deaths := make(map[string]deathObservation)
	for id, person := range archive.Persons {
		if person == nil {
			continue
		}
		_, event := events.Find(id, glxlib.EventTypeDeath)
		if event == nil {
			continue
		}
		date, err := event.Date.Parse()
		if err != nil {
			continue
		}
		if bounds, axis := afterDeathBounds(date); bounds.Known && !bounds.Reversed {
			deaths[id] = deathObservation{event, bounds, axis}
		}
	}
	postDeathEvents := map[string]bool{
		glxlib.EventTypeBurial: true, glxlib.EventTypeCremation: true,
		glxlib.EventTypeProbate: true, glxlib.EventTypeWill: true,
	}
	var issues []AnalysisIssue
	for _, event := range archive.Events {
		if event == nil {
			continue
		}
		date, err := event.Date.Parse()
		if err != nil {
			continue
		}
		bounds, axis := afterDeathBounds(date)
		if !bounds.Known || bounds.Reversed {
			continue
		}
		for _, participant := range event.Participants {
			participation := glxlib.ClassifyParticipation(event.Type, participant.Role, archive.ParticipantRoles)
			if !participation.Present || postDeathEvents[event.Type] && participation.OwnRecord ||
				mentionedRelativeAtEvent(event.Type, participant.Role, participation) {
				continue
			}
			death, ok := deaths[participant.Person]
			if !ok || death.axis != axis || bounds.Outer.Start < death.bounds.Outer.End {
				continue
			}
			issues = append(issues, AnalysisIssue{
				Category: "consistency", Severity: "high", Person: participant.Person,
				Message: fmt.Sprintf("%s — %s event (%s) after death (%s)", personName(archive, participant.Person), event.Type, event.Date, death.event.Date),
			})
		}
	}
	return issues
}

// afterDeathBounds places a date on the axis it can be compared on. Gregorian
// and Julian dates share the Julian-day axis; any other calendar is compared
// only with dates in that same calendar, by its own civil bounds.
func afterDeathBounds(date glxdate.Date) (glxdate.Bounds, string) {
	if bounds := date.ChronologyBounds(glxlib.DefaultApproximationYears); bounds.Known {
		return bounds, "chronology"
	}

	return date.ValueBounds(glxlib.DefaultApproximationYears), fmt.Sprintf("%v/%s", date.Calendar(), date.CalendarName())
}

// mentionedRelativeAtEvent reports whether a role names the person as a
// relative of the record's principal rather than as someone present: a
// parent on a child's marriage, birth or baptism (a posthumous child names
// the late father), a parent or spouse on a death or burial. A role the
// archive's vocabulary declares present (implies_presence: true) is never
// discounted; one it declares absent never reaches this check.
func mentionedRelativeAtEvent(eventType, role string, participation glxlib.Participation) bool {
	if participation.DeclaredPresent {
		return false
	}
	role = strings.ToLower(strings.TrimSpace(role))
	eventType = strings.ToLower(strings.TrimSpace(eventType))
	if isParentRole(role) && (eventType == glxlib.EventTypeMarriage || birthRecordEventTypes[eventType] || migrationDeathEventTypes[eventType]) {
		return true
	}

	return migrationDeathEventTypes[eventType] && (role == glxlib.ParticipantRoleSpouse || role == "husband" || role == "wife")
}

// checkImplausibleLifespan reports persons with a lifespan exceeding 110 years.
func checkImplausibleLifespan(archive *glxlib.GLXFile) []AnalysisIssue {
	events := glxlib.NewPersonEventIndex(archive)
	var issues []AnalysisIssue

	for _, id := range sortedPersonIDs(archive.Persons) {
		person := archive.Persons[id]
		if person == nil {
			continue
		}

		birthYear := indexedEventYear(events, id, glxlib.EventTypeBirth)
		deathYear := indexedEventYear(events, id, glxlib.EventTypeDeath)
		if birthYear == 0 || deathYear == 0 {
			continue
		}

		age := deathYear - birthYear
		if age > 110 {
			name := personName(archive, id)
			issues = append(issues, AnalysisIssue{
				Category: "consistency",
				Severity: "medium",
				Person:   id,
				Message:  fmt.Sprintf("%s — implausible lifespan of %d years (%d–%d)", name, age, birthYear, deathYear),
			})
		}
	}

	return issues
}

// checkMarriageBeforeBirth reports marriage events that occur before a
// participant's birth.
func checkMarriageBeforeBirth(archive *glxlib.GLXFile) []AnalysisIssue {
	events := glxlib.NewPersonEventIndex(archive)
	var issues []AnalysisIssue

	for _, event := range archive.Events {
		if event == nil || event.Type != glxlib.EventTypeMarriage {
			continue
		}

		eventYear := glxlib.ExtractFirstYear(string(event.Date))
		if eventYear == 0 {
			continue
		}

		for _, p := range event.Participants {
			person := archive.Persons[p.Person]
			if person == nil {
				continue
			}

			birthYear := indexedEventYear(events, p.Person, glxlib.EventTypeBirth)
			if birthYear == 0 {
				continue
			}

			if eventYear < birthYear {
				name := personName(archive, p.Person)
				issues = append(issues, AnalysisIssue{
					Category: "consistency",
					Severity: "high",
					Person:   p.Person,
					Message:  fmt.Sprintf("%s — marriage (%d) before birth (%d)", name, eventYear, birthYear),
				})
			}
		}
	}

	return issues
}

// checkDuplicateSiblingNames flags parents whose children share the same given name.
// siblingInfo holds an ID and display name for duplicate-name detection.
type siblingInfo struct {
	id       string
	fullName string
}

func checkDuplicateSiblingNames(archive *glxlib.GLXFile) []AnalysisIssue {
	// Build parent → children index
	parentChildren := make(map[string][]string)
	for _, rel := range archive.Relationships {
		if rel == nil || !isParentChildType(rel.Type) {
			continue
		}
		var parents, children []string
		for _, p := range rel.Participants {
			switch p.Role {
			case glxlib.ParticipantRoleParent:
				parents = append(parents, p.Person)
			case glxlib.ParticipantRoleChild:
				children = append(children, p.Person)
			}
		}
		for _, parentID := range parents {
			parentChildren[parentID] = append(parentChildren[parentID], children...)
		}
	}

	var issues []AnalysisIssue
	evidence := glxlib.NewEventEvidenceIndex(archive)

	for _, parentID := range sortedPersonIDs(archive.Persons) {
		childIDs := parentChildren[parentID]
		if len(childIDs) < 2 {
			continue
		}

		uniqueChildren := dedupeStrings(childIDs)

		// Map lowercase given name → siblings with that name
		givenNames := make(map[string][]siblingInfo)
		// Track original capitalization for display
		givenDisplay := make(map[string]string)

		for _, cid := range uniqueChildren {
			person, ok := archive.Persons[cid]
			if !ok || person == nil {
				continue
			}
			fullName := glxlib.PersonDisplayName(person)
			given := extractGivenName(person)
			if given == "" {
				continue
			}
			key := strings.ToLower(given)
			givenNames[key] = append(givenNames[key], siblingInfo{id: cid, fullName: fullName})
			if _, exists := givenDisplay[key]; !exists {
				givenDisplay[key] = given
			}
		}

		parentName := personName(archive, parentID)
		for key, siblings := range givenNames {
			if len(siblings) < 2 {
				continue
			}

			if allReplacementPattern(siblings, evidence) {
				continue
			}

			var names []string
			for _, c := range siblings {
				names = append(names, fmt.Sprintf("%s (%s)", c.id, c.fullName))
			}
			sort.Strings(names)

			issues = append(issues, AnalysisIssue{
				Category: "consistency",
				Severity: "medium",
				Person:   parentID,
				Message: fmt.Sprintf("%s — children share given name %q: %s",
					parentName, givenDisplay[key], strings.Join(names, " and ")),
			})
		}
	}

	return issues
}

// extractGivenName returns a person's whole given name, every word of it
// (#1366): "Johann Wilhelm" and "Johann Conrad" are different names, and in
// German, Dutch and Scandinavian registers a family's sons may all be Johann
// with the second word the name each went by. Uses the "given" field of the
// structured name when there is one; otherwise the display name less its last
// word, taken as the surname.
func extractGivenName(person *glxlib.Person) string {
	if person == nil || person.Properties == nil {
		return ""
	}
	given, _ := glxlib.ExtractNameFields(person.Properties[glxlib.PersonPropertyName])
	if given = strings.Join(strings.Fields(given), " "); given != "" {
		return given
	}
	parts := strings.Fields(glxlib.PersonDisplayName(person))
	if len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}

	return strings.Join(parts, " ")
}

// allReplacementPattern returns true if all duplicate-named siblings follow the
// "replacement" pattern: each earlier child died before or in the same year the
// next was born. A baptism dates the birth and a burial the death when that is
// what the archive holds (#1503).
func allReplacementPattern(siblings []siblingInfo, evidence *glxlib.EventEvidenceIndex) bool {
	type yearPair struct {
		birth int
		death int
	}
	var pairs []yearPair
	for _, c := range siblings {
		pairs = append(pairs, yearPair{birth: lifeEventYear(evidence.Birth(c.id)), death: lifeEventYear(evidence.Death(c.id))})
	}

	sort.Slice(pairs, func(i, j int) bool { return pairs[i].birth < pairs[j].birth })

	for i := range len(pairs) - 1 {
		if pairs[i].death == 0 || pairs[i+1].birth == 0 {
			return false
		}
		// If the earlier child died strictly after the next was born,
		// they overlapped — not a replacement. Same year (death == birth)
		// is allowed since infant death + replacement in the same year
		// was a common historical pattern.
		if pairs[i].death > pairs[i+1].birth {
			return false
		}
	}

	return true
}

// dedupeStrings returns unique strings preserving order.
func dedupeStrings(ss []string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, s := range ss {
		if !seen[s] {
			seen[s] = true
			result = append(result, s)
		}
	}

	return result
}

// Severity levels used by the sibling-birthplace-outlier check. Extracted to
// avoid goconst-flagged string repetition; the global severity vocabulary
// otherwise lives inline at the AnalysisIssue call sites.
const (
	severityMedium = "medium"
	severityHigh   = "high"
	severityInfo   = "info"
)

// buildRelationshipHypotheticalIndex returns a map from relationship ID to
// true when the relationship is not established: its standing (see
// glxlib.StandingFromAssertions) is hypothetical (a surviving assertion has
// low/tentative/disputed confidence or a speculative/unresearched/disputed
// status, and none is proven) or disproven. Status counts as well as
// confidence, so a `confidence: high, status: speculative` link is
// hypothetical too.
func buildRelationshipHypotheticalIndex(archive *glxlib.GLXFile) map[string]bool {
	if archive == nil {
		return nil
	}
	standings := glxlib.NewRelationshipStandingIndex(archive)
	index := make(map[string]bool)
	for relID := range archive.Relationships {
		if standings.Relationship(relID) != glxlib.RelationshipStandingAccepted {
			index[relID] = true
		}
	}

	return index
}

// siblingChildPlace pairs a child ID with its recorded birth PlaceID.
type siblingChildPlace struct {
	childID string
	placeID string
	date    glxlib.DateString
}

// siblingOutlierDedupKey identifies a unique (child, majority-place, outlier-
// place) flag, so the same outlier isn't emitted twice via parallel iterations
// over different parents. Uses a struct key rather than a string with delimiters
// because entity IDs come from YAML and may legally contain any character.
type siblingOutlierDedupKey struct {
	childID  string
	majority string
	outlier  string
}

// parentChildIndex holds the three indexes needed for the sibling-birthplace
// outlier check: per-parent children, per-child relationships, and per-rel
// parents. Built once per archive.
type parentChildIndex struct {
	events *glxlib.PersonEventIndex // each person\'s own events

	parentChildren map[string][]string // parentID → child person IDs (may duplicate)
	childToRelIDs  map[string][]string // childID → relIDs the child appears in as child
	relParents     map[string][]string // relID → parent person IDs in that relationship
}

// buildParentChildIndex walks the archive's relationships once and builds
// the three indexes used by checkSiblingBirthplaceOutlier.
func buildParentChildIndex(archive *glxlib.GLXFile) parentChildIndex {
	idx := parentChildIndex{
		events:         glxlib.NewPersonEventIndex(archive),
		parentChildren: make(map[string][]string),
		childToRelIDs:  make(map[string][]string),
		relParents:     make(map[string][]string),
	}
	for relID, rel := range archive.Relationships {
		if rel == nil || !isParentChildType(rel.Type) {
			continue
		}
		var parents, children []string
		for _, p := range rel.Participants {
			switch p.Role {
			case glxlib.ParticipantRoleParent:
				parents = append(parents, p.Person)
			case glxlib.ParticipantRoleChild:
				children = append(children, p.Person)
			}
		}
		idx.relParents[relID] = parents
		for _, cid := range children {
			idx.childToRelIDs[cid] = append(idx.childToRelIDs[cid], relID)
		}
		for _, pid := range parents {
			idx.parentChildren[pid] = append(idx.parentChildren[pid], children...)
		}
	}

	return idx
}

// childrenWithBirthPlace returns the subset of childIDs that have a birth
// event with a non-empty PlaceID, sorted by childID for deterministic output.
func childrenWithBirthPlace(events *glxlib.PersonEventIndex, childIDs []string) []siblingChildPlace {
	var withPlace []siblingChildPlace
	for _, cid := range childIDs {
		_, birth := events.Find(cid, glxlib.EventTypeBirth)
		if birth == nil || birth.PlaceID == "" {
			continue
		}
		withPlace = append(withPlace, siblingChildPlace{childID: cid, placeID: birth.PlaceID, date: birth.Date})
	}
	sort.Slice(withPlace, func(i, j int) bool { return withPlace[i].childID < withPlace[j].childID })

	return withPlace
}

// strictMajorityBirthplace returns the PlaceID shared by a strict majority
// (>50%) of the given children, and its count. If no strict majority exists,
// returns ("", 0). Ties at the maximum are broken by sorted PlaceID order
// for deterministic test output (a tie can't pass the strict-majority filter).
func strictMajorityBirthplace(children []siblingChildPlace) (string, int) {
	counts := make(map[string]int)
	for _, c := range children {
		counts[c.placeID]++
	}
	placeIDs := make([]string, 0, len(counts))
	for pid := range counts {
		placeIDs = append(placeIDs, pid)
	}
	sort.Strings(placeIDs)

	var majorityPlace string
	var majorityCount int
	for _, pid := range placeIDs {
		if counts[pid] > majorityCount {
			majorityCount = counts[pid]
			majorityPlace = pid
		}
	}
	if majorityCount*2 <= len(children) {
		return "", 0
	}

	return majorityPlace, majorityCount
}

// childRelationshipIsHypothetical returns true if any parent_child relationship
// that connects iterationParentID to childID is flagged hypothetical. Restricts
// to the iteration's parent so that an unrelated relationship (e.g. an
// adoptive-parent tentative rel) doesn't bump the severity of a flag emitted
// while analyzing the bio-parent's sibling group.
func childRelationshipIsHypothetical(childID, iterationParentID string, idx parentChildIndex, relHypo map[string]bool) bool {
	for _, relID := range idx.childToRelIDs[childID] {
		if !slices.Contains(idx.relParents[relID], iterationParentID) {
			continue
		}
		if relHypo[relID] {
			return true
		}
	}

	return false
}

// parentBirthplaceReinforces returns true if the majority place matches at
// least one parent's birth PlaceID, and the outlier place matches none of
// them. Parents are gathered only from relationships that connect
// iterationParentID to childID — so the cross-reference reflects the sibling
// group being analyzed and isn't influenced by unrelated co-parents. Parents
// with no birth event or no PlaceID are skipped (missing data is not a match).
func parentBirthplaceReinforces(childID, iterationParentID, majorityPlace, outlierPlace string, idx parentChildIndex) bool {
	parentSet := make(map[string]bool)
	for _, relID := range idx.childToRelIDs[childID] {
		if !slices.Contains(idx.relParents[relID], iterationParentID) {
			continue
		}
		for _, p := range idx.relParents[relID] {
			parentSet[p] = true
		}
	}
	var majorityMatches, outlierMatches bool
	for pid := range parentSet {
		_, parentBirth := idx.events.Find(pid, glxlib.EventTypeBirth)
		if parentBirth == nil || parentBirth.PlaceID == "" {
			continue
		}
		if parentBirth.PlaceID == majorityPlace {
			majorityMatches = true
		}
		if parentBirth.PlaceID == outlierPlace {
			outlierMatches = true
		}
	}

	return majorityMatches && !outlierMatches
}

// buildSiblingOutlierIssue assembles the AnalysisIssue for a single outlier
// child, including severity bumps and annotation phrases. Severity bumps are
// computed using only the relationships that connect iterationParentID to the
// child, so cross-family adoptive/step rels don't bleed in.
func buildSiblingOutlierIssue(archive *glxlib.GLXFile, c siblingChildPlace, iterationParentID, majorityPlace string, majorityCount, n int, idx parentChildIndex, relHypo map[string]bool) AnalysisIssue {
	severity := severityMedium
	var annotations []string

	if childRelationshipIsHypothetical(c.childID, iterationParentID, idx, relHypo) {
		severity = severityHigh
		annotations = append(annotations, "parent-child relationship hypothetical")
	}
	if parentBirthplaceReinforces(c.childID, iterationParentID, majorityPlace, c.placeID, idx) {
		severity = severityHigh
		annotations = append(annotations, "matches parent birthplace")
	}

	childName := personName(archive, c.childID)
	msg := fmt.Sprintf("%s — born in %s while %d of %d children with recorded birthplaces born in %s",
		childName,
		resolvePlaceName(c.placeID, archive),
		majorityCount, n,
		resolvePlaceName(majorityPlace, archive),
	)
	if len(annotations) > 0 {
		msg += " (" + strings.Join(annotations, "; ") + ")"
	}

	return AnalysisIssue{
		Category: "consistency",
		Severity: severity,
		Person:   c.childID,
		Message:  msg,
	}
}

// buildLessSpecificBirthplaceIssue reports a child whose birthplace is an
// ancestor, in the place hierarchy, of the place most siblings were born in.
// The coarser place agrees with the siblings' — it is the usual shape of a
// birthplace taken from a later census ("born in North Carolina") — so the
// issue is an info-level research prompt rather than an inconsistency.
func buildLessSpecificBirthplaceIssue(archive *glxlib.GLXFile, c siblingChildPlace, majorityPlace string, majorityCount, n int) AnalysisIssue {
	return AnalysisIssue{
		Category: "consistency",
		Severity: severityInfo,
		Person:   c.childID,
		Message: fmt.Sprintf("%s — birthplace less specific than siblings': %s, while %d of %d children with recorded birthplaces born in %s",
			personName(archive, c.childID),
			resolvePlaceName(c.placeID, archive),
			majorityCount, n,
			resolvePlaceName(majorityPlace, archive),
		),
	}
}

// checkSiblingBirthplaceOutlier flags children whose birthplace differs from
// the strict majority shared by their siblings. Severity is "medium" by
// default, elevated to "high" when the outlier's parent-child relationship
// is hypothetical or when the majority is reinforced by a parent's birthplace.
//
// The check runs per parent in the archive. A parent's child set must have at
// least 3 children with recorded birth PlaceIDs, and a strict majority (>50%)
// must share a single PlaceID, before any outliers are flagged. Place
// comparison is exact PlaceID equality — siblings born in distinct but
// related places (e.g. different counties of the same state) are treated as
// outliers — except along one branch of the place hierarchy (#1324). A
// birthplace that encloses the majority place (North Carolina against Rowan
// County, North Carolina) does not contradict it, so it is reported only as
// an info-level prompt to find a more specific record; a birthplace inside
// the majority place (Rowan County against North Carolina) is more specific
// than the siblings' and is not reported at all.
func checkSiblingBirthplaceOutlier(archive *glxlib.GLXFile) []AnalysisIssue {
	idx := buildParentChildIndex(archive)
	relHypo := buildRelationshipHypotheticalIndex(archive)

	// Dedup key for emitted issues: same child, same majority, same outlier
	// place should produce one flag. The iteration parent is intentionally
	// NOT part of the key — typical two-parent families would otherwise
	// double-flag the same outlier. Per-parent severity is order-dependent
	// across truly-separate parent perspectives (e.g. an outlier shared
	// between two unrelated families with the same NY/VA pattern); sorted
	// iteration makes the choice deterministic.
	emitted := make(map[siblingOutlierDedupKey]bool)
	var issues []AnalysisIssue

	for _, parentID := range sortedPersonIDs(archive.Persons) {
		childIDs := dedupeStrings(idx.parentChildren[parentID])
		if len(childIDs) < 3 {
			continue
		}
		withPlace := childrenWithBirthPlace(idx.events, childIDs)
		if len(withPlace) < 3 {
			continue
		}
		majorityPlace, majorityCount := strictMajorityBirthplace(withPlace)
		if majorityPlace == "" {
			continue
		}

		for _, c := range withPlace {
			if c.placeID == majorityPlace {
				continue
			}
			key := siblingOutlierDedupKey{childID: c.childID, majority: majorityPlace, outlier: c.placeID}
			if emitted[key] {
				continue
			}
			emitted[key] = true
			// A birthplace that may lie inside the majority place is not an
			// outlier: an undated birth or one near a boundary change leaves
			// the temporal path open, and an open path proves nothing.
			if archive.PlaceMayHaveAncestorAt(c.placeID, majorityPlace, c.date) {
				continue
			}
			if archive.PlaceHasAncestorAt(majorityPlace, c.placeID, c.date) {
				issues = append(issues, buildLessSpecificBirthplaceIssue(archive, c, majorityPlace, majorityCount, len(withPlace)))

				continue
			}
			if archive.PlaceMayHaveAncestorAt(majorityPlace, c.placeID, c.date) {
				continue // possibly less specific, but not certainly: skip
			}
			issues = append(issues, buildSiblingOutlierIssue(archive, c, parentID, majorityPlace, majorityCount, len(withPlace), idx, relHypo))
		}
	}

	return issues
}

func checkVitalChronology(archive *glxlib.GLXFile) []AnalysisIssue {
	var issues []AnalysisIssue
	vitals := glxlib.NewPersonVitalsIndex(archive)
	for _, id := range sortedPersonIDs(archive.Persons) {
		conflicts := vitals.VitalChronologyConflicts(id)
		for i := range conflicts {
			conflict := &conflicts[i]
			issues = append(issues, AnalysisIssue{
				Category: "consistency", Severity: "high", Person: id,
				Message: fmt.Sprintf("%s — %s: %s", personName(archive, id), conflict.Subject, conflictValuesString(conflict)),
			})
		}
	}

	return issues
}

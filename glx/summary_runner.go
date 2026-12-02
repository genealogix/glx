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
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	glxlib "github.com/genealogix/glx/go-glx"
	"github.com/genealogix/glx/go-glx/glxdate"
)

// nameVariant holds a single name variant with its type classification.
type nameVariant struct {
	Value    string `json:"value"`
	NameType string `json:"name_type"` // e.g., "birth", "married", "as_recorded"
}

// spouseInfo holds details about a spouse relationship.
type spouseInfo struct {
	PersonID      string `json:"person_id"`
	PersonName    string `json:"person_name"`
	RelType       string `json:"rel_type"`
	MarriageDate  string `json:"marriage_date"`
	MarriagePlace string `json:"marriage_place"`
	Hypothetical  bool   `json:"hypothetical"` // the archive records the union only as a hypothesis
}

// otherRelInfo holds a non-family relationship for display.
type otherRelInfo struct {
	RelType      string `json:"rel_type"`
	Label        string `json:"label"` // how the other participant relates to the person (see otherRelationshipLabel)
	OtherName    string `json:"other_name"`
	OtherID      string `json:"other_id"`
	Hypothetical bool   `json:"hypothetical"` // the archive records the relationship only as a hypothesis
}

// parentChildRelTypes maps relationship types that represent parent-child connections.
var parentChildRelTypes = map[string]bool{
	"parent_child":            true,
	"biological_parent_child": true,
	"adoptive_parent_child":   true,
	"foster_parent_child":     true,
	"step_parent":             true,
	"sibling":                 true,
}

// marriageRelTypes maps relationship types that represent spouse/partner connections.
var marriageRelTypes = map[string]bool{
	glxlib.RelationshipTypeMarriage:          true,
	glxlib.RelationshipTypeCivilUnion:        true,
	glxlib.RelationshipTypeCommonLawMarriage: true,
	glxlib.RelationshipTypePartner:           true,
}

// marriageEventTypes maps event types that record a spousal union. It is the
// event-side counterpart of marriageRelTypes: a marriage recorded only as an
// event still makes its participants spouses. Events that record intent or
// paperwork rather than a union (engagement, marriage_banns, marriage_license,
// marriage_contract, marriage_settlement) are deliberately excluded.
var marriageEventTypes = map[string]bool{
	glxlib.EventTypeMarriage: true,
	// Not in the standard event-type vocabulary, but archives that extend it
	// record these unions as events; the names match their relationship types.
	glxlib.RelationshipTypeCivilUnion:        true,
	glxlib.RelationshipTypeCommonLawMarriage: true,
}

// summarySkippedEventTypes are event types excluded from the life events section.
var summarySkippedEventTypes = map[string]bool{
	"birth": true, "christening": true, "baptism": true,
	"death": true, "burial": true, "cremation": true,
	"marriage": true,
}

// summarySkippedProperties are person properties shown in other sections.
var summarySkippedProperties = map[string]bool{
	"name": true, "primary_name": true,
	"gender": true, "sex": true,
}

// loadArchiveForSummary loads an archive from a path (directory or single file).
func loadArchiveForSummary(path string) (*glxlib.GLXFile, error) {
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

	archive, err := readSingleFileArchive(path, false)
	if err != nil {
		return nil, err
	}

	// Single-file archives don't merge standard vocabularies during load (unlike
	// directory archives via LoadArchiveCached), so populate them here.
	// summary is read-only and mergeStandardVocabularies only fills empty
	// vocabulary maps, so any archive-defined vocabulary is preserved. This lets
	// place-reference properties (e.g. residence) resolve to place names
	// regardless of whether the archive is a directory or a single file. Unlike
	// the directory path, no InvalidateCache call is needed: summary never runs
	// validation, so there is no cached validation result to invalidate.
	if err := mergeStandardVocabularies(archive); err != nil {
		return nil, fmt.Errorf("failed to load standard vocabularies: %w", err)
	}

	return archive, nil
}

// showSummary loads an archive and displays a comprehensive person profile.
func showSummary(archivePath, personQuery string, jsonOutput ...bool) error {
	archive, err := loadArchiveForSummary(archivePath)
	if err != nil {
		return err
	}
	if explorationJSONEnabled(jsonOutput) {
		return printExplorationJSON(buildSummaryJSON(archive, personQuery))
	}

	personID, person, err := findPersonByQuery(archive, personQuery)
	if err != nil {
		return err
	}

	fmt.Printf("=== %s ===\n\n", personID)

	printIdentitySection(person)
	printVitalEventsSection(personID, person, archive)
	printLifeEventsSection(personID, person, archive)
	printFamilySection(personID, archive)
	printOtherRelationshipsSection(personID, archive)
	printLifeHistorySection(personID, person, archive)
	printResearchSection(personID, archive)

	return nil
}

// ============================================================================
// Person lookup
// ============================================================================

// findPersonByQuery looks up a person by exact ID or by name substring match.
func findPersonByQuery(archive *glxlib.GLXFile, query string) (string, *glxlib.Person, error) {
	if person, ok := archive.Persons[query]; ok {
		if person == nil {
			return "", nil, fmt.Errorf("person %q exists in archive but has no data", query)
		}

		return query, person, nil
	}

	lowerQuery := strings.ToLower(query)
	var matches []string

	for id, person := range archive.Persons {
		if person == nil {
			continue
		}
		names := extractAllNameValues(person)
		for _, name := range names {
			if strings.Contains(strings.ToLower(name), lowerQuery) {
				matches = append(matches, id)

				break
			}
		}
	}

	sort.Strings(matches)

	switch len(matches) {
	case 0:
		return "", nil, fmt.Errorf("%w %q", ErrNoPersonMatch, query)
	case 1:
		return matches[0], archive.Persons[matches[0]], nil
	default:
		var lines []string
		for _, id := range matches {
			name := extractPersonName(archive.Persons[id])
			lines = append(lines, fmt.Sprintf("  %s  %s", id, name))
		}

		return "", nil, fmt.Errorf("multiple persons match %q:\n%s\nUse an exact person ID to disambiguate",
			query, strings.Join(lines, "\n"))
	}
}

// ============================================================================
// Name extraction helpers
// ============================================================================

// extractAllNameVariants returns all name variants from a person's properties.
func extractAllNameVariants(person *glxlib.Person) []nameVariant {
	raw, ok := person.Properties["name"]
	if !ok {
		raw, ok = person.Properties["primary_name"]
	}
	if !ok {
		return nil
	}

	if s, ok := raw.(string); ok {
		return []nameVariant{{Value: s}}
	}

	if m, ok := raw.(map[string]any); ok {
		return []nameVariant{nameVariantFromMap(m)}
	}

	if list, ok := raw.([]any); ok {
		var variants []nameVariant
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				variants = append(variants, nameVariantFromMap(m))
			}
		}

		return variants
	}

	return nil
}

// nameVariantFromMap extracts a nameVariant from a structured map.
func nameVariantFromMap(m map[string]any) nameVariant {
	entry := nameVariant{}
	if v, ok := m["value"]; ok {
		entry.Value = fmt.Sprint(v)
	}
	if fields, ok := m["fields"].(map[string]any); ok {
		if t, ok := fields["type"]; ok {
			entry.NameType = fmt.Sprint(t)
		}
	}

	return entry
}

// extractAllNameValues returns just the name strings (no type info).
func extractAllNameValues(person *glxlib.Person) []string {
	variants := extractAllNameVariants(person)
	if len(variants) == 0 {
		return []string{extractPersonName(person)}
	}

	seen := map[string]bool{}
	var names []string
	for _, v := range variants {
		if v.Value != "" && !seen[v.Value] {
			names = append(names, v.Value)
			seen[v.Value] = true
		}
	}

	return names
}

// formatNameType converts a name type code to a display label.
func formatNameType(t string) string {
	switch strings.ToLower(t) {
	case "birth":
		return "Birth Name"
	case "married":
		return "Married Name"
	case "maiden":
		return "Maiden Name"
	case "as_recorded":
		return "As Recorded"
	case "aka":
		return "Also Known As"
	case "nickname":
		return "Nickname"
	case "anglicized":
		return "Anglicized"
	case "professional":
		return "Professional"
	default:
		return snakeCaseToTitle(t)
	}
}

// ============================================================================
// Section printers
// ============================================================================

// printIdentitySection prints name, sex, gender, and alternate names.
// Gender is printed only when it adds information beyond the Sex row — see
// displayableGenderIdentity for the exact predicate. This keeps pre-split
// archives uncluttered (no duplicate value) while still showing identity
// data when the user has recorded it.
func printIdentitySection(person *glxlib.Person) {
	name := extractPersonName(person)
	fmt.Printf("  %-18s%s\n", "Name:", name)

	fmt.Printf("  %-18s%s\n", "Sex:", displayOrDash(personSex(person)))

	if identity := displayableGenderIdentity(person); identity != "" {
		fmt.Printf("  %-18s%s\n", "Gender:", identity)
	}

	if status := glxlib.PersonStatus(person); status != "" {
		fmt.Printf("  %-18s%s\n", "Status:", sanitizeForTerminal(status))
	}

	variants := extractAllNameVariants(person)
	if len(variants) > 1 {
		fmt.Printf("  Alternate Names:\n")

		// Group by type
		grouped := map[string][]string{}
		var typeOrder []string
		for i, v := range variants {
			if i == 0 {
				continue // skip primary name
			}
			key := v.NameType
			if key == "" {
				key = "(untyped)"
			}
			if _, exists := grouped[key]; !exists {
				typeOrder = append(typeOrder, key)
			}
			grouped[key] = append(grouped[key], v.Value)
		}

		for _, key := range typeOrder {
			label := formatNameType(key)
			values := grouped[key]
			fmt.Printf("    %-16s%s\n", label+":", strings.Join(values, ", "))
		}
	}

	fmt.Println()
}

// printVitalEventsSection prints birth, christening, death, burial.
func printVitalEventsSection(personID string, person *glxlib.Person, archive *glxlib.GLXFile) {
	fmt.Println(sectionHeader("Vital Events"))

	derivedBirth, derivedDeath := glxlib.DerivedVitals(archive, personID)

	// Birth: from events, else worked out from a recorded age (#1589)
	birth := findEventForPerson(personID, "birth", archive)
	if birth == "" && derivedBirth != nil {
		birth = derivedVitalText(derivedBirth)
	}
	fmt.Printf("  %-18s%s\n", "Birth:", displayOrDash(birth))

	// Christening/Baptism: from events
	christening := findEventForPerson(personID, "christening", archive)
	if christening == "" {
		christening = findEventForPerson(personID, "baptism", archive)
	}
	fmt.Printf("  %-18s%s\n", "Christening:", displayOrDash(christening))

	// Death: from events, else worked out from a recorded age (#1589)
	death := findEventForPerson(personID, "death", archive)
	if death == "" && derivedDeath != nil {
		death = derivedVitalText(derivedDeath)
	}
	fmt.Printf("  %-18s%s\n", "Death:", displayOrDash(death))

	// Burial/Cremation: events only
	burial := findEventForPerson(personID, "burial", archive)
	if burial == "" {
		burial = findEventForPerson(personID, "cremation", archive)
	}
	fmt.Printf("  %-18s%s\n", "Burial:", displayOrDash(burial))

	fmt.Println()
}

// printLifeEventsSection prints non-vital events and temporal person properties.
func printLifeEventsSection(personID string, person *glxlib.Person, archive *glxlib.GLXFile) {
	fmt.Println(sectionHeader("Life Events"))

	hasContent := false

	// Non-vital, non-marriage events where person participates
	ids := sortedKeys(archive.Events)
	for _, id := range ids {
		event := archive.Events[id]
		if event == nil {
			continue
		}
		if summarySkippedEventTypes[strings.ToLower(event.Type)] {
			continue
		}
		participation, role, ok := glxlib.EventParticipation(event, personID, archive.ParticipantRoles)
		if !ok {
			continue
		}

		label := snakeCaseToTitle(event.Type) + ":"
		if !participation.OwnRecord {
			// Someone else's record: say whose, and the person's role (#1362)
			label = glxlib.AppearanceLabel(event, archive) + " (" + role + "):"
		}
		detail := formatSummaryEventDatePlace(event, archive)
		fmt.Printf("  %-18s%s\n", label, detail)
		hasContent = true
	}

	// Temporal person properties (occupation, residence, religion, etc.)
	if person.Properties != nil {
		var propKeys []string
		for k := range person.Properties {
			if !summarySkippedProperties[k] {
				propKeys = append(propKeys, k)
			}
		}
		sort.Strings(propKeys)

		for _, key := range propKeys {
			raw := person.Properties[key]
			label := snakeCaseToTitle(key)

			// Resolve place-reference properties (e.g. residence) to the place
			// entity's name, matching how event places are displayed. Non-place
			// properties pass a nil resolver and are shown verbatim.
			var resolve func(string) string
			if isPlaceReferenceProperty(key, archive) {
				resolve = func(id string) string { return resolvePlaceName(id, archive) }
			}

			if printTemporalProperty(label, raw, resolve) {
				hasContent = true
			}
		}
	}

	// Properties the person record lacks but proven or probable assertions
	// conclude, marked as coming from those assertions (#1511).
	for _, c := range glxlib.ConcludedPersonProperties(archive, personID) {
		value := c.Value
		if isPlaceReferenceProperty(c.Property, archive) {
			value = resolvePlaceName(value, archive)
		}
		if c.Date != "" {
			value += " (" + displayDate(string(c.Date)) + ")"
		}
		fmt.Printf("  %-18s%s [%s assertion %s]\n", snakeCaseToTitle(c.Property)+":", value, c.Status, strings.Join(c.AssertionIDs, ", "))
		hasContent = true
	}

	if !hasContent {
		fmt.Println("  (none)")
	}

	fmt.Println()
}

// printTemporalProperty prints a person property value, handling temporal lists.
// The resolve function transforms each scalar value before display (e.g. mapping
// a place ID to its place name); a nil resolve leaves values unchanged.
// Returns true if anything was printed.
func printTemporalProperty(label string, raw any, resolve func(string) string) bool {
	if raw == nil {
		return false
	}
	if resolve == nil {
		resolve = func(s string) string { return s }
	}

	// Temporal list
	if list, ok := raw.([]any); ok {
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			value := ""
			if v, exists := m["value"]; exists {
				value = resolve(fmt.Sprint(v))
			}
			date := ""
			if d, exists := m["date"]; exists {
				date = fmt.Sprint(d)
			}
			display := value
			if date != "" {
				display += " (" + date + ")"
			}
			fmt.Printf("  %-18s%s\n", label+":", display)
		}

		return len(list) > 0
	}

	// Structured map with "value" key
	if m, ok := raw.(map[string]any); ok {
		if v, exists := m["value"]; exists {
			fmt.Printf("  %-18s%s\n", label+":", resolve(fmt.Sprint(v)))

			return true
		}
	}

	// Simple string
	if s, ok := raw.(string); ok {
		fmt.Printf("  %-18s%s\n", label+":", resolve(s))

		return true
	}

	return false
}

// printFamilySection prints spouses, parents, and siblings.
func printFamilySection(personID string, archive *glxlib.GLXFile) {
	fmt.Println(sectionHeader("Family"))

	// Spouses
	spouses := findSpouses(personID, archive)
	if len(spouses) == 0 {
		fmt.Printf("  %-18s%s\n", "Spouse:", "(none)")
	}
	for _, sp := range spouses {
		detail := withHypotheticalMarker(sp.PersonName, sp.Hypothetical)
		var parts []string
		if sp.MarriageDate != "" {
			parts = append(parts, sp.MarriageDate)
		}
		if sp.MarriagePlace != "" {
			parts = append(parts, sp.MarriagePlace)
		}
		if len(parts) > 0 {
			detail += "  (m. " + strings.Join(parts, ", ") + ")"
		}
		fmt.Printf("  %-18s%s\n", "Spouse:", detail)
	}

	fam := newFamilyLinks(archive)

	// Parents, then step-parents. Disproven parents are left out of the
	// family and named on an "Excluded" line so the rejected alternatives
	// stay visible; hypothetical parents carry the "(?)" marker.
	ownParents, stepParents := splitStep(fam.parents(personID))
	if len(ownParents) == 0 {
		fmt.Printf("  %-18s%s\n", "Father:", "(unknown)")
		fmt.Printf("  %-18s%s\n", "Mother:", "(unknown)")
	}
	// Two or more surviving birth fathers (or mothers) are alternatives the
	// research has not yet decided between, not several fathers.
	competing := fam.competingBirthParents(personID)
	excluded := fam.excludedParents(personID)
	// Two people in this block with one display name (cousins, a father and
	// his namesake) carry their life dates and ID so they can be told apart.
	blockIDs := make([]string, 0, len(ownParents)+len(stepParents)+len(excluded))
	for _, e := range append(slices.Clone(ownParents), stepParents...) {
		blockIDs = append(blockIDs, e.PersonID)
	}
	blockIDs = append(blockIDs, excluded...)
	labels := glxlib.DistinguishPersonNames(archive, blockIDs)
	label := func(id string) string {
		if p, ok := archive.Persons[id]; !ok || p == nil {
			return summaryPersonName(id, archive)
		}

		return labels[id]
	}
	for _, e := range ownParents {
		name := withHypotheticalMarker(label(e.PersonID), e.Hypothetical)
		if competing[e.PersonID] {
			name += "  (alternative)"
		}
		fmt.Printf("  %-18s%s\n", parentLabel(summaryPersonSex(e.PersonID, archive))+":", name)
	}
	for _, e := range stepParents {
		fmt.Printf("  %-18s%s\n", stepParentLabel(summaryPersonSex(e.PersonID, archive))+":", withHypotheticalMarker(label(e.PersonID), e.Hypothetical))
	}
	if len(excluded) > 0 {
		names := make([]string, 0, len(excluded))
		for _, id := range excluded {
			names = append(names, label(id))
		}
		fmt.Printf("  %-18s%s\n", "Excluded:", strings.Join(names, ", ")+"  (disproven parent)")
	}

	// Siblings, kept apart from half- and step-siblings.
	siblings := fam.siblings(personID)
	if len(siblings) == 0 {
		fmt.Printf("  %-18s%s\n", "Siblings:", "(none found)")
	}
	for _, group := range []struct{ kind, label string }{
		{siblingKindFull, "Siblings:"},
		{siblingKindHalf, "Half-siblings:"},
		{siblingKindStep, "Step-siblings:"},
	} {
		var names []string
		for _, sib := range siblings {
			if sib.Kind == group.kind {
				names = append(names, withHypotheticalMarker(summaryPersonName(sib.PersonID, archive), sib.Hypothetical))
			}
		}
		if len(names) > 0 {
			fmt.Printf("  %-18s%s\n", group.label, strings.Join(names, ", "))
		}
	}

	fmt.Println()
}

// summaryPersonName returns a person's display name, or the ID when the
// person is missing from the archive.
func summaryPersonName(personID string, archive *glxlib.GLXFile) string {
	if p, ok := archive.Persons[personID]; ok && p != nil {
		return extractPersonName(p)
	}

	return personID
}

// summaryPersonSex returns a person's recorded sex, or "" when unknown.
func summaryPersonSex(personID string, archive *glxlib.GLXFile) string {
	if p, ok := archive.Persons[personID]; ok && p != nil {
		return personSex(p)
	}

	return ""
}

// printOtherRelationshipsSection prints non-family relationships.
func printOtherRelationshipsSection(personID string, archive *glxlib.GLXFile) {
	rels := findOtherRelationships(personID, archive)
	if len(rels) == 0 {
		return
	}

	fmt.Println(sectionHeader("Relationships"))
	for _, r := range rels {
		fmt.Printf("  %-18s%s\n", r.Label+":", withHypotheticalMarker(r.OtherName, r.Hypothetical))
	}
	fmt.Println()
}

// printLifeHistorySection prints an auto-generated biographical narrative.
func printLifeHistorySection(personID string, person *glxlib.Person, archive *glxlib.GLXFile) {
	history := generateLifeHistory(personID, person, archive)
	if history == "" {
		return
	}

	fmt.Println(sectionHeader("Life History"))
	fmt.Printf("  %s\n\n", history)
}

// ============================================================================
// Relationship finders
// ============================================================================

// findSpouses finds spouse/partner relationships for a person, from both
// relationship entities and marriage events. A marriage that exists only as an
// event (the shape `glx add event --type marriage` produces) yields spouses
// too; spouses already found via a relationship are not repeated.
func findSpouses(personID string, archive *glxlib.GLXFile) []spouseInfo {
	var spouses []spouseInfo
	seen := map[string]bool{}
	standings := glxlib.NewRelationshipStandingIndex(archive)

	ids := sortedKeys(archive.Relationships)
	for _, relID := range ids {
		rel := archive.Relationships[relID]
		if rel == nil || !marriageRelTypes[strings.ToLower(rel.Type)] {
			continue
		}

		if !hasParticipant(personID, rel.Participants) {
			continue
		}

		for _, p := range rel.Participants {
			if p.Person == personID || p.Person == "" || seen[p.Person] {
				continue
			}
			standing := standings.Link(relID, personID, p.Person)
			if standing == glxlib.RelationshipStandingDisproven {
				continue
			}
			seen[p.Person] = true

			info := relationshipSpouse(personID, p.Person, rel, archive)
			info.Hypothetical = standing == glxlib.RelationshipStandingHypothetical
			spouses = append(spouses, info)
		}
	}

	spouses = append(spouses, findEventOnlySpouses(personID, seen, archive)...)

	// Sort spouses chronologically by full date (not just year).
	// Uses dateSortKey which handles ISO dates, prefixed dates, and
	// sorts undated ("\xff") after all dated entries.
	sort.SliceStable(spouses, func(i, j int) bool {
		ki := dateSortKey(spouses[i].MarriageDate)
		kj := dateSortKey(spouses[j].MarriageDate)

		return ki < kj
	})

	return spouses
}

// relationshipSpouse builds the spouse entry for spouseID in a union
// relationship of personID, dating it from the relationship's start_event or,
// failing that, a marriage event naming both.
func relationshipSpouse(personID, spouseID string, rel *glxlib.Relationship, archive *glxlib.GLXFile) spouseInfo {
	info := spouseInfo{
		PersonID:   spouseID,
		RelType:    rel.Type,
		PersonName: summaryPersonName(spouseID, archive),
	}

	// Get marriage date/place from start_event
	if rel.StartEvent != "" {
		if ev, ok := archive.Events[rel.StartEvent]; ok && ev != nil {
			info.MarriageDate = string(ev.Date)
			info.MarriagePlace = resolvePlaceName(ev.PlaceID, archive)
		}
	}

	// If no start_event, search for a marriage event with both participants
	if info.MarriageDate == "" {
		info.MarriageDate, info.MarriagePlace = findMarriageEvent(personID, spouseID, archive)
	}

	return info
}

// findEventOnlySpouses derives spouses from marriage events in which the
// person is one of the couple (groom, bride, spouse, principal), skipping any
// person in seen (already found via a relationship). Only the other members
// of the couple are spouses: the bride's father or a witness named in the
// entry is not, and a person named in it only as father or witness has no
// spouse there at all (#1362). Every spouse it returns is marked in seen, so
// an event modeled twice does not produce the same spouse twice.
func findEventOnlySpouses(personID string, seen map[string]bool, archive *glxlib.GLXFile) []spouseInfo {
	var spouses []spouseInfo

	for _, evID := range sortedKeys(archive.Events) {
		ev := archive.Events[evID]
		if ev == nil || !marriageEventTypes[strings.ToLower(ev.Type)] {
			continue
		}

		if !ownsSummaryEvent(personID, ev, archive) {
			continue
		}

		for _, p := range ev.Participants {
			if p.Person == personID || p.Person == "" || seen[p.Person] || !isCoupleRole(p.Role) {
				continue
			}
			if !glxlib.ClassifyParticipation(ev.Type, p.Role, archive.ParticipantRoles).OwnRecord {
				continue
			}
			seen[p.Person] = true

			info := spouseInfo{
				PersonID:      p.Person,
				RelType:       ev.Type,
				MarriageDate:  string(ev.Date),
				MarriagePlace: resolvePlaceName(ev.PlaceID, archive),
			}

			if sp, ok := archive.Persons[p.Person]; ok && sp != nil {
				info.PersonName = extractPersonName(sp)
			} else {
				info.PersonName = p.Person
			}

			spouses = append(spouses, info)
		}
	}

	return spouses
}

// findMarriageEvent searches for a marriage event in which both persons are
// members of the couple.
func findMarriageEvent(personA, personB string, archive *glxlib.GLXFile) (date, place string) {
	ids := sortedKeys(archive.Events)
	for _, id := range ids {
		ev := archive.Events[id]
		if ev == nil {
			continue
		}
		if !strings.EqualFold(ev.Type, "marriage") {
			continue
		}
		if ownsSummaryEvent(personA, ev, archive) && ownsSummaryEvent(personB, ev, archive) {
			return string(ev.Date), resolvePlaceName(ev.PlaceID, archive)
		}
	}

	return "", ""
}

// isCoupleRole reports whether a marriage-event participant role names one of
// the couple. The empty role is the participant default (principal).
func isCoupleRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "", glxlib.ParticipantRolePrincipal, glxlib.ParticipantRoleSubject,
		glxlib.ParticipantRoleGroom, glxlib.ParticipantRoleBride, glxlib.ParticipantRoleSpouse,
		"husband", "wife":
		return true
	}

	return false
}

// findParentIDs finds the IDs of a person's parents (including step-parents),
// leaving out parents recorded only in disproven relationships.
func findParentIDs(personID string, archive *glxlib.GLXFile) []string {
	return edgeIDs(newFamilyLinks(archive).parents(personID))
}

// findChildIDs finds the IDs of a person's children (including stepchildren),
// in birth order, leaving out disproven links.
func findChildIDs(personID string, archive *glxlib.GLXFile) []string {
	return edgeIDs(newFamilyLinks(archive).children(personID))
}

// findSiblingIDs finds a person's siblings of every kind (full, half, and
// step), in birth order, through surviving parent-child links and explicit
// sibling relationships.
func findSiblingIDs(personID string, archive *glxlib.GLXFile) []string {
	return siblingIDs(newFamilyLinks(archive).siblings(personID))
}

// siblingIDs returns the person IDs of sibs, in order.
func siblingIDs(sibs []siblingEdge) []string {
	ids := make([]string, 0, len(sibs))
	for _, s := range sibs {
		ids = append(ids, s.PersonID)
	}

	return ids
}

// findOtherRelationships finds non-family relationships involving a person.
// Disproven relationships are left out; hypothetical ones are flagged.
func findOtherRelationships(personID string, archive *glxlib.GLXFile) []otherRelInfo {
	var rels []otherRelInfo
	standings := glxlib.NewRelationshipStandingIndex(archive)

	ids := sortedKeys(archive.Relationships)
	for _, relID := range ids {
		rel := archive.Relationships[relID]
		if rel == nil {
			continue
		}
		relType := strings.ToLower(rel.Type)

		if parentChildRelTypes[relType] || marriageRelTypes[relType] {
			continue
		}

		if !hasParticipant(personID, rel.Participants) {
			continue
		}

		myRole := ""
		for _, p := range rel.Participants {
			if p.Person == personID {
				myRole = p.Role

				break
			}
		}

		for _, p := range rel.Participants {
			if p.Person == personID {
				continue
			}
			standing := standings.Link(relID, personID, p.Person)
			if standing == glxlib.RelationshipStandingDisproven {
				continue
			}
			rels = append(rels, otherRelInfo{
				RelType:      rel.Type,
				Label:        otherRelationshipLabel(rel.Type, myRole, p.Role, archive),
				OtherName:    summaryPersonName(p.Person, archive),
				OtherID:      p.Person,
				Hypothetical: standing == glxlib.RelationshipStandingHypothetical,
			})
		}
	}

	return rels
}

// otherRelationshipLabel labels the other participant of a relationship from
// the person's point of view. When the two hold different roles the other
// person's role names them (a godparent's line reads "Godchild: Adam", a
// guardian's "Ward: Rachel"); when the roles match or either is missing, the
// relationship is symmetric and its type is the label ("Neighbor", "Associate").
func otherRelationshipLabel(relType, myRole, otherRole string, archive *glxlib.GLXFile) string {
	if otherRole == "" || myRole == "" || strings.EqualFold(myRole, otherRole) {
		return snakeCaseToTitle(relType)
	}
	// Archives written before guardian/ward roles existed record a guardianship
	// with the parent/child roles; name those by what they mean here.
	if strings.EqualFold(relType, glxlib.RelationshipTypeGuardian) {
		switch strings.ToLower(otherRole) {
		case glxlib.ParticipantRoleParent:
			return "Guardian"
		case glxlib.ParticipantRoleChild:
			return "Ward"
		}
	}

	return vocabLabel(archive.ParticipantRoles, otherRole)
}

// vocabLabel returns a vocabulary entry's label, falling back to the
// title-cased key when the entry or its label is missing.
func vocabLabel(vocab map[string]*glxlib.VocabularyEntry, key string) string {
	if entry, ok := vocab[key]; ok && entry != nil && entry.Label != "" {
		return entry.Label
	}

	return snakeCaseToTitle(key)
}

// ============================================================================
// Event and place helpers
// ============================================================================

// findEventForPerson finds the first event of a given type where the person is a
// principal/subject participant. Uses glxlib.FindPersonEvent which already filters
// by role (principal, subject, or empty).
func findEventForPerson(personID, eventType string, archive *glxlib.GLXFile) string {
	_, event := glxlib.FindPersonEvent(archive, personID, eventType)
	if event == nil {
		return ""
	}

	return formatSummaryEventDatePlace(event, archive)
}

// hasParticipant checks if a person is among participants.
func hasParticipant(personID string, participants []glxlib.Participant) bool {
	for _, p := range participants {
		if p.Person == personID {
			return true
		}
	}

	return false
}

// ownsSummaryEvent reports whether the event is the person's own record
// (their own death, one of the couple in a marriage), not one in which they
// are named as spouse of the deceased, parent, witness or the like.
func ownsSummaryEvent(personID string, event *glxlib.Event, archive *glxlib.GLXFile) bool {
	participation, _, ok := glxlib.EventParticipation(event, personID, archive.ParticipantRoles)

	return ok && participation.OwnRecord
}

// formatSummaryEventDatePlace formats an event's date and place for display.
func formatSummaryEventDatePlace(event *glxlib.Event, archive *glxlib.GLXFile) string {
	date := formatReadableDate(string(event.Date))
	place := resolvePlaceName(event.PlaceID, archive)

	switch {
	case date != "" && place != "":
		return date + ", " + place
	case date != "":
		return date
	case place != "":
		return place
	default:
		return "(no details)"
	}
}

// formatPropertyDatePlace combines a date property and a place property.
func formatPropertyDatePlace(props map[string]any, dateKey, placeKey string, archive *glxlib.GLXFile) string {
	date := formatReadableDate(propertyString(props, dateKey))
	placeID := propertyString(props, placeKey)
	place := resolvePlaceName(placeID, archive)

	switch {
	case date != "" && place != "":
		return date + ", " + place
	case date != "":
		return date
	case place != "":
		return place
	default:
		return ""
	}
}

// formatPropertyPlace returns a resolved place name from a person property.
// Handles plain string values ("place-id") and map values ({"value": "place-id"}).
func formatPropertyPlace(props map[string]any, placeKey string, archive *glxlib.GLXFile) string {
	raw, ok := props[placeKey]
	if !ok {
		return ""
	}
	var placeID string
	switch v := raw.(type) {
	case string:
		placeID = v
	case map[string]any:
		if val, ok := v["value"].(string); ok {
			placeID = val
		}
	}

	return resolvePlaceName(placeID, archive)
}

// resolvePlaceName looks up a place ID and returns its name.
func resolvePlaceName(placeID string, archive *glxlib.GLXFile) string {
	if placeID == "" {
		return ""
	}
	if place, ok := archive.Places[placeID]; ok && place != nil {
		return place.Name
	}

	return placeID
}

// isPlaceReferenceProperty reports whether a person property is declared as a
// place reference (reference_type: places) in the loaded vocabulary. Residence
// is the canonical example. Returns false when the vocabulary isn't loaded
// (e.g. a single-file archive whose standard vocabularies weren't merged): a
// read from a nil PersonProperties map is safe in Go and simply reports no
// definition, so such values are shown verbatim.
func isPlaceReferenceProperty(key string, archive *glxlib.GLXFile) bool {
	def, ok := archive.PersonProperties[key]

	return ok && def != nil && def.ReferenceType == glxlib.EntityTypePlaces.String()
}

// ============================================================================
// Life history narrative
// ============================================================================

// generateLifeHistory creates a brief biographical paragraph from archive data.
func generateLifeHistory(personID string, person *glxlib.Person, archive *glxlib.GLXFile) string {
	var sentences []string

	name := extractPersonName(person)
	subject, possessive := pronounFor(person)

	// Birth
	birthDate, birthPlace := findEventDatePlace(personID, "birth", archive)
	if birthDate != "" || birthPlace != "" {
		s := name + " was born"
		if birthDate != "" {
			s += " " + narrativeDate(birthDate)
		}
		if birthPlace != "" {
			s += " in " + birthPlace
		}
		sentences = append(sentences, s+".")
	}

	fam := newFamilyLinks(archive)

	sentences = append(sentences, parentSentences(personID, subject, possessive, fam, archive)...)

	// Marriages
	spouses := findSpouses(personID, archive)
	for _, sp := range spouses {
		s := subject + " married " + sp.PersonName
		if sp.MarriageDate != "" {
			s += " " + narrativeDate(sp.MarriageDate)
		}
		if sp.MarriagePlace != "" {
			s += " in " + sp.MarriagePlace
		}
		sentences = append(sentences, s+".")
	}

	if c := childrenSentence(personID, subject, fam, archive); c != "" {
		sentences = append(sentences, c)
	}

	sentences = append(sentences, notableLifeSentences(personID, possessive, archive)...)

	// Death
	deathDate, deathPlace := findEventDatePlace(personID, "death", archive)
	if deathDate != "" || deathPlace != "" {
		s := subject + " died"
		if deathDate != "" {
			s += " " + narrativeDate(deathDate)
		}
		if deathPlace != "" {
			s += " in " + deathPlace
		}
		sentences = append(sentences, s+".")
	}

	return strings.Join(sentences, " ")
}

// Keep separate proceedings, including declarations and final admissions, in
// date order. The timeline retains their IDs; prose preserves recorded subtype
// or title without interpreting either as a legal conclusion.
func notableLifeSentences(personID, possessive string, archive *glxlib.GLXFile) []string {
	var sentences []string
	entries := collectTimelineEntries(personID, archive, false)
	for i := range entries {
		entry := &entries[i]
		event := archive.Events[entry.EventID]
		if !slices.Contains([]string{"immigration", "naturalization", "military_service"}, strings.ToLower(event.Type)) || !ownsSummaryEvent(personID, event, archive) {
			continue
		}
		label := strings.ToLower(snakeCaseToTitle(event.Type))
		subtype, _ := event.Properties["event_subtype"].(string)
		if subtype = strings.TrimSpace(subtype); subtype != "" {
			label += " (" + subtype + ")"
		} else if title := strings.TrimSpace(event.Title); title != "" {
			label += " (" + title + ")"
		}
		s := possessive + " " + label + " was recorded"
		if event.Date != "" {
			s += " " + narrativeDate(string(event.Date))
		}
		if place := resolvePlaceName(event.PlaceID, archive); place != "" {
			s += " in " + place
		}
		sentences = append(sentences, capitalize(s)+".")
	}

	return sentences
}

// parentSentences narrates a person's parents, then step-parents
// ("She was the child of A and B. Her stepfather was C."). Hypothetical
// parents keep the "(?)" marker; disproven ones are already gone.
func parentSentences(personID, subject, possessive string, fam *familyLinks, archive *glxlib.GLXFile) []string {
	var sentences []string
	ownParents, stepParents := splitStep(fam.parents(personID))
	if names := narrativeNames(ownParents, archive, false); len(names) > 0 {
		sentences = append(sentences, subject+" was the child of "+joinNames(names)+".")
	}
	if names := narrativeNames(stepParents, archive, false); len(names) > 0 {
		label := "stepparents"
		verb := "were"
		if len(names) == 1 {
			label = strings.ToLower(stepParentLabel(summaryPersonSex(stepParents[0].PersonID, archive)))
			verb = "was"
		}
		sentences = append(sentences, capitalize(possessive)+" "+label+" "+verb+" "+joinNames(names)+".")
	}

	return sentences
}

// childrenSentence narrates a person's children, then stepchildren ("He had
// six children: ..., and two stepdaughters, Peggy and Rachel Call."), or
// returns "" when there are neither.
func childrenSentence(personID, subject string, fam *familyLinks, archive *glxlib.GLXFile) string {
	ownChildren, stepChildren := splitStep(fam.children(personID))
	var parts []string
	if names := narrativeNames(ownChildren, archive, true); len(names) > 0 {
		childWord := "children"
		if len(names) == 1 {
			childWord = "child"
		}
		parts = append(parts, fmt.Sprintf("%s %s: %s", numberWord(len(names)), childWord, joinNames(names)))
	}
	if len(stepChildren) > 0 {
		parts = append(parts, fmt.Sprintf("%s %s, %s",
			numberWord(len(stepChildren)), stepChildWord(stepChildren, archive), joinStepChildNames(stepChildren, archive)))
	}
	if len(parts) == 0 {
		return ""
	}

	return subject + " had " + strings.Join(parts, ", and ") + "."
}

// narrativeNames returns the display names of the edges' people, skipping
// people missing from the archive, with the "(?)" marker on hypothetical ones.
// givenOnly shortens each name to the whole given name, "Johann Conrad" rather
// than "Johann" (#1364), for a person's own children, who share the family's
// surname.
func narrativeNames(edges []familyEdge, archive *glxlib.GLXFile, givenOnly bool) []string {
	var names []string
	for _, e := range edges {
		p, ok := archive.Persons[e.PersonID]
		if !ok || p == nil {
			continue
		}
		name := extractPersonName(p)
		if given := extractGivenName(p); givenOnly && given != "" {
			name = given
		}
		if e.Hypothetical {
			name += " " + hypotheticalMarker
		}
		names = append(names, name)
	}

	return names
}

// stepChildWord returns "stepson(s)", "stepdaughter(s)", or "stepchild(ren)"
// depending on the stepchildren's recorded sexes.
func stepChildWord(edges []familyEdge, archive *glxlib.GLXFile) string {
	sexes := map[string]bool{}
	for _, e := range edges {
		sexes[strings.ToLower(summaryPersonSex(e.PersonID, archive))] = true
	}
	plural := len(edges) != 1
	switch {
	case len(sexes) == 1 && sexes[glxlib.SexMale]:
		if plural {
			return "stepsons"
		}

		return "stepson"
	case len(sexes) == 1 && sexes[glxlib.SexFemale]:
		if plural {
			return "stepdaughters"
		}

		return "stepdaughter"
	case plural:
		return "stepchildren"
	default:
		return "stepchild"
	}
}

// joinStepChildNames joins stepchildren's names for the narrative. They often
// carry another surname, so names are kept whole; when every name ends in the
// same surname it is written once ("Peggy and Rachel Call").
func joinStepChildNames(edges []familyEdge, archive *glxlib.GLXFile) string {
	names := narrativeNames(edges, archive, false)
	if len(names) < 2 {
		return joinNames(names)
	}

	surname := ""
	given := make([]string, 0, len(names))
	for _, n := range names {
		parts := strings.Fields(n)
		if len(parts) < 2 || strings.HasSuffix(n, hypotheticalMarker) {
			return joinNames(names)
		}
		last := parts[len(parts)-1]
		if surname == "" {
			surname = last
		} else if last != surname {
			return joinNames(names)
		}
		given = append(given, strings.Join(parts[:len(parts)-1], " "))
	}

	return joinNames(given) + " " + surname
}

// capitalize upper-cases the first letter of s.
func capitalize(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)

	return strings.ToUpper(string(r)) + s[size:]
}

// findEventDatePlace returns the date and place of the first event of a given
// type that is the person's own record: a husband named as spouse on his
// wife's death did not die on her date (#1362).
func findEventDatePlace(personID, eventType string, archive *glxlib.GLXFile) (string, string) {
	ids := sortedKeys(archive.Events)
	for _, id := range ids {
		event := archive.Events[id]
		if event == nil {
			continue
		}
		if !strings.EqualFold(event.Type, eventType) {
			continue
		}
		if ownsSummaryEvent(personID, event, archive) {
			return string(event.Date), resolvePlaceName(event.PlaceID, archive)
		}
	}

	return "", ""
}

// narrativeDate converts a GLX date string to narrative form. It reads the
// parsed date rather than the text, so every keyword, range form, calendar
// prefix, and era glxdate knows renders the same way here.
func narrativeDate(date string) string {
	d, _ := glxlib.DateString(date).Parse()
	_, form := glxlib.ExtractCalendarPrefix(glxlib.DateString(d.String()))

	switch {
	case d.IsOpenStart():
		return "until " + narrativePoint(d.End())
	case d.IsOpenEnded():
		return "from " + narrativePoint(d.Start())
	case d.IsRange() && strings.HasPrefix(string(form), "FROM "):
		return "from " + narrativePoint(d.Start()) + " to " + narrativePoint(d.End())
	case d.IsRange():
		return "between " + narrativePoint(d.Start()) + " and " + narrativePoint(d.End())
	}

	body := narrativePoint(d)
	switch d.Qualifier() {
	case glxdate.QualifierAbout:
		return "about " + body
	case glxdate.QualifierBefore:
		return "before " + body
	case glxdate.QualifierAfter:
		return "after " + body
	case glxdate.QualifierEstimated:
		return "an estimated " + body
	case glxdate.QualifierCalculated:
		return "a calculated " + body
	case glxdate.QualifierInterpreted:
		if text, ok := d.InterpretedText(); ok {
			return "on or about " + body + " (recorded as " + text + ")"
		}

		return "on or about " + body
	case glxdate.QualifierNone:
	}

	if _, hasDay := d.Day(); hasDay {
		return "on " + body
	}

	return "in " + body
}

// narrativePoint renders one date component readably: the body without its
// calendar prefix through formatReadableDate, then the calendar name when
// the date is not Gregorian.
func narrativePoint(d glxdate.Date) string {
	_, prefixed := glxlib.ExtractCalendarPrefix(glxlib.DateString(d.Start().String()))
	body := string(prefixed)
	// A point date carries its own qualifier and any INT text; the caller
	// has already spoken for those.
	if kw := d.Qualifier().Keyword(); kw != "" {
		body = strings.TrimPrefix(body, kw+" ")
	}
	if text, ok := d.InterpretedText(); ok {
		body = strings.TrimSuffix(body, " ("+text+")")
	}

	return formatReadableDate(body) + calendarLabel(d.CalendarName())
}

// pronounFor returns subject ("He"/"She"/"They") and possessive ("his"/"her"/"their")
// pronouns. Prefers self-identified gender over recorded sex because pronouns
// are an identity concern, not a recorded-document concern — a person's current
// gender identity is the right source when present. Falls back to recorded sex
// for archives that only carry `sex` (most historical records). Unrecognized
// values and `nonbinary`/`other` fall through to singular they/their.
func pronounFor(person *glxlib.Person) (subject, possessive string) {
	// Both properties are declared `temporal: true`, so propertyScalar (not
	// propertyString) is required — a temporal-shape value would otherwise
	// stringify through fmt.Sprint to `map[...]`/`[...]`, never match
	// male/female, and silently fall through to they/their.
	gender := strings.ToLower(propertyScalar(person.Properties[glxlib.PersonPropertyGender]))
	if gender == "" {
		gender = strings.ToLower(propertyScalar(person.Properties[glxlib.PersonPropertySex]))
	}

	switch gender {
	case glxlib.GenderMale:
		return "He", "his"
	case glxlib.GenderFemale:
		return "She", "her"
	default:
		return "They", "their"
	}
}

// numberWord returns the English word for small numbers, or the numeral for larger ones.
func numberWord(n int) string {
	words := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"}
	if n >= 0 && n < len(words) {
		return words[n]
	}

	return strconv.Itoa(n)
}

// joinNames joins names with commas and "and" before the last.
func joinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	default:
		return strings.Join(names[:len(names)-1], ", ") + ", and " + names[len(names)-1]
	}
}

// ============================================================================
// Display helpers
// ============================================================================

// sectionHeader returns a formatted section header line.
func sectionHeader(title string) string {
	const width = 50
	prefix := "── " + title + " "
	remaining := max(width-utf8.RuneCountInString(prefix), 2)

	return prefix + strings.Repeat("─", remaining)
}

// displayOrDash returns "—" for empty strings.
func displayOrDash(s string) string {
	if s == "" {
		return "—"
	}

	return s
}

// snakeCaseToTitle converts "snake_case" to "Title Case".
func snakeCaseToTitle(s string) string {
	if s == "" {
		return ""
	}
	parts := strings.Split(s, "_")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}

	return strings.Join(parts, " ")
}

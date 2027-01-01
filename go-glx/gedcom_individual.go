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
	"fmt"
	"slices"
	"strings"
)

// newPersonID returns an ID for the person of an INDI record. The ID is
// needed before the record is converted, so the generator is given a person
// that has only the record's names.
func newPersonID(indiRecord *GEDCOMRecord, conv *ConversionContext) string {
	person := &Person{Properties: make(map[string]any)}
	for _, sub := range indiRecord.SubRecords {
		if sub.Tag == GedcomTagName {
			nameSubstructure := extractNameSubstructure(sub)
			parsedName := parseGEDCOMName(sub.Value, nameSubstructure)
			addParsedName(person, &parsedName, nameSubstructure)
		}
	}

	return conv.newID(EntityTypePersons, person)
}

// addParsedName stores a parsed NAME record as a value of the person's name
// property. Name fields are stored only when the GEDCOM record states them;
// none are inferred from the name string.
func addParsedName(person *Person, parsedName *PersonName, nameSubstructure *NameSubstructure) {
	fullName := parsedName.FormatFullName()
	if fullName == "" {
		return
	}
	nameValue := map[string]any{"value": fullName} //nolint:goconst // the matching constant is for GEDCOM extensions
	if fields := nameSubstructure.ToFields(); fields != nil {
		nameValue["fields"] = fields
	}
	appendNameProperty(person, nameValue)
}

// convertIndividual converts a GEDCOM INDI record to a GLX Person
//
//nolint:gocognit,gocyclo // GEDCOM conversion has inherent branching complexity
func convertIndividual(indiRecord *GEDCOMRecord, conv *ConversionContext) error {
	if indiRecord.Tag != GedcomTagIndi {
		return fmt.Errorf("%w: expected %s, got %s", ErrUnexpectedRecordType, GedcomTagIndi, indiRecord.Tag)
	}

	// Use pre-assigned person ID (from ASSO pre-pass) or generate a new one
	personID, exists := conv.PersonIDMap[indiRecord.XRef]
	if !exists {
		personID = newPersonID(indiRecord, conv)
		conv.PersonIDMap[indiRecord.XRef] = personID
	}

	conv.Logger.LogInfof("Converting INDI %s -> %s", indiRecord.XRef, personID)

	// Create person entity
	person := &Person{
		Properties: make(map[string]any),
	}

	// The EXID vocabulary mapping selects the property; the shared reader consumes EXID and REFN.
	if propertyKey, ok := conv.GEDCOMIndex.PersonProperties[GedcomTagExid]; ok {
		extractExternalIDs(indiRecord, propertyKey, person.Properties)
	}

	// Process all subrecords
	for _, sub := range indiRecord.SubRecords {
		switch sub.Tag {
		case GedcomTagName:
			// Parse name
			nameSubstructure := extractNameSubstructure(sub)
			parsedName := parseGEDCOMName(sub.Value, nameSubstructure)
			addParsedName(person, &parsedName, nameSubstructure)

			// Create name assertion (with evidence/citations)
			createNameAssertion(personID, &parsedName, sub, conv)

		case GedcomTagSex:
			// Sex mapping (what the source recorded)
			sex := mapGEDCOMSex(sub.Value)
			person.Properties[PersonPropertySex] = sex

			// Create assertion
			createPropertyAssertion(personID, PersonPropertySex, sex, sub, conv)

		case GedcomTagBirt, GedcomTagChr, GedcomTagDeat, GedcomTagBuri, GedcomTagCrem, GedcomTagAdop, GedcomTagBapm, GedcomTagBarm, GedcomTagBatm, GedcomTagBasm,
			GedcomTagBles, GedcomTagChra, GedcomTagConf, GedcomTagFcom, GedcomTagOrdn, GedcomTagNatu, GedcomTagEmig, GedcomTagImmi,
			GedcomTagProb, GedcomTagWill, GedcomTagGrad, GedcomTagReti, GedcomTagEven:
			// Convert vital/individual event
			if err := convertIndividualEvent(personID, person, sub, conv); err != nil {
				conv.addWarning(indiRecord.Line, sub.Tag, err.Error())
			}

		case GedcomTagCens:
			convertCensus(personID, person, sub, conv)

		case GedcomTagOccu, GedcomTagReli, GedcomTagEduc, GedcomTagNati, GedcomTagCast, GedcomTagSsn:
			// Simple person properties - resolved via vocabulary index
			handlePersonPropertyTag(personID, person, sub.Tag, sub, conv)

		case GedcomTagResi:
			// Residence - convert to event or property
			convertResidence(personID, person, sub, conv)

		case GedcomTagTitl:
			// Title of nobility, rank, or honor (e.g., Dr., Sir, Baron)
			// May have CONT/CONC for long titles - needs extractTextWithContinuation
			// May have DATE sub-records (e.g., habsburg file) - preserve as temporal list
			titleText := extractTextWithContinuation(sub)
			if titleText != "" {
				if propertyKey, ok := conv.GEDCOMIndex.PersonProperties[sub.Tag]; ok {
					convertPropertyWithDate(personID, person, propertyKey, titleText, sub, conv)
				}
			}

		case GedcomTagFact:
			// Generic fact - convert to property or event
			if err := convertFact(personID, person, sub, conv); err != nil {
				conv.addWarning(indiRecord.Line, GedcomTagFact, err.Error())
			}

		case GedcomTagNote:
			// Notes — store in struct field, not Properties
			noteText := extractNoteText(sub, conv)
			if noteText != "" {
				person.Notes = append(person.Notes, noteText)
			}

		case GedcomTagSour:
			// Citations of the person as a whole are read below; those under a
			// name, property or event are read with it.

		case GedcomTagObje:
			handleOBJE(sub, person.Properties, conv)

		case GedcomTagFamc:
			// Family as child - defer for family processing
			conv.DeferredFamilyLinks = append(conv.DeferredFamilyLinks, childFamilyLink(personID, sub, conv))

		case GedcomTagAsso:
			// INDI associations are resolved after families.

		case GedcomTagExid, GedcomTagRefn:
			// Read above when the vocabulary maps EXID; otherwise keep the value
			// as an administrative property rather than dropping it.
			if _, mapped := conv.GEDCOMIndex.PersonProperties[GedcomTagExid]; !mapped && sub.Value != "" {
				person.Properties[strings.ToLower(sub.Tag)] = sub.Value
			}

		case GedcomTagFams:
			// Family as spouse - defer for family processing
			conv.DeferredFamilyLinks = append(conv.DeferredFamilyLinks, &FamilyLink{
				PersonID:  personID,
				FamilyRef: sub.Value,
				LinkType:  ParticipantRoleSpouse,
			})

		case GedcomTagNo:
			// Negative assertion (GEDCOM 7.0)
			convertNegativeAssertion(personID, sub, conv)

		default:
			if isExtensionTag(sub.Tag) {
				appendExtensionTag(person.Properties, sub)
			} else if sub.Value != "" && len(sub.Tag) > 0 {
				// Administrative/reference tags - store as properties if they have values
				propKey := strings.ToLower(sub.Tag)
				person.Properties[propKey] = sub.Value
			}
		}
	}

	createExistentialAssertions(personID, indiRecord, conv)

	// Store person
	conv.GLX.Persons[personID] = person
	conv.Stats.PersonsCreated++

	return nil
}

// childFamilyLink reads a FAMC record: the pedigree linkage (PEDI), and the
// status (STAT) and notes that say how certain the link is. FAMC takes no SOUR
// and an assertion needs evidence, so the status is kept as a note, as an
// unreadable QUAY is.
func childFamilyLink(personID string, famc *GEDCOMRecord, conv *ConversionContext) *FamilyLink {
	link := &FamilyLink{PersonID: personID, FamilyRef: famc.Value, LinkType: ParticipantRoleChild, Line: famc.Line}
	for _, sub := range famc.SubRecords {
		switch sub.Tag {
		case GedcomTagPedi:
			if link.PedigreeType == "" {
				link.PedigreeType = strings.ToLower(sub.Value)
			}
		case GedcomTagStat:
			if sub.Value == "" {
				continue
			}
			note := "GEDCOM STAT: " + sub.Value
			phraseAt := slices.IndexFunc(sub.SubRecords, func(r *GEDCOMRecord) bool { return r.Tag == GedcomTagPhrase })
			if phraseAt >= 0 {
				note += ". " + extractTextWithContinuation(sub.SubRecords[phraseAt])
			}
			link.Notes = append(link.Notes, note)
			link.Status = sub.Value
		case GedcomTagNote:
			if text := extractNoteText(sub, conv); text != "" {
				link.Notes = append(link.Notes, text)
			}
		case GedcomTagSnote:
			if text := conv.SharedNotes[sub.Value]; text != "" {
				link.Notes = append(link.Notes, text)
			}
		}
	}

	return link
}

// createExistentialAssertions records the citations on the INDI itself. Each says
// no more than that the source documents the person, which is an existential
// assertion. Citations with no standing of their own share one assertion. Those
// with a NOTE that export wrote for an existential assertion get back the
// assertion it describes, so a source that disproves the person does not return
// as support.
func createExistentialAssertions(personID string, indiRecord *GEDCOMRecord, conv *ConversionContext) {
	type group struct {
		assertion *Assertion
		record    *GEDCOMRecord
	}
	var groups []*group
	byNote := make(map[string]*group)
	for _, sub := range indiRecord.SubRecords {
		if sub.Tag != GedcomTagSour {
			continue
		}
		sour, assertion, note := splitExistentialNote(sub, conv)
		g := byNote[note]
		if g == nil {
			assertion.Subject = EntityRef{Person: personID}
			keepKnownConfidence(assertion, sub, conv)
			g = &group{assertion: assertion, record: &GEDCOMRecord{Tag: indiRecord.Tag, Line: indiRecord.Line}}
			byNote[note] = g
			groups = append(groups, g)
		}
		g.record.SubRecords = append(g.record.SubRecords, sour)
	}

	for _, g := range groups {
		refs := extractEvidence(g.record, conv)
		if !refs.hasEvidence() {
			continue
		}
		g.assertion.Sources, g.assertion.Citations = refs.SourceIDs, refs.CitationIDs
		conv.GLX.Assertions[conv.newID(EntityTypeAssertions, g.assertion)] = g.assertion
		conv.Stats.AssertionsCreated++
	}
}

// keepKnownConfidence moves a confidence level that the imported archive does not
// define, such as a custom level of the exporting archive, into the assertion's
// notes, because an undefined level makes the archive invalid. When the level was
// all that kept the assertion from counting as support, it becomes low.
func keepKnownConfidence(a *Assertion, sour *GEDCOMRecord, conv *ConversionContext) {
	if a.Confidence == "" || conv.GLX.ConfidenceLevels[a.Confidence] != nil {
		return
	}
	level := a.Confidence
	wasRival := assertionIsRivalClaim(a)
	a.Confidence = ""
	kept := "kept in the assertion's notes"
	if wasRival && !assertionIsRivalClaim(a) {
		a.Confidence = ConfidenceLevelLow
		kept += " and imported as " + ConfidenceLevelLow
	}
	a.Notes = append(a.Notes, standingConfidence+level)
	conv.addWarning(sour.Line, GedcomTagNote, fmt.Sprintf("Confidence level %q is not in the vocabulary; %s", level, kept))
}

// splitExistentialNote separates a SOUR from the NOTE that export wrote for its
// existential assertion. It returns the SOUR without that NOTE, the assertion it
// describes and its text, or the SOUR unchanged, an empty assertion and "" when
// there is none. Export writes the NOTE last, so the last match is the one.
func splitExistentialNote(sour *GEDCOMRecord, conv *ConversionContext) (*GEDCOMRecord, *Assertion, string) {
	for i, sub := range slices.Backward(sour.SubRecords) {
		if sub.Tag != GedcomTagNote {
			continue
		}
		text := extractNoteText(sub, conv)
		if assertion, ok := parseExistentialNote(text); ok {
			rest := *sour
			rest.SubRecords = slices.Delete(slices.Clone(sour.SubRecords), i, i+1)

			return &rest, assertion, text
		}
	}

	return sour, &Assertion{}, ""
}

// extractNameSubstructure extracts NAME substructure fields
func extractNameSubstructure(nameRecord *GEDCOMRecord) *NameSubstructure {
	ns := &NameSubstructure{}

	for _, sub := range nameRecord.SubRecords {
		switch sub.Tag {
		case GedcomTagType:
			ns.TYPE = strings.ToLower(sub.Value)
		case GedcomTagNpfx:
			ns.NPFX = sub.Value
		case GedcomTagGivn:
			ns.GIVN = sub.Value
		case GedcomTagNick:
			ns.NICK = sub.Value
		case GedcomTagSpfx:
			ns.SPFX = sub.Value
		case GedcomTagSurn:
			ns.SURN = sub.Value
		case GedcomTagNsfx:
			ns.NSFX = sub.Value
		}
	}

	return ns
}

// createNameAssertion creates an assertion for the name property, but only if there are citations.
// Assertions without citations are not meaningful - the name is already stored on the person entity.
func createNameAssertion(personID string, name *PersonName, nameRecord *GEDCOMRecord, conv *ConversionContext) {
	fullName := name.FormatFullName()
	if fullName == "" {
		return
	}

	// Extract evidence from SOUR tags
	refs := extractEvidence(nameRecord, conv)

	// Only create assertion if there is evidence to back it up
	if !refs.hasEvidence() {
		return
	}

	// Create single assertion for the name
	assertion := &Assertion{
		Subject:   EntityRef{Person: personID},
		Property:  PersonPropertyName,
		Value:     fullName,
		Sources:   refs.SourceIDs,
		Citations: refs.CitationIDs,
	}
	conv.GLX.Assertions[conv.newID(EntityTypeAssertions, assertion)] = assertion
	conv.Stats.AssertionsCreated++
}

// convertIndividualEvent converts individual event tags to GLX events
func convertIndividualEvent(personID string, person *Person, eventRecord *GEDCOMRecord, conv *ConversionContext) error {
	// Map GEDCOM event tag to GLX event type
	eventType := mapGEDCOMEventType(eventRecord.Tag, conv.GEDCOMIndex)
	if eventType == "" {
		return fmt.Errorf("%w: %s", ErrUnknownEventType, eventRecord.Tag)
	}

	// Create event
	event := &Event{
		Type:       eventType,
		Properties: make(map[string]any),
	}
	eventID := conv.newID(EntityTypeEvents, event)

	// Extract common event details (DATE, PLAC, NOTE, ADDR, SOUR)
	eventPlace := extractEventDetails(eventID, eventRecord, event, conv, true)
	eventDate := event.Date

	// Process individual-specific tags
	for _, sub := range eventRecord.SubRecords {
		switch sub.Tag {
		case GedcomTagAge:
			// Age at event
			if propertyKey, ok := conv.GEDCOMIndex.EventProperties[sub.Tag]; ok {
				event.Properties[propertyKey] = sub.Value
			}

		case GedcomTagCaus:
			// Cause
			if propertyKey, ok := conv.GEDCOMIndex.EventProperties[sub.Tag]; ok {
				event.Properties[propertyKey] = sub.Value
			}

		case GedcomTagType:
			// Event subtype
			if propertyKey, ok := conv.GEDCOMIndex.EventProperties[sub.Tag]; ok {
				event.Properties[propertyKey] = sub.Value
			}
		}
	}

	// EVEN + TYPE naming a vocabulary event type that has no tag of its own
	// restores that type (#1320)
	if eventRecord.Tag == GedcomTagEven {
		resolveGenericEventType(event, conv.GEDCOMIndex)
		eventType = event.Type
	}

	// Add principal participant
	event.Participants = []Participant{
		{
			Person: personID,
			Role:   ParticipantRolePrincipal,
		},
	}

	if age, ok := event.Properties["age_at_event"]; ok {
		event.Participants[0].Properties = map[string]any{"age_at_event": age}
		delete(event.Properties, "age_at_event")
	}

	// Add ASSO participants (witnesses, officiants, etc.). Fixes #527.
	appendASSOParticipants(event, eventRecord, conv)

	// Generate event title
	event.Title = GenerateEventTitle(eventType, []string{PersonDisplayName(person)})

	// Store event
	conv.GLX.Events[eventID] = event
	conv.Stats.EventsCreated++

	// Create event assertions for birth/death date and place
	if (eventType == EventTypeBirth || eventType == EventTypeDeath) && eventDate != "" {
		createEventAssertion(eventID, "date", eventDate, eventRecord, conv)
		if eventPlace != "" {
			createEventAssertion(eventID, "place", eventPlace, eventRecord, conv)
		}
	}

	return nil
}

// mapGEDCOMSex maps GEDCOM SEX values to GLX sex property values.
// "N" and an empty/whitespace-only tag value both map to SexNotRecorded
// per GEDCOM 5.5.5 — the source did not contain a sex field. "U" means
// the source was consulted but the sex could not be determined. Unrecognized
// values are preserved as lowercase so the data is not lost; validation will
// warn about unknown sex types (#520).
func mapGEDCOMSex(sex string) string {
	switch strings.ToUpper(strings.TrimSpace(sex)) {
	case "M":
		return SexMale
	case "F":
		return SexFemale
	case "U":
		return SexUnknown
	case "X":
		return SexOther
	case "N", "":
		return SexNotRecorded
	default:
		return strings.ToLower(strings.TrimSpace(sex))
	}
}

// convertPropertyWithDate stores a person property, using a temporal list item
// with a date field when the GEDCOM record has a DATE sub-record.
func convertPropertyWithDate(personID string, person *Person, propertyKey, value string, record *GEDCOMRecord, conv *ConversionContext) {
	var dateStr, placeStr string
	for _, sub := range record.SubRecords {
		switch sub.Tag {
		case GedcomTagDate:
			dateStr = string(parseGEDCOMDate(sub.Value))
		case GedcomTagPlac:
			placeStr = sub.Value
		}
	}

	itemMap := map[string]any{"value": value}
	if dateStr != "" {
		itemMap["date"] = dateStr
	}
	if placeStr != "" {
		itemMap["place"] = placeStr
	}
	appendTemporalProperty(person, propertyKey, itemMap)
	createPropertyAssertion(personID, propertyKey, value, record, conv)
}

// appendTemporalProperty appends an item to a person property, creating a temporal
// list when multiple values exist.
func appendTemporalProperty(person *Person, propertyKey string, item any) {
	if existing, exists := person.Properties[propertyKey]; exists {
		switch v := existing.(type) {
		case []any:
			person.Properties[propertyKey] = append(v, item)
		default:
			person.Properties[propertyKey] = []any{v, item}
		}
	} else {
		person.Properties[propertyKey] = item
	}
}

// handlePersonPropertyTag processes a GEDCOM tag that maps to a simple person property
// via the vocabulary index. Returns true if the tag was handled.
func handlePersonPropertyTag(personID string, person *Person, tag string, record *GEDCOMRecord, conv *ConversionContext) bool {
	propertyKey, ok := conv.GEDCOMIndex.PersonProperties[tag]
	if !ok {
		return false
	}

	value := record.Value
	var date DateString
	for _, sub := range record.SubRecords {
		switch sub.Tag {
		case GedcomTagPlac:
			// Some files store the value in PLAC instead of the tag itself.
			if value == "" {
				value = sub.Value
			}
		case GedcomTagDate:
			date = parseGEDCOMDate(sub.Value)
		}
	}
	if value == "" {
		return true
	}

	// Keep a single undated value as a string. In a list, each value
	// needs its own object so dates stay with the right occurrence.
	existing, exists := person.Properties[propertyKey]
	if !exists && date == "" {
		person.Properties[propertyKey] = value
	} else {
		if previous, ok := existing.(string); ok {
			person.Properties[propertyKey] = map[string]any{"value": previous}
		}
		item := map[string]any{"value": value}
		if date != "" {
			item["date"] = string(date)
		}
		appendTemporalProperty(person, propertyKey, item)
	}
	createPropertyAssertion(personID, propertyKey, value, record, conv)

	// Handle OBJE subrecords on person property tags (e.g., OCCU with linked media)
	for _, sub := range record.SubRecords {
		if sub.Tag == GedcomTagObje {
			handleOBJE(sub, person.Properties, conv)
		}
	}

	return true
}

// mapGEDCOMEventType maps GEDCOM event tags to GLX event types using the vocabulary index.
func mapGEDCOMEventType(tag string, gedcomIndex *GEDCOMIndex) string {
	if eventType, ok := gedcomIndex.EventTypes[tag]; ok {
		return eventType
	}

	return strings.ToLower(tag)
}

// buildPlaceHierarchyFromAddress builds a place hierarchy from ADDR subfields
// when no PLAC field is provided. Returns nil if insufficient data.
func buildPlaceHierarchyFromAddress(addrRecord *GEDCOMRecord) *PlaceHierarchy {
	var city, state, country string

	for _, sub := range addrRecord.SubRecords {
		switch sub.Tag {
		case GedcomTagAdr2:
			// Often contains city/locality name
			if city == "" && sub.Value != "" {
				city = sub.Value
			}
		case GedcomTagCity:
			// Explicit city field overrides ADR2
			if sub.Value != "" {
				city = sub.Value
			}
		case GedcomTagStae:
			state = sub.Value
		case GedcomTagCtry:
			country = sub.Value
		}
	}

	// Build hierarchy from specific to general
	var components []string
	if city != "" {
		components = append(components, city)
	}
	if state != "" {
		components = append(components, state)
	}
	if country != "" {
		components = append(components, country)
	}

	// Need at least one component to create a place
	if len(components) == 0 {
		return nil
	}

	return &PlaceHierarchy{
		Components: components,
	}
}

// appendNameProperty appends a name value to a person's name property.
// The name property is temporal, so multiple names (birth name, married name, etc.)
// are stored as a list. A single name is stored as a scalar map.
func appendNameProperty(person *Person, nameValue map[string]any) {
	existing, exists := person.Properties[PersonPropertyName]
	if !exists {
		person.Properties[PersonPropertyName] = nameValue

		return
	}
	// Convert existing scalar to list and append
	if existingList, ok := existing.([]any); ok {
		person.Properties[PersonPropertyName] = append(existingList, nameValue)
	} else {
		person.Properties[PersonPropertyName] = []any{existing, nameValue}
	}
}

// appendResidence appends a residence value to a person's residence property.
// The value may be a temporal map (with date) or a bare place ID string.
// If the property already exists, it is converted to/appended to a list.
// If the property does not exist, a bare value is stored directly (scalar for
// a single undated entry, single-element list for a dated entry).
func appendResidence(person *Person, value any) {
	existing, exists := person.Properties[PersonPropertyResidence]
	if !exists {
		// Temporal entries (maps with date) always start as a list
		if _, isMap := value.(map[string]any); isMap {
			person.Properties[PersonPropertyResidence] = []any{value}
		} else {
			person.Properties[PersonPropertyResidence] = value
		}

		return
	}
	if existingList, ok := existing.([]any); ok {
		person.Properties[PersonPropertyResidence] = append(existingList, value)
	} else {
		person.Properties[PersonPropertyResidence] = []any{existing, value}
	}
}

// convertResidence converts RESI to residence temporal property on person
func convertResidence(personID string, person *Person, resiRecord *GEDCOMRecord, conv *ConversionContext) {
	var placeID string
	var dateStr string

	for _, sub := range resiRecord.SubRecords {
		switch sub.Tag {
		case GedcomTagPlac:
			if warnIfNonGeographicPLAC(sub, conv) {
				continue
			}
			hierarchy := parseGEDCOMPlace(sub.Value)
			if hierarchy != nil {
				placeID = buildPlaceHierarchy(hierarchy, conv)
			}
		case GedcomTagDate:
			dateStr = string(parseGEDCOMDate(sub.Value))
		}
	}

	if placeID != "" {
		// RESI with PLAC → store as residence property (place reference)
		if dateStr != "" {
			appendResidence(person, map[string]any{
				"value": placeID,
				"date":  dateStr,
			})
		} else {
			appendResidence(person, placeID)
		}

		createPropertyAssertion(personID, PersonPropertyResidence, placeID, resiRecord, conv)
	} else {
		// RESI without PLAC → create a residence event to preserve
		// date/type/notes that would otherwise be lost. Fixes #488.
		event := &Event{
			Type:       EventTypeResidence,
			Properties: make(map[string]any),
		}
		eventID := conv.newID(EntityTypeEvents, event)

		// Extract common event details (DATE, NOTE, ADDR, SOUR, OBJE)
		extractEventDetails(eventID, resiRecord, event, conv, true)

		// Process RESI-specific tags (TYPE, AGE, CAUS)
		for _, sub := range resiRecord.SubRecords {
			switch sub.Tag {
			case GedcomTagType:
				if propertyKey, ok := conv.GEDCOMIndex.EventProperties[sub.Tag]; ok {
					event.Properties[propertyKey] = sub.Value
				}
			case GedcomTagAge:
				if propertyKey, ok := conv.GEDCOMIndex.EventProperties[sub.Tag]; ok {
					event.Properties[propertyKey] = sub.Value
				}
			case GedcomTagCaus:
				if propertyKey, ok := conv.GEDCOMIndex.EventProperties[sub.Tag]; ok {
					event.Properties[propertyKey] = sub.Value
				}
			}
		}

		// Preserve non-standard RESI line value (e.g., a descriptive string)
		// in notes. "Y" is a standard GEDCOM marker and is not preserved.
		if resiRecord.Value != "" && resiRecord.Value != "Y" {
			note := "GEDCOM RESI value: " + resiRecord.Value
			if !event.Notes.IsEmpty() {
				event.Notes = append(event.Notes, note)
			} else {
				event.Notes = NoteList{note}
			}
		}

		// Add participant
		event.Participants = []Participant{
			{Person: personID, Role: ParticipantRolePrincipal},
		}

		// Generate title for consistency with other imported events
		event.Title = GenerateEventTitle(EventTypeResidence, []string{PersonDisplayName(person)})

		conv.GLX.Events[eventID] = event
		conv.Stats.EventsCreated++
	}
}

// censusData holds extracted data from a GEDCOM CENS record.
// Shared across individual and family census conversion so that
// source/citation creation happens once per CENS record.
type censusData struct {
	dateStr  string
	placeID  string
	evidence evidenceRefs
	mediaIDs []string
}

// convertCensus converts a GEDCOM CENS record to GLX citations and temporal properties.
// Census records are treated as evidence sources, not events. Each CENS record produces:
//   - A synthetic census Source + Citation (when no SOUR sub-records exist)
//   - OR uses existing citations from SOUR sub-records
//   - A temporal residence property (when PLAC is present)
//   - An assertion for residence backed by citations (when PLAC and citations exist)
func convertCensus(personID string, person *Person, censRecord *GEDCOMRecord, conv *ConversionContext) {
	data := extractCensusData(censRecord, conv)
	applyCensusData(personID, person, &data, conv)
}

// extractCensusData extracts all data from a CENS record and creates source/citation entities.
// This is separated from applyCensusData so that family-level CENS can extract once and apply
// to both spouses without creating duplicate sources.
//
//nolint:gocognit,gocyclo // GEDCOM conversion has inherent branching complexity
func extractCensusData(censRecord *GEDCOMRecord, conv *ConversionContext) censusData {
	var dateStr string
	var placeID string
	var censusType string
	var noteText string
	var mediaIDs []string

	for _, sub := range censRecord.SubRecords {
		switch sub.Tag {
		case GedcomTagDate:
			dateStr = string(parseGEDCOMDate(sub.Value))
		case GedcomTagPlac:
			if warnIfNonGeographicPLAC(sub, conv) {
				continue
			}
			hierarchy := parseGEDCOMPlace(sub.Value)
			if hierarchy != nil {
				lat, lon := extractPlaceCoordinates(sub)
				hierarchy.Latitude = lat
				hierarchy.Longitude = lon
				pid := buildPlaceHierarchy(hierarchy, conv)
				if pid != "" {
					placeID = pid
				}
			}
		case GedcomTagAddr:
			// If no PLAC was provided, try to build place from ADDR subfields
			if placeID == "" && len(sub.SubRecords) > 0 {
				hierarchy := buildPlaceHierarchyFromAddress(sub)
				if hierarchy != nil {
					pid := buildPlaceHierarchy(hierarchy, conv)
					if pid != "" {
						placeID = pid
					}
				}
			}
		case GedcomTagType:
			censusType = sub.Value
		case GedcomTagNote:
			noteText = extractNoteText(sub, conv)
		case GedcomTagSour:
			// Prepared below after census context has been extracted
		case GedcomTagObje:
			mediaIDs = append(mediaIDs, resolveOBJE(sub, conv)...)
		default:
			if sub.Tag != "" {
				conv.addWarning(sub.Line, sub.Tag, "Unhandled CENS sub-tag")
			}
		}
	}

	// Prepare bare embedded sources as private drafts. Census notes and media
	// are part of their final identity and must be added before registration.
	var results []sourResult
	hasCitations := false
	for _, sub := range censRecord.SubRecords {
		if sub.Tag != GedcomTagSour {
			continue
		}
		result, err := prepareCitationFromSOUR(sub, conv)
		if err != nil {
			continue
		}
		results = append(results, result)
		hasCitations = hasCitations || result.CitationID != ""
	}

	// When SOUR sub-records exist but we also have a NOTE, attach the note
	// to existing citations so it's not silently lost (#30).
	// If only bare source references exist (no citations), attach to sources.
	seenExplicitSources := make(map[string]bool)
	for _, result := range results {
		if hasCitations && noteText != "" {
			if cit, ok := conv.GLX.Citations[result.CitationID]; ok {
				cit.Notes = append(cit.Notes, noteText)
			}
		}
		if source := result.bareSource(conv); source != nil {
			if result.SourceID != "" {
				if seenExplicitSources[result.SourceID] {
					continue
				}
				seenExplicitSources[result.SourceID] = true
			}
			if !hasCitations && noteText != "" {
				source.Notes = append(source.Notes, noteText)
			}
			source.Media = append(source.Media, mediaIDs...)
		}
	}
	refs := finalizeGEDCOMEvidence(results, conv)

	// If no SOUR sub-records, create a synthetic census source
	if !refs.hasEvidence() {
		// Build source title from TYPE or DATE
		title := censusType
		if title == "" && dateStr != "" {
			title = "Census of " + dateStr
		}
		if title == "" {
			title = "Census"
		}

		// Create synthetic source
		source := &Source{
			Title: title,
			Type:  SourceTypeCensus,
		}
		if dateStr != "" {
			source.Date = DateString(dateStr)
		}
		sourceID := conv.newID(EntityTypeSources, source)
		conv.GLX.Sources[sourceID] = source
		conv.Stats.SourcesCreated++

		// If there's a note, create a citation to hold it; otherwise just reference the source
		if noteText != "" {
			citation := &Citation{
				SourceID: sourceID,
				Notes:    NoteList{noteText},
			}
			citationID := conv.newID(EntityTypeCitations, citation)
			conv.GLX.Citations[citationID] = citation
			conv.Stats.CitationsCreated++

			refs.CitationIDs = []string{citationID}
		} else {
			source.Media = append(source.Media, mediaIDs...)
			refs.SourceIDs = []string{sourceID}
		}
	}

	return censusData{
		dateStr:  dateStr,
		placeID:  placeID,
		evidence: refs,
		mediaIDs: mediaIDs,
	}
}

// applyCensusData applies extracted census data to a person: sets temporal
// residence property and creates assertions backed by citations.
func applyCensusData(personID string, person *Person, data *censusData, conv *ConversionContext) {
	// Bare source media is attached during extraction, before deduplication.
	// Attach citation media here.
	if len(data.mediaIDs) > 0 {
		for _, citID := range data.evidence.CitationIDs {
			if cit, ok := conv.GLX.Citations[citID]; ok {
				cit.Media = append(cit.Media, data.mediaIDs...)
			}
		}
	}

	if data.placeID == "" {
		return
	}

	if data.dateStr != "" {
		appendResidence(person, map[string]any{
			"value": data.placeID,
			"date":  data.dateStr,
		})
	} else {
		appendResidence(person, data.placeID)
	}

	// Create assertion for residence backed by citations
	createPropertyAssertionWithEvidence(personID, PersonPropertyResidence, data.placeID, data.evidence, conv)
}

// convertFact converts generic FACT tag
func convertFact(personID string, person *Person, factRecord *GEDCOMRecord, conv *ConversionContext) error {
	// Extract TYPE to determine what kind of fact
	factType := ""
	for _, sub := range factRecord.SubRecords {
		if sub.Tag == GedcomTagType {
			factType = sub.Value

			break
		}
	}

	// If it's a recognized property type, create property assertion
	if factType != "" && factRecord.Value != "" {
		propKey := strings.ToLower(strings.ReplaceAll(factType, " ", "_"))
		createPropertyAssertion(personID, propKey, factRecord.Value, factRecord, conv)

		return nil
	}

	// Otherwise treat as generic event if it has date/place
	hasDateOrPlace := false
	for _, sub := range factRecord.SubRecords {
		if sub.Tag == GedcomTagDate || sub.Tag == GedcomTagPlac {
			hasDateOrPlace = true

			break
		}
	}

	if hasDateOrPlace {
		return convertIndividualEvent(personID, person, factRecord, conv)
	}

	return nil
}

// convertNegativeAssertion converts GEDCOM 7.0 NO tag (negative assertion).
// Creates a placeholder event and a disproven assertion targeting it.
// Only creates if there is evidence (SOUR sub-records) to back it up.
func convertNegativeAssertion(personID string, noRecord *GEDCOMRecord, conv *ConversionContext) {
	eventType := mapGEDCOMEventType(noRecord.Value, conv.GEDCOMIndex)
	if eventType == "" {
		return // malformed NO tag (e.g., "1 NO" with no event type)
	}

	refs := extractEvidence(noRecord, conv)

	// Only create assertion if there is evidence to back it up
	if !refs.hasEvidence() {
		return
	}

	// Extract optional DATE from sub-records
	var date DateString
	for _, sub := range noRecord.SubRecords {
		if sub.Tag == GedcomTagDate {
			date = parseGEDCOMDate(sub.Value)

			break
		}
	}

	// Create a placeholder event for the negated event type
	event := &Event{
		Type: eventType,
		Date: date,
		Participants: []Participant{
			{Person: personID, Role: ParticipantRolePrincipal},
		},
	}
	eventID := conv.newID(EntityTypeEvents, event)
	conv.GLX.Events[eventID] = event
	conv.Stats.EventsCreated++

	// Create a disproven assertion targeting the event
	assertion := &Assertion{
		Subject:   EntityRef{Event: eventID},
		Status:    "disproven",
		Notes:     NoteList{"Negative assertion: NO " + noRecord.Value + " from GEDCOM import"},
		Sources:   refs.SourceIDs,
		Citations: refs.CitationIDs,
	}
	conv.GLX.Assertions[conv.newID(EntityTypeAssertions, assertion)] = assertion
	conv.Stats.AssertionsCreated++
}

// convertASSOToParticipant converts a GEDCOM ASSO subrecord to a GLX Participant.
// Returns nil if the ASSO references @VOID@ or an unresolvable person.
func convertASSOToParticipant(assoRecord *GEDCOMRecord, conv *ConversionContext) *Participant {
	// Resolve person reference
	personRef := assoRecord.Value
	if personRef == "" || personRef == "@VOID@" {
		return nil // Unknown person — skip
	}

	personID, ok := conv.PersonIDMap[personRef]
	if !ok {
		conv.addWarning(0, GedcomTagAsso,
			fmt.Sprintf("ASSO references unknown person %s — skipping participant", personRef))

		return nil
	}

	// Extract ROLE or RELA
	// GEDCOM 7.0 uses ROLE; GEDCOM 5.5.1 uses RELA for the relationship
	// to the principal. Both are mapped through gedcomRoleToGLX when possible.
	role := ParticipantRoleWitness // default for ASSO without ROLE/RELA (most common case)
	var notes []string
	for _, sub := range assoRecord.SubRecords {
		switch sub.Tag {
		case GedcomTagRole:
			var roleNotes []string
			role, roleNotes = convertASSORole(sub, role, conv)
			notes = append(notes, roleNotes...)
		case GedcomTagRela:
			// GEDCOM 5.5.1 RELA tag — map an enumeration value or a vocabulary
			// role label (as glx export writes it), otherwise preserve in notes
			glxRole, mapped := gedcomRoleToGLX[strings.ToUpper(sub.Value)]
			if !mapped {
				glxRole, mapped = lookupLabelIndex(conv.GEDCOMIndex.ParticipantRoles, sub.Value)
			}
			if mapped {
				role = glxRole
			} else if sub.Value != "" {
				notes = append(notes, "GEDCOM RELA: "+sub.Value)
			}
		case GedcomTagNote:
			noteText := extractNoteText(sub, conv)
			if noteText != "" {
				notes = append(notes, noteText)
			}
		}
	}

	participant := &Participant{
		Person: personID,
		Role:   role,
	}
	if len(notes) > 0 {
		participant.Notes = NoteList(notes)
	}

	return participant
}

// convertASSORole maps a GEDCOM 7.0 ASSO ROLE to a GLX participant role,
// returning fallback when the ROLE is empty, plus the notes that preserve what
// the role could not carry.
func convertASSORole(roleRecord *GEDCOMRecord, fallback string, conv *ConversionContext) (string, []string) {
	var phrases []string
	for _, roleSub := range roleRecord.SubRecords {
		if roleSub.Tag == GedcomTagPhrase && roleSub.Value != "" {
			phrases = append(phrases, roleSub.Value)
		}
	}

	role := fallback
	var notes []string
	glxRole, mapped := gedcomRoleToGLX[strings.ToUpper(roleRecord.Value)]
	if strings.EqualFold(roleRecord.Value, GedcomRoleOther) && len(phrases) == 1 {
		// Only OTHER delegates its meaning to PHRASE. Other valid enums
		// (NGHBR, FRIEND, MULTIPLE) must retain their declared role even when
		// the phrase happens to name a vocabulary role.
		if glxRole, mapped = lookupLabelIndex(conv.GEDCOMIndex.ParticipantRoles, phrases[0]); mapped {
			phrases = nil
		}
	}
	if mapped {
		role = glxRole
	} else if roleRecord.Value != "" {
		// Unknown role — don't set as Role (would fail vocab validation).
		// Use witness as default and preserve original in notes.
		role = ParticipantRoleWitness
		notes = append(notes, "GEDCOM ROLE: "+roleRecord.Value)
	}
	// PHRASE sub-sub-records not consumed as the role
	for _, phrase := range phrases {
		notes = append(notes, "Role: "+phrase)
	}

	return role, notes
}

// appendASSOParticipants scans an event record's sub-records for ASSO tags
// and appends the resulting participants to the event. Used by both individual
// and family event converters.
func appendASSOParticipants(event *Event, eventRecord *GEDCOMRecord, conv *ConversionContext) {
	for _, sub := range eventRecord.SubRecords {
		if sub.Tag == GedcomTagAsso {
			p := convertASSOToParticipant(sub, conv)
			if p != nil {
				event.Participants = append(event.Participants, *p)
			}
		}
	}
}

// resolveGenericEventType restores the event type of a generic EVEN whose
// TYPE names a vocabulary event type with no GEDCOM tag of its own, the shape
// glx export writes for such events (#1320). The TYPE is either the type's
// label (or key), or "<label>: <subtype>", in which case the remainder is kept
// as the event subtype. Any other TYPE stays the event subtype of a generic
// event.
func resolveGenericEventType(event *Event, gedcomIndex *GEDCOMIndex) {
	subtypeKey, ok := gedcomIndex.EventProperties[GedcomTagType]
	if !ok {
		return
	}
	value, _ := event.Properties[subtypeKey].(string)
	if value == "" {
		return
	}

	if key, ok := lookupLabelIndex(gedcomIndex.GenericEventTypes, value); ok {
		event.Type = key
		delete(event.Properties, subtypeKey)

		return
	}

	label, subtype, found := strings.Cut(value, genericEventSubtypeSeparator)
	if !found {
		return
	}
	if key, ok := lookupLabelIndex(gedcomIndex.GenericEventTypes, label); ok {
		event.Type = key
		if subtype = strings.TrimSpace(subtype); subtype != "" {
			event.Properties[subtypeKey] = subtype
		} else {
			delete(event.Properties, subtypeKey)
		}
	}
}

// buildLabelIndexes indexes, by lowercased key and label, the event types
// with no GEDCOM tag of their own and the participant roles.
func buildLabelIndexes(glx *GLXFile) (genericEventTypes, participantRoles map[string]string) {
	genericEventTypes = make(map[string]string)
	for key, eventType := range glx.EventTypes {
		if eventType != nil && eventType.GEDCOM == "" {
			addLabelIndexEntry(genericEventTypes, key, eventType.Label)
		}
	}

	participantRoles = make(map[string]string)
	for key, role := range glx.ParticipantRoles {
		if role != nil {
			addLabelIndexEntry(participantRoles, key, role.Label)
		}
	}

	return genericEventTypes, participantRoles
}

// addLabelIndexEntry indexes a vocabulary key under its lowercased key and
// label, for case-insensitive lookup by either.
func addLabelIndexEntry(index map[string]string, key, label string) {
	index[strings.ToLower(key)] = key
	if label != "" {
		index[strings.ToLower(strings.TrimSpace(label))] = key
	}
}

// lookupLabelIndex finds a vocabulary key by its key or label, ignoring case.
func lookupLabelIndex(index map[string]string, value string) (string, bool) {
	key, ok := index[strings.ToLower(strings.TrimSpace(value))]

	return key, ok
}

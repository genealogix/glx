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
	"sort"
	"strings"
)

// Properties that are handled specially and should not be exported as generic tags.
//
// PersonPropertySex is emitted as a GEDCOM SEX tag (see mapSexToGEDCOM below).
// PersonPropertyGender (self-identified identity) has NO GEDCOM tag — GEDCOM
// 7.0 explicitly defers gender identity to a FACT record rather than SEX.
// Identity values are therefore intentionally dropped on export; a person with
// both `sex: male` and `gender: nonbinary` will only round-trip the `sex`
// value through GEDCOM.
var skipPersonProperties = map[string]bool{
	PersonPropertyName:         true,
	PersonPropertySex:          true,
	PersonPropertyGender:       true,
	DeprecatedPropertyBornOn:   true,
	DeprecatedPropertyBornAt:   true,
	DeprecatedPropertyDiedOn:   true,
	DeprecatedPropertyDiedAt:   true,
	DeprecatedPropertyBuriedOn: true,
	DeprecatedPropertyBuriedAt: true,
	PersonPropertyResidence:    true,
	PropertyNotes:              true,
	PropertyMedia:              true,
	PropertySources:            true,
	PropertyCitations:          true,
}

// buildPersonEventsIndex scans all events and builds a map from person ID
// to the event IDs that person's INDI record carries: those where the person
// is the event's subject (role principal, subject, or unset — see
// isSubjectRole), or, for an event with no subject, holds a household role
// (see eventHostIDs). The event's other participants are written as ASSO.
// This avoids scanning all events for each person during export.
func buildPersonEventsIndex(expCtx *ExportContext) {
	expCtx.PersonEvents = make(map[string][]string)

	// Sort event IDs for deterministic output
	eventIDs := sortedKeys(expCtx.GLX.Events)
	for _, eventID := range eventIDs {
		event := expCtx.GLX.Events[eventID]
		if event == nil {
			continue
		}
		for _, personID := range eventHostIDs(event) {
			expCtx.PersonEvents[personID] = append(expCtx.PersonEvents[personID], eventID)
		}
	}
}

// buildPersonPropertyAssertionsIndex builds a lookup from (personID, property) to
// assertions. This is used to export SOUR on NAME, OCCU, RESI, and other records
// that have assertion-based evidence. Existential assertions, which attest the
// person rather than a property, are kept under the empty property.
func buildPersonPropertyAssertionsIndex(expCtx *ExportContext) {
	expCtx.PersonPropertyAssertions = make(map[string]map[string][]*Assertion)

	for _, assertionID := range sortedKeys(expCtx.GLX.Assertions) {
		assertion := expCtx.GLX.Assertions[assertionID]
		personID := assertion.Subject.Person
		if personID == "" || (assertion.Property == "" && assertion.Participant != nil) {
			continue
		}
		if len(assertion.Sources) == 0 && len(assertion.Citations) == 0 {
			continue
		}

		if _, ok := expCtx.PersonPropertyAssertions[personID]; !ok {
			expCtx.PersonPropertyAssertions[personID] = make(map[string][]*Assertion)
		}
		expCtx.PersonPropertyAssertions[personID][assertion.Property] = append(
			expCtx.PersonPropertyAssertions[personID][assertion.Property], assertion,
		)
	}
}

// buildEventPropertyAssertionsIndex builds a lookup from (eventID, property) to
// assertions. This is used to export SOUR on BIRT, DEAT, MARR, and other event
// records whose date, place or other detail is evidenced by an assertion with
// `subject.event` rather than `subject.person`.
//
// Assertion IDs are visited in sorted order so the SOUR subrecords an event
// receives are ordered deterministically.
func buildEventPropertyAssertionsIndex(expCtx *ExportContext) {
	expCtx.EventPropertyAssertions = make(map[string]map[string][]*Assertion)

	for _, assertionID := range sortedKeys(expCtx.GLX.Assertions) {
		assertion := expCtx.GLX.Assertions[assertionID]
		if assertion == nil {
			continue
		}

		eventID := assertion.Subject.Event
		if eventID == "" || assertion.Property == "" {
			continue
		}
		if len(assertion.Sources) == 0 && len(assertion.Citations) == 0 {
			continue
		}

		if _, ok := expCtx.EventPropertyAssertions[eventID]; !ok {
			expCtx.EventPropertyAssertions[eventID] = make(map[string][]*Assertion)
		}
		expCtx.EventPropertyAssertions[eventID][assertion.Property] = append(
			expCtx.EventPropertyAssertions[eventID][assertion.Property], assertion,
		)
	}
}

// exportAssertionSourceRefs adds SOUR subrecords from assertion sources and citations.
func exportAssertionSourceRefs(assertions []*Assertion, expCtx *ExportContext, record *GEDCOMRecord) {
	record.SubRecords = append(record.SubRecords, assertionSourceRefs(assertions, expCtx)...)
}

// assertionSourceRefs builds the SOUR subrecords carried by a set of assertions,
// from their direct sources first and then their citations. A source whose
// assertion is disproven or hypothetical carries a NOTE saying so, because a
// bare SOUR reads as support for the exported value. So does a source whose
// existential assertion has a date or notes, which a bare SOUR would lose.
func assertionSourceRefs(assertions []*Assertion, expCtx *ExportContext) []*GEDCOMRecord {
	var records []*GEDCOMRecord

	for _, assertion := range assertions {
		first := len(records)
		// Direct sources
		for _, sourceID := range assertion.Sources {
			if sourceXRef := expCtx.SourceXRefMap[sourceID]; sourceXRef != "" {
				records = append(records, &GEDCOMRecord{
					Tag:   GedcomTagSour,
					Value: sourceXRef,
				})
			}
		}

		// Citations
		for _, citationID := range assertion.Citations {
			citation := expCtx.GLX.Citations[citationID]
			if citation == nil {
				continue
			}

			if sourceXRef := expCtx.SourceXRefMap[citation.SourceID]; sourceXRef != "" {
				records = append(records, exportCitationAsSOUR(citationID, citation, sourceXRef, expCtx))
			}
		}

		if note := assertionNote(assertion, expCtx); note != nil {
			for _, record := range records[first:] {
				record.SubRecords = append(record.SubRecords, note)
			}
		}
	}

	return records
}

// exportPerson converts a GLX Person to a GEDCOM INDI record.
func exportPerson(personID string, person *Person, expCtx *ExportContext) *GEDCOMRecord {
	xref := expCtx.PersonXRefMap[personID]

	record := &GEDCOMRecord{
		XRef:       xref,
		Tag:        GedcomTagIndi,
		SubRecords: []*GEDCOMRecord{},
	}

	// NAME records
	if nameVal, ok := person.Properties[PersonPropertyName]; ok {
		nameRecords := exportNameRecords(personID, nameVal, expCtx)
		record.SubRecords = append(record.SubRecords, nameRecords...)
	}

	// SEX — prefer the recorded `sex` property; fall back to the legacy
	// `gender` property ONLY when it carries a value valid in sex_types.
	// Identity-only values (e.g. `nonbinary`) are never exported as SEX
	// because clamping them to `U` would silently discard identity semantics.
	// Both properties are declared `temporal: true`, so getScalarProperty is
	// used instead of getStringProperty — temporal map/list shapes would
	// otherwise be rejected and SEX silently omitted.
	if sex, ok := getScalarProperty(person.Properties, PersonPropertySex); ok {
		record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
			Tag:   GedcomTagSex,
			Value: mapSexToGEDCOM(sex, expCtx),
		})
	} else if gender, ok := getScalarProperty(person.Properties, PersonPropertyGender); ok && isLegacySexValue(gender) {
		record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
			Tag:   GedcomTagSex,
			Value: mapSexToGEDCOM(gender, expCtx),
		})
	}

	// Person events (BIRT, DEAT, BAPM, etc.)
	if eventIDs, ok := expCtx.PersonEvents[personID]; ok {
		for _, eventID := range eventIDs {
			event := expCtx.GLX.Events[eventID]
			if event == nil {
				continue
			}
			eventRecord := exportPersonEvent(eventID, event, expCtx, personID)
			if eventRecord != nil {
				record.SubRecords = append(record.SubRecords, eventRecord)
				hosts := eventHostIDs(event)
				subjects := hosts
				if !slices.Contains(subjects, personID) {
					subjects = []string{personID}
				}
				queueGEDCOM551EventAssociations(eventID, event, eventRecord.Tag, subjects, []string{personID}, func(p Participant) bool {
					return slices.Contains(hosts, p.Person)
				}, expCtx)
				expCtx.Stats.EventsProcessed++
			}
		}
	}

	// RESI (residence) records from temporal property
	record.SubRecords = append(record.SubRecords, exportResidenceRecords(personID, person, expCtx)...)

	// Person properties with GEDCOM tag mappings (OCCU, RELI, EDUC, etc.)
	record.SubRecords = append(record.SubRecords, exportMappedPersonProperties(personID, person, expCtx)...)

	// A GEDCOM reader would otherwise take a placeholder for a documented person.
	if IsUnresolvedPlaceholder(person) {
		record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
			Tag:   GedcomTagNote,
			Value: "GLX status: " + PersonStatus(person) + " (research placeholder, not an identified person)",
		})
	}

	// NOTE - emit one NOTE subrecord per note
	for _, note := range person.Notes {
		record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
			Tag:   GedcomTagNote,
			Value: note,
		})
	}
	if person.Notes.IsEmpty() {
		if propNotes, ok := person.Properties[PropertyNotes].(string); ok && propNotes != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagNote,
				Value: propNotes,
			})
		}
	}

	// OBJE references from media property
	exportPersonMediaRefs(personID, person, expCtx, record)

	// SOUR references from sources and citations properties
	exportPersonSourceRefs(personID, person, expCtx, record)

	// FAMS back-references (families where this person is a spouse)
	if famsXRefs, ok := expCtx.PersonSpouseFamilies[personID]; ok {
		for _, famsXRef := range famsXRefs {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagFams,
				Value: famsXRef,
			})
		}
	}

	// FAMC back-references (families where this person is a child)
	if famcRefs, ok := expCtx.PersonChildFamilies[personID]; ok {
		for _, famcRef := range famcRefs {
			famcRecord := &GEDCOMRecord{
				Tag:   GedcomTagFamc,
				Value: famcRef.FamilyXRef,
			}
			if famcRef.Pedigree != "" {
				famcRecord.SubRecords = []*GEDCOMRecord{
					{Tag: GedcomTagPedi, Value: famcRef.Pedigree},
				}
			}
			famcRecord.SubRecords = append(famcRecord.SubRecords, famcRef.Standing...)
			record.SubRecords = append(record.SubRecords, famcRecord)
		}
	}

	// Preserved extension tags from import round-trip
	record.SubRecords = append(record.SubRecords, exportExtensionTags(person.Properties)...)

	return record
}

// exportNameRecords handles the name property which can be a single map or a list.
// Returns one or more NAME GEDCOMRecords.
func exportNameRecords(personID string, nameVal any, expCtx *ExportContext) []*GEDCOMRecord {
	// Look up all name assertions for this person
	var nameAssertions []*Assertion
	if personAssertions, ok := expCtx.PersonPropertyAssertions[personID]; ok {
		nameAssertions = personAssertions[PersonPropertyName]
	}

	switch v := nameVal.(type) {
	case map[string]any:
		rec := exportNameRecord(v, nameAssertions, expCtx)
		if rec != nil {
			return []*GEDCOMRecord{rec}
		}
	case []any:
		var records []*GEDCOMRecord
		for _, item := range v {
			if nameMap, ok := item.(map[string]any); ok {
				rec := exportNameRecord(nameMap, nameAssertions, expCtx)
				if rec != nil {
					records = append(records, rec)
				}
			}
		}

		return records
	}

	return nil
}

// exportNameRecord converts a single name property value (map with "value" and "fields")
// to a GEDCOM NAME record with substructure.
func exportNameRecord(nameMap map[string]any, nameAssertions []*Assertion, expCtx *ExportContext) *GEDCOMRecord {
	value, _ := nameMap["value"].(string)
	if value == "" {
		return nil
	}

	// Extract fields if present
	var fields map[string]any
	if fieldsVal, ok := nameMap["fields"]; ok {
		fields, _ = fieldsVal.(map[string]any)
	}

	// Build the GEDCOM NAME value: "Given /Surname/ Suffix"
	nameValue := formatGEDCOMNameValue(value, fields)

	record := &GEDCOMRecord{
		Tag:        GedcomTagName,
		Value:      nameValue,
		SubRecords: []*GEDCOMRecord{},
	}

	// Add substructure tags from fields
	if fields != nil {
		// TYPE (birth, married, aka, etc.)
		if nameType, ok := fields[NameFieldType].(string); ok && nameType != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagType,
				Value: nameType,
			})
		}

		// NPFX (name prefix)
		if prefix, ok := fields[NameFieldPrefix].(string); ok && prefix != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagNpfx,
				Value: prefix,
			})
		}

		// GIVN (given name)
		if given, ok := fields[NameFieldGiven].(string); ok && given != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagGivn,
				Value: given,
			})
		}

		// NICK (nickname)
		if nick, ok := fields[NameFieldNickname].(string); ok && nick != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagNick,
				Value: nick,
			})
		}

		// SPFX (surname prefix)
		if spfx, ok := fields[NameFieldSurnamePrefix].(string); ok && spfx != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagSpfx,
				Value: spfx,
			})
		}

		// SURN (surname)
		if surn, ok := fields[NameFieldSurname].(string); ok && surn != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagSurn,
				Value: surn,
			})
		}

		// NSFX (name suffix)
		if nsfx, ok := fields[NameFieldSuffix].(string); ok && nsfx != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagNsfx,
				Value: nsfx,
			})
		}
	}

	// SOUR from assertions matching this name value
	for _, assertion := range nameAssertions {
		if assertion.Value == value {
			exportAssertionSourceRefs([]*Assertion{assertion}, expCtx, record)
		}
	}

	return record
}

// formatGEDCOMNameValue constructs a GEDCOM-formatted name string.
// If fields with given/surname are available, format as "Given /Surname/ Suffix".
// Otherwise, parse the value string to extract surname for slash notation.
func formatGEDCOMNameValue(value string, fields map[string]any) string {
	if fields != nil {
		given, _ := fields[NameFieldGiven].(string)
		surname, _ := fields[NameFieldSurname].(string)
		surnamePrefix, _ := fields[NameFieldSurnamePrefix].(string)
		suffix, _ := fields[NameFieldSuffix].(string)

		// Build "Given /SurnamePrefix Surname/ Suffix"
		var parts []string

		if given != "" {
			parts = append(parts, given)
		}

		// Construct the surname part with slashes
		fullSurname := strings.TrimSpace(surnamePrefix + " " + surname)
		fullSurname = strings.TrimSpace(fullSurname)
		if fullSurname != "" {
			parts = append(parts, "/"+fullSurname+"/")
		} else {
			// Even with no surname, GEDCOM expects //
			parts = append(parts, "//")
		}

		if suffix != "" {
			parts = append(parts, suffix)
		}

		result := strings.Join(parts, " ")

		return strings.TrimSpace(result)
	}

	// No fields available — try to parse the value string
	// Look for a surname that could be the last word
	return parseValueToGEDCOMName(value)
}

// parseValueToGEDCOMName attempts to convert a simple "Given Surname" string
// to GEDCOM "Given /Surname/" format by treating the last word as surname.
func parseValueToGEDCOMName(value string) string {
	// If already contains slashes, return as-is
	if strings.Contains(value, "/") {
		return value
	}

	words := strings.Fields(value)
	if len(words) == 0 {
		return value
	}

	if len(words) == 1 {
		// Single name — could be given or surname, use as given with empty surname
		return words[0] + " //"
	}

	// Treat last word as surname, rest as given
	given := strings.Join(words[:len(words)-1], " ")
	surname := words[len(words)-1]

	return given + " /" + surname + "/"
}

// mapSexToGEDCOM converts a GLX sex (or gender, as fallback) value to a GEDCOM SEX value.
// Uses the sex_types vocabulary for lookup; falls back to gender_types, then
// to hardcoded mappings for standard values when no vocabulary entry exists.
//
// `not_recorded` maps to "N" for GEDCOM 5.5.x, which is the spec's Not
// Recorded value. GEDCOM 7.0 restricts SEX to M/F/X/U, so any mapping that
// would emit "N" (either from a custom vocabulary entry or the built-in
// `not_recorded` fallback) collapses to "U" on 7.0 exports to keep the
// output valid.
func mapSexToGEDCOM(value string, expCtx *ExportContext) string {
	if expCtx != nil && expCtx.GLX != nil {
		if expCtx.GLX.SexTypes != nil {
			if sexType, ok := expCtx.GLX.SexTypes[value]; ok && sexType != nil && sexType.GEDCOM != "" {
				return normalizeGEDCOMSex(sexType.GEDCOM, expCtx)
			}
		}
		if expCtx.GLX.GenderTypes != nil {
			if genderType, ok := expCtx.GLX.GenderTypes[value]; ok && genderType != nil && genderType.GEDCOM != "" {
				return normalizeGEDCOMSex(genderType.GEDCOM, expCtx)
			}
		}
	}

	var out string
	switch value {
	case SexMale:
		out = "M"
	case SexFemale:
		out = "F"
	case SexOther:
		out = "X"
	case SexNotRecorded:
		out = "N"
	default:
		out = "U"
	}

	return normalizeGEDCOMSex(out, expCtx)
}

// normalizeGEDCOMSex enforces the per-version SEX enumeration. GEDCOM 7.0
// restricts SEX to M/F/X/U; any other value — including "N" from GEDCOM
// 5.5.x or a custom vocabulary entry — collapses to "U" on a 7.0 export.
// Earlier versions (and the nil/default case) preserve the value as-is.
// The value is trimmed and uppercased before the enum check so that
// vocabulary mappings like "m" or " M " don't get surprisingly collapsed
// to "U" on 7.0 export.
func normalizeGEDCOMSex(value string, expCtx *ExportContext) string {
	if expCtx == nil || expCtx.Version != GEDCOM70 {
		return value
	}
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "M", "F", "X", "U":
		return strings.ToUpper(strings.TrimSpace(value))
	default:
		return "U"
	}
}

// exportPersonEvent converts a GLX Event to a GEDCOM event subrecord of INDI.
// Returns nil if the event type has no GEDCOM mapping.
func exportPersonEvent(eventID string, event *Event, expCtx *ExportContext, personIDs ...string) *GEDCOMRecord {
	gedcomTag, ok := expCtx.ExportIndex.EventTypes[event.Type]
	if !ok || gedcomTag == "" {
		return nil
	}

	record := &GEDCOMRecord{
		Tag:        gedcomTag,
		SubRecords: []*GEDCOMRecord{},
	}

	// TYPE naming an event type that has no GEDCOM tag of its own, which
	// exports as a generic EVEN (#1320)
	genericType := genericEventTypeRecord(event, expCtx)
	if genericType != nil {
		record.SubRecords = append(record.SubRecords, genericType)
	}

	// DATE
	if event.Date != "" {
		gedcomDate := formatGEDCOMDate(event.Date, expCtx.Version)
		if gedcomDate != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagDate,
				Value: gedcomDate,
			})
		}
	}

	// PLAC (from PlaceStrings cache)
	placRecords := exportPlaceSubrecords(event.PlaceID, event.Date, expCtx)
	if placRecords != nil {
		record.SubRecords = append(record.SubRecords, placRecords...)
	}

	// AGE belongs to this INDI's own participation, never a witness's.
	age := ""
	if len(personIDs) > 0 {
		for _, participant := range event.Participants {
			if participant.Person == personIDs[0] {
				age, _ = getStringProperty(participant.Properties, "age_at_event")

				break
			}
		}
	}
	if age != "" {
		record.SubRecords = append(record.SubRecords, &GEDCOMRecord{Tag: GedcomTagAge, Value: age})
	}

	// Event properties (AGE, CAUS, TYPE). A generic EVEN's TYPE above already
	// carries the event subtype.
	for _, propRec := range exportEventPropertySubrecords(event, expCtx) {
		if genericType != nil && propRec.Tag == GedcomTagType || age != "" && propRec.Tag == GedcomTagAge {
			continue
		}
		record.SubRecords = append(record.SubRecords, propRec)
	}

	// ASSO for the participants the record is not written under: witnesses,
	// godparents, informants and other roles (#1321)
	hosts := eventHostIDs(event)
	record.SubRecords = append(record.SubRecords, exportEventAssociations(event, func(p Participant) bool {
		return slices.Contains(hosts, p.Person)
	}, expCtx)...)

	// NOTE - emit one NOTE subrecord per note
	for _, note := range event.Notes {
		record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
			Tag:   GedcomTagNote,
			Value: note,
		})
	}
	if event.Notes.IsEmpty() {
		if propNotes, ok := event.Properties[PropertyNotes].(string); ok && propNotes != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagNote,
				Value: propNotes,
			})
		}
	}

	// SOUR references from event sources, citations and event-subject assertions
	exportEventEvidenceRefs(eventID, event, expCtx, record)

	return record
}

// exportEventPropertySubrecords exports event properties that have GEDCOM tag mappings.
func exportEventPropertySubrecords(event *Event, expCtx *ExportContext) []*GEDCOMRecord {
	if len(event.Properties) == 0 {
		return nil
	}

	var records []*GEDCOMRecord

	// Sort property keys for deterministic output
	keys := make([]string, 0, len(event.Properties))
	for k := range event.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, key := range keys {
		gedcomTag, ok := expCtx.ExportIndex.EventProperties[key]
		if !ok || gedcomTag == "" {
			continue
		}

		val := event.Properties[key]
		if s, ok := val.(string); ok && s != "" {
			records = append(records, &GEDCOMRecord{
				Tag:   gedcomTag,
				Value: s,
			})
		}
	}

	return records
}

// exportResidenceRecords exports RESI records from the person's residence temporal property.
func exportResidenceRecords(personID string, person *Person, expCtx *ExportContext) []*GEDCOMRecord {
	resiVal, ok := person.Properties[PersonPropertyResidence]
	if !ok {
		return nil
	}

	var resiList []any
	switch v := resiVal.(type) {
	case []any:
		resiList = v
	case string:
		resiList = []any{v}
	case map[string]any:
		resiList = []any{v}
	default:
		return nil
	}

	// Look up assertions for residence citations
	var assertions []*Assertion
	if personAssertions, ok := expCtx.PersonPropertyAssertions[personID]; ok {
		assertions = personAssertions[PersonPropertyResidence]
	}

	// Build a map from placeID -> assertions for matching
	assertionsByPlace := make(map[string][]*Assertion)
	for _, a := range assertions {
		assertionsByPlace[a.Value] = append(assertionsByPlace[a.Value], a)
	}

	var records []*GEDCOMRecord

	for _, entry := range resiList {
		record := &GEDCOMRecord{
			Tag:        GedcomTagResi,
			SubRecords: []*GEDCOMRecord{},
		}

		var placeID, dateStr string

		switch v := entry.(type) {
		case string:
			placeID = v
		case map[string]any:
			if val, ok := v["value"].(string); ok {
				placeID = val
			}
			if d, ok := v["date"].(string); ok {
				dateStr = d
			}
		default:
			continue
		}

		if dateStr != "" {
			gedcomDate := formatGEDCOMDate(DateString(dateStr), expCtx.Version)
			if gedcomDate != "" {
				record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
					Tag:   GedcomTagDate,
					Value: gedcomDate,
				})
			}
		}

		if placeID != "" {
			placRecords := exportPlaceSubrecords(placeID, DateString(dateStr), expCtx)
			if placRecords != nil {
				record.SubRecords = append(record.SubRecords, placRecords...)
			} else {
				// Not a known place ID — emit as RESI value text
				record.Value = placeID
			}

			// Add SOUR from assertions matching this place
			if placeAssertions, ok := assertionsByPlace[placeID]; ok {
				exportAssertionSourceRefs(placeAssertions, expCtx, record)
			}
		}

		records = append(records, record)
	}

	return records
}

// exportMappedPersonProperties exports person properties that have GEDCOM tag mappings
// (e.g., occupation -> OCCU, religion -> RELI), skipping properties handled elsewhere.
func exportMappedPersonProperties(personID string, person *Person, expCtx *ExportContext) []*GEDCOMRecord {
	if len(person.Properties) == 0 {
		return nil
	}

	var records []*GEDCOMRecord

	// Sort property keys for deterministic output
	keys := make([]string, 0, len(person.Properties))
	for k := range person.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, key := range keys {
		// Skip properties handled elsewhere
		if skipPersonProperties[key] {
			continue
		}

		gedcomTag, ok := expCtx.ExportIndex.PersonProperties[key]
		if !ok || gedcomTag == "" {
			continue
		}

		val := person.Properties[key]
		if gedcomTag == GedcomTagExid {
			records = append(records, exportExternalIDs(val, expCtx.Version)...)

			continue
		}

		// Collect property items — single string, or list of strings/{value:, date:} maps
		type propItem struct {
			value string
			date  string
			place string
		}
		var items []propItem
		switch v := val.(type) {
		case string:
			if v != "" {
				items = []propItem{{value: v}}
			}
		case map[string]any:
			if s, ok := v["value"].(string); ok && s != "" {
				pi := propItem{value: s}
				if d, ok := v["date"].(string); ok {
					pi.date = d
				}
				if p, ok := v["place"].(string); ok {
					pi.place = p
				}
				items = []propItem{pi}
			}
		case []any:
			for _, item := range v {
				switch it := item.(type) {
				case string:
					if it != "" {
						items = append(items, propItem{value: it})
					}
				case map[string]any:
					if s, ok := it["value"].(string); ok && s != "" {
						pi := propItem{value: s}
						if d, ok := it["date"].(string); ok {
							pi.date = d
						}
						if p, ok := it["place"].(string); ok {
							pi.place = p
						}
						items = append(items, pi)
					}
				}
			}
		}

		for _, item := range items {
			propRecord := &GEDCOMRecord{
				Tag:        gedcomTag,
				Value:      item.value,
				SubRecords: []*GEDCOMRecord{},
			}

			// Emit DATE sub-record from temporal list item
			if item.date != "" {
				propRecord.SubRecords = append(propRecord.SubRecords, &GEDCOMRecord{
					Tag:   GedcomTagDate,
					Value: formatGEDCOMDate(DateString(item.date), expCtx.Version),
				})
			}

			// Emit PLAC sub-record from temporal list item
			if item.place != "" {
				propRecord.SubRecords = append(propRecord.SubRecords, &GEDCOMRecord{
					Tag:   GedcomTagPlac,
					Value: item.place,
				})
			}

			// Add SOUR from assertions matching this specific value
			if personAssertions, ok := expCtx.PersonPropertyAssertions[personID]; ok {
				if assertions, ok := personAssertions[key]; ok {
					var matching []*Assertion
					for _, a := range assertions {
						if a.Value == item.value {
							matching = append(matching, a)
						}
					}
					if len(matching) > 0 {
						exportAssertionSourceRefs(matching, expCtx, propRecord)
					}
				}
			}

			records = append(records, propRecord)
		}
	}

	return records
}

// exportPersonMediaRefs adds OBJE references for media attached to a person.
func exportPersonMediaRefs(personID string, person *Person, expCtx *ExportContext, record *GEDCOMRecord) {
	mediaVal, ok := person.Properties[PropertyMedia]
	if !ok {
		return
	}

	mediaIDs := extractStringList(mediaVal)
	for _, mediaID := range mediaIDs {
		mediaXRef := expCtx.MediaXRefMap[mediaID]
		if mediaXRef != "" {
			record.SubRecords = append(record.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagObje,
				Value: mediaXRef,
			})
		} else {
			expCtx.addExportWarning(EntityTypePersons, personID,
				fmt.Sprintf("media %s has no XREF mapping", mediaID))
		}
	}
}

// exportPersonSourceRefs adds SOUR references for sources and citations attached
// to a person, and for those of the person's existential assertions.
func exportPersonSourceRefs(personID string, person *Person, expCtx *ExportContext, record *GEDCOMRecord) {
	existential := expCtx.PersonPropertyAssertions[personID][""]
	exportEntitySourceRefs(EntityTypePersons, personID, person.Properties, existential, expCtx, record)
}

// exportEntitySourceRefs preserves direct entity evidence, and the evidence of
// the existential assertions about the entity, using the shared citation
// serializer. As for events, identical exported references are emitted once, so
// a source listed both bare and through a citation, or a citation listed twice,
// does not produce duplicate SOUR blocks, and direct evidence that an assertion
// exported with a NOTE also carries is written only with that NOTE.
func exportEntitySourceRefs(entityType EntityType, entityID string, properties map[string]any, existential []*Assertion, expCtx *ExportContext, record *GEDCOMRecord) {
	noted := notedEvidenceIDs(map[string][]*Assertion{"": existential})
	var refs []*GEDCOMRecord

	// Sources
	if sourcesVal, ok := properties[PropertySources]; ok {
		sourceIDs := extractStringList(sourcesVal)
		for _, sourceID := range sourceIDs {
			sourceXRef := expCtx.SourceXRefMap[sourceID]
			if sourceXRef != "" {
				if noted[evidenceKey{EntityTypeSources, sourceID}] {
					continue
				}
				refs = append(refs, &GEDCOMRecord{
					Tag:   GedcomTagSour,
					Value: sourceXRef,
				})
			} else {
				expCtx.addExportWarning(entityType, entityID,
					fmt.Sprintf("source %s has no XREF mapping", sourceID))
			}
		}
	}

	// Citations (resolve to source references)
	if citationsVal, ok := properties[PropertyCitations]; ok {
		citationIDs := extractStringList(citationsVal)
		for _, citationID := range citationIDs {
			citation, exists := expCtx.GLX.Citations[citationID]
			if !exists {
				expCtx.addExportWarning(entityType, entityID,
					fmt.Sprintf("citation %s not found", citationID))

				continue
			}

			sourceXRef := expCtx.SourceXRefMap[citation.SourceID]
			if sourceXRef != "" {
				if noted[evidenceKey{EntityTypeCitations, citationID}] {
					continue
				}
				refs = append(refs, exportCitationAsSOUR(citationID, citation, sourceXRef, expCtx))
			} else {
				expCtx.addExportWarning(entityType, entityID,
					fmt.Sprintf("citation %s source %s has no XREF mapping", citationID, citation.SourceID))
			}
		}
	}

	appendUniqueSourceRefs(record, append(refs, assertionSourceRefs(existential, expCtx)...))
}

// appendUniqueSourceRefs appends each SOUR whose complete exported structure
// has not already been appended by this call.
func appendUniqueSourceRefs(record *GEDCOMRecord, refs []*GEDCOMRecord) {
	seen := make(map[string]bool, len(refs))
	for _, sour := range refs {
		key := sourceRefKey(sour)
		if seen[key] {
			continue
		}
		seen[key] = true
		record.SubRecords = append(record.SubRecords, sour)
	}
}

// exportEventEvidenceRefs adds the SOUR subrecords for an event record: first
// the sources and citations attached to the event itself, then those carried by
// event-subject assertions (`subject.event`) about the event's date, place or
// other properties. GEDCOM allows SOUR under an event structure, so evidence
// for a birth date belongs under BIRT rather than on the enclosing INDI.
//
// Assertions about different properties of one event routinely cite the same
// page — a birth date and a birth place both read off one register entry — so
// identical exported references are emitted once. Distinct citation details
// survive even when their source and PAGE match. Evidence attached to the event
// that a disproven or hypothetical assertion also carries is written only with
// that assertion's NOTE, since a bare copy would read as support.
func exportEventEvidenceRefs(eventID string, event *Event, expCtx *ExportContext, record *GEDCOMRecord) {
	refs := eventSourceRefs(event, expCtx, notedEvidenceIDs(expCtx.EventPropertyAssertions[eventID]))
	refs = append(refs, eventAssertionSourceRefs(eventID, expCtx)...)
	record.SubRecords = append(record.SubRecords, eventParticipationNotes(eventID, expCtx)...)
	appendUniqueSourceRefs(record, refs)
}

// eventSourceRefs builds the SOUR subrecords for sources and citations attached
// to the event entity itself, leaving out the sources and citations in rival.
func eventSourceRefs(event *Event, expCtx *ExportContext, rival map[evidenceKey]bool) []*GEDCOMRecord {
	var records []*GEDCOMRecord

	// Direct sources
	if sourcesVal, ok := event.Properties[PropertySources]; ok {
		sourceIDs := extractStringList(sourcesVal)
		for _, sourceID := range sourceIDs {
			if rival[evidenceKey{EntityTypeSources, sourceID}] {
				continue
			}
			if sourceXRef := expCtx.SourceXRefMap[sourceID]; sourceXRef != "" {
				records = append(records, &GEDCOMRecord{
					Tag:   GedcomTagSour,
					Value: sourceXRef,
				})
			}
		}
	}

	// Citations (resolve to source references)
	if citationsVal, ok := event.Properties[PropertyCitations]; ok {
		citationIDs := extractStringList(citationsVal)
		for _, citationID := range citationIDs {
			if rival[evidenceKey{EntityTypeCitations, citationID}] {
				continue
			}
			citation, exists := expCtx.GLX.Citations[citationID]
			if !exists {
				continue
			}

			if sourceXRef := expCtx.SourceXRefMap[citation.SourceID]; sourceXRef != "" {
				records = append(records, exportCitationAsSOUR(citationID, citation, sourceXRef, expCtx))
			}
		}
	}

	return records
}

// eventAssertionSourceRefs builds the SOUR subrecords carried by the assertions
// whose subject is this event, visiting properties in sorted order so output is
// deterministic.
func eventAssertionSourceRefs(eventID string, expCtx *ExportContext) []*GEDCOMRecord {
	propertyAssertions, ok := expCtx.EventPropertyAssertions[eventID]
	if !ok {
		return nil
	}

	properties := make([]string, 0, len(propertyAssertions))
	for property := range propertyAssertions {
		properties = append(properties, property)
	}
	sort.Strings(properties)

	var records []*GEDCOMRecord
	for _, property := range properties {
		records = append(records, assertionSourceRefs(propertyAssertions[property], expCtx)...)
	}

	return records
}

// sourceRefKey identifies the complete exported SOUR structure. Including all
// subrecords preserves citation notes, media and other details when the source
// and PAGE alone would compare equal, including citations without a PAGE.
func sourceRefKey(sour *GEDCOMRecord) string {
	return string(serializeGEDCOMRecords([]*GEDCOMRecord{sour}))
}

// exportCitationAsSOUR creates a GEDCOM SOUR sub-record from a GLX Citation,
// including PAGE, DATA (DATE/TEXT), QUAY, NOTE, and OBJE sub-records. Property
// keys come from the citation vocabulary's gedcom mappings, resolved by the
// same rule as import (see gedcomPropertyIndex), so custom keys round-trip.
func exportCitationAsSOUR(citationID string, citation *Citation, sourceXRef string, expCtx *ExportContext) *GEDCOMRecord {
	sourRecord := &GEDCOMRecord{
		Tag:        GedcomTagSour,
		Value:      sourceXRef,
		SubRecords: []*GEDCOMRecord{},
	}
	citationKeys := citationPropertyKeysByTag(expCtx.GLX)

	// PAGE (locator)
	if locator, ok := getStringProperty(citation.Properties, citationPropertyKey(citationKeys, GedcomTagPage, "locator")); ok {
		sourRecord.SubRecords = append(sourRecord.SubRecords, &GEDCOMRecord{
			Tag:   GedcomTagPage,
			Value: locator,
		})
	}

	// DATA sub-record (date and text)
	var dataSubRecords []*GEDCOMRecord
	if dateStr, ok := getStringProperty(citation.Properties, citationPropertyKey(citationKeys, GedcomTagDate, "source_date")); ok {
		dataSubRecords = append(dataSubRecords, &GEDCOMRecord{
			Tag:   GedcomTagDate,
			Value: formatGEDCOMDate(DateString(dateStr), expCtx.Version),
		})
	}
	if text, ok := getStringProperty(citation.Properties, citationPropertyKey(citationKeys, GedcomTagText, "text_from_source")); ok {
		dataSubRecords = append(dataSubRecords, &GEDCOMRecord{
			Tag:   GedcomTagText,
			Value: text,
		})
	}
	if len(dataSubRecords) > 0 {
		sourRecord.SubRecords = append(sourRecord.SubRecords, &GEDCOMRecord{
			Tag:        GedcomTagData,
			SubRecords: dataSubRecords,
		})
	}

	// QUAY is citation interchange metadata, never assertion confidence. A
	// value that cannot be written as QUAY becomes a note after the
	// citation's own notes, so their order survives a round trip.
	quay, quayNotes := citationQUAYRecords(citationID, citation, citationKeys[GedcomTagQuay], expCtx)
	if quay != nil {
		sourRecord.SubRecords = append(sourRecord.SubRecords, quay)
	}

	// NOTE
	for _, note := range citation.Notes {
		sourRecord.SubRecords = append(sourRecord.SubRecords, &GEDCOMRecord{
			Tag:   GedcomTagNote,
			Value: note,
		})
	}

	sourRecord.SubRecords = append(sourRecord.SubRecords, quayNotes...)

	// OBJE (media references)
	for _, mediaID := range citation.Media {
		if mediaXRef := expCtx.MediaXRefMap[mediaID]; mediaXRef != "" {
			sourRecord.SubRecords = append(sourRecord.SubRecords, &GEDCOMRecord{
				Tag:   GedcomTagObje,
				Value: mediaXRef,
			})
		}
	}

	return sourRecord
}

// extractStringList converts a property value to a list of strings.
// Handles both []string and []any types.
func extractStringList(val any) []string {
	switch v := val.(type) {
	case []string:
		return v
	case []any:
		result := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				result = append(result, s)
			}
		}

		return result
	case string:
		return []string{v}
	default:
		return nil
	}
}

// citationPropertyKeysByTag lists, for each GEDCOM tag, the citation
// property keys whose vocabulary entry maps to it, in sorted order.
func citationPropertyKeysByTag(glx *GLXFile) map[string][]string {
	keys := make(map[string][]string)
	for _, key := range sortedKeys(glx.CitationProperties) {
		if tag := glx.CitationProperties[key].GEDCOM; tag != "" {
			keys[tag] = append(keys[tag], key)
		}
	}

	return keys
}

// citationPropertyKey returns the property key import stores a citation tag
// under (the first mapped key in sorted order), or fallback when the
// vocabulary maps nothing to the tag.
func citationPropertyKey(keysByTag map[string][]string, tag, fallback string) string {
	if keys := keysByTag[tag]; len(keys) > 0 {
		return keys[0]
	}

	return fallback
}

// citationQUAYRecords returns the QUAY record for a citation, if one can be
// written, and NOTE records for every QUAY-mapped value that cannot. Import
// leaves an ambiguous QUAY mapping unmapped and keeps the value as a note, so
// export does the same; otherwise a round trip would move the value from a
// property into a note.
func citationQUAYRecords(citationID string, citation *Citation, quayKeys []string, expCtx *ExportContext) (*GEDCOMRecord, []*GEDCOMRecord) {
	var quay *GEDCOMRecord
	var notes []*GEDCOMRecord
	for _, key := range quayKeys {
		value, present := citation.Properties[key]
		if !present {
			continue
		}
		text, valid := citationQUAY(value)
		if valid && len(quayKeys) == 1 {
			quay = &GEDCOMRecord{Tag: GedcomTagQuay, Value: text}

			continue
		}
		reason := "Invalid citation QUAY: expected an integer 0-3; preserved as a note"
		if len(quayKeys) > 1 {
			reason = "Ambiguous citation QUAY: vocabulary maps several properties to QUAY; preserved as a note"
		}
		expCtx.addExportWarning(EntityTypeCitations, citationID, reason)
		notes = append(notes, &GEDCOMRecord{Tag: GedcomTagNote, Value: fmt.Sprintf("GEDCOM QUAY: %v", value)})
	}

	return quay, notes
}

// citationQUAY renders a numeric QUAY value decoded from YAML/JSON and
// reports whether it is a single integer 0-3.
func citationQUAY(value any) (string, bool) {
	if _, isString := value.(string); isString {
		return "", false
	}
	text := formatCountProperty(value)

	return text, len(text) == 1 && text[0] >= '0' && text[0] <= '3'
}

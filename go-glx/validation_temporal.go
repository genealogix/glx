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
)

// validateTemporalConsistency checks for logical inconsistencies in dates
// across persons, events, and relationships. All issues are reported as
// warnings since dates are often estimates (ABT, BEF, etc.).
func (glx *GLXFile) validateTemporalConsistency(result *ValidationResult) {
	events := NewPersonEventIndex(glx)
	glx.validateDeathBeforeBirth(result, events)
	glx.validateParentChildAges(result, events)
	glx.validateMarriageBeforeBirth(result, events)
	glx.validateRelationshipEventOrder(result)
	glx.validateRelationshipBoundarySources(result)
}

// extractEventYear finds a person's event of the given type and returns the
// year from its date, or 0 if no event is found.
func extractEventYear(events *PersonEventIndex, personID, eventType string) int {
	_, event := events.Find(personID, eventType)
	if event == nil {
		return 0
	}

	return ExtractFirstYear(string(event.Date))
}

// validateDeathBeforeBirth checks that no person has a death date earlier than
// their birth date.
func (glx *GLXFile) validateDeathBeforeBirth(result *ValidationResult, events *PersonEventIndex) {
	for id, person := range glx.Persons {
		if person == nil {
			continue
		}
		birthYear := extractEventYear(events, id, EventTypeBirth)
		deathYear := extractEventYear(events, id, EventTypeDeath)

		if birthYear == 0 || deathYear == 0 {
			continue
		}

		if deathYear < birthYear {
			result.Warnings = append(result.Warnings, ValidationWarning{
				SourceType: EntityTypePersons,
				SourceID:   id,
				Field:      "death_event",
				Message: fmt.Sprintf("%s[%s]: death year (%d) is before birth year (%d)",
					EntityTypePersons, id, deathYear, birthYear),
			})
		}
	}
}

// validateParentChildAges checks that parents are born before their children.
func (glx *GLXFile) validateParentChildAges(result *ValidationResult, events *PersonEventIndex) {
	for relID, rel := range glx.Relationships {
		if rel == nil {
			continue
		}
		if !isParentChildRelType(rel.Type) {
			continue
		}

		var parentIDs, childIDs []string
		for _, p := range rel.Participants {
			switch p.Role {
			case ParticipantRoleParent:
				parentIDs = append(parentIDs, p.Person)
			case ParticipantRoleChild:
				childIDs = append(childIDs, p.Person)
			}
		}

		for _, parentID := range parentIDs {
			parentBirth := glx.personBirthYear(events, parentID)
			if parentBirth == 0 {
				continue
			}

			for _, childID := range childIDs {
				childBirth := glx.personBirthYear(events, childID)
				if childBirth == 0 || parentBirth <= childBirth {
					continue
				}

				result.Warnings = append(result.Warnings, ValidationWarning{
					SourceType: EntityTypeRelationships,
					SourceID:   relID,
					Field:      fieldParticipants,
					Message: fmt.Sprintf("%s[%s]: parent %s (born %d) is born after child %s (born %d)",
						EntityTypeRelationships, relID, parentID, parentBirth, childID, childBirth),
				})
			}
		}
	}
}

// personBirthYear returns the birth year of a person in the archive, or 0 when
// the person does not exist or has no birth event with a parseable year.
func (glx *GLXFile) personBirthYear(events *PersonEventIndex, personID string) int {
	if glx.Persons[personID] == nil {
		return 0
	}

	return extractEventYear(events, personID, EventTypeBirth)
}

// validateMarriageBeforeBirth checks that marriage events do not occur before
// any participant's birth.
func (glx *GLXFile) validateMarriageBeforeBirth(result *ValidationResult, events *PersonEventIndex) {
	for eventID, event := range glx.Events {
		if event == nil {
			continue
		}
		if event.Type != EventTypeMarriage {
			continue
		}

		eventYear := ExtractFirstYear(string(event.Date))
		if eventYear == 0 {
			continue
		}

		for _, p := range event.Participants {
			person, ok := glx.Persons[p.Person]
			if !ok || person == nil {
				continue
			}

			birthYear := extractEventYear(events, p.Person, EventTypeBirth)
			if birthYear == 0 {
				continue
			}

			if eventYear < birthYear {
				result.Warnings = append(result.Warnings, ValidationWarning{
					SourceType: EntityTypeEvents,
					SourceID:   eventID,
					Field:      "date",
					Message: fmt.Sprintf("%s[%s]: marriage year (%d) is before participant %s birth year (%d)",
						EntityTypeEvents, eventID, eventYear, p.Person, birthYear),
				})
			}
		}
	}
}

// validateRelationshipEventOrder checks that a relationship's start event does
// not occur after its end event. Relationships where either event reference is
// missing, unresolvable, or has no parseable year are skipped.
func (glx *GLXFile) validateRelationshipEventOrder(result *ValidationResult) {
	for relID, rel := range glx.Relationships {
		if rel == nil {
			continue
		}
		if rel.StartEvent == "" || rel.EndEvent == "" {
			continue
		}

		startYear := resolveEventYear(glx, rel.StartEvent)
		endYear := resolveEventYear(glx, rel.EndEvent)
		if startYear == 0 || endYear == 0 {
			continue
		}

		if endYear < startYear {
			result.Warnings = append(result.Warnings, ValidationWarning{
				SourceType: EntityTypeRelationships,
				SourceID:   relID,
				Field:      "end_event",
				Message: fmt.Sprintf("%s[%s]: end event %s year (%d) is before start event %s year (%d)",
					EntityTypeRelationships, relID, rel.EndEvent, endYear, rel.StartEvent, startYear),
			})
		}
	}
}

// validateRelationshipBoundarySources checks that a relationship records each
// of its boundaries once: either as an event reference (`start_event` /
// `end_event`) or as a date property (`started_on` / `ended_on`), not both.
// Setting both is redundant because tooling reads the event, and the two can
// drift apart. Boundaries where the event reference is unresolvable or where
// either date has no parseable year are skipped — a dangling reference is
// already reported as an error by reference validation.
func (glx *GLXFile) validateRelationshipBoundarySources(result *ValidationResult) {
	for relID, rel := range glx.Relationships {
		if rel == nil {
			continue
		}

		glx.checkBoundarySource(relID, rel.StartEvent, RelationshipPropertyStartedOn, "start_event", rel, result)
		glx.checkBoundarySource(relID, rel.EndEvent, RelationshipPropertyEndedOn, "end_event", rel, result)
	}
}

// checkBoundarySource warns when one relationship boundary is recorded both as
// an event reference and as a date property.
func (glx *GLXFile) checkBoundarySource(
	relID, eventID, propName, eventField string,
	rel *Relationship,
	result *ValidationResult,
) {
	if eventID == "" {
		return
	}

	propValue, ok := rel.Properties[propName]
	if !ok {
		return
	}

	eventYear := resolveEventYear(glx, eventID)
	if eventYear == 0 {
		return
	}

	propYear := boundaryPropertyYear(propValue, eventYear)
	if propYear == 0 {
		return
	}

	field := "properties." + propName

	var message string
	if propYear == eventYear {
		message = fmt.Sprintf(
			"%s[%s]: %s %s and %s both record the same boundary; the event is authoritative — if the property is the more precise date, move it onto the event, then remove %s",
			EntityTypeRelationships, relID, eventField, eventID, field, field,
		)
	} else {
		message = fmt.Sprintf(
			"%s[%s]: %s %s (%d) and %s (%d) record different years; the event is authoritative — reconcile the dates, then remove %s",
			EntityTypeRelationships, relID, eventField, eventID, eventYear, field, propYear, field,
		)
	}

	result.Warnings = append(result.Warnings, ValidationWarning{
		SourceType: EntityTypeRelationships,
		SourceID:   relID,
		Field:      field,
		Message:    message,
	})
}

// boundaryPropertyYear picks the year a boundary date property records, given
// the year the boundary's event records. Entries with no parseable year are
// ignored; among the rest, a year that differs from the event's wins over one
// that matches, so a temporal list that mixes agreeing and conflicting entries
// is reported as a conflict rather than as a plain duplicate. Returns 0 when
// no entry yields a year.
func boundaryPropertyYear(propValue any, eventYear int) int {
	found := 0
	for _, dateStr := range propertyDateStrings(propValue) {
		year := ExtractFirstYear(dateStr)
		if year == 0 {
			continue
		}
		if year != eventYear {
			return year
		}
		found = year
	}

	return found
}

// propertyDateStrings collects the date strings a property value carries. The
// value may be a plain string, a structured {value, ...} object, or a temporal
// list of {value, date} objects (or plain strings); when a structured entry
// carries both date and value, date wins as the authoritative parseable source.
// A shape that carries no string value yields nothing.
func propertyDateStrings(propValue any) []string {
	switch v := propValue.(type) {
	case string:
		return []string{v}
	case map[string]any:
		if dateStr := propertyDateString(v); dateStr != "" {
			return []string{dateStr}
		}
	case []any:
		values := make([]string, 0, len(v))
		for _, item := range v {
			switch entry := item.(type) {
			case string:
				if entry != "" {
					values = append(values, entry)
				}
			case map[string]any:
				if dateStr := propertyDateString(entry); dateStr != "" {
					values = append(values, dateStr)
				}
			}
		}

		return values
	}

	return nil
}

func propertyDateString(value map[string]any) string {
	if dateStr, isString := value["date"].(string); isString && dateStr != "" {
		return dateStr
	}
	if dateStr, isString := value["value"].(string); isString && dateStr != "" {
		return dateStr
	}

	return ""
}

// resolveEventYear resolves an event reference to the year of its date, or 0
// if the event does not exist or its date has no parseable year.
func resolveEventYear(archive *GLXFile, eventID string) int {
	event, ok := archive.Events[eventID]
	if !ok || event == nil {
		return 0
	}

	return ExtractFirstYear(string(event.Date))
}

// isParentChildRelType returns true for relationship types that model a
// parent-child connection.
func isParentChildRelType(relType string) bool {
	switch relType {
	case RelationshipTypeParentChild, RelationshipTypeBiologicalParentChild, RelationshipTypeAdoptiveParentChild,
		RelationshipTypeFosterParentChild, RelationshipTypeStepParent:
		return true
	}

	return false
}

// ExtractFirstYear extracts the first (or start) year from a date string.
// It is a convenience wrapper over glxdate.Parse: for ranges only the start
// date is considered (for an open-start "TO 1950" the end year, the only
// one present), a BCE year is negative, non-Gregorian bodies take the year
// that follows the day and month ("HEBREW 15 TSH 5765" → 5765), and
// raw-preserved Gregorian bodies prefer a 4-digit token so a day of month
// is never reported as the year ("1 JANUARY 1900" → 1900, not 1). Returns 0
// if no year is found.
func ExtractFirstYear(dateStr string) int {
	return DateString(dateStr).Year()
}

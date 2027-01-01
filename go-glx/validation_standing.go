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

// validateAssertedParticipants warns about an assertion that gives a person a
// role its event or relationship does not list (#1468).
//
// Naming someone the event does not list is how a possible participant is
// recorded: one place, two candidates. It is also what is left behind when a
// participant is dropped from the event by mistake. The archive cannot tell the
// two apart, so this is a warning and not an error. A disproven claim is
// expected to be missing from the list and is not reported.
func (glx *GLXFile) validateAssertedParticipants(result *ValidationResult) {
	for _, id := range sortedKeys(glx.Assertions) {
		a := glx.Assertions[id]
		if a == nil || a.Participant == nil || a.Participant.Person == "" || AssertionIsDisproven(a) {
			continue
		}
		var participants []Participant
		var eventType string
		switch {
		case glx.Events[a.Subject.Event] != nil:
			participants, eventType = glx.Events[a.Subject.Event].Participants, glx.Events[a.Subject.Event].Type
		case glx.Relationships[a.Subject.Relationship] != nil:
			participants = glx.Relationships[a.Subject.Relationship].Participants
		default:
			continue // a missing subject is reported by the reference checks
		}
		var listedAs []string
		matches := slices.ContainsFunc(participants, func(p Participant) bool {
			if p.Person != a.Participant.Person {
				return false
			}
			listedAs = append(listedAs, DescribeParticipantRole(p.Role))

			return a.Participant.Role == "" || sameEventRole(eventType, p.Role, a.Participant.Role)
		})
		if matches {
			continue
		}
		subject := strings.TrimSuffix(a.Subject.Type().String(), "s") + " " + a.Subject.ID()
		message := fmt.Sprintf("assertions[%s].participant: person '%s' is asserted %s, but %s does not list them; they are read as a possible participant. Add them to the %s's participants if they took part",
			id, a.Participant.Person, DescribeParticipantRole(a.Participant.Role), subject, strings.TrimSuffix(a.Subject.Type().String(), "s"))
		if len(listedAs) > 0 {
			message = fmt.Sprintf("assertions[%s].participant: person '%s' is asserted %s, but %s lists them %s",
				id, a.Participant.Person, DescribeParticipantRole(a.Participant.Role), subject, strings.Join(listedAs, " and "))
		}
		result.Warnings = append(result.Warnings, ValidationWarning{
			SourceType: EntityTypeAssertions,
			SourceID:   id,
			Field:      "participant",
			Message:    message,
		})
	}
}

// validateDoubleNegatives warns about a disproven assertion that a relationship
// did not exist (`exists: false`, `status: disproven`). Read literally it says
// that the relationship did exist, which is seldom what was meant (#1617).
func (glx *GLXFile) validateDoubleNegatives(result *ValidationResult) {
	for _, id := range sortedKeys(glx.Assertions) {
		a := glx.Assertions[id]
		if !assertionDeniesExistence(a) || !AssertionIsDisproven(a) {
			continue
		}
		result.Warnings = append(result.Warnings, ValidationWarning{
			SourceType: EntityTypeAssertions,
			SourceID:   id,
			Field:      "status",
			Message: fmt.Sprintf("assertions[%s].status: disproving 'exists: %s' says that relationship %s did exist; to rule it out, use status 'proven'",
				id, strings.TrimSpace(a.Value), a.Subject.Relationship),
		})
	}
}

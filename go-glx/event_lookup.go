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

// FindPersonEvent finds the event of the given type where the specified person
// is a principal participant (not a witness, informant, or other role).
// When multiple matching events exist, returns the one with the lowest ID
// for deterministic behavior. Returns ("", nil) if not found.
//
// Each call scans every event. A caller that looks up many persons should
// build a PersonEventIndex once instead.
func FindPersonEvent(archive *GLXFile, personID, eventType string) (string, *Event) {
	if archive == nil {
		return "", nil
	}

	bestID := ""
	var best *Event
	for id, event := range archive.Events {
		if event == nil || event.Type != eventType {
			continue
		}
		if best != nil && id >= bestID {
			continue
		}
		for _, p := range event.Participants {
			if p.Person == personID && isPersonEventRole(event.Type, p.Role) {
				bestID, best = id, event

				break
			}
		}
	}

	return bestID, best
}

type personEventKey struct {
	person    string
	eventType string
}

// PersonEventIndex answers FindPersonEvent for every person and event type
// from one pass over the archive's events. It reflects the archive as it was
// when built: rebuild it after adding, removing or changing events.
type PersonEventIndex struct {
	archive *GLXFile
	ids     map[personEventKey]string
}

// NewPersonEventIndex indexes, for each person and event type, the event
// FindPersonEvent would return.
func NewPersonEventIndex(archive *GLXFile) *PersonEventIndex {
	idx := &PersonEventIndex{archive: archive, ids: map[personEventKey]string{}}
	if archive == nil {
		return idx
	}
	for id, event := range archive.Events {
		if event == nil {
			continue
		}
		for _, p := range event.Participants {
			if !isPersonEventRole(event.Type, p.Role) {
				continue
			}
			key := personEventKey{p.Person, event.Type}
			if have, ok := idx.ids[key]; !ok || id < have {
				idx.ids[key] = id
			}
		}
	}

	return idx
}

// Find returns what FindPersonEvent(archive, personID, eventType) returns.
func (idx *PersonEventIndex) Find(personID, eventType string) (string, *Event) {
	id, ok := idx.ids[personEventKey{personID, eventType}]
	if !ok {
		return "", nil
	}

	return id, idx.archive.Events[id]
}

// isPersonEventRole reports whether a participant in role is the person whose
// event this is, as FindPersonEvent and NewBirthOrder both decide it.
func isPersonEventRole(eventType, role string) bool {
	return isSubjectRole(role) || isResearchPrincipal(eventType, role)
}

// isSubjectRole returns true for participant roles that indicate the person
// is the subject of the event (their own birth, death, etc.) rather than
// a witness, informant, or other auxiliary role.
func isSubjectRole(role string) bool {
	switch role {
	case ParticipantRolePrincipal, ParticipantRoleSubject, "":
		return true
	default:
		return false
	}
}

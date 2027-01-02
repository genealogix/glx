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

// PersonVitalsIndex answers VitalChronologyConflicts and AgeAtEventConflicts
// for many people from one pass over the archive. Called on the archive, each
// reads every event and assertion again for each person. It reflects the
// archive as it was when built: rebuild it after changing events or assertions.
type PersonVitalsIndex struct {
	archive    *GLXFile
	events     map[string][]string // person ID -> events that list them
	assertions map[string][]string // person ID -> assertions about them or those events
}

// NewPersonVitalsIndex indexes the events that list each person, and the
// assertions about the person or those events, except who took part in them.
func NewPersonVitalsIndex(archive *GLXFile) *PersonVitalsIndex {
	if archive == nil {
		archive = &GLXFile{}
	}
	idx := &PersonVitalsIndex{archive: archive, events: map[string][]string{}, assertions: map[string][]string{}}
	for id, event := range archive.Events {
		if event == nil {
			continue
		}
		for _, p := range event.Participants {
			idx.events[p.Person] = append(idx.events[p.Person], id)
		}
	}
	for id, a := range archive.Assertions {
		if a == nil {
			continue
		}
		if a.Subject.Person != "" {
			idx.assertions[a.Subject.Person] = append(idx.assertions[a.Subject.Person], id)
		}
		// An assertion about who took part states no vital date. A census has one
		// for each person listed, so sharing them out would store their square.
		if event := archive.Events[a.Subject.Event]; event != nil && a.Participant == nil {
			for _, p := range event.Participants {
				idx.assertions[p.Person] = append(idx.assertions[p.Person], id)
			}
		}
	}

	return idx
}

// VitalChronologyConflicts returns what the function of that name returns for
// the whole archive.
func (idx *PersonVitalsIndex) VitalChronologyConflicts(personID string) []ConflictGroup {
	return VitalChronologyConflicts(idx.personArchive(personID), personID)
}

// AgeAtEventConflicts returns what the function of that name returns for the
// whole archive.
func (idx *PersonVitalsIndex) AgeAtEventConflicts(personID string) []AgeAtEventConflict {
	return AgeAtEventConflicts(idx.personArchive(personID), personID)
}

// personArchive is the archive cut down to one person's events and the
// assertions about them. Vocabularies and places are shared. Relationships are
// left out, because no vital date is read from one.
func (idx *PersonVitalsIndex) personArchive(personID string) *GLXFile {
	scoped := *idx.archive
	scoped.Relationships = nil
	scoped.Events = make(map[string]*Event, len(idx.events[personID]))
	for _, id := range idx.events[personID] {
		scoped.Events[id] = idx.archive.Events[id]
	}
	scoped.Assertions = make(map[string]*Assertion, len(idx.assertions[personID]))
	for _, id := range idx.assertions[personID] {
		scoped.Assertions[id] = idx.archive.Assertions[id]
	}

	return &scoped
}

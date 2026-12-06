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
	"testing"
)

// TestPersonEventIndex_AgreesWithFindPersonEvent checks every person and
// event type against FindPersonEvent, including several matching events (the
// lowest ID wins), witness roles, marriage roles and nil events.
func TestPersonEventIndex_AgreesWithFindPersonEvent(t *testing.T) {
	persons := []string{"p-a", "p-b", "p-c", "p-d", "p-none"}
	types := []string{EventTypeBirth, EventTypeDeath, EventTypeMarriage, "residence"}
	roles := []string{"", ParticipantRolePrincipal, ParticipantRoleSubject, "witness", ParticipantRoleBride, ParticipantRoleGroom, ParticipantRoleSpouse}

	archive := &GLXFile{Events: map[string]*Event{"e-nil": nil}}
	n := 0
	for i := range 60 {
		ev := &Event{Type: types[i%len(types)]}
		for j := range 1 + i%3 {
			ev.Participants = append(ev.Participants, Participant{
				Person: persons[(i+j)%4],
				Role:   roles[(i*7+j)%len(roles)],
			})
		}
		// IDs out of order, so map order and ID order disagree.
		archive.Events[fmt.Sprintf("e-%02d", (i*37)%60)] = ev
		n++
	}

	idx := NewPersonEventIndex(archive)
	matched := 0
	for _, p := range persons {
		for _, ty := range types {
			wantID, wantEv := FindPersonEvent(archive, p, ty)
			gotID, gotEv := idx.Find(p, ty)
			if gotID != wantID || gotEv != wantEv {
				t.Errorf("%s %s: index %q, FindPersonEvent %q", p, ty, gotID, wantID)
			}
			if wantID != "" {
				matched++
			}
		}
	}
	if matched == 0 {
		t.Fatal("no person had a matching event; the test checks nothing")
	}
}

func TestFindPersonEvent_LowestIDWins(t *testing.T) {
	archive := &GLXFile{Events: map[string]*Event{
		"e-3": {Type: EventTypeBirth, Participants: []Participant{{Person: "p-1"}}},
		"e-1": {Type: EventTypeBirth, Participants: []Participant{{Person: "p-1", Role: "witness"}}},
		"e-2": {Type: EventTypeBirth, Participants: []Participant{{Person: "p-1", Role: ParticipantRolePrincipal}}},
		"e-0": {Type: EventTypeDeath, Participants: []Participant{{Person: "p-1"}}},
	}}
	for range 5 {
		if id, _ := FindPersonEvent(archive, "p-1", EventTypeBirth); id != "e-2" {
			t.Fatalf("FindPersonEvent = %q, want e-2", id)
		}
		if id, _ := NewPersonEventIndex(archive).Find("p-1", EventTypeBirth); id != "e-2" {
			t.Fatalf("index = %q, want e-2", id)
		}
	}
	if id, ev := NewPersonEventIndex(nil).Find("p-1", EventTypeBirth); id != "" || ev != nil {
		t.Fatalf("nil archive: %q", id)
	}
}

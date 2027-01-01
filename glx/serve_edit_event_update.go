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
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	glxlib "github.com/genealogix/glx/go-glx"
)

// YAML keys of the event fields the form edits.
const (
	eventTitleKey        = "title"
	eventTypeKey         = "type"
	eventDateKey         = "date"
	eventPlaceKey        = "place"
	eventNotesKey        = "notes"
	eventParticipantsKey = "participants"
	participantPersonKey = "person"
	participantRoleKey   = "role"
)

// eventParticipantDTO is one recorded participant. HasDetails reports
// properties or notes (an age, say) that removing the participant would drop.
type eventParticipantDTO struct {
	PersonID   string `json:"personId"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	HasDetails bool   `json:"hasDetails"`
}

// eventEditDTO is the event form's current state. Version works as it does in
// personEditDTO. File is where the event is stored. Assertions counts the claims made about the event, which an
// edit does not change.
type eventEditDTO struct {
	ID           string                `json:"id"`
	File         string                `json:"file"`
	Version      string                `json:"version"`
	Title        string                `json:"title"`
	Type         string                `json:"type"`
	Date         string                `json:"date"`
	PlaceID      string                `json:"placeId"`
	Participants []eventParticipantDTO `json:"participants"`
	Notes        []string              `json:"notes"`
	Assertions   int                   `json:"assertions"`
}

// eventParticipantEdit is one participant the event should have after the
// edit: a recorded one, by its position in the stored list, or a new person.
// The position, not the person, identifies it because a person can take part
// in one event twice. A recorded participant left out is removed.
type eventParticipantEdit struct {
	Index    *int   `json:"index,omitempty"`
	PersonID string `json:"personId,omitempty"`
	Role     string `json:"role"`
}

type eventUpdateRequest struct {
	Version      string                 `json:"version"`
	Title        string                 `json:"title"`
	Type         string                 `json:"type"`
	Date         string                 `json:"date"`
	PlaceID      string                 `json:"placeId"`
	Participants []eventParticipantEdit `json:"participants"`
	Notes        []string               `json:"notes"`
}

func (s *viewerServer) handleEventEditForm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.archive.Events[id] == nil {
		writeJSONError(w, http.StatusNotFound, "event not found: "+id)

		return
	}
	files, err := collectGLXFilesFromDir(s.archivePath)
	if err != nil {
		writeEditError(w, err)

		return
	}
	stored, err := findEventFile(files, id)
	if err != nil {
		writeEditError(w, err)

		return
	}
	event := stored.fragment.Events[id]

	form := eventEditDTO{
		ID: id, File: stored.relPath, Version: stored.version,
		Title: event.Title, Type: event.Type, Date: string(event.Date), PlaceID: event.PlaceID,
		Participants: make([]eventParticipantDTO, 0, len(event.Participants)),
		Notes:        notesToStrings(event.Notes),
	}
	for _, p := range event.Participants {
		form.Participants = append(form.Participants, eventParticipantDTO{
			PersonID: p.Person, Name: personName(s.archive, p.Person), Role: p.Role,
			HasDetails: len(p.Properties) > 0 || len(p.Notes) > 0,
		})
	}
	for _, assertion := range s.archive.Assertions {
		if assertion != nil && assertion.Subject.Event == id {
			form.Assertions++
		}
	}
	writeJSON(w, http.StatusOK, form)
}

func (s *viewerServer) handleUpdateEvent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.archive.Events[id] == nil {
		writeJSONError(w, http.StatusNotFound, "event not found: "+id)

		return
	}
	var req eventUpdateRequest
	if err := decodeEditRequest(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())

		return
	}
	relPath, err := s.updateEvent(id, &req)
	if err != nil {
		writeEditError(w, err)

		return
	}
	s.finishWrite(w, http.StatusOK, glxlib.EntityTypeEvents, id, relPath, "Edit")
}

// eventFile is the archive file that holds an event, read straight from disk.
// version is a hash of its bytes.
type eventFile struct {
	relPath  string // slash-separated
	data     []byte
	fragment *glxlib.GLXFile
	version  string
}

// findEventFile picks the file that holds the event out of the archive's
// files. It may hold other entities too: an edit leaves those as they are.
func findEventFile(files map[string][]byte, id string) (*eventFile, error) {
	relPath, fragment, data, err := findEntityFile(files, glxlib.EntityTypeEvents, id, ErrSetEntityAmbiguous,
		func(frag *glxlib.GLXFile) bool { return frag.Events[id] != nil })
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)

	return &eventFile{
		relPath: filepath.ToSlash(relPath), data: data, fragment: fragment, version: hex.EncodeToString(sum[:]),
	}, nil
}

// updateEvent applies a form edit to the file that holds the event and returns
// that file's path: re-read it, refuse if it changed since the form was
// loaded, and validate the whole archive with the change in place. It edits
// the YAML itself, as `glx set citation` does, so comments, key order and
// fields the form does not show are kept.
func (s *viewerServer) updateEvent(id string, req *eventUpdateRequest) (string, error) {
	files, err := collectGLXFilesFromDir(s.archivePath)
	if err != nil {
		return "", fmt.Errorf("loading archive: %w", err)
	}
	stored, err := findEventFile(files, id)
	if err != nil {
		return "", err
	}
	if req.Version != stored.version {
		return "", ErrServeChangedOnDisk
	}
	archive, _, err := loadArchiveFromFiles(s.archivePath, files, false)
	if err != nil {
		return "", fmt.Errorf("loading archive: %w", err)
	}

	event := stored.fragment.Events[id]
	updated, err := applyEventEdit(archive, event, req)
	if err != nil {
		return "", err
	}
	partial := &glxlib.GLXFile{Events: map[string]*glxlib.Event{id: updated}}
	if err := runWholeArchiveValidate(archive, partial); err != nil {
		return "", err
	}

	stored.fragment.Events[id] = updated
	serializer := createSerializer(false, "  ")
	data, ok := editEventPreservingLayout(serializer, stored, id, event, req.Participants)
	if !ok {
		if data, err = serializer.SerializeSingleFileBytes(stored.fragment); err != nil {
			return "", fmt.Errorf("serializing event: %w", err)
		}
	}
	ops := []fileOp{{relPath: filepath.FromSlash(stored.relPath), oldData: stored.data, newData: data}}
	if err := preflightFileOps(s.archivePath, ops); err != nil {
		return "", err
	}

	return stored.relPath, executeFileOps(s.archivePath, ops)
}

// applyEventEdit returns a copy of event with the form's changes applied. Only
// a changed field is checked here, so a date recorded as a source wrote it
// does not block an edit to something else.
func applyEventEdit(archive *glxlib.GLXFile, event *glxlib.Event, req *eventUpdateRequest) (*glxlib.Event, error) {
	updated := *event
	if title := strings.TrimSpace(req.Title); title != strings.TrimSpace(event.Title) {
		updated.Title = title
	}
	if typ := strings.TrimSpace(req.Type); typ != event.Type {
		if typ == "" {
			return nil, ErrServeEventTypeRequired
		}
		if err := validateVocabKey(archive, glxlib.VocabEventTypes, typ); err != nil {
			return nil, err
		}
		updated.Type = typ
	}
	if date := strings.TrimSpace(req.Date); date != strings.TrimSpace(string(event.Date)) {
		if err := validateDateFlag("date", date); err != nil {
			return nil, err
		}
		updated.Date = glxlib.DateString(date)
	}
	if place := strings.TrimSpace(req.PlaceID); place != event.PlaceID {
		if err := validateRefExists(archive, glxlib.EntityTypePlaces, place); err != nil {
			return nil, err
		}
		updated.PlaceID = place
	}
	updated.Notes = editedNotes(event.Notes, req.Notes)

	var err error
	updated.Participants, err = editedParticipants(archive, event.Participants, req.Participants)
	if err != nil {
		return nil, err
	}

	return &updated, nil
}

// editedNotes returns the form's notes without blank ones. A note the form
// did not change keeps the surrounding whitespace it was stored with.
func editedNotes(stored glxlib.NoteList, notes []string) glxlib.NoteList {
	var out glxlib.NoteList
	for _, note := range notes {
		note = strings.TrimSpace(note)
		if note == "" {
			continue
		}
		if at := slices.IndexFunc(stored, func(old string) bool { return strings.TrimSpace(old) == note }); at >= 0 {
			note = stored[at]
		}
		out = append(out, note)
	}

	return out
}

// editedParticipants builds the new participant list. A recorded participant
// keeps its properties and notes, and may keep having no role.
func editedParticipants(
	archive *glxlib.GLXFile, stored []glxlib.Participant, edits []eventParticipantEdit,
) ([]glxlib.Participant, error) {
	if len(edits) == 0 {
		return nil, ErrServeEventNoParticipants
	}
	out := make([]glxlib.Participant, 0, len(edits))
	used := make(map[int]bool, len(edits))
	var changed []int // positions in out
	for _, edit := range edits {
		participant := glxlib.Participant{Person: strings.TrimSpace(edit.PersonID)}
		if edit.Index != nil {
			at := *edit.Index
			if at < 0 || at >= len(stored) || used[at] || participant.Person != "" {
				return nil, ErrServeParticipantUnknown
			}
			used[at] = true
			participant = stored[at]
		}
		if role := strings.TrimSpace(edit.Role); edit.Index == nil || role != participant.Role {
			participant.Role = role
			if err := checkParticipant(archive, &participant); err != nil {
				return nil, err
			}
			changed = append(changed, len(out))
		}
		out = append(out, participant)
	}

	// Only a changed row is refused: a repeat already recorded is not this
	// edit's doing.
	for _, at := range changed {
		for i, other := range out {
			if i != at && other.Person == out[at].Person && other.Role == out[at].Role {
				return nil, ErrServeParticipantRepeated
			}
		}
	}

	return out, nil
}

func checkParticipant(archive *glxlib.GLXFile, p *glxlib.Participant) error {
	if p.Person == "" || p.Role == "" {
		return ErrServeParticipantEmpty
	}
	if err := validateRefExists(archive, glxlib.EntityTypePersons, p.Person); err != nil {
		return err
	}

	return validateVocabKey(archive, glxlib.VocabParticipantRoles, p.Role)
}

// editEventPreservingLayout makes the change from old to the event now in
// stored.fragment at the YAML node level and returns the new file bytes. It
// reports ok=false when the file has a shape the node edit does not handle or
// the result does not parse to stored.fragment.
func editEventPreservingLayout(
	serializer *glxlib.DefaultSerializer, stored *eventFile, id string,
	old *glxlib.Event, edits []eventParticipantEdit,
) ([]byte, bool) {
	var doc yaml.Node
	if err := yaml.Unmarshal(stored.data, &doc); err != nil || len(doc.Content) != 1 {
		return nil, false
	}
	node := mappingValue(mappingValue(doc.Content[0], glxlib.EntityTypeEvents.String()), id)
	if node == nil || node.Kind != yaml.MappingNode || node.Style&yaml.FlowStyle != 0 {
		return nil, false
	}

	updated := stored.fragment.Events[id]
	for _, field := range []struct{ key, old, value string }{
		{eventTitleKey, old.Title, updated.Title},
		{eventTypeKey, old.Type, updated.Type},
		{eventDateKey, string(old.Date), string(updated.Date)},
		{eventPlaceKey, old.PlaceID, updated.PlaceID},
	} {
		if field.value != field.old {
			setMappingScalar(node, field.key, field.value)
		}
	}
	if !slices.Equal(old.Notes, updated.Notes) {
		setNotesNode(node, old.Notes, updated.Notes)
	}
	if !editParticipantNodes(node, updated.Participants, edits) {
		return nil, false
	}

	return encodeEditedYAML(serializer, stored.data, &doc, stored.fragment)
}

// setNotesNode replaces the event's notes. An unchanged note keeps its node,
// so its quoting or block style survives. A single note is written as a plain
// string unless the file already holds a list.
func setNotesNode(event *yaml.Node, old, notes glxlib.NoteList) {
	current := mappingValue(event, eventNotesKey)
	isList := current != nil && current.Kind == yaml.SequenceNode
	if len(notes) == 0 || (len(notes) == 1 && !isList) {
		setMappingScalar(event, eventNotesKey, strings.Join(notes, ""))

		return
	}

	recorded := []*yaml.Node{current}
	if isList {
		recorded = current.Content
	}
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: yamlSeqTag}
	for _, note := range notes {
		item := &yaml.Node{Kind: yaml.ScalarNode, Tag: yamlStringTag, Value: note}
		if at := slices.Index(old, note); at >= 0 && at < len(recorded) && recorded[at] != nil {
			item = recorded[at]
		}
		list.Content = append(list.Content, item)
	}

	switch {
	case isList:
		current.Content = list.Content
	case current != nil:
		event.Content[slices.Index(event.Content, current)] = list
	default:
		event.Content = append(event.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: yamlStringTag, Value: eventNotesKey}, list)
	}
}

// editParticipantNodes rebuilds the participants sequence from the nodes of
// the recorded participants kept and new nodes for those added.
func editParticipantNodes(event *yaml.Node, participants []glxlib.Participant, edits []eventParticipantEdit) bool {
	list := mappingValue(event, eventParticipantsKey)
	if list == nil || list.Kind != yaml.SequenceNode {
		return false
	}
	items := make([]*yaml.Node, 0, len(edits))
	for i, edit := range edits {
		item := &yaml.Node{Kind: yaml.MappingNode, Tag: yamlMapTag}
		if edit.Index == nil {
			setMappingScalar(item, participantPersonKey, participants[i].Person)
		} else {
			if *edit.Index >= len(list.Content) || list.Content[*edit.Index].Kind != yaml.MappingNode {
				return false
			}
			item = list.Content[*edit.Index]
		}
		setMappingScalar(item, participantRoleKey, participants[i].Role)
		items = append(items, item)
	}
	list.Content = items

	return true
}

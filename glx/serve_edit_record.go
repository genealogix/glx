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
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	glxlib "github.com/genealogix/glx/go-glx"
)

// This file holds what editing an event and editing a relationship share: both
// are records with a type, notes and participants, stored in any archive file.

// YAML keys the two records have in common.
const (
	recordTypeKey         = "type"
	recordNotesKey        = "notes"
	recordParticipantsKey = "participants"
	participantPersonKey  = "person"
	participantRoleKey    = "role"
)

// participantDTO is one recorded participant. HasDetails reports properties or
// notes (an age, say) that removing the participant would drop.
type participantDTO struct {
	PersonID   string `json:"personId"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	HasDetails bool   `json:"hasDetails"`
}

func (s *viewerServer) participantDTOs(participants []glxlib.Participant) []participantDTO {
	out := make([]participantDTO, 0, len(participants))
	for _, p := range participants {
		out = append(out, participantDTO{
			PersonID: p.Person, Name: personName(s.archive, p.Person), Role: p.Role,
			HasDetails: len(p.Properties) > 0 || len(p.Notes) > 0,
		})
	}

	return out
}

// participantEdit is one participant a record should have after the edit: a
// recorded one, by its position in the stored list, or a new person. The
// position, not the person, identifies it because a person can take part in
// one event twice. A recorded participant left out is removed.
type participantEdit struct {
	Index    *int   `json:"index,omitempty"`
	PersonID string `json:"personId,omitempty"`
	Role     string `json:"role"`
}

// recordFile is the archive file that holds a record, read straight from disk.
// version is a hash of its bytes.
type recordFile struct {
	relPath  string // slash-separated
	data     []byte
	fragment *glxlib.GLXFile
	version  string
}

// findRecordFile picks the file that holds the record out of the archive's
// files. It may hold other entities too: an edit leaves those as they are.
func findRecordFile(
	files map[string][]byte, entityType glxlib.EntityType, id string, has func(*glxlib.GLXFile) bool,
) (*recordFile, error) {
	relPath, fragment, data, err := findEntityFile(files, entityType, id, ErrSetEntityAmbiguous, has)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)

	return &recordFile{
		relPath: filepath.ToSlash(relPath), data: data, fragment: fragment, version: hex.EncodeToString(sum[:]),
	}, nil
}

// readRecordFile is findRecordFile on the archive as it is on disk now.
func (s *viewerServer) readRecordFile(
	entityType glxlib.EntityType, id string, has func(*glxlib.GLXFile) bool,
) (*recordFile, error) {
	files, err := collectGLXFilesFromDir(s.archivePath)
	if err != nil {
		return nil, fmt.Errorf("loading archive: %w", err)
	}

	return findRecordFile(files, entityType, id, has)
}

// loadRecordForUpdate reads the archive afresh and returns it with the file
// that holds the record. It refuses if that file is not the version the form
// was loaded from.
func (s *viewerServer) loadRecordForUpdate(
	entityType glxlib.EntityType, id, version string, has func(*glxlib.GLXFile) bool,
) (*recordFile, *glxlib.GLXFile, error) {
	files, err := collectGLXFilesFromDir(s.archivePath)
	if err != nil {
		return nil, nil, fmt.Errorf("loading archive: %w", err)
	}
	stored, err := findRecordFile(files, entityType, id, has)
	if err != nil {
		return nil, nil, err
	}
	if version != stored.version {
		return nil, nil, ErrServeChangedOnDisk
	}
	archive, _, err := loadArchiveFromFiles(s.archivePath, files, false)
	if err != nil {
		return nil, nil, fmt.Errorf("loading archive: %w", err)
	}

	return stored, archive, nil
}

// fieldChange is a single-valued field before and after the edit.
type fieldChange struct{ key, old, value string }

// recordChange describes an edit for the YAML node level.
type recordChange struct {
	entityType       glxlib.EntityType
	id               string
	fields           []fieldChange
	oldNotes         glxlib.NoteList
	notes            glxlib.NoteList
	participants     []glxlib.Participant
	participantEdits []participantEdit
}

// saveRecord writes the file that holds the record. stored.fragment must
// already hold the edited record. The change is made to the YAML itself, as
// `glx set citation` does, so comments, key order and fields the form does not
// show are kept.
func (s *viewerServer) saveRecord(stored *recordFile, change *recordChange) error {
	serializer := createSerializer(false, "  ")
	data, ok := editRecordPreservingLayout(serializer, stored, change)
	if !ok {
		var err error
		if data, err = serializer.SerializeSingleFileBytes(stored.fragment); err != nil {
			return fmt.Errorf("serializing %s: %w", change.entityType.Singular(), err)
		}
	}
	ops := []fileOp{{relPath: filepath.FromSlash(stored.relPath), oldData: stored.data, newData: data}}
	if err := preflightFileOps(s.archivePath, ops); err != nil {
		return err
	}

	return executeFileOps(s.archivePath, ops)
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
	archive *glxlib.GLXFile, stored []glxlib.Participant, edits []participantEdit,
) ([]glxlib.Participant, error) {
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

// editRecordPreservingLayout makes the change at the YAML node level and
// returns the new file bytes. It reports ok=false when the file has a shape the
// node edit does not handle or the result does not parse to stored.fragment.
func editRecordPreservingLayout(
	serializer *glxlib.DefaultSerializer, stored *recordFile, change *recordChange,
) ([]byte, bool) {
	var doc yaml.Node
	if err := yaml.Unmarshal(stored.data, &doc); err != nil || len(doc.Content) != 1 {
		return nil, false
	}
	node := mappingValue(mappingValue(doc.Content[0], change.entityType.String()), change.id)
	if node == nil || node.Kind != yaml.MappingNode || node.Style&yaml.FlowStyle != 0 {
		return nil, false
	}

	for _, field := range change.fields {
		if field.value != field.old {
			setMappingScalar(node, field.key, field.value)
		}
	}
	if !slices.Equal(change.oldNotes, change.notes) {
		setNotesNode(node, change.oldNotes, change.notes)
	}
	if !editParticipantNodes(node, change.participants, change.participantEdits) {
		return nil, false
	}

	return encodeEditedYAML(serializer, stored.data, &doc, stored.fragment)
}

// setNotesNode replaces the record's notes. An unchanged note keeps its node,
// so its quoting or block style survives. A single note is written as a plain
// string unless the file already holds a list.
func setNotesNode(record *yaml.Node, old, notes glxlib.NoteList) {
	current := mappingValue(record, recordNotesKey)
	isList := current != nil && current.Kind == yaml.SequenceNode
	if len(notes) == 0 || (len(notes) == 1 && !isList) {
		setMappingScalar(record, recordNotesKey, strings.Join(notes, ""))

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
		record.Content[slices.Index(record.Content, current)] = list
	default:
		record.Content = append(record.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: yamlStringTag, Value: recordNotesKey}, list)
	}
}

// editParticipantNodes rebuilds the participants sequence from the nodes of
// the recorded participants kept and new nodes for those added.
func editParticipantNodes(record *yaml.Node, participants []glxlib.Participant, edits []participantEdit) bool {
	list := mappingValue(record, recordParticipantsKey)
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

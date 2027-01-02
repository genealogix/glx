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
	"bytes"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	glxlib "github.com/genealogix/glx/go-glx"
)

// maxReferrersNamed bounds the records a refused removal names.
const maxReferrersNamed = 5

// recordRemoveRequest carries the version the form was loaded with, as an edit
// does.
type recordRemoveRequest struct {
	Version string `json:"version"`
}

// handleRemoveRecord removes an event or a relationship.
func (s *viewerServer) handleRemoveRecord(entityType glxlib.EntityType) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !holdsRecord(s.archive, entityType, id) {
			writeJSONError(w, http.StatusNotFound, entityType.Singular()+" not found: "+id)

			return
		}
		var req recordRemoveRequest
		if err := decodeEditRequest(r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())

			return
		}
		// Built first, because it names the record's people.
		message := s.commitMessage(entityType, id, "Remove")
		relPath, err := s.removeRecord(entityType, id, req.Version)
		if err != nil {
			writeEditError(w, err)

			return
		}
		s.finishSave(w, http.StatusOK, id, func() error { return s.history.commitFile(relPath, message) })
	}
}

func holdsRecord(file *glxlib.GLXFile, entityType glxlib.EntityType, id string) bool {
	if entityType == glxlib.EntityTypeEvents {
		return file.Events[id] != nil
	}

	return file.Relationships[id] != nil
}

// dropRecord deletes the record from file. An emptied map becomes nil, which is
// what a file without that section parses to.
func dropRecord(file *glxlib.GLXFile, entityType glxlib.EntityType, id string) {
	if entityType == glxlib.EntityTypeEvents {
		delete(file.Events, id)
		if len(file.Events) == 0 {
			file.Events = nil
		}

		return
	}
	delete(file.Relationships, id)
	if len(file.Relationships) == 0 {
		file.Relationships = nil
	}
}

// removeRecord takes the record out of the file that holds it, deleting the
// file if nothing else is in it, and returns that file's path. It refuses while
// another record refers to this one, rather than remove that one too or leave
// it pointing at nothing.
func (s *viewerServer) removeRecord(entityType glxlib.EntityType, id, version string) (string, error) {
	stored, archive, err := s.loadRecordForUpdate(entityType, id, version, func(frag *glxlib.GLXFile) bool {
		return holdsRecord(frag, entityType, id)
	})
	if err != nil {
		return "", err
	}
	dropRecord(archive, entityType, id)
	if err := refuseReferenced(archive, entityType, id); err != nil {
		return "", err
	}

	dropRecord(stored.fragment, entityType, id)
	serializer := createSerializer(false, "  ")
	data, ok := removeRecordPreservingLayout(serializer, stored, entityType, id)
	if !ok {
		if data, err = serializer.SerializeSingleFileBytes(stored.fragment); err != nil {
			return "", fmt.Errorf("serializing %s: %w", stored.relPath, err)
		}
	}
	ops := []fileOp{{relPath: filepath.FromSlash(stored.relPath), oldData: stored.data, newData: data}}
	if err := preflightFileOps(s.archivePath, ops); err != nil {
		return "", err
	}

	return stored.relPath, executeFileOps(s.archivePath, ops)
}

// refuseReferenced returns an error naming the records that refer to one
// already dropped from archive. Validation finds them, so a reference in any
// field counts. Its other findings are not this removal's doing.
func refuseReferenced(archive *glxlib.GLXFile, entityType glxlib.EntityType, id string) error {
	archive.InvalidateCache()
	var referrers []string
	for _, finding := range archive.Validate().Errors {
		if finding.TargetType != entityType.String() || finding.TargetID != id {
			continue
		}
		referrer := finding.SourceType.Singular() + " " + finding.SourceID
		if !slices.Contains(referrers, referrer) {
			referrers = append(referrers, referrer)
		}
	}
	if len(referrers) == 0 {
		return nil
	}
	if more := len(referrers) - maxReferrersNamed; more > 0 {
		referrers = append(referrers[:maxReferrersNamed], fmt.Sprintf("and %d more", more))
	}

	return fmt.Errorf("%w: %s", ErrServeRecordReferenced, strings.Join(referrers, ", "))
}

// removeRecordPreservingLayout removes the record at the YAML node level and
// returns the new file bytes, nil when nothing is left in the file. ok=false
// means what it does for editRecordPreservingLayout.
func removeRecordPreservingLayout(
	serializer *glxlib.DefaultSerializer, stored *recordFile, entityType glxlib.EntityType, id string,
) ([]byte, bool) {
	// With Windows line endings the parser takes the next record's comment for
	// this one's. encodeEditedYAML puts the line endings back.
	data := bytes.ReplaceAll(stored.data, []byte("\r\n"), []byte("\n"))
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) != 1 {
		return nil, false
	}
	root := doc.Content[0]
	section := mappingValue(root, entityType.String())
	if mappingValue(section, id) == nil {
		return nil, false
	}
	removeMappingKey(section, id)
	if len(section.Content) == 0 {
		// A comment at the top of the file is attached to its first key.
		first := root.Content[0]
		removeMappingKey(root, entityType.String())
		if len(root.Content) == 0 {
			return nil, true
		}
		if next := root.Content[0]; next != first {
			next.HeadComment = strings.Join(nonEmpty(first.HeadComment, next.HeadComment), "\n\n")
		}
	}

	return encodeEditedYAML(serializer, stored.data, &doc, stored.fragment)
}

func removeMappingKey(mapping *yaml.Node, key string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = slices.Delete(mapping.Content, i, i+2)

			return
		}
	}
}

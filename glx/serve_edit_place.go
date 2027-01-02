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
	"net/http"
	"slices"
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

type placeCreateRequest struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	ParentID string `json:"parentId"`
}

func (s *viewerServer) handleCreatePlace(w http.ResponseWriter, r *http.Request) {
	var req placeCreateRequest
	if err := decodeEditRequest(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())

		return
	}

	opts := &addPlaceOptions{
		Name:          strings.TrimSpace(req.Name),
		Type:          strings.TrimSpace(req.Type),
		Parent:        strings.TrimSpace(req.ParentID),
		RefuseSimilar: true,
	}
	opts.ArchivePath = s.archivePath
	// addPlace checks the name too, but its message names the CLI flag.
	if opts.Name == "" {
		writeEditError(w, ErrServePlaceNameRequired)

		return
	}

	s.finishCreate(w, glxlib.EntityTypePlaces, func(streams *IOStreams) error { return addPlace(streams, opts) })
}

// similarPlace returns the ID of a place in archive that place would repeat, or
// "". That is one with the same name, ignoring case, in the same parent, now or
// at any time. A different type tells two such places apart, as with a town and
// the township around it, but leaving the type out does not.
func similarPlace(archive *glxlib.GLXFile, place *glxlib.Place) string {
	for _, id := range sortedKeys(archive.Places) {
		recorded := archive.Places[id]
		if recorded == nil || !strings.EqualFold(strings.TrimSpace(recorded.Name), place.Name) {
			continue
		}
		if place.Type != "" && place.Type != recorded.Type {
			continue
		}
		parents := recorded.ParentIDs()
		if slices.Contains(parents, place.ParentID) || (place.ParentID == "" && len(parents) == 0) {
			return id
		}
	}

	return ""
}

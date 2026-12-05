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
	"fmt"
	"os"
	"sort"
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

// analyzePlaces loads an archive and reports place quality issues.
func analyzePlaces(path string) error {
	archive, err := loadArchiveForPlaces(path)
	if err != nil {
		return err
	}

	if len(archive.Places) == 0 {
		fmt.Println("No places found in archive.")

		return nil
	}

	analysis := buildPlaceAnalysis(archive)
	printPlaceAnalysis(analysis)

	return nil
}

// loadArchiveForPlaces loads an archive from a path (directory or single file).
func loadArchiveForPlaces(path string) (*glxlib.GLXFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot access path: %w", err)
	}

	if info.IsDir() {
		archive, duplicates, err := LoadArchiveCached(path)
		if err != nil {
			return nil, fmt.Errorf("failed to load archive: %w", err)
		}
		for _, d := range duplicates {
			fmt.Fprintf(os.Stderr, "Warning: %s\n", d)
		}

		return archive, nil
	}

	archive, err := readSingleFileArchive(path, false)
	if err != nil {
		return nil, err
	}

	return archive, nil
}

// placeAnalysis holds the results of place quality analysis.
type placeAnalysis struct {
	Total              int                 `json:"total"`
	Canonical          map[string]string   `json:"canonical"`           // placeID -> canonical path
	Duplicates         map[string][]string `json:"duplicates"`          // normalized name -> list of placeIDs with that name
	DuplicateOriginals map[string]string   `json:"duplicate_originals"` // normalized name -> first original-cased name seen
	MissingCoords      []string            `json:"missing_coordinates"` // placeIDs without coordinates
	MissingType        []string            `json:"missing_type"`        // placeIDs without a type
	NoParent           []string            `json:"no_parent"`           // non-country/region placeIDs without a parent
	DanglingParent     []string            `json:"dangling_parent"`     // placeIDs whose parent doesn't exist
	DanglingParentIDs  map[string]string   `json:"dangling_parent_ids"` // placeID -> missing parent ID
	Unreferenced       []string            `json:"unreferenced"`        // placeIDs not referenced by any event, assertion, or parent
}

// placeRefPropertyKeys are person/assertion properties that reference places.
// Note: born_at and died_at are tracked via event PlaceID fields, not person properties.
var placeRefPropertyKeys = []string{"buried_at", "residence"}

// placeRefProperties is the set form of placeRefPropertyKeys for quick lookup.
var placeRefProperties = map[string]bool{
	"buried_at": true, "residence": true,
}

// topLevelTypes are place types that don't require a parent.
var topLevelTypes = map[string]bool{
	"country": true,
	"region":  true,
}

// buildPlaceAnalysis analyzes all places in the archive.
func buildPlaceAnalysis(archive *glxlib.GLXFile) *placeAnalysis {
	a := &placeAnalysis{
		Canonical:          make(map[string]string),
		Duplicates:         make(map[string][]string),
		DuplicateOriginals: make(map[string]string),
		DanglingParentIDs:  make(map[string]string),
	}

	// Build canonical paths and detect issues
	for _, id := range sortedKeys(archive.Places) {
		place := archive.Places[id]
		if place == nil {
			continue
		}
		a.Total++
		a.Canonical[id] = buildCanonicalPath(id, archive.Places)

		// Track names for duplicate detection (skip empty names)
		rawName := strings.TrimSpace(place.Name)
		if rawName != "" {
			name := strings.ToLower(rawName)
			a.Duplicates[name] = append(a.Duplicates[name], id)
			if _, ok := a.DuplicateOriginals[name]; !ok {
				a.DuplicateOriginals[name] = rawName
			}
		}

		// Missing coordinates
		if place.Latitude == nil || place.Longitude == nil {
			a.MissingCoords = append(a.MissingCoords, id)
		}

		// Missing type
		if place.Type == "" {
			a.MissingType = append(a.MissingType, id)
		}

		// No parent (exclude top-level types)
		if place.EffectiveParentID() == "" && !topLevelTypes[place.Type] {
			a.NoParent = append(a.NoParent, id)
		}

		// Dangling parent (references a parent that doesn't exist or is nil).
		// Every parent of a temporal parent list counts; the first missing
		// one is reported.
		for _, parentID := range place.ParentIDs() {
			if parent, ok := archive.Places[parentID]; !ok || parent == nil {
				a.DanglingParent = append(a.DanglingParent, id)
				a.DanglingParentIDs[id] = parentID

				break
			}
		}
	}

	// Find unreferenced places (skip nil entries)
	referenced := collectReferencedPlaces(archive)
	for id, place := range archive.Places {
		if place == nil {
			continue
		}
		if _, ok := referenced[id]; !ok {
			a.Unreferenced = append(a.Unreferenced, id)
		}
	}

	// Remove non-duplicate names
	for name, ids := range a.Duplicates {
		if len(ids) < 2 {
			delete(a.Duplicates, name)
			delete(a.DuplicateOriginals, name)
		}
	}

	// Sort all slices for deterministic output
	sort.Strings(a.MissingCoords)
	sort.Strings(a.MissingType)
	sort.Strings(a.NoParent)
	sort.Strings(a.DanglingParent)
	sort.Strings(a.Unreferenced)

	return a
}

// buildCanonicalPath builds a full hierarchy path for a place (e.g., "Leeds, Yorkshire, England"),
// following each place's default parent.
func buildCanonicalPath(placeID string, places map[string]*glxlib.Place) string {
	return buildCanonicalPathAt(placeID, "", places)
}

// buildCanonicalPathAt builds the hierarchy path for a place as it stood at
// date, following at each level the parent that applied then (#225). An
// empty date follows the default parents.
func buildCanonicalPathAt(placeID string, date glxlib.DateString, places map[string]*glxlib.Place) string {
	var parts []string
	for _, id := range (&glxlib.GLXFile{Places: places}).PlaceLabelPathAt(placeID, date) {
		if place := places[id]; place != nil {
			if name := strings.TrimSpace(place.Name); name != "" {
				parts = append(parts, name)
			}
		}
	}

	return strings.Join(parts, ", ")
}

// collectReferencedPlaces returns the set of place IDs referenced by events,
// person properties (buried_at, residence, etc.), assertions, or as parents.
func collectReferencedPlaces(archive *glxlib.GLXFile) map[string]struct{} {
	referenced := make(map[string]struct{})

	for _, event := range archive.Events {
		if event != nil && event.PlaceID != "" {
			referenced[event.PlaceID] = struct{}{}
		}
	}

	// Places referenced in person properties (buried_at, residence, etc.)
	for _, person := range archive.Persons {
		if person == nil || person.Properties == nil {
			continue
		}
		for _, key := range placeRefPropertyKeys {
			collectPlaceRefsFromProperty(person.Properties[key], referenced)
		}
	}

	// Places referenced in assertions: as subjects or as values of place-reference properties
	for _, a := range archive.Assertions {
		if a == nil {
			continue
		}
		if a.Subject.Place != "" {
			referenced[a.Subject.Place] = struct{}{}
		}
		if placeRefProperties[a.Property] && a.Value != "" {
			referenced[a.Value] = struct{}{}
		}
	}

	// Places referenced as parents in any period (only if the parent exists
	// and is non-nil)
	for _, place := range archive.Places {
		if place == nil {
			continue
		}
		for _, parentID := range place.ParentIDs() {
			if parent, ok := archive.Places[parentID]; ok && parent != nil {
				referenced[parentID] = struct{}{}
			}
		}
	}

	return referenced
}

// collectPlaceRefsFromProperty extracts place IDs from a property value,
// handling string, structured map ({value: ...}), and temporal list shapes.
func collectPlaceRefsFromProperty(raw any, referenced map[string]struct{}) {
	switch v := raw.(type) {
	case string:
		if v != "" {
			referenced[v] = struct{}{}
		}
	case map[string]any:
		if val, ok := v["value"].(string); ok && val != "" {
			referenced[val] = struct{}{}
		}
	case []any:
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				if val, ok := m["value"].(string); ok && val != "" {
					referenced[val] = struct{}{}
				}
			} else if s, ok := item.(string); ok && s != "" {
				referenced[s] = struct{}{}
			}
		}
	}
}

// printPlaceAnalysis prints the analysis results.
func printPlaceAnalysis(a *placeAnalysis) {
	fmt.Printf("Place analysis: %d places\n", a.Total)

	issues := 0

	// Duplicate names
	if len(a.Duplicates) > 0 {
		issues += len(a.Duplicates)
		fmt.Println("\nDuplicate names (ambiguous):")

		names := make([]string, 0, len(a.Duplicates))
		for name := range a.Duplicates {
			names = append(names, name)
		}
		sort.Strings(names)

		for _, name := range names {
			ids := a.Duplicates[name]
			sort.Strings(ids)
			displayName := a.DuplicateOriginals[name]
			fmt.Printf("  \"%s\" appears %d times:\n", displayName, len(ids))
			for _, id := range ids {
				fmt.Printf("    %s  %s\n", id, a.Canonical[id])
			}
		}
	}

	// Missing coordinates
	if len(a.MissingCoords) > 0 {
		issues += len(a.MissingCoords)
		fmt.Printf("\nMissing coordinates (%d of %d):\n", len(a.MissingCoords), a.Total)
		for _, id := range a.MissingCoords {
			fmt.Printf("  %s  %s\n", id, a.Canonical[id])
		}
	}

	// Missing type
	if len(a.MissingType) > 0 {
		issues += len(a.MissingType)
		fmt.Printf("\nMissing type (%d of %d):\n", len(a.MissingType), a.Total)
		for _, id := range a.MissingType {
			fmt.Printf("  %s  %s\n", id, a.Canonical[id])
		}
	}

	// No parent
	if len(a.NoParent) > 0 {
		issues += len(a.NoParent)
		fmt.Printf("\nNo parent (hierarchy gap):\n")
		for _, id := range a.NoParent {
			fmt.Printf("  %s  %s\n", id, a.Canonical[id])
		}
	}

	// Dangling parent
	if len(a.DanglingParent) > 0 {
		issues += len(a.DanglingParent)
		fmt.Printf("\nDangling parent (references missing place):\n")
		for _, id := range a.DanglingParent {
			fmt.Printf("  %s  %s  (parent: %s)\n", id, a.Canonical[id], a.DanglingParentIDs[id])
		}
	}

	// Unreferenced
	if len(a.Unreferenced) > 0 {
		issues += len(a.Unreferenced)
		fmt.Printf("\nUnreferenced (not used by any event, person property, assertion, or as parent):\n")
		for _, id := range a.Unreferenced {
			fmt.Printf("  %s  %s\n", id, a.Canonical[id])
		}
	}

	if issues == 0 {
		fmt.Println("\nNo issues found.")
	}
}

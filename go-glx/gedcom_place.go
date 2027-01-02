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
	"strconv"
	"strings"
	"unicode/utf8"
)

// PlaceHierarchy represents a parsed place hierarchy
type PlaceHierarchy struct {
	Components []string // From specific to general
	Latitude   *float64 // Latitude coordinate (if provided)
	Longitude  *float64 // Longitude coordinate (if provided)

	// positions is the comma-separated slot each component was read from, which
	// differs from its index when the line leaves slots blank. Nil means that
	// no slot was blank.
	positions []int
}

// nonGeographicPLACSentinels keys trimmed, lower-cased PLAC sentinel
// values to a short reason. Package-level to avoid per-call allocation.
var nonGeographicPLACSentinels = map[string]string{
	"unknown":    "placeholder value",
	"unk":        "placeholder value",
	"?":          "placeholder value",
	"n/a":        "placeholder value",
	"na":         "placeholder value",
	"none":       "placeholder value",
	"no record":  "placeholder value",
	"no records": "placeholder value",
	"unrecorded": "placeholder value",
	"private":    "placeholder value",
	"deceased":   "status, not a place",
	"unmarried":  "marital status, not a place",
	"stillborn":  "life event, not a place",
}

// nonGeographicPLACReason returns a short rejection reason if the
// GEDCOM PLAC value clearly does not describe a geographic location, or
// the empty string if it should be parsed normally. The check is
// conservative — two-or-more non-empty comma components signal a real
// place hierarchy and are accepted unconditionally (e.g. "Unknown
// County, Texas"), so the sentinel and circumstance-phrase heuristics
// only fire on values that collapse to a single non-empty component
// (this covers leading/trailing-comma variants like "Unknown,").
func nonGeographicPLACReason(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}

	var single string
	nonEmpty := 0
	for part := range strings.SplitSeq(trimmed, ",") {
		if p := strings.TrimSpace(part); p != "" {
			nonEmpty++
			single = p
			if nonEmpty > 1 {
				return ""
			}
		}
	}
	if nonEmpty == 0 {
		return ""
	}

	lower := strings.ToLower(single)
	if reason, ok := nonGeographicPLACSentinels[lower]; ok {
		return reason
	}
	if strings.HasPrefix(lower, "died in ") ||
		strings.HasPrefix(lower, "killed in ") ||
		strings.Contains(lower, "childbirth") {
		return "describes circumstance, not place"
	}

	return ""
}

// warnIfNonGeographicPLAC emits an import warning and returns true when
// the PLAC subrecord's value is non-geographic, so the caller can skip
// place creation for that subrecord.
func warnIfNonGeographicPLAC(sub *GEDCOMRecord, conv *ConversionContext) bool {
	reason := nonGeographicPLACReason(sub.Value)
	if reason == "" {
		return false
	}
	conv.addWarning(sub.Line, GedcomTagPlac,
		fmt.Sprintf("PLAC value %q is not a geographic place (%s); ignored", sub.Value, reason))

	return true
}

// parseGEDCOMPlace parses a GEDCOM place string
// Format: "City, County, State, Country" (comma-separated, specific to general)
func parseGEDCOMPlace(placeValue string) *PlaceHierarchy {
	if placeValue == "" {
		return nil
	}

	// Split by comma
	parts := strings.Split(placeValue, ",")
	var components []string
	var positions []int

	for i, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			components = append(components, trimmed)
			positions = append(positions, i)
		}
	}

	if len(components) == 0 {
		return nil
	}

	return &PlaceHierarchy{
		Components: components,
		positions:  positions,
	}
}

// levels returns the level of each component, as inferPlaceType reads them:
// 0 for a town up to 3 for a country, and negative for anything smaller.
//
// Levels count slots from the smallest place, so a blank slot still holds its
// level. Sites at the front of the line (a church, a cemetery) are below the
// town and take no level from it. In a line of more than four other slots the
// last four get the levels. A country known to be divided into states is
// always a country, and the place before it a state when a smaller slot
// precedes that.
func (h *PlaceHierarchy) levels() []int {
	n := len(h.Components)
	if n == 0 {
		return nil
	}
	position := func(i int) int {
		if h.positions == nil {
			return i
		}

		return h.positions[i]
	}

	sites := 0
	for sites < n-1 && sitePlaceTypes[placeTypeFromKeyword(h.Components[sites])] {
		sites++
	}
	base := 0
	if sites > 0 {
		base = position(sites-1) + 1
	}

	slots := position(n-1) - base + 1
	base += max(0, slots-placeTypeLevels)

	levels := make([]int, n)
	for i := range levels {
		levels[i] = position(i) - base
	}

	switch canonicalCountry(h.Components[n-1]) {
	case CensusCountryUnitedStates, CensusCountryCanada:
		levels[n-1] = placeLevelCountry
		if slots > 2 && n > 1 && position(n-2) == position(n-1)-1 {
			levels[n-2] = placeLevelState
		}
	}

	return levels
}

// buildPlaceHierarchy creates GLX Place entities for a place hierarchy
// Returns the ID of the most specific place (leaf)
func buildPlaceHierarchy(hierarchy *PlaceHierarchy, conv *ConversionContext) string {
	if hierarchy == nil || len(hierarchy.Components) == 0 {
		return ""
	}

	var parentID string
	var leafID string

	// Build from general to specific (reverse order)
	levels := hierarchy.levels()
	for i, name := range slices.Backward(hierarchy.Components) {
		// Only the most specific place gets coordinates
		var lat, lon *float64
		if i == 0 {
			lat = hierarchy.Latitude
			lon = hierarchy.Longitude
		}

		// Check if place already exists
		placeID := createOrGetPlace(name, parentID, levels[i], lat, lon, conv)

		if i == 0 {
			// This is the most specific place (leaf)
			leafID = placeID
		}

		// Set as parent for next iteration
		parentID = placeID
	}

	return leafID
}

// createOrGetPlace creates a place or returns existing place ID
func createOrGetPlace(name, parentID string, level int, latitude, longitude *float64, conv *ConversionContext) string {
	// Create a key for deduplication
	key := name
	if parentID != "" {
		key = parentID + ":" + name
	}

	// Check if place already exists
	if existingID, ok := conv.PlaceIDMap[key]; ok {
		// A shorter PLAC line ranks the same place lower: Iowa is the smallest
		// place of "Iowa, USA". The line that ranks it highest says most.
		if place := conv.GLX.Places[existingID]; place != nil && level > conv.placeLevels[existingID] {
			conv.placeLevels[existingID] = level
			place.Type = inferPlaceType(name, level)
		}

		// If we have new coordinates and the existing place doesn't, update it
		if (latitude != nil || longitude != nil) && conv.GLX.Places[existingID] != nil {
			existingPlace := conv.GLX.Places[existingID]
			if existingPlace.Latitude == nil && latitude != nil {
				existingPlace.Latitude = latitude
			}
			if existingPlace.Longitude == nil && longitude != nil {
				existingPlace.Longitude = longitude
			}
		}

		return existingID
	}

	// Create new place
	place := &Place{
		Name:       name,
		Type:       inferPlaceType(name, level),
		Latitude:   latitude,
		Longitude:  longitude,
		Properties: make(map[string]any),
	}

	if parentID != "" {
		place.ParentID = parentID
	}

	placeID := conv.newID(EntityTypePlaces, place)
	conv.GLX.Places[placeID] = place
	conv.PlaceIDMap[key] = placeID
	if conv.placeLevels == nil {
		conv.placeLevels = make(map[string]int)
	}
	conv.placeLevels[placeID] = level
	conv.Stats.PlacesCreated++

	return placeID
}

// placeTypeKeywords maps a GLX place type to the place-name keywords that
// imply it, in the order they are tried. Order matters: the more specific
// institution keywords come first, so that "Lancaster County Asylum" is an
// asylum rather than a county, "Devon County Lunatic Hospital" an asylum
// rather than a hospital, and "Union Poor Farm" a poorhouse rather than a
// farm.
//
// Some standard place types are deliberately absent because their keyword
// is more often part of a settlement name than a description of one:
// "fort" (Fort Worth, Fort Wayne), "port" (Port Arthur, Portsmouth) and
// "hamlet" (Hamlet, North Carolina) would mistype far more places than
// they would type correctly. Those types remain available to set by hand.
var placeTypeKeywords = []struct {
	placeType string
	keywords  []string
}{
	{PlaceTypeCemetery, []string{"cemetery", "graveyard", "burial ground", "churchyard"}},
	{PlaceTypeAsylum, []string{"asylum", "lunatic hospital", "lunatic asylum"}},
	{PlaceTypeWorkhouse, []string{"workhouse", "work house"}},
	{PlaceTypePoorhouse, []string{"poorhouse", "poor house", "almshouse", "alms house", "poor farm"}},
	{PlaceTypeHospital, []string{"hospital", "infirmary"}},
	{PlaceTypeChurch, []string{"church", "cathedral", "chapel", "kirche"}},
	{PlaceTypePrison, []string{"prison", "penitentiary", "gaol", "jail"}},
	{PlaceTypeSchool, []string{"school", "schoolhouse"}},
	{PlaceTypeMilitaryBase, []string{"military base", "army base", "naval base", "naval station", "air force base", "air base", "barracks"}},
	{PlaceTypePlantation, []string{"plantation"}},
	{PlaceTypeReservation, []string{"reservation"}},
	{PlaceTypeEstate, []string{"estate"}},
	{PlaceTypeFarm, []string{"farm"}},
	{PlaceTypeVillage, []string{"village", "dorf"}},
	{PlaceTypeCounty, []string{"county"}},
	{PlaceTypeTerritory, []string{"territory", "territories"}},
	{PlaceTypeState, []string{"province", "state"}},
}

// isPlaceNameWordByte reports whether b can be part of a place-name word.
// Bytes outside ASCII (utf8.RuneSelf and above) are treated as word bytes so
// that a keyword never matches inside a word whose neighboring letter is
// multi-byte, such as "dorf" inside "Düsseldorf".
func isPlaceNameWordByte(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z',
		b >= 'A' && b <= 'Z',
		b >= '0' && b <= '9',
		b == '_',
		b >= utf8.RuneSelf:
		return true
	default:
		return false
	}
}

// containsPlaceKeyword reports whether nameLower contains keyword as a whole
// word. Substring matching is not good enough here: "farm" would match
// "Farmington", and "state" would match "Estate".
func containsPlaceKeyword(nameLower, keyword string) bool {
	for offset := 0; offset <= len(nameLower)-len(keyword); {
		idx := strings.Index(nameLower[offset:], keyword)
		if idx < 0 {
			return false
		}

		start := offset + idx
		end := start + len(keyword)
		beforeOK := start == 0 || !isPlaceNameWordByte(nameLower[start-1])
		afterOK := end == len(nameLower) || !isPlaceNameWordByte(nameLower[end])
		if beforeOK && afterOK {
			return true
		}

		offset = start + 1
	}

	return false
}

// The levels of a place hierarchy that inferPlaceType can name.
const (
	placeLevelCity = iota
	placeLevelCounty
	placeLevelState
	placeLevelCountry

	placeTypeLevels // how many there are
)

// sitePlaceTypes are the keyword types that name a building or a piece of
// land inside a town, rather than a town or anything larger.
var sitePlaceTypes = map[string]bool{
	PlaceTypeCemetery:     true,
	PlaceTypeAsylum:       true,
	PlaceTypeWorkhouse:    true,
	PlaceTypePoorhouse:    true,
	PlaceTypeHospital:     true,
	PlaceTypeChurch:       true,
	PlaceTypePrison:       true,
	PlaceTypeSchool:       true,
	PlaceTypeMilitaryBase: true,
	PlaceTypePlantation:   true,
	PlaceTypeEstate:       true,
	PlaceTypeFarm:         true,
}

// placeTypeFromKeyword returns the type a place name states by keyword, or the
// empty string when it states none.
func placeTypeFromKeyword(name string) string {
	nameLower := strings.ToLower(name)
	for _, entry := range placeTypeKeywords {
		for _, keyword := range entry.keywords {
			if containsPlaceKeyword(nameLower, keyword) {
				return entry.placeType
			}
		}
	}

	return ""
}

// inferPlaceType infers the place type from name and position in hierarchy.
// Level 0 is the smallest place, and a negative level is one below it.
func inferPlaceType(name string, level int) string {
	if placeType := placeTypeFromKeyword(name); placeType != "" {
		return placeType
	}

	// Infer from position in hierarchy
	// Typical order: City, County, State, Country
	switch level {
	case placeLevelCity:
		// Most specific - likely city or town
		return PlaceTypeCity
	case placeLevelCounty:
		// Second level - likely county
		return PlaceTypeCounty
	case placeLevelState:
		// Third level - likely state/province
		return PlaceTypeState
	case placeLevelCountry:
		// Fourth level - likely country
		return PlaceTypeCountry
	default:
		return PlaceTypeLocality
	}
}

// extractPlaceCoordinates extracts latitude and longitude from PLAC subrecords
// GEDCOM format:
//
//	2 MAP
//	3 LATI N12.345678  (or S12.345678)
//	3 LONG W123.456789 (or E123.456789)
func extractPlaceCoordinates(placeRecord *GEDCOMRecord) (latitude, longitude *float64) {
	for _, sub := range placeRecord.SubRecords {
		if sub.Tag == GedcomTagMap {
			// MAP contains LATI and LONG
			for _, mapSub := range sub.SubRecords {
				switch mapSub.Tag {
				case GedcomTagLati:
					if lat := parseCoordinate(mapSub.Value); lat != nil {
						latitude = lat
					}
				case GedcomTagLong:
					if lon := parseCoordinate(mapSub.Value); lon != nil {
						longitude = lon
					}
				}
			}
		}
	}

	return latitude, longitude
}

// parseCoordinate parses GEDCOM coordinate format
// Format: N12.345678 or S12.345678 (latitude)
//
//	E123.456789 or W123.456789 (longitude)
func parseCoordinate(value string) *float64 {
	if value == "" {
		return nil
	}

	// Get direction (first character)
	direction := value[0]
	numStr := value[1:]

	// Parse the number
	num, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return nil
	}

	// Apply sign based on direction
	// N (north) and E (east) are positive
	// S (south) and W (west) are negative
	if direction == 'S' || direction == 'W' {
		num = -num
	}

	return &num
}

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
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

// lifeEventText renders the date and place of a person's own event, with a note
// when the date is only asserted (#1620) and the "(?)" marker when the event is
// doubtful (#1457). It returns "" when the event is nil or has neither.
func lifeEventText(e *glxlib.LifeEvent, archive *glxlib.GLXFile) string {
	if e == nil {
		return ""
	}
	text := datePlaceText(string(e.Date), e.Event.PlaceID, archive)
	if text == "" {
		return ""
	}
	if note := assertedDateNote(e.DateClaim); note != "" {
		text += " [" + note + "]"
	}
	if e.Uncertain() {
		text += " " + glxlib.UncertainMarker
	}

	return text
}

// datePlaceText joins a readable date and a place name, either of which may be
// missing.
func datePlaceText(date, placeID string, archive *glxlib.GLXFile) string {
	date, place := formatReadableDate(date), resolvePlaceName(placeID, archive)
	if date == "" || place == "" {
		return date + place
	}

	return date + ", " + place
}

// assertedDateNote says that an event's date comes from an assertion and not
// from the event, with the assertion's status or confidence: "asserted date,
// probable". It returns "" for a nil claim.
func assertedDateNote(claim *glxlib.Assertion) string {
	const note = "asserted date"
	switch {
	case claim == nil:
		return ""
	case strings.TrimSpace(claim.Status) != "":
		return note + ", " + strings.TrimSpace(claim.Status)
	case strings.TrimSpace(claim.Confidence) != "":
		return note + ", " + strings.TrimSpace(claim.Confidence) + " confidence"
	default:
		return note
	}
}

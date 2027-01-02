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
	"maps"
	"strconv"
	"strings"
	"time"

	glxlib "github.com/genealogix/glx/go-glx"
)

// This file edits the person properties that can change over time and that the
// form shows as rows of a value and a date: occupation and residence.

// Keys of one entry of a temporal property.
const (
	datedValueKey = "value"
	datedDateKey  = "date"
)

type datedValueDTO struct {
	Value string `json:"value"`
	Date  string `json:"date"`
}

// datedValuesDTO is a property as the form shows it. Editable is false when it
// is stored in a shape the rows cannot show in full.
type datedValuesDTO struct {
	Values   []datedValueDTO `json:"values"`
	Editable bool            `json:"editable"`
}

// datedValueEdit is one row the property should have after the edit: a recorded
// one, by its position in the stored list, or a new one. A recorded row left
// out is removed.
type datedValueEdit struct {
	Index *int   `json:"index,omitempty"`
	Value string `json:"value"`
	Date  string `json:"date"`
}

func datedValuesForm(raw any) datedValuesDTO {
	entries, editable := datedEntries(raw)
	form := datedValuesDTO{Values: make([]datedValueDTO, 0, len(entries)), Editable: editable}
	for _, entry := range entries {
		form.Values = append(form.Values, datedValueOf(entry))
	}

	return form
}

// datedEntries reads the three ways a temporal property is stored, a plain
// value, one {value, date} object or a list of them, into a list of objects.
// It reports false for anything else. The objects may be the stored ones, so
// they must not be changed in place.
func datedEntries(raw any) ([]map[string]any, bool) {
	var items []any
	switch stored := raw.(type) {
	case nil:
		return nil, true
	case []any:
		items = stored
	case map[string]any:
		items = []any{stored}
	default:
		items = []any{map[string]any{datedValueKey: stored}}
	}

	entries := make([]map[string]any, 0, len(items))
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, false
		}
		if _, ok := scalarText(entry[datedValueKey]); !ok {
			return nil, false
		}
		if date, dated := entry[datedDateKey]; dated {
			if _, ok := scalarText(date); !ok {
				return nil, false
			}
		}
		entries = append(entries, entry)
	}

	return entries, true
}

func datedValueOf(entry map[string]any) datedValueDTO {
	value, _ := scalarText(entry[datedValueKey])
	date, _ := scalarText(entry[datedDateKey])

	return datedValueDTO{Value: value, Date: date}
}

// scalarText is the text of a YAML scalar. An unquoted year or day is not a
// string once parsed.
func scalarText(raw any) (string, bool) {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v), true
	case int:
		return strconv.Itoa(v), true
	case time.Time:
		return v.Format(time.DateOnly), true
	default:
		return "", false
	}
}

// withDaysAsText returns value with every unquoted day, which YAML reads as a
// time, as the text it was written as. Saved as a time, 1860-05-01 would become
// 1860-05-01T00:00:00Z.
func withDaysAsText(value any) any {
	switch v := value.(type) {
	case time.Time:
		if hour, minute, second := v.Clock(); hour+minute+second == 0 {
			return v.Format(time.DateOnly)
		}
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = withDaysAsText(item)
		}

		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = withDaysAsText(item)
		}

		return out
	}

	return value
}

// editedDatedValues returns the property with the form's rows applied, nil when
// none is left. Only a changed row is checked, and a recorded one keeps what
// the form does not show. checkValue checks a changed value.
func editedDatedValues(raw any, edits []datedValueEdit, checkValue func(string) error) (any, error) {
	stored, editable := datedEntries(raw)
	if !editable {
		return nil, ErrServeValuesNotEditable
	}

	out := make([]any, 0, len(edits))
	used := make(map[int]bool, len(edits))
	changed := false
	for _, edit := range edits {
		row := datedValueDTO{Value: strings.TrimSpace(edit.Value), Date: strings.TrimSpace(edit.Date)}
		entry := map[string]any{}
		var recorded datedValueDTO
		if edit.Index != nil {
			at := *edit.Index
			if at < 0 || at >= len(stored) || used[at] {
				return nil, ErrServeValueUnknown
			}
			used[at] = true
			changed = changed || at != len(out)
			entry = stored[at]
			recorded = datedValueOf(entry)
		} else if row == recorded {
			continue // an added row left blank
		}
		if row != recorded {
			changed = true
			var err error
			if entry, err = editedDatedEntry(entry, recorded, row, checkValue); err != nil {
				return nil, err
			}
		}
		out = append(out, entry)
	}

	if !changed && len(out) == len(stored) {
		return raw, nil
	}

	return compactDatedValues(raw, out), nil
}

func editedDatedEntry(
	entry map[string]any, recorded, row datedValueDTO, checkValue func(string) error,
) (map[string]any, error) {
	entry = maps.Clone(entry)
	if row.Value == "" {
		return nil, ErrServeValueRequired
	}
	if row.Value != recorded.Value {
		if err := checkValue(row.Value); err != nil {
			return nil, err
		}
		entry[datedValueKey] = row.Value
	}
	if row.Date != recorded.Date {
		if err := validateDateFlag("date", row.Date); err != nil {
			return nil, err
		}
		if row.Date == "" {
			delete(entry, datedDateKey)
		} else {
			entry[datedDateKey] = row.Date
		}
	}

	return entry, nil
}

// compactDatedValues writes a single entry without a list, and without an
// object when it is only a value, unless the archive already had a list.
func compactDatedValues(raw any, entries []any) any {
	if len(entries) == 0 {
		return nil
	}
	if _, wasList := raw.([]any); wasList || len(entries) > 1 {
		return entries
	}
	if entry, ok := entries[0].(map[string]any); ok && len(entry) == 1 {
		return entry[datedValueKey]
	}

	return entries[0]
}

// applyDatedValueEdits applies the form's occupation and residence rows to
// props. A property the request leaves out is not changed.
func applyDatedValueEdits(archive *glxlib.GLXFile, props map[string]any, req *personUpdateRequest) error {
	for _, field := range []struct {
		key        string
		edits      *[]datedValueEdit
		checkValue func(string) error
	}{
		{glxlib.PersonPropertyOccupation, req.Occupation, func(string) error { return nil }},
		{glxlib.PersonPropertyResidence, req.Residence, func(placeID string) error {
			return validateRefExists(archive, glxlib.EntityTypePlaces, placeID)
		}},
	} {
		if field.edits == nil {
			continue
		}
		edited, err := editedDatedValues(props[field.key], *field.edits, field.checkValue)
		if err != nil {
			return fmt.Errorf("%s: %w", field.key, err)
		}
		if edited == nil {
			delete(props, field.key)
		} else {
			props[field.key] = edited
		}
	}

	return nil
}

// personFactDTO is one occupation or residence as the profile shows it.
type personFactDTO struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Date  string `json:"date,omitempty"`
}

func (s *viewerServer) personFacts(person *glxlib.Person) []personFactDTO {
	facts := []personFactDTO{}
	for _, property := range []struct{ key, label string }{
		{glxlib.PersonPropertyOccupation, "Occupation"},
		{glxlib.PersonPropertyResidence, "Residence"},
	} {
		raw := person.Properties[property.key]
		entries, ok := datedEntries(raw)
		if !ok {
			facts = append(facts, personFactDTO{Label: property.label, Value: glxlib.FormatPropertyValue(raw)})

			continue
		}
		for _, entry := range entries {
			fact := datedValueOf(entry)
			if property.key == glxlib.PersonPropertyResidence && s.archive.Places[fact.Value] != nil {
				fact.Value = s.placeLabel(fact.Value)
			}
			facts = append(facts, personFactDTO{Label: property.label, Value: fact.Value, Date: fact.Date})
		}
	}

	return facts
}

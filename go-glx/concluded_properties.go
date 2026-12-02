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
	"maps"
	"math"
	"sort"
	"strings"
)

// ConcludedProperty is a person property the person record does not carry,
// concluded from proven or probable assertions about the person (#1511).
// `glx add assertion --subject-person` is the one CLI route to record, say,
// an occupation on a person who already exists, so without this the value
// would reach no human-facing output.
type ConcludedProperty struct {
	Property string     `json:"property"`
	Value    string     `json:"value"`
	Date     DateString `json:"date,omitempty"`
	// Status is the resolved status of the value's assertions: proven or
	// probable (see ResolveProofStatus).
	Status       string   `json:"status"`
	AssertionIDs []string `json:"assertion_ids"`
}

// ConcludedPersonProperties returns the values that proven or probable
// assertions give the person for properties the person record does not carry,
// in property, date and value order.
//
// A property is left out when the person already carries it, when it is a
// legacy vital property (born_on, died_at and the like, which belong to
// events), or when it is not temporal and its assertions conclude more than
// one value: two rival answers are a conflict for evidence and proof to show,
// not a value to display. A value supported only by speculative, disputed or
// disproven assertions is not concluded.
func ConcludedPersonProperties(archive *GLXFile, personID string) []ConcludedProperty {
	if archive == nil {
		return nil
	}
	person := archive.Persons[personID]
	if person == nil {
		return nil
	}

	type valueKey struct {
		property, value string
		date            DateString
	}
	claims := make(map[valueKey][]*Assertion)
	ids := make(map[*Assertion]string)
	for _, id := range sortedKeys(archive.Assertions) {
		a := archive.Assertions[id]
		if a == nil || a.Subject.Person != personID || a.Participant != nil || a.Property == "" || strings.TrimSpace(a.Value) == "" {
			continue
		}
		if _, carried := person.Properties[a.Property]; carried {
			continue
		}
		if kind, _ := legacyVitalProperty(a.Property); kind != "" {
			continue
		}
		key := valueKey{property: a.Property, value: strings.TrimSpace(a.Value), date: a.Date}
		claims[key] = append(claims[key], a)
		ids[a] = id
	}

	byProperty := make(map[string][]ConcludedProperty)
	for key, assertions := range claims {
		status := ResolveProofStatus(assertions)
		if status != ProofStatusProven && status != ProofStatusProbable {
			continue
		}
		concluded := ConcludedProperty{Property: key.property, Value: key.value, Date: key.date, Status: status}
		for _, a := range assertions {
			concluded.AssertionIDs = append(concluded.AssertionIDs, ids[a])
		}
		sort.Strings(concluded.AssertionIDs)
		byProperty[key.property] = append(byProperty[key.property], concluded)
	}

	properties := make([]string, 0, len(byProperty))
	for property := range byProperty {
		properties = append(properties, property)
	}
	sort.Strings(properties)
	var out []ConcludedProperty
	for _, property := range properties {
		values := byProperty[property]
		if len(values) > 1 && !IsTemporalProperty(archive.PersonProperties[property]) {
			continue
		}
		sort.Slice(values, func(i, j int) bool {
			if a, b := concludedDateKey(values[i].Date), concludedDateKey(values[j].Date); a != b {
				return a < b
			}

			return values[i].Value < values[j].Value
		})
		out = append(out, values...)
	}

	return out
}

// concludedDateKey orders concluded values chronologically: undated first,
// then by the first day the date can denote.
func concludedDateKey(date DateString) int {
	d, err := date.Parse()
	if err != nil || date == "" {
		return math.MinInt
	}
	if b := d.ChronologyBounds(0); b.Known {
		return b.Outer.Start
	}

	return math.MinInt
}

// WithConcludedPersonProperties returns a copy of the archive in which every
// person also carries the properties ConcludedPersonProperties concludes for
// them, so that output built from person records (a GEDCOM export, a published
// site) shows them. The archive passed in is not modified; persons that gain
// nothing are shared with it. A single value without a date is stored as a
// plain value, anything else as a temporal list of value/date entries.
func WithConcludedPersonProperties(archive *GLXFile) *GLXFile {
	if archive == nil {
		return nil
	}
	out := *archive
	out.Persons = maps.Clone(archive.Persons)
	for _, personID := range sortedKeys(archive.Persons) {
		concluded := ConcludedPersonProperties(archive, personID)
		if len(concluded) == 0 {
			continue
		}
		person := *archive.Persons[personID]
		person.Properties = maps.Clone(person.Properties)
		if person.Properties == nil {
			person.Properties = make(map[string]any)
		}
		for property, values := range concludedByProperty(concluded) {
			person.Properties[property] = concludedPropertyValue(values)
		}
		out.Persons[personID] = &person
	}

	return &out
}

// concludedByProperty groups concluded values by property.
func concludedByProperty(concluded []ConcludedProperty) map[string][]ConcludedProperty {
	grouped := make(map[string][]ConcludedProperty)
	for _, c := range concluded {
		grouped[c.Property] = append(grouped[c.Property], c)
	}

	return grouped
}

// concludedPropertyValue renders concluded values in the shape person
// properties take: a plain value, or a temporal list.
func concludedPropertyValue(values []ConcludedProperty) any {
	if len(values) == 1 && values[0].Date == "" {
		return values[0].Value
	}
	list := make([]any, 0, len(values))
	for _, v := range values {
		entry := map[string]any{temporalValueField: v.Value}
		if v.Date != "" {
			entry[temporalDateField] = string(v.Date)
		}
		list = append(list, entry)
	}

	return list
}

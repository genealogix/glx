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
	"maps"
	"reflect"
	"slices"
	"strings"
)

// MergeReferenceChange describes a typed reference affected by a person merge.
// Action is rewritten, cleared, pruned, or removed-assertion. OldValue retains
// whole pruned structured/temporal entries; NewValue is nil for deletions.
// Values are detached, transient preview data, not archive history records.
type MergeReferenceChange struct {
	EntityType EntityType
	ID         string
	Path       string
	TargetType EntityType
	Action     string
	OldValue   any
	NewValue   any
}

const mergeReferencePruned = "pruned"

type mergeEntity struct {
	kind                   EntityType
	id                     string
	value                  reflect.Value
	definitions            map[string]*PropertyDefinition
	participantDefinitions map[string]*PropertyDefinition
}

func cloneMergeArchive(archive *GLXFile) *GLXFile {
	view := *archive
	view.validation = nil
	cloned, _ := reflect.TypeAssert[*GLXFile](cloneMergeValue(reflect.ValueOf(&view)))

	return cloned
}

// Preserve concrete SDK value types, including TemporalValue and integer
// scalars. A serialization roundtrip would retype custom YAML values.
func cloneMergeValue(value reflect.Value) reflect.Value {
	if !value.IsValid() {
		return value
	}
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.New(value.Type()).Elem()
		if value.Kind() == reflect.Pointer {
			out.Set(reflect.New(value.Type().Elem()))
			out.Elem().Set(cloneMergeValue(value.Elem()))
		} else {
			out.Set(cloneMergeValue(value.Elem()))
		}

		return out
	case reflect.Map:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.MakeMapWithSize(value.Type(), value.Len())
		for key, item := range value.Seq2() {
			out.SetMapIndex(key, cloneMergeValue(item))
		}

		return out
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for i := range value.Len() {
			out.Index(i).Set(cloneMergeValue(value.Index(i)))
		}

		return out
	case reflect.Struct:
		out := reflect.New(value.Type()).Elem()
		out.Set(value)
		for i := range value.NumField() {
			if value.Type().Field(i).IsExported() {
				out.Field(i).Set(cloneMergeValue(value.Field(i)))
			}
		}

		return out
	default:
		return value
	}
}

func mergePropertyVocabulary(archive *GLXFile, kind EntityType) map[string]*PropertyDefinition {
	switch kind {
	case EntityTypePersons:
		return archive.PersonProperties
	case EntityTypeEvents:
		return archive.EventProperties
	case EntityTypeRelationships:
		return archive.RelationshipProperties
	case EntityTypePlaces:
		return archive.PlaceProperties
	case EntityTypeSources:
		return archive.SourceProperties
	case EntityTypeCitations:
		return archive.CitationProperties
	case EntityTypeRepositories:
		return archive.RepositoryProperties
	case EntityTypeMedia:
		return archive.MediaProperties
	default:
		return nil // ResearchLog and Study properties are opaque metadata.
	}
}

// Only actual entity collections participate in entity-reference validation.
// Vocabulary maps and metadata are deliberately excluded.
func mergeEntityCollection(archive *GLXFile, kind EntityType) reflect.Value {
	switch kind {
	case EntityTypePersons:
		return reflect.ValueOf(archive.Persons)
	case EntityTypeEvents:
		return reflect.ValueOf(archive.Events)
	case EntityTypeRelationships:
		return reflect.ValueOf(archive.Relationships)
	case EntityTypePlaces:
		return reflect.ValueOf(archive.Places)
	case EntityTypeSources:
		return reflect.ValueOf(archive.Sources)
	case EntityTypeCitations:
		return reflect.ValueOf(archive.Citations)
	case EntityTypeRepositories:
		return reflect.ValueOf(archive.Repositories)
	case EntityTypeAssertions:
		return reflect.ValueOf(archive.Assertions)
	case EntityTypeMedia:
		return reflect.ValueOf(archive.Media)
	case EntityTypeResearchLogs:
		return reflect.ValueOf(archive.ResearchLogs)
	case EntityTypeStudies:
		return reflect.ValueOf(archive.Studies)
	default:
		return reflect.Value{}
	}
}

func forMergeEntities(archive, prepared *GLXFile, visit func(mergeEntity)) {
	for _, kind := range []EntityType{
		EntityTypePersons, EntityTypeEvents, EntityTypeRelationships,
		EntityTypePlaces, EntityTypeSources, EntityTypeCitations, EntityTypeRepositories,
		EntityTypeAssertions, EntityTypeMedia, EntityTypeResearchLogs, EntityTypeStudies,
	} {
		collection := mergeEntityCollection(archive, kind)
		keys := collection.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) })
		for _, key := range keys {
			value := collection.MapIndex(key)
			if value.IsNil() {
				continue
			}
			definitions := mergePropertyVocabulary(prepared, kind)
			participantDefinitions := definitions
			if kind == EntityTypeAssertions {
				a, _ := reflect.TypeAssert[*Assertion](value)
				definitions = mergePropertyVocabulary(prepared, a.Subject.Type())
				// Participant properties follow the subject, as the
				// validator reads them (#1225): relationship_properties
				// for a relationship subject, event_properties otherwise.
				participantDefinitions = prepared.EventProperties
				if a.Subject.Type() == EntityTypeRelationships {
					participantDefinitions = prepared.RelationshipProperties
				}
			}
			visit(mergeEntity{kind, key.String(), value.Elem(), definitions, participantDefinitions})
		}
	}
}

// Walk structural reference tags and EntityRef fields. Property maps and
// ordinary strings are handled separately with vocabulary semantics.
func walkMergeStructural(value reflect.Value, path string, visit func(EntityType, string, reflect.Value)) {
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return
		}
		walkMergeStructural(value.Elem(), path, visit)

		return
	}
	if value.Kind() == reflect.Slice {
		for i := range value.Len() {
			walkMergeStructural(value.Index(i), fmt.Sprintf("%s[%d]", path, i), visit)
		}

		return
	}
	if value.Kind() != reflect.Struct {
		return
	}
	for i := range value.NumField() {
		field := value.Type().Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if name == "" || name == "-" {
			continue
		}
		fieldPath := name
		if path != "" {
			fieldPath = path + "." + name
		}
		fieldValue := value.Field(i)
		target := EntityType(field.Tag.Get("refType"))
		if value.Type() == reflect.TypeFor[EntityRef]() {
			target = EntityType(name + "s")
		}
		if target == "" {
			walkMergeStructural(fieldValue, fieldPath, visit)

			continue
		}
		if fieldValue.Kind() == reflect.String {
			if fieldValue.String() != "" {
				visit(target, fieldPath, fieldValue)
			}
		} else if fieldValue.Kind() == reflect.Slice {
			for j := range fieldValue.Len() {
				visit(target, fmt.Sprintf("%s[%d]", fieldPath, j), fieldValue.Index(j))
			}
		}
	}
}

func mergePropertyMap(value reflect.Value) map[string]any {
	properties, _ := reflect.TypeAssert[map[string]any](value)

	return properties
}

func walkMergeProperties(entity mergeEntity, visit func(map[string]any, string, map[string]*PropertyDefinition)) {
	value := entity.value
	if properties := value.FieldByName("Properties"); properties.IsValid() {
		visit(mergePropertyMap(properties), "properties", entity.definitions)
	}
	if participants := value.FieldByName("Participants"); participants.IsValid() {
		for i := range participants.Len() {
			visit(mergePropertyMap(participants.Index(i).FieldByName("Properties")),
				fmt.Sprintf("participants[%d].properties", i), entity.participantDefinitions)
		}
	}
	if participant := value.FieldByName("Participant"); participant.IsValid() && !participant.IsNil() {
		visit(mergePropertyMap(participant.Elem().FieldByName("Properties")), "participant.properties", entity.participantDefinitions)
	}
}

// walkMergeTypedReferences visits declared reference occurrences without
// modifying any map, slice or wrapper, including identity/no-op references.
func walkMergeTypedReferences(entity mergeEntity, visit func(EntityType, string, string, any)) {
	walkMergeProperties(entity, func(properties map[string]any, prefix string, definitions map[string]*PropertyDefinition) {
		for _, key := range slices.Sorted(maps.Keys(properties)) {
			definition := definitions[key]
			if definition == nil || definition.ReferenceType == "" || properties[key] == nil {
				continue
			}
			walkMergePropertyReferences(reflect.ValueOf(properties[key]), prefix+"."+key, func(id, path string, original any) {
				visit(EntityType(definition.ReferenceType), id, path, original)
			})
		}
	})
}

func walkMergePropertyReferences(value reflect.Value, path string, visit func(string, string, any)) {
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !value.IsNil() {
			walkMergePropertyReferences(value.Elem(), path, visit)
		}
	case reflect.Slice:
		for i := range value.Len() {
			walkMergePropertyReferences(value.Index(i), fmt.Sprintf("%s[%d]", path, i), visit)
		}
	default:
		reference := mergeReferenceValue(value)
		if reference.IsValid() && reference.Kind() == reflect.String {
			visit(reference.String(), path, value.Interface())
		}
	}
}

// Edit only the reference-bearing value of an occurrence. Pruning its value
// removes the complete occurrence, including dates/fields, not just one key.
func editMergeProperty(value reflect.Value, path string, edit func(string, string, any) (string, bool)) (reflect.Value, bool) {
	if value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return value, false
		}
		next, remove := editMergeProperty(value.Elem(), path, edit)
		if remove {
			return value, true
		}
		out := reflect.New(value.Type()).Elem()
		if value.Kind() == reflect.Pointer {
			out.Set(reflect.New(value.Type().Elem()))
			out.Elem().Set(next)
		} else {
			out.Set(next)
		}

		return out, false
	}
	if value.Kind() == reflect.Slice {
		out := reflect.MakeSlice(value.Type(), 0, value.Len())
		for i := range value.Len() {
			next, remove := editMergeProperty(value.Index(i), fmt.Sprintf("%s[%d]", path, i), edit)
			if !remove {
				out = reflect.Append(out, next)
			}
		}

		return out, value.Len() > 0 && out.Len() == 0
	}
	reference := mergeReferenceValue(value)
	if !reference.IsValid() || reference.Kind() != reflect.String {
		return value, false
	}
	replacement, remove := edit(reference.String(), path, value.Interface())
	if remove {
		return value, true
	}
	if replacement == reference.String() {
		return value, false
	}
	out := cloneMergeValue(value)
	switch out.Kind() {
	case reflect.Map:
		key := reflect.ValueOf("value").Convert(out.Type().Key())
		out.SetMapIndex(key, replaceMergeReferenceString(value.MapIndex(key), replacement))
	case reflect.Struct:
		out.FieldByName("Value").Set(replaceMergeReferenceString(value.FieldByName("Value"), replacement))
	default:
		out = reflect.New(value.Type()).Elem()
		out.SetString(replacement)
	}

	return out, false
}

// Retain named-string and interface/pointer element types in SDK maps.
func replaceMergeReferenceString(value reflect.Value, replacement string) reflect.Value {
	out := reflect.New(value.Type()).Elem()
	switch value.Kind() {
	case reflect.Interface:
		out.Set(replaceMergeReferenceString(value.Elem(), replacement))
	case reflect.Pointer:
		out.Set(reflect.New(value.Type().Elem()))
		out.Elem().Set(replaceMergeReferenceString(value.Elem(), replacement))
	default:
		out.SetString(replacement)
	}

	return out
}

func mergeReferenceValue(value reflect.Value) reflect.Value {
	reference := value
	if value.Kind() == reflect.Map && value.Type().Key().Kind() == reflect.String {
		reference = value.MapIndex(reflect.ValueOf("value").Convert(value.Type().Key()))
	} else if value.Type() == reflect.TypeFor[TemporalValue]() {
		reference = value.FieldByName("Value")
	}
	for reference.IsValid() && (reference.Kind() == reflect.Interface || reference.Kind() == reflect.Pointer) {
		if reference.IsNil() {
			return reflect.Value{}
		}
		reference = reference.Elem()
	}

	return reference
}

func editMergeProperties(entity mergeEntity, edit func(EntityType, string, string, any) (string, bool)) {
	walkMergeProperties(entity, func(properties map[string]any, prefix string, definitions map[string]*PropertyDefinition) {
		keys := make([]string, 0, len(properties))
		for key := range properties {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			definition := definitions[key]
			if definition == nil || definition.ReferenceType == "" || properties[key] == nil {
				continue
			}
			next, remove := editMergeProperty(reflect.ValueOf(properties[key]), prefix+"."+key,
				func(id, path string, original any) (string, bool) {
					return edit(EntityType(definition.ReferenceType), id, path, original)
				})
			if remove {
				delete(properties, key)
			} else {
				properties[key] = next.Interface()
			}
		}
	})
}

func cleanupResolvedPersonRelationships(archive, prepared *GLXFile, keepID, dropID string, result *MergePersonsResult) {
	result.RemovedRelationships = resolvedPersonRelationships(archive, keepID, dropID)
	removed := make(map[string]bool, len(result.RemovedRelationships))
	for _, id := range result.RemovedRelationships {
		removed[id] = true
	}
	removeMergeDependentAssertions(archive, prepared, removed, result)
	removeMergeAssertionDependents(archive, prepared, result)
	pruneRemovedAssertionReferences(archive, prepared, result)
	for _, id := range result.RemovedRelationships {
		delete(archive.Relationships, id)
	}
	forMergeEntities(archive, prepared, func(entity mergeEntity) {
		if entity.kind == EntityTypeResearchLogs {
			log, _ := reflect.TypeAssert[*ResearchLog](entity.value.Addr())
			if log.Subject != nil && removed[log.Subject.Relationship] {
				result.ReferenceChanges = append(result.ReferenceChanges, MergeReferenceChange{entity.kind, entity.id, "subject", EntityTypeRelationships, "cleared", *log.Subject, nil})
				log.Subject = nil
			}
		}
		editMergeProperties(entity, func(kind EntityType, id, path string, original any) (string, bool) {
			if kind == EntityTypeRelationships && removed[id] {
				result.ReferenceChanges = append(result.ReferenceChanges, MergeReferenceChange{entity.kind, entity.id, path, kind, mergeReferencePruned, cloneMergeValue(reflect.ValueOf(original)).Interface(), nil})

				return id, true
			}

			return id, false
		})
	})
}

func removeMergeDependentAssertions(archive, prepared *GLXFile, removed map[string]bool, result *MergePersonsResult) {
	forMergeEntities(archive, prepared, func(entity mergeEntity) {
		if entity.kind != EntityTypeAssertions {
			return
		}
		a, _ := reflect.TypeAssert[*Assertion](entity.value.Addr())
		dependent := false
		recordDependency := func(path string, original any) {
			dependent = true
			result.ReferenceChanges = append(result.ReferenceChanges, MergeReferenceChange{
				entity.kind, entity.id, path, EntityTypeRelationships, "removed-assertion",
				cloneMergeValue(reflect.ValueOf(original)).Interface(), nil,
			})
		}
		if removed[a.Subject.Relationship] {
			recordDependency("subject.relationship", a.Subject.Relationship)
		}
		if def := ConflictProperty(prepared, a.Subject, a.Property); def != nil && def.ReferenceType == string(EntityTypeRelationships) {
			if removed[a.Value] {
				recordDependency("value", a.Value)
			}
		}
		walkMergeTypedReferences(entity, func(kind EntityType, id, path string, original any) {
			if kind == EntityTypeRelationships && removed[id] {
				recordDependency(path, original)
			}
		})
		if dependent {
			result.RemovedAssertions = append(result.RemovedAssertions, entity.id)
			delete(archive.Assertions, entity.id)
		}
	})
}

// A claim whose typed value or participant qualifier depends on a deleted
// claim is removed whole, just like a claim depending on a resolved relationship.
// Build reverse edges once so long chains and reachable cycles terminate in
// one pass over each edge; unrelated cycles and opaque text remain intact.
func removeMergeAssertionDependents(archive, prepared *GLXFile, result *MergePersonsResult) {
	if len(result.RemovedAssertions) == 0 {
		return
	}
	type dependency struct {
		id, path string
		original any
	}
	dependents := make(map[string][]dependency)
	forMergeEntities(archive, prepared, func(entity mergeEntity) {
		if entity.kind != EntityTypeAssertions {
			return
		}
		walkMergeAssertionReferences(entity, prepared, func(target, path string, original any) {
			dependents[target] = append(dependents[target], dependency{entity.id, path, cloneMergeValue(reflect.ValueOf(original)).Interface()})
		})
	})
	removed := make(map[string]bool, len(result.RemovedAssertions))
	queue := slices.Clone(result.RemovedAssertions)
	for _, id := range queue {
		removed[id] = true
	}
	for i := 0; i < len(queue); i++ {
		for _, dependent := range dependents[queue[i]] {
			result.ReferenceChanges = append(result.ReferenceChanges, MergeReferenceChange{
				EntityTypeAssertions, dependent.id, dependent.path, EntityTypeAssertions,
				"removed-assertion", dependent.original, nil,
			})
			if removed[dependent.id] {
				continue
			}
			removed[dependent.id] = true
			delete(archive.Assertions, dependent.id)
			result.RemovedAssertions = append(result.RemovedAssertions, dependent.id)
			queue = append(queue, dependent.id)
		}
	}
	slices.Sort(result.RemovedAssertions)
}

func walkMergeAssertionReferences(entity mergeEntity, prepared *GLXFile, visit func(string, string, any)) {
	assertion, _ := reflect.TypeAssert[*Assertion](entity.value.Addr())
	if def := ConflictProperty(prepared, assertion.Subject, assertion.Property); def != nil && def.ReferenceType == string(EntityTypeAssertions) && assertion.Value != "" {
		visit(assertion.Value, "value", assertion.Value)
	}
	walkMergeTypedReferences(entity, func(kind EntityType, id, path string, original any) {
		if kind == EntityTypeAssertions {
			visit(id, path, original)
		}
	})
}

// Removed claims no longer support research leads or vocabulary-declared
// assertion references. Preserve the lead and the rest of each property history.
func pruneRemovedAssertionReferences(archive, prepared *GLXFile, result *MergePersonsResult) {
	removed := make(map[string]bool, len(result.RemovedAssertions))
	for _, id := range result.RemovedAssertions {
		removed[id] = true
	}
	forMergeEntities(archive, prepared, func(entity mergeEntity) {
		record := func(path string, original any) {
			result.ReferenceChanges = append(result.ReferenceChanges, MergeReferenceChange{entity.kind, entity.id, path, EntityTypeAssertions, mergeReferencePruned, cloneMergeValue(reflect.ValueOf(original)).Interface(), nil})
		}
		if entity.kind == EntityTypeResearchLogs {
			log, _ := reflect.TypeAssert[*ResearchLog](entity.value.Addr())
			for i := range log.Leads {
				lead := &log.Leads[i]
				kept := make([]string, 0, len(lead.Assertions))
				for j, id := range lead.Assertions {
					if removed[id] {
						record(fmt.Sprintf("leads[%d].assertions[%d]", i, j), id)
					} else {
						kept = append(kept, id)
					}
				}
				if len(kept) != len(lead.Assertions) {
					lead.Assertions = kept
				}
			}
		}
		editMergeProperties(entity, func(kind EntityType, id, path string, original any) (string, bool) {
			if kind == EntityTypeAssertions && removed[id] {
				record(path, original)

				return id, true
			}

			return id, false
		})
	})
}

func rewriteMergedPersonReferences(archive, prepared *GLXFile, oldID, newID string, result *MergePersonsResult) int {
	count := 0
	forMergeEntities(archive, prepared, func(entity mergeEntity) {
		changedLeads := mergeRewrittenLeadLimits(entity, oldID, newID)
		record := func(path string, original, replacement any) {
			count++
			result.ReferenceChanges = append(result.ReferenceChanges, MergeReferenceChange{entity.kind, entity.id, path, EntityTypePersons, "rewritten", original, replacement})
		}
		rewriteStructuralReferences(entity, prepared, EntityTypePersons, oldID, newID, record)
		if entity.kind == EntityTypeResearchLogs {
			deduplicateMergeLeadPersons(entity, result, changedLeads, newID)
		}
		rewritePropertyReferences(entity, EntityTypePersons, oldID, newID, record)
	})

	return count
}

// rewriteTypedReferences rewrites every reference to the target entity type's
// oldID across archive as newID, and returns how many it rewrote. A
// reference is a field tagged with that refType, an EntityRef naming that
// type, an assertion value that names it (assertionValueReferenceType), or a
// property value whose definition in prepared declares that reference_type.
// Anything else stays unchanged, including free text that happens to equal
// oldID and references to a same-ID entity of another type (#1440).
func rewriteTypedReferences(archive, prepared *GLXFile, target EntityType, oldID, newID string) int {
	count := 0
	record := func(string, any, any) { count++ }
	forMergeEntities(archive, prepared, func(entity mergeEntity) {
		rewriteStructuralReferences(entity, prepared, target, oldID, newID, record)
		rewritePropertyReferences(entity, target, oldID, newID, record)
	})

	return count
}

// rewriteStructuralReferences rewrites the entity's refType-tagged fields and
// EntityRefs naming target's oldID, and an assertion value that names it.
func rewriteStructuralReferences(entity mergeEntity, prepared *GLXFile, target EntityType, oldID, newID string, record func(string, any, any)) {
	// A temporal place parent (#225) lives in ParentHistory, which carries no
	// refType tag and is authoritative on write, so the walk below cannot see
	// it. ReplaceParentRef rewrites the list and re-derives ParentID, leaving
	// nothing for the walk to change.
	if entity.kind == EntityTypePlaces && target == EntityTypePlaces {
		place, _ := reflect.TypeAssert[*Place](entity.value.Addr())
		if len(place.ParentHistory) > 0 {
			for range place.ReplaceParentRef(oldID, newID) {
				record(placeFieldParent, oldID, newID)
			}
		}
	}
	walkMergeStructural(entity.value, "", func(kind EntityType, path string, value reflect.Value) {
		if kind == target && value.String() == oldID {
			record(path, oldID, newID)
			value.SetString(newID)
		}
	})
	if entity.kind == EntityTypeAssertions {
		a, _ := reflect.TypeAssert[*Assertion](entity.value.Addr())
		if a.Value == oldID && assertionValueReferenceType(prepared, a) == target {
			record("value", oldID, newID)
			a.Value = newID
		}
	}
}

// assertionValueReferenceType returns the entity type an assertion's value
// names, or "" when the value is not a reference. The property's definition
// decides. An undefined property on an event or relationship that is a
// participant role (`property: parent` on a parent_child relationship) names
// the person in that role (#1642).
func assertionValueReferenceType(prepared *GLXFile, a *Assertion) EntityType {
	if def := ConflictProperty(prepared, a.Subject, a.Property); def != nil {
		return EntityType(def.ReferenceType)
	}
	if a.Subject.Event == "" && a.Subject.Relationship == "" {
		return ""
	}
	if _, isRole := prepared.ParticipantRoles[a.Property]; isRole {
		return EntityTypePersons
	}

	return ""
}

// rewritePropertyReferences rewrites property values whose definition
// declares a reference to target and whose ID is oldID, keeping each
// occurrence's shape (plain string, {value: ...} map or temporal entry).
func rewritePropertyReferences(entity mergeEntity, target EntityType, oldID, newID string, record func(string, any, any)) {
	editMergeProperties(entity, func(kind EntityType, id, path string, original any) (string, bool) {
		if kind == target && id == oldID {
			next, _ := editMergeProperty(cloneMergeValue(reflect.ValueOf(original)), path,
				func(_, _ string, _ any) (string, bool) { return newID, false })
			record(path, cloneMergeValue(reflect.ValueOf(original)).Interface(), next.Interface())

			return newID, false
		}

		return id, false
	})
}

func mergeRewrittenLeadLimits(entity mergeEntity, oldID, newID string) map[int]int {
	changedLeads := make(map[int]int)
	if entity.kind == EntityTypeResearchLogs {
		log, _ := reflect.TypeAssert[*ResearchLog](entity.value.Addr())
		for i := range log.Leads {
			lead := &log.Leads[i]
			oldCount, newCount := 0, 0
			for _, id := range lead.Persons {
				if id == oldID {
					oldCount++
				}
				if id == newID {
					newCount++
				}
			}
			if oldCount > 0 {
				changedLeads[i] = max(oldCount, newCount)
			}
		}
	}

	return changedLeads
}

func deduplicateMergeLeadPersons(entity mergeEntity, result *MergePersonsResult, changedLeads map[int]int, newID string) {
	log, _ := reflect.TypeAssert[*ResearchLog](entity.value.Addr())
	for i := range log.Leads {
		if changedLeads[i] == 0 {
			continue
		}
		lead := &log.Leads[i]
		seen := make(map[string]int)
		kept := make([]string, 0, len(lead.Persons))
		for j, id := range lead.Persons {
			if id == newID && seen[id] >= changedLeads[i] {
				result.ReferenceChanges = append(result.ReferenceChanges, MergeReferenceChange{entity.kind, entity.id, fmt.Sprintf("leads[%d].persons[%d]", i, j), EntityTypePersons, mergeReferencePruned, id, nil})
			} else {
				seen[id]++
				kept = append(kept, id)
			}
		}
		if len(kept) != len(lead.Persons) {
			lead.Persons = kept
		}
	}
}

// The SDK accepts sparse archives, so validate entity references independently
// of vocabulary/format validation. Existing missing targets are tolerated;
// valid inputs cannot gain a dangling target, including structured values.
func missingMergeTargets(archive *GLXFile) (map[string]bool, error) {
	prepared, err := researchArchive(archive)
	if err != nil {
		return nil, err
	}
	missing := make(map[string]bool)
	check := func(kind EntityType, id string) {
		collection := mergeEntityCollection(archive, kind)
		if !collection.IsValid() || collection.Kind() != reflect.Map {
			return
		} // Vocabulary values are not entity references.
		value := collection.MapIndex(reflect.ValueOf(id))
		if !value.IsValid() || value.IsNil() {
			missing[string(kind)+":"+id] = true
		}
	}
	forMergeEntities(archive, prepared, func(entity mergeEntity) {
		walkMergeStructural(entity.value, "", func(kind EntityType, _ string, value reflect.Value) { check(kind, value.String()) })
		if entity.kind == EntityTypeAssertions {
			a, _ := reflect.TypeAssert[*Assertion](entity.value.Addr())
			if def := ConflictProperty(prepared, a.Subject, a.Property); def != nil && def.ReferenceType != "" {
				check(EntityType(def.ReferenceType), a.Value)
			}
		}
		walkMergeTypedReferences(entity, func(kind EntityType, id, _ string, _ any) { check(kind, id) })
	})

	return missing, nil
}

func validateMergeReferences(before, after *GLXFile) error {
	oldMissing, err := missingMergeTargets(before)
	if err != nil {
		return err
	}
	newMissing, err := missingMergeTargets(after)
	if err != nil {
		return err
	}
	var introduced []string
	for target := range newMissing {
		if !oldMissing[target] {
			introduced = append(introduced, target)
		}
	}
	slices.Sort(introduced)
	if len(introduced) != 0 {
		return fmt.Errorf("%w: merge introduces missing targets: %s", ErrValidationFailed, strings.Join(introduced, ", "))
	}

	return nil
}

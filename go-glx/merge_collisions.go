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
	"reflect"
	"slices"
)

// MergeIDCollision is an ID that two archives define differently and that an
// entity only the source holds refers to. Merging would attach that entity to
// the destination's definition, which may be someone or something else.
type MergeIDCollision struct {
	EntityType EntityType
	ID         string
	// Referrers are the source entities the merge would add that refer to the
	// ID, as "<entity type>[<id>]" in archive order, each listed once.
	Referrers []string
}

// FindMergeIDCollisions reports the IDs that MergeArchive(other) would resolve
// to a different entity than the source meant (#1668). Two GEDCOM imports both
// number their people from person-1, so a relationship from one would otherwise
// be attached to a stranger in the other. Entities both archives define
// identically, and conflicting ones nothing new refers to, are not collisions.
// Neither archive is modified. Call it before merging.
func FindMergeIDCollisions(dest, other *GLXFile) ([]MergeIDCollision, error) {
	if dest == nil {
		return nil, ErrNilArchive
	}
	prepared, err := researchArchive(other)
	if err != nil {
		return nil, err
	}

	type key struct {
		kind EntityType
		id   string
	}
	differs := make(map[key]bool) // cached: comparing marshals both entities
	found := make(map[key]int)
	var collisions []MergeIDCollision
	forMergeEntities(other, prepared, func(entity mergeEntity) {
		if mergeEntityByID(dest, entity.kind, entity.id).IsValid() {
			return // skipped by the merge: the destination's entity is kept
		}
		referrer := entity.kind.String() + "[" + entity.id + "]"
		walkMergeEntityReferences(entity, prepared, func(kind EntityType, id string) {
			target := key{kind, id}
			isDifferent, checked := differs[target]
			if !checked {
				ours, theirs := mergeEntityByID(dest, kind, id), mergeEntityByID(other, kind, id)
				isDifferent = ours.IsValid() && theirs.IsValid() && !yamlEqual(ours.Interface(), theirs.Interface())
				differs[target] = isDifferent
			}
			if !isDifferent {
				return
			}
			index, exists := found[target]
			if !exists {
				index = len(collisions)
				found[target] = index
				collisions = append(collisions, MergeIDCollision{EntityType: kind, ID: id})
			}
			if !slices.Contains(collisions[index].Referrers, referrer) {
				collisions[index].Referrers = append(collisions[index].Referrers, referrer)
			}
		})
	})

	return collisions, nil
}

// mergeEntityByID returns the entity of the given type under id, or the zero
// Value when the archive holds none.
func mergeEntityByID(archive *GLXFile, kind EntityType, id string) reflect.Value {
	collection := mergeEntityCollection(archive, kind)
	if !collection.IsValid() {
		return reflect.Value{}
	}
	value := collection.MapIndex(reflect.ValueOf(id))
	if !value.IsValid() || value.IsNil() {
		return reflect.Value{}
	}

	return value
}

// walkMergeEntityReferences visits every reference an entity makes: its
// structural reference fields, a place's dated parents, an assertion value
// whose property is a reference, and vocabulary-typed property values.
func walkMergeEntityReferences(entity mergeEntity, prepared *GLXFile, visit func(EntityType, string)) {
	walkMergeStructural(entity.value, "", func(kind EntityType, _ string, value reflect.Value) {
		visit(kind, value.String())
	})
	switch entity.kind {
	case EntityTypePlaces:
		place, _ := reflect.TypeAssert[*Place](entity.value.Addr())
		for _, id := range place.ParentIDs() {
			visit(EntityTypePlaces, id)
		}
	case EntityTypeAssertions:
		a, _ := reflect.TypeAssert[*Assertion](entity.value.Addr())
		if def := ConflictProperty(prepared, a.Subject, a.Property); def != nil && def.ReferenceType != "" && a.Value != "" {
			visit(EntityType(def.ReferenceType), a.Value)
		}
	}
	walkMergeTypedReferences(entity, func(kind EntityType, id, _ string, _ any) {
		visit(kind, id)
	})
}

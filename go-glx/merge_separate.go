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
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// ReassignedID is a source entity that got a new ID because the
// destination already uses its ID for something else.
type ReassignedID struct {
	EntityType EntityType
	OldID      string
	NewID      string
	// Missing says that the source refers to OldID but has no such entity, so
	// NewID names none either.
	Missing bool
}

type mergeEntityKey struct {
	kind EntityType
	id   string
}

// SeparateSharedIDs prepares other for MergeArchive(other) when the two
// archives were built independently, when a shared ID does not mean a shared
// entity: two GEDCOM imports could both have a person-1 (#1668). It makes no
// assumption about how the IDs are formed.
// It returns a copy of other in which every entity that only shares its ID
// with dest has a new one, free in both archives, with all references to it
// updated, and lists those entities in archive order.
//
// An entity stays under its ID, and merges with dest's, only when both
// archives define it identically and everything it refers to stays too. An
// identical person must also share a record that refers to them, if any of the
// source's records with an ID dest uses do: two people recorded only as
// "John Smith" are not one because their IDs match. The same goes when both
// archives have records about the person but none in common.
//
// A reference to an entity that other lacks gets a new ID too when dest has
// one under that ID, so that it stays missing instead of naming dest's.
//
// differentMedia names media whose files differ although their entities may
// not: this library cannot read them, so the caller has to compare them.
//
// Two edited copies of one archive should skip this step, since each edited
// entity would be kept twice. Neither input is modified; other itself is
// returned when nothing needs a new ID.
func SeparateSharedIDs(dest, other *GLXFile, differentMedia ...string) (*GLXFile, []ReassignedID, error) {
	if dest == nil {
		return nil, nil, ErrNilArchive
	}
	prepared, err := mergeReferenceDefinitions(other)
	if err != nil {
		return nil, nil, err
	}
	destPrepared, err := mergeReferenceDefinitions(dest)
	if err != nil {
		return nil, nil, err
	}
	distinct := distinctSharedEntities(dest, destPrepared, other, prepared, differentMedia)
	if len(distinct) == 0 {
		return other, nil, nil
	}

	ids, err := newMergeIDAllocator(dest, other)
	if err != nil {
		return nil, nil, err
	}
	newIDs := make(map[mergeEntityKey]string, len(distinct))
	reassigned := make([]ReassignedID, 0, len(distinct))
	forMergeEntities(other, prepared, func(entity mergeEntity) {
		key := mergeEntityKey{entity.kind, entity.id}
		if distinct[key] {
			newIDs[key] = ids.next(entity.id)
			reassigned = append(reassigned, ReassignedID{EntityType: entity.kind, OldID: entity.id, NewID: newIDs[key]})
		}
	})
	for _, key := range missingSharedEntities(dest, other, prepared) {
		newIDs[key] = ids.next(key.id)
		reassigned = append(reassigned, ReassignedID{EntityType: key.kind, OldID: key.id, NewID: newIDs[key], Missing: true})
	}

	separated := cloneMergeArchive(other)
	reassignReferences(separated, prepared, newIDs)
	for _, entity := range reassigned {
		if entity.Missing {
			continue
		}
		moveMapKey(separated, entity.EntityType, entity.OldID, entity.NewID)
	}

	return separated, reassigned, nil
}

// mergeReferenceDefinitions returns archive with the property definitions that
// tell which properties hold references. GEDCOM import lists the citations,
// sources and media of an entity in properties that no standard vocabulary
// declares as references. archive is not modified.
func mergeReferenceDefinitions(archive *GLXFile) (*GLXFile, error) {
	prepared, err := researchArchive(archive)
	if err != nil {
		return nil, err
	}
	for _, vocabulary := range prepared.propertyFields() {
		for property, kind := range map[string]EntityType{
			PropertyCitations: EntityTypeCitations,
			PropertySources:   EntityTypeSources,
			PropertyMedia:     EntityTypeMedia,
		} {
			if def := (*vocabulary.Map)[property]; def == nil || def.ReferenceType == "" {
				(*vocabulary.Map)[property] = &PropertyDefinition{ReferenceType: kind.String()}
			}
		}
	}

	return prepared, nil
}

// missingSharedEntities returns the entities that other refers to but lacks and
// whose ID dest uses, in the order other refers to them.
func missingSharedEntities(dest, other, prepared *GLXFile) []mergeEntityKey {
	var missing []mergeEntityKey
	seen := make(map[mergeEntityKey]bool)
	forMergeEntities(other, prepared, func(entity mergeEntity) {
		walkMergeEntityReferences(entity, prepared, func(kind EntityType, id string) {
			key := mergeEntityKey{kind, id}
			if seen[key] {
				return
			}
			seen[key] = true
			if mergeEntityByID(dest, kind, id).IsValid() && !mergeEntityByID(other, kind, id).IsValid() {
				missing = append(missing, key)
			}
		})
	})

	return missing
}

// distinctSharedEntities returns the entities of other whose ID dest uses for
// something else. A record that refers to one of them is about something else
// too, even when it reads the same in both archives.
func distinctSharedEntities(dest, destPrepared, other, prepared *GLXFile, differentMedia []string) map[mergeEntityKey]bool {
	distinct := make(map[mergeEntityKey]bool)
	var pending []mergeEntityKey
	mark := func(key mergeEntityKey) {
		if !distinct[key] {
			distinct[key] = true
			pending = append(pending, key)
		}
	}

	fileNames := mergeEntityFileNames(dest)
	shared := make(map[mergeEntityKey]bool)
	references := make(map[mergeEntityKey]map[mergeEntityKey]bool)
	referrers := make(map[mergeEntityKey][]mergeEntityKey)
	forMergeEntities(other, prepared, func(entity mergeEntity) {
		if fileNames[mergeEntityKey{entity.kind, strings.ToLower(entity.id)}] == "" {
			return // new to dest: keeps its ID
		}
		key := mergeEntityKey{entity.kind, entity.id}
		shared[key] = true
		// IDs that differ only in case are two entities, but a multi-file
		// archive would write both to one file.
		existing := mergeEntityByID(dest, entity.kind, entity.id)
		if !existing.IsValid() || !yamlEqual(existing.Interface(), entity.value.Addr().Interface()) {
			mark(key)
		}
		references[key] = make(map[mergeEntityKey]bool)
		walkMergeEntityReferences(entity, prepared, func(kind EntityType, id string) {
			target := mergeEntityKey{kind, id}
			if target != key && !references[key][target] {
				references[key][target] = true
				referrers[target] = append(referrers[target], key)
			}
		})
	})

	// A person has no more to tell them apart than the records about them, so
	// count how many of those are still the same in both archives.
	sameRecords := make(map[mergeEntityKey]int)
	for target, keys := range referrers {
		sameRecords[target] = len(keys)
	}
	for _, key := range commonlyMentionedPersons(dest, destPrepared, other, prepared) {
		if shared[key] && sameRecords[key] == 0 {
			mark(key)
		}
	}
	for _, id := range differentMedia {
		if key := (mergeEntityKey{EntityTypeMedia, id}); shared[key] {
			mark(key)
		}
	}
	for _, key := range missingSharedEntities(dest, other, prepared) {
		mark(key)
	}
	for len(pending) > 0 {
		key := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, referrer := range referrers[key] {
			mark(referrer)
		}
		for target := range references[key] {
			sameRecords[target]--
			if target.kind == EntityTypePersons && sameRecords[target] == 0 && shared[target] {
				mark(target)
			}
		}
	}

	return distinct
}

// mergeEntityFileNames returns the archive's IDs by their lowercased form, as
// multi-file archives name files.
func mergeEntityFileNames(archive *GLXFile) map[mergeEntityKey]string {
	fileNames := make(map[mergeEntityKey]string)
	for _, kind := range AllEntityTypes {
		for _, id := range mergeEntityCollection(archive, kind).MapKeys() {
			fileNames[mergeEntityKey{kind, strings.ToLower(id.String())}] = id.String()
		}
	}

	return fileNames
}

// commonlyMentionedPersons returns the people that records of both archives
// refer to.
func commonlyMentionedPersons(dest, destPrepared, other, prepared *GLXFile) []mergeEntityKey {
	var common []mergeEntityKey
	destMentions := mentionedPersons(dest, destPrepared)
	for id := range mentionedPersons(other, prepared) {
		if destMentions[id] {
			common = append(common, mergeEntityKey{EntityTypePersons, id})
		}
	}

	return common
}

// mentionedPersons returns the IDs of the people that other records refer to.
func mentionedPersons(archive, prepared *GLXFile) map[string]bool {
	mentioned := make(map[string]bool)
	forMergeEntities(archive, prepared, func(entity mergeEntity) {
		walkMergeEntityReferences(entity, prepared, func(kind EntityType, id string) {
			if kind == EntityTypePersons && (entity.kind != kind || entity.id != id) {
				mentioned[id] = true
			}
		})
	})

	return mentioned
}

// reassignReferences rewrites every typed reference to a key of newIDs in one
// pass. Free text that happens to equal an ID stays as it is (#1440).
func reassignReferences(archive, prepared *GLXFile, newIDs map[mergeEntityKey]string) {
	forMergeEntities(archive, prepared, func(entity mergeEntity) {
		if entity.kind == EntityTypePlaces {
			// Dated parents carry no reference tag; see rewriteStructuralReferences.
			place, _ := reflect.TypeAssert[*Place](entity.value.Addr())
			if len(place.ParentHistory) > 0 {
				for _, id := range place.ParentIDs() {
					if newID, ok := newIDs[mergeEntityKey{EntityTypePlaces, id}]; ok {
						place.ReplaceParentRef(id, newID)
					}
				}
			}
		}
		walkMergeStructural(entity.value, "", func(kind EntityType, _ string, value reflect.Value) {
			if newID, ok := newIDs[mergeEntityKey{kind, value.String()}]; ok {
				value.SetString(newID)
			}
		})
		if entity.kind == EntityTypeAssertions {
			a, _ := reflect.TypeAssert[*Assertion](entity.value.Addr())
			if def := ConflictProperty(prepared, a.Subject, a.Property); def != nil {
				if newID, ok := newIDs[mergeEntityKey{EntityType(def.ReferenceType), a.Value}]; ok {
					a.Value = newID
				}
			}
		}
		editMergeProperties(entity, func(kind EntityType, id, _ string, _ any) (string, bool) {
			if newID, ok := newIDs[mergeEntityKey{kind, id}]; ok {
				return newID, false
			}

			return id, false
		})
	})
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

// mergeIDAllocator hands out IDs that no entity of either archive uses and no
// reference names, so that a reference to a missing entity stays missing.
// It compares them lowercased, as multi-file archives name files.
type mergeIDAllocator struct {
	used map[string]bool
	last map[string]int // suffix last tried, by the ID it was tried for
}

func newMergeIDAllocator(archives ...*GLXFile) (*mergeIDAllocator, error) {
	ids := &mergeIDAllocator{used: make(map[string]bool), last: make(map[string]int)}
	for _, archive := range archives {
		for _, kind := range AllEntityTypes {
			for _, id := range mergeEntityCollection(archive, kind).MapKeys() {
				ids.used[strings.ToLower(id.String())] = true
			}
		}
		prepared, err := mergeReferenceDefinitions(archive)
		if err != nil {
			return nil, err
		}
		forMergeEntities(archive, prepared, func(entity mergeEntity) {
			walkMergeEntityReferences(entity, prepared, func(_ EntityType, id string) {
				ids.used[strings.ToLower(id)] = true
			})
		})
	}

	return ids, nil
}

// next returns id with the lowest suffix from -2 that makes it free, the way
// glx add tells apart two entities with one name.
func (ids *mergeIDAllocator) next(id string) string {
	const firstSuffix = 2
	for number := max(firstSuffix, ids.last[id]+1); ; number++ {
		suffix := "-" + strconv.Itoa(number)
		candidate := id[:min(len(id), MaxEntityIDLength-len(suffix))] + suffix
		if key := strings.ToLower(candidate); !ids.used[key] {
			ids.used[key] = true
			ids.last[id] = number

			return candidate
		}
	}
}

const (
	// possibleDuplicateCandidate is the FindCrossArchiveDuplicates score from
	// which a pair is considered, low because that score counts relatives, events
	// and place IDs in common, which independent archives do not share. A pair
	// that reaches possibleDuplicateScore can start as low as 0.27: name, death
	// year and both places compared, with relatives and events on both sides.
	possibleDuplicateCandidate = 0.25
	// possibleDuplicateScore is how well names, dates and places must agree
	// for a merge to record the pair in the archive.
	possibleDuplicateScore = 0.8
)

// PossibleDuplicateLink is a suspected match between a destination person and
// a source person that a merge can record as a possibly_same_person relationship.
type PossibleDuplicateLink struct {
	RelationshipID string
	DestPerson     string
	SourcePerson   string
	Score          float64
	Evidence       string
}

// FindPossibleDuplicateLinks returns the people other would add to dest who
// look like someone dest already has. A name is not enough: a birth or death
// year has to agree within two years as well. Neither are dates and places when the given names
// differ, as those of twins do. Call it before MergeArchive, on the archive
// SeparateSharedIDs returned, and AddPossibleDuplicateLinks after.
func FindPossibleDuplicateLinks(dest, other *GLXFile) ([]PossibleDuplicateLink, error) {
	if dest == nil || other == nil {
		return nil, ErrNilArchive
	}
	found, err := FindCrossArchiveDuplicates(dest, other, DuplicateOptions{Threshold: possibleDuplicateCandidate})
	if err != nil {
		return nil, err
	}
	if len(found.Pairs) == 0 {
		return nil, nil
	}
	destPlaces, otherPlaces := newVitalPlaceNames(dest), newVitalPlaceNames(other)
	ids, err := newMergeIDAllocator(dest, other)
	if err != nil {
		return nil, err
	}
	links := make([]PossibleDuplicateLink, 0, len(found.Pairs))
	for _, pair := range found.Pairs {
		if dest.Persons[pair.PersonB] != nil {
			continue // the merge keeps dest's person under this ID
		}
		givenA, _ := duplicateNameParts(dest.Persons[pair.PersonA])
		givenB, _ := duplicateNameParts(other.Persons[pair.PersonB])
		if givenA != "" && givenB != "" && compareGivenNames(givenA, givenB) == 0 {
			continue
		}
		score, evidence, yearAgrees := possibleDuplicateEvidence(destPlaces, otherPlaces, pair)
		if score < possibleDuplicateScore || !yearAgrees {
			continue
		}
		links = append(links, PossibleDuplicateLink{
			RelationshipID: ids.next(EntityID(EntityIDPrefixRelationship, RelationshipTypePossiblySamePerson)),
			DestPerson:     pair.PersonA,
			SourcePerson:   pair.PersonB,
			Score:          score,
			Evidence:       evidence,
		})
	}

	return links, nil
}

// possibleDuplicateEvidence scores a pair on names, dates and places alone,
// and describes what agrees.
func possibleDuplicateEvidence(dest, other *vitalPlaceNames, pair DuplicatePair) (score float64, evidence string, yearAgrees bool) {
	var sum, weight float64
	var agreeing []string
	for _, signal := range pair.Signals {
		switch signal.Name {
		case signalSharedRelationships, signalSharedEvents:
			continue
		case signalBirthPlace:
			comparePlaceNames(&signal, dest.birth(pair.PersonA), other.birth(pair.PersonB))
		case signalDeathPlace:
			comparePlaceNames(&signal, dest.death(pair.PersonA), other.death(pair.PersonB))
		}
		if !signal.HasData {
			continue
		}
		sum += signal.Weight * signal.Score
		weight += signal.Weight
		if signal.Weight > 0 && signal.Score > 0 {
			agreeing = append(agreeing, strings.ToLower(signal.Name)+" ("+signal.Detail+")")
			yearAgrees = yearAgrees || signal.Name == signalBirthYear || signal.Name == signalDeathYear
		}
	}
	if weight == 0 {
		return 0, "", false
	}

	return sum / weight, strings.Join(agreeing, ", "), yearAgrees
}

// comparePlaceNames rescores a place signal by name: the duplicate score
// compares place IDs, which differ between archives for the same place.
// Places of one name in different jurisdictions are different places.
func comparePlaceNames(signal *DuplicateSignal, a, b vitalPlace) {
	signal.HasData = a.name != "" && b.name != ""
	signal.Score = 0
	if signal.HasData && strings.EqualFold(a.name, b.name) && compatibleJurisdictions(a.within, b.within) {
		signal.Score, signal.Detail = 1, a.name
	}
}

// compatibleJurisdictions reports whether one list holds everything the other
// names. Archives differ in how many levels they record, often none.
func compatibleJurisdictions(a, b []string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	for _, name := range a {
		if !containsFold(b, name) {
			return false
		}
	}

	return true
}

func containsFold(names []string, name string) bool {
	return slices.ContainsFunc(names, func(other string) bool { return strings.EqualFold(name, other) })
}

// vitalPlace is a place's own name and the distinct jurisdictions it is in.
type vitalPlace struct {
	name   string
	within []string
}

// vitalPlaceNames looks up where people were born and died. It reads the events
// the duplicate score uses, so a baptism stands in for a birth that is not
// recorded and a burial for a death.
type vitalPlaceNames struct {
	places map[string]*Place
	events *duplicateIndex
}

func newVitalPlaceNames(archive *GLXFile) *vitalPlaceNames {
	return &vitalPlaceNames{places: archive.Places, events: buildDuplicateIndex(archive)}
}

func (names *vitalPlaceNames) birth(personID string) vitalPlace {
	return names.of(names.events.personBirthEvent[personID])
}

func (names *vitalPlaceNames) death(personID string) vitalPlace {
	return names.of(names.events.personDeathEvent[personID])
}

// of returns the name of an event's place and its jurisdictions, which some
// archives write after a comma and others record as parent places.
func (names *vitalPlaceNames) of(event *Event) vitalPlace {
	if event == nil || names.places[event.PlaceID] == nil {
		return vitalPlace{}
	}
	name, rest, _ := strings.Cut(names.places[event.PlaceID].Name, ",")
	found := vitalPlace{name: strings.TrimSpace(name)}
	add := func(jurisdictions string) {
		for jurisdiction := range strings.SplitSeq(jurisdictions, ",") {
			jurisdiction = strings.TrimSpace(jurisdiction)
			if jurisdiction != "" && !containsFold(found.within, jurisdiction) {
				found.within = append(found.within, jurisdiction)
			}
		}
	}
	add(rest)
	seen := map[string]bool{event.PlaceID: true}
	for id := names.places[event.PlaceID].ParentAt(event.Date); names.places[id] != nil && !seen[id]; id = names.places[id].ParentAt(event.Date) {
		seen[id] = true
		add(names.places[id].Name)
	}

	return found
}

// AddPossibleDuplicateLinks records links in the merged archive, defining the
// relationship type if the archive's vocabulary lacks it. An archive without
// relationship types uses the standard ones, so it gets all of them: a
// vocabulary of one type would leave its other relationships undefined.
func AddPossibleDuplicateLinks(archive *GLXFile, links []PossibleDuplicateLink) error {
	if len(links) == 0 {
		return nil
	}
	if archive == nil {
		return ErrNilArchive
	}
	if archive.RelationshipTypes[RelationshipTypePossiblySamePerson] == nil {
		standard, err := researchArchive(&GLXFile{})
		if err != nil {
			return err
		}
		types := maps.Clone(archive.RelationshipTypes)
		if len(types) == 0 {
			types = maps.Clone(standard.RelationshipTypes)
		}
		types[RelationshipTypePossiblySamePerson] = standard.RelationshipTypes[RelationshipTypePossiblySamePerson]
		archive.RelationshipTypes = types
	}
	if archive.Relationships == nil {
		archive.Relationships = make(map[string]*Relationship, len(links))
	}
	for _, link := range links {
		archive.Relationships[link.RelationshipID] = &Relationship{
			Type:         RelationshipTypePossiblySamePerson,
			Participants: []Participant{{Person: link.DestPerson}, {Person: link.SourcePerson}},
			Notes:        NoteList{"Suggested when merging archives, not reviewed. Similar: " + link.Evidence + "."},
		}
	}
	archive.validation = nil

	return nil
}

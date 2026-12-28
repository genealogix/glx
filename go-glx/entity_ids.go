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
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// hexIDBytes is the number of bytes behind a hex entity ID. Four bytes give
// the 8 hex characters recommended by ADR-0005.
const hexIDBytes = 4

// maxEntityIDAttempts bounds how many times an EntityIDAllocator asks its
// generator for another ID when the proposed one is taken.
const maxEntityIDAttempts = 1000

// IDGenerator proposes IDs for new entities. Every ID that `glx import`,
// `glx add`, and `glx census add` make up comes from one, so a different ID
// style needs only a different IDGenerator.
//
// entity is a pointer to the entity the ID is for, such as *Person or
// *Event. The GEDCOM importer needs some IDs before it has read the whole
// record, so entity may be incomplete; a *Person always has its names. A
// generator must not modify it.
//
// attempt starts at 0 and goes up by one each time the previous proposal for
// the same entity was taken. A generator that would otherwise repeat itself
// must use it to propose something else.
type IDGenerator interface {
	GenerateID(entityType EntityType, entity any, attempt int) (string, error)
}

// HexIDGenerator proposes IDs made of the entity type and 8 hex characters,
// such as person-a3f8d2c1. It ignores the entity.
type HexIDGenerator struct {
	source io.Reader
}

// NewHexIDGenerator returns a HexIDGenerator that takes its bytes from
// source. A nil source means the system's secure random numbers, which is
// what separate branches adding to one archive need. A source with a fixed
// seed gives repeatable IDs.
func NewHexIDGenerator(source io.Reader) *HexIDGenerator {
	if source == nil {
		source = rand.Reader
	}

	return &HexIDGenerator{source: source}
}

// GenerateID implements IDGenerator.
func (g *HexIDGenerator) GenerateID(entityType EntityType, _ any, _ int) (string, error) {
	var b [hexIDBytes]byte
	if _, err := io.ReadFull(g.source, b[:]); err != nil {
		return "", fmt.Errorf("reading random bytes for an entity ID: %w", err)
	}

	return entityType.IDPrefix() + hex.EncodeToString(b[:]), nil
}

// entityIDPattern matches the entity ID grammar of the specification.
var entityIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// EntityIDAllocator hands out entity IDs from an IDGenerator, asking again
// when a proposed ID is already taken. IDs are unique within an entity type
// and compared without regard to case, as the specification requires.
type EntityIDAllocator struct {
	generator IDGenerator
	taken     map[EntityType]map[string]struct{}
}

// NewEntityIDAllocator returns an allocator that avoids the IDs in existing,
// which may be nil. A nil generator means random hex IDs.
func NewEntityIDAllocator(generator IDGenerator, existing *GLXFile) *EntityIDAllocator {
	if generator == nil {
		generator = NewHexIDGenerator(nil)
	}
	a := &EntityIDAllocator{generator: generator, taken: make(map[EntityType]map[string]struct{})}
	if existing != nil {
		reserveIDs(a, EntityTypePersons, existing.Persons)
		reserveIDs(a, EntityTypeRelationships, existing.Relationships)
		reserveIDs(a, EntityTypeEvents, existing.Events)
		reserveIDs(a, EntityTypePlaces, existing.Places)
		reserveIDs(a, EntityTypeSources, existing.Sources)
		reserveIDs(a, EntityTypeCitations, existing.Citations)
		reserveIDs(a, EntityTypeRepositories, existing.Repositories)
		reserveIDs(a, EntityTypeAssertions, existing.Assertions)
		reserveIDs(a, EntityTypeMedia, existing.Media)
		reserveIDs(a, EntityTypeStudies, existing.Studies)
		reserveIDs(a, EntityTypeResearchLogs, existing.ResearchLogs)
	}

	return a
}

func reserveIDs[T any](a *EntityIDAllocator, entityType EntityType, entities map[string]*T) {
	for id := range entities {
		a.reserve(entityType, id)
	}
}

// reserve marks id as taken and reports whether it was free.
func (a *EntityIDAllocator) reserve(entityType EntityType, id string) bool {
	ids := a.taken[entityType]
	if ids == nil {
		ids = make(map[string]struct{})
		a.taken[entityType] = ids
	}
	key := strings.ToLower(id)
	if _, exists := ids[key]; exists {
		return false
	}
	ids[key] = struct{}{}

	return true
}

// NewID returns an unused ID for entity and marks it as taken. See
// IDGenerator for what entity holds.
func (a *EntityIDAllocator) NewID(entityType EntityType, entity any) (string, error) {
	for attempt := range maxEntityIDAttempts {
		id, err := a.generator.GenerateID(entityType, entity, attempt)
		if err != nil {
			return "", err
		}
		if !entityIDPattern.MatchString(id) {
			return "", fmt.Errorf("%w: %q", ErrGeneratedIDInvalid, id)
		}
		if a.reserve(entityType, id) {
			return id, nil
		}
	}

	return "", fmt.Errorf("%w: %s after %d attempts", ErrEntityIDsExhausted, entityType, maxEntityIDAttempts)
}

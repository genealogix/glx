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
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
)

// newID returns the ID for an entity the import creates. entity may still be
// incomplete (see IDGenerator). The conversion functions have no use for a
// failure in the middle of a record, so the first one is kept in conv.idErr,
// which fails the import when the conversion ends.
func (conv *ConversionContext) newID(entityType EntityType, entity any) string {
	if conv.ids == nil {
		conv.ids = NewEntityIDAllocator(newFileIDGenerator([sha256.Size]byte{}), conv.GLX)
	}
	id, err := conv.ids.NewID(entityType, entity)
	if err != nil && conv.idErr == nil {
		conv.idErr = err
	}

	return id
}

// fileIDStarts is the size of the range a fileIDGenerator starts in, the lower
// half of the 32-bit IDs.
const fileIDStarts = 1 << 31

// maxFileIDStep bounds the distance between consecutive IDs of a
// fileIDGenerator. The average step of about 2^11 leaves room above the start
// for a million records of a type.
const maxFileIDStep = 1 << 12

// fileIDGenerator is the importer's default IDGenerator. Its hex IDs depend
// only on the SHA-256 of the imported file, the entity type, and how many IDs
// of that type came before, so importing the same file again gives the same
// IDs and another file gives different ones.
//
// The IDs of a type go up from a random start in random steps. Sorting them
// therefore gives the order of the file, which export and FindPersonEvent
// rely on: GEDCOM puts the preferred one of several births first. Each type
// has its own sequence, so one more record of a type does not change the IDs
// of the others.
type fileIDGenerator struct {
	fileHash  [sha256.Size]byte
	sequences map[EntityType]*fileIDSequence
}

type fileIDSequence struct {
	random *rand.Rand
	last   uint32
}

func newFileIDGenerator(fileHash [sha256.Size]byte) *fileIDGenerator {
	return &fileIDGenerator{fileHash: fileHash, sequences: make(map[EntityType]*fileIDSequence)}
}

// GenerateID implements IDGenerator.
func (g *fileIDGenerator) GenerateID(entityType EntityType, _ any, _ int) (string, error) {
	seq := g.sequences[entityType]
	if seq == nil {
		seed := sha256.Sum256(append(g.fileHash[:], entityType...))
		random := rand.New(rand.NewChaCha8(seed)) //nolint:gosec // repeatable IDs, not secrets
		seq = &fileIDSequence{random: random, last: random.Uint32N(fileIDStarts)}
		g.sequences[entityType] = seq
	}
	seq.last += 1 + seq.random.Uint32N(maxFileIDStep)

	return fmt.Sprintf("%s%08x", entityType.IDPrefix(), seq.last), nil
}

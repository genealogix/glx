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
	"math/rand/v2"
)

// newID returns the ID for an entity the import creates. entity may still be
// incomplete (see IDGenerator). The conversion functions have no use for a
// failure in the middle of a record, so the first one is kept in conv.idErr,
// which fails the import when the conversion ends.
func (conv *ConversionContext) newID(entityType EntityType, entity any) string {
	if conv.ids == nil {
		conv.ids = NewEntityIDAllocator(fileIDGenerator([32]byte{}), conv.GLX)
	}
	id, err := conv.ids.NewID(entityType, entity)
	if err != nil && conv.idErr == nil {
		conv.idErr = err
	}

	return id
}

// fileIDGenerator returns the importer's default generator: hex IDs that
// depend only on fileHash, the SHA-256 of the imported file, so importing the
// same file again gives the same IDs and another file gives different ones.
func fileIDGenerator(fileHash [32]byte) *HexIDGenerator {
	return NewHexIDGenerator(rand.NewChaCha8(fileHash)) //nolint:gosec // repeatable IDs, not secrets
}

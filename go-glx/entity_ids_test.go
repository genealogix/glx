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
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sequentialIDs proposes person-1, person-2, and so on, for tests that name
// the entities they expect.
type sequentialIDs map[EntityType]int

func (g sequentialIDs) GenerateID(entityType EntityType, _ any, _ int) (string, error) {
	g[entityType]++

	return entityType.IDPrefix() + strconv.Itoa(g[entityType]), nil
}

// nameIDs builds person IDs from the name, as a future generator could.
type nameIDs struct{}

func (nameIDs) GenerateID(entityType EntityType, entity any, attempt int) (string, error) {
	text := "x"
	if person, ok := entity.(*Person); ok {
		text = PersonDisplayName(person)
	}
	if attempt > 0 {
		text += " " + strconv.Itoa(attempt+1)
	}

	return EntityID(entityType.IDPrefix(), text), nil
}

// fixedID always proposes the same ID.
type fixedID string

func (g fixedID) GenerateID(EntityType, any, int) (string, error) { return string(g), nil }

const twoJohnsGEDCOM = `0 HEAD
1 GEDC
2 VERS 5.5.1
1 CHAR UTF-8
0 @I1@ INDI
1 NAME John /Smith/
1 BIRT
2 DATE 1850
2 PLAC Leeds
1 ASSO @I2@
2 RELA friend
0 @I2@ INDI
1 NAME John /Smith/
0 TRLR
`

func TestHexIDGenerator(t *testing.T) {
	gen := NewHexIDGenerator(bytes.NewReader([]byte{0xa3, 0xf8, 0xd2, 0xc1}))
	id, err := gen.GenerateID(EntityTypePersons, &Person{}, 0)
	require.NoError(t, err)
	assert.Equal(t, "person-a3f8d2c1", id)

	_, err = gen.GenerateID(EntityTypePersons, &Person{}, 0)
	require.ErrorIs(t, err, io.EOF)

	random, err := NewHexIDGenerator(nil).GenerateID(EntityTypeResearchLogs, nil, 0)
	require.NoError(t, err)
	assert.Regexp(t, `^`+EntityTypeResearchLogs.IDPrefix()+`[0-9a-f]{8}$`, random)
}

func TestEntityIDAllocator(t *testing.T) {
	t.Run("asks again when the ID is taken in any letter case", func(t *testing.T) {
		gen := NewHexIDGenerator(bytes.NewReader([]byte{0, 0, 0, 0xab, 0, 0, 0, 0xab, 0, 0, 0, 1}))
		ids := NewEntityIDAllocator(gen, &GLXFile{Persons: map[string]*Person{"Person-000000AB": {}}})
		id, err := ids.NewID(EntityTypePersons, &Person{})
		require.NoError(t, err)
		assert.Equal(t, "person-00000001", id)
	})
	t.Run("does not repeat an ID it handed out", func(t *testing.T) {
		ids := NewEntityIDAllocator(NewHexIDGenerator(bytes.NewReader(make([]byte, 4*hexIDBytes))), nil)
		_, err := ids.NewID(EntityTypePersons, &Person{})
		require.NoError(t, err)
		_, err = ids.NewID(EntityTypeEvents, &Event{})
		require.NoError(t, err, "IDs are unique within a type, not across types")
		_, err = ids.NewID(EntityTypePersons, &Person{})
		require.Error(t, err)
	})
	t.Run("gives up on a generator that repeats itself", func(t *testing.T) {
		ids := NewEntityIDAllocator(fixedID("person-a"), &GLXFile{Persons: map[string]*Person{"person-a": {}}})
		_, err := ids.NewID(EntityTypePersons, &Person{})
		require.ErrorIs(t, err, ErrEntityIDsExhausted)
	})
	t.Run("rejects an ID outside the format", func(t *testing.T) {
		for _, id := range []string{"", "a/b", "person é", strings.Repeat("a", 65)} {
			_, err := NewEntityIDAllocator(fixedID(id), nil).NewID(EntityTypePersons, &Person{})
			require.ErrorIs(t, err, ErrGeneratedIDInvalid, id)
		}
	})
}

func TestImportGEDCOM_HexIDs(t *testing.T) {
	importText := func(text string) *GLXFile {
		archive, _, err := ImportGEDCOM(strings.NewReader(text), nil)
		require.NoError(t, err)

		return archive
	}
	first := importText(twoJohnsGEDCOM)
	require.Len(t, first.Persons, 2)
	for id := range first.Persons {
		assert.Regexp(t, `^person-[0-9a-f]{8}$`, id)
	}
	for id := range first.Events {
		assert.Regexp(t, `^event-[0-9a-f]{8}$`, id)
	}
	for id := range first.Places {
		assert.Regexp(t, `^place-[0-9a-f]{8}$`, id)
	}

	assert.Equal(t, first, importText(twoJohnsGEDCOM), "the same file gives the same IDs")

	other := importText(strings.Replace(twoJohnsGEDCOM, "1850", "1851", 1))
	for id := range other.Persons {
		assert.NotContains(t, first.Persons, id, "another file gives other IDs")
	}
}

// Export and FindPersonEvent go by ID order, which must be the file's order.
func TestFileIDGenerator_IDsSortInOrderPerType(t *testing.T) {
	for file := range 50 {
		plain, mixed := newFileIDGenerator([32]byte{byte(file)}), newFileIDGenerator([32]byte{byte(file)})
		last := ""
		for range 1000 {
			id, err := plain.GenerateID(EntityTypeEvents, nil, 0)
			require.NoError(t, err)
			require.Greater(t, id, last)
			last = id

			_, err = mixed.GenerateID(EntityTypeSources, nil, 0)
			require.NoError(t, err)
			same, err := mixed.GenerateID(EntityTypeEvents, nil, 0)
			require.NoError(t, err)
			require.Equal(t, id, same, "other types must not shift the IDs of this one")
		}
	}
}

func TestImportGEDCOM_FirstBirthStaysPreferred(t *testing.T) {
	for i := range 20 {
		text := "0 HEAD\n1 GEDC\n2 VERS 5.5.1\n1 NOTE v" + strconv.Itoa(i) +
			"\n0 @I1@ INDI\n1 NAME Ann /Lee/\n1 BIRT\n2 DATE 1850\n1 BIRT\n2 DATE 1855\n0 TRLR\n"
		archive, _, err := ImportGEDCOM(strings.NewReader(text), nil)
		require.NoError(t, err)
		for id := range archive.Persons {
			_, birth := FindPersonEvent(archive, id, EventTypeBirth)
			require.NotNil(t, birth)
			assert.Equal(t, DateString("1850"), birth.Date)
		}
	}
}

func TestImportGEDCOMWithOptions_IDs(t *testing.T) {
	t.Run("the generator is given the person's name", func(t *testing.T) {
		archive, _, err := ImportGEDCOMWithOptions(strings.NewReader(twoJohnsGEDCOM), nil, ImportOptions{IDs: nameIDs{}})
		require.NoError(t, err)
		assert.Contains(t, archive.Persons, "person-john-smith")
		assert.Contains(t, archive.Persons, "person-john-smith-2")
	})
	t.Run("a failing generator fails the import", func(t *testing.T) {
		_, _, err := ImportGEDCOMWithOptions(strings.NewReader(twoJohnsGEDCOM), nil,
			ImportOptions{IDs: NewHexIDGenerator(failingReader{})})
		require.ErrorIs(t, err, errNoRandom)
	})
}

var errNoRandom = errors.New("no random bytes")

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errNoRandom }

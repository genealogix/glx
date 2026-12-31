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
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// manyPersonFiles builds an archive map of n person files, more than the
// parser pool, so the parallel parse is exercised.
func manyPersonFiles(n int) map[string][]byte {
	files := make(map[string][]byte, n)
	for i := range n {
		id := fmt.Sprintf("p-%04d", i)
		files["persons/"+id+".glx"] = fmt.Appendf(nil, "persons:\n  %s:\n    properties:\n      name:\n        value: Person %d\n", id, i)
	}

	return files
}

func TestDeserializeMultiFileFromMap_ParallelParseKeepsEveryEntity(t *testing.T) {
	files := manyPersonFiles(500)
	s := NewSerializer(&SerializerOptions{})

	glx, conflicts, err := s.DeserializeMultiFileFromMap(files)
	require.NoError(t, err)
	assert.Empty(t, conflicts)
	assert.Len(t, glx.Persons, 500)
}

func TestDeserializeMultiFileFromMap_ReportsFirstMalformedFileInSortedOrder(t *testing.T) {
	files := manyPersonFiles(500)
	files["persons/p-0410.glx"] = []byte("persons: [unclosed\n")
	files["persons/p-0099.glx"] = []byte("persons: [unclosed\n")
	s := NewSerializer(&SerializerOptions{})

	for range 5 {
		_, _, err := s.DeserializeMultiFileFromMap(files)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "p-0099.glx", "the first malformed file in sorted order is reported, every run")
	}
}

func TestDeserializeMultiFileFromMap_DuplicateWinnerIsTheFirstInSortedOrder(t *testing.T) {
	files := manyPersonFiles(300)
	files["persons/zz-dup.glx"] = []byte("persons:\n  p-0007:\n    properties:\n      name:\n        value: Later\n")
	s := NewSerializer(&SerializerOptions{})

	for range 5 {
		glx, conflicts, err := s.DeserializeMultiFileFromMap(files)
		require.NoError(t, err)
		require.Len(t, conflicts, 1)
		assert.Contains(t, conflicts[0], "p-0007")
		name := fmt.Sprint(glx.Persons["p-0007"].Properties["name"])
		assert.Contains(t, name, "Person 7", "the merge order, and so the surviving record, is the sorted file order")
	}
}

func TestRunParallel_PanicReachesTheCaller(t *testing.T) {
	for _, workers := range []int{1, 4} {
		var calls atomic.Int32
		func() {
			defer func() {
				assert.Contains(t, fmt.Sprint(recover()), "bad file", "%d workers", workers)
			}()
			runParallel(100, workers, func(i int) {
				calls.Add(1)
				if i == 99 {
					panic("bad file")
				}
			})
		}()
		assert.Equal(t, int32(100), calls.Load(), "%d workers", workers)
	}
}

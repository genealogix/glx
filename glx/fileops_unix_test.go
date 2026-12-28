//go:build unix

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
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAtomicCreateFile_RespectsUmask(t *testing.T) {
	const childEnv = "GLX_CREATE_UMASK_TEST_CHILD"
	if os.Getenv(childEnv) == "" {
		// Umask is process-wide. Keep the change away from other test writers.
		command := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAtomicCreateFile_RespectsUmask$")
		command.Env = append(os.Environ(), childEnv+"=1")
		output, err := command.CombinedOutput()
		require.NoError(t, err, string(output))

		return
	}

	path := filepath.Join(t.TempDir(), "entity.glx")
	previous := syscall.Umask(0o077)
	defer syscall.Umask(previous)
	require.NoError(t, atomicCreateFile(path, []byte("private"), filePermissions))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

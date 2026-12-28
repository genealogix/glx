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

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	glxlib "github.com/genealogix/glx/go-glx"
)

// hexID matches the part after the entity type in an ID the CLI makes up.
const hexID = "[0-9a-f]{8}"

// TestAdd_ProgressLineIsSingular pins the user-facing shape of the "Adding"
// line. It used to interpolate the plural EntityType — the YAML key and
// directory name — straight against the ID ("Adding persons person-x"), which
// reads as a list rather than a sentence. See issue #1276.
func TestAdd_ProgressLineIsSingular(t *testing.T) {
	archive := copyExample(t, "basic-family")

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "person",
			args: []string{"add", "person", "--given", "Michael David", "--surname", "Hollnagel"},
			want: "Adding person: person-",
		},
		{
			name: "place",
			args: []string{"add", "place", "--name", "Liepen", "--type", "locality"},
			want: "Adding place: place-",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := runGLX(t, archive, tc.args...)

			require.Equal(t, 0, res.exitCode, res.stderr)
			// Progress is diagnostic output on stderr; stdout is the ID alone.
			assert.Regexp(t, "(?m)^"+tc.want+hexID+"$", res.stderr)
			assert.NotContains(t, res.stdout, "Adding")
		})
	}
}

// TestAdd_LastStdoutLineIsTheBareID guards the documented contract for
// `id=$(glx add …)`: the progress line may change wording, the ID echo may
// not. See issue #1276.
func TestAdd_LastStdoutLineIsTheBareID(t *testing.T) {
	archive := copyExample(t, "basic-family")

	res := runGLX(t, archive, "add", "person", "--given", "Anna", "--surname", "Jungk")

	require.Equal(t, 0, res.exitCode, res.stderr)
	lines := strings.Split(strings.TrimRight(res.stdout, "\n"), "\n")
	assert.Regexp(t, "^person-"+hexID+"$", lines[len(lines)-1])
}

// TestAdd_QuietDropsTheProgressLineButKeepsTheID checks that the progress line
// is diagnostic output (suppressed by --quiet) while the ID echo survives for
// shell capture. See issue #1276.
func TestAdd_QuietDropsTheProgressLineButKeepsTheID(t *testing.T) {
	archive := copyExample(t, "basic-family")

	res := runGLX(t, archive, "--quiet", "add", "person", "--given", "Quiet", "--surname", "Person")

	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.NotContains(t, res.stdout, "Adding")
	assert.Regexp(t, "^person-"+hexID+"\n$", res.stdout)
}

// Each add subcommand run against basic-family creates exactly one file named
// after the new ID and touches nothing else. Without --id the ID is hex.
func TestAdd_EachSubcommandCreatesExactlyOneFile(t *testing.T) {
	cases := []struct {
		name string
		args []string
		id   string // pattern
		dir  string
	}{
		{"person", []string{"person", "--given", "Jane", "--surname", "Doe", "--sex", "female"}, "person-" + hexID, "persons"},
		{"place", []string{"place", "--name", "Chatham", "--type", "city", "--parent", "place-illinois"}, "place-" + hexID, "places"},
		{"event", []string{"event", "--type", "death", "--date", "1920", "--principal", "person-robert-thompson", "--place", "place-springfield"}, "event-" + hexID, "events"},
		{"repository", []string{"repository", "--name", "State Archive", "--type", "archive"}, "repository-" + hexID, "repositories"},
		{"source", []string{"source", "--title", "Illinois Deaths", "--type", "vital_record"}, "source-" + hexID, "sources"},
		{"citation", []string{"citation", "--source", "source-sangamon-births", "--id", "citation-e2e", "--locator", "p. 9"}, "citation-e2e", "citations"},
		{"relationship", []string{"relationship", "--type", "parent_child", "--parent", "person-robert-thompson", "--child", "person-mary-thompson"}, "relationship-" + hexID, "relationships"},
		{"assertion", []string{"assertion", "--subject-person", "person-mary-thompson", "--property", "sex", "--value", "female", "--citation", "citation-robert-birth"}, "assertion-" + hexID, "assertions"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archive := copyExample(t, "basic-family")
			before := snapshotTree(t, archive)

			res := runGLX(t, archive, append([]string{"add"}, tc.args...)...)

			require.Equal(t, 0, res.exitCode, res.stderr)
			require.Regexp(t, "^"+tc.id+"\n$", res.stdout, "stdout must be the created ID and nothing else")
			id := strings.TrimSpace(res.stdout)
			assert.Contains(t, res.stderr, "Adding "+tc.name+": "+id)
			diff := diffTrees(before, snapshotTree(t, archive))
			assert.Empty(t, diff.changed)
			assert.Equal(t, []string{tc.dir + "/" + id + ".glx"}, diff.created)
			assert.Empty(t, diff.removed)
			assertArchiveValid(t, archive)
		})
	}
}

// The documented `pid=$(glx add person …)` capture: stdout carries only the ID
// with and without --quiet, and --quiet silences the progress line.
func TestAdd_StdoutIsOnlyTheID(t *testing.T) {
	archive := copyExample(t, "basic-family")

	plain := runGLX(t, archive, "add", "person", "--given", "Anna", "--surname", "Müller")
	require.Equal(t, 0, plain.exitCode, plain.stderr)
	assert.Regexp(t, "^person-"+hexID+"\n$", plain.stdout)

	quiet := runGLX(t, archive, "add", "person", "--given", "Otto", "--surname", "Müller", "--quiet")
	require.Equal(t, 0, quiet.exitCode, quiet.stderr)
	assert.Regexp(t, "^person-"+hexID+"\n$", quiet.stdout)
	assert.Empty(t, quiet.stderr, "--quiet silences the progress line")
}

func TestAdd_ArchiveFlagFromOutside(t *testing.T) {
	archive := copyExample(t, "basic-family")

	res := runGLX(t, t.TempDir(), "add", "person", "--given", "Jane", "--surname", "Doe", "--archive", archive)

	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.FileExists(t, filepath.Join(archive, "persons", strings.TrimSpace(res.stdout)+".glx"))
}

func TestAdd_DryRunWritesNothing(t *testing.T) {
	archive := copyExample(t, "basic-family")
	before := snapshotTree(t, archive)

	res := runGLX(t, archive, "add", "person", "--given", "Jane", "--surname", "Doe", "--dry-run")

	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Regexp(t, "^person-"+hexID+"\n$", res.stdout, "a dry run still reports an ID")
	assert.Contains(t, res.stderr, "dry run")
	assertTreeUnchanged(t, before, archive)
}

// A second add of the same person does not overwrite the first. An explicit --id that is taken is refused unless --force.
func TestAdd_IDCollisions(t *testing.T) {
	archive := copyExample(t, "basic-family")
	first := runGLX(t, archive, "add", "person", "--id", "person-jane-doe", "--given", "Jane", "--surname", "Doe")
	require.Equal(t, 0, first.exitCode, first.stderr)

	second := runGLX(t, archive, "add", "person", "--given", "Jane", "--surname", "Doe")
	require.Equal(t, 0, second.exitCode, second.stderr)
	assert.Regexp(t, "^person-"+hexID+"\n$", second.stdout)

	before := snapshotTree(t, archive)
	taken := runGLX(t, archive, "add", "person", "--id", "person-jane-doe", "--given", "Other")
	assertExitWithStderr(t, taken, "already exists (use --force to overwrite)")
	assertTreeUnchanged(t, before, archive)

	forced := runGLX(t, archive, "add", "person", "--id", "person-jane-doe", "--given", "Other", "--force")
	require.Equal(t, 0, forced.exitCode, forced.stderr)
	diff := diffTrees(before, snapshotTree(t, archive))
	assert.Equal(t, []string{"persons/person-jane-doe.glx"}, diff.changed)
	assert.Empty(t, diff.created)
}

func TestAdd_InvalidInputFailsWithoutWriting(t *testing.T) {
	archive := copyExample(t, "basic-family")
	before := snapshotTree(t, archive)

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"unknown vocabulary value", []string{"event", "--type", "bogus_type"}, `event_types="bogus_type"`},
		{"dangling reference", []string{"event", "--type", "death", "--principal", "person-nobody"}, `persons "person-nobody"`},
		{"stray positional argument", []string{"person", "extra", "--given", "A"}, `unknown command "extra" for "glx add person"`},
		{"unknown subcommand", []string{"bogus"}, `unknown command "bogus" for "glx add"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertExitWithStderr(t, runGLX(t, archive, append([]string{"add"}, tc.args...)...), tc.want)
		})
	}
	assertTreeUnchanged(t, before, archive)
}

func TestAdd_MissingArchivePathFails(t *testing.T) {
	res := runGLX(t, t.TempDir(), "add", "person", "--given", "A", "--archive", "does-not-exist")

	assertExitWithStderr(t, res, "does-not-exist")
	assert.Empty(t, res.stdout, "no ID is echoed when nothing was created")
}

func TestAdd_OccupiedDestinationIsPreserved(t *testing.T) {
	archive := copyExample(t, "basic-family")
	path := filepath.Join(archive, "places", "place-occupied.glx")
	// A valid archive fragment with no matching entity still occupies the path.
	require.NoError(t, os.WriteFile(path, []byte("# keep this file\n{}\n"), 0o644))
	before := snapshotTree(t, archive)
	res := runGLX(t, archive, "add", "place", "--id", "place-occupied", "--name", "Occupied")
	assertExitWithStderr(t, res, "destination occupied")
	assert.Empty(t, res.stdout)
	assertTreeUnchanged(t, before, archive)
}

func TestAdd_ForceKeepsOriginalLayout(t *testing.T) {
	archive := copyExample(t, "basic-family")
	path := filepath.Join(archive, "places", "custom.glx")
	require.NoError(t, os.WriteFile(path, []byte("places:\n  place-one:\n    name: One\n  place-two:\n    name: Two\n"), 0o600))
	before := snapshotTree(t, archive)
	res := runGLX(t, archive, "add", "place", "--id", "place-one", "--name", "Updated", "--force")
	require.Equal(t, 0, res.exitCode, res.stderr)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "name: Updated")
	assert.Contains(t, string(data), "name: Two")
	diff := diffTrees(before, snapshotTree(t, archive))
	assert.Equal(t, []string{"places/custom.glx"}, diff.changed)
	assert.Empty(t, diff.created)
	assert.Empty(t, diff.removed)
	assertArchiveValid(t, archive)
}

func TestAdd_PlaceForcePreservesDatedValues(t *testing.T) {
	archive := temporalParentArchive(t)
	path := filepath.Join(archive, "places", "place-springfield.glx")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	data = append(data, []byte("    properties:\n      population:\n        - {value: 100, date: '1815'}\n    latitude: 39.8\n    longitude: -89.6\n")...)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	var original glxlib.GLXFile
	require.NoError(t, yaml.Unmarshal(data, &original))
	before := snapshotTree(t, archive)

	res := runGLX(t, archive, "add", "place", "--id", "place-springfield", "--force", "--name", "Updated Springfield", "--note", "Seat moved")
	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Equal(t, "place-springfield\n", res.stdout)
	data, err = os.ReadFile(path)
	require.NoError(t, err)
	var updated glxlib.GLXFile
	require.NoError(t, yaml.Unmarshal(data, &updated))
	previous, current := original.Places["place-springfield"], updated.Places["place-springfield"]
	assert.Equal(t, "Updated Springfield", current.Name)
	assert.Equal(t, previous.ParentHistory, current.ParentHistory)
	assert.Equal(t, previous.Properties, current.Properties)
	assert.Equal(t, previous.Type, current.Type)
	assert.Equal(t, previous.Latitude, current.Latitude)
	assert.Equal(t, previous.Longitude, current.Longitude)
	assert.Equal(t, glxlib.NoteList{"Seat moved"}, current.Notes)
	diff := diffTrees(before, snapshotTree(t, archive))
	assert.Equal(t, []string{"places/place-springfield.glx"}, diff.changed)
	assert.Empty(t, diff.created)
	assert.Empty(t, diff.removed)
	assertArchiveValid(t, archive)
}

func TestAdd_PlaceForceRefusesDatedParentReplacement(t *testing.T) {
	archive := temporalParentArchive(t)
	before := snapshotTree(t, archive)
	args := []string{"add", "place", "--id", "place-springfield", "--force", "--name", "Updated Springfield", "--parent", "place-illinois"}
	for _, extra := range [][]string{nil, {"--dry-run"}, {"--skip-validate"}} {
		res := runGLX(t, archive, append(args, extra...)...)
		assertExitWithStderr(t, res, "--parent cannot replace a dated parent history")
		assert.Empty(t, res.stdout)
		assertTreeUnchanged(t, before, archive)
	}
}

func TestAdd_ChainedCaptureBuildsValidArchive(t *testing.T) {
	// The workflow the add help documents: capture each ID and feed it to the
	// next command.
	archive := copyExample(t, "basic-family")
	capture := func(args ...string) string {
		t.Helper()
		res := runGLX(t, archive, append([]string{"add"}, args...)...)
		require.Equal(t, 0, res.exitCode, res.stderr)

		return strings.TrimSpace(res.stdout)
	}

	person := capture("person", "--given", "Johann", "--surname", "Jungk", "--sex", "male")
	place := capture("place", "--name", "Enkirch", "--type", "town")
	event := capture("event", "--type", "christening", "--date", "1725-02-25", "--place", place, "--principal", person)

	data, err := os.ReadFile(filepath.Join(archive, "events", event+".glx"))
	require.NoError(t, err)
	assert.Contains(t, string(data), "person: "+person)
	assert.Contains(t, string(data), "place: "+place)
	assertArchiveValid(t, archive)
}

// TestAdd_DuplicateRelationship walks the reproduction from #1506: a second
// parent_child relationship between the same parent and child is refused
// without --force, reported by validate when forced in, and drawn once by
// ancestors.
func TestAdd_DuplicateRelationship(t *testing.T) {
	work := t.TempDir()
	require.Equal(t, 0, runGLX(t, work, "init", "a", "--no-git").exitCode)
	archive := filepath.Join(work, "a")

	for _, args := range [][]string{
		{"add", "person", "--id", "p-f", "--given", "Hans", "--surname", "X", "--sex", "male"},
		{"add", "person", "--id", "p-c", "--given", "Ann", "--surname", "X", "--sex", "female"},
		{"add", "relationship", "--id", "rel-1", "--type", "parent_child", "--parent", "p-f", "--child", "p-c"},
	} {
		res := runGLX(t, archive, args...)
		require.Equal(t, 0, res.exitCode, res.stderr)
	}

	dup := make([]string, 0, 11)
	dup = append(dup, "add", "relationship", "--id", "rel-2", "--type", "parent_child", "--parent", "p-f", "--child", "p-c")
	before := snapshotTree(t, archive)
	res := runGLX(t, archive, dup...)
	assertTreeUnchanged(t, before, archive)
	assert.NotEqual(t, 0, res.exitCode)
	assert.Contains(t, res.stderr, "rel-1")
	assert.Contains(t, res.stderr, "--force")

	res = runGLX(t, archive, append(dup, "--force")...)
	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Contains(t, res.stderr, "rel-2 duplicates rel-1")

	res = runGLX(t, archive, "validate")
	assert.Contains(t, res.stdout+res.stderr, "relationships[rel-2]: duplicates relationships[rel-1]")

	res = runGLX(t, archive, "ancestors", "p-c")
	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Equal(t, 1, strings.Count(res.stdout, "p-f"), res.stdout)
}

// TestAddEvent_RepeatedPrincipal guards #1634: each --principal adds a
// participant, where only the last one used to be written.
func TestAddEvent_RepeatedPrincipal(t *testing.T) {
	archive := t.TempDir()
	require.Zero(t, runGLX(t, archive, "init", "--no-git").exitCode)
	for _, id := range []string{"p-a", "p-b"} {
		require.Zero(t, runGLX(t, archive, "add", "person", "--id", id, "--given", id).exitCode)
	}

	res := runGLX(t, archive, "add", "event", "--type", "marriage", "--date", "1572-11-10",
		"--principal", "p-a", "--principal", "p-b", "--participant", "p-a:principal")

	require.Zero(t, res.exitCode, res.stderr)
	id := strings.TrimSpace(res.stdout)
	data, err := os.ReadFile(filepath.Join(archive, "events", id+".glx"))
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(string(data), "person: "), string(data))
	assert.Contains(t, string(data), "- person: p-a\n        role: principal\n      - person: p-b\n        role: principal")
	assertArchiveValid(t, archive)

	missing := runGLX(t, archive, "add", "event", "--type", "marriage", "--principal", "p-a", "--principal", "p-none")
	assertExitWithStderr(t, missing, "p-none")

	// An unset shell variable is an error, not a participant silently left out.
	before := snapshotTree(t, archive)
	for _, args := range [][]string{
		{"--principal", ""},
		{"--principal", "p-a", "--principal", ""},
		{"--principal", "", "--principal", "p-b"},
		{"--principal", "", "--participant", "p-a:groom"},
	} {
		empty := runGLX(t, archive, append([]string{"add", "event", "--type", "marriage"}, args...)...)
		assertExitWithStderr(t, empty, "--principal must name a person ID")
	}
	assert.Equal(t, before, snapshotTree(t, archive))
}

// Reproduce #1513 through init's embedded vocabulary, add's flag handling,
// persisted sources, and validation. Also cover the standard-vocabulary
// fallback when an archive has no source-types vocabulary of its own.
func TestAdd_SourcePublicationKinds(t *testing.T) {
	titles := map[string]string{
		"article": "Seven Years' War (Wikipedia)",
		"website": "Leeds Local History Website",
	}
	for _, vocabulary := range []string{"initialized", "standard fallback"} {
		t.Run(vocabulary, func(t *testing.T) {
			parent := t.TempDir()
			init := runGLX(t, parent, "init", "references", "--no-git")
			require.Equal(t, 0, init.exitCode, init.stdout+init.stderr)
			archive := filepath.Join(parent, "references")
			if vocabulary == "standard fallback" {
				require.NoError(t, os.Remove(filepath.Join(archive, "vocabularies", "source-types.glx")))
			}

			for _, sourceType := range []string{"article", "website"} {
				id := "source-" + sourceType
				before := snapshotTree(t, archive)
				res := runGLX(t, archive, "add", "source", "--id", id,
					"--title", titles[sourceType], "--type", sourceType)
				require.Equal(t, 0, res.exitCode, res.stdout+res.stderr)
				assert.Equal(t, id+"\n", res.stdout)

				data, err := os.ReadFile(filepath.Join(archive, "sources", id+".glx"))
				require.NoError(t, err)
				assert.Contains(t, string(data), "type: "+sourceType+"\n")
				diff := diffTrees(before, snapshotTree(t, archive))
				assert.Equal(t, []string{"sources/" + id + ".glx"}, diff.created)
				assert.Empty(t, diff.changed)
				assert.Empty(t, diff.removed)
			}
			assertArchiveValid(t, archive)
		})
	}
}

// New standard types must not silently extend an archive-owned vocabulary.
func TestAdd_SourcePublicationKindsRespectArchiveVocabulary(t *testing.T) {
	archive := copyExample(t, "basic-family")
	vocabPath := filepath.Join(archive, "vocabularies", "source-types.glx")
	require.NoError(t, os.WriteFile(vocabPath, []byte("source_types:\n  book:\n    label: Book\n"), 0o644))
	before := snapshotTree(t, archive)

	for _, sourceType := range []string{"article", "website"} {
		res := runGLX(t, archive, "add", "source", "--title", "Reference work", "--type", sourceType)
		assertExitWithStderr(t, res, `source_types="`+sourceType+`"`)
		assert.Contains(t, res.stderr, "standard source type missing from this archive's vocabularies/source-types.glx")
	}
	assertTreeUnchanged(t, before, archive)
}

// TestAddAssertion_Existential covers #1376: evidence with no property or
// participant asserts that the subject exists, and proof reads it.
func TestAddAssertion_Existential(t *testing.T) {
	archive := t.TempDir()
	for _, args := range [][]string{
		{"init", "--no-git"},
		{"add", "person", "--id", "p-parent", "--given", "Parent", "--sex", "male"},
		{"add", "person", "--id", "p-child", "--given", "Child"},
		{"add", "relationship", "--id", "rel-pc", "--type", "parent_child", "--parent", "p-parent", "--child", "p-child"},
		{"add", "source", "--id", "s-1", "--title", "Register"},
	} {
		res := runGLX(t, archive, args...)
		require.Zero(t, res.exitCode, res.stderr)
	}

	uncited := runGLX(t, archive, "add", "assertion", "--subject-relationship", "rel-pc")
	assertExitWithStderr(t, uncited, "at least one --source, --citation or --media")

	// Empty flag values, as from an unset shell variable, are refused.
	before := snapshotTree(t, archive)
	for _, extra := range [][]string{
		{"--participant", "", "--source", "s-1"},
		{"--property", "", "--value", "", "--source", "s-1"},
		{"--source", "", "--skip-validate"},
		{"--citation", "", "--skip-validate"},
		{"--media", "", "--skip-validate"},
	} {
		args := append([]string{"add", "assertion", "--subject-relationship", "rel-pc"}, extra...)
		assertExitWithStderr(t, runGLX(t, archive, args...), "an assertion needs")
	}
	emptyBesideValid := runGLX(t, archive, "add", "assertion", "--subject-relationship", "rel-pc", "--source", "s-1", "--citation", "", "--skip-validate")
	assertExitWithStderr(t, emptyBesideValid, "must not be empty")
	assertTreeUnchanged(t, before, archive)

	res := runGLX(t, archive, "add", "assertion", "--subject-relationship", "rel-pc", "--source", "s-1", "--status", "proven")
	require.Zero(t, res.exitCode, res.stderr)
	data, err := os.ReadFile(filepath.Join(archive, "assertions", strings.TrimSpace(res.stdout)+".glx"))
	require.NoError(t, err)
	assert.NotContains(t, string(data), "property:")
	assertArchiveValid(t, archive)

	proof := runGLX(t, archive, "proof", "p-child", "--question", "parentage")
	require.Zero(t, proof.exitCode, proof.stderr)
	assert.Contains(t, proof.stdout, "Conclusion: PROVEN")
}

func TestAdd_PlaceForceBlankNameKeepsName(t *testing.T) {
	archive := copyExample(t, "basic-family")
	path := filepath.Join(archive, "places", "place-named.glx")
	require.NoError(t, os.WriteFile(path, []byte("places:\n  place-named:\n    name: Foo\n"), 0o644))
	res := runGLX(t, archive, "add", "place", "--id", "place-named", "--force", "--name", "  ", "--type", "city")
	require.Equal(t, 0, res.exitCode, res.stderr)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "name: Foo")
	assertArchiveValid(t, archive)
}

func TestAdd_ForceKeepsNeighborContent(t *testing.T) {
	archive := copyExample(t, "basic-family")
	path := filepath.Join(archive, "places", "custom.glx")
	content := "# header\nplaces:\n  place-one:\n    name: One\n  # remark about Two\n  place-two:\n    name: Two # inline\n    custom_field: keep\n"
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	res := runGLX(t, archive, "add", "place", "--id", "place-one", "--force", "--type", "city")
	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.NotContains(t, res.stderr, "Warning")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, strings.Replace(content, "name: One\n", "name: One\n    type: city\n", 1), string(data))
}

func TestAdd_ForceWarnsWhenLayoutIsLost(t *testing.T) {
	archive := copyExample(t, "basic-family")
	path := filepath.Join(archive, "places", "alias.glx")
	require.NoError(t, os.WriteFile(path, []byte("places:\n  place-one: &one\n    name: One\n  place-two: *one\n"), 0o644))
	res := runGLX(t, archive, "add", "place", "--id", "place-one", "--force", "--type", "city")
	require.Equal(t, 0, res.exitCode, res.stderr)
	assert.Contains(t, res.stderr, "places/alias.glx was rewritten")
}

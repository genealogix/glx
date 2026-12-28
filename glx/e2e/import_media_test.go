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
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	glxlib "github.com/genealogix/glx/go-glx"
)

func TestImport_MediaFilenameCollisionsPreserveBytes(t *testing.T) {
	tests := []struct {
		name  string
		input []string
		want  []string
	}{
		{"natural before generated", []string{"photo.jpg", "photo-2.jpg", "photo.jpg"}, []string{"photo.jpg", "photo-2.jpg", "photo-3.jpg"}},
		{"natural first", []string{"photo-2.jpg", "photo.jpg", "photo.jpg"}, []string{"photo-2.jpg", "photo.jpg", "photo-3.jpg"}},
		{"generated before natural", []string{"photo.jpg", "photo.jpg", "photo-2.jpg"}, []string{"photo.jpg", "photo-2.jpg", "photo-2-2.jpg"}},
		{"multiple occupied suffixes", []string{"photo.jpg", "photo-2.jpg", "photo-3.jpg", "photo.jpg"}, []string{"photo.jpg", "photo-2.jpg", "photo-3.jpg", "photo-4.jpg"}},
		{"case equivalent", []string{"Photo.jpg", "photo.jpg"}, []string{"Photo.jpg", "photo-2.jpg"}},
		{"extension case", []string{"photo.JPG", "photo.jpg"}, []string{"photo.JPG", "photo-2.jpg"}},
		{"unicode normalization", []string{"Caf\u00e9.jpg", "Cafe\u0301.jpg"}, []string{"Caf\u00e9.jpg", "Cafe\u0301-2.jpg"}},
		{"unicode case folding", []string{"\u0390.jpg", "\u03aa\u0301.jpg"}, []string{"\u0390.jpg", "\u03aa\u0301-2.jpg"}},
	}
	for _, tt := range tests {
		for _, extension := range []string{"ged", "gdz"} {
			for _, format := range []string{"multi", "single"} {
				t.Run(tt.name+"/"+extension+"/"+format, func(t *testing.T) {
					work := t.TempDir()
					var gedcom strings.Builder
					version := "5.5.1"
					if extension == "gdz" {
						version = "7.0"
					}
					fmt.Fprintf(&gedcom, "0 HEAD\n1 GEDC\n2 VERS %s\n", version)
					var bundle bytes.Buffer
					writer := zip.NewWriter(&bundle)
					payloads := make([][]byte, len(tt.input))
					colors := []color.RGBA{{R: 240, A: 255}, {G: 240, A: 255}, {B: 240, A: 255}, {R: 240, G: 240, A: 255}}
					for i, name := range tt.input {
						relPath := fmt.Sprintf("source-%d/%s", i+1, name)
						img := image.NewRGBA(image.Rect(0, 0, 16, 16))
						for y := range 16 {
							for x := range 16 {
								img.SetRGBA(x, y, colors[i])
							}
						}
						var encoded bytes.Buffer
						require.NoError(t, jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 90}))
						payloads[i] = encoded.Bytes()
						path := filepath.Join(work, filepath.FromSlash(relPath))
						require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
						require.NoError(t, os.WriteFile(path, payloads[i], 0o600))
						entry, err := writer.Create(relPath)
						require.NoError(t, err)
						_, err = entry.Write(payloads[i])
						require.NoError(t, err)
						fmt.Fprintf(&gedcom, "0 @M%d@ OBJE\n1 FILE %s\n2 FORM image/jpeg\n2 TITL Image %d\n", i+1, relPath, i+1)
					}
					gedcom.WriteString("0 TRLR\n")
					entry, err := writer.Create("gedcom.ged")
					require.NoError(t, err)
					_, err = entry.Write([]byte(gedcom.String()))
					require.NoError(t, err)
					require.NoError(t, writer.Close())
					input := []byte(gedcom.String())
					if extension == "gdz" {
						input = bundle.Bytes()
					}
					src := filepath.Join(work, "collision."+extension)
					require.NoError(t, os.WriteFile(src, input, 0o600))
					output := filepath.Join(work, "archive")
					mediaRoot := output
					if format == "single" {
						output += ".glx"
						mediaRoot = work
					}
					res := runGLX(t, work, "import", src, "-o", output, "--format", format)
					require.Equal(t, 0, res.exitCode, res.stderr)
					assert.NotContains(t, res.stdout, "Warning:")
					files := []string{output}
					if format == "multi" {
						files, err = filepath.Glob(filepath.Join(output, "media", "*.glx"))
						require.NoError(t, err)
					}
					media := make(map[string]*glxlib.Media)
					for _, file := range files {
						data, readErr := os.ReadFile(file)
						require.NoError(t, readErr)
						var fragment glxlib.GLXFile
						require.NoError(t, yaml.Unmarshal(data, &fragment))
						maps.Copy(media, fragment.Media)
					}
					require.Len(t, media, len(tt.input))
					seenHashes := make(map[[32]byte]bool)
					for i, want := range tt.want {
						title := fmt.Sprintf("Image %d", i+1)
						var entity *glxlib.Media
						for _, m := range media {
							if m.Title == title {
								entity = m
							}
						}
						require.NotNil(t, entity, title)
						assert.Equal(t, "media/files/"+want, entity.URI, title)
						actual, readErr := os.ReadFile(filepath.Join(mediaRoot, filepath.FromSlash(entity.URI)))
						require.NoError(t, readErr)
						assert.Equal(t, payloads[i], actual, "%s must retain its own image", title)
						seenHashes[sha256.Sum256(actual)] = true
					}
					assert.Len(t, seenHashes, len(tt.input), "every distinct source image must survive")
					copied, err := os.ReadDir(filepath.Join(mediaRoot, "media", "files"))
					require.NoError(t, err)
					assert.Len(t, copied, len(tt.input))
					validation := runGLX(t, work, "validate", output)
					require.Equal(t, 0, validation.exitCode, validation.stderr)
				})
			}
		}
	}
}

func TestImport_PreservesExistingMediaFiles(t *testing.T) {
	for _, extension := range []string{"ged", "gdz"} {
		for _, format := range []string{"multi", "single"} {
			t.Run(extension+"/"+format, func(t *testing.T) {
				work := t.TempDir()
				firstBytes := mediaTestJPEG(t, color.RGBA{R: 240, A: 255})
				secondBytes := mediaTestJPEG(t, color.RGBA{B: 240, A: 255})
				first := writeMediaTestInput(t, work, "first", extension, "Photo.JPG", firstBytes)
				second := writeMediaTestInput(t, work, "second", extension, "photo.jpg", secondBytes)
				outputDir := filepath.Join(work, "output")
				require.NoError(t, os.MkdirAll(outputDir, 0o755))
				firstOutput := filepath.Join(outputDir, "archive")
				secondOutput := firstOutput
				mediaRoot := firstOutput
				if format == "single" {
					firstOutput = filepath.Join(outputDir, "first.glx")
					secondOutput = filepath.Join(outputDir, "second.glx")
					mediaRoot = outputDir
				}

				res := runGLX(t, work, "import", first, "-o", firstOutput, "--format", format)
				require.Equal(t, 0, res.exitCode, res.stderr)
				res = runGLX(t, work, "import", second, "-o", secondOutput, "--format", format)
				require.Equal(t, 0, res.exitCode, res.stderr)
				media := importedMediaEntity(t, secondOutput, format, "media/files/photo-2.jpg")
				actual, err := os.ReadFile(filepath.Join(mediaRoot, filepath.FromSlash(media.URI)))
				require.NoError(t, err)
				require.Equal(t, secondBytes, actual)
				original, err := os.ReadFile(filepath.Join(mediaRoot, "media", "files", "Photo.JPG"))
				require.NoError(t, err)
				require.Equal(t, firstBytes, original, "prior import's image must survive")
				if format == "single" {
					importedMediaEntity(t, firstOutput, format, "media/files/Photo.JPG")
				}
			})
		}
	}
}

func TestImport_GEDCOM7DestinationCollisionKeepsDecodedOriginalName(t *testing.T) {
	const encoded = "CharlotteBront%C3%AB.jpg"
	const decoded = "CharlotteBrontë.jpg"
	for _, extension := range []string{"ged", "gdz"} {
		for _, format := range []string{"multi", "single"} {
			t.Run(extension+"/"+format, func(t *testing.T) {
				work := t.TempDir()
				gedcom := "0 HEAD\n1 GEDC\n2 VERS 7.0\n0 @M1@ OBJE\n1 FILE media/files/" + encoded + "\n2 FORM image/jpeg\n0 TRLR\n"
				sourceBytes := mediaTestJPEG(t, color.RGBA{G: 240, A: 255})
				src := writeMediaTestArchive(t, filepath.Join(work, "source"), extension, gedcom, "media/files/"+decoded, sourceBytes)
				outputRoot := filepath.Join(work, "output")
				output := outputRoot
				if format == "single" {
					output = filepath.Join(outputRoot, "archive.glx")
				}
				filesDir := filepath.Join(outputRoot, "media", "files")
				require.NoError(t, os.MkdirAll(filesDir, 0o755))
				originalBytes := []byte("already present")
				// The archive names the file decoded (#1152), so that is the
				// spelling an earlier import occupies.
				require.NoError(t, os.WriteFile(filepath.Join(filesDir, decoded), originalBytes, 0o600))

				res := runGLX(t, work, "import", src, "-o", output, "--format", format)
				require.Equal(t, 0, res.exitCode, res.stderr)
				media := importedMediaEntity(t, output, format, "media/files/CharlotteBrontë-2.jpg")
				require.Equal(t, decoded, media.Properties[glxlib.MediaPropertyOriginalFilename])
				actual, err := os.ReadFile(filepath.Join(outputRoot, filepath.FromSlash(media.URI)))
				require.NoError(t, err)
				require.Equal(t, sourceBytes, actual)
				prior, err := os.ReadFile(filepath.Join(filesDir, decoded))
				require.NoError(t, err)
				require.Equal(t, originalBytes, prior)
			})
		}
	}
}

func TestImport_MixedFileAndBLOBDestinations(t *testing.T) {
	for _, extension := range []string{"ged", "gdz"} {
		for _, format := range []string{"multi", "single"} {
			t.Run(extension+"/"+format, func(t *testing.T) {
				work := t.TempDir()
				fileBytes := []byte{1, 2, 3, 4}
				gedcom := "0 HEAD\n1 GEDC\n2 VERS 5.5.1\n2 FORM LINEAGE-LINKED\n1 CHAR UTF-8\n" +
					"0 @M1@ OBJE\n1 FILE scan.bin\n" +
					"0 @M2@ OBJE\n1 FORM PICT\n1 BLOB\n2 CONT ....\n0 TRLR\n"
				src := writeMediaTestArchive(t, work, extension, gedcom, "scan.bin", fileBytes)
				output := filepath.Join(work, "archive")
				mediaRoot := output
				if format == "single" {
					output += ".glx"
					mediaRoot = work
				}
				// The BLOB's file is named after its media ID. Occupy that name.
				blobName := ""
				for _, name := range trialImportFiles(t, src, filepath.Join("media", "files")) {
					if name != "scan.bin" {
						blobName = strings.TrimSuffix(name, ".bin")
					}
				}
				require.Regexp(t, `^blob-media-[0-9a-f]{8}$`, blobName)
				filesDir := filepath.Join(mediaRoot, "media", "files")
				require.NoError(t, os.MkdirAll(filesDir, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(filesDir, blobName+".bin"), []byte("occupied"), 0o600))
				res := runGLX(t, work, "import", src, "-o", output, "--format", format)
				require.Equal(t, 0, res.exitCode, res.stderr)
				fileMedia := importedMediaEntity(t, output, format, "media/files/scan.bin")
				blobMedia := importedMediaEntity(t, output, format, "media/files/"+blobName+"-2.bin")
				fileActual, err := os.ReadFile(filepath.Join(mediaRoot, filepath.FromSlash(fileMedia.URI)))
				require.NoError(t, err)
				require.Equal(t, fileBytes, fileActual)
				blobActual, err := os.ReadFile(filepath.Join(mediaRoot, filepath.FromSlash(blobMedia.URI)))
				require.NoError(t, err)
				require.Equal(t, []byte{0, 0, 0}, blobActual)
				before, err := os.ReadDir(filepath.Join(mediaRoot, "media", "files"))
				require.NoError(t, err)
				res = runGLX(t, work, "import", src, "-o", output, "--format", format)
				require.Equal(t, 0, res.exitCode, res.stderr)
				after, err := os.ReadDir(filepath.Join(mediaRoot, "media", "files"))
				require.NoError(t, err)
				require.Len(t, after, len(before), "re-import must reuse both FILE and BLOB bytes")
				importedMediaEntity(t, output, format, fileMedia.URI)
				importedMediaEntity(t, output, format, blobMedia.URI)
			})
		}
	}
}

func TestImport_FileAndBLOBOnSameMediaKeepActiveFileURI(t *testing.T) {
	for _, extension := range []string{"ged", "gdz"} {
		for _, format := range []string{"multi", "single"} {
			t.Run(extension+"/"+format, func(t *testing.T) {
				work := t.TempDir()
				fileBytes := []byte{1, 2, 3, 4}
				gedcom := "0 HEAD\n1 GEDC\n2 VERS 5.5.1\n2 FORM LINEAGE-LINKED\n1 CHAR UTF-8\n" +
					"0 @M1@ OBJE\n1 FILE scan.bin\n1 BLOB\n2 CONT ....\n0 TRLR\n"
				src := writeMediaTestArchive(t, filepath.Join(work, "source"), extension, gedcom, "scan.bin", fileBytes)
				outputRoot := filepath.Join(work, "output")
				output := outputRoot
				if format == "single" {
					output = filepath.Join(outputRoot, "archive.glx")
				}
				filesDir := filepath.Join(outputRoot, "media", "files")
				require.NoError(t, os.MkdirAll(filesDir, 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(filesDir, "scan.bin"), []byte("occupied"), 0o600))
				for range 2 {
					res := runGLX(t, work, "import", src, "-o", output, "--format", format)
					require.Equal(t, 0, res.exitCode, res.stderr)
					media := importedMediaEntity(t, output, format, "media/files/scan-2.bin")
					actual, err := os.ReadFile(filepath.Join(outputRoot, filepath.FromSlash(media.URI)))
					require.NoError(t, err)
					require.Equal(t, fileBytes, actual)
				}
				entries, err := os.ReadDir(filesDir)
				require.NoError(t, err)
				require.Len(t, entries, 3)
			})
		}
	}
}

func TestImport_SingleFilePublicationFailureRemovesNewMedia(t *testing.T) {
	for _, extension := range []string{"ged", "gdz"} {
		t.Run(extension, func(t *testing.T) {
			work := t.TempDir()
			src := writeMediaTestInput(t, work, "source", extension, "photo.jpg", []byte("photo bytes"))
			output := filepath.Join(work, "archive.glx")
			require.NoError(t, os.Mkdir(output, 0o755)) // rename cannot replace a directory
			sentinel := filepath.Join(output, "keep.txt")
			require.NoError(t, os.WriteFile(sentinel, []byte("old data"), 0o600))
			res := runGLX(t, work, "import", src, "-o", output, "--format", "single")
			require.NotEqual(t, 0, res.exitCode)
			actual, err := os.ReadFile(sentinel)
			require.NoError(t, err)
			require.Equal(t, []byte("old data"), actual)
			_, err = os.Stat(filepath.Join(work, "media", "files", "photo.jpg"))
			require.True(t, os.IsNotExist(err), "unpublished media must be removed")
		})
	}
}

func mediaTestJPEG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetRGBA(x, y, c)
		}
	}
	var encoded bytes.Buffer
	require.NoError(t, jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 90}))

	return encoded.Bytes()
}

func writeMediaTestInput(t *testing.T, work, label, extension, name string, payload []byte) string {
	t.Helper()
	gedcom := "0 HEAD\n1 GEDC\n2 VERS 5.5.1\n2 FORM LINEAGE-LINKED\n1 CHAR UTF-8\n" +
		"0 @M1@ OBJE\n1 FILE " + name + "\n0 TRLR\n"

	return writeMediaTestArchive(t, filepath.Join(work, label), extension, gedcom, name, payload)
}

func writeMediaTestArchive(t *testing.T, dir, extension, gedcom, name string, payload []byte) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	src := filepath.Join(dir, "input."+extension)
	if extension == "ged" {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), payload, 0o600))
		require.NoError(t, os.WriteFile(src, []byte(gedcom), 0o600))

		return src
	}
	var bundle bytes.Buffer
	writer := zip.NewWriter(&bundle)
	for _, item := range []struct {
		path     string
		contents []byte
	}{{"gedcom.ged", []byte(gedcom)}, {name, payload}} {
		entry, err := writer.Create(item.path)
		require.NoError(t, err)
		_, err = entry.Write(item.contents)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	require.NoError(t, os.WriteFile(src, bundle.Bytes(), 0o600))

	return src
}

// trialImportFiles imports src into a scratch archive and returns the names
// of the files in its dir. Importing one file always gives the same IDs, so a
// test can use them to learn the names an import will choose.
func trialImportFiles(t *testing.T, src, dir string) []string {
	t.Helper()
	output := filepath.Join(t.TempDir(), "trial")
	res := runGLX(t, t.TempDir(), "import", src, "-o", output)
	require.Equal(t, 0, res.exitCode, res.stderr)
	entries, err := os.ReadDir(filepath.Join(output, dir))
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}

	return names
}

// importedMediaEntity returns the media of the archive that has the ID or URI.
func importedMediaEntity(t *testing.T, output, format, idOrURI string) *glxlib.Media {
	t.Helper()
	files := []string{output}
	if format == "multi" {
		var err error
		files, err = filepath.Glob(filepath.Join(output, "media", "*.glx"))
		require.NoError(t, err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		var fragment glxlib.GLXFile
		require.NoError(t, yaml.Unmarshal(data, &fragment))
		for id, media := range fragment.Media {
			if id == idOrURI || media.URI == idOrURI {
				return media
			}
		}
	}
	t.Fatalf("media %s missing from %s", idOrURI, output)

	return nil
}

func TestImport_SingleFileDoesNotCreateMissingParents(t *testing.T) {
	work := t.TempDir()
	source := filepath.Join(work, "family.ged")
	require.NoError(t, os.WriteFile(source, []byte("0 HEAD\n1 GEDC\n2 VERS 5.5.1\n0 @I1@ INDI\n1 NAME Test /Person/\n0 TRLR\n"), 0o600))

	res := runGLX(t, work, "import", source, "-o", filepath.Join("typo", "dir", "out.glx"), "--format", "single")

	require.NotEqual(t, 0, res.exitCode)
	require.NoDirExists(t, filepath.Join(work, "typo"))
}

func TestImport_RefreshWithMovedImagesKeepsWorkingReference(t *testing.T) {
	for _, format := range []string{"single", "multi"} {
		t.Run(format, func(t *testing.T) {
			work := t.TempDir()
			imageDir := filepath.Join(work, "images")
			require.NoError(t, os.MkdirAll(imageDir, 0o755))
			image := filepath.Join(imageDir, "photo.jpg")
			require.NoError(t, os.WriteFile(image, []byte("original image"), 0o600))
			source := filepath.Join(work, "family.ged")
			gedcom := "0 HEAD\n1 GEDC\n2 VERS 5.5.1\n0 @O1@ OBJE\n1 FILE images/photo.jpg\n0 TRLR\n"
			require.NoError(t, os.WriteFile(source, []byte(gedcom), 0o600))
			output := filepath.Join(work, "archive")
			archiveDir := output
			if format == "single" {
				output += ".glx"
				archiveDir = work
			}
			first := runGLX(t, work, "import", source, "-o", output, "--format", format)
			require.Equal(t, 0, first.exitCode, first.stderr)
			require.NoError(t, os.Remove(image))

			refresh := runGLX(t, work, "import", source, "-o", output, "--format", format)

			require.Equal(t, 0, refresh.exitCode, refresh.stderr)
			require.Contains(t, refresh.stdout+refresh.stderr, "keeping the existing media/files/photo.jpg")
			require.NoFileExists(t, filepath.Join(archiveDir, "media", "files", "photo-2.jpg"))
			validation := runGLX(t, work, "validate", output)
			require.Equal(t, 0, validation.exitCode, validation.stderr)
		})
	}
}

func TestImport_MediaFreePreservesUnrelatedPaths(t *testing.T) {
	for _, obstruction := range []string{"media-file", "MEDIA-file", "media-link", "media/files-file", "media/files-link"} {
		for _, extension := range []string{"ged", "gdz"} {
			for _, format := range []string{"single", "multi"} {
				t.Run(obstruction+"/"+extension+"/"+format, func(t *testing.T) {
					work := t.TempDir()
					output := filepath.Join(work, "archive")
					archiveDir := output
					if format == "single" {
						output += ".glx"
						archiveDir = work
					}
					name := "media"
					if obstruction == "MEDIA-file" {
						name = "MEDIA"
					} else if strings.HasPrefix(obstruction, "media/files") {
						name = "media/files"
					}
					occupied := filepath.Join(archiveDir, filepath.FromSlash(name))
					require.NoError(t, os.MkdirAll(filepath.Dir(occupied), 0o755))
					if strings.HasSuffix(obstruction, "link") {
						external := t.TempDir()
						require.NoError(t, os.WriteFile(filepath.Join(external, "keep"), []byte("external"), 0o600))
						if err := os.Symlink(external, occupied); err != nil {
							t.Skipf("symlinks unavailable: %v", err)
						}
					} else {
						require.NoError(t, os.WriteFile(occupied, []byte("unrelated"), 0o600))
					}
					before, err := os.Lstat(occupied)
					require.NoError(t, err)
					version := "5.5.1"
					if extension == "gdz" {
						version = "7.0"
					}
					gedcom := fmt.Sprintf("0 HEAD\n1 GEDC\n2 VERS %s\n0 @I1@ INDI\n1 NAME Test /Person/\n0 TRLR\n", version)
					input := []byte(gedcom)
					if extension == "gdz" {
						var bundle bytes.Buffer
						writer := zip.NewWriter(&bundle)
						entry, createErr := writer.Create("gedcom.ged")
						require.NoError(t, createErr)
						_, err = entry.Write(input)
						require.NoError(t, err)
						require.NoError(t, writer.Close())
						input = bundle.Bytes()
					}
					source := filepath.Join(work, "family."+extension)
					require.NoError(t, os.WriteFile(source, input, 0o600))
					result := runGLX(t, work, "import", source, "-o", output, "--format", format)
					require.Equal(t, 0, result.exitCode, result.stderr)
					after, err := os.Lstat(occupied)
					require.NoError(t, err)
					require.True(t, os.SameFile(before, after))
					if after.Mode().IsRegular() {
						contents, readErr := os.ReadFile(occupied)
						require.NoError(t, readErr)
						require.Equal(t, "unrelated", string(contents))
					}
				})
			}
		}
	}
}

func TestImport_SharedCaseVariantDirectoryKeepsSiblingReferences(t *testing.T) {
	for _, extension := range []string{"ged", "gdz"} {
		t.Run(extension, func(t *testing.T) {
			work := t.TempDir()
			mediaDir := filepath.Join(work, "MEDIA", "FILES")
			require.NoError(t, os.MkdirAll(mediaDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(mediaDir, "old.jpg"), []byte("old media"), 0o600))
			previous := filepath.Join(work, "previous.glx")
			previousBytes := []byte("media:\n  old:\n    uri: MEDIA/FILES/old.jpg\n")
			require.NoError(t, os.WriteFile(previous, previousBytes, 0o600))
			version := "5.5.1"
			if extension == "gdz" {
				version = "7.0"
			}
			gedcom := []byte(fmt.Sprintf("0 HEAD\n1 GEDC\n2 VERS %s\n0 @M1@ OBJE\n1 FILE new.jpg\n2 FORM image/jpeg\n0 TRLR\n", version))
			require.NoError(t, os.WriteFile(filepath.Join(work, "new.jpg"), []byte("new media"), 0o600))
			input := gedcom
			if extension == "gdz" {
				var bundle bytes.Buffer
				writer := zip.NewWriter(&bundle)
				for name, data := range map[string][]byte{"gedcom.ged": gedcom, "new.jpg": []byte("new media")} {
					entry, err := writer.Create(name)
					require.NoError(t, err)
					_, err = entry.Write(data)
					require.NoError(t, err)
				}
				require.NoError(t, writer.Close())
				input = bundle.Bytes()
			}
			source := filepath.Join(work, "new."+extension)
			require.NoError(t, os.WriteFile(source, input, 0o600))
			output := filepath.Join(work, "new.glx")
			result := runGLX(t, work, "import", source, "-o", output, "--format", "single")
			require.Equal(t, 0, result.exitCode, result.stderr)
			oldArchive, err := os.ReadFile(previous)
			require.NoError(t, err)
			require.Equal(t, previousBytes, oldArchive)
			var old glxlib.GLXFile
			require.NoError(t, yaml.Unmarshal(oldArchive, &old))
			oldMedia, err := os.ReadFile(filepath.Join(work, filepath.FromSlash(old.Media["old"].URI)))
			require.NoError(t, err)
			require.Equal(t, "old media", string(oldMedia))
			data, err := os.ReadFile(output)
			require.NoError(t, err)
			var imported glxlib.GLXFile
			require.NoError(t, yaml.Unmarshal(data, &imported))
			require.Len(t, imported.Media, 1)
			for _, media := range imported.Media {
				require.Equal(t, "MEDIA/FILES/new.jpg", media.URI)
				payload, readErr := os.ReadFile(filepath.Join(work, filepath.FromSlash(media.URI)))
				require.NoError(t, readErr)
				require.Equal(t, "new media", string(payload))
			}
		})
	}
}

func TestImport_URLOnlyMediaPreservesExternalMetadata(t *testing.T) {
	for _, extension := range []string{"ged", "gdz"} {
		for _, obstruction := range []string{"media-directory-link", "media-file-link"} {
			t.Run(extension+"/"+obstruction, func(t *testing.T) {
				work := t.TempDir()
				version := "5.5.1"
				if extension == "gdz" {
					version = "7.0"
				}
				input := []byte(fmt.Sprintf("0 HEAD\n1 GEDC\n2 VERS %s\n0 @M1@ OBJE\n1 FILE https://example.com/photo.jpg\n2 FORM image/jpeg\n0 TRLR\n", version))
				if extension == "gdz" {
					var bundle bytes.Buffer
					writer := zip.NewWriter(&bundle)
					entry, err := writer.Create("gedcom.ged")
					require.NoError(t, err)
					_, err = entry.Write(input)
					require.NoError(t, err)
					require.NoError(t, writer.Close())
					input = bundle.Bytes()
				}
				source := filepath.Join(work, "remote."+extension)
				require.NoError(t, os.WriteFile(source, input, 0o600))
				metadataName := trialImportFiles(t, source, "media")[0]
				output := filepath.Join(work, "archive")
				require.NoError(t, os.MkdirAll(output, 0o755))
				external := t.TempDir()
				externalFile := filepath.Join(external, metadataName)
				require.NoError(t, os.WriteFile(externalFile, []byte("external metadata"), 0o600))
				link := filepath.Join(output, "media")
				target := external
				if obstruction == "media-file-link" {
					require.NoError(t, os.Mkdir(link, 0o755))
					link = filepath.Join(link, metadataName)
					target = externalFile
				}
				if err := os.Symlink(target, link); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
				before, err := os.Lstat(link)
				require.NoError(t, err)
				result := runGLX(t, work, "import", source, "-o", output, "--format", "multi")
				require.NotZero(t, result.exitCode)
				require.Contains(t, result.stderr, "media metadata")
				contents, err := os.ReadFile(externalFile)
				require.NoError(t, err)
				require.Equal(t, "external metadata", string(contents))
				after, err := os.Lstat(link)
				require.NoError(t, err)
				require.True(t, os.SameFile(before, after))
				actualTarget, err := os.Readlink(link)
				require.NoError(t, err)
				require.Equal(t, target, actualTarget)
				entries, err := os.ReadDir(output)
				require.NoError(t, err)
				require.Len(t, entries, 1, "metadata refusal must precede other archive writes")
			})
		}
	}
}

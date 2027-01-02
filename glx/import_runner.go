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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	glxlib "github.com/genealogix/glx/go-glx"
)

// resolveOutputWriter returns the first provided non-nil writer, or a
// terminal-sanitizing stdout writer when no optional writer is supplied: the
// import progress lines quote file paths and archive-controlled names.
func resolveOutputWriter(out ...io.Writer) io.Writer {
	if len(out) > 0 && out[0] != nil {
		return out[0]
	}

	return termStdout()
}

// importGEDCOM imports a GEDCOM or GEDZIP file and converts it to GLX format.
// GEDZIP archives (.gdz) are detected by extension and routed through
// importGEDZIP, which extracts to a temp directory before delegating back here.
//
// Referenced media is handled by reference type. Relative FILE references are
// copied from the GEDCOM's source directory into media/files/, and inline BLOB
// data is decoded and written there. URL and absolute FILE references are left
// as-is on the media URI — neither copied nor downloaded. For single-file output
// media/files/ is a sibling directory of the output file; for multi-file output
// it lives within the archive layout.
func importGEDCOM(gedcomPath, outputPath, format string, validate, verbose bool, showFirstErrors int, out ...io.Writer) error {
	return importGEDCOMWithPlatform(gedcomPath, outputPath, format, glxlib.GEDCOMPlatformAuto, validate, verbose, showFirstErrors, out...)
}

// importGEDCOMWithPlatform is importGEDCOM with a forced platform adapter
// (glxlib.GEDCOMPlatformAuto to detect it from HEAD.SOUR).
func importGEDCOMWithPlatform(gedcomPath, outputPath, format, platform string, validate, verbose bool, showFirstErrors int, out ...io.Writer) error {
	output := resolveOutputWriter(out...)

	// Validate format flag
	if format != FormatSingle && format != FormatMulti {
		return fmt.Errorf("%w: %s", ErrInvalidFormat, format)
	}

	if isGEDZIPPath(gedcomPath) {
		return importGEDZIPWithPlatform(gedcomPath, outputPath, format, platform, validate, verbose, showFirstErrors, out...)
	}

	// Check if GEDCOM file exists
	if !fileExists(gedcomPath) {
		return fmt.Errorf("%w: %s", ErrGEDCOMFileNotFound, gedcomPath)
	}

	// Import GEDCOM file
	if verbose {
		_, _ = fmt.Fprintf(output, "Importing GEDCOM file: %s\n", sanitizeForTerminal(gedcomPath))
	}

	// Open GEDCOM file
	gedcomPath = filepath.Clean(gedcomPath)
	gedcomFile, err := os.Open(gedcomPath)
	if err != nil {
		return fmt.Errorf("failed to open GEDCOM file: %w", err)
	}
	defer func() { _ = gedcomFile.Close() }()

	// Import GEDCOM from reader
	glx, result, err := glxlib.ImportGEDCOMWithOptions(gedcomFile, nil, glxlib.ImportOptions{Platform: platform})
	if err != nil {
		return fmt.Errorf("failed to import GEDCOM: %w", err)
	}
	if verbose {
		reportImportPlatform(output, result)
	}
	reportImportWarnings(output, result)

	// Determine GEDCOM source directory for resolving relative media file paths
	gedcomDir := filepath.Dir(gedcomPath)
	if importMediaSourcePaths {
		recordMediaSourcePaths(glx, result.MediaFiles)
	}
	// Hold the media directory from allocation through publication or
	// rollback, so a concurrent import cannot reuse a binary this one may
	// still roll back (#1443).
	if len(result.MediaFiles) > 0 {
		unlock, err := lockImportMedia(importMediaDir(outputPath, format), output)
		if err != nil {
			return err
		}
		defer unlock()
	}
	if err := allocateImportMediaDestinations(glx, result.MediaFiles, importMediaDir(outputPath, format), gedcomDir, nil); err != nil {
		return fmt.Errorf("reserving media destinations: %w", err)
	}

	// Serialize based on format
	if format == FormatSingle {
		return importToSingleFile(glx, outputPath, validate, verbose, showFirstErrors, result.MediaFiles, gedcomDir, output)
	}

	return importToMultiFile(glx, outputPath, validate, verbose, showFirstErrors, result.MediaFiles, gedcomDir, output)
}

// importToSingleFile writes the imported GLX data to a single file
func importToSingleFile(glx *glxlib.GLXFile, outputPath string, validate, verbose bool, showFirstErrors int, mediaFiles []glxlib.MediaFileSource, gedcomDir string, out io.Writer) error {
	return importToSingleFileUsing(glx, outputPath, validate, verbose, showFirstErrors, mediaFiles, gedcomDir, out, robustRename)
}

// importToSingleFileUsing permits deterministic publication-outcome tests.
func importToSingleFileUsing(glx *glxlib.GLXFile, outputPath string, validate, verbose bool, showFirstErrors int, mediaFiles []glxlib.MediaFileSource, gedcomDir string, out io.Writer, rename func(string, string) error) error {
	return publishSingleFileImportArchive(glx, outputPath, validate, verbose, showFirstErrors, mediaFiles, gedcomMediaSource(mediaFiles, gedcomDir, verbose), out, rename)
}

// importToMultiFile writes the imported GLX data to a multi-file directory
func importToMultiFile(glx *glxlib.GLXFile, outputPath string, validate, verbose bool, showFirstErrors int, mediaFiles []glxlib.MediaFileSource, gedcomDir string, out io.Writer) error {
	return importToMultiFileUsing(glx, outputPath, validate, verbose, showFirstErrors, mediaFiles, gedcomDir, out, writeImportFilesToDir)
}

// importToMultiFileUsing permits deterministic metadata-write failure tests.
func importToMultiFileUsing(glx *glxlib.GLXFile, outputPath string, validate, verbose bool, showFirstErrors int, mediaFiles []glxlib.MediaFileSource, gedcomDir string, out io.Writer, writeFiles func(string, map[string][]byte) error) error {
	return publishMultiFileImportArchive(glx, outputPath, validate, verbose, showFirstErrors, mediaFiles, gedcomMediaSource(mediaFiles, gedcomDir, verbose), out, writeFiles)
}

// reportImportPlatform prints which platform adapter ran and what it rewrote.
func reportImportPlatform(out io.Writer, result *glxlib.ImportResult) {
	if result.Platform == glxlib.GEDCOMPlatformGeneric {
		_, _ = fmt.Fprintln(out, "Platform: no platform-specific handling (generic)")

		return
	}
	_, _ = fmt.Fprintf(out, "Platform: %s export — applying %s-specific handling\n", result.PlatformLabel, result.PlatformLabel)

	tags := make([]string, 0, len(result.PlatformRewrites))
	for tag := range result.PlatformRewrites {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	for _, tag := range tags {
		_, _ = fmt.Fprintf(out, "  %s: %d rewritten\n", tag, result.PlatformRewrites[tag])
	}
}

// reportImportWarnings prints the warnings that matter to whoever reads the new
// archive: a non-standard GEDZIP entry, a parent the file marks disproven, and a
// child's link whose status and notes were lost.
func reportImportWarnings(out io.Writer, result *glxlib.ImportResult) {
	for _, w := range result.Statistics.Warnings {
		switch w.Tag {
		case glxlib.WarningTagGEDZIP, glxlib.GedcomTagStat, glxlib.GedcomTagFamc:
			_, _ = fmt.Fprintf(out, "Warning: %s\n", w.Message)
		}
	}
}

// listImportPlatforms prints every platform adapter --platform accepts.
func listImportPlatforms(out io.Writer) error {
	_, _ = fmt.Fprintln(out, "Platform adapters (detected from HEAD.SOUR, or forced with --platform):")
	for _, adapter := range glxlib.GEDCOMPlatforms() {
		_, _ = fmt.Fprintf(out, "  %-12s %s\n", adapter.Name(), adapter.Label())
	}

	return nil
}

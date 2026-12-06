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
	"os"
	"path/filepath"
	"strings"
	"time"

	glxlib "github.com/genealogix/glx/go-glx"
)

// Export format constants for the --format flag. GEDCOM versions and the
// JSON-LD format share the same flag; the export dispatcher in
// cli_commands.go routes on this value.
const (
	ExportFormat551    = "551"
	ExportFormat70     = "70"
	ExportFormatJSONLD = "jsonld"
)

// exportToGEDCOM loads a GLX archive and exports it to GEDCOM format
func exportToGEDCOM(inputPath, outputPath, format string, verbose, privatizeLiving bool) error {
	// Parse GEDCOM version
	version, err := parseGEDCOMVersion(format)
	if err != nil {
		return err
	}

	// Determine if input is single-file or multi-file archive
	glx, err := loadGLXArchive(inputPath, verbose)
	if err != nil {
		return err
	}
	// A proven or probable assertion of a property the person record lacks
	// (an occupation recorded with glx add assertion) is exported like the
	// property itself (#1511). Privacy runs after, so it covers these too.
	glx = glxlib.WithConcludedPersonProperties(glx)

	applyExportPrivacy(glx, privatizeLiving, verbose)

	// Set up log writer for verbose mode
	var logWriter *os.File
	if verbose {
		logWriter = os.Stderr
	}

	// Export to GEDCOM
	if verbose {
		termPrintf("Exporting to GEDCOM %s format\n", format)
	}

	data, result, err := glxlib.ExportGEDCOM(glx, version, logWriter)
	if err != nil {
		return fmt.Errorf("failed to export GEDCOM: %w", err)
	}

	// Ensure .ged extension
	outputPath = ensureGEDExtension(outputPath)

	// Create output directory if needed
	outputDir := filepath.Dir(outputPath)
	if outputDir != "." {
		if err := os.MkdirAll(outputDir, dirPermissions); err != nil {
			return fmt.Errorf("failed to create output directory: %w", err)
		}
	}

	// Write GEDCOM file
	if err := os.WriteFile(outputPath, data, filePermissions); err != nil {
		return fmt.Errorf("failed to write GEDCOM file: %w", err)
	}

	printExportSuccess(outputPath, result)

	return nil
}

// parseGEDCOMVersion converts a format string to a GEDCOMVersion enum
func parseGEDCOMVersion(format string) (glxlib.GEDCOMVersion, error) {
	switch strings.TrimSpace(format) {
	case ExportFormat551, "5.5.1":
		return glxlib.GEDCOM551, nil
	case ExportFormat70, "7.0":
		return glxlib.GEDCOM70, nil
	default:
		return glxlib.GEDCOMUnknown, fmt.Errorf("%w: %s (use '551', '70', or 'jsonld')", ErrInvalidExportFormat, format)
	}
}

// applyExportPrivacy redacts living persons in the loaded archive in place
// when privatizeLiving is set, printing a summary in verbose mode. Both the
// GEDCOM and JSON-LD export paths call this immediately after loading the
// archive, so the privacy guarantee — and its verbose report — is identical
// regardless of output format.
func applyExportPrivacy(glx *glxlib.GLXFile, privatizeLiving, verbose bool) {
	if !privatizeLiving {
		return
	}

	redacted := glxlib.PrivatizeLiving(glx, time.Now(), glxlib.LivingThresholdYears)
	if verbose {
		termPrintf("Privatized %d living persons before export (events redacted: %d, events scrubbed: %d, relationships redacted: %d, assertions dropped: %d)\n",
			redacted.PersonsRedacted, redacted.EventsRedacted, redacted.EventsScrubbed,
			redacted.RelationshipsRedacted, redacted.AssertionsDropped)
	}
}

// loadGLXArchive loads a GLX archive from either a single file or multi-file directory
func loadGLXArchive(inputPath string, verbose bool) (*glxlib.GLXFile, error) {
	info, err := os.Stat(inputPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrInputNotFound, inputPath)
		}

		return nil, fmt.Errorf("failed to access input path: %w", err)
	}

	if info.IsDir() {
		// Multi-file archive
		if verbose {
			termPrintf("Loading multi-file archive: %s\n", inputPath)
		}

		glx, _, err := LoadArchiveCached(inputPath)
		if err != nil {
			return nil, fmt.Errorf("failed to load archive: %w", err)
		}

		if verbose {
			printVerboseArchiveStatistics(glx, "Archive loaded successfully")
		}

		return glx, nil
	}

	// Single-file archive
	if verbose {
		termPrintf("Loading single-file archive: %s\n", inputPath)
	}

	glx, err := readSingleFileArchive(inputPath, false)
	if err != nil {
		return nil, err
	}

	if verbose {
		printVerboseArchiveStatistics(glx, "Archive loaded successfully")
	}

	return glx, nil
}

// ensureGEDExtension adds .ged extension if not present
func ensureGEDExtension(path string) string {
	if !strings.HasSuffix(strings.ToLower(path), ".ged") {
		return path + ".ged"
	}

	return path
}

// printExportSuccess prints export completion message with statistics
func printExportSuccess(outputPath string, result *glxlib.ExportResult) {
	termPrintf("✓ Successfully exported to %s (GEDCOM %s)\n", outputPath, result.Version)
	termPrintln("\nExport statistics:")
	termPrintf("  Persons:       %d\n", result.Statistics.PersonsExported)
	termPrintf("  Families:      %d\n", result.Statistics.FamiliesExported)
	termPrintf("  Sources:       %d\n", result.Statistics.SourcesExported)
	termPrintf("  Repositories:  %d\n", result.Statistics.RepositoriesExported)
	termPrintf("  Media:         %d\n", result.Statistics.MediaExported)

	if len(result.Statistics.Warnings) > 0 {
		termPrintf("\nWarnings (%d):\n", len(result.Statistics.Warnings))
		for _, w := range result.Statistics.Warnings {
			termPrintf("  [%s %s] %s\n", w.EntityType, w.EntityID, w.Message)
		}
	}
}

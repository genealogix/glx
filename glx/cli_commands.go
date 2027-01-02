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
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	glxlib "github.com/genealogix/glx/go-glx"
)

// version is set at build time via ldflags:
//
//	go build -ldflags "-X main.version=1.2.3 -X main.commit=abc123 -X main.date=2025-01-01" ./glx
//
// GoReleaser sets these automatically. For local builds they default to "dev"/""/"",
// and versionString (version.go) falls back to the module version and VCS stamp
// Go records in the binary.
var (
	version = "dev"
	commit  = ""
	date    = ""
)

// Root command
var rootCmd = &cobra.Command{
	Use:   "glx",
	Short: "GENEALOGIX CLI - Manage and validate genealogy archives",
	Long: `GLX is the official command-line tool for working with GENEALOGIX family archives.

GENEALOGIX is a modern, evidence-first, Git-native genealogy data standard.
Use GLX to initialize new archives, validate files, and ensure data quality.`,
	Version:       versionString(),
	SilenceErrors: true,
	// run prints usage itself, and only for errors raised before a command's
	// RunE started (see runStarted), so Cobra never does.
	SilenceUsage: true,
}

// showHelp is the RunE of a parent command that only groups subcommands (add,
// cache, census). Paired with Args: cobra.NoArgs it makes an unknown
// subcommand an error: Cobra treats a command without a Run as help-only and
// returns before validating arguments, so `glx add bogus` used to print help
// and exit 0, letting a typo in a script pass silently.
func showHelp(cmd *cobra.Command, _ []string) error {
	return cmd.Help()
}

// silentExitError is returned from a Cobra RunE to terminate the process with
// a specific exit code without printing an error message. The git merge-driver
// protocol uses the exit code itself to signal "conflicts remain"; an extra
// error line on stderr would pollute git's own output. Keeping the os.Exit
// call out of RunE also lets the command return normally for unit tests.
type silentExitError struct {
	code int
}

func (e *silentExitError) Error() string {
	return fmt.Sprintf("silent exit %d", e.code)
}

// runStarted records whether the invoked command's own RunE (or Run) began.
// An error returned before that point came from Cobra itself or from the
// command's argument, flag or PreRunE checks: the invocation was wrong, not
// the data. Cobra validates required flags and flag groups only after the
// persistent pre-run hooks, so a PersistentPreRun cannot draw this line.
var runStarted bool

// markRunStartOnce wraps every command's RunE and Run, once per process, so
// they set runStarted before doing anything else. It runs at the first call
// to run rather than in init so it sees every command, whichever file's init
// registered it.
var markRunStartOnce sync.Once

func markRunStart(cmd *cobra.Command) {
	if runE := cmd.RunE; runE != nil {
		cmd.RunE = func(c *cobra.Command, args []string) error {
			runStarted = true

			return runE(c, args)
		}
	}
	if runFn := cmd.Run; runFn != nil {
		cmd.Run = func(c *cobra.Command, args []string) {
			runStarted = true
			runFn(c, args)
		}
	}
	for _, sub := range cmd.Commands() {
		markRunStart(sub)
	}
}

// run executes the root command with args and returns the process exit code.
// main passes the result to os.Exit; keeping the exit out of run lets tests
// drive every branch below.
//
// A *silentExitError returned by a RunE means "exit with this code, do not
// print a message" — see runMergeDriverCmd for the canonical use. Any other
// non-nil error is printed to stderr. The message is passed through
// sanitizeForTerminal first: errors routinely embed archive-controlled text (a
// symlink's filename from a containment failure, an entity ID from a reference
// error), and this is the one print site that every runner's returned error
// funnels through. An error raised before the command's RunE started is a
// misuse (unknown flag or subcommand, wrong argument count, missing required
// flag): its usage is printed first and the code is exitBadInvocation.
// Otherwise exitCodeForError picks the code.
//
// A panic is recovered here so it cannot exit with Go's own status 2, which
// would read as exitBadInvocation, and so its text is sanitized like any error.
//
// Two plugin-related interceptions run before cobra parses args (see
// plugins.go for the full rationale):
//
//   - `glx --plugins` is short-circuited here to list discovered plugins.
//     Attaching a RunE to rootCmd to read the flag instead would make root
//     "runnable" and suppress cobra's standard "unknown command" error for
//     real typos — a UX regression we explicitly avoid.
//   - `glx <name>` falls back to executing `glx-<name>` from PATH when <name>
//     is not a built-in command (git/kubectl plugin model, #95 Phase 1).
//     Cobra-internal __complete* commands and built-ins are never replaced.
//     The plugin runs before the interrupt watcher starts, so it handles its
//     own SIGINT and its exit code passes through unchanged.
func run(args []string, stderr io.Writer) (code int) {
	defer func() {
		if r := recover(); r != nil {
			_, _ = fmt.Fprintf(stderr, "glx: internal error: %s\n%s",
				sanitizeForTerminal(fmt.Sprint(r)), sanitizeForTerminal(string(debug.Stack())))
			code = exitInternalError
		}
	}()

	pathEnv, pathExt := os.Getenv("PATH"), os.Getenv("PATHEXT")
	isWindows := runtime.GOOS == osWindows

	// Materialize cobra's lazy help/completion subcommands once so both branches
	// below see them when enumerating known command names.
	ensureBuiltinSubcommands(rootCmd)

	if prefix, ok := parsePluginInvocation(args); ok {
		if len(prefix.args) == 0 && prefix.list && !prefix.help && !prefix.version {
			listPlugins(discoverPlugins(pathEnv, pathExt), knownCommandNames(rootCmd), prefix.quiet, os.Stdout)

			return 0
		}
		if !prefix.pluginsFlag {
			if p, rest, found := pluginDispatchTarget(rootCmd, prefix.args, pathEnv, pathExt, isWindows); found {
				if !prefix.help && !prefix.version {
					return runPlugin(context.Background(), p, rest, os.Stdin, os.Stdout, stderr)
				}
				// GLX help/version belongs to the prefix. Do not let Cobra
				// reparse the would-be plugin's arguments as GLX options.
				args = args[:len(args)-len(prefix.args)]
			}
		}
	}
	// No plugin action: let Cobra handle built-ins, help/version and errors.

	stop := watchInterrupts(stderr)
	defer stop()

	markRunStartOnce.Do(func() { markRunStart(rootCmd) })
	runStarted = false
	rootCmd.SetArgs(args)

	cmd, err := rootCmd.ExecuteC()
	if err == nil {
		return 0
	}
	if silent, ok := errors.AsType[*silentExitError](err); ok {
		return silent.code
	}
	if !runStarted {
		_, _ = fmt.Fprintln(stderr, cmd.UsageString())
		_, _ = fmt.Fprintln(stderr, sanitizeForTerminal(err.Error()))

		return exitBadInvocation
	}
	_, _ = fmt.Fprintln(stderr, sanitizeForTerminal(err.Error()))

	return exitCodeForError(err)
}

// exitBadInvocation is the process exit code for CLI misuse: the --stdin
// sentinels below (issue #910) and every error raised before a command's RunE
// started (see run) — distinct from exit 1, which signals a structural/semantic
// validation failure on otherwise well-formed input.
const exitBadInvocation = 2

// exitInternalError is the process exit code for a recovered panic: a glx bug,
// not a problem with the invocation or the archive.
const exitInternalError = 3

// exitCodeForError maps a root-command error to a process exit code. The
// --stdin invocation sentinels yield 2 so callers and CI can tell "you invoked
// validate wrong" apart from "the entity itself failed validation" (1). Empty
// stdin is a usage error (2 — nothing was piped); malformed YAML is a content
// failure (1 — garbage was piped), grouped with structural failures. See the
// errStdinEmpty comment in validation_runner.go for the rationale.
func exitCodeForError(err error) int {
	switch {
	case errors.Is(err, errStdinUnknownEntityType),
		errors.Is(err, errStdinPathArgs),
		errors.Is(err, errStdinEmpty),
		errors.Is(err, errStdinReportExclusive):
		return exitBadInvocation
	default:
		return 1
	}
}

// exactNamedArgs returns a cobra.PositionalArgs accepting exactly the named
// positional arguments, naming the missing ones when the count is short.
// cobra.ExactArgs reports only a count ("accepts 2 arg(s), received 0"), and
// the Usage: line that does carry the names sits above the flag block in
// --help, which is easy to scroll past (#1274).
func exactNamedArgs(names ...string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		switch {
		case len(args) == len(names):
			return nil
		case len(args) > len(names):
			return fmt.Errorf("%s: %w: accepts %d (%s), received %d", cmd.CommandPath(),
				ErrTooManyArguments, len(names), strings.Join(names, " "), len(args))
		default:
			return fmt.Errorf("%s: %w: %s", cmd.CommandPath(),
				ErrMissingArguments, strings.Join(names[len(args):], " "))
		}
	}
}

func init() {
	rootCmd.SetVersionTemplate("glx version {{.Version}}\n")
	rootCmd.PersistentFlags().BoolVarP(&quietOutput, rootFlagQuiet, quietShorthand, false,
		"Suppress non-error output (where supported)")
	// `--plugins` is registered for --help and docs visibility only; the flag is
	// handled in run() before cobra parses, because making rootCmd runnable
	// to read it via RunE would suppress cobra's "unknown command" error for typos.
	rootCmd.Flags().Bool(rootFlagPlugins, false, "List discovered glx-<name> plugins found on PATH")
	rootCmd.AddCommand(importCmd)
	rootCmd.AddCommand(exportCmd)
	rootCmd.AddCommand(initCmd)
	rootCmd.AddCommand(validateCmd)
	rootCmd.AddCommand(splitCmd)
	rootCmd.AddCommand(joinCmd)
	rootCmd.AddCommand(placesCmd)
	rootCmd.AddCommand(queryCmd)
	rootCmd.AddCommand(statsCmd)
	rootCmd.AddCommand(citeCmd)
	rootCmd.AddCommand(ancestorsCmd)
	rootCmd.AddCommand(descendantsCmd)
	rootCmd.AddCommand(summaryCmd)
	rootCmd.AddCommand(timelineCmd)
	rootCmd.AddCommand(migrationsCmd)
	rootCmd.AddCommand(vitalsCmd)
	rootCmd.AddCommand(evidenceCmd)
	rootCmd.AddCommand(censusCmd)
	rootCmd.AddCommand(clusterCmd)
	rootCmd.AddCommand(householdsCmd)
	rootCmd.AddCommand(pathCmd)
	rootCmd.AddCommand(duplicatesCmd)
	rootCmd.AddCommand(coverageCmd)
	rootCmd.AddCommand(analyzeCmd)
	rootCmd.AddCommand(proofCmd)
	rootCmd.AddCommand(diffCmd)
	rootCmd.AddCommand(searchCmd)
	rootCmd.AddCommand(renameCmd)
	rootCmd.AddCommand(mergeCmd)
	rootCmd.AddCommand(mergeDriverCmd)
	rootCmd.AddCommand(mergePersonsCmd)
	rootCmd.AddCommand(migrateCmd)
	rootCmd.AddCommand(linkCmd)
	rootCmd.AddCommand(addCmd)
	rootCmd.AddCommand(setCmd)
	rootCmd.AddCommand(publishCmd)
	rootCmd.AddCommand(serveCmd)
	rootCmd.AddCommand(cacheCmd)
	rootCmd.AddCommand(mcpCmd)
	rootCmd.AddCommand(docsCmd)
}

// ============================================================================
// Import Command
// ============================================================================

// Format constants for import output format flag
const (
	FormatSingle = "single"
	FormatMulti  = "multi"
)

var (
	importOutput          string
	importFormat          string
	importNoValidate      bool
	importVerbose         bool
	importShowFirstErrors int
	importPlatform        string
	importListPlatforms   bool

	// importMediaSourcePaths records each media file's FILE reference as
	// properties.source_path (#1144). Package-level, like the other flags,
	// because importGEDCOM is called directly by many tests.
	importMediaSourcePaths bool
	// importAddToExisting lets an import add its people to an archive that
	// already has others; see refuseOtherPersons.
	importAddToExisting bool
)

var importCmd = &cobra.Command{
	Use:   "import <file>",
	Short: "Import a GEDCOM or GEDZIP file to GLX format",
	Long: `Import a GEDCOM or GEDZIP file and convert it to GLX format.

The input format is detected by extension:
- .gdz: GEDZIP (a ZIP archive containing gedcom.ged at the root plus
        any media files referenced by FILE records)
- Any other extension is treated as GEDCOM 5.5.1 or 7.0 (typically .ged)

The imported archive will include:
- All individuals (persons)
- All events (births, deaths, marriages, etc.)
- All relationships (parent-child, spouse, etc.)
- All places with hierarchical structure
- All sources and citations
- All repositories and media
- Evidence-based assertions

Each record gets an ID such as person-a3f8d2c1, whose 8 hex characters are
derived from the contents of the file. Importing the same file again with the
same --platform gives the same IDs. A changed file gets all new IDs, so import
a newer export of a tree into a new folder. An import into a folder that already
has other people stops before writing unless --add-to-existing is given.

Output formats:
- multi: Multi-file directory structure (default, one file per entity)
- single: Single YAML file

Platform adapters:
The software that exported the file is detected from its HEAD.SOUR record,
and that platform's custom tags are rewritten into standard GEDCOM before
conversion (for example Ancestry's _MILT becomes a military_service event,
_DCAUSE the death event's cause, and a citation's _APID an external ID plus
a link to the Ancestry record). Use --platform to force an adapter and
--list-platforms to see them all. Custom tags no adapter maps are still
preserved under gedcom_extensions on persons.`,
	Example: `  # Import GEDCOM to multi-file directory (default)
  glx import family.ged -o family-archive

  # Import GEDZIP archive (auto-extracts media files)
  glx import family.gdz -o family-archive

  # Import to single file
  glx import family.ged -o family.glx --format single

  # Import without validation
  glx import family.ged -o family-archive --no-validate

  # Keep each media file's source path, so photos/a.jpg and backup/a.jpg
  # stay distinguishable after both become media/files/a*.jpg
  glx import family.ged -o family-archive --media-source-paths

  # Force the Ancestry adapter instead of detecting it
  glx import tree.ged -o family-archive --platform ancestry

  # List the platform adapters
  glx import --list-platforms`,
	Args: func(cmd *cobra.Command, args []string) error {
		if importListPlatforms {
			return cobra.NoArgs(cmd, args)
		}

		return cobra.ExactArgs(1)(cmd, args)
	},
	RunE: runImport,
}

func init() {
	importCmd.Flags().StringVarP(&importOutput, "output", "o", "", "Output file or directory (required)")
	importCmd.Flags().StringVarP(&importFormat, "format", "f", FormatMulti, "Output format: multi or single")
	importCmd.Flags().BoolVar(&importNoValidate, "no-validate", false, "Skip validation before saving")
	importCmd.Flags().BoolVarP(&importVerbose, "verbose", "v", false, "Verbose output")
	importCmd.Flags().IntVar(&importShowFirstErrors, "show-first-errors", defaultShowFirstErrors, "Number of validation errors to show (0 for all)")
	importCmd.Flags().StringVar(&importPlatform, "platform", "", "Force a platform adapter instead of detecting it from HEAD.SOUR (see --list-platforms)")
	importCmd.Flags().BoolVar(&importListPlatforms, "list-platforms", false, "List the platform adapters and exit")
	importCmd.Flags().BoolVar(&importAddToExisting, "add-to-existing", false, "Add the imported people beside other people already in the output folder")
	importCmd.Flags().BoolVar(&importMediaSourcePaths, "media-source-paths", false,
		"Record each media file's path as written in the GEDCOM (properties.source_path); off by default because folder names can be private")
}

func runImport(_ *cobra.Command, args []string) error {
	if importListPlatforms {
		return listImportPlatforms(resolveOutputWriter())
	}
	// --output is required for an import but not for --list-platforms, so it
	// is checked here rather than with MarkFlagRequired.
	if importOutput == "" {
		return ErrImportOutputRequired
	}

	return importGEDCOMWithPlatform(args[0], importOutput, importFormat, importPlatform, !importNoValidate, importVerbose, importShowFirstErrors)
}

// ============================================================================
// Export Command
// ============================================================================

var (
	exportOutput          string
	exportFormat          string
	exportVerbose         bool
	exportPrivatizeLiving bool
)

var exportCmd = &cobra.Command{
	Use:   "export [glx-archive]",
	Short: "Export a GLX archive to GEDCOM or JSON-LD format",
	Long: `Export a GLX archive to GEDCOM or JSON-LD format.

Supports GEDCOM 5.5.1, GEDCOM 7.0, and JSON-LD output formats.

The input can be either a single-file GLX archive (.glx) or a multi-file
archive directory. It is optional and defaults to the current directory, so
"glx export -o out.ged" works from inside an archive.

GEDCOM output (--format 551 or 70) includes:
- All individuals (INDI records)
- All families (FAM records, reconstructed from relationships)
- All sources (SOUR records)
- All repositories (REPO records)
- All media objects (OBJE records)
- Events, places, citations, and notes

JSON-LD output (--format jsonld) emits a single self-contained document
with an inlined @context aligned with Schema.org (Person, Event, Place,
CreativeWork, ArchiveOrganization, MediaObject) plus a glx: namespace for
Citation, Relationship, and Assertion.

Use --privatize-living (supported for every output format) to redact living
persons' data on export. A person is treated as living when their ` + "`living: true`" + `
property is set, or — under the fallback heuristic — when no recorded death,
burial, or cremation event exists and their most recent known birth year is
less than 100 years ago. When birth records conflict, the most recent year is
used so the filter errs toward redaction. A person imported with a GEDCOM RESN
of CONFIDENTIAL or PRIVACY is also treated as living, whatever their birth year,
unless a death, burial, or cremation is recorded or ` + "`living: false`" + ` is set.

Redaction replaces the person's name with "Living", strips all other
properties (occupation, residence, religion, etc.), and clears notes.
On every event whose subject is a living person, dates / places / notes /
properties are blanked. On every relationship that names any living
participant, the relationship's notes / properties are cleared and the
referenced start/end events are fully redacted (this covers marriages
between living spouses). On every other event that names a living person
as a non-subject participant, the per-participant Properties and Notes are
scrubbed so fields like name_as_recorded do not leak. Assertions whose
subject or participant is a living person, or whose subject is a
relationship that names one, are dropped.

Free-text fields on Sources, Citations, Repositories, and Media are NOT
scanned. If you have included living-person names or contact information
in those fields, you must redact them by hand before publishing.

Redaction operates on the loaded archive before either exporter runs, so the
same guarantees apply to GEDCOM and JSON-LD output. Event types and family
structure are preserved (GEDCOM FAM / FAMS / FAMC still reconstruct; JSON-LD
Relationship and Participation nodes still link) so the export stays valid.`,
	Example: `  # Export the archive in the current directory to GEDCOM 5.5.1 (default)
  glx export -o family.ged

  # Export a named archive
  glx export family-archive -o family.ged

  # Export a single-file archive
  glx export family.glx -o family.ged

  # Export to GEDCOM 7.0
  glx export family-archive -o family.ged --format 70

  # Export to JSON-LD (Schema.org-aligned)
  glx export family-archive -o family.jsonld --format jsonld

  # Redact living persons before exporting (works for any format, e.g. before publishing to a public Git repo)
  glx export family-archive -o family-public.ged --privatize-living

  # Export with verbose output
  glx export family-archive -o family.ged --verbose`,
	Args: cobra.MaximumNArgs(1),
	RunE: runExport,
}

func init() {
	exportCmd.Flags().StringVarP(&exportOutput, "output", "o", "", "Output file path (required)")
	exportCmd.Flags().StringVarP(&exportFormat, "format", "f", ExportFormat551, "Export format: 551, 70, or jsonld")
	exportCmd.Flags().BoolVarP(&exportVerbose, "verbose", "v", false, "Verbose output")
	exportCmd.Flags().BoolVar(&exportPrivatizeLiving, "privatize-living", false, "Redact living persons (explicit living: true, or no death/burial/cremation event and either born <100 years ago or marked RESN CONFIDENTIAL/PRIVACY)")

	_ = exportCmd.MarkFlagRequired("output")
}

func runExport(_ *cobra.Command, args []string) error {
	path := "."
	if len(args) > 0 {
		path = args[0]
	}

	switch exportFormat {
	case ExportFormatJSONLD:
		return exportToJSONLD(path, exportOutput, exportVerbose, exportPrivatizeLiving)
	default:
		return exportToGEDCOM(path, exportOutput, exportFormat, exportVerbose, exportPrivatizeLiving)
	}
}

// ============================================================================
// Init Command
// ============================================================================

var (
	initSingleFile bool
	createTestData int
	initNoGit      bool
)

var initCmd = &cobra.Command{
	Use:   "init [directory]",
	Short: "Initialize a new GENEALOGIX archive in the specified directory",
	Long: `Initialize a new GENEALOGIX archive with the proper directory structure.

If a directory is provided, it will be created. If no directory is provided,
the current directory will be used (but must be empty).

By default, creates a multi-file archive with separate directories for each
entity type (persons/, events/, places/, etc.) along with standard vocabulary
files and supporting documentation.

Use --single-file to create a single archive.glx file instead.

The new archive directory is made a Git repository (no files staged, no commit
made) so the generated .gitignore takes effect and the archive is ready for
version control. An archive created inside an existing repository is left to
that repository. Use --no-git to skip this entirely.`,
	Example: `  # Initialize in a new directory
  glx init my-family-archive

  # Initialize a single-file archive in a new directory
  glx init my-family-archive --single-file

  # Initialize with test data in a new directory
  glx init my-family-archive --create-test-data 10

  # Initialize without making the directory a Git repository
  glx init my-family-archive --no-git`,
	Args: cobra.MaximumNArgs(1),
	RunE: runInitCmd,
}

func init() {
	initCmd.Flags().BoolVarP(&initSingleFile, "single-file", "s", false, "create a single-file archive instead of multi-file")
	initCmd.Flags().IntVarP(&createTestData, "create-test-data", "t", 0, "number of persons to generate test data for")
	initCmd.Flags().BoolVar(&initNoGit, "no-git", false, "skip initializing a Git repository in the archive directory")
}

func runInitCmd(_ *cobra.Command, args []string) error {
	var targetDir string
	if len(args) > 0 {
		targetDir = args[0]
	} else {
		targetDir = "."
	}

	return runInit(targetDir, initOptions{
		singleFile:  initSingleFile,
		numTestData: createTestData,
		noGit:       initNoGit,
	})
}

// ============================================================================
// Validate Command
// ============================================================================

var (
	validateReport          bool
	validateStdin           bool
	validateEntityType      string
	validateShowFirstErrors int
	errReportTooManyArgs    = errors.New("--report accepts at most one path argument")
	errStdinReportExclusive = errors.New("--stdin and --report are mutually exclusive")
)

var validateCmd = &cobra.Command{
	Use:   "validate [paths...]",
	Short: "Validate GLX files and cross-references",
	Long: `Validate GENEALOGIX (.glx) files for correctness and integrity.

Performs comprehensive validation including:
- YAML syntax correctness
- Required fields presence
- Entity ID format validation
- Cross-reference integrity (directories and single-file archives)
- Duplicate ID detection (directories only)
- Vocabulary validation (if vocabularies/ exists)

Validation behavior:
- Single file holding a whole archive: full validation, cross-references
  included. A file counts as a whole archive when it carries its own
  vocabularies alongside its entities (what glx join writes) or declares every
  entity collection (what glx init --single-file scaffolds)
- Single file holding a fragment of a multi-file archive: structure and the
  semantic checks that stand on their own; cross-reference and place-hierarchy
  checks are skipped, because the entities those references name live in the
  fragment's siblings, which are not being validated
- Directory: Validates all .glx files with full cross-reference validation
- No arguments: Validates current directory with full cross-reference validation
- Part of an archive (an entity directory such as events/, or several paths —
  directories, .glx files, or a mix): the enclosing archive directory is their
  deepest common directory, or its parent when that is itself an entity
  directory. The whole archive is read so references, types and properties
  resolve as they do when it is validated whole, and only findings about the
  named files are reported; files that are not .glx are ignored. Paths that
  share no recognizable archive directory are validated together on their
  own, and references outside them are errors.

Vocabularies the archive does not define fall back to the standard ones, so an
archive without source-types.glx still accepts the standard source types. A
vocabulary the archive defines replaces the standard one.

Dot-prefixed directories and files (.git, .glx, .worktrees, ._name.glx) are not
archive content and are skipped when a directory is walked, including symlinks
that point into them. A dot-prefixed .glx file named explicitly on the command
line is validated. An
archive whose own root directory is dot-named is still validated normally.

Use --show-first-errors N to limit each error list in any validation mode,
including --stdin (default 10, 0 for all). Warnings are always listed in full.

Use --report to generate a confidence summary showing assertion coverage
and highlighting unsupported claims. The archive is validated first, so
--report fails on an archive that plain validate rejects.`,
	Example: `  # Validate current directory (with cross-reference checks)
  glx validate

  # Validate specific directory (with cross-reference checks)
  glx validate persons/

  # Validate multiple paths (with cross-reference checks)
  glx validate persons/ events/ places/

  # Validate a single-file archive (with cross-reference checks)
  glx validate archive.glx

  # Validate one file of a multi-file archive (structure only)
  glx validate events/event-births.glx

  # Generate confidence summary report
  glx validate --report
  glx validate path/to/archive --report`,
	RunE: runValidate,
}

func init() {
	validateCmd.Flags().BoolVar(&validateReport, "report", false, "Generate confidence summary report")
	validateCmd.Flags().IntVar(&validateShowFirstErrors, "show-first-errors", defaultShowFirstErrors, "Number of validation errors to show (0 for all)")
	validateCmd.Flags().BoolVar(&validateStdin, "stdin", false,
		"Read one entity as YAML on stdin and validate it against its entity-type schema (no path args)")
	validateCmd.Flags().StringVar(&validateEntityType, "entity-type", "",
		"Entity or vocabulary type for --stdin — an entity singular (person, event, place, "+
			"source, citation, repository, media, relationship, assertion, research-log, study) "+
			"or a vocabulary collection key (e.g. event_types, place_types, confidence_levels, "+
			"participant_roles)")
}

func runValidate(_ *cobra.Command, args []string) error {
	if validateJSON {
		return showValidationJSON(args, validateReport)
	}
	if validateStdin && validateReport {
		return errStdinReportExclusive
	}
	if validateStdin {
		return validateStdinEntity(SystemIOStreams(), validateEntityType, args, os.Stdin, validateShowFirstErrors)
	}
	if validateReport {
		return validateAndReport(SystemIOStreams(), args, validateShowFirstErrors)
	}

	return validatePathsShowing(SystemIOStreams(), args, validateShowFirstErrors)
}

// ============================================================================
// Split Command
// ============================================================================

var (
	splitNoValidate      bool
	splitVerbose         bool
	splitShowFirstErrors int
)

var splitCmd = &cobra.Command{
	Use:   "split <input-file> <output-directory>",
	Short: "Split a single-file GLX archive into multi-file format",
	Long: `Split a single-file GLX archive into a multi-file directory structure.

The multi-file format organizes entities into separate directories:
- persons/ - One file per person (person-{id}.glx)
- events/ - One file per event (event-{id}.glx)
- relationships/ - One file per relationship (relationship-{id}.glx)
- places/ - One file per place (place-{id}.glx)
- sources/ - One file per source (source-{id}.glx)
- citations/ - One file per citation (citation-{id}.glx)
- repositories/ - One file per repository (repository-{id}.glx)
- media/ - One file per media object (media-{id}.glx)
- assertions/ - One file per assertion (assertion-{id}.glx)
- vocabularies/ - Standard vocabulary definitions

Each entity file uses standard GLX structure with the entity ID as the map key.`,
	Example: `  # Split an archive
  glx split family.glx family-archive

  # Split without validation
  glx split family.glx family-archive --no-validate`,
	Args: exactNamedArgs("<input-file>", "<output-directory>"),
	RunE: runSplit,
}

func init() {
	splitCmd.Flags().BoolVar(&splitNoValidate, "no-validate", false, "Skip validation before splitting")
	splitCmd.Flags().BoolVarP(&splitVerbose, "verbose", "v", false, "Verbose output")
	splitCmd.Flags().IntVar(&splitShowFirstErrors, "show-first-errors", defaultShowFirstErrors, "Number of validation errors to show (0 for all)")
}

func runSplit(_ *cobra.Command, args []string) error {
	return splitArchive(args[0], args[1], !splitNoValidate, splitVerbose, splitShowFirstErrors)
}

// ============================================================================
// Join Command
// ============================================================================

var (
	joinNoValidate      bool
	joinVerbose         bool
	joinShowFirstErrors int
)

var joinCmd = &cobra.Command{
	Use:   "join <input-directory> <output-file>",
	Short: "Join a multi-file GLX archive into single-file format",
	Long: `Join a multi-file GLX archive into a single YAML file.

Reads entity files from a multi-file directory structure and combines them
into a single GLX archive file.

The multi-file structure should contain:
- persons/ - Person entity files
- events/ - Event entity files
- relationships/ - Relationship entity files
- places/ - Place entity files
- sources/ - Source entity files
- citations/ - Citation entity files
- repositories/ - Repository entity files
- media/ - Media entity files
- assertions/ - Assertion entity files

Entity IDs are read from the map key in each file.`,
	Example: `  # Join an archive
  glx join family-archive family.glx

  # Join without validation
  glx join family-archive family.glx --no-validate`,
	Args: exactNamedArgs("<input-directory>", "<output-file>"),
	RunE: runJoin,
}

func init() {
	joinCmd.Flags().BoolVar(&joinNoValidate, "no-validate", false, "Skip validation before joining")
	joinCmd.Flags().BoolVarP(&joinVerbose, "verbose", "v", false, "Verbose output")
	joinCmd.Flags().IntVar(&joinShowFirstErrors, "show-first-errors", defaultShowFirstErrors, "Number of validation errors to show (0 for all)")
}

func runJoin(_ *cobra.Command, args []string) error {
	return joinArchive(args[0], args[1], !joinNoValidate, joinVerbose, joinShowFirstErrors)
}

// ============================================================================
// Places Command
// ============================================================================

var placesCmd = &cobra.Command{
	Use:   "places [path]",
	Short: "Analyze places for ambiguity and completeness",
	Long: `Analyze places in a GENEALOGIX archive for data quality issues.

Reports:
- Duplicate names: places that share the same name (ambiguous without context)
- Missing coordinates: places without latitude/longitude
- Missing type: places without a type classification
- No parent: non-country/region places missing a parent (hierarchy gap)
- Dangling parent: places referencing a parent that doesn't exist in the archive
- Unreferenced: places not used by any event, assertion, or as a parent

Each place is shown with its full canonical hierarchy path.
If no path is given, uses the current directory.`,
	Example: `  # Analyze places in current directory
  glx places

  # Analyze places in a specific archive
  glx places my-family-archive

  # Analyze a single-file archive
  glx places family.glx`,
	Args: cobra.MaximumNArgs(1),
	RunE: runPlaces,
}

func runPlaces(_ *cobra.Command, args []string) error {
	path := "."
	if len(args) > 0 {
		path = args[0]
	}

	if placesJSON {
		return showPlacesJSON(path)
	}
	return analyzePlaces(path)
}

// ============================================================================
// Query Command
// ============================================================================

var (
	queryArchive    string
	queryName       string
	queryPhonetic   bool
	queryBornBefore int
	queryBornAfter  int
	queryType       string
	queryBefore     int
	queryAfter      int
	queryConfidence string
	queryStatus     string
	querySource     string
	queryCitation   string
	querySubject    string
	queryBirthplace string
)

var queryCmd = &cobra.Command{
	Use:   "query <entity-type>",
	Short: "Query entities in a GLX archive",
	Long: `Filter and list entities from a GENEALOGIX archive.

Supported entity types: persons, events, assertions, sources,
relationships, places, citations, repositories, media, research_logs,
studies.

Filters vary by entity type:
  persons:       --name, --born-before, --born-after, --birthplace, --status
  events:        --type, --before, --after
  assertions:    --confidence, --status, --source, --citation, --subject
  sources:       --name, --type
  relationships: --type
  places:        --name
  repositories:  --name
  research_logs: --status, --subject (the log's subject or a lead's
                 candidate person, by ID or name substring)

A person with no dated birth is matched by --born-before and --born-after on a
baptism or christening, and listed with it ("bapt. 1656 – bur. 1702").

All entity types support --archive to specify the archive path.`,
	Example: `  # Find persons born before 1850
  glx query persons --born-before 1850

  # Find low-confidence assertions
  glx query assertions --confidence low

  # Find assertions citing a specific source
  glx query assertions --source source-abc123

  # Find assertions using a specific citation
  glx query assertions --citation citation-abc123

  # Find marriage events
  glx query events --type marriage

  # Find persons by name in a specific archive
  glx query persons --name "Smith" --archive my-archive

  # Find research logs about a person (as subject or as a lead candidate)
  glx query research_logs --subject person-mary-green

  # List all sources
  glx query sources`,
	Args:      cobra.ExactValidArgs(1),
	ValidArgs: queryEntityTypeStrings(),
	RunE:      runQuery,
}

// queryEntityTypeStrings returns the queryable entity-type names as plain
// strings for cobra's ValidArgs slot (which expects `[]string`).
func queryEntityTypeStrings() []string {
	out := make([]string, len(queryEntityTypes))
	for i, t := range queryEntityTypes {
		out[i] = t.String()
	}

	return out
}

func init() {
	queryCmd.Flags().StringVarP(&queryArchive, "archive", "a", ".", "Archive path (directory or single file)")
	queryCmd.Flags().StringVar(&queryName, "name", "", "Filter by name (substring match, case-insensitive)")
	queryCmd.Flags().BoolVar(&queryPhonetic, "phonetic", false, "Use phonetic (Soundex) matching for --name")
	queryCmd.Flags().IntVar(&queryBornBefore, "born-before", 0, "Filter persons born before this year")
	queryCmd.Flags().IntVar(&queryBornAfter, "born-after", 0, "Filter persons born after this year")
	queryCmd.Flags().StringVar(&queryType, "type", "", "Filter by type (event type, relationship type, etc.)")
	queryCmd.Flags().IntVar(&queryBefore, "before", 0, "Filter events with date before this year")
	queryCmd.Flags().IntVar(&queryAfter, "after", 0, "Filter events with date after this year")
	queryCmd.Flags().StringVar(&queryConfidence, "confidence", "", "Filter assertions by confidence level")
	queryCmd.Flags().StringVar(&queryStatus, "status", "", "Filter persons, assertions or research logs by status")
	queryCmd.Flags().StringVar(&querySource, "source", "", "Filter assertions by source ID (direct or via citation)")
	queryCmd.Flags().StringVar(&queryCitation, "citation", "", "Filter assertions by citation ID")
	queryCmd.Flags().StringVar(&querySubject, "subject", "", "Filter assertions or research logs by subject entity ID or person name substring")
	queryCmd.Flags().StringVar(&queryBirthplace, "birthplace", "", "Filter persons by birthplace (place ID or name substring)")
}

func runQuery(_ *cobra.Command, args []string) error {
	return queryEntities(glxlib.EntityType(args[0]), &queryOpts{
		Archive:    queryArchive,
		JSON:       queryJSON,
		Name:       queryName,
		Phonetic:   queryPhonetic,
		BornBefore: queryBornBefore,
		BornAfter:  queryBornAfter,
		Type:       queryType,
		Before:     queryBefore,
		After:      queryAfter,
		Confidence: queryConfidence,
		Status:     queryStatus,
		Source:     querySource,
		Citation:   queryCitation,
		Subject:    querySubject,
		Birthplace: queryBirthplace,
	})
}

// ============================================================================
// Stats Command
// ============================================================================

var statsCmd = &cobra.Command{
	Use:   "stats [path]",
	Short: "Show summary statistics for a GLX archive",
	Long: `Display a summary dashboard of a GENEALOGIX archive.

Shows entity counts, assertion confidence distribution, and entity coverage
metrics for quick feedback on archive health.

Coverage is shown two ways. "Direct assertion references" counts entities
that are an assertion's subject. "Evidence coverage" measures assertion
reachability: a person is covered when an assertion targets them, names them as a
participant, or targets an event or relationship they take part in; a place
is covered when an assertion targets it or names it as a value (an event's
place, a residence), when a covered event happens there, or when it contains
such a place. Every assertion counts, including unsourced or disproven assertions.
Place ancestors count as gazetteer scaffolding. These percentages measure
assertion reach, rather than the proportion of entities sourced or proven.

Accepts either a multi-file directory or a single .glx file.
If no path is given, uses the current directory.`,
	Example: `  # Stats for current directory
  glx stats

  # Stats for a specific archive directory
  glx stats my-family-archive

  # Stats for a single-file archive
  glx stats family.glx`,
	Args: cobra.MaximumNArgs(1),
	RunE: runStats,
}

func runStats(_ *cobra.Command, args []string) error {
	path := "."
	if len(args) > 0 {
		path = args[0]
	}

	if statsJSON {
		return showStatsJSON(path)
	}
	return showStats(path)
}

// ============================================================================
// Cite Command
// ============================================================================

var citeArchive string

var citeCmd = &cobra.Command{
	Use:   "cite [citation-id]",
	Short: "Generate formatted citation text from structured fields",
	Long: `Generate a formatted citation string from structured citation data.

Assembles citations from the source title, source type, repository name,
URL, and accessed date already stored in the archive. This eliminates
repetitive manual writing of the citation_text property.

If a citation ID is given, prints that single citation. If no ID is given,
prints all citations in the archive.`,
	Example: `  # Format a specific citation
  glx cite citation-1860-census-webb-household

  # Format all citations in the archive
  glx cite

  # Use a specific archive
  glx cite --archive my-archive`,
	Args: cobra.MaximumNArgs(1),
	RunE: runCite,
}

func init() {
	citeCmd.Flags().StringVarP(&citeArchive, "archive", "a", ".", "Archive path (directory or single file)")
}

func runCite(_ *cobra.Command, args []string) error {
	if len(args) == 1 {
		return showCitation(citeArchive, args[0], citeJSON)
	}

	return showAllCitations(citeArchive, citeJSON)
}

// Ancestors Command
// ============================================================================

var (
	ancestorsArchive string
	ancestorsMaxGen  int
)

var ancestorsCmd = &cobra.Command{
	Use:   "ancestors <person-id>",
	Short: "Show ancestor tree for a person",
	Long: `Display the ancestor tree for a person by traversing parent-child relationships.

Walks up parent-child relationships, including biological, adoptive,
foster, and step-parent variants, to build and display the full
ancestor tree.

Non-default parent/child relationship types (biological, adoptive, foster, step)
are annotated in the output when the relationship type is not parent_child.

Dates are the birth and death, or the baptism and burial that stand in for them,
labeled "bapt." and "bur.". A "(?)" marks a date or a link that is doubtful.`,
	Example: `  # Show ancestors
  glx ancestors person-abc123

  # Limit to 3 generations
  glx ancestors person-abc123 --generations 3

  # Use a specific archive
  glx ancestors person-abc123 --archive my-archive`,
	Args: cobra.ExactArgs(1),
	RunE: runAncestors,
}

func init() {
	ancestorsCmd.Flags().StringVarP(&ancestorsArchive, "archive", "a", ".", "Archive path (directory or single file)")
	ancestorsCmd.Flags().IntVarP(&ancestorsMaxGen, "generations", "g", 0, "Maximum number of generations (0 for unlimited)")
}

func runAncestors(_ *cobra.Command, args []string) error {
	return showAncestors(ancestorsArchive, args[0], ancestorsMaxGen, ancestorsJSON)
}

// ============================================================================
// Descendants Command
// ============================================================================

var (
	descendantsArchive string
	descendantsMaxGen  int
)

var descendantsCmd = &cobra.Command{
	Use:   "descendants <person-id>",
	Short: "Show descendant tree for a person",
	Long: `Display the descendant tree for a person by traversing parent-child relationships.

Walks down parent-child relationships, including biological, adoptive,
foster, and step-parent variants, to build and display the full
descendant tree.

Non-default parent/child relationship types (biological, adoptive, foster, step)
are annotated in the output when the relationship type is not parent_child.

Dates are the birth and death, or the baptism and burial that stand in for them,
labeled "bapt." and "bur.". A "(?)" marks a date or a link that is doubtful.`,
	Example: `  # Show descendants
  glx descendants person-abc123

  # Limit to 3 generations
  glx descendants person-abc123 --generations 3

  # Use a specific archive
  glx descendants person-abc123 --archive my-archive`,
	Args: cobra.ExactArgs(1),
	RunE: runDescendants,
}

func init() {
	descendantsCmd.Flags().StringVarP(&descendantsArchive, "archive", "a", ".", "Archive path (directory or single file)")
	descendantsCmd.Flags().IntVarP(&descendantsMaxGen, "generations", "g", 0, "Maximum number of generations (0 for unlimited)")
}

func runDescendants(_ *cobra.Command, args []string) error {
	return showDescendants(descendantsArchive, args[0], descendantsMaxGen, descendantsJSON)
}

// ============================================================================
// Summary Command
// ============================================================================

var summaryArchive string

var summaryCmd = &cobra.Command{
	Use:   "summary <person>",
	Short: "Show a comprehensive profile for a person",
	Long: `Display a full summary of a person including identity, vital events,
life events, family relationships, other relationships, and an
auto-generated life history narrative.

The person can be specified by exact ID (e.g., "person-abc123") or by
name substring (case-insensitive). If multiple persons match, all
matches are listed for disambiguation.

Sections displayed:
  - Identity: name, sex, alternate names (birth, married, maiden, AKA, etc.)
  - Vital Events: birth, christening, death, burial
  - Life Events: census, immigration, naturalization, military service, etc.
  - Family: spouse(s) with marriage info, parents, siblings
  - Relationships: godparent, neighbor, household, employment, etc.
  - Life History: auto-generated biographical narrative
  - Research: research logs about the person (as subject or as a lead
    candidate) with objective, status, planned searches, and open leads
    with their recorded statuses`,
	Example: `  # Summary by person ID
  glx summary person-abc123

  # Summary by name search
  glx summary "Jane Webb"

  # Summary in a specific archive
  glx summary "John Smith" --archive my-family-archive`,
	Args: cobra.ExactArgs(1),
	RunE: runSummary,
}

func init() {
	summaryCmd.Flags().StringVarP(&summaryArchive, "archive", "a", ".", "Archive path (directory or single file)")
}

func runSummary(_ *cobra.Command, args []string) error {
	return showSummary(summaryArchive, args[0], summaryJSON)
}

// ============================================================================
// Publish Command
// ============================================================================

var (
	publishArchive    string
	publishOutput     string
	publishTitle      string
	publishEmbedMedia bool
	publishLiving     bool
)

var publishCmd = &cobra.Command{
	Use:   "publish",
	Short: "Generate a browsable static HTML site from an archive",
	Long: `Export a GLX archive as a self-contained static HTML site for sharing
with family who won't install tools or read YAML.

The site includes a person profile page for everyone in the archive (with
vital facts, a life timeline plotted to scale, pedigree and descendancy
charts, linked family members, supporting sources, and a media gallery), plus
source and place indexes — the place index maps everywhere the archive records
coordinates for — and a client-side search.
The timeline strip is shown when parsed dates span distinct years in one
recorded calendar; mixed-calendar events remain in the chronological list.
The output is a plain directory of HTML/CSS/JS with no server, database, or
build tooling required — open index.html directly with file:// or host it
anywhere (GitHub Pages, S3, Netlify).

Use --living to redact
people who are likely still alive before publishing; it applies the same
rules as export --privatize-living: a person is treated as living when their
living: true property is set, or — under the fallback heuristic — when no
recorded death, burial, or cremation event exists (regardless of whether the
event has a date) and their most recent known birth year is less than 100
years ago. A person imported with a GEDCOM RESN of CONFIDENTIAL or PRIVACY is
also treated as living, whatever their birth year, unless a death, burial, or
cremation is recorded or living: false is set. Use --embed-media to inline
images as base64 for a fully self-contained set of pages.`,
	Example: `  # Generate a site in ./site
  glx publish --archive . --output ./site

  # Redact living people and embed media for sharing
  glx publish --output ./public --living --embed-media

  # Custom site title
  glx publish --output ./site --title "The Webb Family Archive"`,
	Args: cobra.NoArgs,
	RunE: runPublish,
}

func init() {
	publishCmd.Flags().StringVarP(&publishArchive, "archive", "a", ".", "Archive path (directory or single file)")
	publishCmd.Flags().StringVarP(&publishOutput, "output", "o", "./site", "Output directory for the generated site")
	publishCmd.Flags().StringVar(&publishTitle, "title", "", "Site title (default \"GLX Family Archive\")")
	publishCmd.Flags().BoolVar(&publishEmbedMedia, "embed-media", false, "Embed images as base64 for fully self-contained pages")
	publishCmd.Flags().BoolVar(&publishLiving, "living", false, "Redact living persons (explicit living: true, or no death/burial/cremation event and either born <100 years ago or marked RESN CONFIDENTIAL/PRIVACY)")
}

func runPublish(_ *cobra.Command, _ []string) error {
	return generateSite(SystemIOStreams(), publishOptions{
		ArchivePath: publishArchive,
		OutputDir:   publishOutput,
		Title:       publishTitle,
		EmbedMedia:  publishEmbedMedia,
		Living:      publishLiving,
	})
}

// ============================================================================
// Timeline Command
// ============================================================================

var (
	timelineArchive  string
	timelineNoFamily bool
)

var timelineCmd = &cobra.Command{
	Use:   "timeline <person>",
	Short: "Show chronological timeline of events for a person",
	Long: `Display a chronological timeline of all events in a person's life.

Shows direct events (where the person is a participant) and family events
(spouse births/deaths, children's births/deaths, parent deaths) discovered
through relationship traversal. A relative with no dated birth or death is shown
by the baptism or burial instead.

A "(?)" marks a doubtful entry: the person's place in the event, or the
relationship it is reached through, is only probable or a hypothesis. A person
whom only an assertion names is listed, and a place the archive has disproven is
not. A date taken from an assertion, because the event has none, says so.

The person argument can be an exact entity ID (e.g., person-john-smith)
or a name to search for (e.g., "John Smith"). If the name matches
multiple persons, all matches are listed for disambiguation.

Gregorian and Julian dates share chronological ordering. A BEF observation
precedes the date that bounds it.

Use --no-family to exclude family events and show only direct events.`,
	Example: `  # Timeline by person ID
  glx timeline person-john-smith

  # Timeline by name
  glx timeline "John Smith"

  # Direct events only (no family events)
  glx timeline "John Smith" --no-family

  # Specify archive path
  glx timeline "John Smith" --archive my-archive`,
	Args: cobra.ExactArgs(1),
	RunE: runTimeline,
}

func init() {
	timelineCmd.Flags().StringVarP(&timelineArchive, "archive", "a", ".", "Archive path (directory or single file)")
	timelineCmd.Flags().BoolVar(&timelineNoFamily, "no-family", false, "Exclude family events (show only direct events)")
}

func runTimeline(_ *cobra.Command, args []string) error {
	return showTimeline(timelineArchive, args[0], !timelineNoFamily, timelineJSON)
}

// ============================================================================
// Migrations Command
// ============================================================================

var (
	migrationsArchive string
	migrationsPattern string
	migrationsFamily  bool
	migrationsFormat  string
)

var migrationsCmd = &cobra.Command{
	Use:   "migrations [person]",
	Short: "Track a person's geographic movement over time",
	Long: `Trace a person's geographic movement over time by collecting every dated
place observation: events they participated in (birth, census, marriage, ...),
their children's birth events (a child's birthplace is evidence of the
parent's residence), and residence property values.

An event the person is only doubtfully part of, and the birth of a child who is
only a hypothesis, are shown with "(?)" but not counted as a move.

Observations are sorted chronologically and each change of place is reported
as a movement, named at the highest level of the place hierarchy where the
two places differ: "Florida → Wisconsin" between two states, "Niederkleen →
Pohl-Göns" between two villages of one district. A place and a place inside
it (a state and one of its towns) are not a move. Country and continent
levels are skipped, and pre-statehood territories match their successor
states ("Florida Territory" equals "Florida").

Not every observation counts toward a movement. An event in which the
person's role does not put them at its place (a grantor or grantee of a deed,
a legatee or heir of an estate, someone merely mentioned) is shown but not
counted, and so is a parent named on a child's death or burial, which places
the child rather than the parent's household; an archive can mark its own roles with implies_presence in the
participant roles vocabulary. Godparent, witness, sponsor, informant, officiant
and other attendance-only appearances are labeled visits and do not start
or end a movement, unless the vocabulary marks the role implies_presence: true.
A parent at a child's birth or baptism still counts as household evidence. A bounded residence value overrides an event
elsewhere only when the event's whole possible date span fits within that
residence: the event remains visible but is not counted as a move. Open-ended
event spans remain included. Gregorian and Julian observations share
chronological ordering; unsupported calendar conversions are not assumed.

With --pattern, searches all persons in the archive for a migration pattern
instead: a comma-separated list of places that must appear in chronological
order in a person's sequence of places. Knowing who else made the same move
narrows the search for a person's family.

The person argument can be an exact entity ID (e.g., person-jane-webb) or a
name to search for (e.g., "Jane Miller"). If the name matches multiple
persons, all matches are listed for disambiguation.

Use --family to also show the timelines of the person's immediate family
(spouses, parents, children). Use --format json for machine-readable output.

Not to be confused with "glx migrate", which upgrades archive data to newer
spec conventions.`,
	Example: `  # Migration timeline by person ID
  glx migrations person-jane-webb

  # Find everyone who moved from Florida to Wisconsin
  glx migrations --pattern "Florida,Wisconsin"

  # Include immediate family timelines
  glx migrations "Jane Miller" --family

  # Machine-readable output
  glx migrations person-jane-webb --format json`,
	Args: cobra.MaximumNArgs(1),
	RunE: runMigrations,
}

func init() {
	migrationsCmd.Flags().StringVarP(&migrationsArchive, "archive", "a", ".", "Archive path (directory or single file)")
	migrationsCmd.Flags().StringVar(&migrationsPattern, "pattern", "", "Find persons matching a migration pattern (comma-separated places, in order)")
	migrationsCmd.Flags().BoolVar(&migrationsFamily, "family", false, "Also show timelines for the person's immediate family")
	migrationsCmd.Flags().StringVar(&migrationsFormat, "format", migrationsFormatText, "Output format: text or json")
}

func runMigrations(_ *cobra.Command, args []string) error {
	return migrationsCommand(args, migrationsArchive, migrationsPattern, migrationsFamily, migrationsFormat)
}

// migrationsCommand validates the person/pattern flag combination before
// delegating to showMigrations.
func migrationsCommand(args []string, archive, pattern string, family bool, format string) error {
	person := ""
	if len(args) > 0 {
		person = args[0]
	}

	switch {
	case person == "" && pattern == "":
		return ErrMigrationsPersonOrPattern
	case person != "" && pattern != "":
		return ErrMigrationsPersonAndPattern
	case family && pattern != "":
		return ErrMigrationsFamilyWithPattern
	}

	return showMigrations(SystemIOStreams(), archive, person, pattern, family, format)
}

// ============================================================================
// Vitals Command
// ============================================================================

var vitalsArchive string

var vitalsCmd = &cobra.Command{
	Use:   "vitals <person>",
	Short: "Show vital records for a person",
	Long: `Display vital records for a person in the archive.

Shows: Name, Sex, Birth, Christening, Death, Burial. An event whose date is only
asserted shows that date and says so; a doubtful event is marked "(?)".
Use "glx summary" for a complete view including all life events.

The person argument can be an exact entity ID (e.g., person-robert-webb) or
a name to search for (e.g., "Jane Miller"). If the name matches multiple
persons, all matches are listed for disambiguation.`,
	Example: `  # Look up by person ID
  glx vitals person-robert-webb

  # Look up by name
  glx vitals "Jane Miller"

  # Specify archive path
  glx vitals "Jane Miller" --archive my-archive`,
	Args: cobra.ExactArgs(1),
	RunE: runVitals,
}

func init() {
	vitalsCmd.Flags().StringVarP(&vitalsArchive, "archive", "a", ".", "Archive path (directory or single file)")
}

func runVitals(_ *cobra.Command, args []string) error {
	return showVitals(vitalsArchive, args[0], vitalsJSON)
}

// ============================================================================
// Evidence Command
// ============================================================================

var (
	evidenceArchive string
	evidenceFormat  string
)

var evidenceCmd = &cobra.Command{
	Use:   "evidence <subject> [property]",
	Short: "Show all evidence for a property, grouped by value",
	Long: `Display every assertion for one subject+property side-by-side, grouped by
value, with the supporting citations and confidence for each.

Where "glx analyze" emits a one-line conflict warning and "glx proof" summarizes
a resolved question, "glx evidence" is for questions still in active research:
it lays out the conflicting answers so you can weigh them. For each value it
shows the supporting reports (citation and source), counts them, and reports the
best confidence. Values are ranked by the status of their claims, then by
confidence, and only then by how many reports give them. Time-varying properties show dated history, with undated claims
in their own section. Best evidence is chosen only among claims whose periods
could overlap. Other properties highlight the best-supported value, or note when
the leading values tie.

Disproven claims never count as support. They are listed in their own
"Disproven" section, with their citations and notes, so the report shows what
was looked at and set aside.

A date that lies wholly inside another recorded value (1697-07-17 inside
BEF 1697-07-18, or a fortnight inside its year) agrees with it: it is listed
under the broader value as lying within it, not as a rival. Citations of the
same source at the same locator are readings of one record and count as one
report, shown as "1 report (3 readings)".

Leave out the property, or give "participants", to see the participation and
existence claims on an event or relationship: every participant assertion,
grouped by person and role, with its citations.

All comparisons use the same rules as analyze, proof and merge-persons: precision
and place-hierarchy refinements agree; approximate date values use ±2 years by
default (--approximation-years overrides this). Distinct place IDs stay distinct.

The subject is any entity an assertion can be about — a person, event, place, or
relationship — matching what "glx add assertion" accepts. That matters because
the two properties most likely to have conflicting answers, date and place, are
normally asserted on the event rather than on the person.

A subject is resolved by exact entity ID first (e.g., event-death-1807), then,
for persons only, by name search (e.g., "Jane Miller"); if the name matches
multiple persons, all matches are listed for disambiguation. The property is
matched exactly, with a case-insensitive fallback when no exact match exists.
Place, person, and event reference values resolve to the referenced entity's
name.`,
	Example: `  # All recorded values for a birthplace property, by ID
  glx evidence person-jane-webb born_at

  # Who is asserted to have taken part in a baptism, and on what evidence
  glx evidence event-baptism-1641 participants

  # The contested date of an event
  glx evidence event-death-1807 date

  # Every recorded name for a place
  glx evidence place-liepen name

  # Look the person up by name
  glx evidence "Jane Miller" residence

  # Machine-readable output
  glx evidence person-jane-webb born_at --format json

  # Specify archive path
  glx evidence person-jane-webb occupation --archive my-archive`,
	Args: cobra.RangeArgs(1, 2),
	RunE: runEvidence,
}

func init() {
	evidenceCmd.Flags().StringVarP(&evidenceArchive, "archive", "a", ".", "Archive path (directory or single file)")
	evidenceCmd.Flags().StringVar(&evidenceFormat, "format", "text", "Output format: text or json")
}

func runEvidence(cmd *cobra.Command, args []string) error {
	opts, err := commandComparisonOptions(cmd)
	if err != nil {
		return err
	}

	property := ""
	if len(args) > 1 {
		property = args[1]
	}

	return showEvidence(SystemIOStreams(), evidenceArchive, args[0], property, evidenceFormat, opts)
}

// ============================================================================
// Census Command
// ============================================================================

var censusCmd = &cobra.Command{
	Use:   "census",
	Short: "Bulk census record tools",
	Long: `Tools for working with census records in a GENEALOGIX archive.

Subcommands:
  add    Import a census template into the archive`,
	Args: cobra.NoArgs,
	RunE: showHelp,
}

var (
	censusAddFrom    string
	censusAddArchive string
	censusAddDryRun  bool
	censusAddVerbose bool
)

var censusAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Import a census template into the archive",
	Long: `Generate GLX entities from a structured census template file.

Reads a YAML census template and generates:
- Person records (new or matched to existing)
- A census event with participants
- A source (new or matched to existing)
- A citation with locator, URL, transcription
- Assertions for birth year, birthplace, sex, occupation, residence

The template format uses a simple YAML structure describing the census
year, location, household members, and citation details. Members can
reference existing persons by ID or by name (matched against the archive).

Head-only schedules (US 1790-1840 and similar) are supported: list the
tick-mark columns under household.tally (sex, age_from, age_to, count,
status), and add any known household member the schedule counts but does
not name with named: false. Such members get role household_member and a
low-confidence residence assertion, and are treated as found in that census
by analyze, coverage, and households. household.neighbors records nearby
households on the page (name, person, position, page, line).

Each new record gets an ID such as person-a3f8d2c1, with 8 random hex
characters. Use --verbose to list the IDs of the new persons. A preview with
--dry-run shows example IDs; the real run picks others.

Use --dry-run to preview what would be generated without writing files.`,
	Example: `  # Import a census template
  glx census add --from 1860-census-lane.yaml --archive my-archive

  # Preview without writing
  glx census add --from 1860-census-lane.yaml --archive my-archive --dry-run

  # Verbose output
  glx census add --from 1860-census-lane.yaml --archive my-archive --verbose`,
	Args: cobra.NoArgs,
	RunE: runCensusAdd,
}

func init() {
	censusCmd.AddCommand(censusAddCmd)

	censusAddCmd.Flags().StringVar(&censusAddFrom, "from", "", "Path to census template YAML file (required)")
	censusAddCmd.Flags().StringVarP(&censusAddArchive, "archive", "a", ".", "Archive path (directory)")
	censusAddCmd.Flags().BoolVar(&censusAddDryRun, "dry-run", false, "Preview generated entities without writing files")
	censusAddCmd.Flags().BoolVarP(&censusAddVerbose, "verbose", "v", false, "Show detailed summary of generated entities")

	_ = censusAddCmd.MarkFlagRequired("from")
}

func runCensusAdd(_ *cobra.Command, _ []string) error {
	return censusAdd(censusAddFrom, censusAddArchive, censusAddDryRun, censusAddVerbose)
}

// ============================================================================
// Households Command (census household reconstruction)
// ============================================================================

var (
	householdsArchive   string
	householdsPlace     string
	householdsYear      int
	householdsNeighbors bool
	householdsFormat    string
)

var householdsCmd = &cobra.Command{
	Use:   "households [person]",
	Short: "Reconstruct census households",
	Long: `Reconstruct census households from the archive. Every census event is one
household: the people enumerated in it, with their role, relationship to the
head, and age at the census (participant property age_at_event).

Members are listed head first, then by age, oldest first. The head is the
participant whose relationship_to_head is "head", otherwise the first named
participant in a principal/subject role. Members a head-only schedule counts
without naming (participant property named: false) are marked "counted, not
named", and the event's household tally (the tick-mark columns of 1790-1840
style schedules) is printed under the members.

With a person, lists each census household that person appears in. With
--place, lists every census household at that place or any place inside it;
combine with --year to look at a single enumeration. --neighbors adds the
households recorded as page neighbors on each census event.

The person argument can be an exact entity ID or a name to search for.`,
	Example: `  # Every census household a person appears in
  glx households person-robert-webb

  # One census year only
  glx households person-robert-webb --year 1860

  # Every household enumerated at a place in 1860
  glx households --place place-millbrook-hartford --year 1860

  # Include page neighbors, for FAN research
  glx households person-abram-baker --neighbors

  # Machine-readable output
  glx households person-robert-webb --format json`,
	Args: cobra.MaximumNArgs(1),
	RunE: runHouseholds,
}

func init() {
	householdsCmd.Flags().StringVarP(&householdsArchive, "archive", "a", ".", "Archive path (directory or single file)")
	householdsCmd.Flags().StringVar(&householdsPlace, "place", "", "Only households at this place ID (includes descendant places)")
	householdsCmd.Flags().IntVar(&householdsYear, "year", 0, "Only households from this census year")
	householdsCmd.Flags().BoolVar(&householdsNeighbors, "neighbors", false, "Show the page neighbors recorded on each census event")
	householdsCmd.Flags().StringVar(&householdsFormat, "format", "text", "Output format: text or json")
}

func runHouseholds(_ *cobra.Command, args []string) error {
	return householdsFromArgs(SystemIOStreams(), args)
}

// householdsFromArgs maps the positional person argument and flags onto
// showHouseholds.
func householdsFromArgs(io *IOStreams, args []string) error {
	opts := householdsOptions{
		PlaceID:   householdsPlace,
		Year:      householdsYear,
		Neighbors: householdsNeighbors,
		Format:    householdsFormat,
	}
	if len(args) > 0 {
		opts.PersonQuery = args[0]
	}

	return showHouseholds(io, householdsArchive, opts)
}

// ============================================================================
// Cluster Command (FAN Club Analysis)
// ============================================================================

var (
	clusterArchive string
	clusterPlace   string
	clusterBefore  int
	clusterAfter   int
	clusterJSON    bool
)

var clusterCmd = &cobra.Command{
	Use:   "cluster <person>",
	Short: "FAN club analysis — find associates of a person",
	Long: `Identify associates of a person using FAN (Friends, Associates, Neighbors)
club analysis — the primary methodology for breaking genealogical brickwalls.

Cross-references the archive to find people connected to the target through:
- Census households: people enumerated in the same census events
- Census neighbors: households recorded as page neighbors on a census event
  (the event's neighbors list), when the neighbor is linked to a person
- Shared events: co-participants in marriages, baptisms, land records, etc.
- Place overlap: people associated with the same places in the same time period

Associates are ranked by connection strength: census household links (3 points),
census neighbor and shared event links (2 points), and place overlap links
(1 point). Multiple connections compound for higher scores.

A link that rests on a doubtful place in an event, the person's or the
associate's, is marked "(?)" and counts 1 point. Places the archive has disproven
make no link, and two candidates for one place in an event are not linked to each
other through it.

The person argument can be an exact entity ID (e.g., person-d-lane) or a
name to search for (e.g., "Mary Green"). If the name matches multiple
persons, all matches are listed for disambiguation.`,
	Example: `  # Show all associates
  glx cluster person-mary-lane

  # Filter to a specific place
  glx cluster person-mary-lane --place place-ironton-sauk-wi

  # Filter to a time range
  glx cluster person-mary-lane --before 1860 --after 1840

  # JSON output for downstream tooling
  glx cluster person-mary-lane --json

  # Use a specific archive
  glx cluster "Mary Green" --archive my-archive`,
	Args: cobra.ExactArgs(1),
	RunE: runCluster,
}

func init() {
	clusterCmd.Flags().StringVarP(&clusterArchive, "archive", "a", ".", "Archive path (directory or single file)")
	clusterCmd.Flags().StringVar(&clusterPlace, "place", "", "Filter by place ID (includes descendant places)")
	clusterCmd.Flags().IntVar(&clusterBefore, "before", 0, "Only consider dated events before this year (undated events are still included)")
	clusterCmd.Flags().IntVar(&clusterAfter, "after", 0, "Only consider dated events after this year (undated events are still included)")
	clusterCmd.Flags().BoolVar(&clusterJSON, "json", false, "Output as JSON")
}

func runCluster(_ *cobra.Command, args []string) error {
	return showCluster(clusterArchive, args[0], clusterPlace, clusterBefore, clusterAfter, clusterJSON)
}

// ============================================================================
// Path Command
// ============================================================================

var (
	pathArchive      string
	pathMaxHops      int
	pathAcceptedOnly bool
	pathJSON         bool
)

var pathCmd = &cobra.Command{
	Use:   "path <person-a> <person-b>",
	Short: "Find the shortest relationship path between two people",
	Long: `Find and display the shortest relationship path between two persons
in the archive using breadth-first search.

Traverses all relationship types (parent-child, marriage, sibling,
godparent, neighbor, etc.) to find the shortest connection.

Each hop shows the relationship type and the destination person's role.
Use --max-hops to limit search depth (default 10).

A relationship whose assertions are all disproven is a rejected alternative
and is never followed. A hop along a relationship recorded only as a
hypothesis (low confidence, or a speculative, unresearched, or disputed
status, with no proven assertion) is marked "(?)", and among equally short
paths the one with the fewest such hops is shown. Use --accepted-only to
follow no hypothetical relationships at all.

Person arguments can be exact entity IDs or name substrings.`,
	Example: `  # Find path between two persons by ID
  glx path person-mary-lane person-louenza-mortimer

  # Find path by name
  glx path "Mary Lane" "Louenza Mortimer"

  # Limit search depth
  glx path "Mary Lane" "John Smith" --max-hops 5

  # Follow no relationship recorded only as a hypothesis
  glx path "Mary Lane" "John Smith" --accepted-only

  # JSON output
  glx path "Mary Lane" "John Smith" --json

  # Specify archive path
  glx path "Mary Lane" "John Smith" --archive my-archive`,
	Args: cobra.ExactArgs(2),
	RunE: runPath,
}

func init() {
	pathCmd.Flags().StringVarP(&pathArchive, "archive", "a", ".", "Archive path (directory or single file)")
	pathCmd.Flags().IntVar(&pathMaxHops, "max-hops", 10, "Maximum number of hops to search")
	pathCmd.Flags().BoolVar(&pathAcceptedOnly, "accepted-only", false, "Follow only relationships not recorded as a hypothesis")
	pathCmd.Flags().BoolVar(&pathJSON, "json", false, "Output as JSON")
}

func runPath(_ *cobra.Command, args []string) error {
	return showPath(pathArchive, args[0], args[1], pathMaxHops, pathAcceptedOnly, pathJSON)
}

// ============================================================================
// Duplicates Command
// ============================================================================

var (
	duplicatesArchive   string
	duplicatesThreshold float64
	duplicatesJSON      bool
	duplicatesResolved  bool
)

var duplicatesCmd = &cobra.Command{
	Use:   "duplicates [person]",
	Short: "Detect potential duplicate persons in a GLX archive",
	Long: `Scan a GLX archive for potential duplicate person records.

Compares all persons using a weighted scoring model based on:
  - Name similarity (Levenshtein distance, nickname matching, initials)
  - Phonetic matching (Soundex — catches Schneider/Snider, Mueller/Miller, etc.)
  - Birth/death year proximity
  - Birth/death place match
  - Shared relationships and events in matching roles

A baptism or christening stands in for a birth the archive does not hold, and
a burial or cremation for a death.

Soundex folds Latin accents and sharp-s. Large archives compare exact and
phonetic surname groups. Recorded sex differences and incompatible lifetimes
suppress matches; surname-only or sparse social evidence is insufficient.
Unknown or unrecorded sex stays neutral.

Persons already linked by a direct relationship (parent-child, spouse, etc.)
are automatically skipped since they are known to be distinct individuals.
Pairs whose dated adult roles make them generationally impossible to be the
same person (e.g., a parent, godparent, witness, bride or groom vs. a newborn at
the same time) are also suppressed automatically.

A pair linked as possibly_same_person is listed with what that relationship has
concluded: still under review, or proven to be one person and ready to merge.
Once its assertions say that the two are different people, the pair is only
counted; --include-resolved lists it.

Use --threshold to adjust sensitivity (0.0-1.0, default 0.60).
Higher values = fewer, higher-confidence matches.`,
	Example: `  # Scan for duplicates in current directory
  glx duplicates

  # Scan with higher confidence threshold
  glx duplicates --threshold 0.8

  # Check a specific person for duplicates
  glx duplicates person-robert-webb

  # JSON output for tooling
  glx duplicates --json

  # Scan a specific archive
  glx duplicates --archive my-family-archive`,
	Args: cobra.MaximumNArgs(1),
	RunE: runDuplicates,
}

func init() {
	duplicatesCmd.Flags().StringVarP(&duplicatesArchive, "archive", "a", ".", "Archive path (directory or single file)")
	duplicatesCmd.Flags().Float64Var(&duplicatesThreshold, "threshold", 0.60, "Minimum similarity score (0.0-1.0)")
	duplicatesCmd.Flags().BoolVar(&duplicatesJSON, "json", false, "JSON output")
	duplicatesCmd.Flags().BoolVar(&duplicatesResolved, "include-resolved", false, "Also list pairs already concluded to be different people (JSON always has them)")
}

func runDuplicates(_ *cobra.Command, args []string) error {
	personFilter := ""
	if len(args) == 1 {
		personFilter = args[0]
	}

	return findDuplicates(duplicatesArchive, duplicatesThreshold, personFilter, duplicatesJSON, duplicatesResolved)
}

// ============================================================================
// Coverage Command
// ============================================================================

var (
	coverageArchive string
	coverageJSON    bool
	coverageCountry string
)

var coverageCmd = &cobra.Command{
	Use:   "coverage <person>",
	Short: "Show source coverage matrix for a person",
	Long: `Display a checklist of expected records for a person and which ones are present.

Generates a source coverage matrix based on the person's birth and death years,
showing which census records, vital records, and other documents have been found
versus which are still missing.

Record categories:
  - Census: national and state census records the person should appear in,
    on the schedules of the countries their places name
  - Vital: Birth, death, and marriage records
  - Other: Probate, land, military, and church records

A record counts as found only when evidence backs it: a source about the person,
or an event whose assertion references a citation, source, or media object.
An event on its own is a conclusion, not a record, so it is reported without
counting toward the score -- an estimated birth date reckoned back from a death
entry does not mean a birth record exists.

Only the person's own records count: an event in which they are the principal
or subject (or bride, groom, decedent, ...), or a census on which they are a
member of the household. Events in which they appear in another role -- a
witness, godparent, legatee, grantor -- are someone else's record; they are
listed separately under "Appears in" and do not satisfy a category. Nor does an
event in which the person's own place is only probable or a hypothesis: it is
named, with the reason, beside the record it would have satisfied.

A baptism or christening counts as the birth record, and a burial or cremation
as the death record.

Missing high-priority records are flagged to guide research efforts.

The person argument can be an exact entity ID or a name substring.`,
	Example: `  # Coverage by person ID
  glx coverage person-abc123

  # Coverage by name
  glx coverage "Jane Miller"

  # JSON output
  glx coverage "Jane Miller" --json

  # Specify archive path
  glx coverage "Jane Miller" --archive my-archive

  # Assume UK censuses where the archive names no country
  glx coverage "Jane Miller" --country "United Kingdom"`,
	Args: cobra.ExactArgs(1),
	RunE: runCoverage,
}

func init() {
	coverageCmd.Flags().StringVarP(&coverageArchive, "archive", "a", ".", "Archive path (directory or single file)")
	coverageCmd.Flags().BoolVar(&coverageJSON, "json", false, "Output as JSON")
	coverageCmd.Flags().StringVar(&coverageCountry, "country", "", censusCountryFlagUsage)
}

func runCoverage(_ *cobra.Command, args []string) error {
	return showCoverage(coverageArchive, args[0], coverageCountry, coverageJSON)
}

// ============================================================================
// Analyze Command
// ============================================================================

var (
	analyzeArchive string
	analyzeCheck   string
	analyzeFormat  string
	analyzePerson  string
	analyzeCountry string
)

var analyzeCmd = &cobra.Command{
	Use:   "analyze [person]",
	Short: "Analyze archive for research gaps, evidence quality, and consistency",
	Long: `Run automated analysis on a GENEALOGIX archive to surface research gaps,
unsupported claims, chronological inconsistencies, and suggested next steps.

Analysis categories:
  gaps          Missing data that should be findable (no birth, no parents, etc.)
  evidence      Unsupported or weakly supported claims (no citations, single source)
  consistency   Chronological cross-checks (death before birth, implausible lifespan)
  conflicts     Definite conflicts, possible overlaps, and known disputes
  suggestions   Research recommendations (census years to search, vital records,
                census page neighbors to cross-reference)

Use --check to run a single category. By default, all categories are analyzed.

Conflicts include assertions on the person, their events and relationships,
and competing dates/places on duplicate birth or death events. Definite conflicts
are HIGH, possible overlaps MEDIUM, and known disputes LOW. Disproven claims and
undated temporal values are excluded. Touching periods are history.

Use --approximation-years to change the default ±2-year tolerance for approximate
date values. Use --format json for machine-readable output.`,
	Example: `  # Full analysis of current directory
  glx analyze

  # Focus on one person
  glx analyze person-jane-webb

  # Run only gap analysis
  glx analyze --check gaps

  # JSON output for tooling
  glx analyze --format json

  # Analyze a specific archive
  glx analyze --archive my-archive

  # Assume UK censuses where the archive names no country
  glx analyze --country "United Kingdom"`,
	Args: cobra.MaximumNArgs(1),
	RunE: runAnalyze,
}

func init() {
	analyzeCmd.Flags().StringVarP(&analyzeArchive, "archive", "a", ".", "Archive path (directory or single file)")
	analyzeCmd.Flags().StringVarP(&analyzeCheck, "check", "c", "", "Run a single analysis category (gaps, evidence, consistency, conflicts, suggestions)")
	analyzeCmd.Flags().StringVarP(&analyzeFormat, "format", "f", "", "Output format (json for machine-readable)")
	analyzeCmd.Flags().StringVarP(&analyzePerson, "person", "p", "", "Filter results to a specific person (ID or name)")
	analyzeCmd.Flags().StringVar(&analyzeCountry, "country", "", censusCountryFlagUsage)
}

func runAnalyze(cmd *cobra.Command, args []string) error {
	opts, err := commandComparisonOptions(cmd)
	if err != nil {
		return err
	}
	person := analyzePerson
	if len(args) == 1 {
		person = args[0]
	}

	format := analyzeFormat
	if analyzeJSON {
		format = "json"
	}

	return showAnalysis(analyzeArchive, person, analyzeCheck, format, analyzeCountry, opts)
}

// ============================================================================
// Proof Command
// ============================================================================

var (
	proofArchive  string
	proofQuestion string
	proofFormat   string
)

var proofCmd = &cobra.Command{
	Use:   "proof <person>",
	Short: "Compile evidence into a structured proof summary for a research question",
	Long: `Assemble the evidence bearing on a specific research question about a person
into a structured proof argument, following the BCG Genealogical Proof Standard
(GPS).

The proof gathers every assertion relevant to the question (including assertions
on the person's events and relationships), resolves their citations and sources,
surfaces evidence gaps from the coverage checklist, flags conflicting assertions
(and whether they have been resolved via the assertion ` + "`status`" + ` field), lists any
logged searches that document a reasonably exhaustive search, and ends with a
conclusion: PROVEN, PROBABLE, POSSIBLE, INSUFFICIENT EVIDENCE, or CONFLICTED.

Baptism/christening and burial/cremation evidence bounds birth/death; its date
is not presented as the exact vital date. A burial certainly before death
is a chronology conflict, including in merge-persons preview interpretations.
Only the target person's own participant assertions support their vital proof.
Equivalent Gregorian and Julian dates agree.

Supported research questions:
  parentage   Who are the person's parents?
  birth       When and where was the person born?
  death       When and where did the person die?
  marriage    Whom did the person marry?
  children    Who were the person's children?
  occupation  What occupation or office did the person hold?
  identity    Who was the person, and which namesakes are they told apart from?

Questions with several possible answers (parents, spouses, children, occupations,
same-person links) resolve each candidate on its own: proven, probable,
speculative, or unsupported answers are listed with their own status, and the
question stands at its weakest answer. A candidate whose assertions are all
disproven is listed under "Alternatives Excluded" and never counts, as is one
whose assertions are all disputed beside an accepted answer in the same role.
A disputed candidate with no accepted alternative, a candidate with both a
proven and a disproven assertion, and every open same-person link are
unresolved conflicts. Each relationship or claim is resolved on its own before
the answers about one person are combined, and an occupation claimed for
different periods is one candidate per period. Banns, licenses, contracts and
engagements are context: they name no spouse.

Searches are listed under the question their research log serves: set the log's
` + "`question`" + ` property (e.g. ` + "`question: parentage`" + `), or give it a marriage, parent_child or
event subject (a marriage log serves children only when its question names
them; an event log serves its principals, not a witness or informant, and a
census or other record log the question it names). Other logs about the person
are counted as other research, and serve the identity question. A gap searched
in a source of its type is marked with the search results and no longer heads
the next steps: a census gap only by searches for its year, a marriage-record
gap only by a log about that marriage. A not_searched entry is a plan and marks
nothing. Children are concluded absent only when every logged search came back
not_found, in at least three different sources; any other result is outstanding.

The identity question is CONFLICTED only by what bears on who the person was:
their own birth or death, a fact that holds one value (a name, sex), or an open
same-person link. A dispute about an event they only attended, about their
marriage, or between descriptions, roles or occupations stays in the evidence.

Only definite unresolved conflicts make a conclusion CONFLICTED. Possible
conflicts are marked "possible — check" and reduce support. Undated temporal
claims appear separately. Date precision and place hierarchy refinements agree;
--approximation-years controls the default ±2-year tolerance for approximate dates.

The person argument can be an exact entity ID or a name substring.`,
	Example: `  # Proof summary for a person's parentage
  glx proof person-jane-webb --question parentage

  # Proof for a death, by name
  glx proof "Robert Webb" --question death

  # Machine-readable output
  glx proof person-jane-webb --question parentage --format json

  # Markdown for a research report
  glx proof person-jane-webb --question parentage --format markdown`,
	Args: cobra.ExactArgs(1),
	RunE: runProof,
}

func init() {
	proofCmd.Flags().StringVarP(&proofArchive, "archive", "a", ".", "Archive path (directory or single file)")
	proofCmd.Flags().StringVar(&proofQuestion, "question", "", "Research question (parentage, birth, death, marriage, children, occupation, identity)")
	proofCmd.Flags().StringVarP(&proofFormat, "format", "f", "", "Output format (text, json, markdown)")
	_ = proofCmd.MarkFlagRequired("question")
}

func runProof(cmd *cobra.Command, args []string) error {
	opts, err := commandComparisonOptions(cmd)
	if err != nil {
		return err
	}

	return showProof(SystemIOStreams(), proofArchive, args[0], proofQuestion, proofFormat, opts)
}

// ============================================================================
// Diff Command
// ============================================================================

var (
	diffVerbose bool
	diffShort   bool
	diffJSON    bool
	diffPerson  string
)

var diffCmd = &cobra.Command{
	Use:   "diff <dir1> <dir2>",
	Short: "Compare two GLX archive states",
	Long: `Compare two GLX archive states and show genealogy-aware differences.

Summarizes changes in terms of entities and evidence rather than raw YAML lines.
Shows added, modified, and removed entities along with specific field changes,
confidence upgrades/downgrades, and new evidence.

Output modes:
  (default)  Summary table grouped by entity type
  --verbose  Full field-level details for all modified entities
  --short    Single-line compact summary
  --json     Machine-readable JSON output

Use --person to filter changes relevant to a specific person.`,
	Example: `  # Compare two archive directories
  glx diff ./archive-v1 ./archive-v2

  # Verbose field-level details
  glx diff ./old ./new --verbose

  # Compact one-liner
  glx diff ./old ./new --short

  # JSON output for tooling
  glx diff ./old ./new --json

  # Filter changes for a specific person
  glx diff ./old ./new --person person-jane-webb`,
	Args: cobra.ExactArgs(2),
	RunE: runDiff,
}

func init() {
	diffCmd.Flags().BoolVarP(&diffVerbose, "verbose", "v", false, "Show full field-level details")
	diffCmd.Flags().BoolVar(&diffShort, "short", false, "Compact single-line output")
	diffCmd.Flags().BoolVar(&diffJSON, "json", false, "JSON output")
	diffCmd.Flags().StringVar(&diffPerson, "person", "", "Filter changes for a specific person ID")
}

func runDiff(_ *cobra.Command, args []string) error {
	return diffArchives(args[0], args[1], diffPerson, diffVerbose, diffShort, diffJSON)
}

// ============================================================================
// Search Command
// ============================================================================

var (
	searchArchivePath   string
	searchCaseSensitive bool
	searchTypeFilter    string
	searchJSON          bool
)

var searchCmd = &cobra.Command{
	Use:   "search <query>",
	Short: "Full-text search across all entities",
	Long: `Search all entity types and fields in the archive for a keyword or phrase.
Case-insensitive by default. Use --case-sensitive for exact case matching.
Use --type to restrict results to a specific entity type.`,
	Example: `  # Search for a name across all entities
  glx search "Millbrook" --archive ./archive

  # Case-sensitive search
  glx search "Miller" --archive ./archive --case-sensitive

  # Search only persons
  glx search "Jane" --archive ./archive --type persons`,
	Args: cobra.ExactArgs(1),
	RunE: runSearch,
}

func init() {
	searchCmd.Flags().StringVarP(&searchArchivePath, "archive", "a", ".", "Path to GLX archive")
	searchCmd.Flags().BoolVar(&searchCaseSensitive, "case-sensitive", false, "Case-sensitive search")
	searchCmd.Flags().StringVar(&searchTypeFilter, "type", "", "Filter to entity type (persons, events, places, etc.)")
	searchCmd.Flags().BoolVar(&searchJSON, "json", false, "Output results as JSON")
}

func runSearch(_ *cobra.Command, args []string) error {
	return showSearch(searchArchivePath, args[0], searchCaseSensitive, searchTypeFilter, searchJSON)
}

// ============================================================================
// Rename Command
// ============================================================================

var renameArchive string

var renameCmd = &cobra.Command{
	Use:   "rename <old-id> <new-id>",
	Short: "Rename an entity ID and update all references",
	Long: `Rename an entity ID throughout the archive, atomically updating all
cross-references in events, relationships, assertions, citations, and other entities.

Only typed references are rewritten: fields that refer to an entity of the
renamed type, and properties whose vocabulary definition declares that
reference_type (for example residence, which refers to places). A free-text
property that happens to equal the old ID, or a reference to a same-ID entity
of another type, is left as written.

Works with any entity type: persons, events, relationships, places, sources,
citations, repositories, assertions, and media.`,
	Example: `  # Rename a person
  glx rename person-a3f8d2c1 person-jane-miller --archive ./archive

  # Rename a place
  glx rename place-b7e2f1a0 place-millbrook-hartford --archive ./archive

  # Preview changes without writing
  glx rename person-old person-new --archive ./archive --dry-run`,
	Args: cobra.ExactArgs(2),
	RunE: runRename,
}

func init() {
	renameCmd.Flags().StringVarP(&renameArchive, "archive", "a", ".", "Path to GLX archive")
	renameCmd.Flags().BoolVar(&renameDryRun, "dry-run", false, "Show what would change without writing")
}

func runRename(_ *cobra.Command, args []string) error {
	return renameEntities(renameArchive, args[0], args[1], renameDryRun)
}

// ============================================================================
// Merge Command
// ============================================================================

var (
	mergeInto      string
	mergePreview   bool
	mergeThreshold float64
	mergeSameIDs   bool
)

var mergeCmd = &cobra.Command{
	Use:   "merge <source>",
	Short: "Merge another archive into the destination archive",
	Long: `Combine two GLX archives by merging all content from the source
into the destination. Duplicate or conflicting vocabularies, property
definitions, and metadata are reported and skipped (the destination version is
kept).

Two archives built separately can use one ID for different things: two GEDCOM
imports can both have a person-1. When a source entity differs from the
destination's entity with the same ID, both are kept. The source's gets a new
ID (person-1-2), everything in the source that refers to it follows, and the
merge lists the new IDs. This works for every entity type and any style of ID.
Entities that are identical in both archives are merged. A source reference to
an entity the source lacks gets a new ID as well, and is reported, rather than
naming the destination's entity.

When a source person looks like someone the destination already has, with a
similar name and a birth or death year at most two years apart, the two are
linked with a possibly_same_person relationship for you to review. Join them with
` + "`glx merge-persons`" + `, or mark the link disproven.

Pass --same-ids when the archives are two edited copies of one archive. An ID
then always means the same entity: if the copies differ, the destination's
version is kept and the difference is reported. No links are added.

Without --same-ids, merge each source only once. Merging it again, even after
it was updated, adds the records that got new IDs, and those that refer to
them, a second time.

For multi-file archives, media binaries referenced by source Media entities
are copied from the source's media/files/ into the destination's
media/files/ after the entity merge. Source files whose content matches an
identically-named binary already in the destination are skipped; collisions
with different-content destination files are resolved by renaming the
source copy (e.g. photo.jpg -> photo-2.jpg) and rewriting the merged Media
entity's URI to match. Single-file destinations cannot hold binaries -- if
the source has any, a warning is printed and the merged Media URIs will
dangle.

Use --preview to see what would happen without modifying any files,
including cross-archive duplicate person detection.

A multi-file destination is updated in place: a changed entity or vocabulary
entry is rewritten in the file that holds it, whatever the archive's layout,
and each new entity gets its own file at ` + "`<type>/<id>.glx`" + `. Files with nothing
to change are left untouched.`,
	Example: `  # Merge another archive into the current one
  glx merge ./other-archive/ --into ./my-archive/

  # Preview merge with duplicate detection
  glx merge ./other-archive/ --into ./my-archive/ --preview

  # Preview with custom similarity threshold
  glx merge ./other-archive/ --into ./my-archive/ --preview --threshold 0.8`,
	Args: cobra.ExactArgs(1),
	RunE: runMerge,
}

func init() {
	mergeCmd.Flags().StringVar(&mergeInto, "into", ".", "Destination archive path")
	mergeCmd.Flags().BoolVar(&mergePreview, "preview", false, "Show detailed merge preview with duplicate detection")
	mergeCmd.Flags().Float64Var(&mergeThreshold, "threshold", defaultMergeThreshold, "Similarity threshold for duplicate detection in preview (0.0-1.0)")
	mergeCmd.Flags().BoolVar(&mergeSameIDs, "same-ids", false, "Treat a shared ID as the same entity, as in two edited copies of one archive")
}

func runMerge(_ *cobra.Command, args []string) error {
	return mergeArchives(args[0], mergeInto, mergeOptions{Preview: mergePreview, Threshold: mergeThreshold, SameIDs: mergeSameIDs})
}

// ============================================================================
// Merge-Driver Command (hidden — invoked by git via .gitattributes)
// ============================================================================

var mergeDriverCmd = &cobra.Command{
	Use:    "merge-driver <base> <ours> <theirs> [origPath]",
	Short:  "Git merge driver for GLX YAML files (invoked by git, not humans)",
	Hidden: true,
	Long: `Custom git merge driver that performs a structural 3-way merge of GLX
YAML files. Configured via .gitattributes and a one-time per-user git
config; not intended to be run directly. See docs/merge-driver.md.

Arguments mirror git's merge-driver protocol: %O %A %B [%P]. The merged
result is written to <ours> (%A) on success. Unresolved conflicts cause
the driver to fall back to git's text merge — standard <<<<<<< markers
land in <ours>, and a diagnostic summary listing both sides' values
(with assertion confidence and citations when applicable) is written to
stderr.`,
	Args: cobra.RangeArgs(3, 4), // git merge-driver signature is %O %A %B [%P]
	RunE: runMergeDriverCmd,
}

func runMergeDriverCmd(_ *cobra.Command, args []string) error {
	in := mergeDriverInputs{
		BasePath:   args[0],
		OursPath:   args[1],
		TheirsPath: args[2],
	}
	if len(args) >= 4 { // %P is git's 4th positional arg
		in.OrigPath = args[3]
	} else {
		in.OrigPath = in.OursPath
	}

	code := runMergeDriver(in, os.Stderr)
	if code == mergeDriverExitClean {
		return nil
	}
	// Exit nonzero without printing a "command failed" line — git interprets
	// the exit code itself as "conflicts remain" and prints its own message.
	// Returning *silentExitError (rather than calling os.Exit here) keeps this
	// RunE testable and lets Cobra's post-run hooks fire normally.
	return &silentExitError{code: int(code)}
}

// ============================================================================
// Merge-Persons Command
// ============================================================================

var (
	mergePersonsArchive       string
	mergePersonsDryRun        bool
	mergePersonsYes           bool
	mergePersonsKeepNewest    bool
	mergePersonsKeepOldest    bool
	mergePersonsNotesStrategy string
)

var mergePersonsCmd = &cobra.Command{
	Use:   "merge-persons <keep-id> <drop-id>",
	Short: "Merge two person entities, keeping the first and folding in the second",
	Long: `Consolidate two person entities into one. The keep-id is retained;
the drop-id's properties, notes, and cross-references are folded into it,
then the drop-id person file is removed.

Resolved possibly_same_person relationships between these two people are
removed and listed in the merge summary, including with --dry-run. Other
relationships are retained and their person references follow the merge.
Whole assertions depending on a removed relationship are deleted, regardless
of status or confidence. ResearchLog subjects are cleared while their research
is retained. Declared relationship-reference properties lose only matching
whole values; sources, citations, media and unrelated assertions remain.

The preview lists every changed entity, deleted claim and cleared/pruned
reference, plus changes to current standing, evidence, proof and coverage.
Deleting claims can change existing interpretations (for example, a relationship
with no remaining assertions is accepted under the existing fallback rules).
Recovery requires a recorded pre-merge version; this command does not commit.

After reporting and validation, Apply this merge? [y/N] defaults to cancellation.
--yes (-y) skips approval but still reports and validates. Noninteractive use
requires --yes. --dry-run only reports, even with --yes, and never prompts.
The preview remains visible with --quiet. A changed archive requires a new preview.
Unrelated pre-existing validation errors are retained; an entity with structural
errors cannot be edited safely and must be repaired first.
Archives with duplicate entity IDs are refused, including in --dry-run;
resolve the duplicates first. Relationships containing both merge IDs must
be resolved before merging, except the binary possibly_same_person candidates
that this command removes and reports. It never silently collapses participants.
When both persons hold the same role in one event, the survivor keeps both
rows; the preview names each such event, and which row was the dropped
person's, so the rows can be reviewed and folded by hand. glx validate
warns about such rows when their notes and properties are also identical.
Merges refuse changes to linked GLX files (including Windows Git
symlink placeholders) before approval, preserving the link and its target.
Unchanged linked files in directory archives are retained. Run with exclusive
archive write access; this command does not coordinate concurrent external writers.

Property merging:
  - Properties present only on drop are copied verbatim.
  - Identical values agree silently.
  - Temporal properties combine non-conflicting dated and undated history,
    including mixed scalar, structured, and list representations.
  - Other multi-value lists are unioned with deep-equal deduplication.
  - Genuine conflicts default to keep's value. --keep-newest or --keep-oldest
    resolves dated collisions while preserving unrelated history.
  - Approximate date values use ±2 years; --approximation-years overrides it.

Notes are combined per --notes-strategy (default: append).

This is the natural follow-on to ` + "`glx duplicates`" + `: once you've identified
that two person records are the same individual, this command consolidates
them. Single-file writes use atomic replacement. Multi-file archives are updated
in place: only changed files are rewritten in their original locations, and
files left empty are deleted. Rollback and interrupted-write recovery safeguard
the operation; unrelated files remain untouched.`,
	Example: `  # Merge person-jungk-1750 into person-juncker-1750
  glx merge-persons person-juncker-1750 person-jungk-1750 --archive ./archive

  # Preview the merge
  glx merge-persons person-a person-b --archive ./archive --dry-run

  # Apply without prompting (for scripts)
  glx merge-persons person-a person-b --archive ./archive --yes

  # Resolve dated conflicts by picking the later entry
  glx merge-persons person-a person-b --archive ./archive --keep-newest

  # Replace keep's notes with drop's
  glx merge-persons person-a person-b --archive ./archive --notes-strategy prefer-drop`,
	Args: cobra.ExactArgs(2),
	RunE: runMergePersons,
}

func init() {
	mergePersonsCmd.Flags().StringVarP(&mergePersonsArchive, "archive", "a", ".", "Path to GLX archive")
	mergePersonsCmd.Flags().BoolVar(&mergePersonsDryRun, "dry-run", false, "Show what would change without writing")
	mergePersonsCmd.Flags().BoolVarP(&mergePersonsYes, "yes", "y", false, "Apply the reported merge without prompting (validation still runs)")
	mergePersonsCmd.Flags().BoolVar(&mergePersonsKeepNewest, "keep-newest", false,
		"For conflicting temporal properties, keep the entry with the later date")
	mergePersonsCmd.Flags().BoolVar(&mergePersonsKeepOldest, "keep-oldest", false,
		"For conflicting temporal properties, keep the entry with the earlier date")
	mergePersonsCmd.Flags().StringVar(&mergePersonsNotesStrategy, "notes-strategy", "append",
		"How to combine notes: append | prefer-keep | prefer-drop")
}

func runMergePersons(cmd *cobra.Command, args []string) error {
	comparison, err := commandComparisonOptions(cmd)
	if err != nil {
		return err
	}
	opts := glxlib.MergePersonsOptions{
		Comparison:    comparison,
		NotesStrategy: glxlib.NotesStrategy(mergePersonsNotesStrategy),
		KeepNewest:    mergePersonsKeepNewest,
		KeepOldest:    mergePersonsKeepOldest,
	}

	return mergePersons(mergePersonsArchive, args[0], args[1], opts, mergePersonsDryRun, mergePersonsYes)
}

// ============================================================================
// Link Command
// ============================================================================

var (
	linkArchive      string
	linkSource       string
	linkCreateSource string
	linkText         string
	linkLocator      string
	linkDryRun       bool
)

var linkCmd = &cobra.Command{
	Use:   "link <familysearch-ark>",
	Short: "Create a FamilySearch citation from an ARK",
	Long: `Create a GLX citation (and, if needed, a FamilySearch repository and source)
from a FamilySearch ARK. Accepts full ARK URLs
(https://www.familysearch.org/ark:/61903/...) as well as bare ARK identifiers
(ark:/61903/...); the citation always records the canonical URL form.

This is an offline, URL-parse-only MVP of the FamilySearch linker described in
issue #87. It performs no network I/O. The citation captures the canonical
URL, today's date as the accessed date, and the ARK under the structured
external_ids property, matching the shape produced by GEDCOM 7 EXID import.

Exactly one of --source or --create-source must be provided. If the target
archive does not already have a repository-familysearch entity, one is
created automatically. If it does, the existing entity is left untouched.

Re-running the command with the same ARK is idempotent — a citation with
the deterministic ID ` + "`citation-familysearch-<slug>`" + ` is not re-created.`,
	Example: `  # Attach to an existing source
  glx link "https://www.familysearch.org/ark:/61903/1:1:C4H8-2DW2" \
    --archive my-family-archive \
    --source source-deutschland-geburten-taufen

  # Create a new source at the same time
  glx link "https://www.familysearch.org/ark:/61903/1:1:C4H8-2DW2" \
    --archive my-family-archive \
    --create-source "Deutschland Geburten und Taufen, 1558-1898" \
    --text "Johann Peter Jungk, 1725"

  # Preview without writing
  glx link "ark:/61903/1:1:C4H8-2DW2" --archive my-archive \
    --source source-fs-index --dry-run`,
	Args: cobra.ExactArgs(1),
	RunE: runLink,
}

func init() {
	linkCmd.Flags().StringVarP(&linkArchive, "archive", "a", ".", "Archive path (directory)")
	linkCmd.Flags().StringVar(&linkSource, "source", "", "Attach the new citation to an existing source ID")
	linkCmd.Flags().StringVar(&linkCreateSource, "create-source", "", "Create a new source with this title and attach the citation to it")
	linkCmd.Flags().StringVar(&linkText, "text", "", "Populate citation.properties.text_from_source")
	linkCmd.Flags().StringVar(&linkLocator, "locator", "", "Populate citation.properties.locator (page, entry number, etc.)")
	linkCmd.Flags().BoolVar(&linkDryRun, "dry-run", false, "Print planned changes without writing files")
}

func runLink(_ *cobra.Command, args []string) error {
	return linkFamilySearchARK(SystemIOStreams(), &linkOptions{
		ARKInput:          args[0],
		ArchivePath:       linkArchive,
		SourceID:          linkSource,
		CreateSourceTitle: linkCreateSource,
		Text:              linkText,
		Locator:           linkLocator,
		DryRun:            linkDryRun,
	})
}

// ============================================================================
// Serve Command
// ============================================================================

var (
	serveHost   string
	servePort   int
	serveEdit   bool
	serveCommit bool
)

var serveCmd = &cobra.Command{
	Use:   "serve [path]",
	Short: "Serve a local browser-based viewer for a GLX archive (prints a URL to open)",
	Long: `Serve a browser-based viewer for a GENEALOGIX archive, read-only unless
--edit is given.

Starts a small local web server and prints a URL to open in your browser
(it does not open the browser for you). The viewer is interactive and shows:
  - Dashboard: entity counts, assertion confidence, and coverage
  - Person profiles: names, vitals, event timeline, assertions with evidence
  - Family tree: interactive pedigree and descendancy charts
  - Sources: every source with its citations and locators

The server binds to localhost by default so the archive stays on your machine.
The archive is loaded once at startup; restart the server to pick up external
edits made by the CLI or a text editor.

With --edit, the viewer can also add people, edit a person's name, sex and
gender, add parent, child and spouse relationships, edit or remove any
relationship, and add, edit and remove events such as a birth, marriage or census.
Additions go through the same checks as 'glx add person', 'glx add relationship'
and 'glx add event' and write the same files. An edit or removal changes only the
file that holds the record, and is refused if that file changed since the page
loaded; a removal is also refused while another record refers to the one removed.
Editing needs a multi-file directory.

With --edit --commit, each of those changes is also recorded as one Git commit
on the current branch, with a message such as "Add person: Jane Webb". The
commit holds only the file that change wrote; anything else you have changed or
staged is left alone. Nothing is pushed, and Git hooks are not run. The archive
must already be committed to a Git repository, with user.name and user.email
set. If a commit cannot be made, the change stays saved and the page says why.

Accepts either a multi-file directory or a single .glx file.
If no path is given, the current directory is used.`,
	Example: `  # Serve the current directory on the default port
  glx serve

  # Serve a specific archive
  glx serve my-family-archive

  # Serve a single-file archive on a custom port
  glx serve family.glx --port 9000

  # Pick any free port (printed on startup)
  glx serve --port 0

  # Allow adding and editing people in the browser
  glx serve my-family-archive --edit

  # Also record each change as a Git commit
  glx serve my-family-archive --edit --commit`,
	Args: cobra.MaximumNArgs(1),
	RunE: runServe,
}

func init() {
	serveCmd.Flags().StringVar(&serveHost, "host", serveDefaultHost, "Host/interface to bind (use 127.0.0.1 to keep the viewer local)")
	serveCmd.Flags().IntVarP(&servePort, "port", "p", serveDefaultPort, "Port to listen on (0 picks any free port)")
	serveCmd.Flags().BoolVar(&serveEdit, "edit", false, "Allow adding and editing people, relationships and events, and removing relationships and events (directory archives only)")
	serveCmd.Flags().BoolVar(&serveCommit, "commit", false, "Record each change made with --edit as a Git commit")
}

func runServe(_ *cobra.Command, args []string) error {
	path := "."
	if len(args) > 0 {
		path = args[0]
	}

	return serveArchive(SystemIOStreams(), serveOptions{
		ArchivePath: path,
		Host:        serveHost,
		Port:        servePort,
		Edit:        serveEdit,
		Commit:      serveCommit,
	})
}

// Cache Command
// ============================================================================

var cacheBuildForce bool

var cacheCmd = &cobra.Command{
	Use:   "cache",
	Short: "Manage the binary archive cache for fast repeated loading",
	Long: `Build and manage a binary cache (.glx/cache.bin) of a multi-file archive.

Every command that loads an archive parses YAML on each run. For large archives
that cost grows to tens of seconds and gigabytes of memory. The binary cache
persists the fully parsed archive so later commands deserialize a blob instead
of re-parsing YAML.

Read commands (summary, query, timeline, analyze, stats, ...) automatically use
a fresh cache when one is present. Set GLX_CACHE=auto to also build the cache on
the first run that misses, or GLX_CACHE=off to ignore the cache entirely.

The cache is derived and disposable. Staleness is detected from a filesystem
(path, size, mtime) fingerprint; a cache that is missing, stale, or unreadable
is silently ignored and the YAML parse runs instead. Like any mtime-based
cache, a content edit that preserves a file's size and mtime is the one change
it cannot detect — use 'glx cache build'/'glx cache clean' to force a refresh
in that case. The archive's git commit and clean state are also recorded and
shown by 'glx cache status', but do not affect staleness. Only multi-file
(directory) archives are supported.`,
	Example: `  # Build a cache for the current archive
  glx cache build

  # Force a rebuild even if the cache is fresh
  glx cache build --force

  # Show cache status (exists, fresh/stale, size, contents)
  glx cache status

  # Remove the cache
  glx cache clean

  # Run a command with auto-build on cache miss
  GLX_CACHE=auto glx summary "Jane Webb"`,
	Args: cobra.NoArgs,
	RunE: showHelp,
}

var cacheBuildCmd = &cobra.Command{
	Use:   "build [archive-path]",
	Short: "Build (or rebuild) the binary cache for an archive",
	Long: `Parse the archive and write a fresh binary cache to .glx/cache.bin.

Without --force this is a no-op when the cache is already fresh. The build
always reads the YAML files (never an existing cache) so the result reflects
the archive's current on-disk state.

If no path is given, the current directory is used.`,
	Example: `  # Build a cache for the current directory
  glx cache build

  # Build a cache for a specific archive
  glx cache build my-family-archive

  # Force a rebuild
  glx cache build --force`,
	Args: cobra.MaximumNArgs(1),
	RunE: runCacheBuild,
}

var cacheCleanCmd = &cobra.Command{
	Use:   "clean [archive-path]",
	Short: "Remove the binary cache for an archive",
	Long: `Delete .glx/cache.bin and, when it is left empty, the .glx directory.

If no path is given, the current directory is used.`,
	Example: `  # Remove the cache in the current directory
  glx cache clean

  # Remove the cache for a specific archive
  glx cache clean my-family-archive`,
	Args: cobra.MaximumNArgs(1),
	RunE: runCacheClean,
}

var cacheStatusCmd = &cobra.Command{
	Use:   "status [archive-path]",
	Short: "Show binary cache status (exists, fresh/stale, size, contents)",
	Long: `Report whether a binary cache exists, whether it is fresh or stale, its
size and build time, and the entity counts captured in its header.

If no path is given, the current directory is used.`,
	Example: `  # Show cache status for the current directory
  glx cache status

  # Show cache status for a specific archive
  glx cache status my-family-archive`,
	Args: cobra.MaximumNArgs(1),
	RunE: runCacheStatus,
}

func init() {
	cacheCmd.AddCommand(cacheBuildCmd)
	cacheCmd.AddCommand(cacheCleanCmd)
	cacheCmd.AddCommand(cacheStatusCmd)

	cacheBuildCmd.Flags().BoolVarP(&cacheBuildForce, "force", "f", false, "Rebuild even if the cache is already fresh")
}

// cacheArgPath returns the archive path from args, defaulting to ".".
func cacheArgPath(args []string) string {
	if len(args) > 0 {
		return args[0]
	}

	return "."
}

func runCacheBuild(_ *cobra.Command, args []string) error {
	return buildCache(SystemIOStreams(), cacheArgPath(args), cacheBuildForce)
}

func runCacheClean(_ *cobra.Command, args []string) error {
	return cleanCache(SystemIOStreams(), cacheArgPath(args))
}

func runCacheStatus(_ *cobra.Command, args []string) error {
	return statusCache(SystemIOStreams(), cacheArgPath(args))
}

// ============================================================================
// Docs Command (build-time tool, hidden from glx --help)
// ============================================================================

var docsOutput string

var docsCmd = &cobra.Command{
	Use:    "docs",
	Short:  "Regenerate CLI reference Markdown under docs/cli/",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE:   runDocs,
}

func init() {
	docsCmd.Flags().StringVarP(&docsOutput, "output", "o", "./docs/cli/", "output directory for generated docs")
}

func runDocs(_ *cobra.Command, _ []string) error {
	return runDocsGen(rootCmd, docsOutput)
}

// MCP Command
var mcpCmd = &cobra.Command{
	Use: "mcp", Short: "Expose an archive to AI clients using Model Context Protocol",
	Args: cobra.NoArgs, RunE: showHelp,
}

var mcpServeCmd = &cobra.Command{
	Use: "serve [archive-path]", Short: "Serve read-only research tools over stdio",
	Long: `Load one archive snapshot and expose sixteen read-only research tools,
archive statistics and vocabulary resources, and a genealogy research prompt
using the Model Context Protocol over stdin/stdout. No network listener is opened.

The optional path defaults to the current directory and may be a directory or
single-file archive. A fresh existing binary cache is reused; this command never
writes a cache or archive files, even with GLX_CACHE=auto. Restart to see edits,
or pass --watch to reload stable source changes automatically without a cache.
Watch mode retains the previous snapshot on read/parse errors and reports them
on stderr. Each request uses one complete snapshot. stdout is reserved for MCP
messages.

Archive data may include living people's personal information. Connect only a
trusted MCP client and check its model provider's data-handling policy. The
server does not contact any AI provider itself.`,
	Example: "  glx mcp serve ./family-archive\n  glx mcp serve --watch ./family-archive\n  glx mcp serve archive.glx",
	Args:    cobra.MaximumNArgs(1), RunE: runMCPServe,
}

func runMCPServe(cmd *cobra.Command, args []string) error {
	path := "."
	if len(args) > 0 {
		path = args[0]
	}

	watch, err := cmd.Flags().GetBool("watch")
	if err != nil {
		return err
	}

	return serveMCP(cmd.Context(), path, watch)
}

func init() {
	mcpServeCmd.Flags().Bool("watch", false, "Automatically reload stable archive changes; retain the previous snapshot on errors")
	mcpCmd.AddCommand(mcpServeCmd)
}

var queryJSON, vitalsJSON, timelineJSON, summaryJSON, ancestorsJSON, descendantsJSON, citeJSON, statsJSON, placesJSON, validateJSON, analyzeJSON bool

func init() {
	queryCmd.Flags().BoolVar(&queryJSON, "json", false, "Output complete matching records as JSON")
	vitalsCmd.Flags().BoolVar(&vitalsJSON, "json", false, "Output as JSON")
	timelineCmd.Flags().BoolVar(&timelineJSON, "json", false, "Output as JSON")
	summaryCmd.Flags().BoolVar(&summaryJSON, "json", false, "Output as JSON")
	ancestorsCmd.Flags().BoolVar(&ancestorsJSON, "json", false, "Output as JSON")
	descendantsCmd.Flags().BoolVar(&descendantsJSON, "json", false, "Output as JSON")
	citeCmd.Flags().BoolVar(&citeJSON, "json", false, "Output as JSON")
	statsCmd.Flags().BoolVar(&statsJSON, "json", false, "Output as JSON")
	placesCmd.Flags().BoolVar(&placesJSON, "json", false, "Output as JSON")
	validateCmd.Flags().BoolVar(&validateJSON, "json", false, "Validate one complete archive and output JSON (not --stdin or fragments)")
	analyzeCmd.Flags().BoolVar(&analyzeJSON, "json", false, "Output as JSON (alias for --format json)")
	validateCmd.MarkFlagsMutuallyExclusive("json", "stdin")
	validateCmd.MarkFlagsMutuallyExclusive("json", "entity-type")
	analyzeCmd.MarkFlagsMutuallyExclusive("json", "format")
}

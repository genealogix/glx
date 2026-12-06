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
	"github.com/spf13/cobra"
)

// setCmd is the parent for every `glx set <entity-type>` subcommand: commands
// that change fields of an entity already in the archive and keep the rest.
var setCmd = &cobra.Command{
	Use:   "set",
	Short: "Change fields of an existing entity",
	Long: `Change fields of an entity that is already in the archive, keeping
every other field as it is.

"glx add <type> --force" replaces an entity whole; "glx set" edits it in
place. Only the file that holds the entity is rewritten, and the edit is
made at the YAML level so the rest of the file keeps its layout. The same
vocabulary and whole-archive validation as "glx add" runs before anything
is written.

Available subcommands:
  set citation       Change a citation's transcription, locator, URL, dates, source, repository or notes
  set research-log   Change a research log's status, conclusions, properties or notes`,
}

var setResearchLogOpts setResearchLogOptions

var setResearchLogCmd = &cobra.Command{
	Use:   "research-log <id>",
	Short: "Change a research log's status, conclusions, properties or notes",
	Long: `Change fields of an existing research log, keeping its searches,
leads, citations and every other field as they are.

--status is validated against the research_log_status_types vocabulary;
--status "" removes it. --conclusions replaces the conclusions;
--conclusions "" removes them. --property key=value (repeatable) sets one
property and leaves the others; --unset-property key (repeatable) removes
one, and naming a property the log does not have is an error. There is no
research-log property vocabulary in this revision, so any key is accepted
and the value is stored as a string. --note (repeatable) appends a note.

At least one change is required. The log ID is printed to stdout.`,
	Example: `  # Close a log
  glx set research-log rl-death --status complete \
    --conclusions "Died intestate; administration granted 1826" --archive ./archive

  # Record when a negative result is worth re-checking, and why
  glx set research-log rl-1850 --property recheck_after=2027-06 \
    --note "The index is still being extended" --archive ./archive

  # Remove a property
  glx set research-log rl-1850 --unset-property recheck_after --archive ./archive`,
	Args: cobra.ExactArgs(1),
	RunE: runSetResearchLog,
}

func runSetResearchLog(cmd *cobra.Command, args []string) error {
	setResearchLogOpts.ID = args[0]
	setResearchLogOpts.StatusSet = cmd.Flags().Changed("status")
	setResearchLogOpts.ConclusionsSet = cmd.Flags().Changed("conclusions")

	return setResearchLog(addStreams(), &setResearchLogOpts)
}

var (
	setCitationOpts       setCitationOptions
	setCitationPropValues = make([]string, len(setCitationPropertyFlags))
)

var setCitationCmd = &cobra.Command{
	Use:   "citation <id>",
	Short: "Change a citation's transcription, locator, URL, dates, source, repository or notes",
	Long: `Change fields of an existing citation, keeping every field not named
as it is: its other properties, external IDs, media and notes.

--text-from-source, --locator, --url, --accessed and --source-date each
replace one property and take the same values as in "glx add citation";
--accessed and --source-date must be valid dates. An empty value
(--url "") removes the property, and removing one the citation does not
have is an error. --source replaces the source and must name an existing
source; it cannot be removed. --repository replaces the repository
override and must name an existing repository; --repository "" removes
it. --note (repeatable) appends a note; existing notes are kept.

At least one change is required. The citation ID is printed to stdout.`,
	Example: `  # Correct a misread word in a transcription
  glx set citation citation-1860-census-webb \
    --text-from-source "John Webb, 35, farmer, born Ohio" --archive ./archive

  # Record a new access date and add a note
  glx set citation citation-1860-census-webb --accessed 2026-04-20 \
    --note "Re-checked against the original image" --archive ./archive

  # Remove the URL
  glx set citation citation-1860-census-webb --url "" --archive ./archive`,
	Args: cobra.ExactArgs(1),
	RunE: runSetCitation,
}

func runSetCitation(cmd *cobra.Command, args []string) error {
	setCitationOpts.ID = args[0]
	setCitationOpts.SourceSet = cmd.Flags().Changed("source")
	setCitationOpts.RepositorySet = cmd.Flags().Changed("repository")
	setCitationOpts.Properties = map[string]string{}
	for i, pf := range setCitationPropertyFlags {
		if cmd.Flags().Changed(pf.flag()) {
			setCitationOpts.Properties[pf.key] = setCitationPropValues[i]
		}
	}

	return setCitation(addStreams(), &setCitationOpts)
}

func init() {
	setCmd.AddCommand(setCitationCmd)
	setCmd.AddCommand(setResearchLogCmd)

	setCitationCmd.Flags().StringVarP(&setCitationOpts.ArchivePath, "archive", "a", ".", "Archive path (directory)")
	setCitationCmd.Flags().BoolVar(&setCitationOpts.SkipValidate, "skip-validate", false, "Skip whole-archive validation (vocab and reference checks still run)")
	setCitationCmd.Flags().BoolVar(&setCitationOpts.DryRun, "dry-run", false, "Print what would be changed without writing files")
	for i, pf := range setCitationPropertyFlags {
		setCitationCmd.Flags().StringVar(&setCitationPropValues[i], pf.flag(), "", pf.usage+`; "" removes it`)
	}
	setCitationCmd.Flags().StringVar(&setCitationOpts.Source, "source", "", "Source ID (must exist)")
	setCitationCmd.Flags().StringVar(&setCitationOpts.Repository, "repository", "", `Repository ID override (must exist); "" removes it`)
	setCitationCmd.Flags().StringArrayVar(&setCitationOpts.Notes, "note", nil, "Append a note (repeatable)")

	setResearchLogCmd.Flags().StringVarP(&setResearchLogOpts.ArchivePath, "archive", "a", ".", "Archive path (directory)")
	setResearchLogCmd.Flags().BoolVar(&setResearchLogOpts.SkipValidate, "skip-validate", false, "Skip whole-archive validation (vocab checks still run)")
	setResearchLogCmd.Flags().BoolVar(&setResearchLogOpts.DryRun, "dry-run", false, "Print what would be changed without writing files")
	setResearchLogCmd.Flags().StringVar(&setResearchLogOpts.Status, "status", "", `Status (vocabulary key in research_log_status_types); "" removes it`)
	setResearchLogCmd.Flags().StringVar(&setResearchLogOpts.Conclusions, "conclusions", "", `Replace the conclusions; "" removes them`)
	setResearchLogCmd.Flags().StringArrayVar(&setResearchLogOpts.Properties, "property", nil, "Set a property, key=value (repeatable; keys are not validated)")
	setResearchLogCmd.Flags().StringArrayVar(&setResearchLogOpts.UnsetProperties, "unset-property", nil, "Remove a property by key (repeatable)")
	setResearchLogCmd.Flags().StringArrayVar(&setResearchLogOpts.Notes, "note", nil, "Append a note (repeatable)")
}

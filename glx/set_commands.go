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

func init() {
	setCmd.AddCommand(setResearchLogCmd)

	setResearchLogCmd.Flags().StringVarP(&setResearchLogOpts.ArchivePath, "archive", "a", ".", "Archive path (directory)")
	setResearchLogCmd.Flags().BoolVar(&setResearchLogOpts.SkipValidate, "skip-validate", false, "Skip whole-archive validation (vocab checks still run)")
	setResearchLogCmd.Flags().BoolVar(&setResearchLogOpts.DryRun, "dry-run", false, "Print what would be changed without writing files")
	setResearchLogCmd.Flags().StringVar(&setResearchLogOpts.Status, "status", "", `Status (vocabulary key in research_log_status_types); "" removes it`)
	setResearchLogCmd.Flags().StringVar(&setResearchLogOpts.Conclusions, "conclusions", "", `Replace the conclusions; "" removes them`)
	setResearchLogCmd.Flags().StringArrayVar(&setResearchLogOpts.Properties, "property", nil, "Set a property, key=value (repeatable; keys are not validated)")
	setResearchLogCmd.Flags().StringArrayVar(&setResearchLogOpts.UnsetProperties, "unset-property", nil, "Remove a property by key (repeatable)")
	setResearchLogCmd.Flags().StringArrayVar(&setResearchLogOpts.Notes, "note", nil, "Append a note (repeatable)")
}

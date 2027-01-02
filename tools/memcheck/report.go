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
	"strings"
)

// buildReport renders the human-readable memory-drift report. It is pure
// (returns a string) so callers do a single write and tests can assert on text.
// findings are expected pre-sorted by byFileLineToken.
func buildReport(memFiles int, findings []finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, "memcheck: checked %d memory file(s) (AGENTS.md/CLAUDE.md) against the repository\n", memFiles)

	if len(findings) == 0 {
		b.WriteString("\n✅ No memory drift detected.\n")

		return b.String()
	}

	fmt.Fprintf(&b, "\n⚠️  Memory drift detected: %d finding(s)\n", len(findings))

	counts := map[severity]int{}
	currentFile := ""
	for i := range findings {
		f := &findings[i]
		counts[f.Severity]++
		if f.File != currentFile {
			currentFile = f.File
			fmt.Fprintf(&b, "\n## %s\n", currentFile)
		}
		fmt.Fprintf(&b, "- **%s** [%s] line %d: %s\n", f.Severity, f.Kind, f.Line, f.Message)
	}

	fmt.Fprintf(&b, "\nSummary: %d major, %d minor, %d info",
		counts[severityMajor], counts[severityMinor], counts[severityInfo])
	b.WriteString("\n\nThe repository is the source of truth — update the memory file to match.\n")

	return b.String()
}

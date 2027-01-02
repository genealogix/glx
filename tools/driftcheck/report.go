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

// buildReport renders the human-readable drift report. It is pure (returns a
// string) so callers do a single write and tests can assert on the text.
func buildReport(findings []finding, schemaFiles int) string {
	parts := []string{
		fmt.Sprintf("driftcheck: compared go-glx types against %d schema files\n", schemaFiles),
	}

	if len(findings) == 0 {
		parts = append(parts, "\n✅ No drift detected.\n")

		return strings.Join(parts, "")
	}

	parts = append(parts, fmt.Sprintf("\n⚠️  Drift detected: %d finding(s)\n", len(findings)))

	counts := map[severity]int{}
	var currentEntity string
	for i := range findings {
		f := &findings[i]
		counts[f.Severity]++
		if f.Entity != currentEntity {
			currentEntity = f.Entity
			parts = append(parts, fmt.Sprintf("\n## %s\n", currentEntity))
		}
		loc := ""
		if f.Line > 0 {
			loc = fmt.Sprintf(" (%s:%d)", f.File, f.Line)
		}
		parts = append(parts, fmt.Sprintf("- **%s** [%s] %s%s\n", f.Severity, f.Category, f.Message, loc))
	}

	summary := fmt.Sprintf("\nSummary: %d critical, %d major, %d minor, %d info",
		counts[severityCritical], counts[severityMajor], counts[severityMinor], counts[severityInfo])
	parts = append(parts, summary,
		"\n\nSchemas are the source of truth — update go-glx/types.go to match.\n")

	return strings.Join(parts, "")
}

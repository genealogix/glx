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
	"strings"
	"testing"
)

func TestBuildReportClean(t *testing.T) {
	out := buildReport(5, nil)
	if !strings.Contains(out, "checked 5 memory file(s)") || !strings.Contains(out, "No memory drift detected") {
		t.Errorf("unexpected clean report:\n%s", out)
	}
}

func TestBuildReportFindings(t *testing.T) {
	findings := []finding{
		{File: "AGENTS.md", Line: 10, Kind: kindPath, Severity: severityMajor, Token: "x/y.ged", Message: "references file `x/y.ged`, which does not exist"},
		{File: "go-glx/AGENTS.md", Line: 4, Kind: kindMakeTarget, Severity: severityMajor, Token: "make foo", Message: "references `make foo`, which is not a target in the Makefile"},
	}
	out := buildReport(5, findings)
	for _, want := range []string{
		"Memory drift detected: 2 finding(s)",
		"## AGENTS.md",
		"## go-glx/AGENTS.md",
		"Summary: 2 major, 0 minor, 0 info",
		"update the memory file to match",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q:\n%s", want, out)
		}
	}
}

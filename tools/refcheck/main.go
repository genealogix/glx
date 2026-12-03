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

// Command refcheck is the reference-integrity gate of the /compact-changelog
// skill (#1608). It compares the `#NNN` issue/PR references in a changelog
// section before and after a consolidation rewrite and fails when the rewrite
// drops, swaps or invents one:
//
//   - forward check (#855): every reference in R_pre - R_drop must survive
//     into R_post;
//   - reverse check (#965): (R_post - R_pre) - R_add must be empty.
//
// R_drop names references that left with entries removed in full (Rule 1 of
// the skill); R_add names additions the user approved. With --apply, the
// rewrite is moved over the original only when both checks pass, so the
// "refuse to write" rule is enforced here rather than left to the caller.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/pflag"
)

// Exit codes: 0 the check passed, 1 it found a dropped or invented
// reference, 2 misuse (bad arguments, unreadable file).
const (
	exitOK      = 0
	exitFailed  = 1
	exitMisuse  = 2
	usageHeader = "usage: go run ./tools/refcheck <before.md> <after.md> [--drop <refs>] [--add <refs>] [--apply]"
)

// errNotRef reports a --drop or --add value that is not a reference.
var errNotRef = errors.New("not a reference (want 681 or #681)")

// refPattern is the reference shape: `#` and digits, in any form a bullet
// carries it — `(#681)`, `Fixes #687`, `(PR #456)`, bare `#673`. Commit SHAs
// are not references in this changelog, so they are not matched.
var refPattern = regexp.MustCompile(`#[0-9]+`)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run parses args, performs the check, and returns the process exit code.
func run(args []string, out, errOut io.Writer) int {
	fs := pflag.NewFlagSet("refcheck", pflag.ContinueOnError)
	fs.SetOutput(errOut)
	drop := fs.StringSlice("drop", nil,
		"references removed on purpose with entries deleted in full (e.g. 681,687 or '#681 #687')")
	add := fs.StringSlice("add", nil,
		"references the user approved adding (e.g. 699)")
	apply := fs.Bool("apply", false,
		"when both checks pass, move <after.md> over <before.md>")
	fs.Usage = func() {
		fmt.Fprintln(errOut, usageHeader)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return exitOK
		}
		fmt.Fprintf(errOut, "refcheck: %v\n", err)

		return exitMisuse
	}
	if fs.NArg() != 2 {
		fs.Usage()

		return exitMisuse
	}
	beforePath, afterPath := fs.Arg(0), fs.Arg(1)
	if beforePath == afterPath {
		fmt.Fprintln(errOut, "refcheck: <before.md> and <after.md> are the same file; write the rewrite to a separate file")

		return exitMisuse
	}

	dropRefs, err := parseRefs(*drop)
	if err != nil {
		fmt.Fprintf(errOut, "refcheck: --drop: %v\n", err)

		return exitMisuse
	}
	addRefs, err := parseRefs(*add)
	if err != nil {
		fmt.Fprintf(errOut, "refcheck: --add: %v\n", err)

		return exitMisuse
	}

	before, err := readRefs(beforePath)
	if err != nil {
		fmt.Fprintf(errOut, "refcheck: %v\n", err)

		return exitMisuse
	}
	after, err := readRefs(afterPath)
	if err != nil {
		fmt.Fprintf(errOut, "refcheck: %v\n", err)

		return exitMisuse
	}

	// A --drop that the original never carried, or an --add it already
	// carried, is a typo: neither changes the result, so it would otherwise
	// pass in silence while the reference the caller meant goes unchecked.
	var misuse []string
	for _, r := range dropRefs {
		if _, ok := before[r]; !ok {
			misuse = append(misuse, fmt.Sprintf("--drop %s: not in %s", r, beforePath))
		}
	}
	for _, r := range addRefs {
		if _, ok := before[r]; ok {
			misuse = append(misuse, fmt.Sprintf("--add %s: already in %s, so it is not an addition", r, beforePath))
		}
	}
	if len(misuse) > 0 {
		for _, m := range misuse {
			fmt.Fprintf(errOut, "refcheck: %s\n", m)
		}

		return exitMisuse
	}

	res := compare(before, after, dropRefs, addRefs)
	report(out, &res, before, after, beforePath, afterPath)

	if !res.ok() {
		if *apply {
			fmt.Fprintf(out, "Not applied: %s is unchanged.\n", beforePath)
		}

		return exitFailed
	}

	if *apply {
		if err := os.Rename(afterPath, beforePath); err != nil {
			fmt.Fprintf(errOut, "refcheck: applying %s: %v\n", afterPath, err)

			return exitMisuse
		}
		fmt.Fprintf(out, "Applied: %s now holds the rewrite.\n", beforePath)
	}

	return exitOK
}

// refLines maps each reference in a file to the 1-based lines it occurs on.
type refLines map[string][]int

// readRefs extracts the references in the file at path.
func readRefs(path string) (refLines, error) {
	// #nosec G304 -- a developer CLI reading the two files its caller named;
	// there is no privilege boundary to cross.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	return extract(string(data)), nil
}

// extract returns every `#NNN` reference in text with the lines it is on.
func extract(text string) refLines {
	refs := refLines{}
	for i, line := range strings.Split(text, "\n") {
		for _, r := range refPattern.FindAllString(line, -1) {
			lines := refs[r]
			if len(lines) == 0 || lines[len(lines)-1] != i+1 {
				refs[r] = append(lines, i+1)
			}
		}
	}

	return refs
}

// parseRefs normalises --drop / --add values. pflag has already split on
// commas; whitespace splits further, and the leading `#` is optional because
// an unquoted `#681` on a shell command line starts a comment.
func parseRefs(values []string) ([]string, error) {
	var refs []string
	for _, v := range values {
		for tok := range strings.FieldsSeq(v) {
			digits := strings.TrimPrefix(tok, "#")
			if digits == "" || strings.Trim(digits, "0123456789") != "" {
				return nil, fmt.Errorf("%q: %w", tok, errNotRef)
			}
			ref := "#" + digits
			if !slices.Contains(refs, ref) {
				refs = append(refs, ref)
			}
		}
	}
	sortRefs(refs)

	return refs, nil
}

// result is the outcome of one comparison.
type result struct {
	expected []string // R_pre - R_drop
	missing  []string // R_expected - R_post: dropped or swapped
	invented []string // (R_post - R_pre) - R_add
	dropped  []string // R_drop, as passed
	added    []string // R_add that the rewrite does carry
	kept     []string // R_drop still present in R_post (so not really dropped)
}

func (r *result) ok() bool { return len(r.missing) == 0 && len(r.invented) == 0 }

// compare applies the forward and reverse checks.
func compare(before, after refLines, drop, add []string) result {
	res := result{dropped: drop}
	for r := range before {
		if slices.Contains(drop, r) {
			if _, ok := after[r]; ok {
				res.kept = append(res.kept, r)
			}

			continue
		}
		res.expected = append(res.expected, r)
		if _, ok := after[r]; !ok {
			res.missing = append(res.missing, r)
		}
	}
	for r := range after {
		if _, ok := before[r]; ok {
			continue
		}
		if slices.Contains(add, r) {
			res.added = append(res.added, r)
		} else {
			res.invented = append(res.invented, r)
		}
	}
	for _, s := range [][]string{res.expected, res.missing, res.invented, res.added, res.kept} {
		sortRefs(s)
	}

	return res
}

// report writes the findings and the one-line summary the skill quotes.
func report(out io.Writer, res *result, before, after refLines, beforePath, afterPath string) {
	for _, r := range res.missing {
		fmt.Fprintf(out, "DROPPED %s: in %s at %s, missing from %s\n",
			r, beforePath, lineList(before[r]), afterPath)
	}
	for _, r := range res.invented {
		fmt.Fprintf(out, "INVENTED %s: in %s at %s, not in %s\n",
			r, afterPath, lineList(after[r]), beforePath)
	}
	for _, r := range res.kept {
		fmt.Fprintf(out, "note: --drop %s is still in %s at %s; it is checked as dropped, not preserved\n",
			r, afterPath, lineList(after[r]))
	}

	summary := fmt.Sprintf("%d/%d preserved, %d invented",
		len(res.expected)-len(res.missing), len(res.expected), len(res.invented))
	if len(res.dropped) > 0 {
		summary += fmt.Sprintf(", %d dropped on purpose (%s)", len(res.dropped), strings.Join(res.dropped, ", "))
	}
	if len(res.added) > 0 {
		summary += fmt.Sprintf(", %d approved addition(s) (%s)", len(res.added), strings.Join(res.added, ", "))
	}
	fmt.Fprintln(out, summary)
}

func lineList(lines []int) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = strconv.Itoa(l)
	}
	if len(lines) == 1 {
		return "line " + parts[0]
	}

	return "lines " + strings.Join(parts, ", ")
}

// sortRefs orders references numerically, so #99 sorts before #100.
func sortRefs(refs []string) {
	// Compare digit strings by length, then lexically: numeric order without
	// parsing, so no reference is too long to sort.
	slices.SortFunc(refs, func(a, b string) int {
		da, db := strings.TrimLeft(a[1:], "0"), strings.TrimLeft(b[1:], "0")
		if len(da) != len(db) {
			return len(da) - len(db)
		}
		if c := strings.Compare(da, db); c != 0 {
			return c
		}

		return strings.Compare(a, b)
	})
}

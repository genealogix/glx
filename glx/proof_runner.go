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
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	glxlib "github.com/genealogix/glx/go-glx"
)

// Output format keys accepted by the proof command.
const (
	proofFormatText     = "text"
	proofFormatJSON     = "json"
	proofFormatMarkdown = "markdown"
	proofFormatMD       = "md"
)

// Static base errors so dynamic context can be wrapped (satisfies err113).
var (
	errUnknownQuestion = glxlib.ErrUnknownResearchQuestion
	errUnknownFormat   = errors.New("unknown format")
)

// showProof loads an archive and prints a structured proof summary for a person
// and research question, following the BCG Genealogical Proof Standard format.
// Human-readable text/markdown is written to io.Out (silenced by --quiet); JSON,
// which is machine-consumable, is written to io.MachineOut so it survives --quiet
// for shell capture.
func showProof(io *IOStreams, archivePath, personQuery, question, format string, options ...glxlib.ComparisonOptions) error {
	topic, ok := glxlib.CanonicalProofQuestion(question)
	if !ok {
		return fmt.Errorf("%w %q (valid: %s)", errUnknownQuestion, question, strings.Join(glxlib.ProofQuestions(), ", "))
	}

	archive, err := loadArchiveForEvidence(io, archivePath)
	if err != nil {
		return err
	}

	personID, _, err := findPersonForCoverage(archive, personQuery)
	if err != nil {
		return err
	}

	result, err := glxlib.BuildProof(archive, personID, topic, glxlib.ProofOptions{Comparison: comparisonOptions(options)})
	if err != nil {
		return err
	}

	switch format {
	case proofFormatJSON:
		return printProofJSON(io, result)
	case proofFormatMarkdown, proofFormatMD:
		printProofMarkdown(io, result)
	case "", proofFormatText:
		printProofText(io, result)
	default:
		return fmt.Errorf("%w %q (valid: %s)", errUnknownFormat, format, strings.Join(proofFormatKeys(), ", "))
	}

	return nil
}

// proofFormatKeys returns the accepted output format tokens, in display order,
// for error messages. Kept in lockstep with the format switch in showProof so
// the valid set advertised to users never drifts from what is actually accepted.
func proofFormatKeys() []string {
	return []string{proofFormatText, proofFormatJSON, proofFormatMarkdown, proofFormatMD}
}

// printProofJSON outputs the proof result as JSON. JSON is machine-consumable, so
// it goes to MachineOut — which, unlike Out, survives --quiet for shell capture.
func printProofJSON(io *IOStreams, result *proofResult) error {
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}
	fmt.Fprintln(io.MachineOut, string(data))

	return nil
}

// printProofText renders the proof result as human-readable terminal output.
func printProofText(io *IOStreams, result *proofResult) {
	io.Printf("Proof Summary: %s (%s)\n\n", result.QuestionText, result.PersonID)
	io.Printf("  Question: %s\n", result.QuestionText)

	io.Printf("\n  Evidence Collected:\n")
	if len(result.Evidence) == 0 {
		io.Println("    (none)")
	}
	for i := range result.Evidence {
		printProofEvidenceText(io, i+1, &result.Evidence[i])
	}

	if len(result.Undated) > 0 {
		io.Printf("\n  Undated:\n")
		for i := range result.Undated {
			printProofEvidenceText(io, i+1, &result.Undated[i])
		}
	}
	io.Printf("\n  Evidence Gaps:\n")
	if len(result.Gaps) == 0 {
		io.Println("    (none identified)")
	}
	for i := range result.Gaps {
		io.Println("    " + gapMarker(&result.Gaps[i]) + " " + gapLine(&result.Gaps[i], " -- ", "HIGH PRIORITY"))
	}

	if len(result.Searches) > 0 {
		io.Printf("\n  Reasonably Exhaustive Search:\n")
		for i := range result.Searches {
			io.Println("    " + formatSearchLine(&result.Searches[i]))
		}
	}
	if line := otherResearchLine(result.OtherSearches); line != "" {
		io.Printf("\n  %s\n", line)
	}

	io.Printf("\n  Conflicts: ")
	if len(result.Conflicts) == 0 {
		io.Println("None identified")
	} else {
		io.Println("")
		for i := range result.Conflicts {
			printProofConflictText(io, &result.Conflicts[i])
		}
	}

	if len(result.Answers) > 0 {
		io.Printf("\n  Answers:\n")
		for i := range result.Answers {
			io.Println("    = " + answerLine(&result.Answers[i]))
			for _, holder := range result.Answers[i].SharedWith {
				io.Println("      also recorded for " + holder)
			}
		}
	}

	if len(result.Excluded) > 0 {
		io.Printf("\n  Alternatives Excluded:\n")
		for i := range result.Excluded {
			io.Println("    x " + excludedAlternativeLine(&result.Excluded[i], " -- ", ""))
			if detail := excludedAlternativeDetail(&result.Excluded[i]); detail != "" {
				io.Println("      " + detail)
			}
		}
	}

	io.Printf("\n  Conclusion: %s\n", result.Conclusion)
	if result.Summary != "" {
		io.Printf("    %s\n", result.Summary)
	}
}

// printProofEvidenceText prints one numbered evidence entry.
func printProofEvidenceText(io *IOStreams, n int, ev *proofEvidence) {
	io.Printf("    %d. %s\n", n, evidenceHeader(ev))

	if detail := evidenceDetail(ev); detail != "" {
		io.Printf("       -> %s\n", detail)
	}
	if ev.Notes != "" {
		io.Printf("       -> %s\n", ev.Notes)
	}
}

// evidenceHeader builds the first line of an evidence entry: the source title
// (or assertion ID) plus the backing reference.
func evidenceHeader(ev *proofEvidence) string {
	if len(ev.Support) == 0 {
		return "Uncited assertion (" + ev.AssertionID + ")"
	}

	s := ev.Support[0]
	title := s.SourceTitle
	if title == "" {
		title = s.SourceID
	}
	if title == "" {
		title = s.Ref
	}
	records, readings := supportRecordCounts(ev.Support, &s)
	header := title + " (" + s.Ref + ")"
	if readings > 1 {
		header += fmt.Sprintf(", %d readings", readings)
	}
	if records > 1 {
		header += fmt.Sprintf(" +%d more", records-1)
	}

	return header
}

// supportRecordCounts counts the distinct records behind an assertion's
// support, and how many of the citations are readings of the first one's
// record. Citations of one source at one locator are readings of one record,
// not corroboration (#1549).
func supportRecordCounts(support []glxlib.ProofSupport, first *glxlib.ProofSupport) (records, readings int) {
	seen := make(map[string]bool, len(support))
	firstKey := supportRecordKey(first)
	for i := range support {
		key := supportRecordKey(&support[i])
		if key == firstKey {
			readings++
		}
		if !seen[key] {
			seen[key] = true
			records++
		}
	}

	return records, readings
}

// supportRecordKey identifies the record a support entry cites: its source
// and locator when it has both, else the entry itself.
func supportRecordKey(s *glxlib.ProofSupport) string {
	if s.SourceID != "" && s.Locator != "" {
		return "record:" + s.SourceID + "|" + strings.ToLower(strings.Join(strings.Fields(s.Locator), " "))
	}

	return s.Kind + ":" + s.Ref
}

// evidenceDetail builds the claim line of an evidence entry.
func evidenceDetail(ev *proofEvidence) string {
	var b strings.Builder
	if ev.Subject != "" {
		b.WriteString(ev.Subject)
		b.WriteString(": ")
	}

	if ev.Property == "" && ev.Value == "" {
		// Existential assertion: only the subject's existence is claimed
		// (optionally scoped by date).
		b.WriteString("existence asserted")
		if ev.Date != "" {
			b.WriteString(" (" + ev.Date + ")")
		}
	} else {
		if ev.Property != "" {
			b.WriteString(ev.Property)
			if ev.Value != "" {
				b.WriteString(" = ")
			}
		}
		b.WriteString(ev.Value)
	}

	if tags := claimTags(ev.Confidence, ev.Status); tags != "" {
		b.WriteString(" [")
		b.WriteString(tags)
		b.WriteString("]")
	}

	return strings.TrimSpace(b.String())
}

// claimTags renders the confidence/status annotation for a claim.
func claimTags(confidence, status string) string {
	var tags []string
	if confidence != "" {
		tags = append(tags, "confidence: "+confidence)
	}
	if status != "" {
		tags = append(tags, "status: "+status)
	}

	return strings.Join(tags, ", ")
}

// printProofConflictText prints one conflict entry.
func printProofConflictText(io *IOStreams, c *proofConflict) {
	io.Printf("    ! %s: %s\n", conflictLabel(c), conflictValuesString(c))
	if c.Resolved {
		io.Printf("      RESOLVED: %s\n", c.Resolution)
	} else if c.Verdict == glxlib.VerdictDisputed {
		io.Printf("      KNOWN DISPUTE — resolution needed\n")
	} else if !c.Definite && c.Verdict != "" {
		io.Printf("      possible — check\n")
	} else {
		io.Printf("      UNRESOLVED — resolution needed\n")
	}
}

// conflictLabel renders the conflict's subject (when known) and property.
func conflictLabel(c *proofConflict) string {
	if c.Subject != "" {
		return c.Subject + " " + c.Property
	}

	return c.Property
}

// conflictValuesString renders the competing values of a conflict.
func conflictValuesString(c *proofConflict) string {
	values := make([]string, 0, len(c.Values))
	for i := range c.Values {
		v := &c.Values[i]
		entry := v.Value
		var tags []string
		if v.Confidence != "" {
			tags = append(tags, v.Confidence)
		}
		if v.Status != "" {
			tags = append(tags, v.Status)
		}
		if len(tags) > 0 {
			entry += " [" + strings.Join(tags, ", ") + "]"
		}
		values = append(values, entry)
	}

	return strings.Join(values, " vs ")
}

// gapLine renders a single evidence-gap line with a separator and priority label.
func gapLine(g *proofGap, sep, highLabel string) string {
	line := g.Label
	if g.Priority == severityHigh {
		line += sep + highLabel
	}
	if g.Description != "" {
		line += sep + g.Description
	}
	if g.Searched != "" {
		line += sep + "searched: " + g.Searched
	}

	return line
}

// formatSearchLine renders a logged search as a single line.
func formatSearchLine(s *proofSearch) string {
	target := s.Source
	if target == "" {
		target = s.Repository
	}
	if s.Collection != "" {
		if target != "" {
			target += " / "
		}
		target += s.Collection
	}

	var b strings.Builder
	if s.Query != "" {
		b.WriteString(s.Query)
	} else {
		b.WriteString("(search)")
	}
	if target != "" {
		b.WriteString(" @ ")
		b.WriteString(target)
	}
	if s.Result != "" {
		b.WriteString(" -> ")
		b.WriteString(s.Result)
		b.WriteString(searchResultAnnotation(s))
	}

	return b.String()
}

// searchResultAnnotation distinguishes outstanding work from a documented
// source gap, carrying the search notes that explain an unavailable source.
func searchResultAnnotation(s *proofSearch) string {
	switch s.Result {
	case glxlib.SearchResultNotSearched:
		return " (outstanding)"
	case glxlib.SearchResultRequiresVisit:
		return " (outstanding: on-site or by request)"
	case glxlib.SearchResultUnavailable:
		if s.Notes != "" {
			return " (documented gap: " + s.Notes + ")"
		}

		return " (documented gap)"
	default:
		return ""
	}
}

// printProofMarkdown renders the proof result as Markdown.
func printProofMarkdown(io *IOStreams, result *proofResult) {
	io.Printf("# Proof Summary: %s\n\n", result.QuestionText)
	io.Printf("- **Person:** %s (`%s`)\n", result.PersonName, result.PersonID)
	io.Printf("- **Question:** %s\n", result.QuestionText)
	io.Printf("- **Conclusion:** %s\n", result.Conclusion)
	if result.Summary != "" {
		io.Printf("- **Summary:** %s\n", result.Summary)
	}

	printMarkdownEvidence(io, result.Evidence)
	if len(result.Undated) > 0 {
		io.Printf("\n## Undated\n\n")
		printMarkdownEvidenceItems(io, result.Undated)
	}
	printMarkdownGaps(io, result.Gaps)
	printMarkdownSearches(io, result.Searches)
	if line := otherResearchLine(result.OtherSearches); line != "" {
		io.Printf("\n_%s_\n", line)
	}
	printMarkdownConflicts(io, result.Conflicts)
	printMarkdownAnswers(io, result.Answers)
	printMarkdownExcluded(io, result.Excluded)
}

// answerLine renders one surviving answer with its own status.
func answerLine(a *proofAnswer) string {
	line := a.Label
	if a.Role != "" && a.Role != glxlib.PersonPropertyOccupation {
		line = strings.ReplaceAll(a.Role, "_", " ") + ": " + line
	}
	if a.Relationship != "" {
		line += " [" + a.Relationship + "]"
	} else if a.Event != "" {
		line += " [" + a.Event + "]"
	}
	line += " -- " + a.Conclusion
	if a.Status == glxlib.ProofStatusSpeculative || a.Status == glxlib.ProofStatusUnsupported {
		line += " (" + a.Status + ")"
	}

	return line
}

// printMarkdownAnswers renders the per-candidate answers as Markdown.
func printMarkdownAnswers(io *IOStreams, answers []proofAnswer) {
	if len(answers) == 0 {
		return
	}
	io.Printf("\n## Answers\n\n")
	for i := range answers {
		io.Printf("- %s\n", strings.Replace(answerLine(&answers[i]), " -- ", " — ", 1))
		for _, holder := range answers[i].SharedWith {
			io.Printf("  - also recorded for %s\n", holder)
		}
	}
}

// otherResearchLine counts the searches of logs about the person that serve
// another question, so they are acknowledged without crowding this one.
func otherResearchLine(searches []proofSearch) string {
	if len(searches) == 0 {
		return ""
	}
	logs := map[string]bool{}
	for i := range searches {
		logs[searches[i].Log] = true
	}
	count := fmt.Sprintf("%d searches", len(searches))
	if len(searches) == 1 {
		count = "1 search"
	}
	logNoun := "logs"
	if len(logs) == 1 {
		logNoun = "log"
	}

	return fmt.Sprintf("Other research on this person: %s in %d research %s not scoped to this question (set a log's question property to list it here).", count, len(logs), logNoun)
}

// gapMarker checks off a gap that this question's searches have covered.
func gapMarker(g *proofGap) string {
	if g.Searched != "" {
		return "[~]"
	}

	return "[ ]"
}

// excludedAlternativeLine names an excluded candidate, the record it was
// excluded from, and why: "Jacob Little (rel-pc-jacob) -- all assertions
// disproven". sep separates the reason; quote wraps each record ID.
func excludedAlternativeLine(e *proofExcludedAlternative, sep, quote string) string {
	line := e.Name
	if e.Role == "distinguished_from" {
		line = "distinguished from " + line
	}
	var refs []string
	for _, ref := range []string{e.Relationship, e.Event} {
		if ref != "" {
			refs = append(refs, quote+ref+quote)
		}
	}
	if len(refs) > 0 {
		line += " (" + strings.Join(refs, ", ") + ")"
	}
	if e.Status == glxlib.ProofStatusDisputed {
		return line + sep + "every surviving assertion disputed"
	}

	return line + sep + "all assertions disproven"
}

// excludedAlternativeDetail lists the assertions, citations and note behind an
// excluded candidate.
func excludedAlternativeDetail(e *proofExcludedAlternative) string {
	var parts []string
	if len(e.Assertions) > 0 {
		parts = append(parts, "assertions: "+strings.Join(e.Assertions, ", "))
	}
	if len(e.Citations) > 0 {
		parts = append(parts, "citations: "+strings.Join(e.Citations, ", "))
	}
	if e.Notes != "" {
		parts = append(parts, e.Notes)
	}

	return strings.Join(parts, "; ")
}

// printMarkdownExcluded renders the excluded-alternatives section as Markdown.
func printMarkdownExcluded(io *IOStreams, excluded []proofExcludedAlternative) {
	if len(excluded) == 0 {
		return
	}
	io.Printf("\n## Alternatives Excluded\n\n")
	for i := range excluded {
		e := &excluded[i]
		io.Printf("- %s\n", excludedAlternativeLine(e, " — ", "`"))
		if detail := excludedAlternativeDetail(e); detail != "" {
			io.Printf("  - %s\n", detail)
		}
	}
}

// printMarkdownEvidence renders the evidence section as Markdown.
func printMarkdownEvidence(io *IOStreams, evidence []proofEvidence) {
	io.Printf("\n## Evidence Collected\n\n")
	if len(evidence) == 0 {
		io.Println("_No evidence collected._")
	}
	printMarkdownEvidenceItems(io, evidence)
}

func printMarkdownEvidenceItems(io *IOStreams, evidence []proofEvidence) {
	for i := range evidence {
		ev := &evidence[i]
		io.Printf("%d. **%s**\n", i+1, evidenceHeader(ev))
		if detail := evidenceDetail(ev); detail != "" {
			io.Printf("   - %s\n", detail)
		}
		if ev.Notes != "" {
			io.Printf("   - %s\n", ev.Notes)
		}
	}
}

// printMarkdownGaps renders the evidence-gaps section as Markdown.
func printMarkdownGaps(io *IOStreams, gaps []proofGap) {
	io.Printf("\n## Evidence Gaps\n\n")
	if len(gaps) == 0 {
		io.Println("_None identified._")
	}
	for i := range gaps {
		marker := "- [ ] "
		if gaps[i].Searched != "" {
			marker = "- [x] "
		}
		io.Println(marker + gapLine(&gaps[i], " — ", "**HIGH PRIORITY**"))
	}
}

// printMarkdownSearches renders the logged-searches section as Markdown.
func printMarkdownSearches(io *IOStreams, searches []proofSearch) {
	if len(searches) == 0 {
		return
	}
	io.Printf("\n## Reasonably Exhaustive Search\n\n")
	for i := range searches {
		io.Println("- " + formatSearchLine(&searches[i]))
	}
}

// printMarkdownConflicts renders the conflicts section as Markdown.
func printMarkdownConflicts(io *IOStreams, conflicts []proofConflict) {
	io.Printf("\n## Conflicts\n\n")
	if len(conflicts) == 0 {
		io.Println("_None identified._")
	}
	for i := range conflicts {
		c := &conflicts[i]
		io.Printf("- **%s:** %s\n", conflictLabel(c), conflictValuesString(c))
		if c.Resolved {
			io.Printf("  - _Resolved:_ %s\n", c.Resolution)
		} else if c.Verdict == glxlib.VerdictDisputed {
			io.Printf("  - _Known dispute — resolution needed._\n")
		} else if !c.Definite && c.Verdict != "" {
			io.Printf("  - _possible — check._\n")
		} else {
			io.Printf("  - _Unresolved — resolution needed._\n")
		}
	}
}

type (
	proofSupport             = glxlib.ProofSupport
	proofEvidence            = glxlib.ProofEvidence
	proofGap                 = glxlib.ProofGap
	proofConflictValue       = glxlib.ConflictValue
	proofConflict            = glxlib.ConflictGroup
	proofSearch              = glxlib.ProofSearch
	proofResult              = glxlib.ProofResult
	proofExcludedAlternative = glxlib.ProofExcludedAlternative
	proofAnswer              = glxlib.ProofAnswer
)

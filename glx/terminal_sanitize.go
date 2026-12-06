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
	"unicode/utf8"
)

// isTerminalControl reports whether r is a control character that a terminal
// would interpret rather than display: the ASCII C0 range (except tab and
// newline, which are ordinary layout), DEL, and the C1 range U+0080–U+009F
// (which includes CSI and OSC introducers). ESC (0x1b) is the usual carrier
// for color, cursor-movement, screen-clear and OSC hyperlink sequences.
func isTerminalControl(r rune) bool {
	if r == '\t' || r == '\n' {
		return false
	}

	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}

// sanitizeForTerminal returns s with terminal control characters replaced by
// their visible Go-style hex escape (for example ESC becomes `\x1b`), so a
// string taken from an archive — a person's name, a place name, a note, a
// filename — cannot inject control sequences into human-readable CLI output.
// Tab and newline are preserved. Bytes that are not valid UTF-8 are escaped
// the same way rather than copied through: on Unix a filename may carry raw
// bytes, and a raw 0x9b is a single-byte CSI to a terminal that honors
// eight-bit controls. Applying this at the output boundary keeps YAML values
// untouched and keeps JSON output (already escaped by encoding/json) as-is.
func sanitizeForTerminal(s string) string {
	if utf8.ValidString(s) && !strings.ContainsFunc(s, isTerminalControl) {
		return s
	}

	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case isTerminalControl(r):
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}

	return b.String()
}

// sanitizedSprintf is fmt.Sprintf with the result safe for the terminal. String
// and error arguments are sanitized before formatting, so a padding verb such
// as %-30s sizes the column on the escaped text a reader sees and a control
// byte does not push the rest of the row out of alignment. The rendered text
// is sanitized again for anything else (the format itself, %v of a struct);
// that pass is a no-op on text already sanitized.
func sanitizedSprintf(format string, args ...any) string {
	var safe []any
	for i, a := range args {
		var s string
		switch v := a.(type) {
		case string:
			s = v
		case error:
			s = v.Error()
		default:
			continue
		}
		// An argument with nothing to escape is passed through untouched.
		if clean := sanitizeForTerminal(s); clean != s {
			if safe == nil {
				safe = append([]any(nil), args...)
			}
			safe[i] = clean
		}
	}
	if safe != nil {
		args = safe
	}

	return sanitizeForTerminal(fmt.Sprintf(format, args...))
}

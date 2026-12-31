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

package glx

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// AgeUnit is the finest unit an age is stated in.
type AgeUnit uint8

// Age units, coarsest first.
const (
	AgeUnitYear AgeUnit = iota
	AgeUnitMonth
	AgeUnitDay
)

// Age is an age recorded at an event: a participant's age_at_event, written
// the way GEDCOM writes AGE ("80y 5m 14d", "3m", "> 21y") or as a bare number
// of years ("80"). "about", "abt", "ca" or "c." before it make it approximate,
// to a year either way.
type Age struct {
	Years, Months, Days int
	// Unit is the finest unit given: an age of "80y" says the person was
	// between 80 and 81, one of "80y 5m 14d" names the day.
	Unit AgeUnit
	// Less and Greater mark an age given as an upper ("< 1y") or lower
	// ("> 21y") bound.
	Less, Greater bool
	Approximate   bool
}

var (
	ageTermPattern     = regexp.MustCompile(`^(\d+)\s*([ymwd])`)
	ageApproxPrefixes  = []string{"about ", "abt ", "abt. ", "ca. ", "ca ", "c. ", "circa ", "~"}
	unixEpochJulianDay = 2440588 // Julian Day Number of 1970-01-01
)

// ParseAge reads an age_at_event value. It returns false for a value that
// states no number of years, months, weeks or days, such as GEDCOM's CHILD
// or STILLBORN.
func ParseAge(value string) (Age, bool) {
	s := strings.ToLower(strings.TrimSpace(value))
	var age Age
	for _, prefix := range ageApproxPrefixes {
		if rest, ok := strings.CutPrefix(s, prefix); ok {
			age.Approximate, s = true, strings.TrimSpace(rest)

			break
		}
	}
	switch {
	case strings.HasPrefix(s, "<"):
		age.Less, s = true, strings.TrimSpace(s[1:])
	case strings.HasPrefix(s, ">"):
		age.Greater, s = true, strings.TrimSpace(s[1:])
	}
	if n, err := strconv.Atoi(s); err == nil && n >= 0 {
		age.Years = n

		return age, true
	}
	found := false
	for s != "" {
		m := ageTermPattern.FindStringSubmatch(s)
		if m == nil {
			return Age{}, false
		}
		n, _ := strconv.Atoi(m[1])
		switch m[2] {
		case "y":
			age.Years += n
		case "m":
			age.Months += n
			age.Unit = max(age.Unit, AgeUnitMonth)
		case "w":
			age.Days += 7 * n
			age.Unit = AgeUnitDay
		case "d":
			age.Days += n
			age.Unit = AgeUnitDay
		}
		found = true
		s = strings.TrimSpace(s[len(m[0]):])
	}

	return age, found
}

// String renders the age in GEDCOM's form.
func (a Age) String() string {
	var parts []string
	if a.Years > 0 || (a.Months == 0 && a.Days == 0) {
		parts = append(parts, strconv.Itoa(a.Years)+"y")
	}
	if a.Months > 0 {
		parts = append(parts, strconv.Itoa(a.Months)+"m")
	}
	if a.Days > 0 {
		parts = append(parts, strconv.Itoa(a.Days)+"d")
	}
	s := strings.Join(parts, " ")
	switch {
	case a.Less:
		s = "< " + s
	case a.Greater:
		s = "> " + s
	}
	if a.Approximate {
		s = "about " + s
	}

	return s
}

// dayWindow is an inclusive range of days, as civil Gregorian dates.
type dayWindow struct{ first, last time.Time }

func (w dayWindow) intersects(o dayWindow) bool {
	return !w.last.Before(o.first) && !o.last.Before(w.first)
}

// glx renders the window as a GLX date: one day, a BET range, or BEF for a
// window with no first day.
func (w dayWindow) glx() string {
	if w.first.IsZero() {
		return "BEF " + isoDay(w.last.AddDate(0, 0, 1))
	}
	if w.first.Equal(w.last) {
		return isoDay(w.first)
	}

	return "BET " + isoDay(w.first) + " AND " + isoDay(w.last)
}

func isoDay(t time.Time) string { return t.Format("2006-01-02") }

// dateWindow returns the days a Gregorian or Julian date can denote, as
// Gregorian dates, so that a Julian baptism and a Gregorian burial are counted
// on one calendar. Open, reversed and other-calendar dates have no window.
func dateWindow(value DateString) (dayWindow, bool) {
	d, err := value.Parse()
	if err != nil || d.IsZero() {
		return dayWindow{}, false
	}
	b := d.ChronologyBounds(0)
	if !b.Known || b.Reversed || b.Outer.Start == math.MinInt || b.Outer.End == math.MaxInt {
		return dayWindow{}, false
	}

	return dayWindow{first: julianDayTime(b.Outer.Start), last: julianDayTime(b.Outer.End - 1)}, true
}

// julianDayTime converts a Julian Day Number to its proleptic Gregorian date.
func julianDayTime(jdn int) time.Time {
	return time.Date(1970, time.January, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, jdn-unixEpochJulianDay)
}

// addAge moves t by years, months and days. A day of the month past the end
// of the target month is clamped to its last day, the way an age is counted:
// 31 January plus five months is 30 June, not 1 July.
func addAge(t time.Time, years, months, days int) time.Time {
	y, m, d := t.Date()
	total := int(m) - 1 + months + 12*years
	year, month := y+floorDivInt(total, 12), time.Month(total-12*floorDivInt(total, 12)+1)
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()

	return time.Date(year, month, min(d, last), 0, 0, 0, 0, time.UTC).AddDate(0, 0, days)
}

func floorDivInt(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}

	return q
}

// span returns the youngest and oldest the age allows: an age of "80y" is
// anything from 80 years to the day before 81.
func (a Age) span() (young, old Age) {
	young, old = a, a
	switch a.Unit {
	case AgeUnitYear:
		old.Years++
	case AgeUnitMonth:
		old.Months++
	case AgeUnitDay:
		old.Days++
	}
	if a.Approximate {
		young.Years = max(0, young.Years-1)
		old.Years++
	}

	return young, old
}

// latestBirth returns the last day of birth from which the age, counted
// forward, is reached by limit. Counting back from limit lands a few days off
// when the months between differ in length, so that day is only the start of
// the search.
func latestBirth(limit time.Time, years, months, days int) time.Time {
	reached := func(birth time.Time) bool { return !addAge(birth, years, months, days).After(limit) }
	birth := addAge(limit, -years, -months, -days)
	for !reached(birth) {
		birth = birth.AddDate(0, 0, -1)
	}
	for next := birth.AddDate(0, 0, 1); reached(next); next = next.AddDate(0, 0, 1) {
		birth = next
	}

	return birth
}

// birthWindow returns the days a person of this age at an event in window
// could have been born on. A lower bound ("> 21y") says nothing about how much
// older they were, so its window has a zero first day.
func (a Age) birthWindow(event dayWindow) dayWindow {
	switch {
	case a.Less:
		return dayWindow{
			first: latestBirth(event.first, a.Years, a.Months, a.Days).AddDate(0, 0, 1),
			last:  event.last,
		}
	case a.Greater:
		return dayWindow{last: latestBirth(event.last.AddDate(0, 0, -1), a.Years, a.Months, a.Days)}
	}
	young, old := a.span()
	w := dayWindow{
		first: latestBirth(event.first, old.Years, old.Months, old.Days).AddDate(0, 0, 1),
		last:  latestBirth(event.last, young.Years, young.Months, young.Days),
	}
	if w.last.Before(w.first) {
		// No birth gives exactly this age: one month after 28 February is
		// 28 March, and after 1 March 1 April. Name the days either side.
		w.first, w.last = w.last, w.first
	}

	return w
}

// ageCountingAllowance is how many days an age stated in months or days may be
// out before it disagrees with a birth. Clerks counted the odd days with
// months of 28 to 31 days, and with or without the day itself.
const ageCountingAllowance = 3

// admitsBirth reports whether a birth in the anchor window fits the window the
// age implies, allowing for how the days were counted.
func (a Age) admitsBirth(implied, anchor dayWindow) bool {
	if a.Unit != AgeUnitYear {
		anchor.first = anchor.first.AddDate(0, 0, -ageCountingAllowance)
		anchor.last = anchor.last.AddDate(0, 0, ageCountingAllowance)
	}

	return implied.intersects(anchor)
}

// burialDeathAllowance is how long before a burial or cremation the death
// may have come. A burial entry's age is the age at death, so the age is
// counted from any day in that span.
const burialDeathAllowance = 31

// baptismBirthAllowance is how long before a baptism a birth is accepted
// without question when an age is checked against the baptism.
const baptismBirthAllowance = 366

// AgeAtEventConflict is a recorded age that cannot be squared with the
// person's recorded birth or baptism (#1589).
type AgeAtEventConflict struct {
	EventID   string `json:"event_id"`
	EventType string `json:"event_type"`
	EventDate string `json:"event_date"`
	Age       string `json:"age"`
	// ImpliedBirth is the birth the age implies, as a GLX date.
	ImpliedBirth string `json:"implied_birth"`
	// Against names the record it disagrees with ("birth" or "baptism") and
	// AgainstDate that record's date.
	Against     string `json:"against"`
	AgainstDate string `json:"against_date"`
}

// AgeAtEventConflicts checks every age recorded for the person against their
// birth or, failing that, their baptism or christening. An age disagrees when
// the birth it implies, allowing for the age's own precision (a day for
// "80y 5m 14d", a year for "80y", a further year either way for "about 80")
// and a few days for how months and days were counted,
// cannot fall on the recorded birth date, or within a year before the
// baptism. Dates in the Julian calendar are converted first.
func AgeAtEventConflicts(archive *GLXFile, personID string) []AgeAtEventConflict {
	anchor, against, againstDate, ok := ageAnchor(archive, personID, true)
	if !ok {
		return nil
	}
	var conflicts []AgeAtEventConflict
	for _, rec := range recordedAges(archive, personID) {
		implied := rec.age.birthWindow(rec.window)
		if rec.age.admitsBirth(implied, anchor) {
			continue
		}
		conflicts = append(conflicts, AgeAtEventConflict{
			EventID: rec.eventID, EventType: rec.event.Type, EventDate: string(rec.event.Date),
			Age: rec.raw, ImpliedBirth: implied.glx(), Against: against, AgainstDate: againstDate,
		})
	}

	return conflicts
}

// DerivedVital is a birth or death date worked out from a recorded age, not
// recorded itself.
type DerivedVital struct {
	// Date is a GLX date in the Gregorian calendar: a day or a BET range.
	Date string `json:"date"`
	// OnOrBefore marks Date as the latest day the event can fall on: for a
	// death counted from a baptism, since the birth came first, and for a
	// birth counted from an age that is only a lower bound ("> 21y").
	OnOrBefore bool `json:"on_or_before,omitempty"`
	// Basis says how it was derived, e.g. "aged 80y 5m 14d at burial on
	// 1774-07-17, counted from baptism".
	Basis string `json:"basis"`
}

// DerivedVitals works out a person's birth or death from the ages recorded
// for them, for display beside the recorded vitals (#1589):
//
//   - death, when no death date is recorded: an age at burial, cremation or
//     death counted forward from the birth (a day or a range), or from the
//     baptism (a bound: on or before that day, since the birth came first);
//   - birth, when neither a birth nor a baptism date is recorded: counted
//     back from the most precise recorded age, or a bound (on or before
//     that day) when every age is a lower bound ("> 21y").
//
// Either is nil when it cannot be derived.
func DerivedVitals(archive *GLXFile, personID string) (birth, death *DerivedVital) {
	ages := recordedAges(archive, personID)
	if len(ages) == 0 {
		return nil, nil
	}
	if _, event := proofPrimaryEvent(archive, personID, EventTypeDeath); event == nil || event.Date == "" {
		death = derivedDeath(archive, personID, ages)
	}
	if _, _, _, anchored := ageAnchor(archive, personID, false); !anchored {
		birth = derivedBirth(ages)
	}

	return birth, death
}

func derivedDeath(archive *GLXFile, personID string, ages []recordedAge) *DerivedVital {
	anchor, against, _, ok := ageAnchor(archive, personID, false)
	if !ok || !anchor.first.Equal(anchor.last) {
		return nil
	}
	for _, rec := range ages {
		if rec.age.Less || rec.age.Greater || rec.age.Approximate || !endOfLifeEvent(rec.event.Type) {
			continue
		}
		young, old := rec.age.span()
		earliest := addAge(anchor.first, young.Years, young.Months, young.Days)
		latest := addAge(anchor.first, old.Years, old.Months, old.Days).AddDate(0, 0, -1)
		if earliest.After(rec.window.last) {
			continue // the age contradicts the anchor; analyze reports it
		}
		latest = minTime(latest, rec.window.last)
		derived := &DerivedVital{
			Date:  dayWindow{earliest, latest}.glx(),
			Basis: fmt.Sprintf("aged %s at %s on %s, counted from %s", rec.raw, rec.event.Type, rec.event.Date, against),
		}
		if against != EventTypeBirth {
			derived.Date, derived.OnOrBefore = isoDay(latest), true
		}

		return derived
	}

	return nil
}

func derivedBirth(ages []recordedAge) *DerivedVital {
	best := -1
	for i, rec := range ages {
		if best < 0 || betterBirthAge(rec.age, ages[best].age) {
			best = i
		}
	}
	rec := ages[best]
	window := rec.age.birthWindow(rec.window)
	derived := &DerivedVital{
		Date:  window.glx(),
		Basis: fmt.Sprintf("aged %s at %s on %s", rec.raw, rec.event.Type, rec.event.Date),
	}
	if window.first.IsZero() {
		derived.Date, derived.OnOrBefore = isoDay(window.last), true
	}

	return derived
}

// betterBirthAge reports whether a dates a birth better than b: any age beats
// a lower bound, then the more precise unit wins.
func betterBirthAge(a, b Age) bool {
	if a.Greater != b.Greater {
		return b.Greater
	}

	return a.Unit > b.Unit
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}

	return a
}

func endOfLifeEvent(eventType string) bool {
	return eventType == EventTypeBurial || eventType == EventTypeCremation || eventType == EventTypeDeath
}

// recordedAge is one age_at_event recorded for the person.
type recordedAge struct {
	eventID string
	event   *Event
	raw     string
	age     Age
	window  dayWindow
}

// recordedAges lists the parseable ages recorded for the person at dated
// events, in event ID order.
func recordedAges(archive *GLXFile, personID string) []recordedAge {
	if archive == nil {
		return nil
	}
	var out []recordedAge
	for _, id := range sortedKeys(archive.Events) {
		event := archive.Events[id]
		if event == nil {
			continue
		}
		window, ok := dateWindow(event.Date)
		if !ok {
			continue
		}
		if event.Type == EventTypeBurial || event.Type == EventTypeCremation {
			window.first = window.first.AddDate(0, 0, -burialDeathAllowance)
		}
		for _, participant := range event.Participants {
			if participant.Person != personID {
				continue
			}
			raw := propertyString(participant.Properties, ParticipantPropertyAgeAtEvent)
			age, parsed := ParseAge(raw)
			if !parsed {
				continue
			}
			out = append(out, recordedAge{eventID: id, event: event, raw: strings.TrimSpace(raw), age: age, window: window})
		}
	}

	return out
}

// ageAnchor returns the days the person's birth can fall on according to
// their own birth record, or failing that their baptism or christening, with
// the name and date of that record. With allowance, a baptism admits a birth
// up to a year earlier.
func ageAnchor(archive *GLXFile, personID string, allowance bool) (dayWindow, string, string, bool) {
	if _, event := proofPrimaryEvent(archive, personID, EventTypeBirth); event != nil {
		if window, ok := dateWindow(event.Date); ok {
			return window, EventTypeBirth, string(event.Date), true
		}
	}
	for _, rite := range []string{EventTypeBaptism, EventTypeChristening} {
		_, event := proofPrimaryEvent(archive, personID, rite)
		if event == nil {
			continue
		}
		window, ok := dateWindow(event.Date)
		if !ok {
			continue
		}
		if allowance {
			window.first = window.first.AddDate(0, 0, -baptismBirthAllowance)
		}

		return window, rite, string(event.Date), true
	}

	return dayWindow{}, "", "", false
}

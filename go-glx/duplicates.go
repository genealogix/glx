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
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/genealogix/glx/go-glx/glxdate"
)

// DuplicateSignal describes one scoring component for a duplicate pair.
//
// A signal with Weight > 0 is a weighted-sum contributor. Its Weight*Score
// participates in the pair total only when HasData is true; when HasData is
// false (e.g. the dimension is absent on one or both persons), the dimension
// drops out of both numerator and denominator so missing data does not
// artificially deflate the pair's score (#716). A weighted-sum Score of 0
// with HasData true is a real "compared and no match" signal (e.g. birth
// years differ by >2) and is kept in the denominator.
//
// A signal with Weight == 0 is a multiplicative gate: it does not contribute
// to the sum, but its Score (in [0, 1]) multiplies the renormalized pair
// score and is only emitted when it actually fires (Score < 1). Gates ignore
// HasData.
//
// Consumers reconstructing a pair score from signals must handle both shapes.
type DuplicateSignal struct {
	Name    string  `json:"name"`
	Weight  float64 `json:"weight"`
	Score   float64 `json:"score"`
	Detail  string  `json:"detail"`
	HasData bool    `json:"has_data"`
}

// DuplicatePair describes a potential duplicate person pair with a similarity score.
type DuplicatePair struct {
	PersonA string            `json:"person_a"`
	PersonB string            `json:"person_b"`
	Score   float64           `json:"score"`
	Signals []DuplicateSignal `json:"signals"`
	// Identity says what the archive's possibly_same_person relationships
	// between the two records have concluded, one of the DuplicateIdentity
	// values, and "" when there is none. Relationships lists them.
	Identity      string   `json:"identity,omitempty"`
	Relationships []string `json:"relationships,omitempty"`
}

// lifeStartVerb says how a life began when the archive holds a birth event.
const lifeStartVerb = "born"

// What a pair's possibly_same_person relationships have concluded.
const (
	// DuplicateIdentityOpen means the pair is recorded as a suspicion that is
	// still under review.
	DuplicateIdentityOpen = "under_review"
	// DuplicateIdentitySame means the two records are proven to be one person
	// and wait to be merged.
	DuplicateIdentitySame = "same_person"
	// DuplicateIdentityDistinct means the two are concluded to be different
	// people.
	DuplicateIdentityDistinct = "distinct"
)

// DuplicateResult holds the complete duplicate detection output.
type DuplicateResult struct {
	Pairs     []DuplicatePair `json:"pairs"`
	Threshold float64         `json:"threshold"`
	// Resolved holds the pairs that score above the threshold but that the
	// archive has already concluded are two people (#1587). They are not in
	// Pairs.
	Resolved []DuplicatePair `json:"resolved,omitempty"`
}

// DuplicateOptions configures duplicate detection behavior.
type DuplicateOptions struct {
	Threshold    float64
	PersonFilter string
}

// Signal weights for the scoring model.
//
// Sum: 0.20 + 0.10 + 0.20 + 0.15 + 0.10 + 0.10 + 0.10 + 0.05 = 1.00. Keep that
// invariant when adjusting any of these — the weighted-sum renormalization
// path in scorePair (#716) sums effectiveWeight across signals with
// HasData=true, and `TestFindDuplicates_FullData_RegressionUnchanged` asserts
// it equals 1.0 on the all-dimensions-populated fixture.
const (
	weightName         = 0.20
	weightPhonetic     = 0.10
	weightBirthYear    = 0.20
	weightBirthPlace   = 0.15
	weightDeathYear    = 0.10
	weightDeathPlace   = 0.10
	weightRelationship = 0.10
	weightEvents       = 0.05
)

// Signal names that FindPossibleDuplicateLinks tells apart.
const (
	signalBirthYear           = "Birth year"
	signalBirthPlace          = "Birth place"
	signalDeathYear           = "Death year"
	signalDeathPlace          = "Death place"
	signalSharedRelationships = "Shared relationships"
	signalSharedEvents        = "Shared events"
)

// Detail strings used when a scoring dimension reports HasData=false.
const noDataDetail = "no data"

// Below this similarity, a few coincident letters do not make given names alike.
const minimumGivenNameSimilarity = 0.5

// Year-similarity scores for the two graduated within-N-years buckets above
// "exact match" (1.0). Promoted to named constants so the mnd linter doesn't
// flag the literals when they appear inside multi-value returns.
const (
	yearSimWithin1Year  = 0.75
	yearSimWithin2Years = 0.5
)

// Age-plausibility bounds. A person whose first documented year as role=parent
// is X must have been born somewhere in [X-maxParentAge, X-minParentAge].
const (
	minParentAge = 15
	maxParentAge = 100
)

// minAdultRoleAge is the youngest age at which a person is taken to have acted
// in an adult role (see duplicateAdultRoles). It is set low on purpose: children
// of ten or twelve did stand as godparents.
const minAdultRoleAge = 10

// duplicateAdultRoles are the event roles that no small child holds.
var duplicateAdultRoles = map[string]bool{
	ParticipantRoleParent:    true,
	ParticipantRoleSpouse:    true,
	ParticipantRoleBride:     true,
	ParticipantRoleGroom:     true,
	ParticipantRoleWitness:   true,
	ParticipantRoleGodparent: true,
}

// duplicateIndex caches lookup maps built from the archive.
type duplicateIndex struct {
	personEvents          map[string][]string                   // person ID → event IDs
	personRelPeers        map[string]map[string]bool            // person ID → set of related person IDs
	relatedPairs          map[[2]string]bool                    // sorted person ID pairs that share a relationship
	personBirthEvent      map[string]*Event                     // person ID → their birth event (lowest-ID principal role)
	personDeathEvent      map[string]*Event                     // person ID → their death event (lowest-ID principal role)
	personBirthYear       map[string]int                        // person ID → year extracted from their birth event (0 if unknown)
	personEventRoles      map[string]map[string]map[string]bool // person -> event -> role set
	personFirstParentYear map[string]int                        // person ID → earliest year they appear as role=parent (0 if never)
	eventDates            map[*Event]duplicateEventDate         // event → its date, parsed once for the lifetime gate
	events                map[string]*Event                     // event ID → the event as the evidence has it (see duplicateEventView)
	identities            map[[2]string]duplicateIdentity       // sorted person ID pair → what its possibly_same_person links conclude
}

// duplicateIdentity is what the possibly_same_person relationships between two
// records conclude about them.
type duplicateIdentity struct {
	conclusion    string
	relationships []string
}

// duplicateEventDate is an event date parsed once per index, so the
// lifetime gate does not re-parse the same dates for every candidate pair.
type duplicateEventDate struct {
	date   glxdate.Date
	bounds glxdate.Bounds
	parsed bool
}

// FindCrossArchiveDuplicates detects potential duplicate persons between two
// separate archives. Only cross-archive pairs are returned (one person from
// dest, one from src). The archives are not modified.
func FindCrossArchiveDuplicates(dest, src *GLXFile, opts DuplicateOptions) (*DuplicateResult, error) {
	if opts.Threshold < 0.0 || opts.Threshold > 1.0 {
		return nil, fmt.Errorf("%w: %f", ErrInvalidThreshold, opts.Threshold)
	}

	if dest == nil || src == nil || len(dest.Persons) == 0 || len(src.Persons) == 0 {
		return &DuplicateResult{Threshold: opts.Threshold, Pairs: []DuplicatePair{}}, nil
	}

	// Build a combined read-only view for scoring (scorePair needs to look up
	// events/places/relationships from either archive).
	combined := buildCombinedView(dest, src)
	idx := buildDuplicateIndex(combined)

	// Generate only cross-archive pairs
	pairs := generateCrossArchivePairs(dest, src, idx, opts.PersonFilter)

	results := newDuplicateResult(opts.Threshold)
	for _, pair := range pairs {
		personA := combined.Persons[pair[0]]
		personB := combined.Persons[pair[1]]
		if personA == nil || personB == nil {
			continue
		}

		score, signals := scorePair(pair[0], pair[1], personA, personB, combined, idx)
		if score >= opts.Threshold {
			results.add(pair, score, signals, idx)
		}
	}

	return results.sorted(), nil
}

func newDuplicateResult(threshold float64) *DuplicateResult {
	return &DuplicateResult{Threshold: threshold, Pairs: []DuplicatePair{}}
}

// add files a scored pair, apart when the archive has already concluded that
// the two are different people.
func (r *DuplicateResult) add(pair [2]string, score float64, signals []DuplicateSignal, idx *duplicateIndex) {
	identity := idx.identities[sortedPair(pair[0], pair[1])]
	found := DuplicatePair{
		PersonA:       pair[0],
		PersonB:       pair[1],
		Score:         math.Round(score*100) / 100,
		Signals:       signals,
		Identity:      identity.conclusion,
		Relationships: identity.relationships,
	}
	if identity.conclusion == DuplicateIdentityDistinct {
		r.Resolved = append(r.Resolved, found)
	} else {
		r.Pairs = append(r.Pairs, found)
	}
}

// sorted orders both lists by score, highest first.
func (r *DuplicateResult) sorted() *DuplicateResult {
	for _, pairs := range [][]DuplicatePair{r.Pairs, r.Resolved} {
		sort.SliceStable(pairs, func(i, j int) bool {
			return pairs[i].Score > pairs[j].Score
		})
	}

	return r
}

func sortedPair(a, b string) [2]string {
	if a > b {
		a, b = b, a
	}

	return [2]string{a, b}
}

// buildCombinedView creates a read-only GLXFile containing entities from both
// archives. On ID collision, dest wins (consistent with merge semantics).
// The original archives are not modified.
func buildCombinedView(dest, src *GLXFile) *GLXFile {
	combined := &GLXFile{
		Persons:          make(map[string]*Person, len(dest.Persons)+len(src.Persons)),
		Events:           make(map[string]*Event, len(dest.Events)+len(src.Events)),
		Relationships:    make(map[string]*Relationship, len(dest.Relationships)+len(src.Relationships)),
		Places:           make(map[string]*Place, len(dest.Places)+len(src.Places)),
		Assertions:       make(map[string]*Assertion, len(dest.Assertions)+len(src.Assertions)),
		ParticipantRoles: make(map[string]*VocabularyEntry, len(dest.ParticipantRoles)+len(src.ParticipantRoles)),
	}

	// Add src first, then dest (dest overwrites on collision)
	maps.Copy(combined.Persons, src.Persons)
	maps.Copy(combined.Persons, dest.Persons)

	maps.Copy(combined.Events, src.Events)
	maps.Copy(combined.Events, dest.Events)

	maps.Copy(combined.Relationships, src.Relationships)
	maps.Copy(combined.Relationships, dest.Relationships)

	maps.Copy(combined.Places, src.Places)
	maps.Copy(combined.Places, dest.Places)
	maps.Copy(combined.Assertions, dest.Assertions)
	for id, claim := range src.Assertions {
		if !duplicateSourceClaimRetained(claim, dest, src) {
			continue
		}
		// Assertion IDs are per archive: a source claim whose ID a different
		// destination claim already uses is kept under a view-only key rather
		// than silently replaced.
		key := id
		if retained, collision := combined.Assertions[key]; collision && retained != claim && !yamlEqual(retained, claim) {
			key = "\x00source\x00" + id
		}
		combined.Assertions[key] = claim
	}
	maps.Copy(combined.ParticipantRoles, src.ParticipantRoles)
	maps.Copy(combined.ParticipantRoles, dest.ParticipantRoles)

	return combined
}

// A source claim must not attach to a different destination entity merely
// because their IDs collide. Identical retained subjects still share claims.
func duplicateSourceClaimRetained(claim *Assertion, dest, src *GLXFile) bool {
	if claim == nil {
		return false
	}
	ref := claim.Subject
	if !duplicateSourceEntityRetained(ref.Person, dest.Persons, src.Persons) ||
		!duplicateSourceEntityRetained(ref.Event, dest.Events, src.Events) ||
		!duplicateSourceEntityRetained(ref.Relationship, dest.Relationships, src.Relationships) ||
		!duplicateSourceEntityRetained(ref.Place, dest.Places, src.Places) {
		return false
	}

	return claim.Participant == nil || duplicateSourceEntityRetained(claim.Participant.Person, dest.Persons, src.Persons)
}

func duplicateSourceEntityRetained[T any](id string, dest, src map[string]*T) bool {
	if id == "" {
		return true
	}
	retained, collision := dest[id]
	if !collision {
		return true
	}
	incoming := src[id]

	return retained != nil && incoming != nil && (retained == incoming || yamlEqual(retained, incoming))
}

// crossArchivePairThreshold is the combined person count above which surname
// blocking is used to reduce the O(N*M) Cartesian product.
const crossArchivePairThreshold = 200

// generateCrossArchivePairs produces person ID pairs where one is from dest and
// the other from src. Skips pairs that share a relationship in the combined index.
// Uses surname blocking for large archives to avoid O(N*M) explosion.
func generateCrossArchivePairs(dest, src *GLXFile, idx *duplicateIndex, personFilter string) [][2]string {
	if personFilter != "" {
		return generateFilteredCrossArchivePairs(dest, src, idx, personFilter)
	}

	if len(dest.Persons)+len(src.Persons) < crossArchivePairThreshold {
		return generateAllCrossArchivePairs(dest, src, idx)
	}

	return generateBlockedCrossArchivePairs(dest, src, idx)
}

// isCrossArchivePairEligible checks if a dest+src pair should be included.
func isCrossArchivePairEligible(destID, srcID string, idx *duplicateIndex) bool {
	if srcID == destID {
		return false
	}

	a, b := destID, srcID
	if a > b {
		a, b = b, a
	}

	return !idx.relatedPairs[[2]string{a, b}]
}

// generateFilteredCrossArchivePairs returns pairs involving a specific person.
func generateFilteredCrossArchivePairs(dest, src *GLXFile, idx *duplicateIndex, personFilter string) [][2]string {
	var pairs [][2]string

	if _, ok := src.Persons[personFilter]; ok {
		for id := range dest.Persons {
			if isCrossArchivePairEligible(id, personFilter, idx) {
				pairs = append(pairs, [2]string{id, personFilter})
			}
		}
	}

	if _, ok := dest.Persons[personFilter]; ok {
		for id := range src.Persons {
			if isCrossArchivePairEligible(personFilter, id, idx) {
				pairs = append(pairs, [2]string{personFilter, id})
			}
		}
	}

	return sortPairs(pairs)
}

// generateAllCrossArchivePairs returns all dest×src pairs for small archives.
func generateAllCrossArchivePairs(dest, src *GLXFile, idx *duplicateIndex) [][2]string {
	var pairs [][2]string

	for destID := range dest.Persons {
		for srcID := range src.Persons {
			if isCrossArchivePairEligible(destID, srcID, idx) {
				pairs = append(pairs, [2]string{destID, srcID})
			}
		}
	}

	return sortPairs(pairs)
}

// generateBlockedCrossArchivePairs uses surname blocking for large archives.
func generateBlockedCrossArchivePairs(dest, src *GLXFile, idx *duplicateIndex) [][2]string {
	destBlocks := buildSurnameBlocks(dest)
	srcBlocks := buildSurnameBlocks(src)

	seen := make(map[[2]string]bool)
	var pairs [][2]string

	for surname, destBlock := range destBlocks {
		srcBlock, ok := srcBlocks[surname]
		if !ok {
			continue
		}

		for _, destID := range destBlock {
			for _, srcID := range srcBlock {
				a, b := destID, srcID
				if a > b {
					a, b = b, a
				}

				pair := [2]string{a, b}
				if seen[pair] {
					continue
				}

				seen[pair] = true

				if isCrossArchivePairEligible(destID, srcID, idx) {
					pairs = append(pairs, [2]string{destID, srcID})
				}
			}
		}
	}

	return sortPairs(pairs)
}

// buildSurnameBlocks groups person IDs by normalized surname.
func buildSurnameBlocks(archive *GLXFile) map[string][]string {
	blocks := make(map[string][]string)
	for id, person := range archive.Persons {
		if person == nil {
			continue
		}
		_, surname := ExtractNameFields(person.Properties[PersonPropertyName])
		if surname == "" {
			_, surname = splitFullName(PersonDisplayName(person))
		}
		key := strings.ToLower(strings.TrimSpace(surname))
		if key == "" {
			key = "_nosurname"
		}
		blocks["exact:"+key] = append(blocks["exact:"+key], id)
		// Phonetic surname blocks are split by the given name's first folded
		// letter: a common code (S530 covers Schmidt, Smith, Schmitt and Smyth)
		// would otherwise make one block of thousands. Exact-surname blocks
		// still pair every spelling of the given name.
		if code := Soundex(surname); code != "" {
			given, _ := duplicateNameParts(person)
			initial := "_"
			if givenCode := Soundex(given); givenCode != "" {
				initial = givenCode[:1]
			}
			blocks["soundex:"+code+":"+initial] = append(blocks["soundex:"+code+":"+initial], id)
		}
	}

	return blocks
}

// sortPairs sorts pairs for deterministic output.
func sortPairs(pairs [][2]string) [][2]string {
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i][0] != pairs[j][0] {
			return pairs[i][0] < pairs[j][0]
		}

		return pairs[i][1] < pairs[j][1]
	})

	return pairs
}

// FindDuplicates scans an archive for potential duplicate persons.
// Threshold must be between 0.0 and 1.0 inclusive.
func FindDuplicates(archive *GLXFile, opts DuplicateOptions) (*DuplicateResult, error) {
	if opts.Threshold < 0.0 || opts.Threshold > 1.0 {
		return nil, fmt.Errorf("%w: %f", ErrInvalidThreshold, opts.Threshold)
	}

	if archive == nil || len(archive.Persons) < 2 {
		return &DuplicateResult{Threshold: opts.Threshold, Pairs: []DuplicatePair{}}, nil
	}

	idx := buildDuplicateIndex(archive)
	pairs := generateCandidatePairs(archive, idx, opts.PersonFilter)

	results := newDuplicateResult(opts.Threshold)
	for _, pair := range pairs {
		personA := archive.Persons[pair[0]]
		personB := archive.Persons[pair[1]]
		if personA == nil || personB == nil {
			continue
		}

		score, signals := scorePair(pair[0], pair[1], personA, personB, archive, idx)
		if score >= opts.Threshold {
			results.add(pair, score, signals, idx)
		}
	}

	return results.sorted(), nil
}

// buildDuplicateIndex creates lookup maps from the archive.
func buildDuplicateIndex(archive *GLXFile) *duplicateIndex {
	idx := &duplicateIndex{
		personEvents:          make(map[string][]string),
		personEventRoles:      make(map[string]map[string]map[string]bool),
		personRelPeers:        make(map[string]map[string]bool),
		relatedPairs:          make(map[[2]string]bool),
		personBirthEvent:      make(map[string]*Event),
		personDeathEvent:      make(map[string]*Event),
		personBirthYear:       make(map[string]int),
		personFirstParentYear: make(map[string]int),
		eventDates:            make(map[*Event]duplicateEventDate, len(archive.Events)),
		events:                make(map[string]*Event, len(archive.Events)),
		identities:            make(map[[2]string]duplicateIdentity),
	}
	evidence := NewEventEvidenceIndex(archive)

	// Index events by participant; pre-bind birth/death events per person so
	// scorePair doesn't re-sort and scan all events for every candidate pair.
	// Iterate event IDs in sorted order and write only if absent, matching
	// FindPersonEvent's "lowest-ID principal event wins" determinism.
	eventIDs := make([]string, 0, len(archive.Events))
	for id := range archive.Events {
		eventIDs = append(eventIDs, id)
	}
	sort.Strings(eventIDs)

	for _, eventID := range eventIDs {
		event := duplicateEventView(evidence, eventID)
		if event == nil {
			continue
		}
		idx.events[eventID] = event
		idx.eventDates[event] = parseDuplicateEventDate(event)
		eventYear := ExtractFirstYear(string(event.Date))
		for _, p := range event.Participants {
			if p.Person == "" {
				continue
			}
			if idx.personEventRoles[p.Person] == nil {
				idx.personEventRoles[p.Person] = make(map[string]map[string]bool)
			}
			if idx.personEventRoles[p.Person][eventID] == nil {
				idx.personEventRoles[p.Person][eventID] = make(map[string]bool)
				idx.personEvents[p.Person] = append(idx.personEvents[p.Person], eventID)
			}
			role := strings.ToLower(strings.TrimSpace(p.Role))
			idx.personEventRoles[p.Person][eventID][role] = true
			if p.Role == ParticipantRoleParent && eventYear > 0 {
				recordParentYear(idx, p.Person, eventYear)
			}
			if !isVitalPrincipal(event.Type, role) {
				continue
			}
			switch {
			case isBirthEventType(event.Type):
				if previous := idx.personBirthEvent[p.Person]; previous == nil || event.Type == EventTypeBirth && previous.Type != EventTypeBirth {
					idx.personBirthEvent[p.Person] = event
					// A baptism is an upper bound on birth, not a lower bound
					// for the hard parent-age plausibility gate.
					if event.Type == EventTypeBirth {
						idx.personBirthYear[p.Person] = eventYear
					}
				}
			case isDeathEventType(event.Type):
				if previous := idx.personDeathEvent[p.Person]; previous == nil || event.Type == EventTypeDeath && previous.Type != EventTypeDeath {
					idx.personDeathEvent[p.Person] = event
				}
			}
		}
	}

	// Index only surviving relationships and retain the roles to each third person.
	standing := NewRelationshipStandingIndex(archive)
	for _, relID := range sortedKeys(archive.Relationships) {
		rel := archive.Relationships[relID]
		if rel == nil {
			continue
		}
		if rel.Type == RelationshipTypePossiblySamePerson {
			// A suspected duplicate, not two people who are related.
			idx.recordIdentity(relID, rel, standing.Relationship(relID))

			continue
		}
		if standing.Relationship(relID) == RelationshipStandingDisproven {
			continue
		}
		roles := make(map[string]string)
		var (
			personIDs []string
			parentIDs []string
			childYear int
		)
		isParentChild := isParentChildRelType(rel.Type)
		for _, p := range rel.Participants {
			if p.Person == "" || standing.Link(relID, p.Person) == RelationshipStandingDisproven {
				continue
			}
			roles[p.Person] = strings.ToLower(strings.TrimSpace(p.Role))
			personIDs = append(personIDs, p.Person)
			if !isParentChild {
				continue
			}
			switch p.Role {
			case ParticipantRoleParent:
				parentIDs = append(parentIDs, p.Person)
			case ParticipantRoleChild:
				if y := idx.personBirthYear[p.Person]; y > 0 && (childYear == 0 || y < childYear) {
					childYear = y
				}
			}
		}
		if childYear > 0 {
			for _, parentID := range parentIDs {
				recordParentYear(idx, parentID, childYear)
			}
		}
		// Record all pairwise relationships. Parent-child subtypes share one
		// peer kind: being C's parent corroborates identity whichever subtype
		// each archive chose.
		peerKind := strings.ToLower(strings.TrimSpace(rel.Type))
		if isParentChild {
			peerKind = RelationshipTypeParentChild
		}
		for i := 0; i < len(personIDs); i++ {
			for j := i + 1; j < len(personIDs); j++ {
				a, b := personIDs[i], personIDs[j]
				if a > b {
					a, b = b, a
				}
				idx.relatedPairs[[2]string{a, b}] = true

				if idx.personRelPeers[personIDs[i]] == nil {
					idx.personRelPeers[personIDs[i]] = make(map[string]bool)
				}
				idx.personRelPeers[personIDs[i]][peerKind+"\x00"+roles[personIDs[i]]+"\x00"+roles[personIDs[j]]+"\x00"+personIDs[j]] = true

				if idx.personRelPeers[personIDs[j]] == nil {
					idx.personRelPeers[personIDs[j]] = make(map[string]bool)
				}
				idx.personRelPeers[personIDs[j]][peerKind+"\x00"+roles[personIDs[j]]+"\x00"+roles[personIDs[i]]+"\x00"+personIDs[i]] = true
			}
		}
	}

	return idx
}

// duplicateEventView returns the event as its evidence has it: with the date an
// assertion gives when the event states none, and with the people whose place in
// it is more than a hypothesis, those whom only an assertion names included. The
// recorded event itself is returned when the evidence changes nothing.
func duplicateEventView(evidence *EventEvidenceIndex, eventID string) *Event {
	recorded := evidence.archive.Events[eventID]
	if recorded == nil {
		return nil
	}
	date, claim := evidence.Date(eventID)
	places := evidence.Participants(eventID)
	if claim == nil && !slices.ContainsFunc(places, func(p EventParticipant) bool {
		return !p.Listed || p.Standing != RelationshipStandingAccepted
	}) {
		return recorded
	}
	event := *recorded
	event.Date = date
	event.Participants = nil
	for _, p := range places {
		if p.Standing == RelationshipStandingAccepted {
			event.Participants = append(event.Participants, Participant{Person: p.Person, Role: p.Role})
		}
	}

	return &event
}

// recordIdentity files what one possibly_same_person relationship concludes
// about its two records. Several of them are weighed together as merge-persons
// weighs them: one that is proven outweighs any that are disproven.
func (idx *duplicateIndex) recordIdentity(relID string, rel *Relationship, standing RelationshipStanding) {
	if len(rel.Participants) != 2 || rel.Participants[0].Person == rel.Participants[1].Person {
		return
	}
	key := sortedPair(rel.Participants[0].Person, rel.Participants[1].Person)
	held := idx.identities[key]
	held.relationships = append(held.relationships, relID)
	switch standing {
	case RelationshipStandingAccepted:
		held.conclusion = DuplicateIdentitySame
	case RelationshipStandingDisproven:
		if held.conclusion != DuplicateIdentitySame {
			held.conclusion = DuplicateIdentityDistinct
		}
	default:
		if held.conclusion == "" {
			held.conclusion = DuplicateIdentityOpen
		}
	}
	idx.identities[key] = held
}

func recordParentYear(idx *duplicateIndex, personID string, year int) {
	if existing, ok := idx.personFirstParentYear[personID]; !ok || year < existing {
		idx.personFirstParentYear[personID] = year
	}
}

// generateCandidatePairs produces person ID pairs to compare.
// Skips pairs that already share a direct relationship.
func generateCandidatePairs(archive *GLXFile, idx *duplicateIndex, personFilter string) [][2]string {
	ids := make([]string, 0, len(archive.Persons))
	for id := range archive.Persons {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var pairs [][2]string

	if personFilter != "" {
		// Only pairs involving the filtered person
		for _, id := range ids {
			if id == personFilter {
				continue
			}
			a, b := personFilter, id
			if a > b {
				a, b = b, a
			}
			if idx.relatedPairs[[2]string{a, b}] {
				continue
			}
			pairs = append(pairs, [2]string{a, b})
		}

		return pairs
	}

	// For small archives (< 200 persons), do all pairs
	// For larger archives, block by surname to reduce comparisons
	if len(ids) < 200 {
		for i := 0; i < len(ids); i++ {
			for j := i + 1; j < len(ids); j++ {
				if idx.relatedPairs[[2]string{ids[i], ids[j]}] {
					continue
				}
				pairs = append(pairs, [2]string{ids[i], ids[j]})
			}
		}

		return pairs
	}

	// Surname blocking for large archives
	blocks := buildSurnameBlocks(archive)

	seen := make(map[[2]string]bool)
	for _, block := range blocks {
		for i := range block {
			for j := i + 1; j < len(block); j++ {
				a, b := block[i], block[j]
				if a > b {
					a, b = b, a
				}
				pair := [2]string{a, b}
				if seen[pair] || idx.relatedPairs[pair] {
					continue
				}
				seen[pair] = true
				pairs = append(pairs, pair)
			}
		}
	}

	// Sort for deterministic output
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i][0] != pairs[j][0] {
			return pairs[i][0] < pairs[j][0]
		}

		return pairs[i][1] < pairs[j][1]
	})

	return pairs
}

// scorePair computes the similarity score between two persons.
//
// The pair total is a renormalized weighted average across the dimensions
// that actually have data on both sides. Dimensions where HasData is false
// drop out of both the numerator and the denominator, so a pair with only a
// name match (and birth/death/place/etc. simply unrecorded) scores by the
// fraction of name-similarity it shares, not by name-weight alone (#716).
// A weighted-sum dimension that compared and disagreed (e.g. years differ
// by >2) keeps HasData=true and contributes 0 to the numerator while
// remaining in the denominator, which still penalizes real disagreement.
// The age-plausibility gate, when emitted, multiplies the renormalized score.
func scorePair(idA, idB string, personA, personB *Person, archive *GLXFile, idx *duplicateIndex) (float64, []DuplicateSignal) {
	var signals []DuplicateSignal

	// Name similarity
	nameScore, nameDetail, nameHas := scoreNameSimilarity(personA, personB)
	signals = append(signals, DuplicateSignal{"Name similarity", weightName, nameScore, nameDetail, nameHas})

	// Phonetic similarity (#704)
	phonScore, phonDetail, phonHas := scorePhoneticSimilarity(personA, personB)
	signals = append(signals, DuplicateSignal{"Phonetic", weightPhonetic, phonScore, phonDetail, phonHas})

	// Birth year and place
	birthA := idx.personBirthEvent[idA]
	birthB := idx.personBirthEvent[idB]
	byScore, byDetail, byHas := scoreEventYearSimilarity(birthA, birthB)
	signals = append(signals, DuplicateSignal{signalBirthYear, weightBirthYear, byScore, byDetail, byHas})

	bpScore, bpDetail, bpHas := scoreEventPlaceSimilarity(birthA, birthB, archive)
	signals = append(signals, DuplicateSignal{signalBirthPlace, weightBirthPlace, bpScore, bpDetail, bpHas})

	// Death year and place
	deathA := idx.personDeathEvent[idA]
	deathB := idx.personDeathEvent[idB]
	dyScore, dyDetail, dyHas := scoreEventYearSimilarity(deathA, deathB)
	signals = append(signals, DuplicateSignal{signalDeathYear, weightDeathYear, dyScore, dyDetail, dyHas})

	dpScore, dpDetail, dpHas := scoreEventPlaceSimilarity(deathA, deathB, archive)
	signals = append(signals, DuplicateSignal{signalDeathPlace, weightDeathPlace, dpScore, dpDetail, dpHas})

	// Shared relationships
	relScore, relDetail, relHas := scoreSharedRelationships(idA, idB, idx)
	signals = append(signals, DuplicateSignal{signalSharedRelationships, weightRelationship, relScore, relDetail, relHas})

	// Shared events
	evScore, evDetail, evHas := scoreSharedEvents(idA, idB, idx)
	signals = append(signals, DuplicateSignal{signalSharedEvents, weightEvents, evScore, evDetail, evHas})

	// Renormalize across dimensions that have data on both sides.
	var weightedSum, effectiveWeight float64
	for _, sig := range signals {
		if sig.HasData {
			weightedSum += sig.Weight * sig.Score
			effectiveWeight += sig.Weight
		}
	}
	var totalScore float64
	if effectiveWeight > 0 {
		totalScore = weightedSum / effectiveWeight
	}

	// Age plausibility is a multiplicative gate, not a weighted-sum contributor:
	// it can only zero an otherwise-passing pair, never lift one. Emit the signal
	// only when it fires, so plausible pairs keep a clean breakdown.
	if ageScore, ageDetail := scoreAgePlausibility(idA, idB, idx); ageScore < 1.0 {
		signals = append(signals, DuplicateSignal{"Age plausibility", 0, ageScore, ageDetail, true})
		totalScore *= ageScore
	}

	// A name on both sides is the minimum identity evidence. This does not
	// also require the phonetic dimension: Soundex is undefined outside the
	// Latin script, and identical Cyrillic or CJK names must not be dropped.
	if !nameHas {
		signals = append(signals, DuplicateSignal{"Identity evidence", 0, 0, "too little independent evidence", true})
		totalScore = 0
	}
	givenA, _ := duplicateNameParts(personA)
	givenB, _ := duplicateNameParts(personB)
	if (givenA == "" || givenB == "") && !byHas && !bpHas && !dyHas && !dpHas {
		signals = append(signals, DuplicateSignal{"Identity evidence", 0, 0, "surname and social context alone", true})
		totalScore = 0
	}
	if givenA != "" && givenB != "" && compareGivenNames(givenA, givenB) == 0 && !byHas && !dyHas {
		wordsA, hasA := givenPhoneticWords(givenA)
		wordsB, hasB := givenPhoneticWords(givenB)
		if (!hasA || !hasB || !isOrderedPhoneticSubset(wordsA, wordsB)) && totalScore > 0.5 {
			signals = append(signals, DuplicateSignal{"Given names", 0, 0.5 / totalScore, "different given names; social context alone is insufficient", true})
			totalScore = 0.5
		}
	}
	if sexA, sexB := duplicateRecordedSex(personA), duplicateRecordedSex(personB); sexA != "" && sexB != "" && sexA != sexB {
		signals = append(signals, DuplicateSignal{"Recorded sex", 0, 0, sexA + " vs " + sexB, true})
		totalScore = 0
	}
	if reason := duplicateLifetimeConflict(idA, idB, archive, idx); reason != "" {
		signals = append(signals, DuplicateSignal{"Lifetime plausibility", 0, 0, reason, true})
		totalScore = 0
	}

	return totalScore, signals
}

// scoreAgePlausibility returns 0.0 when the pair's dated parent-role evidence
// makes it physically impossible for A and B to be the same person, and 1.0
// otherwise (including when there's not enough dated evidence to rule out).
//
// Rule: if X appears as role=parent in year P, X must have been born somewhere
// in [P-maxParentAge, P-minParentAge]. If the candidate-counterpart Y has a
// known birth year outside that window, A and B cannot be the same person.
// Both directions are checked.
func scoreAgePlausibility(idA, idB string, idx *duplicateIndex) (float64, string) {
	if reason := implausibilityReason(idA, idx.personFirstParentYear[idA], idB, idx.personBirthYear[idB]); reason != "" {
		return 0.0, reason
	}
	if reason := implausibilityReason(idB, idx.personFirstParentYear[idB], idA, idx.personBirthYear[idA]); reason != "" {
		return 0.0, reason
	}

	return 1.0, "plausible"
}

// implausibilityReason returns a non-empty explanation iff the (parent X,
// candidate-birth Y) pair violates the parent-age window.
func implausibilityReason(parentID string, parentYear int, birthID string, birthYr int) string {
	if parentYear <= 0 || birthYr <= 0 {
		return ""
	}
	ageAtParenthood := parentYear - birthYr
	if ageAtParenthood < minParentAge || ageAtParenthood > maxParentAge {
		return fmt.Sprintf("%s parent in %d, %s born %d (would be %d at parenthood)", parentID, parentYear, birthID, birthYr, ageAtParenthood)
	}

	return ""
}

// scoreNameSimilarity compares two persons' names. The third return is true
// iff both persons have a non-empty display name (i.e. the comparison was
// possible); a name-comparison that ran but found no overlap returns
// (0, "no match", true) so the dimension still counts against the pair.
func scoreNameSimilarity(personA, personB *Person) (float64, string, bool) {
	nameA := PersonDisplayName(personA)
	nameB := PersonDisplayName(personB)
	if nameA == "" || nameB == "" {
		return 0, "no name", false
	}

	givenA, surnameA := ExtractNameFields(personA.Properties[PersonPropertyName])
	givenB, surnameB := ExtractNameFields(personB.Properties[PersonPropertyName])

	// If no structured fields, try to split full name
	if givenA == "" && surnameA == "" {
		givenA, surnameA = splitFullName(nameA)
	}
	if givenB == "" && surnameB == "" {
		givenB, surnameB = splitFullName(nameB)
	}

	var score float64
	var parts []string

	// Surname comparison (0.5 of name weight)
	surnameScore := compareSurnames(surnameA, surnameB)
	score += 0.5 * surnameScore
	if surnameScore >= 1.0 {
		parts = append(parts, "surname exact")
	} else if surnameScore > 0 {
		parts = append(parts, "surname similar")
	}

	// Given name comparison (0.5 of name weight)
	givenScore := compareGivenNames(givenA, givenB)
	score += 0.5 * givenScore
	if givenScore >= 1.0 {
		parts = append(parts, "given exact")
	} else if givenScore > 0 {
		parts = append(parts, "given similar")
	}

	detail := strings.Join(parts, ", ")
	if detail == "" {
		detail = "no match"
	}

	return score, detail, true
}

// scorePhoneticSimilarity compares two persons' names by Soundex (#704). The
// third return is true iff at least one sub-comparison (surname or given)
// could actually run — i.e. Soundex yielded a non-empty code on both sides
// for that component. Sub-comparisons that can't run are dropped from the
// average rather than scored 0, so a pair where only surnames are recorded
// scores phonetically on the surname alone.
//
// This signal is independent of and additive to scoreNameSimilarity: a
// Schneider/Snider pair earns Levenshtein-credit on the name signal AND a
// 1.0 on this signal. Single-rune given names (e.g. "J." vs "John") are
// treated as missing data on the given sub-comparison, since Soundex on a
// single letter ("J000") cannot phonetically match a full name ("J500") and
// scoring such a pair 0 here would silently regress the 0.6 credit
// scoreNameSimilarity already awards via isInitialMatch.
func scorePhoneticSimilarity(personA, personB *Person) (float64, string, bool) {
	givenA, surnameA := ExtractNameFields(personA.Properties[PersonPropertyName])
	givenB, surnameB := ExtractNameFields(personB.Properties[PersonPropertyName])

	if givenA == "" && surnameA == "" {
		givenA, surnameA = splitFullName(PersonDisplayName(personA))
	}
	if givenB == "" && surnameB == "" {
		givenB, surnameB = splitFullName(PersonDisplayName(personB))
	}

	var (
		ran   int
		hits  int
		parts []string
	)

	// Soundex already strips everything but ASCII letters internally, so no
	// surrounding TrimSpace is needed here.
	surnameCodeA := Soundex(surnameA)
	surnameCodeB := Soundex(surnameB)
	if surnameCodeA != "" && surnameCodeB != "" {
		ran++
		if surnameCodeA == surnameCodeB {
			hits++
			parts = append(parts, "surname phonetic")
		}
	}

	// Given names are coded word by word (#1366): Soundex drops the space, so
	// coding "Johann Georg" whole gives J526, the same as "Johann Christoffel",
	// and only the first word and a letter or two of the second ever counted.
	givenWordsA, givenHasA := givenPhoneticWords(givenA)
	givenWordsB, givenHasB := givenPhoneticWords(givenB)
	if givenHasA && givenHasB {
		ran++
		if isOrderedPhoneticSubset(givenWordsA, givenWordsB) {
			hits++
			parts = append(parts, "given phonetic")
		}
	}

	if ran == 0 {
		return 0, noDataDetail, false
	}

	score := float64(hits) / float64(ran)

	detail := strings.Join(parts, ", ")
	if detail == "" {
		detail = "no match"
	}

	return score, detail, true
}

// isPhoneticInitial reports whether a given-name component is a single-letter
// initial like "J" or "J." Soundex on a single letter ("J000") cannot
// meaningfully match a full name's code ("J500"), so we skip such
// sub-comparisons and let scoreNameSimilarity's isInitialMatch handle the
// case via its existing 0.6 credit on the *name* signal.
//
// Empty or period-only inputs are NOT treated as initials here — they fall
// through to the Soundex-empty check at the sub-comparison call site, which
// is the canonical place where the "no data on this component" decision
// lives. Keeping that decision in one place rather than smuggling it into
// this helper makes the function do exactly what its name says.
func isPhoneticInitial(s string) bool {
	return utf8.RuneCountInString(strings.TrimSuffix(s, ".")) == 1
}

// givenNameWords splits a given name into its words, treating a hyphen as a
// word break so "Anna-Maria" and "Anna Maria" compare alike.
func givenNameWords(given string) []string {
	return strings.FieldsFunc(given, func(r rune) bool {
		return r == '-' || unicode.IsSpace(r)
	})
}

// givenPhoneticWord keeps an initial's text as an alignment constraint, but
// only a full word has a Soundex code and can supply phonetic evidence.
type givenPhoneticWord struct {
	text string
	code string
}

// givenPhoneticWords codes each full word and retains initials without coding
// them. The second return reports whether any full word could be coded.
func givenPhoneticWords(given string) ([]givenPhoneticWord, bool) {
	var words []givenPhoneticWord
	var hasData bool
	for _, w := range givenNameWords(given) {
		text := strings.ToLower(w)
		if isPhoneticInitial(w) {
			words = append(words, givenPhoneticWord{text: text})

			continue
		}
		if code := Soundex(w); code != "" {
			words = append(words, givenPhoneticWord{text: text, code: code})
			hasData = true
		}
	}

	return words, hasData
}

// isOrderedPhoneticSubset pairs every word of the shorter name, in order,
// within the longer. Initials must agree with their paired word, so "John B."
// cannot earn a hit on "John William Alexander" just by dropping the B.
// At least one pair must match full-word Soundex codes; compatible initials
// constrain the alignment without earning a phonetic hit on their own.
func isOrderedPhoneticSubset(a, b []givenPhoneticWord) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	// hits[i] is the most full-word hits in a reachable alignment of the
	// first i words of a. Scan backwards so one word of b cannot be reused.
	hits := make([]int, len(a)+1)
	for i := 1; i < len(hits); i++ {
		hits[i] = -1
	}
	for _, wordB := range b {
		for i := len(a); i > 0; i-- {
			wordA := a[i-1]
			if hits[i-1] < 0 || !phoneticGivenWordsMatch(wordA, wordB) {
				continue
			}
			pairHits := hits[i-1]
			if wordA.code != "" && wordB.code != "" {
				pairHits++
			}
			hits[i] = max(hits[i], pairHits)
		}
	}

	return hits[len(a)] > 0
}

func phoneticGivenWordsMatch(a, b givenPhoneticWord) bool {
	if a.code == "" || b.code == "" {
		return strings.TrimSuffix(a.text, ".") == strings.TrimSuffix(b.text, ".") ||
			isInitialMatch(a.text, b.text)
	}

	return a.code == b.code
}

// splitFullName splits a simple "Given Surname" string into parts.
func splitFullName(name string) (given, surname string) {
	parts := strings.Fields(name)
	if len(parts) == 0 {
		return "", ""
	}
	if len(parts) == 1 {
		return parts[0], ""
	}

	return strings.Join(parts[:len(parts)-1], " "), parts[len(parts)-1]
}

// compareSurnames compares two surnames with normalization.
func compareSurnames(a, b string) float64 {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1.0
	}

	return normalizedLevenshtein(a, b)
}

// compareGivenNames compares two given names with nickname/initial handling.
func compareGivenNames(a, b string) float64 {
	a = strings.ToLower(strings.TrimSpace(a))
	b = strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1.0
	}

	wordsA := givenNameWords(a)
	wordsB := givenNameWords(b)
	if len(wordsA) <= 1 && len(wordsB) <= 1 {
		return compareGivenWords(a, b)
	}

	return compareCompoundGivenNames(wordsA, wordsB)
}

// compareGivenWords scores two single-word given names.
func compareGivenWords(a, b string) float64 {
	if a == b {
		return 1.0
	}

	// Check nickname variants
	if areNicknameVariants(a, b) {
		return 0.9
	}

	// Check initial match (e.g., "D" or "D." matches "Daniel")
	if isInitialMatch(a, b) {
		return 0.6
	}

	similarity := normalizedLevenshtein(a, b)
	if similarity < minimumGivenNameSimilarity {
		return 0
	}

	return similarity
}

// compareCompoundGivenNames scores given names of more than one word (#1366).
// Each word of the shorter name is paired, in order, with a word of the
// longer, choosing the pairing whose weakest pair scores best, and that
// weakest pair is the score. In German, Dutch and Scandinavian registers
// every son may be Johann and every daughter Anna, with the second word the
// name the person went by, so "Johann Georg" against "Johann Christoffel"
// must score on Georg/Christoffel rather than ride on the shared Johann.
// A call name alone ("Georg") still pairs with "Johann Georg", scaled by the
// share of the longer name's words that found a partner, so a name that
// leaves words out scores below one that matches them all.
func compareCompoundGivenNames(wordsA, wordsB []string) float64 {
	if len(wordsA) > len(wordsB) {
		wordsA, wordsB = wordsB, wordsA
	}
	m, n := len(wordsA), len(wordsB)

	// best[i][j]: the best weakest-pair score with the first i words of the
	// shorter name paired within the first j words of the longer.
	best := make([][]float64, m+1)
	for i := range best {
		best[i] = make([]float64, n+1)
		for j := range best[i] {
			if i == 0 {
				best[i][j] = 1 // nothing paired yet, so no weak pair
			} else {
				best[i][j] = -1 // not yet reachable
			}
		}
	}
	for i := 1; i <= m; i++ {
		for j := i; j <= n; j++ {
			skip := best[i][j-1]
			pair := min(best[i-1][j-1], compareGivenWords(wordsA[i-1], wordsB[j-1]))
			best[i][j] = max(skip, pair)
		}
	}

	return best[m][n] * float64(m) / float64(n)
}

// scoreEventYearSimilarity compares years from two events. The third return
// is true iff a year could be extracted from both events; a years-too-far-
// apart result returns (0, "different", true) so the dimension still counts
// against the pair (#716 — distinguishing "no data" from "mismatch").
func scoreEventYearSimilarity(eventA, eventB *Event) (float64, string, bool) {
	yearA, yearB := 0, 0
	if eventA != nil {
		yearA = ExtractFirstYear(string(eventA.Date))
	}
	if eventB != nil {
		yearB = ExtractFirstYear(string(eventB.Date))
	}

	if yearA == 0 || yearB == 0 {
		return 0, noDataDetail, false
	}

	diff := yearA - yearB
	if diff < 0 {
		diff = -diff
	}

	switch {
	case diff == 0:
		return 1.0, "exact match", true
	case diff <= 1:
		return yearSimWithin1Year, "within 1 year", true
	case diff <= 2:
		return yearSimWithin2Years, "within 2 years", true
	default:
		return 0, "different", true
	}
}

// scoreEventPlaceSimilarity compares place references from two events. The
// third return is true iff both events carry a non-empty PlaceID; a
// different-place result returns (0, "different", true) so the dimension
// still counts against the pair (#716).
func scoreEventPlaceSimilarity(eventA, eventB *Event, archive *GLXFile) (float64, string, bool) {
	placeA, placeB := "", ""
	if eventA != nil {
		placeA = eventA.PlaceID
	}
	if eventB != nil {
		placeB = eventB.PlaceID
	}

	if placeA == "" || placeB == "" {
		return 0, noDataDetail, false
	}

	if placeA == placeB {
		placeName := placeA
		if archive != nil && archive.Places != nil {
			if p, ok := archive.Places[placeA]; ok && p != nil {
				placeName = p.Name
			}
		}

		return 1.0, placeName, true
	}

	return 0, "different", true
}

// scoreSharedRelationships scores the overlap in related persons. The third
// return is true iff both persons have at least one related peer; an empty-
// overlap result with peers on both sides returns (0, "no overlap", true) so
// the dimension still counts against the pair (a real "compared and found no
// shared family" signal, vs. "we haven't recorded their family yet").
func scoreSharedRelationships(idA, idB string, idx *duplicateIndex) (float64, string, bool) {
	peersA := idx.personRelPeers[idA]
	peersB := idx.personRelPeers[idB]
	if len(peersA) == 0 || len(peersB) == 0 {
		return 0, noDataDetail, false
	}

	var common int
	for peer := range peersA {
		if peersB[peer] {
			common++
		}
	}

	if common == 0 {
		return 0, "no overlap", true
	}

	maxPeers := max(len(peersA), len(peersB))

	score := float64(common) / float64(maxPeers)

	return score, pluralize(common, "shared"), true
}

// scoreSharedEvents scores the overlap in event participation. The third
// return is true iff both persons participate in at least one event; an
// empty-overlap result with events on both sides returns (0, "no overlap",
// true) so the dimension still counts against the pair.
func scoreSharedEvents(idA, idB string, idx *duplicateIndex) (float64, string, bool) {
	eventsA := idx.personEvents[idA]
	eventsB := idx.personEvents[idB]
	if len(eventsA) == 0 || len(eventsB) == 0 {
		return 0, noDataDetail, false
	}

	setB := make(map[string]bool, len(eventsB))
	for _, e := range eventsB {
		setB[e] = true
	}

	var common int
	for _, e := range eventsA {
		if setB[e] && duplicateEventRolesOverlap(idA, idB, e, idx) {
			common++
		}
	}

	if common == 0 {
		return 0, "no overlap", true
	}

	maxEvents := max(len(eventsA), len(eventsB))

	score := float64(common) / float64(maxEvents)

	return score, pluralize(common, "shared"), true
}

func pluralize(count int, label string) string {
	if count == 1 {
		return "1 " + label
	}

	return fmt.Sprintf("%d %s", count, label)
}

// levenshteinDistance computes the edit distance between two strings.
func levenshteinDistance(a, b string) int {
	runesA := []rune(a)
	runesB := []rune(b)
	lenA := len(runesA)
	lenB := len(runesB)

	if lenA == 0 {
		return lenB
	}
	if lenB == 0 {
		return lenA
	}

	// Single-row DP
	prev := make([]int, lenB+1)
	for j := 0; j <= lenB; j++ {
		prev[j] = j
	}

	for i := 1; i <= lenA; i++ {
		curr := make([]int, lenB+1)
		curr[0] = i
		for j := 1; j <= lenB; j++ {
			cost := 1
			if runesA[i-1] == runesB[j-1] {
				cost = 0
			}
			ins := prev[j] + 1
			del := curr[j-1] + 1
			sub := prev[j-1] + cost
			curr[j] = min(ins, min(del, sub))
		}
		prev = curr
	}

	return prev[lenB]
}

// normalizedLevenshtein returns a similarity score between 0.0 and 1.0.
func normalizedLevenshtein(a, b string) float64 {
	if a == b {
		return 1.0
	}
	maxLen := len([]rune(a))
	if lb := len([]rune(b)); lb > maxLen {
		maxLen = lb
	}
	if maxLen == 0 {
		return 1.0
	}

	return 1.0 - float64(levenshteinDistance(a, b))/float64(maxLen)
}

// nicknameTable maps common abbreviations and nicknames to a canonical form.
var nicknameTable = map[string]string{
	// William variants
	"william": "william", "wm": "william", "will": "william", "bill": "william", "billy": "william", "willie": "william",
	// James variants
	"james": "james", "jas": "james", "jim": "james", "jimmy": "james",
	// Charles variants
	"charles": "charles", "chas": "charles", "charlie": "charles", "charley": "charles",
	// Thomas variants
	"thomas": "thomas", "thos": "thomas", "tom": "thomas", "tommy": "thomas",
	// George variants
	"george": "george", "geo": "george",
	// Robert variants
	"robert": "robert", "robt": "robert", "rob": "robert", "bob": "robert", "bobby": "robert",
	// Samuel variants
	"samuel": "samuel", "saml": "samuel", "sam": "samuel",
	// Daniel variants
	"daniel": "daniel", "dan": "daniel", "danl": "daniel",
	// John variants
	"john": "john", "jno": "john", "johnny": "john", "jon": "john",
	// Joseph variants
	"joseph": "joseph", "jos": "joseph", "joe": "joseph",
	// Benjamin variants
	"benjamin": "benjamin", "benj": "benjamin", "ben": "benjamin",
	// Richard variants
	"richard": "richard", "richd": "richard", "dick": "richard",
	// Henry variants (Harry was historically a nickname for Henry in English records)
	"henry": "henry", "harry": "henry",
	// Edward variants
	"edward": "edward", "edw": "edward", "ed": "edward", "edwd": "edward", "ned": "edward", "ted": "edward",
	// Elizabeth variants
	"elizabeth": "elizabeth", "eliz": "elizabeth", "eliza": "elizabeth", "beth": "elizabeth",
	"betsy": "elizabeth", "betty": "elizabeth", "liz": "elizabeth", "lizzie": "elizabeth",
	// Mary variants
	"mary": "mary", "polly": "mary",
	// Margaret variants
	"margaret": "margaret", "margt": "margaret", "maggie": "margaret", "peggy": "margaret", "marge": "margaret",
	// Catherine variants
	"catherine": "catherine", "kate": "catherine", "katie": "catherine", "kitty": "catherine",
	"katharine": "catherine", "kathryn": "catherine",
	// Sarah variants
	"sarah": "sarah", "sally": "sarah",
	// Ann/Anna variants
	"ann": "ann", "anna": "ann", "annie": "ann", "nancy": "ann",
	// Rebecca variants
	"rebecca": "rebecca", "becky": "rebecca",
	// Jonathan variants (Nathan is a distinct name, not a nickname for Jonathan)
	"jonathan": "jonathan",
	// Alexander variants
	"alexander": "alexander", "alex": "alexander",
	// Abraham variants
	"abraham": "abraham", "abram": "abraham", "abe": "abraham",
	// Frederick variants
	"frederick": "frederick", "fred": "frederick", "fredk": "frederick",
	// Theodore variants
	"theodore": "theodore", "theo": "theodore",
}

// areNicknameVariants returns true if both names resolve to the same canonical form.
func areNicknameVariants(a, b string) bool {
	canonA, okA := nicknameTable[a]
	canonB, okB := nicknameTable[b]
	if okA && okB {
		return canonA == canonB
	}

	return false
}

// isInitialMatch returns true if one name is a single-character initial that
// matches the first letter of the other name. Uses rune counting for correct
// Unicode handling (e.g., "É" is one character despite being multi-byte in UTF-8).
func isInitialMatch(a, b string) bool {
	cleanA := strings.TrimSuffix(a, ".")
	cleanB := strings.TrimSuffix(b, ".")

	if utf8.RuneCountInString(cleanA) == 1 && utf8.RuneCountInString(cleanB) > 1 {
		return strings.HasPrefix(cleanB, cleanA)
	}
	if utf8.RuneCountInString(cleanB) == 1 && utf8.RuneCountInString(cleanA) > 1 {
		return strings.HasPrefix(cleanA, cleanB)
	}

	return false
}

// duplicateNameParts returns the given name and surname used by the
// identity gates. Structured fields win; a missing given name is recovered
// from the display name only when its last word is the recorded surname, so
// {surname: Roth} with value "Anna Roth" still has a given name, while a bare
// "Roth" does not.
func duplicateNameParts(person *Person) (string, string) {
	given, surname := ExtractNameFields(person.Properties[PersonPropertyName])
	if given == "" && surname == "" {
		return splitFullName(PersonDisplayName(person))
	}
	if given == "" {
		if displayGiven, displaySurname := splitFullName(PersonDisplayName(person)); displaySurname != "" && strings.EqualFold(displaySurname, surname) {
			given = displayGiven
		}
	}

	return given, surname
}

func duplicateRecordedSex(person *Person) string {
	sex, _ := getStringProperty(person.Properties, PersonPropertySex)
	sex = strings.ToLower(strings.TrimSpace(sex))
	if sex == SexUnknown || sex == SexNotRecorded {
		return ""
	}

	return sex
}

// duplicateLifetimeConflict explains why the two cannot be one person, or
// returns "": one of them was born, baptized or active after the other was dead,
// or was active before the other was born, or held an adult role while the other
// was a small child.
//
// A baptism counts as the start of a life, since in the registers that record
// no births it follows within days. It does not for a person who was themselves
// active before it, whose baptism was an adult's.
func duplicateLifetimeConflict(idA, idB string, archive *GLXFile, idx *duplicateIndex) string {
	roles := archive.ParticipantRoles
	for _, direction := range [][2]string{{idA, idB}, {idB, idA}} {
		known, candidate := direction[0], direction[1]
		knownDeath := idx.eventDate(idx.personDeathEvent[known])
		knownStart, startWord := idx.lifeStart(known, roles)
		if born, word := idx.lifeStart(candidate, roles); born != nil {
			candidateStart := idx.eventDate(born)
			if knownDeath.calendarAgrees(candidateStart) && candidateStart.bounds.Outer.Start >= knownDeath.bounds.Outer.End {
				verb := lifeStartVerb
				if word != signalWordBirth {
					verb = "baptized"
				}

				return fmt.Sprintf("%s %s on %s after %s's death/burial", candidate, verb, born.Date, known)
			}
		}
		start := idx.eventDate(knownStart)
		for _, eventID := range idx.personEvents[candidate] {
			event := idx.events[eventID]
			activity := idx.eventDate(event)
			if duplicateEventNeedsLivingPerson(event, candidate, roles) {
				if knownDeath.calendarAgrees(activity) && activity.bounds.Outer.Start >= knownDeath.bounds.Outer.End {
					return fmt.Sprintf("%s active at %s after %s's death/burial", candidate, event.Date, known)
				}
				if start.calendarAgrees(activity) && activity.bounds.Outer.End <= start.bounds.Outer.Start {
					return fmt.Sprintf("%s active at %s before %s's %s", candidate, event.Date, known, startWord)
				}
			}
			role := idx.adultRole(candidate, eventID)
			if role != "" && start.calendarAgrees(activity) && start.bounds.Outer.Start > math.MinInt &&
				activity.bounds.Outer.End <= start.bounds.Outer.Start+minAdultRoleAge*daysPerYear {
				return fmt.Sprintf("%s was %s on %s, less than %d years after %s's %s", candidate, role, event.Date, minAdultRoleAge, known, startWord)
			}
		}
	}

	return ""
}

const (
	signalWordBirth   = "birth"
	signalWordBaptism = "baptism"
	daysPerYear       = 365
)

// lifeStart returns the event a person's life is dated from, and the word for
// it: their birth, or the baptism that stands in for it unless they were active
// before it.
func (idx *duplicateIndex) lifeStart(personID string, roles map[string]*VocabularyEntry) (event *Event, word string) {
	event = idx.personBirthEvent[personID]
	if event == nil {
		return nil, ""
	}
	if event.Type == EventTypeBirth {
		return event, signalWordBirth
	}
	baptism := idx.eventDate(event)
	for _, eventID := range idx.personEvents[personID] {
		other := idx.events[eventID]
		activity := idx.eventDate(other)
		if (duplicateEventNeedsLivingPerson(other, personID, roles) || idx.adultRole(personID, eventID) != "") &&
			baptism.calendarAgrees(activity) && activity.bounds.Outer.End <= baptism.bounds.Outer.Start {
			return nil, ""
		}
	}

	return event, signalWordBaptism
}

// adultRole returns the adult role the person holds in the event, or "".
func (idx *duplicateIndex) adultRole(personID, eventID string) string {
	for _, role := range slices.Sorted(maps.Keys(idx.personEventRoles[personID][eventID])) {
		if duplicateAdultRoles[role] {
			return role
		}
	}

	return ""
}

func parseDuplicateEventDate(event *Event) duplicateEventDate {
	if event == nil {
		return duplicateEventDate{}
	}
	date, err := glxdate.Parse(string(event.Date))
	if err != nil {
		return duplicateEventDate{}
	}

	return duplicateEventDate{date: date, bounds: date.ValueBounds(2), parsed: true}
}

// eventDate returns the event's date parsed at index time, parsing on demand
// only for an event the index did not see.
func (idx *duplicateIndex) eventDate(event *Event) duplicateEventDate {
	if event == nil {
		return duplicateEventDate{}
	}
	if parsed, ok := idx.eventDates[event]; ok {
		return parsed
	}

	return parseDuplicateEventDate(event)
}

// calendarAgrees reports whether both dates are known and written in the same
// calendar, the precondition for comparing their bounds.
func (d duplicateEventDate) calendarAgrees(other duplicateEventDate) bool {
	return d.parsed && other.parsed && d.bounds.Known && other.bounds.Known &&
		d.date.Calendar() == other.date.Calendar() && d.date.CalendarName() == other.date.CalendarName()
}

// Multiple roles union their evidence. A parent reference alone does not
// establish living activity, but a witness role or explicit presence does.
func duplicateEventNeedsLivingPerson(event *Event, personID string, roles map[string]*VocabularyEntry) bool {
	if event == nil {
		return false
	}
	for _, participant := range event.Participants {
		if participant.Person != personID {
			continue
		}
		participation := ClassifyParticipation(event.Type, participant.Role, roles)
		if !participation.Present || participation.OwnRecord && (isBirthEventType(event.Type) || isDeathEventType(event.Type) || event.Type == EventTypeProbate) {
			continue
		}
		definition := participantRoleEntry(participant.Role, roles)
		if IsParentSideRole(strings.ToLower(strings.TrimSpace(participant.Role))) && (definition == nil || definition.ImpliesPresence == nil) {
			continue
		}

		return true
	}

	return false
}

func duplicateEventRolesOverlap(idA, idB, eventID string, idx *duplicateIndex) bool {
	for role := range idx.personEventRoles[idA][eventID] {
		if idx.personEventRoles[idB][eventID][role] {
			return true
		}
	}

	return false
}

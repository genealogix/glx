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
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	glxlib "github.com/genealogix/glx/go-glx"
)

// Search-result kind values, recorded in the client-side search index.
const (
	searchKindPerson = "person"
	searchKindSource = "source"
	searchKindPlace  = "place"
)

// siteModelOptions controls how the presentation model is built from an archive.
type siteModelOptions struct {
	Title     string // site title shown in the header and <title>
	Generated string // pre-formatted generation date; "" omits the footer stamp
}

// siteModel is the fully-resolved, presentation-ready model for the whole
// static site. It is built once from a loaded archive (no I/O) and then handed
// to the renderer. All cross-references are resolved to display strings and
// links so the templates stay logic-free.
type siteModel struct {
	Title     string
	Generated string
	Stats     siteStats
	Persons   []*personPage
	Sources   []sourceRow
	Places    []placeRow
	// PlaceMap is the map drawn above the place index; nil when fewer than
	// two places carry coordinates.
	PlaceMap *placeMap
	Search   []searchEntry
}

// siteStats holds entity counts for the landing page.
type siteStats struct {
	Persons       int
	Events        int
	Places        int
	Sources       int
	Citations     int
	Relationships int
	Media         int
}

// personLink is a minimal person reference used for navigation between pages.
type personLink struct {
	ID    string
	File  string // unique HTML filename of the target page (collision-safe)
	Name  string
	Dates string // e.g. "1850–1920", "b. c. 1850", or "" when unknown; see formatLifeSpan
	// Hypothetical marks a relative linked only by a relationship the
	// archive records as a hypothesis; the page shows it with "(?)".
	Hypothetical bool
}

// personPage is the presentation model for a single person profile page.
type personPage struct {
	ID         string
	File       string // unique HTML filename for this page (collision-safe)
	Name       string
	SortName   string // surname-first key for alphabetical ordering
	AltNames   []string
	Sex        string
	Gender     string
	LifeSpan   string // "1850–1920", "1756/1774 – 1826/1830", "b. c. 1850", or ""; see formatLifeSpan
	Living     bool
	BirthDate  string
	BirthPlace string
	DeathDate  string
	DeathPlace string
	Timeline   []timelineRow
	// TimelineStrip is the visual timeline drawn above the timeline list; nil
	// when the person's dated events do not span at least two distinct years.
	TimelineStrip *timelineStrip
	Parents       []personLink
	Spouses       []personLink
	Children      []personLink
	Siblings      []personLink
	Notes         []string
	Sources       []personSourceRef
	Media         []*mediaItem
	// Pedigree and Descendancy are the inline SVG charts drawn on the
	// profile; either is nil when the person has no relatives in that
	// direction.
	Pedigree    *personChart
	Descendancy *personChart

	// Step-relatives and half-siblings are listed apart from the plain
	// family groups (#1331).
	StepParents  []personLink
	StepChildren []personLink
	HalfSiblings []personLink
	StepSiblings []personLink
}

// timelineRow is a single chronological entry on a person page. Year is the
// entry's first parseable year (0 when the date carries none), which is what
// the visual timeline strip plots. Calendar preserves the recorded calendar
// prefix (empty for Gregorian), so unrelated year systems do not share a scale.
type timelineRow struct {
	Date     string
	Label    string
	Detail   string
	Year     int
	Calendar string
	// Unparsed means the recovered year has no reliable calendar/scale.
	Unparsed bool
	Undated  bool
}

// personSourceRef is a source/citation supporting a person, resolved to
// display strings for the "Sources" section of a profile.
type personSourceRef struct {
	Title      string
	Detail     string // citation locator or quoted text from the source
	URL        string
	Confidence string
	Status     string
}

// sourceRow is a row in the global source index.
type sourceRow struct {
	ID         string
	Anchor     string // sanitized, collision-free HTML id / URL fragment for this row
	Title      string
	Type       string
	Authors    string
	Date       string
	Repository string
	URL        string
}

// placeRow is a row in the global place index.
type placeRow struct {
	ID         string
	Anchor     string // sanitized, collision-free HTML id / URL fragment for this row
	Name       string
	FullName   string // hierarchical "Boston, Massachusetts, United States"
	Type       string
	HasCoords  bool
	Lat        float64 // only meaningful when HasCoords
	Lon        float64 // only meaningful when HasCoords
	MapURL     string  // OpenStreetMap link when coordinates are present
	EventCount int
}

// searchEntry is one record in the client-side search index, emitted as
// js/search-index.js (a window.GLX_SEARCH_INDEX assignment) so it loads under
// file:// where fetch is blocked.
type searchEntry struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Kind string `json:"kind"` // "person", "source", or "place"
	Sub  string `json:"sub,omitempty"`
}

// mediaItem is a media reference attached to a person. Src/Missing are filled
// in by the media-resolution stage (publish_media.go); the model build only records
// the raw reference and its Kind.
type mediaItem struct {
	MediaID  string
	RawURI   string
	Title    string
	Caption  string
	MimeType string
	// Kind drives both publishing and rendering: mediaKindImage (inline <img>),
	// mediaKindDoc (downloadable file, e.g. PDF), mediaKindLink (external URL),
	// or mediaKindUnshown (a local file type that is NOT safe to publish into
	// the site's origin — e.g. HTML/SVG — and is therefore never written out).
	Kind  string
	IsURL bool // RawURI is an http(s) URL — referenced directly, never copied

	// Resolved by the media stage. Because media only renders on person
	// pages (one directory deep), copied-file sources already carry the
	// "../media/" prefix, so templates use Src verbatim.
	Src     string // "../media/foo.jpg", a data: URI, or an external URL
	Missing bool   // local file could not be found/read
}

// buildSiteModel turns a loaded archive into a fully-resolved presentation
// model. It performs no I/O — media files are only classified here and resolved
// to concrete sources later by the media stage.
func buildSiteModel(archive *glxlib.GLXFile, opts siteModelOptions) *siteModel {
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = "GLX Family Archive"
	}

	model := &siteModel{
		Title:     title,
		Generated: opts.Generated,
		Stats:     buildStats(archive),
	}

	idx := newSiteIndex(archive)

	model.Persons = buildPersonPages(archive, idx)
	model.Sources = buildSourceRows(archive)
	model.Places = buildPlaceRows(archive, idx)
	model.PlaceMap = buildPlaceMap(model.Places)
	model.Search = buildSearchIndex(model)

	return model
}

// buildStats counts entities for the landing page.
func buildStats(archive *glxlib.GLXFile) siteStats {
	return siteStats{
		Persons:       len(archive.Persons),
		Events:        len(archive.Events),
		Places:        len(archive.Places),
		Sources:       len(archive.Sources),
		Citations:     len(archive.Citations),
		Relationships: len(archive.Relationships),
		Media:         len(archive.Media),
	}
}

// siteIndex holds derived lookups computed once and shared across page builds.
type siteIndex struct {
	archive *glxlib.GLXFile
	// family is the parent-child graph with disproven links set aside and
	// step/hypothetical links flagged; the family groups read it.
	family *familyLinks
	// parents and children hold birth-family (non-step, non-disproven)
	// links only; the pedigree and descendancy charts walk them.
	parents  map[string][]string // child ID -> parent IDs
	children map[string][]string // parent ID -> child IDs
	// hypotheticalEdges marks parent → child edges known only as a hypothesis.
	hypotheticalEdges map[[2]string]bool
	spouses           map[string][]string // person ID -> spouse IDs
	// hypotheticalSpouses marks spouse pairs known only as a hypothesis.
	hypotheticalSpouses map[[2]string]bool
	// standings classifies each relationship's support in the archive.
	standings *glxlib.RelationshipStandingIndex
	// evidence reads each event together with the assertions about it.
	evidence *glxlib.EventEvidenceIndex
	// assertionsByPerson maps a person ID to assertions that reference the
	// person as subject or as the asserted participant, or that are about an
	// event that is the person's own record (glxlib.AssertionPersons).
	assertionsByPerson map[string][]*glxlib.Assertion
	// eventsByPlace counts events referencing each place ID.
	eventsByPlace map[string]int
	// files maps a person ID to its unique, collision-safe HTML filename.
	// Built once over all person IDs so page filenames and every cross-link
	// or search URL agree and can never point at a clobbered page.
	files map[string]string
}

// newSiteIndex precomputes relationship, assertion, place, and filename lookups.
func newSiteIndex(archive *glxlib.GLXFile) *siteIndex {
	family := newFamilyLinks(archive)
	idx := &siteIndex{
		archive:             archive,
		family:              family,
		standings:           family.standings,
		evidence:            glxlib.NewEventEvidenceIndex(archive),
		parents:             map[string][]string{},
		children:            map[string][]string{},
		hypotheticalEdges:   map[[2]string]bool{},
		spouses:             map[string][]string{},
		hypotheticalSpouses: map[[2]string]bool{},
		assertionsByPerson:  map[string][]*glxlib.Assertion{},
		eventsByPlace:       map[string]int{},
		files:               assignPersonFiles(sortedKeys(archive.Persons)),
	}

	for _, relID := range sortedKeys(archive.Relationships) {
		rel := archive.Relationships[relID]
		idx.indexRelationship(relID, rel)
	}
	idx.indexParentChild()

	for _, aID := range sortedKeys(archive.Assertions) {
		a := archive.Assertions[aID]
		idx.indexAssertion(a, archive)
	}

	for _, evID := range sortedKeys(archive.Events) {
		ev := archive.Events[evID]
		if ev.PlaceID != "" {
			idx.eventsByPlace[ev.PlaceID]++
		}
	}

	return idx
}

// indexParentChild records the birth-family edges the charts walk: surviving,
// non-step parent-child links, so a disproven candidate father or a
// step-parent is never drawn as an ancestor. An edge is hypothetical only when
// no accepted link backs it.
func (idx *siteIndex) indexParentChild() {
	accepted := map[[2]string]bool{}
	for _, link := range idx.family.surviving {
		if link.Step {
			continue
		}
		edge := [2]string{link.ParentID, link.ChildID}
		idx.parents[link.ChildID] = appendUnique(idx.parents[link.ChildID], link.ParentID)
		if link.Standing == glxlib.RelationshipStandingAccepted {
			accepted[edge] = true
			delete(idx.hypotheticalEdges, edge)
		} else if !accepted[edge] {
			idx.hypotheticalEdges[edge] = true
		}
	}
	// The descendant chart draws children in birth order, as the family
	// groups on each person page list them: both read familyLinks.childLinks.
	for parentID := range idx.family.childrenOf {
		for _, link := range idx.family.childLinks(parentID) {
			if !link.Step {
				idx.children[parentID] = appendUnique(idx.children[parentID], link.ChildID)
			}
		}
	}
}

// indexRelationship records spouse edges for one relationship, leaving out
// unions the archive has disproven and flagging hypothetical ones.
func (idx *siteIndex) indexRelationship(relID string, rel *glxlib.Relationship) {
	if !isMarriageType(rel.Type) {
		return
	}
	var people []string
	for _, p := range rel.Participants {
		if p.Person != "" {
			people = append(people, p.Person)
		}
	}
	for _, a := range people {
		for _, b := range people {
			if a == b {
				continue
			}
			standing := idx.standings.Link(relID, a, b)
			if standing == glxlib.RelationshipStandingDisproven {
				continue
			}
			if standing == glxlib.RelationshipStandingHypothetical {
				idx.hypotheticalSpouses[[2]string{a, b}] = true
			}
			idx.spouses[a] = appendUnique(idx.spouses[a], b)
		}
	}
}

// indexAssertion records which persons an assertion references. An assertion
// about a person's baptism or burial is evidence on that person's page: a
// parish register entry has no other shape (#1211).
func (idx *siteIndex) indexAssertion(a *glxlib.Assertion, archive *glxlib.GLXFile) {
	seen := map[string]bool{}
	add := func(personID string) {
		if personID == "" || seen[personID] {
			return
		}
		seen[personID] = true
		idx.assertionsByPerson[personID] = append(idx.assertionsByPerson[personID], a)
	}

	for _, personID := range glxlib.AssertionPersons(a, archive) {
		add(personID)
	}
	if a.Participant != nil {
		add(a.Participant.Person)
	}
}

// buildPersonPages builds and alphabetically sorts every person profile page.
func buildPersonPages(archive *glxlib.GLXFile, idx *siteIndex) []*personPage {
	pages := make([]*personPage, 0, len(archive.Persons))
	for _, id := range sortedKeys(archive.Persons) {
		person := archive.Persons[id]
		if person == nil {
			continue
		}
		pages = append(pages, buildPersonPage(id, person, archive, idx))
	}

	sort.SliceStable(pages, func(i, j int) bool {
		if pages[i].SortName != pages[j].SortName {
			return pages[i].SortName < pages[j].SortName
		}

		return pages[i].ID < pages[j].ID
	})

	return pages
}

// buildPersonPage resolves a single person into a presentation model.
func buildPersonPage(id string, person *glxlib.Person, archive *glxlib.GLXFile, idx *siteIndex) *personPage {
	names := extractAllNames(person)
	name := extractPersonName(person) // owns the "(unnamed)" fallback
	var alt []string
	if len(names) > 1 {
		alt = names[1:]
	}

	page := &personPage{
		ID:       id,
		File:     idx.files[id],
		Name:     name,
		SortName: personSortName(name),
		AltNames: alt,
		Sex:      personSex(person),
		Gender:   displayableGenderIdentity(person),
		Living:   isLivingProperty(person),
		Notes:    append([]string(nil), person.Notes...),
	}

	birth, death := vitalEvents(id, archive)
	if birth != nil {
		page.BirthDate = displayDateOrBlank(string(birth.Date))
		page.BirthPlace = placeFullNameAt(birth.PlaceID, birth.Date, archive)
	}
	if death != nil {
		page.DeathDate = displayDateOrBlank(string(death.Date))
		page.DeathPlace = placeFullNameAt(death.PlaceID, death.Date, archive)
	}
	page.LifeSpan = lifeSpan(birth, death)

	page.Timeline = buildTimelineRows(idx.evidence, id, archive)
	page.TimelineStrip = buildTimelineStrip(page.Timeline)
	buildFamilyGroups(page, id, archive, idx)
	page.Sources = buildPersonSources(id, archive, idx)
	page.Media = buildPersonMedia(id, archive, idx)
	page.Pedigree = buildPersonChart(id, chartAncestors, archive, idx)
	page.Descendancy = buildPersonChart(id, chartDescendants, archive, idx)

	return page
}

// buildTimelineRows reuses the shared timeline collector and converts entries
// into presentation rows.
func buildTimelineRows(evidence *glxlib.EventEvidenceIndex, personID string, archive *glxlib.GLXFile) []timelineRow {
	entries := timelineEntriesFrom(evidence, personID, archive, true)
	rows := make([]timelineRow, 0, len(entries))
	for i := range entries {
		e := &entries[i]
		// Parsing preserves a recoverable year and calendar even when the
		// archive carries a date whose remaining text cannot be interpreted.
		date, err := glxlib.DateString(e.Date).Parse()
		rows = append(rows, timelineRow{
			Date:     displayDate(e.Date),
			Label:    e.Label,
			Detail:   e.detailText(),
			Year:     date.Year(),
			Calendar: date.CalendarName(),
			Unparsed: err != nil,
			Undated:  e.SortKey == "\xff",
		})
	}

	return rows
}

// buildPersonSources collects the sources/citations supporting a person via
// the assertions that reference them.
func buildPersonSources(personID string, archive *glxlib.GLXFile, idx *siteIndex) []personSourceRef {
	var refs []personSourceRef
	seen := map[string]bool{}

	for _, a := range idx.assertionsByPerson[personID] {
		for _, srcID := range a.Sources {
			ref, key := sourceRefFromSource(srcID, a, archive)
			if ref.Title != "" && !seen[key] {
				seen[key] = true
				refs = append(refs, ref)
			}
		}
		for _, citID := range a.Citations {
			ref, key := sourceRefFromCitation(citID, a, archive)
			if ref.Title != "" && !seen[key] {
				seen[key] = true
				refs = append(refs, ref)
			}
		}
	}

	sort.SliceStable(refs, func(i, j int) bool {
		if refs[i].Title != refs[j].Title {
			return refs[i].Title < refs[j].Title
		}

		return refs[i].Detail < refs[j].Detail
	})

	return refs
}

// sourceRefFromSource builds a person source ref from a direct source reference.
func sourceRefFromSource(srcID string, a *glxlib.Assertion, archive *glxlib.GLXFile) (personSourceRef, string) {
	src, ok := archive.Sources[srcID]
	if !ok || src == nil {
		return personSourceRef{}, ""
	}

	return personSourceRef{
		Title:      src.Title,
		URL:        propertyScalar(src.Properties["url"]),
		Confidence: a.Confidence,
		Status:     a.Status,
	}, srcID + "|"
}

// sourceRefFromCitation builds a person source ref from a citation reference,
// resolving the citation's parent source and surfacing its locator/quote.
func sourceRefFromCitation(citID string, a *glxlib.Assertion, archive *glxlib.GLXFile) (personSourceRef, string) {
	cit, ok := archive.Citations[citID]
	if !ok || cit == nil {
		return personSourceRef{}, ""
	}

	title := citID
	if src, ok := archive.Sources[cit.SourceID]; ok && src != nil && src.Title != "" {
		title = src.Title
	}

	detail := propertyScalar(cit.Properties["locator"])
	if quote := propertyScalar(cit.Properties["text_from_source"]); quote != "" {
		if detail != "" {
			detail += " — "
		}
		detail += "“" + quote + "”"
	}

	url := propertyScalar(cit.Properties["url"])

	return personSourceRef{
		Title:      title,
		Detail:     detail,
		URL:        url,
		Confidence: a.Confidence,
		Status:     a.Status,
	}, citID + "|" + detail
}

// uniqueAnchor numbers collisions among sanitized lowercase ASCII stems. HTML
// fragments use exact identifiers, not portable filesystem names; keeping this
// policy separate preserves existing published fragment links.
func uniqueAnchor(stem string, used map[string]bool) string {
	if !used[stem] {
		used[stem] = true

		return stem
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s-%d", stem, n)
		if !used[candidate] {
			used[candidate] = true

			return candidate
		}
	}
}

// buildSourceRows builds the global source index, ordered by title then ID.
// Each row gets a sanitized, collision-free Anchor (assigned in sorted-ID
// order for determinism) used as both the row's HTML id and the search-index
// URL fragment, so arbitrary entity IDs can never produce broken or ambiguous
// fragment links.
func buildSourceRows(archive *glxlib.GLXFile) []sourceRow {
	rows := make([]sourceRow, 0, len(archive.Sources))
	usedAnchors := make(map[string]bool, len(archive.Sources))
	for _, id := range sortedKeys(archive.Sources) {
		src := archive.Sources[id]
		if src == nil {
			continue
		}
		repo := ""
		if r, ok := archive.Repositories[src.RepositoryID]; ok && r != nil {
			repo = r.Name
		}
		rows = append(rows, sourceRow{
			ID:         id,
			Anchor:     uniqueAnchor(safeAnchorStem(id, searchKindSource), usedAnchors),
			Title:      src.Title,
			Type:       humanizeToken(src.Type),
			Authors:    strings.Join(src.Authors, ", "),
			Date:       displayDateOrBlank(string(src.Date)),
			Repository: repo,
			URL:        propertyScalar(src.Properties["url"]),
		})
	}

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Title != rows[j].Title {
			return rows[i].Title < rows[j].Title
		}

		return rows[i].ID < rows[j].ID
	})

	return rows
}

// buildPlaceRows builds the global place index, ordered by full hierarchical
// name. Anchors are assigned the same way as in buildSourceRows.
func buildPlaceRows(archive *glxlib.GLXFile, idx *siteIndex) []placeRow {
	rows := make([]placeRow, 0, len(archive.Places))
	usedAnchors := make(map[string]bool, len(archive.Places))
	for _, id := range sortedKeys(archive.Places) {
		place := archive.Places[id]
		if place == nil {
			continue
		}
		row := placeRow{
			ID:         id,
			Anchor:     uniqueAnchor(safeAnchorStem(id, searchKindPlace), usedAnchors),
			Name:       place.Name,
			FullName:   placeFullName(id, archive),
			Type:       humanizeToken(place.Type),
			EventCount: idx.eventsByPlace[id],
		}
		if place.Latitude != nil && place.Longitude != nil {
			row.HasCoords = true
			row.Lat = *place.Latitude
			row.Lon = *place.Longitude
			row.MapURL = openStreetMapURL(*place.Latitude, *place.Longitude)
		}
		rows = append(rows, row)
	}

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].FullName != rows[j].FullName {
			return rows[i].FullName < rows[j].FullName
		}

		return rows[i].ID < rows[j].ID
	})

	return rows
}

// buildSearchIndex assembles the client-side search records from the model.
func buildSearchIndex(model *siteModel) []searchEntry {
	entries := make([]searchEntry, 0, len(model.Persons)+len(model.Sources)+len(model.Places))

	for _, p := range model.Persons {
		entries = append(entries, searchEntry{
			Name: p.Name,
			URL:  "persons/" + p.File,
			Kind: searchKindPerson,
			Sub:  p.LifeSpan,
		})
	}
	for i := range model.Sources {
		s := &model.Sources[i]
		entries = append(entries, searchEntry{
			Name: s.Title,
			URL:  "sources/index.html#" + s.Anchor,
			Kind: searchKindSource,
			Sub:  s.Type,
		})
	}
	for i := range model.Places {
		pl := &model.Places[i]
		entries = append(entries, searchEntry{
			Name: pl.FullName,
			URL:  "places/index.html#" + pl.Anchor,
			Kind: searchKindPlace,
			Sub:  pl.Type,
		})
	}

	return entries
}

// ----------------------------------------------------------------------------
// Helpers
// ----------------------------------------------------------------------------

// personLinks resolves a list of person IDs to navigation links, sorted by name.
// files maps each person ID to its collision-safe HTML filename.
func personLinks(ids []string, archive *glxlib.GLXFile, files map[string]string) []personLink {
	return sortLinksByName(orderedPersonLinks(ids, archive, files))
}

// sortLinksByName sorts links by name, then ID, in place and returns them.
func sortLinksByName(links []personLink) []personLink {
	sort.SliceStable(links, func(i, j int) bool {
		if links[i].Name != links[j].Name {
			return links[i].Name < links[j].Name
		}

		return links[i].ID < links[j].ID
	})

	return links
}

// orderedPersonLinks resolves person IDs to navigation links in the order
// given, skipping people missing from the archive. Children and siblings come
// from the family graph already in birth order, which this keeps.
func orderedPersonLinks(ids []string, archive *glxlib.GLXFile, files map[string]string) []personLink {
	if len(ids) == 0 {
		return nil
	}
	links := make([]personLink, 0, len(ids))
	for _, id := range ids {
		person, ok := archive.Persons[id]
		if !ok || person == nil {
			continue
		}
		birth, death := vitalEvents(id, archive)
		links = append(links, personLink{
			ID:    id,
			File:  files[id],
			Name:  extractPersonName(person),
			Dates: lifeSpan(birth, death),
		})
	}

	return links
}

// buildFamilyGroups fills a page's family groups from the shared family graph:
// parents and children apart from step-parents and stepchildren, and siblings
// apart from half- and step-siblings. Disproven links are already gone;
// hypothetical relatives are flagged for the "(?)" marker.
func buildFamilyGroups(page *personPage, id string, archive *glxlib.GLXFile, idx *siteIndex) {
	ownParents, stepParents := splitStep(idx.family.parents(id))
	ownChildren, stepChildren := splitStep(idx.family.children(id))
	page.Parents = sortLinksByName(familyEdgeLinks(ownParents, archive, idx))
	page.StepParents = sortLinksByName(familyEdgeLinks(stepParents, archive, idx))
	page.Children = familyEdgeLinks(ownChildren, archive, idx)
	page.StepChildren = familyEdgeLinks(stepChildren, archive, idx)

	page.Spouses = personLinks(idx.spouses[id], archive, idx.files)
	for i := range page.Spouses {
		page.Spouses[i].Hypothetical = idx.hypotheticalSpouses[[2]string{id, page.Spouses[i].ID}]
	}

	hypo := map[string]bool{}
	var full, half, step []string
	for _, sib := range idx.family.siblings(id) {
		hypo[sib.PersonID] = sib.Hypothetical
		switch sib.Kind {
		case siblingKindHalf:
			half = append(half, sib.PersonID)
		case siblingKindStep:
			step = append(step, sib.PersonID)
		default:
			full = append(full, sib.PersonID)
		}
	}
	page.Siblings = flagHypothetical(orderedPersonLinks(full, archive, idx.files), hypo)
	page.HalfSiblings = flagHypothetical(orderedPersonLinks(half, archive, idx.files), hypo)
	page.StepSiblings = flagHypothetical(orderedPersonLinks(step, archive, idx.files), hypo)
}

// familyEdgeLinks resolves family edges to navigation links in the edges'
// order (birth order for children; callers sort parents by name), carrying each edge's hypothetical flag.
func familyEdgeLinks(edges []familyEdge, archive *glxlib.GLXFile, idx *siteIndex) []personLink {
	hypo := make(map[string]bool, len(edges))
	for _, e := range edges {
		hypo[e.PersonID] = e.Hypothetical
	}

	return flagHypothetical(orderedPersonLinks(edgeIDs(edges), archive, idx.files), hypo)
}

// flagHypothetical sets each link's Hypothetical flag from hypo, keyed by ID.
func flagHypothetical(links []personLink, hypo map[string]bool) []personLink {
	for i := range links {
		links[i].Hypothetical = hypo[links[i].ID]
	}

	return links
}

// vitalEvents returns the person's birth and death events, if present. It uses
// the shared glxlib.FindPersonEvent lookup, which matches only events where the
// person is the subject (principal/subject role) — so a person who merely
// witnessed or informed on someone else's birth/death does NOT inherit that
// event's date or place.
func vitalEvents(personID string, archive *glxlib.GLXFile) (birth, death *glxlib.Event) {
	_, birth = glxlib.FindPersonEvent(archive, personID, glxlib.EventTypeBirth)
	_, death = glxlib.FindPersonEvent(archive, personID, glxlib.EventTypeDeath)

	return birth, death
}

// lifeSpan renders a compact life span from birth/death events, keeping date
// qualifiers and ranges ("c. 1765 – 1830", "1756/1774 – 1826/1830"); see
// formatLifeSpan.
func lifeSpan(birth, death *glxlib.Event) string {
	var b, d string
	if birth != nil {
		b = string(birth.Date)
	}
	if death != nil {
		d = string(death.Date)
	}

	return formatLifeSpan(b, d)
}

// placeFullName builds a hierarchical place name by walking parent places,
// e.g. "Boston, Massachusetts, United States". Falls back to the place ID when
// the place has no name, and guards against cyclic parent references. It
// follows each place's default parent.
func placeFullName(placeID string, archive *glxlib.GLXFile) string {
	return placeFullNameAt(placeID, "", archive)
}

// placeFullNameAt is placeFullName for the hierarchy as it stood at date (an
// event's date), following at each level the parent that applied then
// (#225).
func placeFullNameAt(placeID string, date glxlib.DateString, archive *glxlib.GLXFile) string {
	if placeID == "" {
		return ""
	}
	var parts []string
	for _, id := range archive.PlaceLabelPathAt(placeID, date) {
		name := id
		if place := archive.Places[id]; place != nil && place.Name != "" {
			name = place.Name
		}
		parts = append(parts, name)
	}

	return strings.Join(parts, ", ")
}

// personSortName produces a "Surname, Given" style key for alphabetical
// ordering, falling back to the full name when no surname can be inferred.
func personSortName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "￿" // unnamed sorts last
	}
	fields := strings.Fields(name)
	if len(fields) < 2 {
		return strings.ToLower(name)
	}
	surname := fields[len(fields)-1]
	rest := strings.Join(fields[:len(fields)-1], " ")

	return strings.ToLower(surname + ", " + rest)
}

// isLivingProperty reports whether the person carries a truthy `living` property.
func isLivingProperty(person *glxlib.Person) bool {
	switch v := person.Properties[glxlib.PersonPropertyLiving].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	default:
		return false
	}
}

// humanizeToken converts a vocabulary token like "vital_record" to "Vital record".
// The first letter is upper-cased rune-aware so non-ASCII tokens (e.g. "état")
// are not corrupted by byte slicing.
func humanizeToken(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	spaced := strings.ReplaceAll(token, "_", " ")
	r, size := utf8.DecodeRuneInString(spaced)

	return string(unicode.ToUpper(r)) + spaced[size:]
}

// displayDateOrBlank formats a date for display but returns "" (not "(no date)")
// for empty input, so index rows can omit the column cleanly.
func displayDateOrBlank(date string) string {
	if strings.TrimSpace(date) == "" {
		return ""
	}

	return displayDate(date)
}

// openStreetMapURL builds a marker link to OpenStreetMap for given coordinates.
func openStreetMapURL(lat, lng float64) string {
	latStr := strconv.FormatFloat(lat, 'f', -1, 64)
	lngStr := strconv.FormatFloat(lng, 'f', -1, 64)

	return fmt.Sprintf("https://www.openstreetmap.org/?mlat=%s&mlon=%s#map=12/%s/%s",
		latStr, lngStr, latStr, lngStr)
}

// appendUnique appends id to slice only if not already present.
func appendUnique(slice []string, id string) []string {
	if slices.Contains(slice, id) {
		return slice
	}

	return append(slice, id)
}

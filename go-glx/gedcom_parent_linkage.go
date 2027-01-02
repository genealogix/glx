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
	"slices"
	"strings"
)

// Values of _FREL and _MREL, spelled as Ancestry and Family Tree Maker write
// them. They are compared without regard to case.
const (
	parentLinkageNatural = "Natural"
	parentLinkageAdopted = "Adopted"
	parentLinkageFoster  = "Foster"
	parentLinkageStep    = "Step"
	parentLinkageUnknown = "Unknown"
)

// parentLinkage is how a child belongs to one parent: the relationship type,
// and the notes that keep what the type cannot say.
type parentLinkage struct {
	relType string
	notes   []string
}

// parentLinkageType maps a _FREL or _MREL value to a relationship type. It
// reports false for a value that no type stands for.
func parentLinkageType(value string) (string, bool) {
	value = strings.TrimSpace(value)
	switch {
	case strings.EqualFold(value, parentLinkageNatural), strings.EqualFold(value, EventTypeBirth), strings.EqualFold(value, "biological"):
		return RelationshipTypeBiologicalParentChild, true
	case strings.EqualFold(value, parentLinkageAdopted):
		return RelationshipTypeAdoptiveParentChild, true
	case strings.EqualFold(value, parentLinkageFoster):
		return RelationshipTypeFosterParentChild, true
	case strings.EqualFold(value, parentLinkageStep):
		return RelationshipTypeStepParent, true
	case strings.EqualFold(value, parentLinkageUnknown):
		return RelationshipTypeParentChild, true
	default:
		return "", false
	}
}

// recordParentLinkages keeps the _FREL and _MREL records of a family's
// children until the parent-child relationships are created.
func recordParentLinkages(famXRef, husbandID, wifeID string, childRecords []*GEDCOMRecord, conv *ConversionContext) {
	children := make(map[string]map[string]*GEDCOMRecord)
	for _, child := range childRecords {
		for _, sub := range child.SubRecords {
			var parentID string
			switch sub.Tag {
			case GedcomTagFrel:
				parentID = husbandID
			case GedcomTagMrel:
				parentID = wifeID
			}
			if parentID == "" || strings.TrimSpace(sub.Value) == "" {
				continue
			}
			childID := conv.PersonIDMap[child.Value]
			if children[childID] == nil {
				children[childID] = make(map[string]*GEDCOMRecord)
			}
			if children[childID][parentID] == nil {
				children[childID][parentID] = sub
			}
		}
	}
	if len(children) > 0 {
		conv.ParentLinkages[famXRef] = children
	}
}

// resolveParentLinkages decides the relationship type of each parent in
// parents. A parent's own _FREL or _MREL wins over PEDI, which describes the
// family as a whole. A value no type stands for falls back to PEDI. Whatever
// the chosen types do not say is kept in the notes and reported: such a value,
// or a PEDI that matches none of the parents.
func resolveParentLinkages(link *FamilyLink, parents []string, conv *ConversionContext) []parentLinkage {
	pediType := mapPedigreeToRelationshipType(link.PedigreeType)
	linkages := make([]parentLinkage, len(parents))
	pediUsed := pediType == RelationshipTypeParentChild
	for i, parentID := range parents {
		linkages[i].relType = pediType
		if record := conv.ParentLinkages[link.FamilyRef][link.PersonID][parentID]; record != nil {
			if relType, ok := parentLinkageType(record.Value); ok {
				linkages[i].relType = relType
			} else {
				linkages[i].notes = append(linkages[i].notes, fmt.Sprintf("GEDCOM %s: %s", record.Tag, record.Value))
				conv.addWarning(record.Line, record.Tag, fmt.Sprintf(
					"%s is linked to %s as %q, which has no matching relationship type; imported as %s, with the value kept in the relationship's notes",
					personWarningLabel(link.PersonID, conv), personWarningLabel(parentID, conv), record.Value, pediType,
				))
			}
		}
		pediUsed = pediUsed || linkages[i].relType == pediType
	}
	if pediUsed {
		return linkages
	}

	for i := range linkages {
		linkages[i].notes = append(linkages[i].notes, fmt.Sprintf("GEDCOM %s: %s", GedcomTagPedi, link.PedigreeType))
	}
	conv.addWarning(link.Line, GedcomTagPedi, fmt.Sprintf(
		"PEDI %q of %s in family %s disagrees with the family's _FREL and _MREL; those were used, with PEDI kept in the relationships' notes",
		link.PedigreeType, personWarningLabel(link.PersonID, conv), link.FamilyRef,
	))

	return linkages
}

// exportParentLinkages returns the _FREL and _MREL records of one child in a
// family. They are written only when PEDI cannot say the same: a step-parent,
// or two parents whose links differ.
func exportParentLinkages(childID string, family *ExportFamily, expCtx *ExportContext) []*GEDCOMRecord {
	father, mother := familyLinkages(childID, family, expCtx)
	isStep := father == parentLinkageStep || mother == parentLinkageStep
	if !isStep && (father == "" || mother == "" || father == mother) {
		return nil
	}

	var records []*GEDCOMRecord
	if father != "" {
		records = append(records, &GEDCOMRecord{Tag: GedcomTagFrel, Value: father})
	}
	if mother != "" {
		records = append(records, &GEDCOMRecord{Tag: GedcomTagMrel, Value: mother})
	}

	return records
}

// familyHasStepParent reports whether either spouse of the family is a
// step-parent of the child there.
func familyHasStepParent(childID string, family *ExportFamily, expCtx *ExportContext) bool {
	father, mother := familyLinkages(childID, family, expCtx)

	return father == parentLinkageStep || mother == parentLinkageStep
}

// familyPedigree returns the PEDI of a child in a family. PEDI speaks for both
// parents, so there is none beside a step-parent, whom it would make a parent
// by birth. Otherwise it agrees with at least one parent's link in this family.
func familyPedigree(childID string, family *ExportFamily, expCtx *ExportContext) string {
	father, mother := familyLinkages(childID, family, expCtx)
	if father == parentLinkageStep || mother == parentLinkageStep {
		return ""
	}
	pedi := family.ChildPedigrees[childID]
	fatherPedi, motherPedi := linkagePedigree(father), linkagePedigree(mother)
	switch {
	case pedi != "" && (pedi == fatherPedi || pedi == motherPedi):
		return pedi
	case fatherPedi != "":
		return fatherPedi
	case motherPedi != "":
		return motherPedi
	default:
		return pedi
	}
}

// linkagePedigree returns the PEDI value that says the same as a _FREL or
// _MREL value, or "" when none does.
func linkagePedigree(kind string) string {
	relType, ok := parentLinkageType(kind)
	if !ok {
		return ""
	}

	return relationshipTypeToPedi(relType)
}

// exportLink is one surviving link between a child and a parent: the
// relationship that makes it and its kind, in the values of _FREL and _MREL.
type exportLink struct {
	relID    string
	parentID string
	kind     string
}

// recordExportLinkage notes that a relationship links a child to a parent.
func recordExportLinkage(relID, childID, parentID, relType string, expCtx *ExportContext) {
	kind := parentLinkageUnknown
	switch relType {
	case RelationshipTypeBiologicalParentChild:
		kind = parentLinkageNatural
	case RelationshipTypeAdoptiveParentChild:
		kind = parentLinkageAdopted
	case RelationshipTypeFosterParentChild:
		kind = parentLinkageFoster
	case RelationshipTypeStepParent:
		kind = parentLinkageStep
	}
	if expCtx.parentLinkages == nil {
		expCtx.parentLinkages = make(map[string][]exportLink)
	}
	expCtx.parentLinkages[childID] = append(expCtx.parentLinkages[childID], exportLink{relID, parentID, kind})
}

// linkedParents returns the child's parents, sorted, each with whether every
// link to them is a step-parent one.
func linkedParents(childID string, expCtx *ExportContext) (parentIDs []string, stepOnly map[string]bool) {
	stepOnly = make(map[string]bool)
	for _, link := range expCtx.parentLinkages[childID] {
		isStep := link.kind == parentLinkageStep
		if known, ok := stepOnly[link.parentID]; ok {
			isStep = isStep && known
		}
		stepOnly[link.parentID] = isStep
	}

	return slices.Sorted(maps.Keys(stepOnly)), stepOnly
}

// familyLinkages returns how a child belongs to the husband and to the wife of
// one family, or "" for a spouse who is not the child's parent. A parent can
// have a birth link in one family and an adoptive one in another, so only the
// relationships that place the child in this family count, unless none does.
func familyLinkages(childID string, family *ExportFamily, expCtx *ExportContext) (father, mother string) {
	fatherLinks := linksInFamily(childID, family.HusbandID, family, expCtx)
	motherLinks := linksInFamily(childID, family.WifeID, family, expCtx)

	// One-parent relationships do not say which family they belong to. The kind
	// both spouses have is the one that holds here.
	shared := ""
	for _, link := range fatherLinks.links {
		sameKind := func(l exportLink) bool { return l.kind == link.kind }
		if isSpecificLinkage(link.kind) && slices.ContainsFunc(motherLinks.links, sameKind) {
			shared = link.kind

			break
		}
	}

	return fatherLinks.kind(shared), motherLinks.kind(shared)
}

// spouseLinks holds the links of a child to one spouse of a family. joint is
// the specific kind of a relationship that names both spouses, if any.
type spouseLinks struct {
	links []exportLink
	joint string
}

// linksInFamily returns the links to parentID that place the child in the
// family, or every link to that parent when none does.
func linksInFamily(childID, parentID string, family *ExportFamily, expCtx *ExportContext) spouseLinks {
	var placing, all spouseLinks
	if parentID == "" {
		return all
	}
	for _, link := range expCtx.parentLinkages[childID] {
		if link.parentID != parentID {
			continue
		}
		all.links = append(all.links, link)
		inFamily := parentsLinkedInFamily(link.relID, childID, family, expCtx)
		if !slices.Contains(inFamily, parentID) {
			continue
		}
		placing.links = append(placing.links, link)
		if len(inFamily) > 1 && placing.joint == "" && isSpecificLinkage(link.kind) {
			placing.joint = link.kind
		}
	}
	if len(placing.links) > 0 {
		return placing
	}

	return all
}

// kind picks one kind for the spouse: that of a relationship naming both
// spouses, then the one both spouses share, then any specific kind, then a
// generic link, and a step-parent link last.
func (s spouseLinks) kind(shared string) string {
	if s.joint != "" {
		return s.joint
	}
	if shared != "" {
		return shared
	}
	kind := ""
	for _, link := range s.links {
		switch {
		case isSpecificLinkage(link.kind):
			return link.kind
		case kind == "" || link.kind == parentLinkageUnknown:
			kind = link.kind
		}
	}

	return kind
}

// isSpecificLinkage reports whether a kind says how the child came to the
// parent, and is not a step-parent's.
func isSpecificLinkage(kind string) bool {
	return kind != "" && kind != parentLinkageUnknown && kind != parentLinkageStep
}

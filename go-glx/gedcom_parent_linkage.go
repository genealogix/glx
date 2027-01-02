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
	kinds := expCtx.parentLinkages[childID]
	father, mother := kinds[family.HusbandID], kinds[family.WifeID]
	if !familyHasStepParent(childID, family, expCtx) && (father == "" || mother == "" || father == mother) {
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
// step-parent of the child.
func familyHasStepParent(childID string, family *ExportFamily, expCtx *ExportContext) bool {
	kinds := expCtx.parentLinkages[childID]

	return kinds[family.HusbandID] == parentLinkageStep || kinds[family.WifeID] == parentLinkageStep
}

// recordExportLinkage notes how a child belongs to a parent. Several
// relationships can name the same pair: a specific type wins over a generic
// one, and any other parent link over a step-parent one.
func recordExportLinkage(childID, parentID, relType string, expCtx *ExportContext) {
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
		expCtx.parentLinkages = make(map[string]map[string]string)
	}
	if expCtx.parentLinkages[childID] == nil {
		expCtx.parentLinkages[childID] = make(map[string]string)
	}
	current := expCtx.parentLinkages[childID][parentID]
	if current == "" || kind != parentLinkageStep && (current == parentLinkageStep || current == parentLinkageUnknown) {
		expCtx.parentLinkages[childID][parentID] = kind
	}
}

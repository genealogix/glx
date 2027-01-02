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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// linkageGEDCOM is a couple and one child, with the given lines under the
// child's FAMC and under the family's CHIL.
func linkageGEDCOM(famc, chil string) string {
	return "0 HEAD\n1 GEDC\n2 VERS 5.5.1\n2 FORM LINEAGE-LINKED\n1 CHAR UTF-8\n" +
		"0 @I1@ INDI\n1 NAME Peter /Example/\n1 SEX M\n1 FAMS @F1@\n" +
		"0 @I2@ INDI\n1 NAME Mary /Sample/\n1 SEX F\n1 FAMS @F1@\n" +
		"0 @I3@ INDI\n1 NAME John /Other/\n1 SEX M\n1 FAMC @F1@\n" + famc +
		"0 @F1@ FAM\n1 HUSB @I1@\n1 WIFE @I2@\n1 CHIL @I3@\n" + chil + "0 TRLR\n"
}

// childLinkTypes returns "<parent> <type>" and the notes of every parent link.
func childLinkTypes(archive *GLXFile) (types, notes map[string]string) {
	types, notes = map[string]string{}, map[string]string{}
	for _, rel := range archive.Relationships {
		if !isParentChildType(rel.Type) {
			continue
		}
		parents, _ := extractParentChildIDs(rel)
		for _, id := range parents {
			given := strings.Fields(PersonDisplayName(archive.Persons[id]))[0]
			types[given] += rel.Type
			notes[given] += strings.Join(rel.Notes, "|")
		}
	}

	return types, notes
}

func TestImport_ParentLinkages(t *testing.T) {
	const (
		birth   = RelationshipTypeBiologicalParentChild
		adopted = RelationshipTypeAdoptiveParentChild
		foster  = RelationshipTypeFosterParentChild
		step    = RelationshipTypeStepParent
		generic = RelationshipTypeParentChild
	)
	tests := map[string]struct {
		famc, chil             string
		father, mother         string
		fatherNote, motherNote string
		warnings               int
	}{
		"step father":            {"", "2 _FREL step\n2 _MREL natural\n", step, birth, "", "", 0},
		"case does not matter":   {"", "2 _FREL ADOPTED\n2 _MREL Foster\n", adopted, foster, "", "", 0},
		"one parent only":        {"", "2 _MREL Step\n", generic, step, "", "", 0},
		"unknown":                {"2 PEDI birth\n", "2 _FREL Unknown\n", generic, birth, "", "", 0},
		"PEDI matches one":       {"2 PEDI birth\n", "2 _FREL Step\n2 _MREL Natural\n", step, birth, "", "", 0},
		"PEDI matches neither":   {"2 PEDI adopted\n", "2 _FREL Step\n2 _MREL Natural\n", step, birth, "GEDCOM PEDI: adopted", "GEDCOM PEDI: adopted", 1},
		"no matching type":       {"", "2 _FREL Private\n2 _MREL Natural\n", generic, birth, "GEDCOM _FREL: Private", "", 1},
		"no matching type, PEDI": {"2 PEDI foster\n", "2 _FREL Related\n", foster, foster, "GEDCOM _FREL: Related", "", 1},
		"empty value":            {"", "2 _FREL\n", generic, generic, "", "", 0},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			archive, result, err := ImportGEDCOM(strings.NewReader(linkageGEDCOM(tt.famc, tt.chil)), nil)
			require.NoError(t, err)
			types, notes := childLinkTypes(archive)
			assert.Equal(t, map[string]string{"Peter": tt.father, "Mary": tt.mother}, types)
			assert.Equal(t, map[string]string{"Peter": tt.fatherNote, "Mary": tt.motherNote}, notes)
			assert.Len(t, result.Statistics.Warnings, tt.warnings)
			assert.Empty(t, archive.Validate().Errors)
		})
	}
}

// What import reads from _FREL and _MREL survives an export and a re-import.
func TestRoundtrip_ParentLinkages(t *testing.T) {
	for name, chil := range map[string]string{
		"step father":     "2 _FREL Step\n2 _MREL Natural\n",
		"two step":        "2 _FREL Step\n2 _MREL Step\n",
		"step, unknown":   "2 _FREL Step\n",
		"adopted, birth":  "2 _FREL Adopted\n2 _MREL Natural\n",
		"adopted, no tag": "2 _FREL Adopted\n",
		"both natural":    "2 _FREL Natural\n2 _MREL Natural\n",
	} {
		for _, tc := range gedcomVersions {
			t.Run(name+" "+tc.name, func(t *testing.T) {
				archive, _, err := ImportGEDCOM(strings.NewReader(linkageGEDCOM("", chil)), nil)
				require.NoError(t, err)
				ged, result := exportGEDCOMString(t, archive, tc.version)
				assert.Empty(t, result.Statistics.Warnings)
				again, _, err := ImportGEDCOM(strings.NewReader(ged), nil)
				require.NoError(t, err)

				want, _ := childLinkTypes(archive)
				got, notes := childLinkTypes(again)
				assert.Equal(t, want, got, ged)
				assert.Equal(t, map[string]string{"Peter": "", "Mary": ""}, notes)
				if name == "both natural" {
					assert.NotContains(t, ged, GedcomTagFrel, "PEDI says it")
				}
			})
		}
	}
}

// A step-parent is filed beside the parent they married, and never costs the
// child another parent or gives it one the archive does not name.
func TestExportGEDCOM_StepParentFamilies(t *testing.T) {
	link := func(relType, parentID string) *Relationship {
		return parentChildOf(relType, []string{parentID}, []string{"person-child"})
	}
	withRoles := &Relationship{Type: RelationshipTypeStepParent, Participants: []Participant{
		{Person: "person-step", Role: ParticipantRoleStepParent}, {Person: "person-child", Role: ParticipantRoleStepChild},
	}}
	tests := map[string]struct {
		rels map[string]*Relationship
		want map[string]string
	}{
		"both families": {
			map[string]*Relationship{
				"rel-a": marriageOf("person-father", "person-mother"), "rel-b": marriageOf("person-step", "person-mother"),
				"rel-c": link(RelationshipTypeBiologicalParentChild, "person-father"), "rel-d": link(RelationshipTypeBiologicalParentChild, "person-mother"),
				"rel-e": link(RelationshipTypeStepParent, "person-step"),
			},
			map[string]string{"Father+Mother": "birth", "Step+Mother": "_FREL Step,_MREL Natural"},
		},
		"both parents in one relationship": {
			map[string]*Relationship{
				"rel-a": marriageOf("person-father", "person-mother"), "rel-b": marriageOf("person-step", "person-mother"),
				"rel-c": parentChildOf(RelationshipTypeBiologicalParentChild, []string{"person-father", "person-mother"}, []string{"person-child"}),
				"rel-e": withRoles,
			},
			map[string]string{"Father+Mother": "birth", "Step+Mother": "_FREL Step,_MREL Natural"},
		},
		"father not married to the mother": {
			map[string]*Relationship{
				"rel-b": marriageOf("person-step", "person-mother"),
				"rel-c": link(RelationshipTypeBiologicalParentChild, "person-father"), "rel-d": link(RelationshipTypeBiologicalParentChild, "person-mother"),
				"rel-e": link(RelationshipTypeStepParent, "person-step"),
			},
			map[string]string{"Father+": "birth", "Step+Mother": "_FREL Step,_MREL Natural"},
		},
		"mother's earlier marriage is not the child's": {
			map[string]*Relationship{
				"rel-a": marriageOf("person-other", "person-mother"), "rel-b": marriageOf("person-step", "person-mother"),
				"rel-d": link(RelationshipTypeBiologicalParentChild, "person-mother"), "rel-e": link(RelationshipTypeStepParent, "person-step"),
			},
			map[string]string{"Step+Mother": "_FREL Step,_MREL Natural"},
		},
		"step-parent's wife is not named as a parent": {
			map[string]*Relationship{
				"rel-b": marriageOf("person-step", "person-mother"), "rel-e": link(RelationshipTypeStepParent, "person-step"),
			},
			map[string]string{"Step+": "_FREL Step"},
		},
		"birth and adoptive families": {
			map[string]*Relationship{
				"rel-a": marriageOf("person-father", "person-mother"), "rel-b": marriageOf("person-step", "person-aunt"),
				"rel-c": link(RelationshipTypeAdoptiveParentChild, "person-step"), "rel-d": link(RelationshipTypeAdoptiveParentChild, "person-aunt"),
				"rel-e": link(RelationshipTypeBiologicalParentChild, "person-father"), "rel-f": link(RelationshipTypeBiologicalParentChild, "person-mother"),
			},
			map[string]string{"Father+Mother": "birth", "Step+Aunt": "adopted"},
		},
		"step-parent who later adopted": {
			map[string]*Relationship{
				"rel-b": marriageOf("person-step", "person-mother"), "rel-d": link(RelationshipTypeBiologicalParentChild, "person-mother"),
				"rel-e": link(RelationshipTypeStepParent, "person-step"), "rel-f": link(RelationshipTypeAdoptiveParentChild, "person-step"),
			},
			map[string]string{"Step+Mother": "adopted,_FREL Adopted,_MREL Natural"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			archive := newEventExportArchive(t, map[string][2]string{
				"person-child": {"Child One", "unknown"}, "person-father": {"Father One", "male"},
				"person-mother": {"Mother One", "female"}, "person-other": {"Other One", "male"},
				"person-step": {"Step One", "male"}, "person-aunt": {"Aunt One", "female"},
			})
			archive.Relationships = tt.rels
			expCtx := &ExportContext{GLX: archive, standings: NewRelationshipStandingIndex(archive), PersonXRefMap: map[string]string{"person-child": "@I1@"}}
			reconstructFamilies(expCtx)

			given := func(id string) string {
				if id == "" {
					return ""
				}

				return strings.Fields(PersonDisplayName(archive.Persons[id]))[0]
			}
			got := map[string]string{}
			for _, ref := range expCtx.PersonChildFamilies["person-child"] {
				for _, family := range expCtx.Families {
					if family.FamilyXRef != ref.FamilyXRef {
						continue
					}
					var parts []string
					if ref.Pedigree != "" {
						parts = append(parts, ref.Pedigree)
					}
					for _, sub := range exportParentLinkages("person-child", family, expCtx) {
						parts = append(parts, sub.Tag+" "+sub.Value)
					}
					got[given(family.HusbandID)+"+"+given(family.WifeID)] = strings.Join(parts, ",")
				}
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

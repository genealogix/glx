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
	"bufio"
	"crypto/sha256"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

// GEDCOMVersion represents the GEDCOM version
type GEDCOMVersion int

// GEDCOM version constants
const (
	// GEDCOMUnknown represents an unknown or unsupported GEDCOM version.
	GEDCOMUnknown GEDCOMVersion = iota
	// GEDCOM551 represents GEDCOM 5.5.1 specification.
	GEDCOM551
	// GEDCOM70 represents GEDCOM 7.0 specification.
	GEDCOM70
)

// GEDCOMLine represents a single parsed GEDCOM line
type GEDCOMLine struct {
	Level int
	XRef  string
	Tag   string
	Value string
	Line  int
}

// GEDCOMRecord represents a hierarchical GEDCOM record
type GEDCOMRecord struct {
	XRef       string
	Tag        string
	Value      string
	SubRecords []*GEDCOMRecord
	Line       int
}

// MediaSourceType distinguishes between file-based and blob-based media sources.
type MediaSourceType int

const (
	// MediaSourceFile indicates a file to copy from the GEDCOM source directory.
	MediaSourceFile MediaSourceType = iota
	// MediaSourceBlob indicates inline BLOB data to decode and write.
	MediaSourceBlob
)

// MediaFileSource describes a media file to be included in the archive.
// The lib layer populates these during GEDCOM import; the CLI layer
// performs the actual file I/O (copy or write).
type MediaFileSource struct {
	// MediaID is the GLX media entity ID this file belongs to.
	MediaID string

	// SourceType indicates where the file data comes from.
	SourceType MediaSourceType

	// RelativePath is the path from the GEDCOM file's directory to the source file,
	// normalized to forward slashes ('/'). Only set when SourceType is MediaSourceFile.
	RelativePath string

	// OriginalFilename is the source basename interpreted under the GEDCOM
	// version's FILE rules. It is available if the CLI must rename a canonical
	// media reference after finding a destination file on disk.
	OriginalFilename string

	// RequestedFilename is the unnumbered destination basename, before any
	// collision allocation. The CLI uses it when checking existing archives.
	RequestedFilename string

	// MemberPath is the resolved path of the media file within a GEDZIP bundle,
	// normalized to forward slashes. Only set when importing from a GEDZIP bundle.
	MemberPath string

	// BlobData contains the raw BLOB text from GEDCOM 5.5.1.
	// Only set when SourceType is MediaSourceBlob.
	BlobData string

	// TargetFilename is the destination filename within media/files/.
	TargetFilename string

	// ReuseExisting means TargetFilename already contains identical bytes in
	// the destination archive and does not need to be written again.
	ReuseExisting bool

	// ReuseDigest is the SHA-256 of the source bytes matched by ReuseExisting.
	// The destination is rechecked against it before publication, so the source
	// need not be read again. A zero value makes the CLI hash the source instead.
	ReuseDigest [32]byte

	// KeepExisting means the source could not be read while TargetFilename is
	// already occupied. The reference to that file is kept, unverified, and
	// nothing is written.
	KeepExisting bool

	// originalFilenameRecorded tracks provenance added by this allocation, rather than supplied by the archive.
	originalFilenameRecorded bool
}

// SetMediaURI updates the active media URI and records FILE provenance when
// allocation changed the source's requested basename.
func (source *MediaFileSource) SetMediaURI(media *Media, filename string) {
	media.URI = MediaFilesDir + "/" + filename
	requested := source.RequestedFilename
	if requested == "" {
		requested = source.TargetFilename
	}
	if source.SourceType == MediaSourceFile && filename != requested {
		source.RecordOriginalFilename(media)
	} else if source.originalFilenameRecorded && isCanonicalMediaRef(source.RelativePath) {
		delete(media.Properties, MediaPropertyOriginalFilename)
		source.originalFilenameRecorded = false
	}
}

// ResolveOriginalFilename records which file the FILE reference actually
// named, once a caller has found it: opened is the path that resolved, raw or
// percent-decoded. The importer can only guess between the two (it has no
// filesystem), so original_filename it stamped from the guess is replaced
// with opened's basename (#1153). A value it did not stamp, such as one the
// archive already carried, is left alone.
func (source *MediaFileSource) ResolveOriginalFilename(media *Media, opened string) {
	actual := path.Base(strings.ReplaceAll(opened, `\`, "/"))
	if actual == "" || actual == "." || actual == source.OriginalFilename {
		return
	}
	source.OriginalFilename = actual
	if source.originalFilenameRecorded && media != nil && media.Properties != nil {
		media.Properties[MediaPropertyOriginalFilename] = actual
	}
}

// RecordOriginalFilename preserves the source's interpreted FILE basename
// unless a pre-existing property already supplies provenance.
func (source *MediaFileSource) RecordOriginalFilename(media *Media) {
	if media.Properties == nil {
		media.Properties = make(map[string]any)
	}
	if _, exists := media.Properties[MediaPropertyOriginalFilename]; exists {
		return
	}
	original := source.OriginalFilename
	if original == "" {
		original = path.Base(source.RelativePath)
	}
	media.Properties[MediaPropertyOriginalFilename] = original
	source.originalFilenameRecorded = true
}

// ImportResult contains statistics and information about the import
type ImportResult struct {
	Statistics ImportStatistics
	Version    string
	MediaFiles []MediaFileSource

	// Platform is the name of the GEDCOM platform adapter that ran
	// ("generic" when none matched), and PlatformLabel its display name.
	Platform      string
	PlatformLabel string
	// PlatformRewrites counts, per original tag, the platform-specific
	// structures the adapter rewrote into standard GEDCOM.
	PlatformRewrites GEDCOMAdapterRewrites
}

// ImportOptions configures a GEDCOM import.
type ImportOptions struct {
	// Platform forces a platform adapter by name (see GEDCOMPlatforms).
	// GEDCOMPlatformAuto (empty) detects it from HEAD.SOUR.
	Platform string

	// IDs proposes the IDs of the imported entities. Nil gives 8-character
	// hex IDs derived from the contents of the file, so importing the same
	// file again with the same Platform gives the same IDs. They sort in the
	// order of the file.
	IDs IDGenerator
}

// ImportStatistics tracks import metrics
type ImportStatistics struct {
	LinesProcessed           int
	PersonsCreated           int
	EventsCreated            int
	RelationshipsCreated     int
	PlacesCreated            int
	SourcesCreated           int
	RepositoriesCreated      int
	RepositoriesDeduplicated int
	MediaCreated             int
	CitationsCreated         int
	AssertionsCreated        int
	ParticipationsCreated    int
	Errors                   []ImportError
	Warnings                 []ImportWarning
}

// ImportError represents an error during import
type ImportError struct {
	Line    int
	Tag     string
	Message string
}

// ImportWarning represents a warning during import
type ImportWarning struct {
	Line    int
	Tag     string
	Message string
}

// scanLinesAllEndings is a split function for bufio.Scanner that handles
// all line ending formats: LF (\n), CRLF (\r\n), and CR (\r).
// Based on bufio.ScanLines but extended for CR-only files (old Mac Classic).
func scanLinesAllEndings(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}

	// Look for CR or LF
	for i := range data {
		if data[i] == '\n' {
			// LF - return line without the LF
			return i + 1, data[0:i], nil
		}
		if data[i] == '\r' {
			// CR - check if followed by LF (CRLF)
			if i+1 < len(data) {
				if data[i+1] == '\n' {
					// CRLF
					return i + 2, data[0:i], nil
				}
				// CR only
				return i + 1, data[0:i], nil
			}
			// CR at end of buffer - need more data to check for CRLF
			if !atEOF {
				return 0, nil, nil
			}
			// CR at EOF - return line without CR
			return i + 1, data[0:i], nil
		}
	}

	// No line ending found
	if atEOF {
		return len(data), data, nil
	}
	// Request more data
	return 0, nil, nil
}

// GEDCOMIndex provides reverse lookups from GEDCOM tags to GLX vocabulary keys.
// Built once at import initialization from loaded vocabulary definitions.
type GEDCOMIndex struct {
	// EventTypes maps GEDCOM event tags to GLX event type keys (e.g., "BIRT" → "birth")
	EventTypes map[string]string

	// GenericEventTypes maps the lowercased label and key of each event type
	// with no GEDCOM tag of its own to that type's key (e.g., "voter
	// registration" → "voter_registration"). Export writes such events as EVEN
	// with a TYPE naming the type; import uses this to restore the type (#1320).
	GenericEventTypes map[string]string

	// ParticipantRoles maps the lowercased label and key of each participant
	// role to its key (e.g., "informant" → "informant"), so an ASSO whose
	// ROLE OTHER PHRASE or RELA names a vocabulary role restores it (#1321).
	ParticipantRoles map[string]string

	// RepositoryTypes maps GEDCOM REPO.TYPE values to GLX repository type keys
	// (e.g., "archive" → "archive", "society" → "historical_society"). Keys
	// are lowercased so callers can lower-case the GEDCOM value at lookup time.
	RepositoryTypes map[string]string

	// PersonProperties maps GEDCOM person attribute tags to GLX property keys (e.g., "OCCU" → "occupation")
	PersonProperties map[string]string

	// EventProperties maps GEDCOM event detail tags to GLX property keys (e.g., "AGE" → "age_at_event")
	EventProperties map[string]string

	// RelationshipProperties maps GEDCOM family attribute tags to GLX property keys (e.g., "NCHI" → "number_of_children")
	RelationshipProperties map[string]string

	// CitationProperties maps GEDCOM citation tags to GLX property keys (e.g., "PAGE" → "locator")
	CitationProperties map[string]string

	// SourceProperties maps GEDCOM source tags to GLX property keys (e.g., "ABBR" → "abbreviation")
	SourceProperties map[string]string

	// RepositoryProperties maps GEDCOM repository tags to GLX property keys (e.g., "PHON" → "phones")
	RepositoryProperties map[string]string

	// MediaProperties maps GEDCOM media tags to GLX property keys (e.g., "MEDI" → "medium")
	MediaProperties map[string]string

	// CitationQUAYAmbiguous is set when more than one citation property maps to
	// QUAY; QUAY is then left out of CitationProperties and kept as a note.
	CitationQUAYAmbiguous bool
}

// buildGEDCOMIndex constructs reverse lookup indices from vocabularies in the GLXFile.
func buildGEDCOMIndex(glx *GLXFile) *GEDCOMIndex {
	index := &GEDCOMIndex{
		EventTypes:             make(map[string]string),
		GenericEventTypes:      make(map[string]string),
		ParticipantRoles:       make(map[string]string),
		RepositoryTypes:        make(map[string]string),
		PersonProperties:       make(map[string]string),
		EventProperties:        make(map[string]string),
		RelationshipProperties: make(map[string]string),
		CitationProperties:     make(map[string]string),
		SourceProperties:       make(map[string]string),
		RepositoryProperties:   make(map[string]string),
		MediaProperties:        make(map[string]string),
	}

	// Build event type index from vocabulary
	for key, eventType := range glx.EventTypes {
		if eventType.GEDCOM != "" {
			index.EventTypes[eventType.GEDCOM] = key
		}
	}
	index.GenericEventTypes, index.ParticipantRoles = buildLabelIndexes(glx)

	// BASM is a non-standard alias for BATM (bat_mitzvah) used by some exporters
	if key, ok := index.EventTypes[GedcomTagBatm]; ok {
		index.EventTypes[GedcomTagBasm] = key
	}

	// GEDCOM REPO.TYPE values are matched case-insensitively per GEDCOM 7.0,
	// so the lookup index key is lowercased.
	for key, repoType := range glx.RepositoryTypes {
		if repoType.GEDCOM != "" {
			index.RepositoryTypes[strings.ToLower(repoType.GEDCOM)] = key
		}
	}

	// Build property indices from vocabularies. Keys are visited in sorted
	// order so a tag mapped by several properties always resolves to the same
	// one instead of a random map-iteration winner; export uses the same rule.
	index.PersonProperties, _ = gedcomPropertyIndex(glx.PersonProperties)
	index.EventProperties, _ = gedcomPropertyIndex(glx.EventProperties)
	index.RelationshipProperties, _ = gedcomPropertyIndex(glx.RelationshipProperties)

	var ambiguousCitationTags map[string]bool
	index.CitationProperties, ambiguousCitationTags = gedcomPropertyIndex(glx.CitationProperties)
	// An ambiguous QUAY has a lossless fallback (a citation note), so it is
	// left unmapped rather than assigned to whichever key sorts first.
	if ambiguousCitationTags[GedcomTagQuay] {
		delete(index.CitationProperties, GedcomTagQuay)
		index.CitationQUAYAmbiguous = true
	}

	index.SourceProperties, _ = gedcomPropertyIndex(glx.SourceProperties)
	index.RepositoryProperties, _ = gedcomPropertyIndex(glx.RepositoryProperties)
	index.MediaProperties, _ = gedcomPropertyIndex(glx.MediaProperties)

	return index
}

// gedcomPropertyIndex maps each GEDCOM tag in a property vocabulary to the
// first property key (in sorted order) that declares it, and reports the tags
// that more than one property declares.
func gedcomPropertyIndex(defs map[string]*PropertyDefinition) (map[string]string, map[string]bool) {
	index := make(map[string]string)
	var ambiguous map[string]bool
	for _, key := range sortedKeys(defs) {
		tag := defs[key].GEDCOM
		if tag == "" {
			continue
		}
		if _, taken := index[tag]; taken {
			if ambiguous == nil {
				ambiguous = make(map[string]bool)
			}
			ambiguous[tag] = true

			continue
		}
		index[tag] = key
	}

	return index, ambiguous
}

// ConversionContext holds state during GEDCOM conversion
type ConversionContext struct {
	GLX         *GLXFile
	Version     GEDCOMVersion
	Logger      *ImportLogger
	GEDCOMIndex *GEDCOMIndex

	// ID mapping from GEDCOM XRef to GLX ID
	PersonIDMap     map[string]string
	FamilyIDMap     map[string]string
	SourceIDMap     map[string]string
	RepositoryIDMap map[string]string
	MediaIDMap      map[string]string
	// MediaFileGroups maps an OBJE XRef with several FILEs to the Media IDs
	// it became, one per FILE (#1308); MediaIDMap holds the first. Nil until
	// such an OBJE is seen.
	MediaFileGroups map[string][]string
	PlaceIDMap      map[string]string

	// Content-based deduplication maps (name/content -> GLX ID)
	RepositoryNameMap  map[string]string // repository name -> GLX ID
	syntheticSourceIDs map[string]string // finalized embedded source content -> GLX ID

	// Family structure mapping (FAM XRef -> parent IDs)
	FamilyParentsMap map[string][]string

	// ParentLinkages holds the _FREL and _MREL records under a family's CHIL
	// lines, by family XRef, child ID and parent ID.
	ParentLinkages map[string]map[string]map[string]*GEDCOMRecord

	// ids hands out the IDs of the entities the import creates; idErr is the
	// first failure to do so. See newID.
	ids   *EntityIDAllocator
	idErr error

	// HEAD submitter reference (SUBM xref from HEAD record)
	SubmitterXRef string

	// GEDCOM 7.0 specific
	SharedNotes      map[string]string
	ExtensionSchemas map[string]*ExtensionSchema

	// Deferred processing
	DeferredFamilies    []*GEDCOMRecord
	DeferredFamilyLinks []*FamilyLink

	// Media file tracking (for CLI to copy/write files)
	MediaFileSources []MediaFileSource
	MediaFileNames   *FilenameAllocator // reserved destination names, including case/Unicode equivalents

	// Statistics
	Stats ImportStatistics

	// placeLevels is the level each created place was typed from, by place ID.
	placeLevels map[string]int
}

// ExtensionSchema represents a GEDCOM 7.0 extension schema
type ExtensionSchema struct {
	Tag         string
	URI         string
	Description string
}

// FamilyLink represents a deferred family link
type FamilyLink struct {
	PersonID     string
	FamilyRef    string
	LinkType     string   // ParticipantRoleChild or ParticipantRoleSpouse
	PedigreeType string   // PEDI value: birth, adopted, foster, sealed, unknown (empty = unspecified)
	Status       string   // FAMC STAT value: proven, challenged, disproven (empty = unspecified)
	Notes        []string // FAMC STAT and NOTE text, kept on the parent-child relationships
	Line         int      // line of the FAMC record, for warnings
}

// ImportGEDCOM imports a GEDCOM file and returns a GLX archive.
// If logWriter is non-nil, import progress and diagnostics are written to it.
// The caller is responsible for closing the writer if needed.
func ImportGEDCOM(reader io.Reader, logWriter io.Writer) (*GLXFile, *ImportResult, error) {
	return ImportGEDCOMWithOptions(reader, logWriter, ImportOptions{})
}

// ImportGEDCOMWithOptions imports a GEDCOM file as ImportGEDCOM does, with
// the given options.
func ImportGEDCOMWithOptions(reader io.Reader, logWriter io.Writer, opts ImportOptions) (*GLXFile, *ImportResult, error) {
	// Create logger
	logger := NewImportLogger(logWriter)

	logger.LogInfo("Starting GEDCOM import")

	// Parse GEDCOM
	fileHash := sha256.New()
	records, version, versionString, err := parseGEDCOM(io.TeeReader(reader, fileHash), logger)
	if err != nil {
		logger.LogError(0, "PARSE", "", err)

		return nil, nil, fmt.Errorf("parse error: %w", err)
	}

	logger.LogInfo("Detected GEDCOM version: " + versionString)

	// Rewrite the exporting platform's dialect into standard GEDCOM (#96)
	adapter, rewrites, err := applyGEDCOMAdapter(records, opts.Platform, logger)
	if err != nil {
		return nil, nil, err
	}

	// Create GLX file
	glx := &GLXFile{}
	glx.initMaps()

	// Load standard vocabularies into GLXFile so validation works
	if err := LoadStandardVocabulariesIntoGLX(glx); err != nil {
		logger.LogError(0, "VOCAB", "", err)

		return nil, nil, fmt.Errorf("failed to load standard vocabularies: %w", err)
	}

	// Build GEDCOM reverse lookup index from loaded vocabularies
	gedcomIndex := buildGEDCOMIndex(glx)

	idGenerator := opts.IDs
	if idGenerator == nil {
		idGenerator = newFileIDGenerator([sha256.Size]byte(fileHash.Sum(nil)))
	}

	// Create conversion context
	conv := &ConversionContext{
		GLX:                 glx,
		Version:             version,
		Logger:              logger,
		GEDCOMIndex:         gedcomIndex,
		PersonIDMap:         make(map[string]string),
		FamilyIDMap:         make(map[string]string),
		SourceIDMap:         make(map[string]string),
		RepositoryIDMap:     make(map[string]string),
		MediaIDMap:          make(map[string]string),
		PlaceIDMap:          make(map[string]string),
		RepositoryNameMap:   make(map[string]string),
		FamilyParentsMap:    make(map[string][]string),
		ParentLinkages:      make(map[string]map[string]map[string]*GEDCOMRecord),
		SharedNotes:         make(map[string]string),
		ExtensionSchemas:    make(map[string]*ExtensionSchema),
		DeferredFamilies:    []*GEDCOMRecord{},
		DeferredFamilyLinks: []*FamilyLink{},
		MediaFileNames:      NewFilenameAllocator(),
		Stats:               ImportStatistics{},
		ids:                 NewEntityIDAllocator(idGenerator, nil),
	}

	// Perform conversion
	if err := conv.Convert(records); err != nil {
		logger.LogError(0, "CONVERT", "", err)

		return nil, nil, fmt.Errorf("conversion error: %w", err)
	}

	if conv.idErr != nil {
		logger.LogError(0, "ID", "", conv.idErr)

		return nil, nil, fmt.Errorf("assigning entity IDs: %w", conv.idErr)
	}

	logger.LogInfof("Import completed: %d persons, %d events, %d relationships, %d sources",
		conv.Stats.PersonsCreated, conv.Stats.EventsCreated, conv.Stats.RelationshipsCreated, conv.Stats.SourcesCreated)

	// Build result
	result := &ImportResult{
		Statistics:       conv.Stats,
		Version:          versionString,
		MediaFiles:       conv.MediaFileSources,
		Platform:         adapter.Name(),
		PlatformLabel:    adapter.Label(),
		PlatformRewrites: rewrites,
	}

	return glx, result, nil
}

// parseGEDCOM parses a GEDCOM file into hierarchical records in a single pass,
// scanning lines and building the record tree simultaneously to avoid
// materializing an intermediate []*GEDCOMLine slice.
func parseGEDCOM(reader io.Reader, logger *ImportLogger) ([]*GEDCOMRecord, GEDCOMVersion, string, error) {
	decoded, err := decodingReader(reader)
	if err != nil {
		return nil, GEDCOMUnknown, "", fmt.Errorf("decoding input: %w", err)
	}

	scanner := bufio.NewScanner(decoded)
	scanner.Split(scanLinesAllEndings)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	records := make([]*GEDCOMRecord, 0, 256)
	stack := make([]*GEDCOMRecord, 0, 16)

	lineNum := 0
	var lastRecord *GEDCOMRecord

	for scanner.Scan() {
		lineNum++
		text := scanner.Text()

		if lineNum == 1 && len(text) >= 3 {
			if text[0] == 0xEF && text[1] == 0xBB && text[2] == 0xBF {
				text = text[3:]
			}
		}

		if strings.TrimSpace(text) == "" {
			continue
		}

		level, xref, tag, value, parseErr := parseGEDCOMFields(text)
		if parseErr != nil {
			if lastRecord != nil && len(text) > 0 && !isDigit(text[0]) {
				if lastRecord.Value == "" {
					lastRecord.Value = text
				} else {
					lastRecord.Value += "\n" + text
				}

				continue
			}

			return nil, GEDCOMUnknown, "", fmt.Errorf("line %d: %w", lineNum, parseErr)
		}

		record := &GEDCOMRecord{
			XRef:  xref,
			Tag:   tag,
			Value: value,
			Line:  lineNum,
		}

		if level == 0 {
			records = append(records, record)
			stack = stack[:0]
			stack = append(stack, record)
		} else {
			for len(stack) > level {
				stack = stack[:len(stack)-1]
			}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.SubRecords = append(parent.SubRecords, record)
			}
			stack = append(stack, record)
		}

		lastRecord = record
	}

	if err := scanner.Err(); err != nil {
		return nil, GEDCOMUnknown, "", fmt.Errorf("scanner error: %w", err)
	}

	version, versionString := detectGEDCOMVersion(records)

	return records, version, versionString, nil
}

// parseGEDCOMFields extracts level, xref, tag, and value from a GEDCOM line
// without allocating intermediate slices or a GEDCOMLine struct.
func parseGEDCOMFields(text string) (level int, xref, tag, value string, err error) {
	n := len(text)
	if n == 0 {
		return 0, "", "", "", ErrInvalidGEDCOMLine
	}

	pos := 0
	for pos < n && text[pos] == ' ' {
		pos++
	}

	levelStart := pos
	for pos < n && text[pos] >= '0' && text[pos] <= '9' {
		pos++
	}
	if pos == levelStart {
		return 0, "", "", "", ErrInvalidGEDCOMLine
	}

	level, atoiErr := strconv.Atoi(text[levelStart:pos])
	if atoiErr != nil {
		return 0, "", "", "", fmt.Errorf("%w: %s", ErrInvalidLevel, text[levelStart:pos])
	}

	for pos < n && text[pos] == ' ' {
		pos++
	}
	if pos == n {
		return 0, "", "", "", ErrInvalidGEDCOMLine
	}

	tokenStart := pos
	for pos < n && text[pos] != ' ' {
		pos++
	}
	token := text[tokenStart:pos]

	if len(token) >= 2 && token[0] == '@' && token[len(token)-1] == '@' {
		xref = token
		for pos < n && text[pos] == ' ' {
			pos++
		}
		if pos == n {
			return 0, "", "", "", ErrMissingTagAfterXRef
		}
		tagStart := pos
		for pos < n && text[pos] != ' ' {
			pos++
		}
		tag = text[tagStart:pos]
	} else {
		tag = token
	}

	// Text payload whitespace is data, including at CONC boundaries. Consume
	// just the grammar's single delimiter; trimming it corrupts long notes.
	if tag == GedcomTagNote || tag == GedcomTagCont || tag == GedcomTagConc || tag == GedcomTagText {
		if pos < n {
			value = text[pos+1:]
		}
		// A pointer is not text: "1 NOTE @N1@ " still references @N1@.
		if trimmed := strings.TrimSpace(value); isGEDCOMPointer(trimmed) && !strings.Contains(trimmed, " ") {
			value = trimmed
		}

		return level, xref, tag, value, nil
	}

	for pos < n && text[pos] == ' ' {
		pos++
	}
	if pos < n {
		end := n
		for end > pos && text[end-1] == ' ' {
			end--
		}
		value = text[pos:end]
	}

	return level, xref, tag, value, nil
}

// parseGEDCOMLines parses GEDCOM file line by line
func parseGEDCOMLines(reader io.Reader) ([]*GEDCOMLine, error) {
	// Detect character encoding from CHAR header and wrap the reader in a
	// streaming decoder. For charmap encodings (CP1252, ISO-8859-1) this
	// streams without buffering the whole file. ANSEL requires full buffering
	// due to combining-mark reordering.
	decoded, err := decodingReader(reader)
	if err != nil {
		return nil, fmt.Errorf("decoding input: %w", err)
	}

	// Pre-allocate with reasonable capacity to avoid repeated slice growth.
	lines := make([]*GEDCOMLine, 0, 8192)

	scanner := bufio.NewScanner(decoded)
	// Handle all line ending formats: LF, CRLF, and CR (old Mac Classic)
	scanner.Split(scanLinesAllEndings)

	// Increase buffer size for large GEDCOM files (torture test has long lines)
	// Default is 64KB, increase to 1MB
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	lineNum := 0
	var lastLine *GEDCOMLine

	for scanner.Scan() {
		lineNum++
		text := scanner.Text()

		// Strip UTF-8 BOM from first line if present
		if lineNum == 1 && len(text) >= 3 {
			if text[0] == 0xEF && text[1] == 0xBB && text[2] == 0xBF {
				text = text[3:]
			}
		}

		// Skip empty lines
		if strings.TrimSpace(text) == "" {
			continue
		}

		line, err := parseGEDCOMLine(text, lineNum)
		if err != nil {
			// Handle malformed continuation lines (common in MyHeritage exports with HTML notes)
			// If parse fails and line doesn't start with a digit, treat as CONT for previous line
			if lastLine != nil && len(text) > 0 && !isDigit(text[0]) {
				// Treat as continuation of previous line
				// Append to last line's value as if it were "2 CONT <text>"
				if lastLine.Value == "" {
					lastLine.Value = text
				} else {
					lastLine.Value += "\n" + text
				}

				continue // Skip adding this as a new line
			}

			return nil, fmt.Errorf("line %d: %w", lineNum, err)
		}

		lines = append(lines, line)
		lastLine = line
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scanner error: %w", err)
	}

	return lines, nil
}

// isDigit checks if a byte is a digit character
func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// parseGEDCOMLine parses a single GEDCOM line into a GEDCOMLine struct.
// Delegates to parseGEDCOMFields for the actual field extraction.
func parseGEDCOMLine(text string, lineNum int) (*GEDCOMLine, error) {
	level, xref, tag, value, err := parseGEDCOMFields(text)
	if err != nil {
		return nil, err
	}

	return &GEDCOMLine{
		Line:  lineNum,
		Level: level,
		XRef:  xref,
		Tag:   tag,
		Value: value,
	}, nil
}

// buildRecords builds hierarchical records from flat lines.
// Uses a single pre-allocated backing array to reduce per-record allocations.
func buildRecords(lines []*GEDCOMLine) []*GEDCOMRecord {
	if len(lines) == 0 {
		return nil
	}

	// Pre-allocate all records in a contiguous block to reduce GC pressure
	allRecords := make([]GEDCOMRecord, len(lines))

	records := make([]*GEDCOMRecord, 0, len(lines)/10)
	stack := make([]*GEDCOMRecord, 0, 16) // GEDCOM nesting rarely exceeds 10 levels

	for i, line := range lines {
		record := &allRecords[i]
		record.XRef = line.XRef
		record.Tag = line.Tag
		record.Value = line.Value
		record.Line = line.Line
		// SubRecords left nil — append will allocate on first use

		// Level 0 records are top-level
		if line.Level == 0 {
			records = append(records, record)
			stack = stack[:0]
			stack = append(stack, record)

			continue
		}

		// Find parent in stack
		for len(stack) > line.Level {
			stack = stack[:len(stack)-1]
		}

		if len(stack) > 0 {
			parent := stack[len(stack)-1]
			parent.SubRecords = append(parent.SubRecords, record)
		}

		stack = append(stack, record)
	}

	return records
}

// detectGEDCOMVersion detects GEDCOM version from header
//
//nolint:gocognit // GEDCOM conversion has inherent branching complexity
func detectGEDCOMVersion(records []*GEDCOMRecord) (GEDCOMVersion, string) {
	for _, record := range records {
		if record.Tag == GedcomTagHead {
			for _, sub := range record.SubRecords {
				if sub.Tag == GedcomTagGedc {
					for _, versSub := range sub.SubRecords {
						if versSub.Tag == GedcomTagVers {
							version := strings.TrimSpace(versSub.Value)
							if strings.HasPrefix(version, "7.") {
								return GEDCOM70, version
							}
							if strings.HasPrefix(version, "5.5") {
								return GEDCOM551, version
							}
						}
					}
				}
			}
		}
	}

	return GEDCOM551, GEDCOMVersion551 // Default to 5.5.1
}

// addError adds an error to the conversion context
func (conv *ConversionContext) addError(line int, tag, message string) {
	conv.Stats.Errors = append(conv.Stats.Errors, ImportError{
		Line:    line,
		Tag:     tag,
		Message: message,
	})
}

// addWarning adds a warning to the conversion context
func (conv *ConversionContext) addWarning(line int, tag, message string) {
	conv.Stats.Warnings = append(conv.Stats.Warnings, ImportWarning{
		Line:    line,
		Tag:     tag,
		Message: message,
	})
}

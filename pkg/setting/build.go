package setting

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/names"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	minSharedBooks        = 2
	minDivergentValues    = 2
	settingScopeExternal  = "external"
	settingScopePrefix    = "setting:"
	promotePlanFilePrefix = "setting: "
)

// BuildOptions configures setting creation or updates during Build.
type BuildOptions struct {
	Title       string
	Description string
	Tags        []string
	From        []string // Book or series directories
}

// CandidateSource identifies a single book-level note contributing to a PromoteCandidate.
type CandidateSource struct {
	BookID    string `yaml:"bookId"    json:"bookId"`
	BookTitle string `yaml:"bookTitle" json:"bookTitle"`
	BookRoot  string `yaml:"bookRoot"  json:"bookRoot"`
	NoteID    string `yaml:"noteId"    json:"noteId"`
	FilePath  string `yaml:"filePath"  json:"filePath"`
}

// PromoteCandidate represents a Story Bible entity analyzed for promotion to a shared setting.
type PromoteCandidate struct {
	CanonicalID      string                       `yaml:"canonicalId"                json:"canonicalId"`
	Type             core.NoteType                `yaml:"type"                       json:"type"`
	Title            string                       `yaml:"title"                      json:"title"`
	Aliases          []string                     `yaml:"aliases,omitempty"          json:"aliases,omitempty"`
	PrimaryBook      string                       `yaml:"primaryBook"                json:"primaryBook"`
	Sources          []CandidateSource            `yaml:"sources"                    json:"sources"`
	FieldDivergences map[string]map[string]string `yaml:"fieldDivergences,omitempty" json:"fieldDivergences,omitempty"`
	MergeIDs         []string                     `yaml:"mergeIds,omitempty"         json:"mergeIds,omitempty"`
}

// PromotePlan is the YAML-serializable plan file for selective promotion.
type PromotePlan struct {
	Candidates []PromoteCandidate `yaml:"candidates" json:"candidates"`
}

// BuildReport summarizes non-destructive candidate analysis across a setting's member books.
type BuildReport struct {
	SettingID        string              `json:"settingId"`
	SettingRoot      string              `json:"settingRoot"`
	MemberBooks      []string            `json:"memberBooks"`
	SharedCandidates []PromoteCandidate  `json:"sharedCandidates"`
	WorldCandidates  []PromoteCandidate  `json:"worldCandidates"`
	BookLocal        []PromoteCandidate  `json:"bookLocal"`
	Collisions       []names.Collision   `json:"collisions,omitempty"`
	DenylistHits     []names.DenylistHit `json:"denylistHits,omitempty"`
}

type collectedCandidateNote struct {
	bookOrder int
	bookID    string
	bookTitle string
	bookRoot  string
	note      core.Note
}

type noteTitleGroupKey struct {
	noteType  core.NoteType
	normTitle string
}

type noteIDGroupKey struct {
	noteType core.NoteType
	noteID   string
}

type candidateGroup struct {
	items []collectedCandidateNote
}

// Build opens an existing setting at dir (or initializes a new one when setting.json
// does not exist), links all book or series paths in opts.From, and runs
// non-destructive candidate analysis across member books.
func Build(dir string, opts BuildOptions) (*Setting, *BuildReport, error) {
	s, err := openOrInitSetting(dir, opts)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range opts.From {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if _, err := s.AddPath(p); err != nil {
			return nil, nil, err
		}
	}
	report, err := s.AnalyzeCandidates()
	if err != nil {
		return nil, nil, err
	}
	return s, report, nil
}

func openOrInitSetting(dir string, opts BuildOptions) (*Setting, error) {
	trimmed := strings.TrimSpace(dir)
	if strings.HasPrefix(trimmed, "@") {
		return Open(trimmed)
	}
	absDir, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, fmt.Errorf("setting: abs path: %w", err)
	}
	manifestPath := filepath.Join(absDir, settingManifestFile)
	if _, err := os.Stat(manifestPath); err == nil {
		return Open(absDir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("setting: stat %s: %w", settingManifestFile, err)
	}
	return Init(absDir, opts.Title, opts.Description, opts.Tags)
}

// AnalyzeCandidates inspects all member books of s without modifying disk,
// bucketing non-setting notes into SharedCandidates, WorldCandidates, and
// BookLocal, and reporting cross-book name collisions and denylist hits.
func (s *Setting) AnalyzeCandidates() (*BuildReport, error) {
	books, err := s.OpenMemberBooks()
	if err != nil {
		return nil, err
	}

	report := &BuildReport{
		SettingID:        s.Manifest.ID,
		SettingRoot:      s.Root,
		MemberBooks:      make([]string, 0, len(books)),
		SharedCandidates: []PromoteCandidate{},
		WorldCandidates:  []PromoteCandidate{},
		BookLocal:        []PromoteCandidate{},
	}

	collected, err := s.collectNonSettingNotes(books, report)
	if err != nil {
		return nil, err
	}

	groups := groupCandidateNotes(collected)
	for _, grp := range groups {
		cand, distinctBooks, isExternal := buildPromoteCandidate(grp)
		switch {
		case distinctBooks >= minSharedBooks:
			report.SharedCandidates = append(report.SharedCandidates, cand)
		case isWorldNoteType(cand.Type) && !isExternal:
			report.WorldCandidates = append(report.WorldCandidates, cand)
		default:
			report.BookLocal = append(report.BookLocal, cand)
		}
	}

	sortPromoteCandidates(report.SharedCandidates)
	sortPromoteCandidates(report.WorldCandidates)
	sortPromoteCandidates(report.BookLocal)

	if err := s.populateNameDiagnostics(books, report); err != nil {
		return nil, err
	}
	return report, nil
}

func (s *Setting) collectNonSettingNotes(
	books []*storage.Project,
	report *BuildReport,
) ([]collectedCandidateNote, error) {
	cleanSetting := filepath.Clean(s.Root)
	settingScope := settingScopePrefix + s.Manifest.ID
	var collected []collectedCandidateNote

	for bookIdx, book := range books {
		bookID := bookIdentifier(book)
		report.MemberBooks = append(report.MemberBooks, bookID)

		layers, err := bible.LoadGraphLayers(book)
		if err != nil {
			return nil, fmt.Errorf("setting: load graph layers for %q: %w", book.Manifest.Title, err)
		}

		// Collapse non-setting layers per book in precedence order so book-local
		// overrides supersede series-level duplicates for the same note ID.
		effective := make(map[string]core.Note)
		for _, layer := range layers {
			if filepath.Clean(layer.Root) == cleanSetting || layer.Scope == settingScope {
				continue
			}
			for id, note := range layer.Notes {
				if note.SourceScope == settingScope || filepath.Clean(note.SourceRoot) == cleanSetting {
					continue
				}
				effective[id] = note
			}
		}

		noteIDs := slices.Sorted(maps.Keys(effective))
		for _, id := range noteIDs {
			collected = append(collected, collectedCandidateNote{
				bookOrder: bookIdx,
				bookID:    bookID,
				bookTitle: book.Manifest.Title,
				bookRoot:  filepath.Clean(book.Root),
				note:      effective[id],
			})
		}
	}
	return collected, nil
}

func groupCandidateNotes(items []collectedCandidateNote) []*candidateGroup {
	var groups []*candidateGroup
	byTitle := make(map[noteTitleGroupKey]int)
	byID := make(map[noteIDGroupKey]int)

	for _, item := range items {
		tKey := noteTitleGroupKey{
			noteType:  item.note.Type,
			normTitle: names.NormalizeName(item.note.Title),
		}
		iKey := noteIDGroupKey{
			noteType: item.note.Type,
			noteID:   item.note.ID,
		}

		titleIdx, hasTitle := -1, false
		if tKey.normTitle != "" {
			titleIdx, hasTitle = byTitle[tKey]
		}
		idIdx, hasID := -1, false
		if iKey.noteID != "" {
			idIdx, hasID = byID[iKey]
		}

		targetIdx := resolveOrMergeGroup(&groups, byTitle, byID, titleIdx, hasTitle, idIdx, hasID)
		groups[targetIdx].items = append(groups[targetIdx].items, item)
		if tKey.normTitle != "" {
			byTitle[tKey] = targetIdx
		}
		if iKey.noteID != "" {
			byID[iKey] = targetIdx
		}
	}

	out := make([]*candidateGroup, 0, len(groups))
	for _, g := range groups {
		if g != nil && len(g.items) > 0 {
			out = append(out, g)
		}
	}
	return out
}

func resolveOrMergeGroup(
	groups *[]*candidateGroup,
	byTitle map[noteTitleGroupKey]int,
	byID map[noteIDGroupKey]int,
	titleIdx int,
	hasTitle bool,
	idIdx int,
	hasID bool,
) int {
	switch {
	case hasTitle && hasID && titleIdx != idIdx:
		dstIdx, srcIdx := min(titleIdx, idIdx), max(titleIdx, idIdx)
		(*groups)[dstIdx].items = append((*groups)[dstIdx].items, (*groups)[srcIdx].items...)
		(*groups)[srcIdx] = nil
		for k, v := range byTitle {
			if v == srcIdx {
				byTitle[k] = dstIdx
			}
		}
		for k, v := range byID {
			if v == srcIdx {
				byID[k] = dstIdx
			}
		}
		return dstIdx
	case hasTitle:
		return titleIdx
	case hasID:
		return idIdx
	default:
		idx := len(*groups)
		*groups = append(*groups, &candidateGroup{})
		return idx
	}
}

func buildPromoteCandidate(grp *candidateGroup) (PromoteCandidate, int, bool) {
	items := slices.Clone(grp.items)
	slices.SortFunc(items, func(a, b collectedCandidateNote) int {
		return cmp.Or(
			cmp.Compare(a.bookOrder, b.bookOrder),
			cmp.Compare(a.bookID, b.bookID),
			cmp.Compare(a.note.ID, b.note.ID),
		)
	})

	primary := items[0]
	canonicalID := primary.note.ID
	sources := make([]CandidateSource, 0, len(items))
	bookSeen := make(map[string]bool, len(items))
	mergeSeen := make(map[string]bool)
	var mergeIDs []string
	var rawAliases []string

	for _, item := range items {
		bookSeen[item.bookID] = true
		sources = append(sources, CandidateSource{
			BookID:    item.bookID,
			BookTitle: item.bookTitle,
			BookRoot:  item.bookRoot,
			NoteID:    item.note.ID,
			FilePath:  item.note.FilePath,
		})
		if item.note.ID != "" && item.note.ID != canonicalID && !mergeSeen[item.note.ID] {
			mergeSeen[item.note.ID] = true
			mergeIDs = append(mergeIDs, item.note.ID)
		}
		rawAliases = append(rawAliases, item.note.Aliases...)
	}
	slices.Sort(mergeIDs)

	var divergences map[string]map[string]string
	if len(bookSeen) >= minSharedBooks {
		divergences = computeFieldDivergences(items)
	}

	isExternal := strings.EqualFold(strings.TrimSpace(primary.note.SettingScope), settingScopeExternal)
	cand := PromoteCandidate{
		CanonicalID:      canonicalID,
		Type:             primary.note.Type,
		Title:            primary.note.Title,
		Aliases:          dedupStringsFold(rawAliases),
		PrimaryBook:      primary.bookID,
		Sources:          sources,
		FieldDivergences: divergences,
		MergeIDs:         mergeIDs,
	}
	return cand, len(bookSeen), isExternal
}

func computeFieldDivergences(items []collectedCandidateNote) map[string]map[string]string {
	byField := make(map[string]map[string]string)
	for _, item := range items {
		for k, v := range item.note.Fields {
			trimmedVal := strings.TrimSpace(v)
			if trimmedVal == "" {
				continue
			}
			if byField[k] == nil {
				byField[k] = make(map[string]string)
			}
			byField[k][item.bookID] = trimmedVal
		}
	}

	var divergences map[string]map[string]string
	for fieldKey, byBook := range byField {
		uniqueVals := make(map[string]bool, len(byBook))
		for _, val := range byBook {
			uniqueVals[val] = true
		}
		if len(uniqueVals) < minDivergentValues {
			continue
		}
		if divergences == nil {
			divergences = make(map[string]map[string]string)
		}
		divergences[fieldKey] = byBook
	}
	return divergences
}

func (s *Setting) populateNameDiagnostics(books []*storage.Project, report *BuildReport) error {
	reg, err := names.BuildRegistry(books, names.RegistryOptions{})
	if err != nil {
		return fmt.Errorf("setting: build name registry: %w", err)
	}

	exceptionRoots := collectExceptionRoots(s.Root, books)
	exceptions, err := names.LoadLayeredExceptions(exceptionRoots)
	if err != nil {
		return fmt.Errorf("setting: load name exceptions: %w", err)
	}
	report.Collisions = names.DetectCollisions(reg, names.CollisionOptions{
		Projects:   books,
		Exceptions: exceptions,
	})

	dlSources := collectDenylistSources(s, books)
	dl, err := names.LoadLayeredDenylist(dlSources)
	if err != nil {
		return fmt.Errorf("setting: load denylist: %w", err)
	}
	hits, err := names.EvaluateDenylist(dl, reg.Entries, names.EvalContext{
		SettingIDs: []string{s.Manifest.ID},
	})
	if err != nil {
		return fmt.Errorf("setting: evaluate denylist: %w", err)
	}
	report.DenylistHits = hits
	return nil
}

func collectExceptionRoots(settingRoot string, books []*storage.Project) []string {
	seen := make(map[string]bool)
	var roots []string
	add := func(r string) {
		if strings.TrimSpace(r) == "" {
			return
		}
		clean := filepath.Clean(r)
		if seen[clean] {
			return
		}
		seen[clean] = true
		roots = append(roots, clean)
	}
	add(settingRoot)
	for _, book := range books {
		for _, r := range book.BibleRoots() {
			add(r)
		}
	}
	return roots
}

func collectDenylistSources(s *Setting, books []*storage.Project) []names.DenylistSource {
	seen := make(map[string]bool)
	var sources []names.DenylistSource
	add := func(src names.DenylistSource) {
		if strings.TrimSpace(src.Path) == "" {
			return
		}
		clean := filepath.Clean(src.Path)
		if seen[clean] {
			return
		}
		seen[clean] = true
		src.Path = clean
		sources = append(sources, src)
	}
	if globalPath := storage.GlobalDenylistPath(); globalPath != "" {
		add(names.DenylistSource{Scope: "global", Path: globalPath})
	}
	add(names.DenylistSource{
		Scope: settingScopePrefix + s.Manifest.ID,
		Path:  names.DenylistPath(s.Root),
	})
	for _, book := range books {
		for _, src := range names.SourcesForProject(book) {
			add(src)
		}
	}
	return sources
}

// SavePromotePlan writes candidates as a YAML PromotePlan to path atomically.
func SavePromotePlan(path string, candidates []PromoteCandidate) error {
	if err := os.MkdirAll(filepath.Dir(path), settingDirPerm); err != nil {
		return fmt.Errorf("%screate promote plan directory: %w", promotePlanFilePrefix, err)
	}
	plan := PromotePlan{Candidates: candidates}
	data, err := yaml.Marshal(plan)
	if err != nil {
		return fmt.Errorf("%smarshal promote plan: %w", promotePlanFilePrefix, err)
	}
	if err := storage.WriteFileAtomic(path, data, settingFilePerm); err != nil {
		return fmt.Errorf("%swrite promote plan: %w", promotePlanFilePrefix, err)
	}
	return nil
}

// LoadPromotePlan reads and parses a YAML PromotePlan from path.
func LoadPromotePlan(path string) ([]PromoteCandidate, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%sread promote plan: %w", promotePlanFilePrefix, err)
	}
	var plan PromotePlan
	if err := yaml.Unmarshal(data, &plan); err != nil {
		return nil, fmt.Errorf("%sparse promote plan: %w", promotePlanFilePrefix, err)
	}
	return plan.Candidates, nil
}

func isWorldNoteType(t core.NoteType) bool {
	switch t {
	case core.NoteTypeLocation, core.NoteTypeFaction, core.NoteTypeRule, core.NoteTypeObject:
		return true
	case core.NoteTypeCharacter,
		core.NoteTypePlot,
		core.NoteTypeSecret,
		core.NoteTypeTheme,
		core.NoteTypeIdea,
		core.NoteTypeQuestion:
		return false
	default:
		return false
	}
}

func sortPromoteCandidates(items []PromoteCandidate) {
	slices.SortFunc(items, func(a, b PromoteCandidate) int {
		return cmp.Or(
			cmp.Compare(string(a.Type), string(b.Type)),
			cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)),
			cmp.Compare(a.CanonicalID, b.CanonicalID),
		)
	})
}

func bookIdentifier(proj *storage.Project) string {
	if strings.TrimSpace(proj.Manifest.ID) != "" {
		return proj.Manifest.ID
	}
	return filepath.Base(proj.Root)
}

func dedupStringsFold(values []string) []string {
	seen := make(map[string]bool, len(values))
	var out []string
	for _, raw := range values {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

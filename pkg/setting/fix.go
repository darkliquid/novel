package setting

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/edittools"
	"github.com/darkliquid/novel/pkg/lock"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	// DirectionToBook syncs a canonical setting field value into the book-local note.
	DirectionToBook = "to_book"
	// DirectionToSetting syncs a book-local field value into the canonical setting note.
	DirectionToSetting = "to_setting"

	fixLockResource       = "setting:fix"
	fixSnapshotKind       = "pre-setting-fix"
	commentKindDrift      = "setting_drift"
	defaultSuggestedBy    = "denylist"
	defaultFixCommentAuth = "setting-audit"
)

// RenameFix represents a planned entity or term rename in a single book.
type RenameFix struct {
	BookRoot    string `yaml:"bookRoot"              json:"bookRoot"`
	BookID      string `yaml:"bookId,omitempty"      json:"bookId,omitempty"`
	EntityID    string `yaml:"entityId,omitempty"    json:"entityId,omitempty"`
	From        string `yaml:"from"                  json:"from"`
	To          string `yaml:"to"                    json:"to"`
	Reason      string `yaml:"reason,omitempty"      json:"reason,omitempty"`
	SuggestedBy string `yaml:"suggestedBy,omitempty" json:"suggestedBy,omitempty"`
}

// CanonSyncFix represents a planned field synchronization between a setting note and a book note.
type CanonSyncFix struct {
	BookRoot     string `yaml:"bookRoot"               json:"bookRoot"`
	SettingRoot  string `yaml:"settingRoot,omitempty"  json:"settingRoot,omitempty"`
	EntityID     string `yaml:"entityId"               json:"entityId"`
	Field        string `yaml:"field"                  json:"field"`
	BookValue    string `yaml:"bookValue,omitempty"    json:"bookValue,omitempty"`
	SettingValue string `yaml:"settingValue,omitempty" json:"settingValue,omitempty"`
	Direction    string `yaml:"direction"              json:"direction"` // "to_book" (default) | "to_setting"
}

// FixPlan holds planned renames and canon-field synchronizations.
type FixPlan struct {
	Renames    []RenameFix    `yaml:"renames,omitempty"    json:"renames,omitempty"`
	CanonSyncs []CanonSyncFix `yaml:"canonSyncs,omitempty" json:"canonSyncs,omitempty"`
}

// PlanOptions configures how PlanFixes populates suggested replacements.
type PlanOptions struct {
	UseSuggestions bool
}

// ApplyOptions configures attribution metadata when applying a FixPlan.
type ApplyOptions struct {
	Author string
	IsAI   bool
}

// ApplyResult summarizes the changes and snapshots created by ApplyFixes.
type ApplyResult struct {
	AppliedRenames    int               `json:"appliedRenames"`
	AppliedCanonSyncs int               `json:"appliedCanonSyncs"`
	Snapshots         map[string]string `json:"snapshots,omitempty"`
	TotalReplacements int               `json:"totalReplacements"`
}

type renameDedupKey struct {
	bookRoot string
	from     string
}

type canonSyncDedupKey struct {
	bookRoot string
	entityID string
	field    string
}

// SaveFixPlan serializes plan as YAML and writes it atomically to path.
func SaveFixPlan(path string, plan *FixPlan) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("setting: fix plan path is required")
	}
	if plan == nil {
		return errors.New("setting: fix plan is required")
	}
	raw, err := yaml.Marshal(plan)
	if err != nil {
		return fmt.Errorf("setting: marshal fix plan: %w", err)
	}
	if err := storage.WriteFileAtomic(path, raw, settingFilePerm); err != nil {
		return fmt.Errorf("setting: write fix plan %q: %w", path, err)
	}
	return nil
}

// LoadFixPlan reads and parses a YAML FixPlan from path.
func LoadFixPlan(path string) (*FixPlan, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("setting: fix plan path is required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("setting: read fix plan %q: %w", path, err)
	}
	var plan FixPlan
	if err := yaml.Unmarshal(raw, &plan); err != nil {
		return nil, fmt.Errorf("setting: parse fix plan %q: %w", path, err)
	}
	return &plan, nil
}

// PlanFixes converts deterministic CheckReport findings into a deduplicated FixPlan.
func PlanFixes(report *CheckReport, opts PlanOptions) *FixPlan {
	plan := &FixPlan{}
	if report == nil {
		return plan
	}

	seenRenames := make(map[renameDedupKey]bool)
	seenSyncs := make(map[canonSyncDedupKey]bool)

	for _, f := range report.Findings {
		switch f.Code {
		case CodeDenylistViolation:
			addDenylistRenameFix(plan, seenRenames, report, f, opts.UseSuggestions)
		case CodeNameCollisionExact, CodeNameCollisionToken:
			addCollisionRenameFix(plan, seenRenames, report, f)
		case CodeCanonLockViolation, CodeGeoAttributeDrift:
			addCanonSyncFix(plan, seenSyncs, report, f)
		default:
		}
	}
	return plan
}

// WriteFixComments files anchored setting_drift editorial comments on proj for each finding in report.
func WriteFixComments(proj *storage.Project, report *CheckReport, author string) (int, error) {
	if proj == nil {
		return 0, errors.New("setting: project is required")
	}
	if report == nil || len(report.Findings) == 0 {
		return 0, nil
	}

	resolvedAuthor := strings.TrimSpace(author)
	if resolvedAuthor == "" {
		resolvedAuthor = defaultFixCommentAuth
	}

	bookTarget := strings.TrimSpace(proj.Manifest.ID)
	if bookTarget == "" {
		bookTarget = filepath.Base(proj.Root)
	}

	written := 0
	for _, f := range report.Findings {
		scope := core.ScopeBook
		targetID := bookTarget
		if entityID := strings.TrimSpace(f.EntityID); entityID != "" {
			scope = core.ScopeNote
			targetID = entityID
		}
		_, err := comments.AddComment(proj, core.Comment{
			Scope:    scope,
			TargetID: targetID,
			Kind:     commentKindDrift,
			Severity: f.Severity,
			Author:   resolvedAuthor,
			Body:     f.Message + " [" + f.Code + "]",
		})
		if err != nil {
			return written, fmt.Errorf("setting: add drift comment: %w", err)
		}
		written++
	}
	return written, nil
}

// ApplyFixes validates and executes all renames and canon synchronizations in plan,
// acquiring per-project locks and creating a pre-setting-fix snapshot per touched book.
func ApplyFixes(plan *FixPlan, opts ApplyOptions) (*ApplyResult, error) {
	if plan == nil {
		return nil, errors.New("setting: fix plan is required")
	}
	if err := validateFixPlan(plan); err != nil {
		return nil, err
	}

	renamesByBook := make(map[string][]RenameFix)
	toBookByBook := make(map[string][]CanonSyncFix)
	toSettingByRoot := make(map[string][]CanonSyncFix)
	touchedBooks := make(map[string]bool)

	for _, r := range plan.Renames {
		root := filepath.Clean(strings.TrimSpace(r.BookRoot))
		renamesByBook[root] = append(renamesByBook[root], r)
		touchedBooks[root] = true
	}
	for _, cs := range plan.CanonSyncs {
		dir := normalizeSyncDirection(cs.Direction)
		if dir == DirectionToSetting {
			sRoot := filepath.Clean(strings.TrimSpace(cs.SettingRoot))
			toSettingByRoot[sRoot] = append(toSettingByRoot[sRoot], cs)
			continue
		}
		bRoot := filepath.Clean(strings.TrimSpace(cs.BookRoot))
		toBookByBook[bRoot] = append(toBookByBook[bRoot], cs)
		touchedBooks[bRoot] = true
	}

	result := &ApplyResult{}
	if len(touchedBooks) > 0 {
		result.Snapshots = make(map[string]string, len(touchedBooks))
	}

	for _, bookRoot := range slices.Sorted(maps.Keys(touchedBooks)) {
		if err := applyBookFixes(
			bookRoot,
			renamesByBook[bookRoot],
			toBookByBook[bookRoot],
			opts,
			result,
		); err != nil {
			return nil, err
		}
	}

	for _, settingRoot := range slices.Sorted(maps.Keys(toSettingByRoot)) {
		if err := applySettingCanonSyncs(settingRoot, toSettingByRoot[settingRoot], result); err != nil {
			return nil, err
		}
	}

	return result, nil
}

func addDenylistRenameFix(
	plan *FixPlan,
	seen map[renameDedupKey]bool,
	report *CheckReport,
	f Finding,
	useSuggestions bool,
) {
	rawName := strings.TrimSpace(f.Evidence["rawName"])
	if rawName == "" {
		return
	}
	bookRoot := resolveFindingBookRoot(f, report)
	key := renameDedupKey{bookRoot: cleanOrEmpty(bookRoot), from: rawName}
	if seen[key] {
		return
	}
	seen[key] = true

	to := ""
	suggestedBy := ""
	if useSuggestions {
		if firstSuggest := firstSuggestion(f.Evidence["suggest"]); firstSuggest != "" {
			to = substituteMatchedToken(rawName, strings.TrimSpace(f.Evidence["pattern"]), firstSuggest)
			suggestedBy = strings.TrimSpace(f.Evidence["ruleId"])
			if suggestedBy == "" {
				suggestedBy = defaultSuggestedBy
			}
		}
	}

	plan.Renames = append(plan.Renames, RenameFix{
		BookRoot:    bookRoot,
		BookID:      f.BookID,
		EntityID:    f.EntityID,
		From:        rawName,
		To:          to,
		Reason:      f.Message,
		SuggestedBy: suggestedBy,
	})
}

func addCollisionRenameFix(
	plan *FixPlan,
	seen map[renameDedupKey]bool,
	report *CheckReport,
	f Finding,
) {
	rawName := strings.TrimSpace(f.Evidence["rawName"])
	if rawName == "" {
		rawName = strings.TrimSpace(f.Evidence["key"])
	}
	if rawName == "" {
		return
	}
	bookRoot := resolveFindingBookRoot(f, report)
	key := renameDedupKey{bookRoot: cleanOrEmpty(bookRoot), from: rawName}
	if seen[key] {
		return
	}
	seen[key] = true

	plan.Renames = append(plan.Renames, RenameFix{
		BookRoot: bookRoot,
		BookID:   f.BookID,
		EntityID: f.EntityID,
		From:     rawName,
		To:       "",
		Reason:   f.Message,
	})
}

func addCanonSyncFix(
	plan *FixPlan,
	seen map[canonSyncDedupKey]bool,
	report *CheckReport,
	f Finding,
) {
	entityID := strings.TrimSpace(f.EntityID)
	field := strings.TrimSpace(f.Evidence["field"])
	if entityID == "" || field == "" {
		return
	}
	bookRoot := resolveFindingBookRoot(f, report)
	key := canonSyncDedupKey{
		bookRoot: cleanOrEmpty(bookRoot),
		entityID: entityID,
		field:    strings.ToLower(field),
	}
	if seen[key] {
		return
	}
	seen[key] = true

	bookVal := f.Evidence["bookValue"]
	if bookVal == "" {
		bookVal = f.Evidence["overrideValue"]
	}
	plan.CanonSyncs = append(plan.CanonSyncs, CanonSyncFix{
		BookRoot:     bookRoot,
		SettingRoot:  strings.TrimSpace(f.Evidence["settingRoot"]),
		EntityID:     entityID,
		Field:        field,
		BookValue:    bookVal,
		SettingValue: f.Evidence["settingValue"],
		Direction:    DirectionToBook,
	})
}

func resolveFindingBookRoot(f Finding, report *CheckReport) string {
	if root := strings.TrimSpace(f.Evidence["bookRoot"]); root != "" {
		return root
	}
	if report != nil {
		return strings.TrimSpace(report.Target)
	}
	return ""
}

func cleanOrEmpty(p string) string {
	if strings.TrimSpace(p) == "" {
		return ""
	}
	return filepath.Clean(p)
}

func firstSuggestion(raw string) string {
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func substituteMatchedToken(rawName, pattern, replacement string) string {
	if pattern == "" {
		return matchReplacementCase(rawName, replacement)
	}
	if start, end, ok := findWordFoldSpan(rawName, pattern); ok {
		matched := rawName[start:end]
		return rawName[:start] + matchReplacementCase(matched, replacement) + rawName[end:]
	}
	if start, end, ok := findSubstringFoldSpan(rawName, pattern); ok {
		matched := rawName[start:end]
		return rawName[:start] + matchReplacementCase(matched, replacement) + rawName[end:]
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return matchReplacementCase(rawName, replacement)
	}
	if loc := re.FindStringIndex(rawName); loc != nil && loc[1] > loc[0] {
		matched := rawName[loc[0]:loc[1]]
		return rawName[:loc[0]] + matchReplacementCase(matched, replacement) + rawName[loc[1]:]
	}
	return matchReplacementCase(rawName, replacement)
}

func findSubstringFoldSpan(text, sub string) (int, int, bool) {
	if text == "" || sub == "" {
		return 0, 0, false
	}
	lowerText := strings.ToLower(text)
	lowerSub := strings.ToLower(sub)
	if len(lowerText) != len(text) {
		return 0, 0, false
	}
	idx := strings.Index(lowerText, lowerSub)
	if idx < 0 {
		return 0, 0, false
	}
	return idx, idx + len(lowerSub), true
}

func matchReplacementCase(matched, replacement string) string {
	if matched == "" || replacement == "" {
		return replacement
	}
	hasLetter := false
	allUpper := true
	allLower := true
	for _, r := range matched {
		if !unicode.IsLetter(r) {
			continue
		}
		hasLetter = true
		if !unicode.IsUpper(r) {
			allUpper = false
		}
		if !unicode.IsLower(r) {
			allLower = false
		}
	}
	if !hasLetter {
		return replacement
	}
	if allUpper {
		return strings.ToUpper(replacement)
	}
	if allLower {
		return strings.ToLower(replacement)
	}
	firstRune, _ := utf8.DecodeRuneInString(matched)
	if unicode.IsUpper(firstRune) {
		r, size := utf8.DecodeRuneInString(replacement)
		if unicode.IsLower(r) {
			return string(unicode.ToUpper(r)) + replacement[size:]
		}
	}
	return replacement
}

func validateFixPlan(plan *FixPlan) error {
	for i, r := range plan.Renames {
		if strings.TrimSpace(r.BookRoot) == "" {
			return fmt.Errorf("setting: rename[%d] missing bookRoot", i)
		}
		if strings.TrimSpace(r.From) == "" {
			return fmt.Errorf("setting: rename[%d] missing 'from' value", i)
		}
		if strings.TrimSpace(r.To) == "" {
			return fmt.Errorf("setting: rename[%d] (%q) missing 'to' replacement", i, r.From)
		}
		if r.From == r.To {
			return fmt.Errorf("setting: rename[%d] 'from' and 'to' are identical (%q)", i, r.From)
		}
	}
	for i, cs := range plan.CanonSyncs {
		if strings.TrimSpace(cs.EntityID) == "" {
			return fmt.Errorf("setting: canonSync[%d] missing entityId", i)
		}
		if strings.TrimSpace(cs.Field) == "" {
			return fmt.Errorf("setting: canonSync[%d] missing field", i)
		}
		dir := normalizeSyncDirection(cs.Direction)
		switch dir {
		case DirectionToBook:
			if strings.TrimSpace(cs.BookRoot) == "" {
				return fmt.Errorf("setting: canonSync[%d] (%s.%s) missing bookRoot", i, cs.EntityID, cs.Field)
			}
		case DirectionToSetting:
			if strings.TrimSpace(cs.SettingRoot) == "" {
				return fmt.Errorf("setting: canonSync[%d] (%s.%s) missing settingRoot", i, cs.EntityID, cs.Field)
			}
		default:
			return fmt.Errorf("setting: canonSync[%d] invalid direction %q", i, cs.Direction)
		}
	}
	return nil
}

func normalizeSyncDirection(raw string) string {
	dir := strings.ToLower(strings.TrimSpace(raw))
	if dir == "" {
		return DirectionToBook
	}
	return dir
}

func applyBookFixes(
	bookRoot string,
	renames []RenameFix,
	canonSyncs []CanonSyncFix,
	opts ApplyOptions,
	result *ApplyResult,
) error {
	proj, err := storage.OpenProject(bookRoot)
	if err != nil {
		return fmt.Errorf("setting: open book %q: %w", bookRoot, err)
	}

	lockMgr := lock.NewManager(proj.Root)
	return lockMgr.WithLock(context.Background(), fixLockResource, func() error {
		info, snapErr := snapshot.CreateSnapshot(proj, fixSnapshotKind)
		if snapErr != nil {
			return fmt.Errorf("setting: snapshot book %q: %w", bookRoot, snapErr)
		}
		result.Snapshots[bookIdentifier(proj)] = info.Name

		if len(renames) > 0 {
			pairs := make([]edittools.RenamePair, 0, len(renames))
			for _, r := range renames {
				pairs = append(pairs, edittools.RenamePair{From: r.From, To: r.To})
			}
			rep, renErr := edittools.Rename(proj, edittools.RenameOptions{
				Pairs: pairs,
				Scopes: []edittools.Scope{
					edittools.ScopeChapters,
					edittools.ScopeNotes,
					edittools.ScopeSheets,
					edittools.ScopeManifest,
				},
				WordBoundary: true,
				PreserveCase: true,
				DryRun:       false,
				Author:       opts.Author,
				IsAI:         opts.IsAI,
				NoSnapshot:   true,
			})
			if renErr != nil {
				return fmt.Errorf("setting: apply renames in %q: %w", bookRoot, renErr)
			}
			result.AppliedRenames += len(renames)
			result.TotalReplacements += rep.TotalMatches
		}

		for _, cs := range canonSyncs {
			if err := updateNoteFieldInRoot(proj.Root, cs.EntityID, cs.Field, cs.SettingValue); err != nil {
				return err
			}
			result.AppliedCanonSyncs++
		}
		return nil
	})
}

func applySettingCanonSyncs(settingRoot string, canonSyncs []CanonSyncFix, result *ApplyResult) error {
	lockMgr := lock.NewManager(settingRoot)
	return lockMgr.WithLock(context.Background(), fixLockResource, func() error {
		for _, cs := range canonSyncs {
			if err := updateNoteFieldInRoot(settingRoot, cs.EntityID, cs.Field, cs.BookValue); err != nil {
				return err
			}
			result.AppliedCanonSyncs++
		}
		return nil
	})
}

func updateNoteFieldInRoot(rootDir, entityID, field, value string) error {
	notePath, note, err := findNoteInRoot(rootDir, entityID)
	if err != nil {
		return err
	}

	if strings.EqualFold(strings.TrimSpace(field), canonFieldTitle) {
		note.Title = value
	} else {
		if note.Fields == nil {
			note.Fields = make(map[string]string)
		}
		targetKey := resolveFieldKeyFold(note.Fields, field)
		note.Fields[targetKey] = value
	}

	raw, err := storage.RenderNoteMarkdown(note)
	if err != nil {
		return fmt.Errorf("setting: render note %q: %w", entityID, err)
	}
	if err := storage.WriteFileAtomic(notePath, raw, settingFilePerm); err != nil {
		return fmt.Errorf("setting: write note %q: %w", notePath, err)
	}
	return nil
}

func resolveFieldKeyFold(fields map[string]string, key string) string {
	trimmed := strings.TrimSpace(key)
	if _, exists := fields[trimmed]; exists {
		return trimmed
	}
	for k := range fields {
		if strings.EqualFold(strings.TrimSpace(k), trimmed) {
			return k
		}
	}
	return trimmed
}

func findNoteInRoot(rootDir, entityID string) (string, core.Note, error) {
	notesDir := filepath.Join(rootDir, "notes")
	notesRoot, err := os.OpenRoot(notesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", core.Note{}, fmt.Errorf("setting: note %q not found in %q", entityID, rootDir)
		}
		return "", core.Note{}, fmt.Errorf("setting: open notes dir %q: %w", notesDir, err)
	}
	defer func() { _ = notesRoot.Close() }()

	var matchedPath string
	var matchedNote core.Note
	found := false

	walkErr := fs.WalkDir(notesRoot.FS(), ".", func(rel string, d fs.DirEntry, wErr error) error {
		if wErr != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return wErr
		}
		raw, readErr := notesRoot.ReadFile(rel)
		if readErr != nil {
			return readErr
		}
		idFallback := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
		note, parseErr := storage.ParseNoteMarkdown(idFallback, raw)
		if parseErr == nil && note.ID == entityID {
			fullPath := filepath.Join(notesDir, filepath.FromSlash(rel))
			note.FilePath = fullPath
			matchedPath = fullPath
			matchedNote = note
			found = true
			return fs.SkipAll
		}
		return nil
	})
	if walkErr != nil {
		return "", core.Note{}, fmt.Errorf("setting: scan notes in %q: %w", rootDir, walkErr)
	}
	if !found {
		return "", core.Note{}, fmt.Errorf("setting: note %q not found in %q", entityID, rootDir)
	}
	return matchedPath, matchedNote, nil
}

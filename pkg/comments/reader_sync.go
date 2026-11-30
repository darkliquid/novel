package comments

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cespare/xxhash/v2"
	"github.com/google/uuid"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	highlightHighlightPrefix = "[highlight]"
	highlightSnippetMaxRunes = 48
	minFuzzyTokenOverlap     = 0.5
	externalIDHexLen         = 12
	unixEpochSeconds         = 1
	docFragmentMatchCount    = 2
	kindLineEdit             = "line_edit"
	formatKOReaderLua        = "koreader_lua"
	formatKOReaderJSON       = "koreader_json"
	syncActionCreated        = "created"
	syncActionUpdated        = "updated"
	syncActionSkipped        = "skipped"
	syncActionUnmatched      = "unmatched"
)

var docFragmentRe = regexp.MustCompile(`DocFragment\[(\d+)\]`)

// ExternalAnnotation represents one normalized highlight/note parsed from an e-reader source.
type ExternalAnnotation struct {
	ExternalID string    `json:"externalId"`
	Source     string    `json:"source,omitempty"`
	Title      string    `json:"title,omitempty"`
	Chapter    string    `json:"chapter,omitempty"`
	Pos0       string    `json:"pos0,omitempty"`
	Text       string    `json:"text,omitempty"`
	Note       string    `json:"note,omitempty"`
	Color      string    `json:"color,omitempty"`
	Drawer     string    `json:"drawer,omitempty"`
	Page       int       `json:"page,omitempty"`
	CreatedAt  time.Time `json:"createdAt,omitzero"`
}

// ReaderSyncOptions configures an external annotation import/sync run.
type ReaderSyncOptions struct {
	Author      string
	DefaultKind string
	HighlightAs string
	DryRun      bool
	Config      core.ReviewSyncConfig
}

// SyncedAnnotationItem records the outcome of one processed external annotation.
type SyncedAnnotationItem struct {
	ExternalID   string         `json:"externalId"`
	Action       string         `json:"action"` // created | updated | skipped | unmatched
	CommentID    string         `json:"commentId,omitempty"`
	Tag          core.ReviewTag `json:"tag,omitempty"`
	Kind         string         `json:"kind,omitempty"`
	TargetID     string         `json:"targetId,omitempty"`
	ParagraphIdx int            `json:"paragraphIndex,omitempty"`
	Note         string         `json:"note,omitempty"`
	Quote        string         `json:"quote,omitempty"`
	Reason       string         `json:"reason,omitempty"`
}

// ReaderSyncResult summarizes an external reader annotation import/sync run.
type ReaderSyncResult struct {
	Source    string                 `json:"source"`
	Format    string                 `json:"format"`
	Total     int                    `json:"total"`
	Created   int                    `json:"created"`
	Updated   int                    `json:"updated"`
	Skipped   int                    `json:"skipped"`
	Unmatched int                    `json:"unmatched"`
	DryRun    bool                   `json:"dryRun,omitempty"`
	Items     []SyncedAnnotationItem `json:"items"`
}

// EffectiveReaderSyncConfig overlays user ReviewSyncConfig onto built-in KOReader defaults.
func EffectiveReaderSyncConfig(user core.ReviewSyncConfig) core.ReviewSyncConfig {
	defaults := core.ReviewSyncConfig{
		DefaultKind: defaultCommentKind,
		HighlightAs: defaultCommentKind,
		PrefixMap: map[string]core.ReaderRule{
			"slow:":       {Tag: core.ReviewTagSlow},
			"confusing:":  {Tag: core.ReviewTagConfusing},
			"conf:":       {Tag: core.ReviewTagConfusing},
			"clunky:":     {Tag: core.ReviewTagClunky},
			"todo:":       {Kind: "todo"},
			"fix:":        {Kind: kindLineEdit},
			"line:":       {Kind: kindLineEdit},
			"edit:":       {Kind: kindLineEdit},
			"question:":   {Kind: "question"},
			"q:":          {Kind: "question"},
			"continuity:": {Kind: "continuity"},
			"cont:":       {Kind: "continuity"},
			"pacing:":     {Kind: "pacing"},
			"pace:":       {Kind: "pacing"},
			"note:":       {Kind: defaultCommentKind},
			"comment:":    {Kind: defaultCommentKind},
		},
		ColorMap: map[string]core.ReaderRule{
			"yellow": {Kind: defaultCommentKind},
			"orange": {Tag: core.ReviewTagSlow},
			"blue":   {Tag: core.ReviewTagConfusing},
			"red":    {Tag: core.ReviewTagClunky},
			"green":  {Kind: "todo"},
			"purple": {Kind: "continuity"},
			"cyan":   {Kind: "question"},
			"olive":  {Kind: "pacing"},
			"gray":   {Kind: defaultCommentKind},
		},
		DrawerMap: map[string]core.ReaderRule{
			"strikethrough": {Kind: kindLineEdit},
			"strikeout":     {Kind: kindLineEdit},
		},
	}
	return storage.MergeReviewSyncConfig(user, defaults)
}

// LoadKOReaderAnnotations reads annotations from a KOReader metadata.*.lua file,
// .sdr directory, .epub with sibling .sdr folder, or KOReader JSON export.
func LoadKOReaderAnnotations(sourcePath, bookTitle string) ([]ExternalAnnotation, string, string, error) {
	resolved, format, err := resolveKOReaderSource(sourcePath, bookTitle)
	if err != nil {
		return nil, "", "", err
	}
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return nil, resolved, format, fmt.Errorf("comments: read reader source %q: %w", resolved, err)
	}
	var anns []ExternalAnnotation
	switch format {
	case formatKOReaderLua:
		anns, err = parseKOReaderLuaAnnotations(raw)
	case formatKOReaderJSON:
		anns, err = parseKOReaderJSONAnnotations(raw, bookTitle)
	default:
		return nil, resolved, format, fmt.Errorf("comments: unsupported annotation source format %q", format)
	}
	if err != nil {
		return nil, resolved, format, err
	}
	return anns, resolved, format, nil
}

// SyncReaderAnnotations imports external reader annotations into proj/comments/comments.jsonl
// using color/drawer/prefix rules, chapter/quote/SimHash anchoring, and idempotent ExternalID tracking.
func SyncReaderAnnotations(
	proj *storage.Project,
	sourcePath string,
	opts ReaderSyncOptions,
) (ReaderSyncResult, error) {
	if proj == nil {
		return ReaderSyncResult{}, errors.New("comments: nil project")
	}
	anns, resolvedPath, format, err := LoadKOReaderAnnotations(sourcePath, proj.Manifest.Title)
	if err != nil {
		return ReaderSyncResult{}, err
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return ReaderSyncResult{}, err
	}
	existing, err := LoadComments(proj)
	if err != nil {
		return ReaderSyncResult{}, err
	}

	cfg := resolveEffectiveSyncOpts(proj, opts)
	author := resolveSyncAuthor(proj, cfg, opts.Author)

	res := ReaderSyncResult{
		Source: resolvedPath,
		Format: format,
		Total:  len(anns),
		DryRun: opts.DryRun,
		Items:  make([]SyncedAnnotationItem, 0, len(anns)),
	}
	dirty := false
	for _, ann := range anns {
		changed, item := syncOneExternalAnnotation(&existing, chapters, ann, cfg, author)
		if changed {
			dirty = true
		}
		switch item.Action {
		case syncActionCreated:
			res.Created++
		case syncActionUpdated:
			res.Updated++
		case syncActionSkipped:
			res.Skipped++
		case syncActionUnmatched:
			res.Unmatched++
		}
		res.Items = append(res.Items, item)
	}
	if dirty && !opts.DryRun {
		if err := SaveComments(proj, existing); err != nil {
			return ReaderSyncResult{}, err
		}
	}
	return res, nil
}

func resolveEffectiveSyncOpts(proj *storage.Project, opts ReaderSyncOptions) core.ReviewSyncConfig {
	base := proj.EffectiveReviewSyncConfig()
	merged := storage.MergeReviewSyncConfig(opts.Config, base)
	eff := EffectiveReaderSyncConfig(merged)
	if v := strings.TrimSpace(opts.DefaultKind); v != "" {
		eff.DefaultKind = strings.ToLower(v)
	}
	if v := strings.TrimSpace(opts.HighlightAs); v != "" {
		eff.HighlightAs = strings.ToLower(v)
	}
	return eff
}

func resolveSyncAuthor(proj *storage.Project, cfg core.ReviewSyncConfig, override string) string {
	for _, candidate := range []string{
		override,
		cfg.Author,
		proj.Config.EffectiveAuthor(),
		proj.Manifest.Author,
	} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return "human"
}

func resolveKOReaderSource(sourcePath, bookTitle string) (string, string, error) {
	cleaned := strings.TrimSpace(sourcePath)
	if cleaned == "" {
		return "", "", errors.New("comments: reader annotation source path is required")
	}
	info, err := os.Stat(cleaned)
	if err != nil {
		return "", "", fmt.Errorf("comments: stat %q: %w", cleaned, err)
	}
	if !info.IsDir() {
		ext := strings.ToLower(filepath.Ext(cleaned))
		switch ext {
		case ".lua":
			return cleaned, formatKOReaderLua, nil
		case ".json":
			return cleaned, formatKOReaderJSON, nil
		case ".epub":
			return findSiblingSDROrErr(cleaned)
		default:
			return "", "", fmt.Errorf(
				"comments: unsupported file extension %q (want .lua, .json, .epub, or .sdr dir)",
				ext,
			)
		}
	}
	return resolveKOReaderDir(cleaned, bookTitle)
}

func findSiblingSDROrErr(epubPath string) (string, string, error) {
	stem := strings.TrimSuffix(epubPath, filepath.Ext(epubPath))
	candidates := []string{
		stem + ".sdr",
		epubPath + ".sdr",
	}
	for _, dir := range candidates {
		if p, ok := findMetadataLuaInDir(dir); ok {
			return p, formatKOReaderLua, nil
		}
	}
	return "", "", fmt.Errorf("comments: no .sdr/metadata.*.lua sidecar found beside %q", epubPath)
}

func resolveKOReaderDir(dirPath, bookTitle string) (string, string, error) {
	if p, ok := findMetadataLuaInDir(dirPath); ok {
		return p, formatKOReaderLua, nil
	}
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return "", "", fmt.Errorf("comments: read dir %q: %w", dirPath, err)
	}
	normTitle := normalizeReaderText(bookTitle)
	var fallback string
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".sdr") {
			continue
		}
		sub := filepath.Join(dirPath, entry.Name())
		if p, ok := findMetadataLuaInDir(sub); ok {
			if normTitle != "" && strings.Contains(normalizeReaderText(entry.Name()), normTitle) {
				return p, formatKOReaderLua, nil
			}
			if fallback == "" {
				fallback = p
			}
		}
	}
	if fallback != "" {
		return fallback, formatKOReaderLua, nil
	}
	return "", "", fmt.Errorf("comments: no KOReader metadata.*.lua found in %q", dirPath)
}

func findMetadataLuaInDir(dir string) (string, bool) {
	direct := filepath.Join(dir, "metadata.epub.lua")
	if _, err := os.Stat(direct); err == nil {
		return direct, true
	}
	matches, err := filepath.Glob(filepath.Join(dir, "metadata.*.lua"))
	if err != nil || len(matches) == 0 {
		return "", false
	}
	slices.Sort(matches)
	return matches[0], true
}

func parseKOReaderLuaAnnotations(raw []byte) ([]ExternalAnnotation, error) {
	root, err := ParseLuaTableFile(raw)
	if err != nil {
		return nil, err
	}
	listTbl := luaSubTable(root, "annotations")
	if listTbl == nil || len(listTbl.Items) == 0 {
		if bm := luaSubTable(root, "bookmarks"); bm != nil && len(bm.Items) > 0 {
			listTbl = bm
		}
	}
	if listTbl == nil {
		return nil, nil
	}
	var out []ExternalAnnotation
	for _, item := range listTbl.Items {
		tbl, ok := item.(*LuaTable)
		if !ok {
			continue
		}
		ann, valid := luaTableToExternalAnnotation(tbl)
		if valid {
			out = append(out, ann)
		}
	}
	return out, nil
}

func luaSubTable(tbl *LuaTable, key string) *LuaTable {
	if tbl == nil {
		return nil
	}
	if sub, ok := tbl.Fields[key].(*LuaTable); ok {
		return sub
	}
	return nil
}

func luaTableToExternalAnnotation(tbl *LuaTable) (ExternalAnnotation, bool) {
	text := strings.TrimSpace(luaFieldString(tbl, "text"))
	note := strings.TrimSpace(luaFieldString(tbl, "note"))
	if note == "" {
		note = strings.TrimSpace(luaFieldString(tbl, "notes"))
	}
	if text == "" && note == "" {
		return ExternalAnnotation{}, false
	}
	chapter := strings.TrimSpace(luaFieldString(tbl, "chapter"))
	pos0 := luaFieldPosString(tbl, "pos0")
	color := strings.ToLower(strings.TrimSpace(luaFieldString(tbl, "color")))
	drawer := strings.ToLower(strings.TrimSpace(luaFieldString(tbl, "drawer")))
	page := luaFieldInt(tbl, "pageno")
	if page == 0 {
		page = luaFieldInt(tbl, "page")
	}
	dt := luaFieldString(tbl, "datetime")
	if dt == "" {
		dt = luaFieldString(tbl, "datetime_updated")
	}
	createdAt := parseExternalTimestamp(dt, 0)
	ann := ExternalAnnotation{
		Source:    "koreader",
		Chapter:   chapter,
		Pos0:      pos0,
		Text:      text,
		Note:      note,
		Color:     color,
		Drawer:    drawer,
		Page:      page,
		CreatedAt: createdAt,
	}
	ann.ExternalID = buildExternalAnnotationID(ann, dt)
	return ann, true
}

func luaFieldString(tbl *LuaTable, key string) string {
	if tbl == nil {
		return ""
	}
	v, ok := tbl.Fields[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func luaFieldPosString(tbl *LuaTable, key string) string {
	if tbl == nil {
		return ""
	}
	v, ok := tbl.Fields[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	if sub, ok := v.(*LuaTable); ok {
		if xp := luaFieldString(sub, "xpointer"); xp != "" {
			return xp
		}
		pg := luaFieldInt(sub, "page")
		if pg > 0 {
			return fmt.Sprintf("page:%d", pg)
		}
	}
	return ""
}

func luaFieldInt(tbl *LuaTable, key string) int {
	if tbl == nil {
		return 0
	}
	switch v := tbl.Fields[key].(type) {
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	default:
		return 0
	}
}

type koReaderJSONEntry struct {
	Chapter string `json:"chapter"`
	Text    string `json:"text"`
	Note    string `json:"note"`
	Notes   string `json:"notes"`
	Color   string `json:"color"`
	Drawer  string `json:"drawer"`
	Page    int    `json:"page"`
	Time    int64  `json:"time"`
	Date    string `json:"datetime"`
	Pos0    string `json:"pos0"`
}

type koReaderJSONBook struct {
	Title      string              `json:"title"`
	Author     string              `json:"author"`
	Entries    []koReaderJSONEntry `json:"entries"`
	Highlights []koReaderJSONEntry `json:"highlights"`
	Documents  []koReaderJSONBook  `json:"documents"`
	Books      []koReaderJSONBook  `json:"books"`
}

func parseKOReaderJSONAnnotations(raw []byte, bookTitle string) ([]ExternalAnnotation, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var books []koReaderJSONBook
		if err := json.Unmarshal(raw, &books); err == nil && len(books) > 0 &&
			(len(books[0].Entries) > 0 || len(books[0].Highlights) > 0 || books[0].Title != "") {
			return collectJSONBooks(books, bookTitle), nil
		}
		var entries []koReaderJSONEntry
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, fmt.Errorf("comments: parse koreader json array: %w", err)
		}
		return jsonEntriesToExternal(entries, bookTitle), nil
	}
	var root koReaderJSONBook
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("comments: parse koreader json: %w", err)
	}
	if len(root.Documents) > 0 {
		return collectJSONBooks(root.Documents, bookTitle), nil
	}
	if len(root.Books) > 0 {
		return collectJSONBooks(root.Books, bookTitle), nil
	}
	entries := root.Entries
	if len(entries) == 0 {
		entries = root.Highlights
	}
	if len(entries) > 0 {
		return jsonEntriesToExternal(entries, cmp.Or(root.Title, bookTitle)), nil
	}
	return parseKOReaderJSONMap(raw, bookTitle)
}

func parseKOReaderJSONMap(raw []byte, bookTitle string) ([]ExternalAnnotation, error) {
	var byTitle map[string]koReaderJSONBook
	if err := json.Unmarshal(raw, &byTitle); err != nil {
		return nil, fmt.Errorf("comments: parse koreader json map: %w", err)
	}
	books := make([]koReaderJSONBook, 0, len(byTitle))
	for k, b := range byTitle {
		if b.Title == "" {
			b.Title = k
		}
		books = append(books, b)
	}
	return collectJSONBooks(books, bookTitle), nil
}

func collectJSONBooks(books []koReaderJSONBook, wantTitle string) []ExternalAnnotation {
	normWant := normalizeReaderText(wantTitle)
	var out []ExternalAnnotation
	for _, b := range books {
		if len(books) > 1 && normWant != "" && normalizeReaderText(b.Title) != normWant {
			continue
		}
		entries := b.Entries
		if len(entries) == 0 {
			entries = b.Highlights
		}
		out = append(out, jsonEntriesToExternal(entries, b.Title)...)
	}
	if len(out) == 0 && len(books) == 1 {
		entries := books[0].Entries
		if len(entries) == 0 {
			entries = books[0].Highlights
		}
		return jsonEntriesToExternal(entries, books[0].Title)
	}
	return out
}

func jsonEntriesToExternal(entries []koReaderJSONEntry, title string) []ExternalAnnotation {
	var out []ExternalAnnotation
	for _, e := range entries {
		text := strings.TrimSpace(e.Text)
		note := strings.TrimSpace(cmp.Or(e.Note, e.Notes))
		if text == "" && note == "" {
			continue
		}
		created := parseExternalTimestamp(e.Date, e.Time)
		timeHint := e.Date
		if timeHint == "" && e.Time > 0 {
			timeHint = strconv.FormatInt(e.Time, luaByteBase)
		}
		ann := ExternalAnnotation{
			Source:    "koreader",
			Title:     strings.TrimSpace(title),
			Chapter:   strings.TrimSpace(e.Chapter),
			Pos0:      strings.TrimSpace(e.Pos0),
			Text:      text,
			Note:      note,
			Color:     strings.ToLower(strings.TrimSpace(e.Color)),
			Drawer:    strings.ToLower(strings.TrimSpace(e.Drawer)),
			Page:      e.Page,
			CreatedAt: created,
		}
		ann.ExternalID = buildExternalAnnotationID(ann, timeHint)
		out = append(out, ann)
	}
	return out
}

func parseExternalTimestamp(rawDate string, unixTime int64) time.Time {
	if unixTime >= unixEpochSeconds {
		return time.Unix(unixTime, 0).UTC()
	}
	raw := strings.TrimSpace(rawDate)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func buildExternalAnnotationID(ann ExternalAnnotation, timeHint string) string {
	seed := strings.Join([]string{
		ann.Pos0,
		timeHint,
		ann.Chapter,
		strconv.Itoa(ann.Page),
		normalizeReaderText(ann.Text),
	}, "|")
	sum := xxhash.Sum64String(seed)
	return fmt.Sprintf("koreader:%016x", sum)[:len("koreader:")+externalIDHexLen]
}

type classifiedAnnotation struct {
	tag   core.ReviewTag
	kind  string
	body  string
	skip  bool
	isTag bool
}

func classifyExternalAnnotation(ann ExternalAnnotation, cfg core.ReviewSyncConfig) classifiedAnnotation {
	note := strings.TrimSpace(ann.Note)
	defaultKind := cmp.Or(strings.TrimSpace(cfg.DefaultKind), defaultCommentKind)

	if res, matched := matchNotePrefix(note, cfg.PrefixMap, defaultKind); matched {
		return res
	}
	if bareTag, err := ParseReviewTag(note); err == nil {
		return classifiedAnnotation{tag: bareTag, kind: defaultKind, isTag: true}
	}
	if rule, ok := cfg.DrawerMap[strings.ToLower(ann.Drawer)]; ok {
		return applyReaderRule(rule, note, ann.Text, defaultKind, cfg.HighlightAs)
	}
	if rule, ok := cfg.ColorMap[strings.ToLower(ann.Color)]; ok {
		return applyReaderRule(rule, note, ann.Text, defaultKind, cfg.HighlightAs)
	}
	return applyReaderRule(core.ReaderRule{}, note, ann.Text, defaultKind, cfg.HighlightAs)
}

func matchNotePrefix(
	note string,
	prefixMap map[string]core.ReaderRule,
	defaultKind string,
) (classifiedAnnotation, bool) {
	if note == "" || len(prefixMap) == 0 {
		return classifiedAnnotation{}, false
	}
	prefixes := make([]string, 0, len(prefixMap))
	for k := range prefixMap {
		prefixes = append(prefixes, k)
	}
	slices.SortFunc(prefixes, func(a, b string) int {
		if len(a) != len(b) {
			return cmp.Compare(len(b), len(a))
		}
		return cmp.Compare(a, b)
	})

	lowerNote := strings.ToLower(note)
	for _, pref := range prefixes {
		if !strings.HasPrefix(lowerNote, pref) {
			continue
		}
		rule := prefixMap[pref]
		rest := strings.TrimSpace(note[len(pref):])
		tag := normalizedRuleTag(rule.Tag)
		kind := cmp.Or(strings.TrimSpace(rule.Kind), defaultKind)
		if tag != "" {
			return classifiedAnnotation{tag: tag, kind: kind, body: rest, isTag: true}, true
		}
		if rest == "" {
			rest = strings.TrimSuffix(pref, ":")
		}
		return classifiedAnnotation{kind: kind, body: rest}, true
	}
	return classifiedAnnotation{}, false
}

func applyReaderRule(
	rule core.ReaderRule,
	note, quoteText, defaultKind, highlightAs string,
) classifiedAnnotation {
	tag := normalizedRuleTag(rule.Tag)
	kind := cmp.Or(strings.TrimSpace(rule.Kind), defaultKind)
	if tag != "" {
		return classifiedAnnotation{tag: tag, kind: kind, body: note, isTag: true}
	}
	if note != "" {
		return classifiedAnnotation{kind: kind, body: note}
	}
	if strings.EqualFold(strings.TrimSpace(highlightAs), "ignore") {
		return classifiedAnnotation{skip: true}
	}
	return classifiedAnnotation{kind: kind, body: formatHighlightBody(quoteText)}
}

func normalizedRuleTag(tag core.ReviewTag) core.ReviewTag {
	if strings.TrimSpace(string(tag)) == "" {
		return ""
	}
	parsed, err := ParseReviewTag(string(tag))
	if err != nil {
		return ""
	}
	return parsed
}

func formatHighlightBody(quote string) string {
	trimmed := strings.TrimSpace(strings.Join(strings.Fields(quote), " "))
	if trimmed == "" {
		return highlightHighlightPrefix
	}
	r := []rune(trimmed)
	if len(r) > highlightSnippetMaxRunes {
		trimmed = string(r[:highlightSnippetMaxRunes]) + "…"
	}
	return fmt.Sprintf(`%s "%s"`, highlightHighlightPrefix, trimmed)
}

type anchoredTarget struct {
	scope    core.CommentScope
	targetID string
	sceneNum int
	paraIdx  int
	quote    string
	prefix   string
	suffix   string
}

func syncOneExternalAnnotation(
	existing *[]core.Comment,
	chapters []core.Chapter,
	ann ExternalAnnotation,
	cfg core.ReviewSyncConfig,
	author string,
) (bool, SyncedAnnotationItem) {
	cls := classifyExternalAnnotation(ann, cfg)
	if cls.skip {
		return false, SyncedAnnotationItem{
			ExternalID: ann.ExternalID,
			Action:     syncActionSkipped,
			Reason:     "highlight without note (highlightAs=ignore)",
		}
	}
	anchor, ok := anchorExternalAnnotation(chapters, ann)
	if !ok {
		return false, SyncedAnnotationItem{
			ExternalID: ann.ExternalID,
			Action:     syncActionUnmatched,
			Tag:        cls.tag,
			Kind:       cls.kind,
			Note:       cls.body,
			Quote:      ann.Text,
			Reason:     "could not match passage or chapter in manuscript",
		}
	}

	if cls.isTag {
		return syncTaggedAnnotation(existing, ann, cls, anchor, author)
	}
	return syncCommentAnnotation(existing, ann, ann.ExternalID, cls.kind, cls.body, anchor, author)
}

func syncTaggedAnnotation(
	existing *[]core.Comment,
	ann ExternalAnnotation,
	cls classifiedAnnotation,
	anchor anchoredTarget,
	author string,
) (bool, SyncedAnnotationItem) {
	if anchor.scope != core.ScopeParagraph {
		body := cmp.Or(cls.body, string(cls.tag)+": "+ReviewTagDescription(cls.tag))
		return syncCommentAnnotation(existing, ann, ann.ExternalID, cls.kind, body, anchor, author)
	}
	tagBody := cls.body
	if tagBody == "" {
		tagBody = string(cls.tag) + ": " + ReviewTagDescription(cls.tag)
	}
	changedTag, tagCmt, tagAction := upsertExternalReviewTag(existing, ann, cls.tag, tagBody, anchor, author)
	changedNote := false
	if cls.body != "" {
		cChanged, _ := syncCommentAnnotation(
			existing, ann, ann.ExternalID+":note", cls.kind, cls.body, anchor, author,
		)
		changedNote = cChanged
	}
	return changedTag || changedNote, SyncedAnnotationItem{
		ExternalID:   ann.ExternalID,
		Action:       tagAction,
		CommentID:    tagCmt.ID,
		Tag:          cls.tag,
		Kind:         core.KindReviewTag,
		TargetID:     anchor.targetID,
		ParagraphIdx: anchor.paraIdx,
		Note:         cls.body,
		Quote:        anchor.quote,
	}
}

func upsertExternalReviewTag(
	existing *[]core.Comment,
	ann ExternalAnnotation,
	tag core.ReviewTag,
	body string,
	anchor anchoredTarget,
	author string,
) (bool, core.Comment, string) {
	extID := ann.ExternalID + ":tag"
	for i := range *existing {
		c := &(*existing)[i]
		if c.ExternalID == extID {
			if c.Status == core.CommentResolved || c.Status == core.CommentWontFix {
				return false, *c, syncActionSkipped
			}
			if c.Tag == tag && c.Body == body && c.TargetID == anchor.targetID && c.ParagraphIdx == anchor.paraIdx {
				return false, *c, syncActionSkipped
			}
			c.Tag = tag
			c.Body = body
			c.TargetID = anchor.targetID
			c.SceneNum = anchor.sceneNum
			c.ParagraphIdx = anchor.paraIdx
			c.Quote = anchor.quote
			c.SimHash = SimHashText(anchor.quote)
			return true, *c, syncActionUpdated
		}
	}
	for i := range *existing {
		c := &(*existing)[i]
		if commentMatchesReviewTag(c, anchor.targetID, anchor.paraIdx, anchor.quote, tag) {
			if c.Body == body && c.ExternalID == extID {
				return false, *c, syncActionSkipped
			}
			c.ExternalID = extID
			c.Body = body
			return true, *c, syncActionUpdated
		}
	}
	created := newExternalComment(extID, core.KindReviewTag, tag, body, anchor, author, ann.CreatedAt)
	*existing = append(*existing, created)
	return true, created, syncActionCreated
}

func syncCommentAnnotation(
	existing *[]core.Comment,
	ann ExternalAnnotation,
	extID, kind, body string,
	anchor anchoredTarget,
	author string,
) (bool, SyncedAnnotationItem) {
	for i := range *existing {
		c := &(*existing)[i]
		if c.ExternalID != extID {
			continue
		}
		if c.Status == core.CommentResolved || c.Status == core.CommentWontFix {
			return false, SyncedAnnotationItem{
				ExternalID:   extID,
				Action:       syncActionSkipped,
				CommentID:    c.ID,
				Kind:         c.Kind,
				TargetID:     c.TargetID,
				ParagraphIdx: c.ParagraphIdx,
				Note:         c.Body,
				Quote:        c.Quote,
				Reason:       "already " + string(c.Status),
			}
		}
		if c.Body == body && c.Kind == kind && c.TargetID == anchor.targetID && c.ParagraphIdx == anchor.paraIdx {
			return false, SyncedAnnotationItem{
				ExternalID:   extID,
				Action:       syncActionSkipped,
				CommentID:    c.ID,
				Kind:         c.Kind,
				TargetID:     c.TargetID,
				ParagraphIdx: c.ParagraphIdx,
				Note:         c.Body,
				Quote:        c.Quote,
			}
		}
		c.Kind = kind
		c.Body = body
		c.TargetID = anchor.targetID
		c.SceneNum = anchor.sceneNum
		c.ParagraphIdx = anchor.paraIdx
		c.Quote = anchor.quote
		c.Prefix = anchor.prefix
		c.Suffix = anchor.suffix
		c.SimHash = SimHashText(anchor.quote)
		return true, SyncedAnnotationItem{
			ExternalID:   extID,
			Action:       syncActionUpdated,
			CommentID:    c.ID,
			Kind:         c.Kind,
			TargetID:     c.TargetID,
			ParagraphIdx: c.ParagraphIdx,
			Note:         c.Body,
			Quote:        c.Quote,
		}
	}

	created := newExternalComment(extID, kind, "", body, anchor, author, ann.CreatedAt)
	*existing = append(*existing, created)
	return true, SyncedAnnotationItem{
		ExternalID:   extID,
		Action:       syncActionCreated,
		CommentID:    created.ID,
		Kind:         created.Kind,
		TargetID:     created.TargetID,
		ParagraphIdx: created.ParagraphIdx,
		Note:         created.Body,
		Quote:        created.Quote,
	}
}

func newExternalComment(
	extID, kind string,
	tag core.ReviewTag,
	body string,
	anchor anchoredTarget,
	author string,
	createdAt time.Time,
) core.Comment {
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	return core.Comment{
		ID:           "cmt-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8],
		ExternalID:   extID,
		Scope:        anchor.scope,
		TargetID:     anchor.targetID,
		SceneNum:     anchor.sceneNum,
		ParagraphIdx: anchor.paraIdx,
		Quote:        anchor.quote,
		Prefix:       anchor.prefix,
		Suffix:       anchor.suffix,
		SimHash:      SimHashText(anchor.quote),
		Kind:         kind,
		Tag:          tag,
		Author:       author,
		Body:         body,
		Status:       core.CommentOpen,
		CreatedAt:    createdAt,
	}
}

func anchorExternalAnnotation(chapters []core.Chapter, ann ExternalAnnotation) (anchoredTarget, bool) {
	if len(chapters) == 0 {
		return anchoredTarget{}, false
	}
	ordered, hasChapHint := orderCandidateChapters(chapters, ann.Chapter, ann.Pos0)
	text := strings.TrimSpace(ann.Text)
	if text == "" {
		if hasChapHint {
			return anchoredTarget{
				scope:    core.ScopeChapter,
				targetID: ordered[0].ID,
			}, true
		}
		return anchoredTarget{}, false
	}

	if target, ok := searchParagraphMatch(ordered, text); ok {
		return target, true
	}
	if target, ok := searchFuzzyParagraphMatch(ordered, text); ok {
		return target, true
	}
	if hasChapHint {
		return anchoredTarget{
			scope:    core.ScopeChapter,
			targetID: ordered[0].ID,
			quote:    text,
		}, true
	}
	return anchoredTarget{}, false
}

func orderCandidateChapters(chapters []core.Chapter, chapHint, pos0 string) ([]core.Chapter, bool) {
	hinted := make([]core.Chapter, 0, len(chapters))
	seen := make(map[string]bool, len(chapters))

	if normHint := normalizeChapterHint(chapHint); normHint != "" {
		for _, ch := range chapters {
			if chapterTitleMatches(ch.Title, normHint) {
				hinted = append(hinted, ch)
				seen[ch.ID] = true
			}
		}
	}
	if m := docFragmentRe.FindStringSubmatch(pos0); len(m) == docFragmentMatchCount {
		if idx, err := strconv.Atoi(m[1]); err == nil && idx >= 1 && idx <= len(chapters) {
			ch := chapters[idx-1]
			if !seen[ch.ID] {
				hinted = append(hinted, ch)
				seen[ch.ID] = true
			}
		}
	}
	hasHint := len(hinted) > 0
	for _, ch := range chapters {
		if !seen[ch.ID] {
			hinted = append(hinted, ch)
		}
	}
	return hinted, hasHint
}

func normalizeChapterHint(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if idx := strings.LastIndex(trimmed, "▸"); idx >= 0 {
		trimmed = strings.TrimSpace(trimmed[idx+len("▸"):])
	}
	return normalizeReaderText(trimmed)
}

func chapterTitleMatches(title, normHint string) bool {
	nt := normalizeReaderText(title)
	if nt == "" || normHint == "" {
		return false
	}
	return nt == normHint || strings.Contains(nt, normHint) || strings.Contains(normHint, nt)
}

func searchParagraphMatch(chapters []core.Chapter, rawText string) (anchoredTarget, bool) {
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			for _, p := range sc.Paragraphs {
				if idx := strings.Index(p.PlainText, rawText); idx >= 0 {
					return buildParaAnchor(sc, p, rawText, idx, idx+len(rawText)), true
				}
			}
		}
	}
	normText := normalizeReaderText(rawText)
	if normText == "" {
		return anchoredTarget{}, false
	}
	firstLine := firstNonEmptyLine(rawText)
	normFirst := normalizeReaderText(firstLine)
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			for _, p := range sc.Paragraphs {
				normPara := normalizeReaderText(p.PlainText)
				if strings.Contains(normPara, normText) ||
					(normFirst != "" && normFirst != normText && strings.Contains(normPara, normFirst)) {
					return anchoredTarget{
						scope:    core.ScopeParagraph,
						targetID: sc.ID,
						sceneNum: sc.GlobalNum,
						paraIdx:  p.Index,
						quote:    p.PlainText,
					}, true
				}
			}
		}
	}
	return anchoredTarget{}, false
}

func searchFuzzyParagraphMatch(chapters []core.Chapter, rawText string) (anchoredTarget, bool) {
	targetHash := SimHashText(rawText)
	targetTokens := tokenSet(rawText)
	if targetHash == 0 || len(targetTokens) == 0 {
		return anchoredTarget{}, false
	}
	bestDist := maxSimHamming + 1
	bestOverlap := 0.0
	var best anchoredTarget
	found := false

	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			for _, p := range sc.Paragraphs {
				cand, dist, overlap := bestParaFuzzyScore(sc, p, targetHash, targetTokens)
				if dist <= maxSimHamming && overlap >= minFuzzyTokenOverlap &&
					(!found || dist < bestDist || (dist == bestDist && overlap > bestOverlap)) {
					bestDist = dist
					bestOverlap = overlap
					best = cand
					found = true
				}
			}
		}
	}
	return best, found
}

func bestParaFuzzyScore(
	sc core.Scene,
	p core.Paragraph,
	targetHash uint64,
	targetTokens map[string]bool,
) (anchoredTarget, int, float64) {
	candidates := append([]string{p.PlainText}, splitSentencesSimple(p.PlainText)...)
	bestDist := maxSimHamming + 1
	bestOverlap := 0.0
	for _, cand := range candidates {
		d := bits.OnesCount64(targetHash ^ SimHashText(cand))
		ov := tokenOverlapRatio(targetTokens, tokenSet(cand))
		if d < bestDist || (d == bestDist && ov > bestOverlap) {
			bestDist = d
			bestOverlap = ov
		}
	}
	return anchoredTarget{
		scope:    core.ScopeParagraph,
		targetID: sc.ID,
		sceneNum: sc.GlobalNum,
		paraIdx:  p.Index,
		quote:    p.PlainText,
	}, bestDist, bestOverlap
}

func buildParaAnchor(sc core.Scene, p core.Paragraph, quote string, start, end int) anchoredTarget {
	return anchoredTarget{
		scope:    core.ScopeParagraph,
		targetID: sc.ID,
		sceneNum: sc.GlobalNum,
		paraIdx:  p.Index,
		quote:    quote,
		prefix:   slicePrefix(p.PlainText, start, contextWindow),
		suffix:   sliceSuffix(p.PlainText, end, contextWindow),
	}
}

func firstNonEmptyLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func normalizeReaderText(s string) string {
	replacer := strings.NewReplacer(
		"\u00ad", "",
		"\u2018", "'",
		"\u2019", "'",
		"\u201c", `"`,
		"\u201d", `"`,
		"\u2014", "--",
		"\u2013", "-",
	)
	cleaned := replacer.Replace(strings.ToLower(s))
	return strings.Join(strings.Fields(cleaned), " ")
}

func tokenSet(s string) map[string]bool {
	toks := tokenize(s)
	out := make(map[string]bool, len(toks))
	for _, t := range toks {
		out[t] = true
	}
	return out
}

func tokenOverlapRatio(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	hits := 0
	for tok := range a {
		if b[tok] {
			hits++
		}
	}
	denom := min(len(a), len(b))
	if denom == 0 {
		return 0
	}
	return float64(hits) / float64(denom)
}

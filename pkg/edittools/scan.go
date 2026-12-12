package edittools

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/nlp"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	pctMultiplier        = 100.0
	minChaptersForCV     = 2
	maxOpeningExcerptLen = 140
	maxWordTitleWidth    = 28
)

var (
	doubleSpaceRe     = regexp.MustCompile(` {2,}`)
	missingSpaceRe    = regexp.MustCompile(`[,;][A-Za-z]`)
	spaceBeforePuncRe = regexp.MustCompile(`\s+[,;!?]`)
	strayMarkdownRe   = regexp.MustCompile(`(?:\*\*[^*\s]|__[^_\s]|(?:^|\n)#{1,6}\s)`)
	sentenceEndRe     = regexp.MustCompile(`[.!?…]["”'’)\]]*(?:\s+|$)`)
)

// ScanOptions configures an exhaustive read-only manuscript scan.
type ScanOptions struct {
	Scopes            []Scope
	Chapters          []string
	Terms             []string
	Patterns          []string
	POSTag            string
	POSPresets        []string
	IgnoreCase        bool
	CheckPunctuation  bool
	IncludeWordCounts bool
	TargetWords       int
	IncludeOpenings   bool
	ContextRunes      int
	MaxMatches        int
}

// ScanMatch records one term, regex, or punctuation match found during Scan.
type ScanMatch struct {
	Scope      Scope  `json:"scope"`
	Location   string `json:"location"`
	ChapterNum int    `json:"chapterNum,omitempty"`
	SceneID    string `json:"sceneId,omitempty"`
	ParaIdx    int    `json:"paragraphIndex,omitempty"`
	Rule       string `json:"rule"`
	Match      string `json:"match"`
	Excerpt    string `json:"excerpt"`
}

// ChapterWordRow summarizes word count statistics for one chapter.
type ChapterWordRow struct {
	ChapterNum int     `json:"chapterNum"`
	ChapterID  string  `json:"chapterId"`
	Title      string  `json:"title"`
	SceneCount int     `json:"sceneCount"`
	Words      int     `json:"words"`
	SharePct   float64 `json:"sharePct"`
}

// WordCountSummary aggregates manuscript word-count pacing and goal progress.
type WordCountSummary struct {
	TotalWords    int              `json:"totalWords"`
	TargetWords   int              `json:"targetWords,omitempty"`
	DeltaToTarget int              `json:"deltaToTarget,omitempty"`
	ChapterCount  int              `json:"chapterCount"`
	MeanWords     float64          `json:"meanWords"`
	StdDevWords   float64          `json:"stdDevWords"`
	CVPct         float64          `json:"cvPct"`
	MinChapter    ChapterWordRow   `json:"minChapter,omitzero"`
	MaxChapter    ChapterWordRow   `json:"maxChapter,omitzero"`
	Chapters      []ChapterWordRow `json:"chapters"`
}

// ChapterOpeningRow shows a chapter's verbatim first and last sentences.
type ChapterOpeningRow struct {
	ChapterNum int    `json:"chapterNum"`
	ChapterID  string `json:"chapterId"`
	Title      string `json:"title"`
	Opening    string `json:"opening"`
	Closing    string `json:"closing"`
}

// ScanReport holds the results of Scan.
type ScanReport struct {
	Scopes            []Scope             `json:"scopes"`
	TotalMatches      int                 `json:"totalMatches"`
	PunctuationCount  int                 `json:"punctuationCount"`
	Truncated         bool                `json:"truncated,omitempty"`
	RuleCounts        map[string]int      `json:"ruleCounts,omitempty"`
	Matches           []ScanMatch         `json:"matches,omitempty"`
	PunctuationIssues []ScanMatch         `json:"punctuationIssues,omitempty"`
	WordCounts        *WordCountSummary   `json:"wordCounts,omitempty"`
	Openings          []ChapterOpeningRow `json:"openings,omitempty"`
}

type namedMatcher struct {
	label   string
	matcher TextMatcher
}

// Scan runs read-only term, regex, punctuation, word-count, and opening scans across a project.
func Scan(proj *storage.Project, opts ScanOptions) (ScanReport, error) {
	scopes := opts.Scopes
	if len(scopes) == 0 {
		scopes = []Scope{ScopeChapters}
	}
	ctxRunes := opts.ContextRunes
	if ctxRunes <= 0 {
		ctxRunes = defaultContextRunes
	}
	maxMatches := opts.MaxMatches
	if maxMatches == 0 {
		maxMatches = defaultMaxScanHits
	}

	posCfg, err := preparePOSScanConfig(opts.POSTag, opts.POSPresets)
	if err != nil {
		return ScanReport{}, err
	}

	matchers, err := compileScanMatchers(opts.Terms, opts.Patterns, opts.IgnoreCase)
	if err != nil {
		return ScanReport{}, err
	}

	allChapters, err := proj.LoadAllChapters()
	if err != nil {
		return ScanReport{}, fmt.Errorf("edittools: load chapters: %w", err)
	}
	chapters, err := FilterChapters(proj, allChapters, opts.Chapters)
	if err != nil {
		return ScanReport{}, err
	}

	rep := ScanReport{
		Scopes:     scopes,
		RuleCounts: make(map[string]int),
	}

	if len(matchers) > 0 || opts.CheckPunctuation || len(posCfg.presets) > 0 {
		if err := executeTextScans(
			proj,
			chapters,
			scopes,
			matchers,
			opts.CheckPunctuation,
			posCfg,
			ctxRunes,
			maxMatches,
			&rep,
		); err != nil {
			return ScanReport{}, err
		}
	}
	if opts.IncludeWordCounts {
		target := opts.TargetWords
		if target <= 0 {
			target = proj.Manifest.WordGoal
		}
		wc := computeWordCountSummary(chapters, target)
		rep.WordCounts = &wc
	}
	if opts.IncludeOpenings {
		rep.Openings = collectChapterOpenings(chapters)
	}
	if len(rep.RuleCounts) == 0 {
		rep.RuleCounts = nil
	}
	return rep, nil
}

func compileScanMatchers(terms, patterns []string, ignoreCase bool) ([]namedMatcher, error) {
	var out []namedMatcher
	for _, t := range terms {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		m, err := NewTextMatcher(MatchConfig{
			From:         t,
			WordBoundary: true,
			IgnoreCase:   ignoreCase,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, namedMatcher{label: "term:" + t, matcher: m})
	}
	for _, p := range patterns {
		if p == "" {
			continue
		}
		m, err := NewTextMatcher(MatchConfig{
			From:       p,
			Regex:      true,
			IgnoreCase: ignoreCase,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, namedMatcher{label: "pattern:" + p, matcher: m})
	}
	return out, nil
}

func executeTextScans(
	proj *storage.Project,
	chapters []core.Chapter,
	scopes []Scope,
	matchers []namedMatcher,
	checkPunc bool,
	posCfg posScanConfig,
	ctxRunes, maxMatches int,
	rep *ScanReport,
) error {
	if HasScope(scopes, ScopeChapters) {
		scanChapters(chapters, matchers, checkPunc, posCfg, ctxRunes, maxMatches, rep)
	}
	if HasScope(scopes, ScopeNotes) {
		if err := scanNotes(proj, matchers, ctxRunes, maxMatches, rep); err != nil {
			return err
		}
	}
	if HasScope(scopes, ScopeSheets) {
		if err := scanSheets(proj, chapters, matchers, ctxRunes, maxMatches, rep); err != nil {
			return err
		}
	}
	if HasScope(scopes, ScopeManifest) {
		scanManifest(proj.Manifest, matchers, ctxRunes, maxMatches, rep)
	}
	return nil
}

func scanChapters(
	chapters []core.Chapter,
	matchers []namedMatcher,
	checkPunc bool,
	posCfg posScanConfig,
	ctxRunes, maxMatches int,
	rep *ScanReport,
) {
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			for pIdx, p := range sc.Paragraphs {
				nextPara := ""
				if pIdx+1 < len(sc.Paragraphs) {
					nextPara = sc.Paragraphs[pIdx+1].PlainText
				}
				scanChapterParagraph(ch, sc, pIdx, p, nextPara, matchers, checkPunc, posCfg, ctxRunes, maxMatches, rep)
			}
		}
	}
}

func scanChapterParagraph(
	ch core.Chapter,
	sc core.Scene,
	pIdx int,
	p core.Paragraph,
	nextPara string,
	matchers []namedMatcher,
	checkPunc bool,
	posCfg posScanConfig,
	ctxRunes, maxMatches int,
	rep *ScanReport,
) {
	loc := fmt.Sprintf("ch%d %s ¶%d", ch.Number, sc.ID, pIdx)
	var plainTokens []nlp.Token
	if posCfg.posPrefix != "" && len(matchers) > 0 {
		plainTokens = posCfg.tagger.TagPlain(p.PlainText)
	}
	for _, nm := range matchers {
		for _, sp := range nm.matcher.FindAll(p.PlainText, 0) {
			if posCfg.posPrefix != "" &&
				!spanMatchesPOSPrefix(plainTokens, sp.start, sp.end, posCfg.posPrefix) {
				continue
			}
			recordScanMatch(rep, maxMatches, ScanMatch{
				Scope:      ScopeChapters,
				Location:   loc,
				ChapterNum: ch.Number,
				SceneID:    sc.ID,
				ParaIdx:    pIdx,
				Rule:       nm.label,
				Match:      sp.matched,
				Excerpt:    BuildExcerpt(p.PlainText, sp.start, sp.end, ctxRunes),
			})
		}
	}
	if len(posCfg.presets) > 0 {
		scanParagraphPOSPresets(p, ch, sc, pIdx, posCfg, ctxRunes, maxMatches, rep)
	}
	if checkPunc {
		scanParagraphPunctuation(ch.Number, sc.ID, pIdx, p.PlainText, nextPara, ctxRunes, maxMatches, rep)
	}
}

func scanParagraphPunctuation(
	chNum int,
	sceneID string,
	pIdx int,
	text, nextPara string,
	ctxRunes, maxMatches int,
	rep *ScanReport,
) {
	loc := fmt.Sprintf("ch%d %s ¶%d", chNum, sceneID, pIdx)
	addIssue := func(rule, matched string, start, end int) {
		rep.PunctuationCount++
		rep.RuleCounts[rule]++
		if maxMatches > 0 && len(rep.PunctuationIssues) >= maxMatches {
			rep.Truncated = true
			return
		}
		rep.PunctuationIssues = append(rep.PunctuationIssues, ScanMatch{
			Scope:      ScopeChapters,
			Location:   loc,
			ChapterNum: chNum,
			SceneID:    sceneID,
			ParaIdx:    pIdx,
			Rule:       rule,
			Match:      matched,
			Excerpt:    BuildExcerpt(text, start, end, ctxRunes),
		})
	}

	for _, idx := range doubleSpaceRe.FindAllStringIndex(text, -1) {
		addIssue("punct:double_space", text[idx[0]:idx[1]], idx[0], idx[1])
	}
	for _, idx := range missingSpaceRe.FindAllStringIndex(text, -1) {
		addIssue("punct:missing_space", text[idx[0]:idx[1]], idx[0], idx[1])
	}
	for _, idx := range spaceBeforePuncRe.FindAllStringIndex(text, -1) {
		addIssue("punct:space_before_punct", text[idx[0]:idx[1]], idx[0], idx[1])
	}
	for _, idx := range strayMarkdownRe.FindAllStringIndex(text, -1) {
		addIssue("punct:stray_markdown", text[idx[0]:idx[1]], idx[0], idx[1])
	}
	checkQuoteBalance(text, nextPara, addIssue)
}

func checkQuoteBalance(text, nextPara string, addIssue func(rule, matched string, start, end int)) {
	straightCount := strings.Count(text, `"`)
	trimmedNext := strings.TrimSpace(nextPara)
	if straightCount%2 != 0 && !strings.HasPrefix(trimmedNext, `"`) {
		pos := strings.LastIndex(text, `"`)
		addIssue("punct:unmatched_quote", `"`, pos, pos+1)
	}
	openCurly := strings.Count(text, "“")
	closeCurly := strings.Count(text, "”")
	if closeCurly > openCurly {
		pos := strings.LastIndex(text, "”")
		addIssue("punct:orphan_close_quote", "”", pos, pos+len("”"))
	} else if openCurly > closeCurly+1 || (openCurly == closeCurly+1 && !strings.HasPrefix(trimmedNext, "“")) {
		pos := strings.LastIndex(text, "“")
		addIssue("punct:unclosed_quote", "“", pos, pos+len("“"))
	}
}

func scanNotes(
	proj *storage.Project,
	matchers []namedMatcher,
	ctxRunes, maxMatches int,
	rep *ScanReport,
) error {
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return fmt.Errorf("edittools: load bible graph: %w", err)
	}
	for _, note := range bible.ListNotes(g, "") {
		scanPlainFields(ScopeNotes, "note:"+note.ID+":title", note.Title, matchers, ctxRunes, maxMatches, rep)
		scanPlainFields(ScopeNotes, "note:"+note.ID+":body", note.Body, matchers, ctxRunes, maxMatches, rep)
		for _, a := range note.Aliases {
			scanPlainFields(ScopeNotes, "note:"+note.ID+":alias", a, matchers, ctxRunes, maxMatches, rep)
		}
		for _, a := range note.ContextualAliases {
			scanPlainFields(ScopeNotes, "note:"+note.ID+":contextualAlias", a, matchers, ctxRunes, maxMatches, rep)
		}
		if len(note.Fields) > 0 {
			keys := make([]string, 0, len(note.Fields))
			for k := range note.Fields {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				scanPlainFields(
					ScopeNotes,
					"note:"+note.ID+":field."+k,
					note.Fields[k],
					matchers,
					ctxRunes,
					maxMatches,
					rep,
				)
			}
		}
	}
	return nil
}

func scanSheets(
	proj *storage.Project,
	chapters []core.Chapter,
	matchers []namedMatcher,
	ctxRunes, maxMatches int,
	rep *ScanReport,
) error {
	for _, ch := range chapters {
		sheets, err := proj.LoadSceneSheets(ch.ID)
		if err != nil {
			return fmt.Errorf("edittools: load sheets %s: %w", ch.ID, err)
		}
		for _, sh := range sheets {
			fields := []struct {
				name string
				val  string
			}{
				{"title", sh.Title},
				{"synopsis", sh.Synopsis},
				{"pov", sh.POV},
				{"goal", sh.Goal},
				{"conflict", sh.Conflict},
				{"turn", sh.Turn},
				{"change", sh.Change},
				{"causalLink", sh.CausalLink},
			}
			for _, f := range fields {
				scanPlainFields(ScopeSheets, "sheet:"+sh.ID+":"+f.name, f.val, matchers, ctxRunes, maxMatches, rep)
			}
		}
	}
	return nil
}

func scanManifest(
	manifest core.BookManifest,
	matchers []namedMatcher,
	ctxRunes, maxMatches int,
	rep *ScanReport,
) {
	scanMap := func(prefix string, m map[string]string) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			scanPlainFields(ScopeManifest, prefix+":"+k, m[k], matchers, ctxRunes, maxMatches, rep)
		}
	}
	scanPlainFields(ScopeManifest, "manifest:title", manifest.Title, matchers, ctxRunes, maxMatches, rep)
	scanMap("chapterTitle", manifest.ChapterTitles)
	scanMap("chapterNote", manifest.ChapterNotes)
	scanMap("sectionNote", manifest.SectionNotes)
}

func scanPlainFields(
	scope Scope,
	location, text string,
	matchers []namedMatcher,
	ctxRunes, maxMatches int,
	rep *ScanReport,
) {
	if text == "" {
		return
	}
	for _, nm := range matchers {
		for _, sp := range nm.matcher.FindAll(text, 0) {
			recordScanMatch(rep, maxMatches, ScanMatch{
				Scope:    scope,
				Location: location,
				Rule:     nm.label,
				Match:    sp.matched,
				Excerpt:  BuildExcerpt(text, sp.start, sp.end, ctxRunes),
			})
		}
	}
}

func recordScanMatch(rep *ScanReport, maxMatches int, m ScanMatch) {
	rep.TotalMatches++
	rep.RuleCounts[m.Rule]++
	if maxMatches > 0 && len(rep.Matches) >= maxMatches {
		rep.Truncated = true
		return
	}
	rep.Matches = append(rep.Matches, m)
}

func computeWordCountSummary(chapters []core.Chapter, target int) WordCountSummary {
	total := 0
	for _, ch := range chapters {
		total += ch.WordCount
	}
	rows := make([]ChapterWordRow, 0, len(chapters))
	var minRow, maxRow ChapterWordRow
	for i, ch := range chapters {
		share := 0.0
		if total > 0 {
			share = float64(ch.WordCount) * pctMultiplier / float64(total)
		}
		row := ChapterWordRow{
			ChapterNum: ch.Number,
			ChapterID:  ch.ID,
			Title:      ch.Title,
			SceneCount: len(ch.Scenes),
			Words:      ch.WordCount,
			SharePct:   share,
		}
		rows = append(rows, row)
		if i == 0 || row.Words < minRow.Words {
			minRow = row
		}
		if i == 0 || row.Words > maxRow.Words {
			maxRow = row
		}
	}

	mean := 0.0
	stdDev := 0.0
	cvPct := 0.0
	if len(rows) > 0 {
		mean = float64(total) / float64(len(rows))
		if len(rows) >= minChaptersForCV && mean > 0 {
			var sumSq float64
			for _, r := range rows {
				diff := float64(r.Words) - mean
				sumSq += diff * diff
			}
			stdDev = math.Sqrt(sumSq / float64(len(rows)))
			cvPct = stdDev * pctMultiplier / mean
		}
	}
	delta := 0
	if target > 0 {
		delta = total - target
	}
	return WordCountSummary{
		TotalWords:    total,
		TargetWords:   target,
		DeltaToTarget: delta,
		ChapterCount:  len(rows),
		MeanWords:     mean,
		StdDevWords:   stdDev,
		CVPct:         cvPct,
		MinChapter:    minRow,
		MaxChapter:    maxRow,
		Chapters:      rows,
	}
}

func collectChapterOpenings(chapters []core.Chapter) []ChapterOpeningRow {
	rows := make([]ChapterOpeningRow, 0, len(chapters))
	for _, ch := range chapters {
		firstPara, lastPara := "", ""
		for _, sc := range ch.Scenes {
			for _, p := range sc.Paragraphs {
				trimmed := strings.TrimSpace(p.PlainText)
				if trimmed == "" {
					continue
				}
				if firstPara == "" {
					firstPara = trimmed
				}
				lastPara = trimmed
			}
		}
		rows = append(rows, ChapterOpeningRow{
			ChapterNum: ch.Number,
			ChapterID:  ch.ID,
			Title:      ch.Title,
			Opening:    truncateRunes(extractFirstSentence(firstPara), maxOpeningExcerptLen),
			Closing:    truncateRunes(extractLastSentence(lastPara), maxOpeningExcerptLen),
		})
	}
	return rows
}

func extractFirstSentence(para string) string {
	para = strings.Join(strings.Fields(para), " ")
	if para == "" {
		return ""
	}
	loc := sentenceEndRe.FindStringIndex(para)
	if loc == nil {
		return para
	}
	return strings.TrimSpace(para[:loc[1]])
}

func extractLastSentence(para string) string {
	para = strings.Join(strings.Fields(para), " ")
	if para == "" {
		return ""
	}
	locs := sentenceEndRe.FindAllStringIndex(para, -1)
	if len(locs) <= 1 {
		return para
	}
	prevEnd := locs[len(locs)-2][1]
	if prevEnd >= len(para) {
		return para
	}
	return strings.TrimSpace(para[prevEnd:])
}

func truncateRunes(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen-1]) + "…"
}

// FormatScanText formats a ScanReport as scannable terminal text.
func FormatScanText(rep ScanReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Manuscript Scan: matches=%d punctuation=%d\n", rep.TotalMatches, rep.PunctuationCount)
	if len(rep.RuleCounts) > 0 {
		keys := make([]string, 0, len(rep.RuleCounts))
		for k := range rep.RuleCounts {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s=%d", k, rep.RuleCounts[k]))
		}
		fmt.Fprintf(&sb, "Counts: %s\n", strings.Join(parts, " | "))
	}
	if len(rep.Matches) > 0 {
		sb.WriteString("\n## Matches\n")
		for _, m := range rep.Matches {
			fmt.Fprintf(&sb, "- [%s %s] (%s) %q — %s\n", m.Scope, m.Location, m.Rule, m.Match, m.Excerpt)
		}
	}
	if len(rep.PunctuationIssues) > 0 {
		sb.WriteString("\n## Punctuation / Hygiene Issues\n")
		for _, m := range rep.PunctuationIssues {
			fmt.Fprintf(&sb, "- [%s] (%s) %q — %s\n", m.Location, m.Rule, m.Match, m.Excerpt)
		}
	}
	if rep.Truncated {
		sb.WriteString("(output truncated by --max-matches; pass --max-matches -1 for all hits)\n")
	}
	if rep.WordCounts != nil {
		writeWordCountsText(&sb, *rep.WordCounts)
	}
	if len(rep.Openings) > 0 {
		sb.WriteString("\n## Chapter Openings & Closings\n")
		for _, row := range rep.Openings {
			fmt.Fprintf(&sb, "- Ch%02d (%s)\n  Open:  %s\n  Close: %s\n",
				row.ChapterNum, row.Title, row.Opening, row.Closing)
		}
	}
	return sb.String()
}

func writeWordCountsText(sb *strings.Builder, wc WordCountSummary) {
	sb.WriteString("\n## Word Counts\n")
	if wc.TargetWords > 0 {
		fmt.Fprintf(sb, "Total: %d / %d (%+d) | Chapters: %d | Mean: %.0f | CV: %.1f%%\n",
			wc.TotalWords, wc.TargetWords, wc.DeltaToTarget, wc.ChapterCount, wc.MeanWords, wc.CVPct)
	} else {
		fmt.Fprintf(sb, "Total: %d | Chapters: %d | Mean: %.0f | CV: %.1f%%\n",
			wc.TotalWords, wc.ChapterCount, wc.MeanWords, wc.CVPct)
	}
	if wc.ChapterCount > 0 {
		fmt.Fprintf(sb, "Range: min=Ch%02d (%dw) max=Ch%02d (%dw)\n",
			wc.MinChapter.ChapterNum, wc.MinChapter.Words, wc.MaxChapter.ChapterNum, wc.MaxChapter.Words)
	}
	for _, r := range wc.Chapters {
		fmt.Fprintf(sb, "  Ch%02d  %-28s %6dw  (%4.1f%%, %d sc)\n",
			r.ChapterNum, truncateRunes(r.Title, maxWordTitleWidth), r.Words, r.SharePct, r.SceneCount)
	}
}

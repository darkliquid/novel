package forensic

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	defaultMaxHotspots  = 15
	lowSampleWordThresh = 1000
	minParagraphScore   = 2
	maxMatchesPerPara   = 6
)

type preparedPara struct {
	chapterID           string
	chapterIndex        int
	sceneID             string
	sceneNum            int
	paraIdx             int
	raw                 string
	dialogueSpans       []ByteSpan
	narrative           string
	dialogue            string
	rawWordCount        int
	narrativeTokens     []WordToken
	mentions            []linker.Mention
	hasCharacterMention bool
	charSpans           []ByteSpan
}

type preparedScene struct {
	chapterID    string
	chapterIndex int
	sceneID      string
	sceneNum     int
	sceneInChap  int
	title        string
	wordCount    int
	sheet        *core.SceneSheet
	povEntityID  string
	povName      string
	paras        []preparedPara
}

type preparedChapter struct {
	id        string
	title     string
	index     int
	wordCount int
	scenes    []preparedScene
}

type preparedManuscript struct {
	title      string
	chapters   []preparedChapter
	rawChaps   []core.Chapter
	totalWords int
	sceneCount int
	graph      *bible.Graph
	gazetteer  *linker.Gazetteer
}

type exemptionTracker struct {
	exemption SceneExemption
	ruleSet   map[string]bool
	allRules  bool
	byScene   map[string]*ExemptedRecord
}

type exemptionIndex struct {
	trackers []*exemptionTracker
}

func newExemptionIndex(exemptions []SceneExemption) *exemptionIndex {
	idx := &exemptionIndex{trackers: make([]*exemptionTracker, 0, len(exemptions))}
	for _, ex := range exemptions {
		t := &exemptionTracker{
			exemption: ex,
			ruleSet:   make(map[string]bool, len(ex.Rules)),
			byScene:   make(map[string]*ExemptedRecord),
		}
		for _, rid := range ex.Rules {
			clean := strings.TrimSpace(rid)
			if clean == "*" || strings.EqualFold(clean, "all") {
				t.allRules = true
			} else if clean != "" {
				t.ruleSet[clean] = true
			}
		}
		idx.trackers = append(idx.trackers, t)
	}
	return idx
}

func (e *exemptionIndex) match(sc *preparedScene, ruleID string) (int, bool) {
	for i, t := range e.trackers {
		if !t.allRules && !t.ruleSet[ruleID] {
			continue
		}
		if sceneMatchesSelector(sc, t.exemption.Scene) {
			return i, true
		}
	}
	return -1, false
}

func (e *exemptionIndex) recordHits(trackerIdx int, sc *preparedScene, count int) {
	if trackerIdx < 0 || trackerIdx >= len(e.trackers) || count <= 0 {
		return
	}
	t := e.trackers[trackerIdx]
	rec, ok := t.byScene[sc.sceneID]
	if !ok {
		rec = &ExemptedRecord{
			SceneID:  sc.sceneID,
			SceneNum: sc.sceneNum,
			Rules:    slices.Clone(t.exemption.Rules),
			Reason:   t.exemption.Reason,
		}
		t.byScene[sc.sceneID] = rec
	}
	rec.HitCount += count
}

func (e *exemptionIndex) records() []ExemptedRecord {
	var out []ExemptedRecord
	for _, t := range e.trackers {
		for _, rec := range t.byScene {
			out = append(out, *rec)
		}
	}
	slices.SortFunc(out, func(a, b ExemptedRecord) int {
		if a.SceneNum != b.SceneNum {
			return a.SceneNum - b.SceneNum
		}
		return strings.Compare(a.SceneID, b.SceneID)
	})
	return out
}

func sceneMatchesSelector(sc *preparedScene, selector string) bool {
	sel := strings.TrimSpace(selector)
	if sel == "" {
		return false
	}
	if sel == "*" || strings.EqualFold(sel, "all") {
		return true
	}
	if strings.EqualFold(sel, sc.sceneID) {
		return true
	}
	if n, err := strconv.Atoi(sel); err == nil && n == sc.sceneNum {
		return true
	}
	if chStr, scStr, ok := strings.Cut(sel, "."); ok {
		chN, err1 := strconv.Atoi(chStr)
		scN, err2 := strconv.Atoi(scStr)
		if err1 == nil && err2 == nil && chN == sc.chapterIndex && scN == sc.sceneInChap {
			return true
		}
	}
	return false
}

// AnalyzeProject loads all chapters, scene sheets, Story Bible graph, and rule pack
// from a novel project on disk and runs the full deterministic forensic audit.
func AnalyzeProject(proj *storage.Project, opts Options) (Report, error) {
	projectLang := ""
	if proj.Manifest.Novel != nil {
		projectLang = proj.Manifest.Novel.EPUB.Language
	}
	if projectLang == "" {
		projectLang = proj.Config.EPUB.Language
	}

	pack, err := LoadRulePack(proj.Root, opts.Lang, projectLang, opts.RulesPath)
	if err != nil {
		return Report{}, err
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return Report{}, fmt.Errorf("forensic: load chapters: %w", err)
	}
	sheetsByChap := make(map[string][]core.SceneSheet, len(chapters))
	for _, ch := range chapters {
		if sheets, sErr := proj.LoadSceneSheets(ch.ID); sErr == nil && len(sheets) > 0 {
			sheetsByChap[ch.ID] = sheets
		}
	}
	g, _ := bible.LoadGraph(proj)

	return AnalyzeManuscript(ManuscriptInput{
		Title:       proj.Manifest.Title,
		Language:    pack.Pack.Language,
		Chapters:    chapters,
		SceneSheets: sheetsByChap,
		Graph:       g,
	}, pack, opts)
}

// AnalyzeManuscript runs the deterministic forensic audit against an in-memory manuscript
// and a compiled RulePack.
func AnalyzeManuscript(input ManuscriptInput, pack *CompiledPack, opts Options) (Report, error) {
	selectedRules, err := resolveSelectedRules(pack, opts.RuleFilter)
	if err != nil {
		return Report{}, err
	}
	maxHotspots := opts.MaxHotspots
	if maxHotspots <= 0 {
		maxHotspots = defaultMaxHotspots
	}
	maxExamples := defaultMaxExamples
	if len(opts.RuleFilter) > 0 {
		maxExamples = filteredMaxExamples
	}

	ms := prepareManuscript(input, pack)
	exempt := newExemptionIndex(pack.Pack.ExemptScenes)

	rep := Report{
		ProjectTitle:      ms.title,
		Language:          pack.Pack.Language,
		Stemmer:           pack.Normalizer.Name(),
		WordCount:         ms.totalWords,
		ChapterCount:      len(ms.chapters),
		SceneCount:        ms.sceneCount,
		LowSampleWarning:  ms.totalWords > 0 && ms.totalWords < lowSampleWordThresh,
		SemanticChecklist: slices.Clone(pack.Pack.SemanticChecklist),
	}

	if ms.totalWords == 0 {
		rep.Verdict = VerdictSkipped
		rep.Hygiene = computeHygieneSummary(ms)
		if opts.IncludeDossiers {
			d := buildDossiers(pack, ms)
			rep.Dossiers = &d
		}
		return rep, nil
	}

	var allHits []Hit
	ruleWeights := make(map[string]int, len(selectedRules))
	metrics := make([]MetricResult, 0, len(selectedRules))
	for _, rule := range selectedRules {
		if !rule.Def.IsEnabled() {
			continue
		}
		ruleWeights[rule.Def.ID] = rule.Weight
		mRes, hits := evaluateRule(pack, rule, ms, exempt, maxExamples)
		metrics = append(metrics, mRes)
		if rule.Def.Kind != KindMetric {
			allHits = append(allHits, hits...)
		}
	}

	rep.Metrics = metrics
	rep.SceneHotspots, rep.ParagraphHotspots = rankHotspots(ms, allHits, ruleWeights, maxHotspots)
	rep.ExemptedHits = exempt.records()
	rep.Hygiene = computeHygieneSummary(ms)

	var dossiers *Dossiers
	if opts.IncludeDossiers {
		d := buildDossiers(pack, ms)
		dossiers = &d
		rep.Dossiers = dossiers
	}

	finalizeVerdict(&rep, dossiers)
	return rep, nil
}

// ShouldFailExit reports whether a CLI gate with failOn mode should exit non-zero for verdict.
func ShouldFailExit(verdict Verdict, failOn FailOnMode) bool {
	switch failOn {
	case FailOnFail:
		return verdict == VerdictFail
	case FailOnWarn:
		return verdict == VerdictFail || verdict == VerdictWarn
	case FailOnNone:
		return false
	default:
		return false
	}
}

// ParseFailOnMode validates a --fail-on CLI flag value.
func ParseFailOnMode(raw string) (FailOnMode, error) {
	switch FailOnMode(strings.ToLower(strings.TrimSpace(raw))) {
	case "", FailOnNone:
		return FailOnNone, nil
	case FailOnFail:
		return FailOnFail, nil
	case FailOnWarn:
		return FailOnWarn, nil
	default:
		return "", fmt.Errorf("forensic: invalid --fail-on mode %q (valid: none, fail, warn)", raw)
	}
}

func resolveSelectedRules(pack *CompiledPack, filter []string) ([]CompiledRule, error) {
	if len(filter) == 0 {
		return pack.Rules, nil
	}
	var selected []CompiledRule
	seen := make(map[string]bool, len(filter))
	for _, raw := range filter {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		idx, ok := pack.RuleByID[id]
		if !ok {
			ids := make([]string, 0, len(pack.Rules))
			for _, r := range pack.Rules {
				ids = append(ids, r.Def.ID)
			}
			return nil, fmt.Errorf("forensic: unknown rule id %q (available: %s)", id, strings.Join(ids, ", "))
		}
		seen[id] = true
		selected = append(selected, pack.Rules[idx])
	}
	return selected, nil
}

func prepareManuscript(input ManuscriptInput, pack *CompiledPack) *preparedManuscript {
	var gz *linker.Gazetteer
	if input.Graph != nil && len(input.Graph.Notes) > 0 {
		gz = linker.NewGazetteer(input.Graph)
	}
	ms := &preparedManuscript{
		title:     input.Title,
		chapters:  make([]preparedChapter, 0, len(input.Chapters)),
		rawChaps:  input.Chapters,
		graph:     input.Graph,
		gazetteer: gz,
	}

	globalScene := 0
	for chIdx, ch := range input.Chapters {
		sheetMap := indexSceneSheets(input.SceneSheets[ch.ID])
		pch := preparedChapter{
			id:     ch.ID,
			title:  ch.Title,
			index:  chIdx + 1,
			scenes: make([]preparedScene, 0, len(ch.Scenes)),
		}
		for scPos, sc := range ch.Scenes {
			globalScene++
			scNum := sc.GlobalNum
			if scNum <= 0 {
				scNum = globalScene
			}
			scInChap := sc.SceneInChap
			if scInChap <= 0 {
				scInChap = scPos + 1
			}
			sh := sheetMap[scInChap]
			psc := prepareScene(ch.ID, chIdx+1, sc, scNum, scInChap, sh, input.Graph, gz, pack)
			pch.wordCount += psc.wordCount
			ms.totalWords += psc.wordCount
			ms.sceneCount++
			pch.scenes = append(pch.scenes, psc)
		}
		ms.chapters = append(ms.chapters, pch)
	}
	return ms
}

func prepareScene(
	chID string,
	chIndex int,
	sc core.Scene,
	scNum, scInChap int,
	sh *core.SceneSheet,
	g *bible.Graph,
	gz *linker.Gazetteer,
	pack *CompiledPack,
) preparedScene {
	title := sc.Title
	if title == "" {
		title = fmt.Sprintf("Scene %d", scNum)
	}
	psc := preparedScene{
		chapterID:    chID,
		chapterIndex: chIndex,
		sceneID:      sc.ID,
		sceneNum:     scNum,
		sceneInChap:  scInChap,
		title:        title,
		sheet:        sh,
		paras:        make([]preparedPara, 0, len(sc.Paragraphs)),
	}
	castIDs, povID, povName := resolveSceneCastAndPOV(sh, g)
	psc.povEntityID = povID
	psc.povName = povName

	paras := sc.Paragraphs
	if len(paras) == 0 && strings.TrimSpace(sc.PlainText) != "" {
		paras = synthesizeParagraphs(sc.PlainText)
	}
	for pIdx, p := range paras {
		plain := strings.TrimSpace(p.PlainText)
		if plain == "" {
			continue
		}
		pp := prepareParagraph(chID, chIndex, sc.ID, scNum, pIdx, p, castIDs, gz, pack)
		psc.wordCount += pp.rawWordCount
		psc.paras = append(psc.paras, pp)
	}
	return psc
}

func resolveSceneCastAndPOV(sh *core.SceneSheet, g *bible.Graph) ([]string, string, string) {
	if sh == nil {
		return nil, "", ""
	}
	castIDs := slices.Clone(sh.CastIDs)
	if sh.POV == "" {
		return castIDs, "", ""
	}
	castIDs = append(castIDs, sh.POV)
	if g != nil {
		if n, ok := bible.ResolveNote(g, sh.POV); ok {
			return castIDs, n.ID, n.Title
		}
	}
	return castIDs, "", sh.POV
}

func prepareParagraph(
	chID string,
	chIndex int,
	scID string,
	scNum, pIdx int,
	p core.Paragraph,
	castIDs []string,
	gz *linker.Gazetteer,
	pack *CompiledPack,
) preparedPara {
	raw := p.PlainText
	dSpans := pack.Segmenter.FindDialogueSpans(raw)
	narr := pack.Segmenter.MaskDialogueKeepOffsets(raw, dSpans)
	dial := pack.Segmenter.ExtractDialogueKeepOffsets(raw, dSpans)
	narrToks := pack.Segmenter.Tokenize(narr)

	var mentions []linker.Mention
	var charSpans []ByteSpan
	hasChar := false
	if gz != nil {
		mentions = gz.ScanParagraph(p, castIDs)
		for _, m := range mentions {
			if m.NoteType == core.NoteTypeCharacter {
				hasChar = true
				charSpans = append(charSpans, ByteSpan{Start: m.StartByte, End: m.EndByte})
			}
		}
	}

	return preparedPara{
		chapterID:           chID,
		chapterIndex:        chIndex,
		sceneID:             scID,
		sceneNum:            scNum,
		paraIdx:             pIdx,
		raw:                 raw,
		dialogueSpans:       dSpans,
		narrative:           narr,
		dialogue:            dial,
		rawWordCount:        pack.Segmenter.CountWords(raw),
		narrativeTokens:     narrToks,
		mentions:            mentions,
		hasCharacterMention: hasChar,
		charSpans:           charSpans,
	}
}

func synthesizeParagraphs(plain string) []core.Paragraph {
	parts := strings.Split(strings.ReplaceAll(plain, "\r\n", "\n"), "\n\n")
	out := make([]core.Paragraph, 0, len(parts))
	for i, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, core.Paragraph{Index: i, PlainText: trimmed})
		}
	}
	return out
}

func indexSceneSheets(sheets []core.SceneSheet) map[int]*core.SceneSheet {
	if len(sheets) == 0 {
		return nil
	}
	m := make(map[int]*core.SceneSheet, len(sheets))
	for i := range sheets {
		sh := sheets[i]
		m[sh.SceneInChap] = &sh
	}
	return m
}

type paraHotspotKey struct {
	sceneID string
	paraIdx int
}

type paraHotspotAcc struct {
	hotspot ParagraphHotspot
	ruleSet map[string]bool
}

func rankHotspots(
	ms *preparedManuscript,
	hits []Hit,
	weights map[string]int,
	limit int,
) ([]SceneHotspot, []ParagraphHotspot) {
	if len(hits) == 0 {
		return nil, nil
	}
	sceneMeta := indexPreparedScenes(ms)
	sceneAcc := make(map[string]*SceneHotspot)
	paraMap := make(map[paraHotspotKey]*paraHotspotAcc)

	for _, h := range hits {
		w := max(weights[h.RuleID], defaultRuleWeight)
		accumulateSceneHotspot(sceneAcc, sceneMeta, h, w)
		accumulateParaHotspot(paraMap, h, w)
	}
	return finalizeSceneHotspots(sceneAcc, limit), finalizeParaHotspots(paraMap, limit)
}

func indexPreparedScenes(ms *preparedManuscript) map[string]*preparedScene {
	sceneMeta := make(map[string]*preparedScene, ms.sceneCount)
	for chIdx := range ms.chapters {
		for scIdx := range ms.chapters[chIdx].scenes {
			sc := &ms.chapters[chIdx].scenes[scIdx]
			sceneMeta[sc.sceneID] = sc
		}
	}
	return sceneMeta
}

func accumulateSceneHotspot(
	sceneAcc map[string]*SceneHotspot,
	sceneMeta map[string]*preparedScene,
	h Hit,
	weight int,
) {
	sa, ok := sceneAcc[h.SceneID]
	if !ok {
		title, wc := "", 0
		if sc := sceneMeta[h.SceneID]; sc != nil {
			title, wc = sc.title, sc.wordCount
		}
		sa = &SceneHotspot{
			ChapterID:    h.ChapterID,
			ChapterIndex: h.ChapterIndex,
			SceneID:      h.SceneID,
			SceneNum:     h.SceneNum,
			SceneTitle:   title,
			WordCount:    wc,
			RuleCounts:   make(map[string]int),
		}
		sceneAcc[h.SceneID] = sa
	}
	sa.Score += weight
	sa.RuleCounts[h.RuleID]++
}

func accumulateParaHotspot(paraMap map[paraHotspotKey]*paraHotspotAcc, h Hit, weight int) {
	pk := paraHotspotKey{sceneID: h.SceneID, paraIdx: h.ParaIdx}
	pa, ok := paraMap[pk]
	if !ok {
		pa = &paraHotspotAcc{
			hotspot: ParagraphHotspot{
				ChapterID:    h.ChapterID,
				ChapterIndex: h.ChapterIndex,
				SceneID:      h.SceneID,
				SceneNum:     h.SceneNum,
				ParaIdx:      h.ParaIdx,
				Excerpt:      h.Excerpt,
			},
			ruleSet: make(map[string]bool),
		}
		paraMap[pk] = pa
	}
	pa.hotspot.Score += weight
	if !pa.ruleSet[h.RuleID] {
		pa.ruleSet[h.RuleID] = true
		pa.hotspot.Rules = append(pa.hotspot.Rules, h.RuleID)
	}
	if len(pa.hotspot.Matches) < maxMatchesPerPara && h.Match != "" {
		pa.hotspot.Matches = append(pa.hotspot.Matches, h.Match)
	}
}

func finalizeSceneHotspots(sceneAcc map[string]*SceneHotspot, limit int) []SceneHotspot {
	scenes := make([]SceneHotspot, 0, len(sceneAcc))
	for _, sa := range sceneAcc {
		if sa.WordCount > 0 {
			sa.DensityPer1K = round2(float64(sa.Score) * per1KScale / float64(sa.WordCount))
		}
		scenes = append(scenes, *sa)
	}
	slices.SortFunc(scenes, func(a, b SceneHotspot) int {
		if b.DensityPer1K != a.DensityPer1K {
			if b.DensityPer1K > a.DensityPer1K {
				return 1
			}
			return -1
		}
		if b.Score != a.Score {
			return b.Score - a.Score
		}
		return a.SceneNum - b.SceneNum
	})
	if len(scenes) > limit {
		return scenes[:limit]
	}
	return scenes
}

func finalizeParaHotspots(paraMap map[paraHotspotKey]*paraHotspotAcc, limit int) []ParagraphHotspot {
	paras := make([]ParagraphHotspot, 0, len(paraMap))
	for _, pa := range paraMap {
		if pa.hotspot.Score < minParagraphScore {
			continue
		}
		slices.Sort(pa.hotspot.Rules)
		paras = append(paras, pa.hotspot)
	}
	slices.SortFunc(paras, func(a, b ParagraphHotspot) int {
		if b.Score != a.Score {
			return b.Score - a.Score
		}
		if a.SceneNum != b.SceneNum {
			return a.SceneNum - b.SceneNum
		}
		return a.ParaIdx - b.ParaIdx
	})
	if len(paras) > limit {
		return paras[:limit]
	}
	return paras
}

func finalizeVerdict(rep *Report, dossiers *Dossiers) {
	failCnt, warnCnt, passCnt, skipCnt := 0, 0, 0, 0
	var reasons []string
	for _, m := range rep.Metrics {
		switch m.Status {
		case VerdictFail:
			failCnt++
			reasons = append(
				reasons,
				fmt.Sprintf("metric %s failed (%.2f vs ceiling %.2f)", m.ID, m.Observed, m.Ceiling),
			)
		case VerdictWarn:
			warnCnt++
		case VerdictPass:
			passCnt++
		case VerdictSkipped:
			skipCnt++
		}
	}
	rep.FailingCount = failCnt
	rep.WarningCount = warnCnt
	rep.PassingCount = passCnt
	rep.SkippedCount = skipCnt

	hasFail := failCnt > 0
	hasWarn := warnCnt > 0

	if dossiers != nil {
		if dossiers.OpeningsClosings.WeatherExceedsLimit {
			hasFail = true
			reasons = append(reasons, fmt.Sprintf(
				"weather/atmosphere chapter openings %.1f%% exceed %.0f%% ceiling",
				dossiers.OpeningsClosings.WeatherOpeningPct,
				dossiers.OpeningsClosings.MaxWeatherSharePct,
			))
		}
		switch dossiers.Weather.MonocultureStatus {
		case VerdictFail:
			hasFail = true
			reasons = append(reasons, fmt.Sprintf(
				"weather monoculture: %.1f%% of chapters contain wet weather",
				dossiers.Weather.WetChapterSharePct,
			))
		case VerdictWarn:
			hasWarn = true
			reasons = append(reasons, fmt.Sprintf(
				"weather monoculture warning: %.1f%% of chapters contain wet weather",
				dossiers.Weather.WetChapterSharePct,
			))
		case VerdictPass, VerdictSkipped:
		}
	}

	if !rep.Hygiene.Passed {
		hasFail = true
		reasons = append(reasons, rep.Hygiene.BlockingReasons...)
	}

	rep.GateReasons = reasons
	switch {
	case hasFail:
		rep.Verdict = VerdictFail
	case hasWarn:
		rep.Verdict = VerdictWarn
	default:
		rep.Verdict = VerdictPass
	}
}

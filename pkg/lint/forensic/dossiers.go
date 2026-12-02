package forensic

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	minChaptersForShareGate = 4
	minNGramSpikeCount      = 3
	topNGramLimit           = 30
	maxLocationsPerSpike    = 5
	minTokensForBigram      = 2
	minChaptersForMidBook   = 2
	minBigramTokenRunes     = 2
	minAutoMotifRunes       = 6
	minAutoMotifChapters    = 4
	minAutoMotifTotalCount  = 5
	maxAutoMotifs           = 20
	midBookQuarterDivisor   = 4
	weatherDominanceFactor  = 2
	maxDryWeatherLeaks      = 2
	povLookaheadTokens      = 3
	maxTimelineEntries      = 200
	defaultAuditMinMentions = 3
	classOther              = "other"
	classActionOther        = "action_other"
	classWeatherAtmos       = "weather_atmosphere"
	classDialogue           = "dialogue"
	classThought            = "thought"
	weatherWet              = "wet"
	weatherDry              = "dry"
	weatherMixed            = "mixed"
	weatherNone             = "none"
)

func buildDossiers(pack *CompiledPack, ms *preparedManuscript) Dossiers {
	return Dossiers{
		OpeningsClosings: buildOpeningsClosingsDossier(pack, ms),
		Weather:          buildWeatherDossier(pack, ms),
		NGrams:           buildNGramsDossier(pack, ms),
		Motifs:           buildMotifsDossier(pack, ms),
		POVHeadHops:      buildPOVHeadHops(pack, ms),
		Timeline:         buildTimelineDossier(pack, ms),
	}
}

func buildOpeningsClosingsDossier(pack *CompiledPack, ms *preparedManuscript) OpeningsClosingsDossier {
	maxWeatherPct := pack.Pack.Dossiers.Openers.MaxWeatherSharePct
	out := OpeningsClosingsDossier{MaxWeatherSharePct: maxWeatherPct}
	if len(ms.chapters) == 0 {
		return out
	}

	bookends := make([]ChapterBookend, 0, len(ms.chapters))
	weatherOpenings := 0

	for chIdx := range ms.chapters {
		ch := &ms.chapters[chIdx]
		firstP, lastP, ok := firstAndLastParagraph(ch)
		if !ok {
			continue
		}
		openSents := pack.Segmenter.SplitSentences(firstP.raw)
		closeSents := pack.Segmenter.SplitSentences(lastP.raw)
		openSent := firstP.raw
		if len(openSents) > 0 {
			openSent = openSents[0]
		}
		closeSent := lastP.raw
		if len(closeSents) > 0 {
			closeSent = closeSents[len(closeSents)-1]
		}

		openClass := classifyOpeningSentence(pack, openSent)
		closeClass := classifyClosingParagraph(pack, lastP.raw)
		if openClass == classWeatherAtmos {
			weatherOpenings++
		}
		bookends = append(bookends, ChapterBookend{
			ChapterID:       ch.id,
			ChapterIndex:    ch.index,
			ChapterTitle:    ch.title,
			OpeningSentence: TruncateExcerpt(openSent, defaultExcerptRunes),
			OpeningClass:    openClass,
			ClosingSentence: TruncateExcerpt(closeSent, defaultExcerptRunes),
			ClosingClass:    closeClass,
		})
	}

	out.Chapters = bookends
	out.WeatherOpeningCount = weatherOpenings
	if len(bookends) > 0 {
		out.WeatherOpeningPct = round2(float64(weatherOpenings) * pctScale / float64(len(bookends)))
		out.WeatherExceedsLimit = len(bookends) >= minChaptersForShareGate && out.WeatherOpeningPct > maxWeatherPct
	}
	for i := 1; i < len(bookends); i++ {
		prev, cur := bookends[i-1], bookends[i]
		if cur.OpeningClass != classActionOther && cur.OpeningClass == prev.OpeningClass {
			out.AdjacentRepeats = append(out.AdjacentRepeats, AdjacentRepeat{
				Position:    "opening",
				Class:       cur.OpeningClass,
				FromChapter: prev.ChapterIndex,
				ToChapter:   cur.ChapterIndex,
			})
		}
		if cur.ClosingClass != classOther && cur.ClosingClass == prev.ClosingClass {
			out.AdjacentRepeats = append(out.AdjacentRepeats, AdjacentRepeat{
				Position:    "closing",
				Class:       cur.ClosingClass,
				FromChapter: prev.ChapterIndex,
				ToChapter:   cur.ChapterIndex,
			})
		}
	}
	return out
}

func firstAndLastParagraph(ch *preparedChapter) (*preparedPara, *preparedPara, bool) {
	var first, last *preparedPara
	for scIdx := range ch.scenes {
		sc := &ch.scenes[scIdx]
		for pIdx := range sc.paras {
			p := &sc.paras[pIdx]
			if first == nil {
				first = p
			}
			last = p
		}
	}
	return first, last, first != nil
}

func classifyOpeningSentence(pack *CompiledPack, sent string) string {
	if pack.Segmenter.StartsWithQuote(sent) {
		return classDialogue
	}
	tokens := pack.Segmenter.Tokenize(sent)
	for _, tok := range tokens {
		if pack.Dossiers.OpenerWeather[pack.Normalizer.Stem(tok.Lower)] {
			return classWeatherAtmos
		}
	}
	for _, tok := range tokens {
		if pack.Dossiers.OpenerThought[tok.Lower] {
			return classThought
		}
	}
	return classActionOther
}

func classifyClosingParagraph(pack *CompiledPack, para string) string {
	for _, tpl := range pack.Dossiers.CloserTemplates {
		if tpl.Re.MatchString(para) {
			return tpl.Name
		}
	}
	return classOther
}

func buildWeatherDossier(pack *CompiledPack, ms *preparedManuscript) WeatherDossier {
	out := WeatherDossier{MonocultureStatus: VerdictSkipped}
	if len(ms.chapters) == 0 {
		return out
	}

	wetChapters := 0
	dryContrastChapters := 0
	chapters := make([]ChapterWeather, 0, len(ms.chapters))

	for chIdx := range ms.chapters {
		ch := &ms.chapters[chIdx]
		cw := analyzeChapterWeather(pack, ch)
		switch cw.Classification {
		case weatherWet, weatherMixed:
			wetChapters++
		case weatherDry, weatherNone:
			dryContrastChapters++
		}
		out.TotalWetLeakCandidate += len(cw.LeakCandidates)
		chapters = append(chapters, cw)
	}

	out.Chapters = chapters
	out.WetChapterSharePct = round2(float64(wetChapters) * pctScale / float64(len(chapters)))
	out.DryContrastSharePct = round2(float64(dryContrastChapters) * pctScale / float64(len(chapters)))

	if len(chapters) >= minChaptersForShareGate {
		cfg := pack.Pack.Dossiers.Weather
		switch {
		case out.WetChapterSharePct > cfg.FailWetChapterSharePct:
			out.MonocultureStatus = VerdictFail
		case out.WetChapterSharePct > cfg.WarnWetChapterSharePct:
			out.MonocultureStatus = VerdictWarn
		default:
			out.MonocultureStatus = VerdictPass
		}
	}
	return out
}

func analyzeChapterWeather(pack *CompiledPack, ch *preparedChapter) ChapterWeather {
	wetCnt, dryCnt := 0, 0
	var wetHits []WeatherLeak

	for scIdx := range ch.scenes {
		sc := &ch.scenes[scIdx]
		for pIdx := range sc.paras {
			p := &sc.paras[pIdx]
			for _, tok := range p.narrativeTokens {
				st := pack.Normalizer.Stem(tok.Lower)
				if pack.Dossiers.WetStems[st] {
					wetCnt++
					wetHits = append(wetHits, WeatherLeak{
						ChapterID: p.chapterID,
						SceneNum:  p.sceneNum,
						ParaIdx:   p.paraIdx,
						Match:     tok.Text,
						Excerpt:   TruncateExcerpt(p.raw, defaultExcerptRunes),
					})
				}
				if pack.Dossiers.DryStems[st] {
					dryCnt++
				}
			}
		}
	}

	cls := classifyChapterWeather(wetCnt, dryCnt)
	var leaks []WeatherLeak
	if cls == weatherDry && wetCnt > 0 && wetCnt <= maxDryWeatherLeaks {
		leaks = wetHits
	}
	return ChapterWeather{
		ChapterID:      ch.id,
		ChapterIndex:   ch.index,
		ChapterTitle:   ch.title,
		WetCount:       wetCnt,
		DryCount:       dryCnt,
		Classification: cls,
		LeakCandidates: leaks,
	}
}

func classifyChapterWeather(wetCnt, dryCnt int) string {
	switch {
	case wetCnt == 0 && dryCnt == 0:
		return weatherNone
	case wetCnt > 0 && dryCnt == 0:
		return weatherWet
	case dryCnt > 0 && wetCnt == 0:
		return weatherDry
	case wetCnt >= dryCnt*weatherDominanceFactor:
		return weatherWet
	case dryCnt >= wetCnt*weatherDominanceFactor:
		return weatherDry
	default:
		return weatherMixed
	}
}

type ngramAcc struct {
	count    int
	chapters map[int]bool
	locs     []string
}

func buildNGramsDossier(pack *CompiledPack, ms *preparedManuscript) NGramsDossier {
	bigrams := make(map[string]*ngramAcc)
	trigrams := make(map[string]*ngramAcc)
	echoes := make(map[string]*ngramAcc)

	for chIdx := range ms.chapters {
		ch := &ms.chapters[chIdx]
		for scIdx := range ch.scenes {
			sc := &ch.scenes[scIdx]
			loc := fmt.Sprintf("ch%d:sc%d", ch.index, sc.sceneNum)
			for pIdx := range sc.paras {
				p := &sc.paras[pIdx]
				collectParagraphNGrams(pack, p, ch.index, loc, bigrams, trigrams)
				collectParagraphEchoes(pack.Dossiers.EchoPhrases, p.narrative, ch.index, loc, echoes)
			}
		}
	}

	return NGramsDossier{
		TopBigrams:        rankNGramSpikes(bigrams, minNGramSpikeCount, topNGramLimit),
		TopTrigrams:       rankNGramSpikes(trigrams, minNGramSpikeCount, topNGramLimit),
		EchoWatchlistHits: rankNGramSpikes(echoes, 1, topNGramLimit),
	}
}

func collectParagraphNGrams(
	pack *CompiledPack,
	p *preparedPara,
	chIndex int,
	loc string,
	bigrams, trigrams map[string]*ngramAcc,
) {
	if len(p.narrativeTokens) < minTokensForBigram {
		return
	}
	entitySpans := make([]ByteSpan, 0, len(p.mentions))
	for _, m := range p.mentions {
		entitySpans = append(entitySpans, ByteSpan{Start: m.StartByte, End: m.EndByte})
	}
	words := make([]string, len(p.narrativeTokens))
	for i, tok := range p.narrativeTokens {
		if tokenOverlapsAny(tok.StartByte, tok.EndByte, entitySpans) {
			words[i] = ""
			continue
		}
		words[i] = tok.Lower
	}

	for i := range len(words) - 1 {
		w1, w2 := words[i], words[i+1]
		if w1 == "" || w2 == "" {
			continue
		}
		if utf8.RuneCountInString(w1) < minBigramTokenRunes || utf8.RuneCountInString(w2) < minBigramTokenRunes {
			continue
		}
		if !pack.Stopwords[w1] || !pack.Stopwords[w2] {
			recordNGram(bigrams, w1+" "+w2, chIndex, loc)
		}
		if i+2 < len(words) && words[i+2] != "" {
			w3 := words[i+2]
			if !pack.Stopwords[w1] || !pack.Stopwords[w2] || !pack.Stopwords[w3] {
				recordNGram(trigrams, w1+" "+w2+" "+w3, chIndex, loc)
			}
		}
	}
}

func collectParagraphEchoes(
	phrases []string,
	narrative string,
	chIndex int,
	loc string,
	acc map[string]*ngramAcc,
) {
	if len(phrases) == 0 || strings.TrimSpace(narrative) == "" {
		return
	}
	lower := strings.ToLower(narrative)
	for _, phrase := range phrases {
		offset := 0
		for {
			idx := strings.Index(lower[offset:], phrase)
			if idx < 0 {
				break
			}
			recordNGram(acc, phrase, chIndex, loc)
			offset += idx + len(phrase)
		}
	}
}

func recordNGram(m map[string]*ngramAcc, phrase string, chIndex int, loc string) {
	a, ok := m[phrase]
	if !ok {
		a = &ngramAcc{chapters: make(map[int]bool)}
		m[phrase] = a
	}
	a.count++
	a.chapters[chIndex] = true
	if len(a.locs) < maxLocationsPerSpike && !slices.Contains(a.locs, loc) {
		a.locs = append(a.locs, loc)
	}
}

func rankNGramSpikes(m map[string]*ngramAcc, minCount, limit int) []NGramSpike {
	var out []NGramSpike
	for phrase, a := range m {
		if a.count < minCount {
			continue
		}
		out = append(out, NGramSpike{
			Phrase:       phrase,
			Count:        a.count,
			ChapterCount: len(a.chapters),
			Locations:    a.locs,
		})
	}
	slices.SortFunc(out, func(a, b NGramSpike) int {
		if b.Count != a.Count {
			return b.Count - a.Count
		}
		if b.ChapterCount != a.ChapterCount {
			return b.ChapterCount - a.ChapterCount
		}
		return strings.Compare(a.Phrase, b.Phrase)
	})
	if len(out) > limit {
		return out[:limit]
	}
	return out
}

type motifAcc struct {
	entry         MotifEntry
	chapterCounts map[int]int
}

func buildMotifsDossier(pack *CompiledPack, ms *preparedManuscript) MotifsDossier {
	totalCh := len(ms.chapters)
	midStart, midEnd := midBookBounds(totalCh)

	bibleAcc := make(map[string]*motifAcc)
	customAcc := make(map[string]*motifAcc)
	autoAcc := make(map[string]*motifAcc)
	autoSurfaces := make(map[string]map[string]int)

	customPatterns := make([]string, 0, len(pack.Pack.ExtraMotifs))
	for _, m := range pack.Pack.ExtraMotifs {
		if cm := strings.ToLower(strings.TrimSpace(m)); cm != "" {
			customPatterns = append(customPatterns, cm)
		}
	}

	for chIdx := range ms.chapters {
		ch := &ms.chapters[chIdx]
		isMid := ch.index >= midStart && ch.index <= midEnd
		for scIdx := range ch.scenes {
			sc := &ch.scenes[scIdx]
			for pIdx := range sc.paras {
				p := &sc.paras[pIdx]
				collectBibleMotifs(p, ch.index, isMid, bibleAcc)
				collectCustomMotifs(customPatterns, p, ch.index, isMid, customAcc)
				collectAutoMotifLemmas(pack, p, ch.index, isMid, autoAcc, autoSurfaces)
			}
		}
	}

	minAutoCh := min(minAutoMotifChapters, max(totalCh, 1))
	return MotifsDossier{
		BibleMotifs:  finalizeMotifEntries(bibleAcc, 1, 1, maxAutoMotifs),
		CustomMotifs: finalizeMotifEntries(customAcc, 1, 1, maxAutoMotifs),
		AutoLemmas:   finalizeAutoMotifs(autoAcc, autoSurfaces, minAutoCh, minAutoMotifTotalCount, maxAutoMotifs),
	}
}

func midBookBounds(totalChapters int) (int, int) {
	if totalChapters <= minChaptersForMidBook {
		return 1, max(totalChapters, 1)
	}
	pad := max(1, totalChapters/midBookQuarterDivisor)
	lo := pad + 1
	hi := totalChapters - pad
	if lo > hi {
		return 1, totalChapters
	}
	return lo, hi
}

func collectBibleMotifs(p *preparedPara, chIndex int, isMid bool, acc map[string]*motifAcc) {
	for _, m := range p.mentions {
		switch m.NoteType {
		case core.NoteTypeObject, core.NoteTypeRule, core.NoteTypeTheme, core.NoteTypeSecret:
		default:
			continue
		}
		ent := ensureMotifAcc(acc, m.EntityID, m.Title, "bible", m.NoteType, m.EntityID)
		recordMotifHit(ent, chIndex, p.sceneNum, isMid, p.raw)
	}
}

func collectCustomMotifs(
	phrases []string,
	p *preparedPara,
	chIndex int,
	isMid bool,
	acc map[string]*motifAcc,
) {
	if len(phrases) == 0 {
		return
	}
	lower := strings.ToLower(p.raw)
	for _, ph := range phrases {
		offset := 0
		for {
			idx := strings.Index(lower[offset:], ph)
			if idx < 0 {
				break
			}
			ent := ensureMotifAcc(acc, ph, ph, "custom", "", "")
			recordMotifHit(ent, chIndex, p.sceneNum, isMid, p.raw)
			offset += idx + len(ph)
		}
	}
}

func collectAutoMotifLemmas(
	pack *CompiledPack,
	p *preparedPara,
	chIndex int,
	isMid bool,
	acc map[string]*motifAcc,
	surfaces map[string]map[string]int,
) {
	skipSpans := make([]ByteSpan, 0, len(p.mentions))
	for _, m := range p.mentions {
		if m.NoteType == core.NoteTypeCharacter || m.NoteType == core.NoteTypeLocation ||
			m.NoteType == core.NoteTypeFaction {
			skipSpans = append(skipSpans, ByteSpan{Start: m.StartByte, End: m.EndByte})
		}
	}
	for _, tok := range p.narrativeTokens {
		if utf8.RuneCountInString(tok.Lower) < minAutoMotifRunes {
			continue
		}
		if pack.Stopwords[tok.Lower] || pack.Pronouns[tok.Lower] {
			continue
		}
		if tokenOverlapsAny(tok.StartByte, tok.EndByte, skipSpans) {
			continue
		}
		st := pack.Normalizer.Stem(tok.Lower)
		if utf8.RuneCountInString(st) < minAutoMotifRunes-1 {
			continue
		}
		ent := ensureMotifAcc(acc, st, tok.Lower, "auto_lemma", "", "")
		recordMotifHit(ent, chIndex, p.sceneNum, isMid, p.raw)
		if surfaces[st] == nil {
			surfaces[st] = make(map[string]int)
		}
		surfaces[st][tok.Lower]++
	}
}

func ensureMotifAcc(
	acc map[string]*motifAcc,
	key, label, source string,
	noteType core.NoteType,
	entityID string,
) *motifAcc {
	ent, ok := acc[key]
	if !ok {
		ent = &motifAcc{
			entry: MotifEntry{
				Label:      label,
				Source:     source,
				EntityType: noteType,
				EntityID:   entityID,
			},
			chapterCounts: make(map[int]int),
		}
		acc[key] = ent
	}
	return ent
}

func recordMotifHit(ent *motifAcc, chIndex, sceneNum int, isMid bool, raw string) {
	ent.entry.TotalCount++
	ent.chapterCounts[chIndex]++
	if isMid {
		ent.entry.MidBookCount++
	}
	if len(ent.entry.SampleScenes) < maxLocationsPerSpike && !slices.Contains(ent.entry.SampleScenes, sceneNum) {
		ent.entry.SampleScenes = append(ent.entry.SampleScenes, sceneNum)
	}
	if ent.entry.SampleExcerpt == "" {
		ent.entry.SampleExcerpt = TruncateExcerpt(raw, defaultExcerptRunes)
	}
}

func finalizeMotifEntries(acc map[string]*motifAcc, minCh, minTotal, limit int) []MotifEntry {
	var out []MotifEntry
	for _, m := range acc {
		ent := m.entry
		ent.ChapterCount = len(m.chapterCounts)
		if ent.ChapterCount < minCh || ent.TotalCount < minTotal {
			continue
		}
		chCounts := make([]ChapterCount, 0, len(m.chapterCounts))
		for chIdx, cnt := range m.chapterCounts {
			chCounts = append(chCounts, ChapterCount{ChapterIndex: chIdx, Count: cnt})
		}
		slices.SortFunc(chCounts, func(a, b ChapterCount) int {
			return a.ChapterIndex - b.ChapterIndex
		})
		ent.ChapterCounts = chCounts
		if ent.TotalCount > 0 {
			ent.MidBookShare = round2(float64(ent.MidBookCount) * pctScale / float64(ent.TotalCount))
		}
		ent.Flagged = ent.ChapterCount >= minAutoMotifChapters && ent.MidBookCount >= minNGramSpikeCount
		out = append(out, ent)
	}
	slices.SortFunc(out, func(a, b MotifEntry) int {
		if b.MidBookCount != a.MidBookCount {
			return b.MidBookCount - a.MidBookCount
		}
		if b.ChapterCount != a.ChapterCount {
			return b.ChapterCount - a.ChapterCount
		}
		if b.TotalCount != a.TotalCount {
			return b.TotalCount - a.TotalCount
		}
		return strings.Compare(a.Label, b.Label)
	})
	if len(out) > limit {
		return out[:limit]
	}
	return out
}

func finalizeAutoMotifs(
	acc map[string]*motifAcc,
	surfaces map[string]map[string]int,
	minCh, minTotal, limit int,
) []MotifEntry {
	for stem, ent := range acc {
		bestWord, bestCnt := ent.entry.Label, 0
		for w, c := range surfaces[stem] {
			if c > bestCnt || (c == bestCnt && w < bestWord) {
				bestWord, bestCnt = w, c
			}
		}
		ent.entry.Label = bestWord
	}
	return finalizeMotifEntries(acc, minCh, minTotal, limit)
}

func buildPOVHeadHops(pack *CompiledPack, ms *preparedManuscript) []POVHeadHop {
	if len(pack.Dossiers.Interiority) == 0 {
		return nil
	}
	var hops []POVHeadHop
	for chIdx := range ms.chapters {
		ch := &ms.chapters[chIdx]
		for scIdx := range ch.scenes {
			sc := &ch.scenes[scIdx]
			if sc.povEntityID == "" && sc.povName == "" {
				continue
			}
			hops = append(hops, scanSceneHeadHops(pack, sc)...)
		}
	}
	return hops
}

func scanSceneHeadHops(pack *CompiledPack, sc *preparedScene) []POVHeadHop {
	var hops []POVHeadHop
	for pIdx := range sc.paras {
		p := &sc.paras[pIdx]
		for _, m := range p.mentions {
			if m.NoteType != core.NoteTypeCharacter {
				continue
			}
			if isPOVCharacter(sc, m) || spansOverlapAny(m.StartByte, m.EndByte, p.dialogueSpans) {
				continue
			}
			if verb := findFollowingInteriorityVerb(pack, p, m.EndByte); verb != "" {
				hops = append(hops, POVHeadHop{
					ChapterID:      p.chapterID,
					SceneID:        p.sceneID,
					SceneNum:       p.sceneNum,
					ParaIdx:        p.paraIdx,
					POVCharacter:   sc.povName,
					OtherCharacter: m.Title,
					Verb:           verb,
					Excerpt:        TruncateExcerpt(p.raw, defaultExcerptRunes),
				})
			}
		}
	}
	return hops
}

func isPOVCharacter(sc *preparedScene, m linker.Mention) bool {
	if sc.povEntityID != "" && m.EntityID == sc.povEntityID {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(sc.povName), strings.TrimSpace(m.Title))
}

func findFollowingInteriorityVerb(pack *CompiledPack, p *preparedPara, afterByte int) string {
	checked := 0
	for _, tok := range p.narrativeTokens {
		if tok.StartByte < afterByte {
			continue
		}
		if containsClauseBreak(p.raw[afterByte:tok.StartByte]) {
			return ""
		}
		if pack.Dossiers.Interiority[tok.Lower] {
			return tok.Text
		}
		checked++
		if checked >= povLookaheadTokens {
			return ""
		}
	}
	return ""
}

func buildTimelineDossier(pack *CompiledPack, ms *preparedManuscript) TimelineDossier {
	var out TimelineDossier
	extractKind := func(re *regexp.Regexp, kind string, p *preparedPara) {
		if re == nil {
			return
		}
		for _, match := range re.FindAllString(p.raw, -1) {
			out.TotalExtracted++
			if len(out.Mentions) < maxTimelineEntries {
				out.Mentions = append(out.Mentions, TimelineMention{
					ChapterID:    p.chapterID,
					ChapterIndex: p.chapterIndex,
					SceneNum:     p.sceneNum,
					ParaIdx:      p.paraIdx,
					Kind:         kind,
					Match:        strings.TrimSpace(match),
					Excerpt:      TruncateExcerpt(p.raw, defaultExcerptRunes),
				})
			}
		}
	}

	for chIdx := range ms.chapters {
		ch := &ms.chapters[chIdx]
		for scIdx := range ch.scenes {
			sc := &ch.scenes[scIdx]
			for pIdx := range sc.paras {
				p := &sc.paras[pIdx]
				extractKind(pack.Dossiers.TimelineDates, "date", p)
				extractKind(pack.Dossiers.TimelineElapsed, "elapsed", p)
				extractKind(pack.Dossiers.TimelineAges, "age", p)
			}
		}
	}
	return out
}

func computeHygieneSummary(ms *preparedManuscript) HygieneSummary {
	anomalies := 0
	hasCurly, hasStraight := false, false

	for chIdx := range ms.chapters {
		ch := &ms.chapters[chIdx]
		for scIdx := range ch.scenes {
			sc := &ch.scenes[scIdx]
			for pIdx := range sc.paras {
				raw := sc.paras[pIdx].raw
				anomalies += storage.InspectTextAnomalies(raw).Total
				if strings.ContainsAny(raw, "“”") {
					hasCurly = true
				}
				if strings.Contains(raw, `"`) {
					hasStraight = true
				}
			}
		}
	}

	quoteStyle := "none"
	switch {
	case hasCurly && hasStraight:
		quoteStyle = "mixed"
	case hasCurly:
		quoteStyle = "curly"
	case hasStraight:
		quoteStyle = "straight"
	}

	byKind := make(map[string]int)
	linkTotal := 0
	orphans := 0
	if ms.graph != nil {
		issues := linker.AuditManuscriptHygiene(ms.graph, ms.rawChaps, defaultAuditMinMentions)
		linkTotal = len(issues)
		for _, is := range issues {
			byKind[is.Kind]++
		}
		orphans = len(bible.OrphanNotes(ms.graph))
	}

	var blocking []string
	if anomalies > 0 {
		blocking = append(blocking, fmt.Sprintf(
			"surface Unicode/whitespace anomalies detected (%d); run `novel clean`", anomalies,
		))
	}
	if quoteStyle == "mixed" {
		blocking = append(blocking, "mixed curly and straight quotes across manuscript")
	}
	for _, kind := range []string{"unknown_link", "raw_pipe", "meta_leak"} {
		if c := byKind[kind]; c > 0 {
			blocking = append(blocking, fmt.Sprintf("hygiene issue %s (%d); run `novel audit`", kind, c))
		}
	}

	if len(byKind) == 0 {
		byKind = nil
	}
	return HygieneSummary{
		Passed:           len(blocking) == 0,
		SurfaceAnomalies: anomalies,
		QuoteStyle:       quoteStyle,
		LinkIssuesTotal:  linkTotal,
		LinkIssuesByKind: byKind,
		OrphanNotesCount: orphans,
		BlockingReasons:  blocking,
	}
}

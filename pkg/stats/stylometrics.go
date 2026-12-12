package stats

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/nlp"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	mattrWindow   = 100
	longParaWords = 140
	shortMaxWords = 10
	medMaxWords   = 24
	minPolStreak  = 3
	per1KScale    = 1000.0
	quartileCount = 4
	medianDivisor = 2
	round1Factor  = 10
	round3Factor  = 1000
	round4Factor  = 10000
)

var (
	wordRe          = regexp.MustCompile(`[A-Za-z]+(?:['’][A-Za-z]+)*`)
	dialogueRe      = regexp.MustCompile(`"[^"\n]*"|“[^”\n]*”`)
	sentenceSplitRe = regexp.MustCompile(`[.!?…]+(?:\s+|$)`)
	emDashRe        = regexp.MustCompile(`—|--`)
	ellipsisRe      = regexp.MustCompile(`…|\.\.\.`)
)

// SentenceStats captures sentence-length and rhythm distribution.
type SentenceStats struct {
	Avg           float64 `json:"avg"`
	Median        float64 `json:"median"`
	StdDev        float64 `json:"stdev"`
	Burstiness    float64 `json:"burstiness"`
	Min           int     `json:"min"`
	Max           int     `json:"max"`
	ShortLt10Pct  float64 `json:"shortLt10Pct"`
	Medium1024Pct float64 `json:"medium10To24Pct"`
	Long25PlusPct float64 `json:"long25PlusPct"`
}

// StylometricsReport summarizes voice, rhythm, punctuation, and lexical texture.
type StylometricsReport struct {
	WordCount            int            `json:"wordCount"`
	SentenceCount        int            `json:"sentenceCount"`
	ParagraphCount       int            `json:"paragraphCount"`
	SingleSentenceParaPc float64        `json:"singleSentenceParagraphPct"`
	LongParagraphs       int            `json:"longParagraphCount"`
	DialogueRatioPct     float64        `json:"dialogueRatioPct"`
	SentenceLength       SentenceStats  `json:"sentenceLength"`
	TTR                  float64        `json:"ttr"`
	MATTR100             float64        `json:"mattr100"`
	ContractionRatePct   float64        `json:"contractionRatePct"`
	EmDashesPer1K        float64        `json:"emDashesPer1k"`
	SemicolonsPer1K      float64        `json:"semicolonsPer1k"`
	ExclamationsPer1K    float64        `json:"exclamationsPer1k"`
	QuestionsPer1K       float64        `json:"questionsPer1k"`
	EllipsesPer1K        float64        `json:"ellipsesPer1k"`
	NarrPronouns         map[string]int `json:"narrativePronouns"`
	POS                  *POSProfile    `json:"pos,omitempty"`
}

// PolarityStreak flags >=3 consecutive scenes with identical polarity.
type PolarityStreak struct {
	Polarity   core.Polarity `json:"polarity"`
	StartScene int           `json:"startScene"`
	EndScene   int           `json:"endScene"`
	Length     int           `json:"length"`
}

// CharacterPresence tracks where a character appears across the manuscript.
type CharacterPresence struct {
	EntityID    string `json:"entityId"`
	Name        string `json:"name"`
	ScenesCount int    `json:"scenesCount"`
	Mentions    int    `json:"mentions"`
	FirstScene  int    `json:"firstScene"`
	LastScene   int    `json:"lastScene"`
}

// ProjectStatsReport combines full-manuscript readability, voice, pacing, and cast telemetry.
type ProjectStatsReport struct {
	ProjectTitle      string                  `json:"projectTitle"`
	ChapterCount      int                     `json:"chapterCount"`
	SceneCount        int                     `json:"sceneCount"`
	Readability       ReadabilityReport       `json:"readability"`
	Stylometrics      StylometricsReport      `json:"stylometrics"`
	QuartileSharePct  map[string]float64      `json:"quartileSharePct"`
	PolarityStreaks   []PolarityStreak        `json:"polarityStreaks,omitempty"`
	CharacterPresence []CharacterPresence     `json:"characterPresence,omitempty"`
	Attribution       attribution.UnitSummary `json:"attribution,omitzero"`
}

type polPoint struct {
	scene int
	pol   core.Polarity
}

// AnalyzeStylometrics computes quantitative voice metrics for plain prose.
func AnalyzeStylometrics(plain string) StylometricsReport {
	paras := splitParagraphs(plain)
	words := extractWords(plain)
	wc := len(words)
	scale := 0.0
	if wc > 0 {
		scale = per1KScale / float64(wc)
	}

	sentences, singleSentParas, longParas := collectParagraphSentences(paras)
	sentLens, ss := computeSentenceStats(sentences)
	dialPct := computeDialogueRatio(plain)
	lowerWords, ttr, contrRate := computeLexicalStats(words)
	p1, p2, p3 := countNarrativePronouns(plain)

	singlePct := 0.0
	if len(paras) > 0 {
		singlePct = round1(100.0 * float64(singleSentParas) / float64(len(paras)))
	}

	return StylometricsReport{
		WordCount:            wc,
		SentenceCount:        len(sentLens),
		ParagraphCount:       len(paras),
		SingleSentenceParaPc: singlePct,
		LongParagraphs:       longParas,
		DialogueRatioPct:     dialPct,
		SentenceLength:       ss,
		TTR:                  ttr,
		MATTR100:             computeMATTR(lowerWords, mattrWindow),
		ContractionRatePct:   contrRate,
		EmDashesPer1K:        round2(float64(len(emDashRe.FindAllString(plain, -1))) * scale),
		SemicolonsPer1K:      round2(float64(strings.Count(plain, ";")) * scale),
		ExclamationsPer1K:    round2(float64(strings.Count(plain, "!")) * scale),
		QuestionsPer1K:       round2(float64(strings.Count(plain, "?")) * scale),
		EllipsesPer1K:        round2(float64(len(ellipsisRe.FindAllString(plain, -1))) * scale),
		NarrPronouns: map[string]int{
			"first":  p1,
			"second": p2,
			"third":  p3,
		},
	}
}

func collectParagraphSentences(paras []string) ([]string, int, int) {
	var sentences []string
	var singleSent, longParas int
	for _, p := range paras {
		if len(extractWords(p)) > longParaWords {
			longParas++
		}
		parts := splitSentences(p)
		if len(parts) == 1 {
			singleSent++
		}
		sentences = append(sentences, parts...)
	}
	return sentences, singleSent, longParas
}

func computeSentenceStats(sentences []string) ([]int, SentenceStats) {
	sentLens := make([]int, 0, len(sentences))
	shortN, medN, longN := 0, 0, 0
	for _, s := range sentences {
		sw := len(extractWords(s))
		if sw == 0 {
			continue
		}
		sentLens = append(sentLens, sw)
		switch {
		case sw < shortMaxWords:
			shortN++
		case sw <= medMaxWords:
			medN++
		default:
			longN++
		}
	}
	n := len(sentLens)
	if n == 0 {
		return sentLens, SentenceStats{}
	}
	sum, minL, maxL := 0, sentLens[0], sentLens[0]
	for _, l := range sentLens {
		sum += l
		if l < minL {
			minL = l
		}
		if l > maxL {
			maxL = l
		}
	}
	avg := float64(sum) / float64(n)
	var sqDiff float64
	for _, l := range sentLens {
		d := float64(l) - avg
		sqDiff += d * d
	}
	stdev := math.Sqrt(sqDiff / float64(n))
	burst := 0.0
	if avg > 0 {
		burst = stdev / avg
	}
	return sentLens, SentenceStats{
		Avg:           round2(avg),
		Median:        round2(medianInt(sentLens)),
		StdDev:        round2(stdev),
		Burstiness:    round3(burst),
		Min:           minL,
		Max:           maxL,
		ShortLt10Pct:  round1(100.0 * float64(shortN) / float64(n)),
		Medium1024Pct: round1(100.0 * float64(medN) / float64(n)),
		Long25PlusPct: round1(100.0 * float64(longN) / float64(n)),
	}
}

func computeDialogueRatio(plain string) float64 {
	dialChars := 0
	for _, m := range dialogueRe.FindAllString(plain, -1) {
		dialChars += len([]rune(m))
	}
	nonWS := 0
	for _, r := range plain {
		if !unicode.IsSpace(r) {
			nonWS++
		}
	}
	if nonWS == 0 {
		return 0
	}
	return round1(100.0 * float64(dialChars) / float64(nonWS))
}

func computeLexicalStats(words []string) ([]string, float64, float64) {
	wc := len(words)
	lowerWords := make([]string, wc)
	unique := make(map[string]bool, wc)
	contractions := 0
	var ttr, contrRate float64
	for i, w := range words {
		lw := strings.ToLower(w)
		lowerWords[i] = lw
		unique[lw] = true
		if isContraction(lw) {
			contractions++
		}
	}
	if wc > 0 {
		ttr = round4(float64(len(unique)) / float64(wc))
		contrRate = round2(100.0 * float64(contractions) / float64(wc))
	}
	return lowerWords, ttr, contrRate
}

func countNarrativePronouns(plain string) (int, int, int) {
	var p1, p2, p3 int
	narrOnly := dialogueRe.ReplaceAllString(plain, " ")
	for _, w := range extractWords(narrOnly) {
		lw := strings.ToLower(w)
		switch {
		case firstPerson[lw]:
			p1++
		case secondPerson[lw]:
			p2++
		case thirdPerson[lw]:
			p3++
		}
	}
	return p1, p2, p3
}

type presenceTracker struct {
	scenes   map[string]map[int]bool
	mentions map[string]int
	first    map[string]int
	last     map[string]int
}

func newPresenceTracker() *presenceTracker {
	return &presenceTracker{
		scenes:   make(map[string]map[int]bool),
		mentions: make(map[string]int),
		first:    make(map[string]int),
		last:     make(map[string]int),
	}
}

func (pt *presenceTracker) scanScene(gz *linker.Gazetteer, sc core.Scene, sh core.SceneSheet) {
	if gz == nil {
		return
	}
	cast := slices.Clone(sh.CastIDs)
	if sh.POV != "" {
		cast = append(cast, sh.POV)
	}
	for _, p := range sc.Paragraphs {
		for _, m := range gz.ScanParagraph(p, cast) {
			if m.NoteType != core.NoteTypeCharacter {
				continue
			}
			if pt.scenes[m.EntityID] == nil {
				pt.scenes[m.EntityID] = make(map[int]bool)
				pt.first[m.EntityID] = sc.GlobalNum
			}
			pt.scenes[m.EntityID][sc.GlobalNum] = true
			pt.mentions[m.EntityID]++
			pt.last[m.EntityID] = sc.GlobalNum
		}
	}
}

func (pt *presenceTracker) build(g *bible.Graph) []CharacterPresence {
	if g == nil {
		return nil
	}
	presence := make([]CharacterPresence, 0, len(pt.scenes))
	for id, scSet := range pt.scenes {
		presence = append(presence, CharacterPresence{
			EntityID:    id,
			Name:        g.Notes[id].Title,
			ScenesCount: len(scSet),
			Mentions:    pt.mentions[id],
			FirstScene:  pt.first[id],
			LastScene:   pt.last[id],
		})
	}
	slices.SortFunc(presence, func(a, b CharacterPresence) int {
		if b.ScenesCount != a.ScenesCount {
			return b.ScenesCount - a.ScenesCount
		}
		return b.Mentions - a.Mentions
	})
	return presence
}

func detectPolarityStreaks(polSeq []polPoint) []PolarityStreak {
	if len(polSeq) == 0 {
		return nil
	}
	var streaks []PolarityStreak
	curPol := polSeq[0].pol
	startS := polSeq[0].scene
	runLen := 1
	flush := func(endScene int) {
		if runLen >= minPolStreak {
			streaks = append(streaks, PolarityStreak{
				Polarity:   curPol,
				StartScene: startS,
				EndScene:   endScene,
				Length:     runLen,
			})
		}
	}
	for i := 1; i < len(polSeq); i++ {
		if polSeq[i].pol == curPol {
			runLen++
			continue
		}
		flush(polSeq[i-1].scene)
		curPol = polSeq[i].pol
		startS = polSeq[i].scene
		runLen = 1
	}
	flush(polSeq[len(polSeq)-1].scene)
	return streaks
}

func indexSceneSheets(sheets []core.SceneSheet) map[int]core.SceneSheet {
	m := make(map[int]core.SceneSheet, len(sheets))
	for _, sh := range sheets {
		m[sh.SceneInChap] = sh
	}
	return m
}

// ComputeProjectStats aggregates readability, stylometrics, quartile pacing,
// polarity streaks, and character presence across a full project.
func ComputeProjectStats(proj *storage.Project) (ProjectStatsReport, error) {
	rep, _, err := computeProjectStatsWithPlain(proj)
	return rep, err
}

// ComputeProjectStatsWithPOS computes full project stats and populates opt-in
// POS texture metrics on rep.Stylometrics.POS.
func ComputeProjectStatsWithPOS(proj *storage.Project, tagger *nlp.Tagger) (*ProjectStatsReport, error) {
	rep, fullPlain, err := computeProjectStatsWithPlain(proj)
	if err != nil {
		return nil, err
	}
	rep.Stylometrics.POS = AnalyzePOSProfile(fullPlain, tagger)
	return &rep, nil
}

func computeProjectStatsWithPlain(proj *storage.Project) (ProjectStatsReport, string, error) {
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return ProjectStatsReport{}, "", err
	}
	g, _ := bible.LoadGraph(proj)
	var gz *linker.Gazetteer
	if g != nil {
		gz = linker.NewGazetteer(g)
	}

	var allText strings.Builder
	var sceneWords []int
	var polSeq []polPoint
	pt := newPresenceTracker()
	totalScenes := 0

	for _, ch := range chapters {
		sheets, _ := proj.LoadSceneSheets(ch.ID)
		sheetMap := indexSceneSheets(sheets)
		for _, sc := range ch.Scenes {
			totalScenes++
			if allText.Len() > 0 {
				allText.WriteString("\n\n")
			}
			allText.WriteString(sc.PlainText)
			sceneWords = append(sceneWords, sc.WordCount)

			sh := sheetMap[sc.SceneInChap]
			if sh.Polarity != "" {
				polSeq = append(polSeq, polPoint{scene: sc.GlobalNum, pol: sh.Polarity})
			}
			pt.scanScene(gz, sc, sh)
		}
	}

	fullPlain := allText.String()
	var attrSummary attribution.UnitSummary
	if attrRep, aErr := attribution.AnalyzeProject(proj); aErr == nil {
		attrSummary = attrRep.Overall
	}
	return ProjectStatsReport{
		ProjectTitle:      proj.Manifest.Title,
		ChapterCount:      len(chapters),
		SceneCount:        totalScenes,
		Readability:       ComputeReadability(fullPlain),
		Stylometrics:      AnalyzeStylometrics(fullPlain),
		QuartileSharePct:  computeQuartiles(sceneWords),
		PolarityStreaks:   detectPolarityStreaks(polSeq),
		CharacterPresence: pt.build(g),
		Attribution:       attrSummary,
	}, fullPlain, nil
}

func computeQuartiles(sceneWords []int) map[string]float64 {
	total := 0
	for _, w := range sceneWords {
		total += w
	}
	if len(sceneWords) < quartileCount || total == 0 {
		return map[string]float64{}
	}
	q := len(sceneWords) / quartileCount
	sumSlice := func(s []int) int {
		tot := 0
		for _, v := range s {
			tot += v
		}
		return tot
	}
	return map[string]float64{
		"Q1": round1(100.0 * float64(sumSlice(sceneWords[:q])) / float64(total)),
		"Q2": round1(100.0 * float64(sumSlice(sceneWords[q:2*q])) / float64(total)),
		"Q3": round1(100.0 * float64(sumSlice(sceneWords[2*q:3*q])) / float64(total)),
		"Q4": round1(100.0 * float64(sumSlice(sceneWords[3*q:])) / float64(total)),
	}
}

func computeMATTR(words []string, window int) float64 {
	if len(words) == 0 {
		return 0
	}
	if len(words) <= window {
		u := make(map[string]bool, len(words))
		for _, w := range words {
			u[w] = true
		}
		return round4(float64(len(u)) / float64(len(words)))
	}
	counts := make(map[string]int, window)
	for i := range window {
		counts[words[i]]++
	}
	sumRatios := float64(len(counts)) / float64(window)
	windows := 1
	for i := window; i < len(words); i++ {
		outW := words[i-window]
		counts[outW]--
		if counts[outW] == 0 {
			delete(counts, outW)
		}
		counts[words[i]]++
		sumRatios += float64(len(counts)) / float64(window)
		windows++
	}
	return round4(sumRatios / float64(windows))
}

func extractWords(s string) []string {
	return wordRe.FindAllString(s, -1)
}

func splitParagraphs(s string) []string {
	raw := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n")
	var out []string
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func splitSentences(p string) []string {
	single := strings.Join(strings.Fields(p), " ")
	parts := sentenceSplitRe.Split(single, -1)
	var out []string
	for _, pt := range parts {
		pt = strings.TrimSpace(pt)
		if pt != "" && wordRe.MatchString(pt) {
			out = append(out, pt)
		}
	}
	return out
}

func medianInt(nums []int) float64 {
	cp := slices.Clone(nums)
	slices.Sort(cp)
	mid := len(cp) / medianDivisor
	if len(cp)%medianDivisor == 1 {
		return float64(cp[mid])
	}
	return float64(cp[mid-1]+cp[mid]) / float64(medianDivisor)
}

func isContraction(w string) bool {
	for _, suf := range []string{"'t", "’t", "'s", "’s", "'re", "’re", "'ve", "’ve", "'ll", "’ll", "'d", "’d", "'m", "’m"} {
		if strings.HasSuffix(w, suf) {
			return true
		}
	}
	return false
}

func round1(v float64) float64 { return math.Round(v*round1Factor) / round1Factor }
func round3(v float64) float64 { return math.Round(v*round3Factor) / round3Factor }
func round4(v float64) float64 { return math.Round(v*round4Factor) / round4Factor }

var (
	firstPerson = map[string]bool{ //nolint:gochecknoglobals // immutable pronoun set
		"i": true, "me": true, "my": true, "mine": true, "myself": true,
		"we": true, "us": true, "our": true, "ours": true, "ourselves": true,
	}
	secondPerson = map[string]bool{ //nolint:gochecknoglobals // immutable pronoun set
		"you": true, "your": true, "yours": true, "yourself": true, "yourselves": true,
	}
	thirdPerson = map[string]bool{ //nolint:gochecknoglobals // immutable pronoun set
		"he": true, "him": true, "his": true, "himself": true,
		"she": true, "her": true, "hers": true, "herself": true,
		"they": true, "them": true, "their": true, "theirs": true, "themselves": true,
	}
)

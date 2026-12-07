package edittools

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/storage"
)

// DewatermarkOp selects one deterministic, non-AI watermark-disruption transform pass.
type DewatermarkOp string

const (
	OpRestructure DewatermarkOp = "restructure"
	OpReorder     DewatermarkOp = "reorder"
	OpSubstitute  DewatermarkOp = "substitute"
	OpInsert      DewatermarkOp = "insert"
	OpDelete      DewatermarkOp = "delete"

	percentMultiplier    = 100.0
	previewMaxRunes      = 140
	defaultNGramMinLen   = 2
	maxDewatermarkPasses = 3
)

// DewatermarkOptions configures a deterministic SynthID-disruption edit pass.
type DewatermarkOptions struct {
	Chapters             []string
	Scenes               []string
	Ops                  []DewatermarkOp
	Seed                 uint64
	NGramLen             int
	Intensity            float64
	TargetCoverage       float64
	PreserveDialogue     bool
	AllowSentenceReorder bool
	DryRun               bool
	MaxPreviews          int
	Author               string
	IsAI                 bool
	NoSnapshot           bool
}

// DewatermarkOpCounts tracks how many edits each transform pass performed.
type DewatermarkOpCounts struct {
	Restructure int `json:"restructure"`
	Reorder     int `json:"reorder"`
	Substitute  int `json:"substitute"`
	Insert      int `json:"insert"`
	Delete      int `json:"delete"`
}

// DewatermarkTextResult reports per-text metrics for DewatermarkText.
type DewatermarkTextResult struct {
	WindowsTotal             int                 `json:"windowsTotal"`
	WindowsDisrupted         int                 `json:"windowsDisrupted"`
	DisruptionRate           float64             `json:"disruptionRate"`
	EstimatedSignalRetention float64             `json:"estimatedSignalRetention"`
	OpCounts                 DewatermarkOpCounts `json:"opCounts"`
}

// DewatermarkPreview records a before/after excerpt for one modified paragraph.
type DewatermarkPreview struct {
	Chapter int    `json:"chapter"`
	SceneID string `json:"sceneId"`
	ParaIdx int    `json:"paraIdx"`
	Before  string `json:"before"`
	After   string `json:"after"`
}

// DewatermarkReport summarizes a project-wide or scoped dewatermark run.
type DewatermarkReport struct {
	DryRun                   bool                 `json:"dryRun"`
	Seed                     uint64               `json:"seed"`
	NGramLen                 int                  `json:"ngramLen"`
	Ops                      []DewatermarkOp      `json:"ops"`
	ChaptersChanged          int                  `json:"chaptersChanged"`
	ScenesChanged            int                  `json:"scenesChanged"`
	ParagraphsChanged        int                  `json:"paragraphsChanged"`
	TotalWordsBefore         int                  `json:"totalWordsBefore"`
	TotalWordsAfter          int                  `json:"totalWordsAfter"`
	WindowsTotal             int                  `json:"windowsTotal"`
	WindowsDisrupted         int                  `json:"windowsDisrupted"`
	DisruptionRate           float64              `json:"disruptionRate"`
	EstimatedSignalRetention float64              `json:"estimatedSignalRetention"`
	OpCounts                 DewatermarkOpCounts  `json:"opCounts"`
	Snapshot                 string               `json:"snapshot,omitempty"`
	Previews                 []DewatermarkPreview `json:"previews,omitempty"`
}

// DefaultDewatermarkOps returns all deterministic transform passes in execution order.
func DefaultDewatermarkOps() []DewatermarkOp {
	return []DewatermarkOp{OpRestructure, OpReorder, OpSubstitute, OpDelete, OpInsert}
}

// ParseDewatermarkOps parses comma-separated operation names into validated DewatermarkOps.
func ParseDewatermarkOps(raw []string) ([]DewatermarkOp, error) {
	if len(raw) == 0 {
		return DefaultDewatermarkOps(), nil
	}
	seen := make(map[DewatermarkOp]bool)
	var out []DewatermarkOp
	for _, entry := range raw {
		for part := range strings.SplitSeq(entry, ",") {
			norm := DewatermarkOp(strings.ToLower(strings.TrimSpace(part)))
			if norm == "" {
				continue
			}
			switch norm {
			case OpRestructure, OpReorder, OpSubstitute, OpInsert, OpDelete:
				if !seen[norm] {
					seen[norm] = true
					out = append(out, norm)
				}
			default:
				return nil, fmt.Errorf(
					"edittools: unknown dewatermark op %q (valid: restructure, reorder, substitute, insert, delete)",
					norm,
				)
			}
		}
	}
	if len(out) == 0 {
		return DefaultDewatermarkOps(), nil
	}
	return out, nil
}

func normalizeDewatermarkOptions(opts DewatermarkOptions) (DewatermarkOptions, error) {
	if opts.NGramLen == 0 {
		opts.NGramLen = defaultDewatermarkNGramLen
	}
	if opts.NGramLen < defaultNGramMinLen {
		return DewatermarkOptions{}, fmt.Errorf(
			"edittools: ngram-len must be >= %d (got %d)",
			defaultNGramMinLen,
			opts.NGramLen,
		)
	}
	if opts.Intensity <= 0 {
		opts.Intensity = defaultDewatermarkIntensity
	}
	if opts.Intensity > 1.0 {
		opts.Intensity = 1.0
	}
	if opts.TargetCoverage <= 0 {
		opts.TargetCoverage = defaultDewatermarkTargetCoverage
	}
	if opts.TargetCoverage > 1.0 {
		opts.TargetCoverage = 1.0
	}
	if len(opts.Ops) == 0 {
		opts.Ops = DefaultDewatermarkOps()
	}
	if opts.MaxPreviews == 0 {
		opts.MaxPreviews = defaultMaxPreviews
	}
	return opts, nil
}

// DewatermarkText applies deterministic, non-AI watermark-disruption transforms to plain text.
func DewatermarkText(text string, opts DewatermarkOptions) (string, DewatermarkTextResult) {
	norm, err := normalizeDewatermarkOptions(opts)
	if err != nil || strings.TrimSpace(text) == "" {
		return text, DewatermarkTextResult{}
	}
	seg := newDefaultDewatermarkSegmenter()
	lex := newDewatermarkLexicon()
	rng := newSeededRNG(norm.Seed, "text")
	return dewatermarkWithContext(text, seg, lex, norm, rng)
}

func dewatermarkWithContext(
	text string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	opts DewatermarkOptions,
	rng *rand.Rand,
) (string, DewatermarkTextResult) {
	orig := text
	current := text
	var counts DewatermarkOpCounts

	opEnabled := func(target DewatermarkOp) bool {
		return slices.Contains(opts.Ops, target)
	}

	// Run up to maxDewatermarkPasses with escalating effective intensity if target coverage isn't reached.
	passOpts := opts
	for pass := range maxDewatermarkPasses {
		if pass > 0 {
			passOpts.Intensity = math.Min(maxEditRateCap, passOpts.Intensity+halfProbability*opts.Intensity)
		}
		if opEnabled(OpRestructure) {
			current = applyRestructurePass(current, seg, lex, passOpts, rng, &counts)
		}
		if opEnabled(OpReorder) {
			current = applyReorderPass(current, seg, lex, passOpts, rng, &counts)
		}
		if opEnabled(OpSubstitute) {
			current = applySubstitutePass(current, seg, lex, passOpts, rng, &counts)
		}
		if opEnabled(OpDelete) {
			current = applyDeletePass(current, seg, lex, passOpts, rng, &counts)
		}
		if opEnabled(OpInsert) {
			current = applyGapInsertPass(orig, current, seg, lex, passOpts, rng, &counts)
		}
		stats := computeWindowStats(orig, current, seg, opts.NGramLen, counts)
		if stats.WindowsTotal == 0 || stats.DisruptionRate >= opts.TargetCoverage {
			return current, stats
		}
	}
	return current, computeWindowStats(orig, current, seg, opts.NGramLen, counts)
}

func computeWindowStats(
	orig string,
	edited string,
	seg *forensic.Segmenter,
	ngramLen int,
	counts DewatermarkOpCounts,
) DewatermarkTextResult {
	origTokens := seg.Tokenize(orig)
	editedTokens := seg.Tokenize(edited)
	if len(origTokens) < ngramLen {
		return DewatermarkTextResult{OpCounts: counts}
	}
	totalWindows := len(origTokens) - ngramLen + 1

	editedSet := make(map[string]int, len(editedTokens))
	for i := 0; i <= len(editedTokens)-ngramLen; i++ {
		editedSet[buildNGramKey(editedTokens[i:i+ngramLen])]++
	}

	disrupted := 0
	for i := range totalWindows {
		key := buildNGramKey(origTokens[i : i+ngramLen])
		if rem := editedSet[key]; rem > 0 {
			editedSet[key] = rem - 1
		} else {
			disrupted++
		}
	}

	rate := float64(disrupted) / float64(totalWindows)
	totalOps := counts.Restructure + counts.Reorder + counts.Substitute + counts.Insert + counts.Delete
	tokenEditRate := math.Min(1.0, float64(totalOps)/float64(len(origTokens)))
	retention := math.Pow(1.0-tokenEditRate, float64(ngramLen))

	return DewatermarkTextResult{
		WindowsTotal:             totalWindows,
		WindowsDisrupted:         disrupted,
		DisruptionRate:           rate,
		EstimatedSignalRetention: retention,
		OpCounts:                 counts,
	}
}

// Dewatermark applies deterministic, non-AI n-gram disruption across matching chapters and scenes.
func Dewatermark(proj *storage.Project, opts DewatermarkOptions) (DewatermarkReport, error) {
	norm, err := normalizeDewatermarkOptions(opts)
	if err != nil {
		return DewatermarkReport{}, err
	}
	allChapters, err := proj.LoadAllChapters()
	if err != nil {
		return DewatermarkReport{}, fmt.Errorf("edittools: load chapters: %w", err)
	}
	targetChapters, err := FilterChapters(proj, allChapters, norm.Chapters)
	if err != nil {
		return DewatermarkReport{}, err
	}
	globalScenes, err := ResolveSceneIDSet(allChapters, norm.Scenes)
	if err != nil {
		return DewatermarkReport{}, err
	}

	rep := DewatermarkReport{
		DryRun:   norm.DryRun,
		Seed:     norm.Seed,
		NGramLen: norm.NGramLen,
		Ops:      slices.Clone(norm.Ops),
	}
	for _, ch := range allChapters {
		rep.TotalWordsBefore += ch.WordCount
	}

	plans, _ := buildChapterPlans(targetChapters)
	seg := newDefaultDewatermarkSegmenter()
	lex := newDewatermarkLexicon()

	for _, plan := range plans {
		if pErr := applyDewatermarkToChapterPlan(plan, globalScenes, seg, lex, norm, &rep); pErr != nil {
			return DewatermarkReport{}, pErr
		}
	}

	if rep.WindowsTotal > 0 {
		rep.DisruptionRate = float64(rep.WindowsDisrupted) / float64(rep.WindowsTotal)
		totalOps := rep.OpCounts.Restructure + rep.OpCounts.Reorder +
			rep.OpCounts.Substitute + rep.OpCounts.Insert + rep.OpCounts.Delete
		effRate := math.Min(1.0, float64(totalOps)/math.Max(1.0, float64(rep.TotalWordsBefore)))
		rep.EstimatedSignalRetention = math.Pow(1.0-effRate, float64(norm.NGramLen))
	}

	wordsDelta, chChanged, scChanged := finalizePlanStats(plans)
	rep.ChaptersChanged = chChanged
	rep.ScenesChanged = scChanged
	rep.TotalWordsAfter = rep.TotalWordsBefore + wordsDelta

	if norm.DryRun || chChanged == 0 {
		return rep, nil
	}

	snapName, err := commitChapterPlans(proj, plans, "pre-edit-dewatermark", norm.Author, norm.IsAI, norm.NoSnapshot)
	if err != nil {
		return DewatermarkReport{}, err
	}
	rep.Snapshot = snapName
	if total, rErr := proj.RecalcWordCount(); rErr == nil {
		rep.TotalWordsAfter = total
	}
	return rep, nil
}

func applyDewatermarkToChapterPlan(
	plan *preparedChapter,
	globalScenes map[string]bool,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	opts DewatermarkOptions,
	rep *DewatermarkReport,
) error {
	for sIdx := range plan.chapter.Scenes {
		sc := &plan.chapter.Scenes[sIdx]
		if len(globalScenes) > 0 && !globalScenes[sc.ID] {
			continue
		}
		rng := newSeededRNG(opts.Seed, sc.ID)
		if err := applyDewatermarkToScene(plan, sc, seg, lex, opts, rng, rep); err != nil {
			return err
		}
	}
	return nil
}

func applyDewatermarkToScene(
	plan *preparedChapter,
	sc *core.Scene,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	opts DewatermarkOptions,
	rng *rand.Rand,
	rep *DewatermarkReport,
) error {
	for pIdx := range sc.Paragraphs {
		p := &sc.Paragraphs[pIdx]
		if strings.Contains(p.HTML, "scene-break") || strings.TrimSpace(p.PlainText) == "" {
			continue
		}
		beforePlain := p.PlainText
		newHTML, newPlain, stats, changed, err := transformParagraphHTML(p.HTML, p.PlainText, seg, lex, opts, rng)
		if err != nil {
			return err
		}
		rep.WindowsTotal += stats.WindowsTotal
		rep.WindowsDisrupted += stats.WindowsDisrupted
		rep.OpCounts.Restructure += stats.OpCounts.Restructure
		rep.OpCounts.Reorder += stats.OpCounts.Reorder
		rep.OpCounts.Substitute += stats.OpCounts.Substitute
		rep.OpCounts.Insert += stats.OpCounts.Insert
		rep.OpCounts.Delete += stats.OpCounts.Delete
		if !changed {
			continue
		}
		p.HTML = newHTML
		p.PlainText = newPlain
		plan.dirty = true
		plan.dirtyScenes[sc.ID] = true
		rep.ParagraphsChanged++
		if opts.MaxPreviews < 0 || len(rep.Previews) < opts.MaxPreviews {
			rep.Previews = append(rep.Previews, DewatermarkPreview{
				Chapter: plan.chapter.Number,
				SceneID: sc.ID,
				ParaIdx: pIdx + 1,
				Before:  clipPreviewText(beforePlain, previewMaxRunes),
				After:   clipPreviewText(newPlain, previewMaxRunes),
			})
		}
	}
	return nil
}

func transformParagraphHTML(
	rawHTML, plainFallback string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	opts DewatermarkOptions,
	rng *rand.Rand,
) (string, string, DewatermarkTextResult, bool, error) {
	if strings.TrimSpace(rawHTML) == "" {
		updated, stats := dewatermarkWithContext(plainFallback, seg, lex, opts, rng)
		if updated == plainFallback {
			return rawHTML, plainFallback, stats, false, nil
		}
		escaped := "<p>" + html.EscapeString(updated) + "</p>"
		cleaned, _ := storage.SanitizeHTML(escaped)
		return cleaned, updated, stats, true, nil
	}

	wrapped := "<div>" + rawHTML + "</div>"
	root, err := xhtml.Parse(strings.NewReader(wrapped))
	if err != nil {
		return "", "", DewatermarkTextResult{}, false, fmt.Errorf("edittools: parse paragraph html: %w", err)
	}
	container := findDivNode(root)
	if container == nil {
		return "", "", DewatermarkTextResult{}, false, errors.New("edittools: paragraph html missing wrapper")
	}

	var nodeSpans []htmlTextNodeSpan
	var plainBuf strings.Builder
	collectHTMLTextNodes(container, &nodeSpans, &plainBuf)
	origPlain := plainBuf.String()
	if len(nodeSpans) == 0 {
		return rawHTML, plainFallback, DewatermarkTextResult{}, false, nil
	}

	// Transform each text node independently to preserve all inline HTML tags and attributes.
	var totalStats DewatermarkTextResult
	anyChanged := false
	for _, ns := range nodeSpans {
		if strings.TrimSpace(ns.node.Data) == "" {
			continue
		}
		updated, st := dewatermarkWithContext(ns.node.Data, seg, lex, opts, rng)
		totalStats.WindowsTotal += st.WindowsTotal
		totalStats.WindowsDisrupted += st.WindowsDisrupted
		totalStats.OpCounts.Restructure += st.OpCounts.Restructure
		totalStats.OpCounts.Reorder += st.OpCounts.Reorder
		totalStats.OpCounts.Substitute += st.OpCounts.Substitute
		totalStats.OpCounts.Insert += st.OpCounts.Insert
		totalStats.OpCounts.Delete += st.OpCounts.Delete
		if updated != ns.node.Data {
			ns.node.Data = updated
			anyChanged = true
		}
	}
	if !anyChanged {
		return rawHTML, origPlain, totalStats, false, nil
	}

	var out strings.Builder
	for c := container.FirstChild; c != nil; c = c.NextSibling {
		var buf bytes.Buffer
		if rErr := xhtml.Render(&buf, c); rErr != nil {
			return "", "", DewatermarkTextResult{}, false, fmt.Errorf("edittools: render paragraph html: %w", rErr)
		}
		out.WriteString(buf.String())
	}
	cleaned, _ := storage.SanitizeHTML(out.String())
	var afterBuf strings.Builder
	var afterSpans []htmlTextNodeSpan
	collectHTMLTextNodes(container, &afterSpans, &afterBuf)
	return cleaned, afterBuf.String(), totalStats, true, nil
}

func newDefaultDewatermarkSegmenter() *forensic.Segmenter {
	quotePairs := [][2]string{{"\u201c", "\u201d"}, {`"`, `"`}}
	abbrevs := []string{"Mr.", "Mrs.", "Ms.", "Dr.", "Prof.", "Sr.", "Jr.", "St.", "U.S.", "a.m.", "p.m."}
	return forensic.NewSegmenter(quotePairs, abbrevs)
}

func newSeededRNG(seed uint64, scope string) *rand.Rand {
	h := fnv.New64a()
	_, _ = h.Write([]byte(scope))
	s1 := seed ^ h.Sum64()
	s2 := (seed * pairSeedMultiplier) ^ (h.Sum64() >> 1)
	if s1 == 0 && s2 == 0 {
		s1 = 1
	}
	return rand.New(rand.NewPCG(s1, s2)) // #nosec G404 -- deterministic reproducible text perturbation
}

func clipPreviewText(s string, maxRunes int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= maxRunes {
		return string(runes)
	}
	return string(runes[:maxRunes]) + "..."
}

// FormatDewatermarkText formats a DewatermarkReport as readable terminal text.
func FormatDewatermarkText(rep DewatermarkReport) string {
	mode := modeDryRun
	if !rep.DryRun {
		mode = modeApplied
	}
	var sb strings.Builder
	fmt.Fprintf(
		&sb,
		"Dewatermark (%s): %d paragraph(s) across %d scene(s), %d chapter(s) [seed=%d, n=%d]\n",
		mode, rep.ParagraphsChanged, rep.ScenesChanged, rep.ChaptersChanged, rep.Seed, rep.NGramLen,
	)
	fmt.Fprintf(&sb, "Words: %d -> %d\n", rep.TotalWordsBefore, rep.TotalWordsAfter)
	fmt.Fprintf(
		&sb,
		"N-gram disruption: %d/%d windows (%.1f%%), est. signal retention: %.1f%%\n",
		rep.WindowsDisrupted,
		rep.WindowsTotal,
		rep.DisruptionRate*percentMultiplier,
		rep.EstimatedSignalRetention*percentMultiplier,
	)
	fmt.Fprintf(
		&sb,
		"Ops: restructure=%d reorder=%d substitute=%d delete=%d insert=%d\n",
		rep.OpCounts.Restructure,
		rep.OpCounts.Reorder,
		rep.OpCounts.Substitute,
		rep.OpCounts.Delete,
		rep.OpCounts.Insert,
	)
	if rep.Snapshot != "" {
		fmt.Fprintf(&sb, "Snapshot: %s\n", rep.Snapshot)
	}
	for _, p := range rep.Previews {
		fmt.Fprintf(&sb, "- Ch %d (%s ¶%d):\n    - %s\n    + %s\n", p.Chapter, p.SceneID, p.ParaIdx, p.Before, p.After)
	}
	return sb.String()
}

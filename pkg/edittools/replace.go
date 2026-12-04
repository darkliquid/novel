package edittools

import (
	"errors"
	"fmt"
	"strings"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

// ReplaceRule defines one targeted find-and-replace operation.
type ReplaceRule struct {
	From          string   `json:"from"                    yaml:"from"`
	To            string   `json:"to"                      yaml:"to"`
	WordBoundary  bool     `json:"wordBoundary,omitempty"  yaml:"word_boundary,omitempty"`
	Regex         bool     `json:"regex,omitempty"         yaml:"regex,omitempty"`
	IgnoreCase    bool     `json:"ignoreCase,omitempty"    yaml:"ignore_case,omitempty"`
	PreserveCase  bool     `json:"preserveCase,omitempty"  yaml:"preserve_case,omitempty"`
	Chapters      []string `json:"chapters,omitempty"      yaml:"chapters,omitempty"`
	Scenes        []string `json:"scenes,omitempty"        yaml:"scenes,omitempty"`
	ExpectMatches int      `json:"expectMatches,omitempty" yaml:"expect_matches,omitempty"`
	MaxMatches    int      `json:"maxMatches,omitempty"    yaml:"max_matches,omitempty"`
	MaxPerScene   int      `json:"maxPerScene,omitempty"   yaml:"max_per_scene,omitempty"`
}

// ReplaceSpec wraps a list of replacement rules loaded from JSON or YAML.
type ReplaceSpec struct {
	Rules []ReplaceRule `json:"rules" yaml:"rules"`
}

// ReplaceOptions configures a batch replacement run.
type ReplaceOptions struct {
	Rules        []ReplaceRule
	Chapters     []string
	Scenes       []string
	DryRun       bool
	ContextRunes int
	MaxPreviews  int
	Author       string
	IsAI         bool
	NoSnapshot   bool
}

// RuleMatchSummary reports match counts for a single replacement rule.
type RuleMatchSummary struct {
	Index          int    `json:"index"`
	From           string `json:"from"`
	To             string `json:"to"`
	Regex          bool   `json:"regex,omitempty"`
	WordBoundary   bool   `json:"wordBoundary,omitempty"`
	Matches        int    `json:"matches"`
	ScenesAffected int    `json:"scenesAffected"`
	ExpectMatches  int    `json:"expectMatches,omitempty"`
	MaxMatches     int    `json:"maxMatches,omitempty"`
}

// ReplacePreview shows one before/after excerpt produced by a replacement rule.
type ReplacePreview struct {
	RuleIndex  int    `json:"ruleIndex"`
	ChapterNum int    `json:"chapterNum"`
	SceneID    string `json:"sceneId"`
	ParaIdx    int    `json:"paragraphIndex"`
	Matched    string `json:"matched"`
	Before     string `json:"before"`
	After      string `json:"after"`
}

// ReplaceReport summarizes a dry-run or applied batch replacement.
type ReplaceReport struct {
	DryRun           bool               `json:"dryRun"`
	Snapshot         string             `json:"snapshot,omitempty"`
	RulesApplied     int                `json:"rulesApplied"`
	TotalMatches     int                `json:"totalMatches"`
	ChaptersChanged  int                `json:"chaptersChanged"`
	ScenesChanged    int                `json:"scenesChanged"`
	TotalWordsBefore int                `json:"totalWordsBefore"`
	TotalWordsAfter  int                `json:"totalWordsAfter"`
	RuleResults      []RuleMatchSummary `json:"ruleResults"`
	Previews         []ReplacePreview   `json:"previews,omitempty"`
	Warnings         []string           `json:"warnings,omitempty"`
}

// LoadReplaceSpec loads replacement rules from a JSON or YAML file supporting
// either an object ({rules: [...]}) or a bare array ([...]).
func LoadReplaceSpec(path string) ([]ReplaceRule, error) {
	var wrapped ReplaceSpec
	if err := LoadSpecFile(path, &wrapped); err == nil && len(wrapped.Rules) > 0 {
		return wrapped.Rules, nil
	}
	var direct []ReplaceRule
	if err := LoadSpecFile(path, &direct); err != nil {
		return nil, err
	}
	if len(direct) == 0 {
		return nil, fmt.Errorf("edittools: spec %q contains no replacement rules", path)
	}
	return direct, nil
}

type preparedChapter struct {
	chapter     core.Chapter
	beforePlain map[string]string
	dirty       bool
	dirtyScenes map[string]bool
}

// Replace executes a transactional batch find-and-replace across manuscript chapters.
// All match-count assertions (ExpectMatches, MaxMatches) are validated before any file
// is modified on disk.
func Replace(proj *storage.Project, opts ReplaceOptions) (ReplaceReport, error) {
	if len(opts.Rules) == 0 {
		return ReplaceReport{}, errors.New("edittools: at least one replacement rule is required")
	}
	ctxRunes := opts.ContextRunes
	if ctxRunes <= 0 {
		ctxRunes = defaultContextRunes
	}
	maxPreviews := opts.MaxPreviews
	if maxPreviews == 0 {
		maxPreviews = defaultMaxPreviews
	}

	allChapters, err := proj.LoadAllChapters()
	if err != nil {
		return ReplaceReport{}, fmt.Errorf("edittools: load chapters: %w", err)
	}
	targetChapters, err := FilterChapters(proj, allChapters, opts.Chapters)
	if err != nil {
		return ReplaceReport{}, err
	}
	globalSceneFilter, err := ResolveSceneIDSet(allChapters, opts.Scenes)
	if err != nil {
		return ReplaceReport{}, err
	}

	rep := ReplaceReport{
		DryRun:       opts.DryRun,
		RulesApplied: len(opts.Rules),
		RuleResults:  make([]RuleMatchSummary, len(opts.Rules)),
	}
	for _, ch := range allChapters {
		rep.TotalWordsBefore += ch.WordCount
	}

	plans, planIndex := buildChapterPlans(targetChapters)
	hasRegex := false

	for rIdx, rule := range opts.Rules {
		if rule.Regex {
			hasRegex = true
		}
		summary, previews, rErr := applyRuleToPlans(
			proj, allChapters, plans, planIndex, globalSceneFilter,
			rIdx, rule, ctxRunes, remainingPreviews(maxPreviews, len(rep.Previews)),
		)
		if rErr != nil {
			return ReplaceReport{}, rErr
		}
		rep.RuleResults[rIdx] = summary
		rep.TotalMatches += summary.Matches
		rep.Previews = append(rep.Previews, previews...)
	}

	if hasRegex {
		rep.Warnings = append(
			rep.Warnings,
			"Regex prose rules can create awkward phrasing if applied blindly; review --dry-run excerpts carefully.",
		)
	}

	wordsDelta, chChanged, scChanged := finalizePlanStats(plans)
	rep.ChaptersChanged = chChanged
	rep.ScenesChanged = scChanged
	rep.TotalWordsAfter = rep.TotalWordsBefore + wordsDelta

	if opts.DryRun || chChanged == 0 {
		return rep, nil
	}

	snapName, err := commitChapterPlans(proj, plans, "pre-edit-replace", opts.Author, opts.IsAI, opts.NoSnapshot)
	if err != nil {
		return ReplaceReport{}, err
	}
	rep.Snapshot = snapName
	total, err := proj.RecalcWordCount()
	if err == nil {
		rep.TotalWordsAfter = total
	}
	return rep, nil
}

func buildChapterPlans(chapters []core.Chapter) ([]*preparedChapter, map[string]*preparedChapter) {
	plans := make([]*preparedChapter, 0, len(chapters))
	byID := make(map[string]*preparedChapter, len(chapters))
	for _, ch := range chapters {
		copied := cloneChapter(ch)
		before := make(map[string]string, len(ch.Scenes))
		for _, sc := range ch.Scenes {
			before[sc.ID] = sc.PlainText
		}
		p := &preparedChapter{
			chapter:     copied,
			beforePlain: before,
			dirtyScenes: make(map[string]bool),
		}
		plans = append(plans, p)
		byID[ch.ID] = p
	}
	return plans, byID
}

func cloneChapter(ch core.Chapter) core.Chapter {
	out := ch
	out.Scenes = make([]core.Scene, len(ch.Scenes))
	for i, sc := range ch.Scenes {
		scCopy := sc
		scCopy.Paragraphs = make([]core.Paragraph, len(sc.Paragraphs))
		copy(scCopy.Paragraphs, sc.Paragraphs)
		out.Scenes[i] = scCopy
	}
	return out
}

func applyRuleToPlans(
	proj *storage.Project,
	allChapters []core.Chapter,
	plans []*preparedChapter,
	_ map[string]*preparedChapter,
	globalScenes map[string]bool,
	rIdx int,
	rule ReplaceRule,
	ctxRunes int,
	previewBudget int,
) (RuleMatchSummary, []ReplacePreview, error) {
	matcher, err := NewTextMatcher(MatchConfig{
		From:         rule.From,
		To:           rule.To,
		WordBoundary: rule.WordBoundary,
		Regex:        rule.Regex,
		IgnoreCase:   rule.IgnoreCase,
		PreserveCase: rule.PreserveCase,
	})
	if err != nil {
		return RuleMatchSummary{}, nil, fmt.Errorf("rule #%d: %w", rIdx+1, err)
	}

	ruleChapterSet, err := resolveRuleChapterSet(proj, allChapters, rule.Chapters)
	if err != nil {
		return RuleMatchSummary{}, nil, fmt.Errorf("rule #%d: %w", rIdx+1, err)
	}
	ruleSceneSet, err := ResolveSceneIDSet(allChapters, rule.Scenes)
	if err != nil {
		return RuleMatchSummary{}, nil, fmt.Errorf("rule #%d: %w", rIdx+1, err)
	}

	summary := RuleMatchSummary{
		Index:         rIdx + 1,
		From:          rule.From,
		To:            rule.To,
		Regex:         rule.Regex,
		WordBoundary:  rule.WordBoundary,
		ExpectMatches: rule.ExpectMatches,
		MaxMatches:    rule.MaxMatches,
	}
	var previews []ReplacePreview

	for _, plan := range plans {
		if len(ruleChapterSet) > 0 && !ruleChapterSet[plan.chapter.ID] {
			continue
		}
		hits, scenesHit, chPreviews, pErr := applyRuleToChapterPlan(
			plan, globalScenes, ruleSceneSet, matcher, rIdx+1, rule.MaxPerScene, ctxRunes, previewBudget-len(previews),
		)
		if pErr != nil {
			return RuleMatchSummary{}, nil, pErr
		}
		summary.Matches += hits
		summary.ScenesAffected += scenesHit
		previews = append(previews, chPreviews...)
	}

	if err := validateRuleMatchCounts(rIdx+1, rule, summary.Matches); err != nil {
		return RuleMatchSummary{}, nil, err
	}
	return summary, previews, nil
}

func applyRuleToChapterPlan(
	plan *preparedChapter,
	globalScenes, ruleSceneSet map[string]bool,
	matcher TextMatcher,
	ruleNum, maxPerScene, ctxRunes, previewBudget int,
) (int, int, []ReplacePreview, error) {
	totalHits := 0
	scenesHit := 0
	var previews []ReplacePreview
	for sIdx := range plan.chapter.Scenes {
		sc := &plan.chapter.Scenes[sIdx]
		if !sceneAllowed(sc.ID, globalScenes, ruleSceneSet) {
			continue
		}
		hits, scPreviews, err := applyMatcherToScene(
			plan.chapter.Number, sc, matcher, ruleNum, maxPerScene, ctxRunes, previewBudget-len(previews),
		)
		if err != nil {
			return 0, 0, nil, err
		}
		if hits == 0 {
			continue
		}
		totalHits += hits
		scenesHit++
		plan.dirty = true
		plan.dirtyScenes[sc.ID] = true
		previews = append(previews, scPreviews...)
	}
	return totalHits, scenesHit, previews, nil
}

func sceneAllowed(sceneID string, globalScenes, ruleScenes map[string]bool) bool {
	if len(globalScenes) > 0 && !globalScenes[sceneID] {
		return false
	}
	if len(ruleScenes) > 0 && !ruleScenes[sceneID] {
		return false
	}
	return true
}

func validateRuleMatchCounts(ruleNum int, rule ReplaceRule, matches int) error {
	if rule.ExpectMatches > 0 && matches != rule.ExpectMatches {
		return fmt.Errorf(
			"edittools: rule #%d (%q) matched %d time(s), expected exactly %d; aborting without changes",
			ruleNum, rule.From, matches, rule.ExpectMatches,
		)
	}
	if rule.MaxMatches > 0 && matches > rule.MaxMatches {
		return fmt.Errorf(
			"edittools: rule #%d (%q) matched %d time(s), exceeding maxMatches=%d; aborting without changes",
			ruleNum, rule.From, matches, rule.MaxMatches,
		)
	}
	return nil
}

func resolveRuleChapterSet(
	proj *storage.Project,
	allChapters []core.Chapter,
	refs []string,
) (map[string]bool, error) {
	if len(refs) == 0 {
		return map[string]bool{}, nil
	}
	matched, err := FilterChapters(proj, allChapters, refs)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(matched))
	for _, ch := range matched {
		set[ch.ID] = true
	}
	return set, nil
}

func applyMatcherToScene(
	chapterNum int,
	sc *core.Scene,
	matcher TextMatcher,
	ruleNum, maxPerScene, ctxRunes, previewBudget int,
) (int, []ReplacePreview, error) {
	totalHits := 0
	var previews []ReplacePreview
	for pIdx := range sc.Paragraphs {
		limit := 0
		if maxPerScene > 0 {
			limit = maxPerScene - totalHits
			if limit <= 0 {
				break
			}
		}
		p := &sc.Paragraphs[pIdx]
		updatedHTML, occs, err := replaceParagraphContent(p, matcher, limit, ctxRunes)
		if err != nil {
			return 0, nil, err
		}
		if len(occs) == 0 {
			continue
		}
		p.HTML = updatedHTML
		if reparsed, pErr := storage.ParseNEOHTML(sc.ChapterID, chapterNum, updatedHTML); pErr == nil &&
			len(reparsed) > 0 && len(reparsed[0].Paragraphs) > 0 {
			p.PlainText = reparsed[0].Paragraphs[0].PlainText
			p.EntityRefs = reparsed[0].Paragraphs[0].EntityRefs
		}
		totalHits += len(occs)
		for _, occ := range occs {
			if previewBudget >= 0 && len(previews) >= previewBudget {
				break
			}
			previews = append(previews, ReplacePreview{
				RuleIndex:  ruleNum,
				ChapterNum: chapterNum,
				SceneID:    sc.ID,
				ParaIdx:    pIdx,
				Matched:    occ.Matched,
				Before:     occ.Before,
				After:      occ.After,
			})
		}
	}
	return totalHits, previews, nil
}

func replaceParagraphContent(
	p *core.Paragraph,
	matcher TextMatcher,
	limit, ctxRunes int,
) (string, []MatchOccurrence, error) {
	if strings.TrimSpace(p.HTML) != "" {
		return ReplaceHTML(p.HTML, matcher, limit, ctxRunes)
	}
	updated, occs := ReplacePlain(p.PlainText, matcher, limit, ctxRunes)
	if len(occs) == 0 {
		return p.HTML, nil, nil
	}
	p.PlainText = updated
	htmlStr, err := storage.MarkdownToNEOHTML(updated)
	if err != nil {
		return "", nil, err
	}
	return htmlStr, occs, nil
}

func finalizePlanStats(plans []*preparedChapter) (int, int, int) {
	wordsDelta := 0
	chaptersChanged := 0
	scenesChanged := 0
	for _, plan := range plans {
		if !plan.dirty {
			continue
		}
		chaptersChanged++
		scenesChanged += len(plan.dirtyScenes)
		afterChapterWords := 0
		for _, sc := range plan.chapter.Scenes {
			for _, p := range sc.Paragraphs {
				afterChapterWords += storage.CountWords(p.PlainText)
			}
		}
		wordsDelta += afterChapterWords - plan.chapter.WordCount
	}
	return wordsDelta, chaptersChanged, scenesChanged
}

func commitChapterPlans(
	proj *storage.Project,
	plans []*preparedChapter,
	snapKind, author string,
	isAI, noSnapshot bool,
) (string, error) {
	var snapName string
	if !noSnapshot {
		snap, err := snapshot.CreateSnapshot(proj, snapKind)
		if err != nil {
			return "", fmt.Errorf("edittools: create %s snapshot: %w", snapKind, err)
		}
		snapName = snap.Name
	}
	actor, mode := resolveAttributionActorMode(isAI)
	resolvedAuthor := attribution.ResolveAuthor(proj, author)

	for _, plan := range plans {
		if !plan.dirty {
			continue
		}
		if _, err := snapshot.SaveChapterVersion(proj, plan.chapter.ID, snapKind); err != nil {
			return snapName, fmt.Errorf("edittools: save chapter version %s: %w", plan.chapter.ID, err)
		}
		for scID := range plan.dirtyScenes {
			_, _ = attribution.StampTargetUntrackedAsHuman(proj, scID, plan.beforePlain[scID], resolvedAuthor)
		}
		if _, err := proj.SaveChapter(plan.chapter.ID, plan.chapter.Scenes); err != nil {
			return snapName, fmt.Errorf("edittools: save chapter %s: %w", plan.chapter.ID, err)
		}
		if reloaded, rErr := proj.LoadChapter(plan.chapter.ID, plan.chapter.Number); rErr == nil {
			for _, sc := range reloaded.Scenes {
				if !plan.dirtyScenes[sc.ID] {
					continue
				}
				_, _ = attribution.RecordDiff(
					proj, sc.ID, plan.beforePlain[sc.ID], sc.PlainText,
					resolvedAuthor, actor, mode,
				)
			}
		}
	}
	return snapName, nil
}

func remainingPreviews(maxPreviews, current int) int {
	if maxPreviews < 0 {
		return -1
	}
	rem := maxPreviews - current
	if rem < 0 {
		return 0
	}
	return rem
}

// FormatReplaceText formats a ReplaceReport as readable terminal text.
func FormatReplaceText(rep ReplaceReport) string {
	var sb strings.Builder
	mode := modeApplied
	if rep.DryRun {
		mode = modeDryRun
	}
	fmt.Fprintf(
		&sb,
		"# Batch Replace (%s): %d match(es) across %d chapter(s), %d scene(s) | words %d -> %d (%+d)\n",
		mode,
		rep.TotalMatches,
		rep.ChaptersChanged,
		rep.ScenesChanged,
		rep.TotalWordsBefore,
		rep.TotalWordsAfter,
		rep.TotalWordsAfter-rep.TotalWordsBefore,
	)
	if rep.Snapshot != "" {
		fmt.Fprintf(&sb, "Snapshot: %s\n", rep.Snapshot)
	}
	for _, w := range rep.Warnings {
		fmt.Fprintf(&sb, "Warning: %s\n", w)
	}
	for _, r := range rep.RuleResults {
		fmt.Fprintf(&sb, "- Rule #%d (%q -> %q): %d match(es) in %d scene(s)\n",
			r.Index, r.From, r.To, r.Matches, r.ScenesAffected)
	}
	if len(rep.Previews) > 0 {
		sb.WriteString("\n## Previews\n")
		for _, pv := range rep.Previews {
			fmt.Fprintf(&sb, "- [r%d ch%d %s ¶%d]\n  - %s\n  + %s\n",
				pv.RuleIndex, pv.ChapterNum, pv.SceneID, pv.ParaIdx, pv.Before, pv.After)
		}
	}
	return sb.String()
}

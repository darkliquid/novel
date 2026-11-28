package stats

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/attribution"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/outline"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

// Granularity selects the structural unit level for breakdown or comparison.
type Granularity string

const (
	GranularityNovel   Granularity = "novel"
	GranularityAct     Granularity = "act"
	GranularityChapter Granularity = "chapter"
	GranularityScene   Granularity = "scene"
	GranularityAll     Granularity = "all"

	pctScaleFactor    = 100.0
	minStdDevEps      = 1e-6
	driftMetricCnt    = 4.0
	minDriftGroupSize = 2
)

// UnitStats captures readability and stylometric metrics for one structural unit
// (the entire novel, an act/beat group, a chapter, or an individual scene).
type UnitStats struct {
	Granularity  Granularity             `json:"granularity"`
	Index        int                     `json:"index"`
	ID           string                  `json:"id"`
	Title        string                  `json:"title"`
	ParentID     string                  `json:"parentId,omitempty"`
	WordCount    int                     `json:"wordCount"`
	WordSharePct float64                 `json:"wordSharePct"`
	VoiceDriftZ  float64                 `json:"voiceDriftZ,omitempty"`
	Readability  ReadabilityReport       `json:"readability"`
	Stylometrics StylometricsReport      `json:"stylometrics"`
	Attribution  attribution.UnitSummary `json:"attribution,omitzero"`
}

// GranularStatsReport holds hierarchical breakdowns across all structural levels.
type GranularStatsReport struct {
	ProjectTitle string      `json:"projectTitle"`
	Framework    string      `json:"framework"`
	Novel        UnitStats   `json:"novel"`
	Acts         []UnitStats `json:"acts,omitempty"`
	Chapters     []UnitStats `json:"chapters,omitempty"`
	Scenes       []UnitStats `json:"scenes,omitempty"`
}

// SelectUnits returns the slice of UnitStats matching gran (or all flattened when GranularityAll).
func (r GranularStatsReport) SelectUnits(gran Granularity) []UnitStats {
	switch gran {
	case GranularityNovel:
		return []UnitStats{r.Novel}
	case GranularityAct:
		return r.Acts
	case GranularityChapter:
		return r.Chapters
	case GranularityScene:
		return r.Scenes
	case GranularityAll:
		out := make([]UnitStats, 0, 1+len(r.Acts)+len(r.Chapters)+len(r.Scenes))
		out = append(out, r.Novel)
		out = append(out, r.Acts...)
		out = append(out, r.Chapters...)
		out = append(out, r.Scenes...)
		return out
	default:
		return r.Chapters
	}
}

// ComputeGranularStats calculates readability and stylometric breakdowns at
// novel, act, chapter, and scene granularities, plus voice drift z-scores.
func ComputeGranularStats(proj *storage.Project, framework string) (GranularStatsReport, error) {
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return GranularStatsReport{}, err
	}
	fw := resolveFramework(proj, framework)
	return computeGranularFromChapters(proj, chapters, fw), nil
}

func resolveFramework(proj *storage.Project, framework string) string {
	if framework != "" {
		return framework
	}
	if proj.Manifest.Novel != nil && proj.Manifest.Novel.ActiveOutline != "" {
		return proj.Manifest.Novel.ActiveOutline
	}
	return "three-act"
}

func computeGranularFromChapters(
	proj *storage.Project,
	chapters []core.Chapter,
	framework string,
) GranularStatsReport {
	var allParts []string
	totalWords := 0
	for _, ch := range chapters {
		totalWords += ch.WordCount
		for _, sc := range ch.Scenes {
			if strings.TrimSpace(sc.PlainText) != "" {
				allParts = append(allParts, sc.PlainText)
			}
		}
	}

	novelUnit := buildUnitStats(
		GranularityNovel, 1, proj.Manifest.ID, proj.Manifest.Title, "",
		strings.Join(allParts, "\n\n"), totalWords,
	)

	chUnits, scUnits := buildChapterAndSceneUnits(chapters, totalWords)
	actUnits := buildActUnits(proj, framework, chapters, totalWords)
	applyVoiceDriftZ(scUnits, chUnits)

	attrIdx, _ := attribution.LoadIndex(proj)
	defaultAuthor := attribution.ResolveAuthor(proj, "")
	if attrIdx != nil {
		novelUnit.Attribution, _ = attrIdx.AnalyzePlain(
			proj.Manifest.ID,
			proj.Manifest.Title,
			strings.Join(allParts, "\n\n"),
			defaultAuthor,
		)
		attachAttributionToUnits(attrIdx, defaultAuthor, chUnits, chapters)
		attachSceneAttribution(attrIdx, defaultAuthor, scUnits, chapters)
	}

	return GranularStatsReport{
		ProjectTitle: proj.Manifest.Title,
		Framework:    framework,
		Novel:        novelUnit,
		Acts:         actUnits,
		Chapters:     chUnits,
		Scenes:       scUnits,
	}
}

func buildChapterAndSceneUnits(chapters []core.Chapter, totalWords int) ([]UnitStats, []UnitStats) {
	chUnits := make([]UnitStats, 0, len(chapters))
	var scUnits []UnitStats

	for chIdx, ch := range chapters {
		var chParts []string
		for _, sc := range ch.Scenes {
			title := sc.Title
			if title == "" {
				title = fmt.Sprintf("Scene %d", sc.GlobalNum)
			}
			scUnits = append(scUnits, buildUnitStats(
				GranularityScene, sc.GlobalNum, sc.ID, title, ch.ID,
				sc.PlainText, totalWords,
			))
			if strings.TrimSpace(sc.PlainText) != "" {
				chParts = append(chParts, sc.PlainText)
			}
		}
		chUnits = append(chUnits, buildUnitStats(
			GranularityChapter, chIdx+1, ch.ID, ch.Title, "",
			strings.Join(chParts, "\n\n"), totalWords,
		))
	}
	return chUnits, scUnits
}

func buildUnitStats(
	gran Granularity,
	idx int,
	id, title, parentID, plain string,
	totalWords int,
) UnitStats {
	read := ComputeReadability(plain)
	styl := AnalyzeStylometrics(plain)
	share := 0.0
	if totalWords > 0 {
		share = round2(pctScaleFactor * float64(styl.WordCount) / float64(totalWords))
	}
	return UnitStats{
		Granularity:  gran,
		Index:        idx,
		ID:           id,
		Title:        title,
		ParentID:     parentID,
		WordCount:    styl.WordCount,
		WordSharePct: share,
		Readability:  read,
		Stylometrics: styl,
	}
}

func buildActUnits(
	proj *storage.Project,
	framework string,
	chapters []core.Chapter,
	totalWords int,
) []UnitStats {
	tpl := outline.Templates()[framework]
	if len(tpl.Beats) == 0 {
		return nil
	}

	sceneTextByID := make(map[string]string)
	var orderedScenes []core.Scene
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			sceneTextByID[sc.ID] = sc.PlainText
			orderedScenes = append(orderedScenes, sc)
		}
	}

	// Use saved outline assignments read-only if outlines/<fw>.json exists on disk.
	outlinePath := filepath.Join(proj.Root, "outlines", framework+".json")
	if _, err := os.Stat(outlinePath); err == nil {
		if out, lErr := outline.LoadOutline(proj, framework); lErr == nil && hasAnyBeatAssignment(out) {
			return unitsFromOutlineAssignments(out, tpl, sceneTextByID, totalWords)
		}
	}
	return unitsFromTemplatePct(tpl, orderedScenes, totalWords)
}

func hasAnyBeatAssignment(out outline.Outline) bool {
	for _, a := range out.Assignments {
		if len(a.SceneIDs) > 0 {
			return true
		}
	}
	return false
}

func unitsFromOutlineAssignments(
	out outline.Outline,
	tpl outline.FrameworkTemplate,
	sceneTextByID map[string]string,
	totalWords int,
) []UnitStats {
	nameByID := make(map[string]string, len(tpl.Beats))
	for _, b := range tpl.Beats {
		nameByID[b.ID] = b.Name
	}
	units := make([]UnitStats, 0, len(out.Assignments))
	for idx, a := range out.Assignments {
		var parts []string
		for _, sid := range a.SceneIDs {
			if txt := strings.TrimSpace(sceneTextByID[sid]); txt != "" {
				parts = append(parts, txt)
			}
		}
		name := nameByID[a.BeatID]
		if name == "" {
			name = a.BeatID
		}
		units = append(units, buildUnitStats(
			GranularityAct, idx+1, a.BeatID, name, out.Framework,
			strings.Join(parts, "\n\n"), totalWords,
		))
	}
	return units
}

func unitsFromTemplatePct(
	tpl outline.FrameworkTemplate,
	scenes []core.Scene,
	totalWords int,
) []UnitStats {
	type actRange struct {
		id    string
		name  string
		parts []string
	}
	ranges := make([]actRange, len(tpl.Beats))
	for i, b := range tpl.Beats {
		ranges[i] = actRange{id: b.ID, name: b.Name}
	}

	cumWords := 0
	for _, sc := range scenes {
		midPct := 0.0
		if totalWords > 0 {
			midWords := float64(cumWords) + float64(sc.WordCount)/float64(medianDivisor)
			midPct = pctScaleFactor * midWords / float64(totalWords)
		}
		cumWords += sc.WordCount
		bucket := pickBeatBucket(tpl.Beats, midPct)
		if strings.TrimSpace(sc.PlainText) != "" {
			ranges[bucket].parts = append(ranges[bucket].parts, sc.PlainText)
		}
	}

	units := make([]UnitStats, 0, len(ranges))
	for idx, r := range ranges {
		units = append(units, buildUnitStats(
			GranularityAct, idx+1, r.id, r.name, tpl.ID,
			strings.Join(r.parts, "\n\n"), totalWords,
		))
	}
	return units
}

func pickBeatBucket(beats []outline.BeatTemplate, pct float64) int {
	for i, b := range beats {
		if pct >= b.TargetStart && (pct < b.TargetEnd || i == len(beats)-1) {
			return i
		}
	}
	return len(beats) - 1
}

func applyVoiceDriftZ(groups ...[]UnitStats) {
	for _, list := range groups {
		computeGroupVoiceDrift(list)
	}
}

func computeGroupVoiceDrift(units []UnitStats) {
	if len(units) < minDriftGroupSize {
		return
	}
	meanS, stdS := meanStd(units, func(u UnitStats) float64 { return u.Stylometrics.SentenceLength.Avg })
	meanB, stdB := meanStd(units, func(u UnitStats) float64 { return u.Stylometrics.SentenceLength.Burstiness })
	meanM, stdM := meanStd(units, func(u UnitStats) float64 { return u.Stylometrics.MATTR100 })
	meanD, stdD := meanStd(units, func(u UnitStats) float64 { return u.Stylometrics.DialogueRatioPct })

	for i := range units {
		u := units[i]
		z := absZ(u.Stylometrics.SentenceLength.Avg, meanS, stdS) +
			absZ(u.Stylometrics.SentenceLength.Burstiness, meanB, stdB) +
			absZ(u.Stylometrics.MATTR100, meanM, stdM) +
			absZ(u.Stylometrics.DialogueRatioPct, meanD, stdD)
		units[i].VoiceDriftZ = round2(z / driftMetricCnt)
	}
}

func meanStd(units []UnitStats, fn func(UnitStats) float64) (float64, float64) {
	n := float64(len(units))
	sum := 0.0
	for _, u := range units {
		sum += fn(u)
	}
	mean := sum / n
	sq := 0.0
	for _, u := range units {
		d := fn(u) - mean
		sq += d * d
	}
	return mean, math.Sqrt(sq / n)
}

func absZ(v, mean, std float64) float64 {
	if std < minStdDevEps {
		return 0
	}
	return math.Abs(v-mean) / std
}

func attachAttributionToUnits(
	idx *attribution.Index,
	defaultAuthor string,
	chUnits []UnitStats,
	chapters []core.Chapter,
) {
	for i, ch := range chapters {
		if i >= len(chUnits) {
			break
		}
		var parts []string
		for _, sc := range ch.Scenes {
			if strings.TrimSpace(sc.PlainText) != "" {
				parts = append(parts, sc.PlainText)
			}
		}
		chUnits[i].Attribution, _ = idx.AnalyzePlain(ch.ID, ch.Title, strings.Join(parts, "\n\n"), defaultAuthor)
	}
}

func attachSceneAttribution(
	idx *attribution.Index,
	defaultAuthor string,
	scUnits []UnitStats,
	chapters []core.Chapter,
) {
	scIdx := 0
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			if scIdx >= len(scUnits) {
				return
			}
			scUnits[scIdx].Attribution, _ = idx.AnalyzePlain(sc.ID, sc.Title, sc.PlainText, defaultAuthor)
			scIdx++
		}
	}
}

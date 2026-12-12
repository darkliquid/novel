package stats

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/nlp"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const minTrajectoryUnits = 2

// MetricDelta captures changes between two ordered units (e.g., scene N -> scene N+1)
// or between two snapshots of the same structural unit.
type MetricDelta struct {
	FromID             string  `json:"fromId"`
	FromTitle          string  `json:"fromTitle"`
	ToID               string  `json:"toId"`
	ToTitle            string  `json:"toTitle"`
	FromWords          int     `json:"fromWords"`
	ToWords            int     `json:"toWords"`
	WordCountDelta     int     `json:"wordCountDelta"`
	AvgSentLenDelta    float64 `json:"avgSentLenDelta"`
	BurstinessDelta    float64 `json:"burstinessDelta"`
	MATTRDelta         float64 `json:"mattrDelta"`
	DialogueDeltaPct   float64 `json:"dialogueDeltaPct"`
	FleschEaseDelta    float64 `json:"fleschEaseDelta"`
	FKGradeDelta       float64 `json:"fkGradeDelta"`
	EmDashesPer1KDiff  float64 `json:"emDashesPer1kDelta"`
	ModifierRatioDelta float64 `json:"modifierRatioDelta,omitempty"`
	PassivePer1KDelta  float64 `json:"passivePer1kDelta,omitempty"`
}

// SnapshotComparisonReport summarizes version-to-version metric evolution at
// overall novel level plus matched structural units.
type SnapshotComparisonReport struct {
	FromRef     string        `json:"fromRef"`
	ToRef       string        `json:"toRef"`
	Granularity Granularity   `json:"granularity"`
	Overall     MetricDelta   `json:"overall"`
	UnitDeltas  []MetricDelta `json:"unitDeltas,omitempty"`
}

// ComputeSequentialTrajectory produces adjacent step deltas across ordered units
// (scene-to-scene, chapter-to-chapter, or act-to-act).
func ComputeSequentialTrajectory(units []UnitStats) []MetricDelta {
	if len(units) < minTrajectoryUnits {
		return nil
	}
	deltas := make([]MetricDelta, 0, len(units)-1)
	for i := 1; i < len(units); i++ {
		deltas = append(deltas, diffUnits(units[i-1], units[i]))
	}
	return deltas
}

// CompareVersions compares two project states (snapshot ref or "working")
// across the manuscript and matched units at gran.
func CompareVersions(proj *storage.Project, fromRef, toRef string, gran Granularity) (SnapshotComparisonReport, error) {
	return compareVersions(proj, fromRef, toRef, gran, nil)
}

// CompareVersionsWithPOS compares two project states including opt-in POS texture
// deltas (ModifierRatioDelta, PassivePer1KDelta) using a single reusable tagger.
func CompareVersionsWithPOS(
	proj *storage.Project,
	fromRef, toRef string,
	gran Granularity,
	tagger *nlp.Tagger,
) (SnapshotComparisonReport, error) {
	if tagger == nil {
		tagger = nlp.NewTagger()
	}
	return compareVersions(proj, fromRef, toRef, gran, tagger)
}

func compareVersions(
	proj *storage.Project,
	fromRef, toRef string,
	gran Granularity,
	tagger *nlp.Tagger,
) (SnapshotComparisonReport, error) {
	if gran == "" || gran == GranularityAll {
		gran = GranularityChapter
	}
	fromChs, fromName, err := LoadChaptersAtRef(proj, fromRef)
	if err != nil {
		return SnapshotComparisonReport{}, err
	}
	toChs, toName, err := LoadChaptersAtRef(proj, toRef)
	if err != nil {
		return SnapshotComparisonReport{}, err
	}

	fw := resolveFramework(proj, "")
	fromRep := computeGranularFromChapters(proj, fromChs, fw, tagger)
	toRep := computeGranularFromChapters(proj, toChs, fw, tagger)

	overall := diffUnits(fromRep.Novel, toRep.Novel)
	var unitDeltas []MetricDelta
	if gran != GranularityNovel {
		unitDeltas = diffUnitLists(fromRep.SelectUnits(gran), toRep.SelectUnits(gran))
	}

	return SnapshotComparisonReport{
		FromRef:     fromName,
		ToRef:       toName,
		Granularity: gran,
		Overall:     overall,
		UnitDeltas:  unitDeltas,
	}, nil
}

// LoadChaptersAtRef resolves a ref ("working"/"current", "latest", "earliest",
// or snapshot directory name/prefix) and parses its chapters without modifying disk.
func LoadChaptersAtRef(proj *storage.Project, ref string) ([]core.Chapter, string, error) {
	norm := strings.TrimSpace(ref)
	if norm == "" || strings.EqualFold(norm, "working") || strings.EqualFold(norm, "current") {
		chs, err := proj.LoadAllChapters()
		return chs, "working", err
	}

	infos, err := snapshot.ListSnapshots(proj)
	if err != nil {
		return nil, "", err
	}
	if len(infos) == 0 {
		return nil, "", errors.New("stats: no snapshots available to compare")
	}

	target, err := pickSnapshotInfo(infos, norm)
	if err != nil {
		return nil, "", err
	}
	chs, err := loadSnapshotChapters(target)
	if err != nil {
		return nil, "", err
	}
	return chs, target.Name, nil
}

func pickSnapshotInfo(infos []snapshot.Info, norm string) (snapshot.Info, error) {
	switch strings.ToLower(norm) {
	case "latest", "head":
		return infos[0], nil
	case "earliest", "first", "base":
		return infos[len(infos)-1], nil
	default:
		for _, info := range infos {
			if info.Name == norm || strings.HasPrefix(info.Name, norm) {
				return info, nil
			}
		}
		return snapshot.Info{}, fmt.Errorf("stats: snapshot %q not found", norm)
	}
}

func loadSnapshotChapters(info snapshot.Info) ([]core.Chapter, error) {
	mBytes, err := os.ReadFile(filepath.Join(info.Path, "snapshot.json"))
	if err != nil {
		return nil, fmt.Errorf("stats: read snapshot manifest: %w", err)
	}
	var m snapshot.NEOSnapshotManifest
	if err := json.Unmarshal(mBytes, &m); err != nil {
		return nil, fmt.Errorf("stats: parse snapshot manifest: %w", err)
	}

	chapters := make([]core.Chapter, 0, len(m.ChapterOrder))
	globalScene := 0
	for idx, chID := range m.ChapterOrder {
		ch, cErr := loadOneSnapshotChapter(info.Path, chID, idx+1, m.ChapterTitles[chID], &globalScene)
		if cErr != nil {
			return nil, cErr
		}
		chapters = append(chapters, ch)
	}
	return chapters, nil
}

func loadOneSnapshotChapter(
	snapPath, chID string,
	chNum int,
	title string,
	globalScene *int,
) (core.Chapter, error) {
	var raw string
	format := core.ProseFormatNEOHTML
	for _, cand := range []struct {
		ext string
		fmt core.ProseFormat
	}{
		{".html", core.ProseFormatNEOHTML},
		{".md", core.ProseFormatMarkdown},
	} {
		data, err := os.ReadFile(filepath.Join(snapPath, chID+cand.ext))
		if err == nil {
			raw = string(data)
			format = cand.fmt
			break
		}
	}

	scenes, err := storage.ParseChapterContent(chID, chNum, raw, format)
	if err != nil {
		return core.Chapter{}, err
	}
	words := 0
	for i := range scenes {
		*globalScene++
		scenes[i].GlobalNum = *globalScene
		words += scenes[i].WordCount
	}
	if title == "" {
		title = fmt.Sprintf("Chapter %d", chNum)
	}
	return core.Chapter{
		ID:         chID,
		Number:     chNum,
		Title:      title,
		RawContent: raw,
		WordCount:  words,
		Scenes:     scenes,
	}, nil
}

func diffUnitLists(fromList, toList []UnitStats) []MetricDelta {
	fromByID := make(map[string]UnitStats, len(fromList))
	for _, u := range fromList {
		fromByID[u.ID] = u
	}

	seen := make(map[string]bool, len(toList))
	deltas := make([]MetricDelta, 0, max(len(fromList), len(toList)))
	for _, toU := range toList {
		fromU := fromByID[toU.ID]
		if fromU.ID == "" {
			fromU = UnitStats{Granularity: toU.Granularity, ID: "(new)", Title: "(added)"}
		} else {
			seen[toU.ID] = true
		}
		deltas = append(deltas, diffUnits(fromU, toU))
	}
	for _, fromU := range fromList {
		if seen[fromU.ID] {
			continue
		}
		deltas = append(deltas, diffUnits(fromU, UnitStats{
			Granularity: fromU.Granularity,
			ID:          "(removed)",
			Title:       "(removed)",
		}))
	}
	return deltas
}

func diffUnits(a, b UnitStats) MetricDelta {
	delta := MetricDelta{
		FromID:            a.ID,
		FromTitle:         a.Title,
		ToID:              b.ID,
		ToTitle:           b.Title,
		FromWords:         a.WordCount,
		ToWords:           b.WordCount,
		WordCountDelta:    b.WordCount - a.WordCount,
		AvgSentLenDelta:   round2(b.Stylometrics.SentenceLength.Avg - a.Stylometrics.SentenceLength.Avg),
		BurstinessDelta:   round3(b.Stylometrics.SentenceLength.Burstiness - a.Stylometrics.SentenceLength.Burstiness),
		MATTRDelta:        round4(b.Stylometrics.MATTR100 - a.Stylometrics.MATTR100),
		DialogueDeltaPct:  round1(b.Stylometrics.DialogueRatioPct - a.Stylometrics.DialogueRatioPct),
		FleschEaseDelta:   round2(b.Readability.FleschReadingEase - a.Readability.FleschReadingEase),
		FKGradeDelta:      round2(b.Readability.FleschKincaidGrade - a.Readability.FleschKincaidGrade),
		EmDashesPer1KDiff: round2(b.Stylometrics.EmDashesPer1K - a.Stylometrics.EmDashesPer1K),
	}
	if a.Stylometrics.POS != nil && b.Stylometrics.POS != nil {
		delta.ModifierRatioDelta = round3(b.Stylometrics.POS.ModifierRatio - a.Stylometrics.POS.ModifierRatio)
		delta.PassivePer1KDelta = round2(b.Stylometrics.POS.PassivePer1K - a.Stylometrics.POS.PassivePer1K)
	}
	return delta
}

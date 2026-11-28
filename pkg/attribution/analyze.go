package attribution

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	pctScale                = 100.0
	round2Scale             = 100.0
	minHumanEditedOverlap   = 0.25
	distinctAuthorThreshold = 2
)

// AuthorMetrics captures human/AI word counts for a single author.
type AuthorMetrics struct {
	Author             string  `json:"author"`
	HumanWords         int     `json:"humanWords"`
	AIWords            int     `json:"aiWords"`
	HumanEditedAIWords int     `json:"humanEditedAiWords"`
	TotalWords         int     `json:"totalWords"`
	SharePct           float64 `json:"sharePct"`
	AISharePct         float64 `json:"aiSharePct"`
}

// UnitSummary aggregates 2D attribution metrics for a scene, chapter, note, or full project.
type UnitSummary struct {
	TargetID           string          `json:"targetId,omitempty"`
	Title              string          `json:"title,omitempty"`
	TotalWords         int             `json:"totalWords"`
	HumanWords         int             `json:"humanWords"`
	AIWords            int             `json:"aiWords"`
	HumanEditedAIWords int             `json:"humanEditedAiWords"`
	AISharePct         float64         `json:"aiSharePct"`
	MultiAuthor        bool            `json:"multiAuthor,omitempty"`
	Contributors       []string        `json:"contributors,omitempty"`
	ByAuthor           []AuthorMetrics `json:"byAuthor,omitempty"`
}

// SentenceResult records the classified provenance of one sentence.
type SentenceResult struct {
	Text           string        `json:"text"`
	Words          int           `json:"words"`
	Class          SentenceClass `json:"class"`
	Author         string        `json:"author"`
	AIAuthor       string        `json:"aiAuthor,omitempty"`
	Actor          string        `json:"actor,omitempty"`
	ShingleOverlap float64       `json:"shingleOverlap,omitempty"`
}

// ProjectReport summarizes attribution across chapters, scenes, and Story Bible notes.
type ProjectReport struct {
	ProjectTitle string        `json:"projectTitle"`
	Overall      UnitSummary   `json:"overall"`
	NotesOverall UnitSummary   `json:"notesOverall"`
	Chapters     []UnitSummary `json:"chapters,omitempty"`
	Scenes       []UnitSummary `json:"scenes,omitempty"`
	Notes        []UnitSummary `json:"notes,omitempty"`
}

// AnalyzePlain classifies each sentence in plain text against the attribution index.
func (idx *Index) AnalyzePlain(targetID, title, plain, defaultHumanAuthor string) (UnitSummary, []SentenceResult) {
	if defaultHumanAuthor == "" {
		defaultHumanAuthor = "author"
	}
	sentences := SplitSentences(plain)
	results := make([]SentenceResult, 0, len(sentences))
	acc := newUnitAccumulator(targetID, title)

	for _, s := range sentences {
		res := idx.classifySentence(targetID, s, defaultHumanAuthor)
		if res.Words == 0 {
			continue
		}
		results = append(results, res)
		acc.addSentence(res)
	}
	return acc.finish(), results
}

func (idx *Index) classifySentence(targetID, s, defaultHumanAuthor string) SentenceResult {
	words := CountWords(s)
	hash := SentenceDigest(s)

	if ent, ok := idx.BySentence[hash]; ok {
		if ent.Mode == ModeAI {
			return SentenceResult{
				Text:   s,
				Words:  words,
				Class:  ClassAI,
				Author: ent.Author,
				Actor:  ent.Actor,
			}
		}
		if ent.Mode == ModeHuman {
			if bestEnt, overlap := idx.bestAIShingleMatch(targetID, s); overlap >= minHumanEditedOverlap {
				return SentenceResult{
					Text:           s,
					Words:          words,
					Class:          ClassHumanEditedAI,
					Author:         ent.Author,
					AIAuthor:       bestEnt.Author,
					Actor:          ent.Actor,
					ShingleOverlap: round2(overlap * pctScale),
				}
			}
		}
		return SentenceResult{
			Text:   s,
			Words:  words,
			Class:  ClassHuman,
			Author: ent.Author,
			Actor:  ent.Actor,
		}
	}

	bestEnt, overlap := idx.bestAIShingleMatch(targetID, s)
	if overlap >= minHumanEditedOverlap {
		return SentenceResult{
			Text:           s,
			Words:          words,
			Class:          ClassHumanEditedAI,
			Author:         defaultHumanAuthor,
			AIAuthor:       bestEnt.Author,
			Actor:          bestEnt.Actor,
			ShingleOverlap: round2(overlap * pctScale),
		}
	}

	return SentenceResult{
		Text:   s,
		Words:  words,
		Class:  ClassHuman,
		Author: defaultHumanAuthor,
	}
}

func (idx *Index) bestAIShingleMatch(targetID, sentence string) (Entry, float64) {
	shingles := SentenceShingles(sentence)
	if len(shingles) == 0 || len(idx.AIEntries) == 0 {
		return Entry{}, 0
	}
	qSet := make(map[uint64]bool, len(shingles))
	for _, h := range shingles {
		qSet[h] = true
	}

	bestScore := 0.0
	var bestEntry Entry
	for _, aiEnt := range idx.AIEntries {
		if targetID != "" && aiEnt.TargetID != "" && aiEnt.TargetID != targetID {
			continue
		}
		matches := 0
		for _, h := range aiEnt.Shingles {
			if qSet[h] {
				matches++
			}
		}
		denom := min(len(shingles), len(aiEnt.Shingles))
		if denom == 0 {
			continue
		}
		ratio := float64(matches) / float64(denom)
		if ratio > bestScore {
			bestScore = ratio
			bestEntry = aiEnt
		}
	}
	return bestEntry, bestScore
}

// AnalyzeProject computes 2D attribution across all chapters, scenes, and Bible notes.
func AnalyzeProject(proj *storage.Project) (ProjectReport, error) {
	idx, err := LoadIndex(proj)
	if err != nil {
		return ProjectReport{}, err
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return ProjectReport{}, err
	}
	defaultAuthor := ResolveAuthor(proj, "")

	overallAcc := newUnitAccumulator(proj.Manifest.ID, proj.Manifest.Title)
	var chSummaries []UnitSummary
	var scSummaries []UnitSummary

	for _, ch := range chapters {
		chAcc := newUnitAccumulator(ch.ID, ch.Title)
		for _, sc := range ch.Scenes {
			title := sc.Title
			if title == "" {
				title = fmt.Sprintf("Scene %d", sc.GlobalNum)
			}
			scSum, sRes := idx.AnalyzePlain(sc.ID, title, sc.PlainText, defaultAuthor)
			scSummaries = append(scSummaries, scSum)
			for _, r := range sRes {
				chAcc.addSentence(r)
				overallAcc.addSentence(r)
			}
		}
		chSummaries = append(chSummaries, chAcc.finish())
	}

	notesAcc := newUnitAccumulator("notes", "Story Bible")
	var noteSummaries []UnitSummary
	if g, gErr := bible.LoadGraph(proj); gErr == nil {
		for _, n := range bible.ListNotes(g, "") {
			nSum, nRes := idx.AnalyzePlain(NoteTargetID(n.ID), n.Title, NotePlainText(n), defaultAuthor)
			noteSummaries = append(noteSummaries, nSum)
			for _, r := range nRes {
				notesAcc.addSentence(r)
			}
		}
	}

	return ProjectReport{
		ProjectTitle: proj.Manifest.Title,
		Overall:      overallAcc.finish(),
		NotesOverall: notesAcc.finish(),
		Chapters:     chSummaries,
		Scenes:       scSummaries,
		Notes:        noteSummaries,
	}, nil
}

// StampAll records all sentences across all manuscript scenes and Story Bible notes under mode (ai|human).
func StampAll(proj *storage.Project, mode Mode, author, actor string) (int, error) {
	if mode == "" {
		mode = ModeAI
	}
	author = ResolveAuthor(proj, author)
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return 0, err
	}
	totalStamped := 0
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			n, sErr := RecordDiff(proj, sc.ID, "", sc.PlainText, author, actor, mode)
			if sErr != nil {
				return totalStamped, sErr
			}
			totalStamped += n
		}
	}
	if g, gErr := bible.LoadGraph(proj); gErr == nil {
		for _, note := range bible.ListNotes(g, "") {
			n, sErr := RecordDiff(proj, NoteTargetID(note.ID), "", NotePlainText(note), author, actor, mode)
			if sErr != nil {
				return totalStamped, sErr
			}
			totalStamped += n
		}
	}
	return totalStamped, nil
}

// StampUntrackedAsHuman records any sentence currently in chapters or notes that
// was not already present in baseByTarget and is not already in the AI ledger
// as ModeHuman authored by `author`.
func StampUntrackedAsHuman(proj *storage.Project, baseByTarget map[string]string, author string) (int, error) {
	author = ResolveAuthor(proj, author)
	idx, err := LoadIndex(proj)
	if err != nil {
		return 0, err
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return 0, err
	}

	totalStamped := 0
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			n, sErr := stampTargetDelta(proj, idx, sc.ID, baseByTarget[sc.ID], sc.PlainText, author)
			if sErr != nil {
				return totalStamped, sErr
			}
			totalStamped += n
		}
	}

	if g, gErr := bible.LoadGraph(proj); gErr == nil {
		for _, n := range bible.ListNotes(g, "") {
			tid := NoteTargetID(n.ID)
			cnt, sErr := stampTargetDelta(proj, idx, tid, baseByTarget[tid], NotePlainText(n), author)
			if sErr != nil {
				return totalStamped, sErr
			}
			totalStamped += cnt
		}
	}
	return totalStamped, nil
}

// StampTargetUntrackedAsHuman records any untracked sentences in currentPlain
// as ModeHuman under author before an agent mutates the target.
func StampTargetUntrackedAsHuman(proj *storage.Project, targetID, currentPlain, author string) (int, error) {
	if strings.TrimSpace(currentPlain) == "" {
		return 0, nil
	}
	author = ResolveAuthor(proj, author)
	idx, err := LoadIndex(proj)
	if err != nil {
		return 0, err
	}
	return stampTargetDelta(proj, idx, targetID, "", currentPlain, author)
}

func stampTargetDelta(
	proj *storage.Project,
	idx *Index,
	targetID, basePlain, curPlain, author string,
) (int, error) {
	baseSet := make(map[string]bool)
	for _, s := range SplitSentences(basePlain) {
		baseSet[SentenceDigest(s)] = true
	}

	var untracked []string
	for _, s := range SplitSentences(curPlain) {
		h := SentenceDigest(s)
		if h == "" || baseSet[h] {
			continue
		}
		if _, exists := idx.BySentence[h]; exists {
			continue
		}
		untracked = append(untracked, s)
	}
	if len(untracked) == 0 {
		return 0, nil
	}
	// Each element in untracked had trailing sentence punctuation stripped by SplitSentences,
	// so join with double newlines to preserve paragraph/sentence boundaries in RecordDiff.
	return RecordDiff(proj, targetID, "", strings.Join(untracked, "\n\n"), author, "external-editor", ModeHuman)
}

// AcceptTarget records ModeHumanAccepted entries under `author` for all
// sentences inside the given scene, chapter, note, or "all".
func AcceptTarget(proj *storage.Project, targetSpec, author string) (int, error) {
	author = ResolveAuthor(proj, author)
	spec := strings.TrimSpace(targetSpec)
	if strings.EqualFold(spec, "all") || spec == "" {
		return acceptAllTargets(proj, author)
	}
	if _, sc, err := proj.ResolveScene(spec); err == nil {
		return RecordDiff(proj, sc.ID, "", sc.PlainText, author, "accept", ModeHumanAccepted)
	}
	if chID, chNum, err := proj.ResolveChapter(spec); err == nil {
		ch, lErr := proj.LoadChapter(chID, chNum)
		if lErr != nil {
			return 0, lErr
		}
		total := 0
		for _, sc := range ch.Scenes {
			n, rErr := RecordDiff(proj, sc.ID, "", sc.PlainText, author, "accept", ModeHumanAccepted)
			if rErr != nil {
				return total, rErr
			}
			total += n
		}
		return total, nil
	}
	if g, err := bible.LoadGraph(proj); err == nil {
		if note, ok := bible.ResolveNote(g, spec); ok {
			return RecordDiff(proj, NoteTargetID(note.ID), "", NotePlainText(note), author, "accept", ModeHumanAccepted)
		}
	}
	return 0, fmt.Errorf("attribution: target %q not found (expected scene, chapter, note, or 'all')", targetSpec)
}

func acceptAllTargets(proj *storage.Project, author string) (int, error) {
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return 0, err
	}
	total := 0
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			n, rErr := RecordDiff(proj, sc.ID, "", sc.PlainText, author, "accept", ModeHumanAccepted)
			if rErr != nil {
				return total, rErr
			}
			total += n
		}
	}
	if g, gErr := bible.LoadGraph(proj); gErr == nil {
		for _, note := range bible.ListNotes(g, "") {
			n, rErr := RecordDiff(
				proj,
				NoteTargetID(note.ID),
				"",
				NotePlainText(note),
				author,
				"accept",
				ModeHumanAccepted,
			)
			if rErr != nil {
				return total, rErr
			}
			total += n
		}
	}
	return total, nil
}

// CollectCurrentTextsByTarget gathers current plain text per scene ID and note target ID
// (used as baseline snapshots for StampUntrackedAsHuman).
func CollectCurrentTextsByTarget(proj *storage.Project) (map[string]string, error) {
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			out[sc.ID] = sc.PlainText
		}
	}
	if g, gErr := bible.LoadGraph(proj); gErr == nil {
		for _, n := range bible.ListNotes(g, "") {
			out[NoteTargetID(n.ID)] = NotePlainText(n)
		}
	}
	return out, nil
}

// FormatAnnotatedSentences renders sentence classification tags for terminal inspection.
func FormatAnnotatedSentences(results []SentenceResult) string {
	var sb strings.Builder
	for _, r := range results {
		switch r.Class {
		case ClassAI:
			fmt.Fprintf(&sb, "[AI:%s] %s\n", r.Author, r.Text)
		case ClassHumanEditedAI:
			fmt.Fprintf(&sb, "[AI->HUMAN:%s->%s %.0f%%] %s\n", r.AIAuthor, r.Author, r.ShingleOverlap, r.Text)
		case ClassHuman:
			fmt.Fprintf(&sb, "[HUMAN:%s] %s\n", r.Author, r.Text)
		}
	}
	return sb.String()
}

type unitAccumulator struct {
	targetID    string
	title       string
	totalWords  int
	humanWords  int
	aiWords     int
	editedWords int
	byAuthor    map[string]*AuthorMetrics
	tuples      map[string]bool
	authorsSet  map[string]bool
}

func newUnitAccumulator(targetID, title string) *unitAccumulator {
	return &unitAccumulator{
		targetID:   targetID,
		title:      title,
		byAuthor:   make(map[string]*AuthorMetrics),
		tuples:     make(map[string]bool),
		authorsSet: make(map[string]bool),
	}
}

func (u *unitAccumulator) authorEntry(author string) *AuthorMetrics {
	am, ok := u.byAuthor[author]
	if !ok {
		am = &AuthorMetrics{Author: author}
		u.byAuthor[author] = am
	}
	return am
}

func (u *unitAccumulator) addSentence(r SentenceResult) {
	u.totalWords += r.Words
	am := u.authorEntry(r.Author)
	am.TotalWords += r.Words
	u.authorsSet[r.Author] = true

	switch r.Class {
	case ClassAI:
		u.aiWords += r.Words
		am.AIWords += r.Words
		u.tuples[r.Author+":ai"] = true
	case ClassHumanEditedAI:
		u.editedWords += r.Words
		am.HumanEditedAIWords += r.Words
		u.tuples[r.Author+":human"] = true
		if r.AIAuthor != "" {
			u.tuples[r.AIAuthor+":ai"] = true
			u.authorsSet[r.AIAuthor] = true
		}
	case ClassHuman:
		u.humanWords += r.Words
		am.HumanWords += r.Words
		u.tuples[r.Author+":human"] = true
	}
}

func (u *unitAccumulator) finish() UnitSummary {
	var authors []AuthorMetrics
	for _, am := range u.byAuthor {
		cp := *am
		if u.totalWords > 0 {
			cp.SharePct = round2(pctScale * float64(cp.TotalWords) / float64(u.totalWords))
		}
		if cp.TotalWords > 0 {
			cp.AISharePct = round2(pctScale * float64(cp.AIWords) / float64(cp.TotalWords))
		}
		authors = append(authors, cp)
	}
	slices.SortFunc(authors, func(a, b AuthorMetrics) int {
		if b.TotalWords != a.TotalWords {
			return b.TotalWords - a.TotalWords
		}
		return strings.Compare(a.Author, b.Author)
	})

	contributors := make([]string, 0, len(u.tuples))
	for k := range u.tuples {
		contributors = append(contributors, k)
	}
	sort.Strings(contributors)

	aiPct := 0.0
	if u.totalWords > 0 {
		aiPct = round2(pctScale * float64(u.aiWords) / float64(u.totalWords))
	}

	return UnitSummary{
		TargetID:           u.targetID,
		Title:              u.title,
		TotalWords:         u.totalWords,
		HumanWords:         u.humanWords,
		AIWords:            u.aiWords,
		HumanEditedAIWords: u.editedWords,
		AISharePct:         aiPct,
		MultiAuthor:        len(u.authorsSet) >= distinctAuthorThreshold,
		Contributors:       contributors,
		ByAuthor:           authors,
	}
}

func round2(v float64) float64 {
	return math.Round(v*round2Scale) / round2Scale
}

// TimestampNow returns an RFC3339Nano UTC timestamp string.
func TimestampNow() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// NoteTypeTarget ensures exported helper references core package cleanly.
func NoteTypeTarget(n core.Note) string {
	return fmt.Sprintf("%s:%s", n.Type, n.ID)
}

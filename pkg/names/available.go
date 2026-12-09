package names

import (
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/core"
)

// AvailabilityResult reports whether a candidate name is unused across a Registry.
type AvailabilityResult struct {
	Query     string      `json:"query"`
	Available bool        `json:"available"`
	BibleHits int         `json:"bibleHits"`
	ProseHits int         `json:"proseHits"`
	Books     []string    `json:"books,omitempty"`
	Matches   []NameEntry `json:"matches,omitempty"`
}

// CheckAvailability checks each candidate name against reg (Bible + prose when
// reg was built with ScanProse: true) and reports whether it is 100% unused.
func CheckAvailability(reg *Registry, queries []string) []AvailabilityResult {
	results := make([]AvailabilityResult, 0, len(queries))
	for _, raw := range queries {
		q := strings.TrimSpace(raw)
		if q == "" {
			continue
		}
		var matches []NameEntry
		if reg != nil {
			matches = reg.Lookup(q)
		}
		bibleHits := 0
		proseHits := 0
		bookSet := make(map[string]bool)
		var books []string
		for _, m := range matches {
			if m.FromProse {
				proseHits++
			} else {
				bibleHits++
			}
			lbl := m.BookTitle
			if lbl == "" {
				lbl = m.BookID
			}
			if lbl == "" {
				lbl = m.SourceScope
			}
			if lbl != "" && !bookSet[lbl] {
				bookSet[lbl] = true
				books = append(books, lbl)
			}
		}
		slices.Sort(books)
		results = append(results, AvailabilityResult{
			Query:     q,
			Available: len(matches) == 0,
			BibleHits: bibleHits,
			ProseHits: proseHits,
			Books:     books,
			Matches:   matches,
		})
	}
	return results
}

// ProseBookSummary summarizes prose hits for a single book in a compact collision view.
type ProseBookSummary struct {
	BookID       string   `json:"bookId,omitempty"`
	BookTitle    string   `json:"bookTitle,omitempty"`
	ChapterHits  int      `json:"chapterHits"`
	Forms        []string `json:"forms"`
	SampleTarget string   `json:"sampleTarget,omitempty"`
	Sample       string   `json:"sample,omitempty"`
}

// BibleEntitySummary summarizes a Story Bible entity participating in a collision.
type BibleEntitySummary struct {
	EntityID    string        `json:"entityId"`
	NoteType    core.NoteType `json:"noteType,omitempty"`
	SourceScope string        `json:"sourceScope,omitempty"`
	BookTitle   string        `json:"bookTitle,omitempty"`
	Names       []string      `json:"names"`
}

// CollisionSummary is a compact, grouped view of a Collision suitable for agent
// and human triage without dumping hundreds of raw per-paragraph entries.
type CollisionSummary struct {
	Kind          CollisionKind        `json:"kind"`
	Severity      string               `json:"severity"`
	Key           string               `json:"key"`
	Books         []string             `json:"books,omitempty"`
	BibleEntities []BibleEntitySummary `json:"bibleEntities,omitempty"`
	ProseByBook   []ProseBookSummary   `json:"proseByBook,omitempty"`
}

// SummarizeCollision collapses raw per-chapter entries into a compact grouped summary.
func SummarizeCollision(col Collision) CollisionSummary {
	out := CollisionSummary{
		Kind:     col.Kind,
		Severity: col.Severity,
		Key:      col.Key,
		Books:    col.Books,
	}

	bibleByID := make(map[string]*BibleEntitySummary)
	bibleNames := make(map[string]map[string]bool)
	proseByBook := make(map[string]*ProseBookSummary)
	proseForms := make(map[string]map[string]bool)

	for _, e := range col.Entries {
		if !e.FromProse {
			id := e.EntityID
			if bibleByID[id] == nil {
				bibleByID[id] = &BibleEntitySummary{
					EntityID:    id,
					NoteType:    e.NoteType,
					SourceScope: e.SourceScope,
					BookTitle:   e.BookTitle,
				}
				bibleNames[id] = make(map[string]bool)
			}
			if e.RawName != "" && !bibleNames[id][e.RawName] {
				bibleNames[id][e.RawName] = true
				bibleByID[id].Names = append(bibleByID[id].Names, e.RawName)
			}
			continue
		}
		bk := e.BookID
		if bk == "" {
			bk = e.BookTitle
		}
		if proseByBook[bk] == nil {
			proseByBook[bk] = &ProseBookSummary{
				BookID:       e.BookID,
				BookTitle:    e.BookTitle,
				SampleTarget: e.ChapterID,
				Sample:       e.Excerpt,
			}
			proseForms[bk] = make(map[string]bool)
		}
		proseByBook[bk].ChapterHits++
		if e.RawName != "" && !proseForms[bk][e.RawName] {
			proseForms[bk][e.RawName] = true
			proseByBook[bk].Forms = append(proseByBook[bk].Forms, e.RawName)
		}
	}

	for _, b := range bibleByID {
		slices.Sort(b.Names)
		out.BibleEntities = append(out.BibleEntities, *b)
	}
	slices.SortFunc(out.BibleEntities, func(a, b BibleEntitySummary) int {
		return strings.Compare(a.EntityID, b.EntityID)
	})

	for _, p := range proseByBook {
		slices.Sort(p.Forms)
		out.ProseByBook = append(out.ProseByBook, *p)
	}
	slices.SortFunc(out.ProseByBook, func(a, b ProseBookSummary) int {
		return strings.Compare(a.BookID, b.BookID)
	})

	return out
}

func isCommonProseNoiseWord(k string) bool {
	switch k {
	case "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday",
		"january", "february", "march", "april", "may", "june",
		"july", "august", "september", "october", "november", "december",
		"christmas", "easter", "halloween",
		"nhs", "bbc", "itv", "hmrc", "dvla", "cps",
		"cctv", "gps", "wifi", "wi-fi", "usb", "led", "leds", "pdf", "sms", "dna", "vat", "mot",
		"bst", "gmt", "utc", "vhf", "uhf",
		"ill", "ive", "let", "just", "not", "now", "only", "all", "too", "your":
		return true
	default:
		return false
	}
}

func isProseOnlyCommonNoise(col Collision) bool {
	for _, e := range col.Entries {
		if !e.FromProse {
			return false
		}
	}
	k := strings.ToLower(strings.TrimSpace(col.Key))
	if len(k) <= 2 || isCommonProseNoiseWord(k) {
		return true
	}
	// Drop prose-only collisions where every excerpt hit is sentence-initial.
	for _, e := range col.Entries {
		if isMidSentenceHit(e.RawName, e.Excerpt) {
			return false
		}
	}
	return true
}

func isMidSentenceHit(raw, excerpt string) bool {
	if raw == "" || excerpt == "" {
		return true
	}
	idx := strings.Index(excerpt, raw)
	if idx <= 0 {
		return false
	}
	prev := strings.TrimRight(excerpt[:idx], " \t")
	if prev == "" {
		return false
	}
	last := prev[len(prev)-1]
	switch last {
	case '.', '!', '?', '"', '\'', '\n', ':', '(', '-':
		return false
	}
	// Handle smart quotes / em-dash prefixes.
	for _, suf := range []string{"“", "”", "‘", "’", "—", "–"} {
		if strings.HasSuffix(prev, suf) {
			return false
		}
	}
	return true
}

package beats

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
)

const (
	// SourceHeuristic indicates beats were produced by the deterministic Go extractor.
	SourceHeuristic = "heuristic"
	// SourceONNXEncoder indicates clause salience was scored by an ONNX encoder model.
	SourceONNXEncoder = "onnx-encoder"

	defaultMaxSeqLen         = 256
	defaultSalienceThreshold = 0.45
	unsetHeadIdx             = -1
	nerLabelPropN            = "PROPN"
)

// DepRel identifies a shallow syntactic dependency relation within a clause.
type DepRel string

const (
	DepRoot      DepRel = "root"
	DepSubj      DepRel = "nsubj"
	DepObj       DepRel = "obj"
	DepPred      DepRel = "pred"
	DepAux       DepRel = "aux"
	DepNeg       DepRel = "neg"
	DepParticle  DepRel = "prt"
	DepPrep      DepRel = "prep"
	DepPrepObj   DepRel = "pobj"
	DepAdjMod    DepRel = "amod"
	DepAdvMod    DepRel = "advmod"
	DepDiscourse DepRel = "discourse"
	DepSpeechTag DepRel = "parataxis"
	DepConj      DepRel = "cc"
	DepMark      DepRel = "mark"
	DepDet       DepRel = "det"
	DepPunct     DepRel = "punct"
)

// Token reuses pkg/nlp.Token POS and byte-span annotations while attaching
// shallow dependency head/relation fields and entity/proper-noun labels.
type Token struct {
	nlp.Token

	Head       int           `json:"head"`
	Dep        DepRel        `json:"dep,omitempty"`
	EntityID   string        `json:"entityId,omitempty"`
	EntityType core.NoteType `json:"entityType,omitempty"`
	NERLabel   string        `json:"nerLabel,omitempty"`
}

// ParagraphInput is the single-paragraph input to Summarizer implementations.
// When Tokens is populated, Summarizer reuses those annotations without re-running POS tagging.
type ParagraphInput struct {
	Text          string              `json:"text"`
	Tokens        []Token             `json:"tokens,omitempty"`
	DialogueSpans []forensic.ByteSpan `json:"dialogueSpans,omitempty"`
	Mentions      []linker.Mention    `json:"mentions,omitempty"`
}

// SummaryResult holds extracted paragraph beat lines, a one-sentence summary,
// and the backend provenance ("heuristic" | "onnx-encoder").
type SummaryResult struct {
	Beats    []string `json:"beats"`
	OneLiner string   `json:"oneLiner"`
	Source   string   `json:"source"`
}

// Summarizer condenses one paragraph into crisp narrative beats and a one-sentence summary.
type Summarizer interface {
	Summarize(ctx context.Context, in ParagraphInput) (SummaryResult, error)
}

// RenderedPiece carries one formatted fragment of a beat line alongside remappable
// Story Bible mention metadata for downstream lo-fi / Studio renderers.
type RenderedPiece struct {
	Text           string
	IsSeparator    bool
	NoLeadingSpace bool
	Mention        *linker.Mention
	InnerMentions  []linker.Mention
	OrigStart      int
}

// RenderedBeat pairs a beat string and salience score with its structured pieces.
type RenderedBeat struct {
	Text   string
	Score  float64
	Pieces []RenderedPiece
}

// DetailedResult extends SummaryResult with structured beat pieces so callers like
// pkg/lofi can remap Story Bible mentions and muted separator spans cleanly.
type DetailedResult struct {
	SummaryResult

	Rendered []RenderedBeat
}

// DetailedSummarizer is optionally implemented by Summarizers that preserve piece-level
// mention and separator metadata alongside SummaryResult.
type DetailedSummarizer interface {
	Summarizer
	SummarizeDetailed(ctx context.Context, in ParagraphInput) (DetailedResult, error)
}

// Config tunes both the deterministic heuristic extractor and optional ONNX encoder backend.
type Config struct {
	ModelPath         string
	TokenizerPath     string
	ORTLibraryPath    string
	MaxBeats          int
	MaxSeqLen         int
	SalienceThreshold float64
	InlineAnnotations bool
}

// ConfigFromCore merges core.BeatsConfig with environment defaults and explicit CLI overrides.
func ConfigFromCore(cfg core.BeatsConfig, modelOverride, ortOverride string) Config {
	out := Config{
		ModelPath:      strings.TrimSpace(cfg.ModelPath),
		TokenizerPath:  strings.TrimSpace(cfg.TokenizerPath),
		ORTLibraryPath: strings.TrimSpace(cfg.ORTLibraryPath),
		MaxBeats:       cfg.MaxBeats,
	}
	if out.ModelPath == "" {
		out.ModelPath = strings.TrimSpace(os.Getenv("NOVEL_BEATS_MODEL"))
	}
	if out.TokenizerPath == "" {
		out.TokenizerPath = strings.TrimSpace(os.Getenv("NOVEL_BEATS_TOKENIZER"))
	}
	if out.ORTLibraryPath == "" {
		out.ORTLibraryPath = strings.TrimSpace(os.Getenv("NOVEL_BEATS_ORT_LIB"))
	}
	if v := strings.TrimSpace(modelOverride); v != "" {
		out.ModelPath = v
	}
	if v := strings.TrimSpace(ortOverride); v != "" {
		out.ORTLibraryPath = v
	}
	return out
}

// CacheSignature returns a stable string key identifying the summarizer configuration.
func (c Config) CacheSignature() string {
	var sb strings.Builder
	sb.WriteString("m=")
	sb.WriteString(strings.TrimSpace(c.ModelPath))
	sb.WriteString("|t=")
	sb.WriteString(strings.TrimSpace(c.TokenizerPath))
	sb.WriteString("|o=")
	sb.WriteString(strings.TrimSpace(c.ORTLibraryPath))
	sb.WriteString("|k=")
	sb.WriteString(strconv.Itoa(c.MaxBeats))
	sb.WriteString("|s=")
	sb.WriteString(strconv.Itoa(c.MaxSeqLen))
	sb.WriteString("|th=")
	sb.WriteString(strconv.FormatFloat(c.SalienceThreshold, 'f', 4, 64))
	if c.InlineAnnotations {
		sb.WriteString("|inline=1")
	}
	return sb.String()
}

// BuildParagraphInput adapts an already-tagged nlp.TaggedParagraph and optional Story Bible
// mentions and NER entities into a ParagraphInput without re-running POS tagging.
func BuildParagraphInput(
	tagged nlp.TaggedParagraph,
	mentions []linker.Mention,
	entities []nlp.Entity,
) ParagraphInput {
	cleanMentions := normalizeMentions(tagged.Text, mentions)
	cleanDialogue := validDialogueSpans(tagged.Text, tagged.DialogueSpans)
	entitySpans := locateEntities(tagged.Text, entities)

	tokens := make([]Token, len(tagged.Tokens))
	for i, tok := range tagged.Tokens {
		bt := Token{
			Token: tok,
			Head:  unsetHeadIdx,
		}
		if m, ok := findOverlappingMention(cleanMentions, tok.StartByte, tok.EndByte); ok {
			bt.EntityID = m.EntityID
			bt.EntityType = m.NoteType
			bt.NERLabel = noteTypeToNERLabel(m.NoteType)
		} else if lbl := findOverlappingEntityLabel(entitySpans, tok.StartByte, tok.EndByte); lbl != "" {
			bt.NERLabel = lbl
		} else if isTitleCaseProperNoun(tok) {
			bt.NERLabel = nerLabelPropN
		}
		tokens[i] = bt
	}

	in := ParagraphInput{
		Text:          tagged.Text,
		Tokens:        tokens,
		DialogueSpans: cleanDialogue,
		Mentions:      cleanMentions,
	}
	AnnotateShallowDeps(&in)
	return in
}

type locatedEntity struct {
	start int
	end   int
	label string
}

func locateEntities(text string, entities []nlp.Entity) []locatedEntity {
	if len(entities) == 0 || text == "" {
		return nil
	}
	out := make([]locatedEntity, 0, len(entities))
	cursor := 0
	for _, ent := range entities {
		surf := strings.TrimSpace(ent.Text)
		if surf == "" {
			continue
		}
		idx := strings.Index(text[cursor:], surf)
		if idx < 0 {
			idx = strings.Index(text, surf)
			if idx < 0 {
				continue
			}
			out = append(out, locatedEntity{start: idx, end: idx + len(surf), label: ent.Label})
			continue
		}
		abs := cursor + idx
		out = append(out, locatedEntity{start: abs, end: abs + len(surf), label: ent.Label})
		cursor = abs + len(surf)
	}
	return out
}

func findOverlappingEntityLabel(spans []locatedEntity, start, end int) string {
	for _, sp := range spans {
		if sp.start < end && sp.end > start {
			return sp.label
		}
	}
	return ""
}

func findOverlappingMention(mentions []linker.Mention, start, end int) (linker.Mention, bool) {
	for _, m := range mentions {
		if m.StartByte >= end {
			return linker.Mention{}, false
		}
		if m.EndByte > start {
			return m, true
		}
	}
	return linker.Mention{}, false
}

func noteTypeToNERLabel(nt core.NoteType) string {
	switch nt {
	case core.NoteTypeCharacter:
		return "PERSON"
	case core.NoteTypeLocation:
		return "LOC"
	case core.NoteTypeFaction:
		return "ORG"
	case core.NoteTypeObject:
		return "OBJECT"
	case core.NoteTypeEvent:
		return "EVENT"
	case core.NoteTypeRule, core.NoteTypeSecret, core.NoteTypePlot,
		core.NoteTypeTheme, core.NoteTypeIdea, core.NoteTypeQuestion:
		return nerLabelPropN
	default:
		if nt != "" {
			return nerLabelPropN
		}
		return ""
	}
}

func isTitleCaseProperNoun(tok nlp.Token) bool {
	if tok.Tag != tagNNP && tok.Tag != tagNNPS {
		return false
	}
	word := strings.TrimFunc(tok.Text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if word == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(word)
	if !unicode.IsUpper(first) {
		return false
	}
	for _, r := range word {
		if unicode.IsLower(r) {
			return true
		}
	}
	return false
}

func normalizeMentions(text string, mentions []linker.Mention) []linker.Mention {
	if len(mentions) == 0 {
		return nil
	}
	n := len(text)
	clamped := make([]linker.Mention, 0, len(mentions))
	for _, m := range mentions {
		start := max(0, m.StartByte)
		end := min(n, m.EndByte)
		if start >= end || !nlp.IsRuneBoundary(text, start) || !nlp.IsRuneBoundary(text, end) {
			continue
		}
		m.StartByte = start
		m.EndByte = end
		m.Candidates = slices.Clone(m.Candidates)
		clamped = append(clamped, m)
	}
	slices.SortFunc(clamped, func(a, b linker.Mention) int {
		if a.StartByte != b.StartByte {
			return a.StartByte - b.StartByte
		}
		return (b.EndByte - b.StartByte) - (a.EndByte - a.StartByte)
	})

	out := make([]linker.Mention, 0, len(clamped))
	lastEnd := 0
	for _, m := range clamped {
		if m.StartByte < lastEnd {
			continue
		}
		out = append(out, m)
		lastEnd = m.EndByte
	}
	return out
}

func validDialogueSpans(text string, spans []forensic.ByteSpan) []forensic.ByteSpan {
	if len(spans) == 0 {
		return nil
	}
	out := make([]forensic.ByteSpan, 0, len(spans))
	cursor := 0
	for _, sp := range spans {
		if sp.Start < cursor || sp.Start >= sp.End || sp.End > len(text) {
			continue
		}
		if !nlp.IsRuneBoundary(text, sp.Start) || !nlp.IsRuneBoundary(text, sp.End) {
			continue
		}
		out = append(out, sp)
		cursor = sp.End
	}
	return out
}

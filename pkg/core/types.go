package core

import (
	"slices"
	"strings"
	"time"
)

// ProseFormat selects the on-disk chapter file representation.
type ProseFormat string

const (
	ProseFormatNEOHTML  ProseFormat = "neo-html"
	ProseFormatMarkdown ProseFormat = "markdown"
)

// WritePolicy governs which mutations MCP agents may perform.
type WritePolicy string

const (
	WritePolicyAsk         WritePolicy = "ask"
	WritePolicyCommentOnly WritePolicy = "comment-only"
	WritePolicyAutonomous  WritePolicy = "autonomous"
)

// NoteType enumerates Story Bible entity archetypes.
type NoteType string

const (
	NoteTypeCharacter NoteType = "character"
	NoteTypeLocation  NoteType = "location"
	NoteTypeFaction   NoteType = "faction"
	NoteTypeObject    NoteType = "object"
	NoteTypeEvent     NoteType = "event"
	NoteTypeRule      NoteType = "rule"
	NoteTypeSecret    NoteType = "secret"
	NoteTypePlot      NoteType = "plot"
	NoteTypeTheme     NoteType = "theme"
	NoteTypeIdea      NoteType = "idea"
	NoteTypeQuestion  NoteType = "question"
)

// AllNoteTypes lists every valid Story Bible note archetype.
var AllNoteTypes = []NoteType{ //nolint:gochecknoglobals // immutable canonical archetype list
	NoteTypeCharacter,
	NoteTypeLocation,
	NoteTypeFaction,
	NoteTypeObject,
	NoteTypeEvent,
	NoteTypeRule,
	NoteTypeSecret,
	NoteTypePlot,
	NoteTypeTheme,
	NoteTypeIdea,
	NoteTypeQuestion,
}

// ValidNoteType reports whether t is a recognized NoteType.
func ValidNoteType(t NoteType) bool {
	return slices.Contains(AllNoteTypes, t)
}

// EdgeCategory classifies relationships in the Story Bible and scene graph.
type EdgeCategory string

const (
	EdgeRelationship EdgeCategory = "relationship"
	EdgeMembership   EdgeCategory = "membership"
	EdgeOwnership    EdgeCategory = "ownership"
	EdgeLocation     EdgeCategory = "location"
	EdgeCausal       EdgeCategory = "causal"
	EdgeSetupPayoff  EdgeCategory = "setup_payoff"
	EdgeConflict     EdgeCategory = "conflict"
	EdgeReference    EdgeCategory = "reference"
)

// Polarity represents the dramaturgical value shift at the end of a scene.
type Polarity string

const (
	PolarityPositive Polarity = "+"
	PolarityNegative Polarity = "-"
	PolarityMixed    Polarity = "+/-"
	PolarityFlat     Polarity = "="
)

// SceneStatus tracks drafting progress on a scene.
type SceneStatus string

const (
	StatusToWrite  SceneStatus = "to_write"
	StatusDraft    SceneStatus = "draft"
	StatusToRevise SceneStatus = "to_revise"
	StatusRevised  SceneStatus = "revised"
	StatusDone     SceneStatus = "done"
)

// DailyCount records daily word count progress in NEO-compatible format.
type DailyCount struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// LastPosition records the cursor position in NEO-compatible format.
type LastPosition struct {
	ChapterID string `json:"chapterId"`
	PIdx      int    `json:"pIdx"`
	Off       int    `json:"off"`
	Scroll    int    `json:"scroll"`
	At        int64  `json:"at"`
	Tab       string `json:"tab"`
}

// PrintConfig stores print layout preferences in NEO-compatible format.
type PrintConfig struct {
	Trim    string `json:"trim"`
	Paper   string `json:"paper"`
	ISBN    string `json:"isbn"`
	Fiction bool   `json:"fiction"`
}

// EmbedConfig configures the vector embedding provider for RAG.
type EmbedConfig struct {
	Provider string `json:"provider,omitempty"` // auto | builtin | ollama | openai
	URL      string `json:"url,omitempty"`
	Model    string `json:"model,omitempty"`
	APIKey   string `json:"apiKey,omitempty"`
	Dim      int    `json:"dim,omitempty"`
}

// BeatsConfig configures the offline paragraph beat summarizer and optional ONNX encoder plug-in.
type BeatsConfig struct {
	ModelPath      string `json:"modelPath,omitempty"`
	TokenizerPath  string `json:"tokenizerPath,omitempty"`
	ORTLibraryPath string `json:"ortLibraryPath,omitempty"`
	MaxBeats       int    `json:"maxBeats,omitempty"`
}

// PitchInfo stores cover/logline/blurbs and commercial positioning.
type PitchInfo struct {
	Tagline   string `json:"tagline,omitempty"`
	Logline   string `json:"logline,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Comps     string `json:"comps,omitempty"`
	Intention string `json:"intention,omitempty"`
	Genre     string `json:"genre,omitempty"`
	Audience  string `json:"audience,omitempty"`
	POV       string `json:"pov,omitempty"`
	Tense     string `json:"tense,omitempty"`
	Tone      string `json:"tone,omitempty"`
}

// GoalsConfig stores target word counts and deadlines.
type GoalsConfig struct {
	Total    int    `json:"total,omitempty"`
	Daily    int    `json:"daily,omitempty"`
	Chapter  int    `json:"chapter,omitempty"`
	Scene    int    `json:"scene,omitempty"`
	Deadline string `json:"deadline,omitempty"`
}

// SyncConfig stores multi-author hub or Git sync preferences.
type SyncConfig struct {
	Transport string `json:"transport,omitempty"` // hub | git
	HubPath   string `json:"hubPath,omitempty"`
	Remote    string `json:"remote,omitempty"`
	Branch    string `json:"branch,omitempty"`
	NoPush    bool   `json:"noPush,omitempty"`
	AutoSync  bool   `json:"autoSync,omitempty"`
}

// AuthorConfig stores contributor identity details in .novel.json or global config.json.
type AuthorConfig struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
	Role  string `json:"role,omitempty"`
}

// StudioThemeConfig configures the derived Studio UI palette via preset or hex seed colors.
type StudioThemeConfig struct {
	Preset     string `json:"preset,omitempty"`
	Background string `json:"background,omitempty"`
	Foreground string `json:"foreground,omitempty"`
	Accent     string `json:"accent,omitempty"`
	Secondary  string `json:"secondary,omitempty"`
	Success    string `json:"success,omitempty"`
	Warning    string `json:"warning,omitempty"`
	Danger     string `json:"danger,omitempty"`
}

// ReaderRule maps an external e-reader highlight color, drawer style, or note prefix
// to a novel quick-review tag and/or editorial comment kind.
type ReaderRule struct {
	Tag  ReviewTag `json:"tag,omitempty"`  // SLOW | CONFUSING | CLUNKY
	Kind string    `json:"kind,omitempty"` // comment | todo | question | continuity | pacing | line_edit
}

// ReviewSyncConfig configures external reader (e.g. KOReader) annotation importing.
type ReviewSyncConfig struct {
	Author      string                `json:"author,omitempty"`
	DefaultKind string                `json:"defaultKind,omitempty"`
	HighlightAs string                `json:"highlightAs,omitempty"` // comment | ignore
	ColorMap    map[string]ReaderRule `json:"colorMap,omitempty"`
	DrawerMap   map[string]ReaderRule `json:"drawerMap,omitempty"`
	PrefixMap   map[string]ReaderRule `json:"prefixMap,omitempty"`
}

// EPUBConfig configures typography, cover, drop caps, and metadata in EPUB exports.
type EPUBConfig struct {
	Language         string `json:"language,omitempty"`
	Font             string `json:"font,omitempty"`     // serif | georgia | palatino | garamond | literata | sans | custom CSS font-family
	FontFile         string `json:"fontFile,omitempty"` // Optional .ttf/.otf/.woff2 path to embed in the EPUB
	Indent           string `json:"indent,omitempty"`   // Paragraph indent (default "1.2em")
	DropCaps         *bool  `json:"dropCaps,omitempty"`
	DialogueIndent   *bool  `json:"dialogueIndent,omitempty"`
	Justify          *bool  `json:"justify,omitempty"`
	Hyphens          *bool  `json:"hyphens,omitempty"`
	IncludeCover     *bool  `json:"includeCover,omitempty"`
	CoverImage       string `json:"coverImage,omitempty"`
	IncludeTitlePage *bool  `json:"includeTitlePage,omitempty"`
	IncludeTOCPage   *bool  `json:"includeTocPage,omitempty"`
}

// StudioConfig stores terminal UI defaults and customizable action-to-key bindings.
type StudioConfig struct {
	Frontend     string              `json:"frontend,omitempty"`
	ColumnWidth  string              `json:"columnWidth,omitempty"`
	KeymapPreset string              `json:"keymapPreset,omitempty"`
	ImagePreview string              `json:"imagePreview,omitempty"`
	Keybindings  map[string][]string `json:"keybindings,omitempty"`
	Theme        StudioThemeConfig   `json:"theme,omitzero"`
}

// LocalConfig represents layered configuration loaded with precedence:
// <project>/.novel.json -> <series>/.novel.json -> ~/.config/novel/config.json -> /etc/novel/config.json.
type LocalConfig struct {
	Project     string            `json:"project,omitempty"`
	Author      string            `json:"author,omitempty"`
	AuthorInfo  AuthorConfig      `json:"authorInfo,omitzero"`
	WritePolicy WritePolicy       `json:"writePolicy,omitempty"`
	Actor       string            `json:"actor,omitempty"`
	ProseFormat ProseFormat       `json:"proseFormat,omitempty"`
	Sync        SyncConfig        `json:"sync,omitzero"`
	Embed       EmbedConfig       `json:"embed,omitzero"`
	Beats       BeatsConfig       `json:"beats,omitzero"`
	Studio      StudioConfig      `json:"studio,omitzero"`
	ReviewSync  ReviewSyncConfig  `json:"reviewSync,omitzero"`
	EPUB        EPUBConfig        `json:"epub,omitzero"`
	Settings    map[string]string `json:"settings,omitempty"`
}

// EffectiveAuthor returns Author if set, falling back to AuthorInfo.Name.
func (c LocalConfig) EffectiveAuthor() string {
	if a := strings.TrimSpace(c.Author); a != "" {
		return a
	}
	return strings.TrimSpace(c.AuthorInfo.Name)
}

// NovelMeta holds novel extensions embedded inside book.json under "novel".
type NovelMeta struct {
	ProseFormat      ProseFormat                `json:"proseFormat,omitempty"`
	WritePolicy      WritePolicy                `json:"writePolicy,omitempty"`
	ActiveOutline    string                     `json:"activeOutline,omitempty"`
	SeriesRoot       string                     `json:"seriesRoot,omitempty"` // Relative or absolute path to shared series/world root
	Settings         []string                   `json:"settings,omitempty"`   // Paths or @alias refs to shared settings
	BookNumber       int                        `json:"bookNumber,omitempty"` // 1-based book number within the series
	Pitch            PitchInfo                  `json:"pitch,omitzero"`
	Goals            GoalsConfig                `json:"goals,omitzero"`
	Embed            EmbedConfig                `json:"embed,omitzero"`
	Beats            BeatsConfig                `json:"beats,omitzero"`
	Sync             SyncConfig                 `json:"sync,omitzero"`
	ReviewSync       ReviewSyncConfig           `json:"reviewSync,omitzero"`
	EPUB             EPUBConfig                 `json:"epub,omitzero"`
	FrontMatter      []MatterEntry              `json:"frontMatter,omitempty"`
	BackMatter       []MatterEntry              `json:"backMatter,omitempty"`
	ChapterEpigraphs map[string]ChapterEpigraph `json:"chapterEpigraphs,omitempty"`
}

// MatterPlacement indicates whether a paratext section appears in front or back matter.
type MatterPlacement string

const (
	MatterFront MatterPlacement = "front"
	MatterBack  MatterPlacement = "back"
)

// MatterKind classifies standard front- and back-matter paratext sections.
type MatterKind string

const (
	MatterCopyright        MatterKind = "copyright"
	MatterDedication       MatterKind = "dedication"
	MatterEpigraph         MatterKind = "epigraph"
	MatterForeword         MatterKind = "foreword"
	MatterPreface          MatterKind = "preface"
	MatterIntroduction     MatterKind = "introduction"
	MatterAuthorsNote      MatterKind = "authors_note"
	MatterDramatisPersonae MatterKind = "dramatis_personae"
	MatterAfterword        MatterKind = "afterword"
	MatterAcknowledgments  MatterKind = "acknowledgments"
	MatterAppendix         MatterKind = "appendix"
	MatterGlossary         MatterKind = "glossary"
	MatterAboutAuthor      MatterKind = "about_author"
	MatterAlsoBy           MatterKind = "also_by"
	MatterCustom           MatterKind = "custom"
)

// MatterEntry stores manifest metadata for a front- or back-matter section in book.json.
type MatterEntry struct {
	ID           string     `json:"id"`
	Kind         MatterKind `json:"kind"`
	Title        string     `json:"title,omitempty"`
	Attribution  string     `json:"attribution,omitempty"`
	IncludeInTOC *bool      `json:"includeInToc,omitempty"`
}

// ChapterEpigraph stores an optional epigraph quote displayed at the start of a chapter.
type ChapterEpigraph struct {
	Text        string `json:"text"`
	Attribution string `json:"attribution,omitempty"`
}

// MatterSection represents a loaded front- or back-matter section and its parsed prose.
type MatterSection struct {
	ID           string          `json:"id"`
	Placement    MatterPlacement `json:"placement"`
	Kind         MatterKind      `json:"kind"`
	Title        string          `json:"title"`
	Attribution  string          `json:"attribution,omitempty"`
	IncludeInTOC bool            `json:"includeInToc"`
	PreTOC       bool            `json:"preToc"`
	RawContent   string          `json:"rawContent"`
	ContentHash  string          `json:"contentHash"`
	WordCount    int             `json:"wordCount"`
	Paragraphs   []Paragraph     `json:"paragraphs"`
	HTML         string          `json:"html"`
	PlainText    string          `json:"plainText"`
}

// AllMatterKinds returns all canonical MatterKind values in display order.
func AllMatterKinds() []MatterKind {
	return []MatterKind{
		MatterCopyright,
		MatterDedication,
		MatterEpigraph,
		MatterForeword,
		MatterPreface,
		MatterIntroduction,
		MatterAuthorsNote,
		MatterDramatisPersonae,
		MatterAfterword,
		MatterAcknowledgments,
		MatterAppendix,
		MatterGlossary,
		MatterAboutAuthor,
		MatterAlsoBy,
		MatterCustom,
	}
}

// ValidMatterKind reports whether k is a recognized MatterKind.
func ValidMatterKind(k MatterKind) bool {
	switch k {
	case MatterCopyright,
		MatterDedication,
		MatterEpigraph,
		MatterForeword,
		MatterPreface,
		MatterIntroduction,
		MatterAuthorsNote,
		MatterDramatisPersonae,
		MatterAfterword,
		MatterAcknowledgments,
		MatterAppendix,
		MatterGlossary,
		MatterAboutAuthor,
		MatterAlsoBy,
		MatterCustom:
		return true
	default:
		return false
	}
}

// ValidMatterPlacement reports whether p is a recognized MatterPlacement.
func ValidMatterPlacement(p MatterPlacement) bool {
	switch p {
	case MatterFront, MatterBack:
		return true
	default:
		return false
	}
}

// DefaultMatterPlacement returns the conventional front or back placement for k.
func DefaultMatterPlacement(k MatterKind) MatterPlacement {
	switch k {
	case MatterAfterword,
		MatterAcknowledgments,
		MatterAppendix,
		MatterGlossary,
		MatterAboutAuthor,
		MatterAlsoBy:
		return MatterBack
	case MatterCopyright,
		MatterDedication,
		MatterEpigraph,
		MatterForeword,
		MatterPreface,
		MatterIntroduction,
		MatterAuthorsNote,
		MatterDramatisPersonae,
		MatterCustom:
		return MatterFront
	default:
		return MatterFront
	}
}

// DefaultMatterTitle returns the default human-readable heading for k.
func DefaultMatterTitle(k MatterKind) string {
	switch k {
	case MatterCopyright:
		return "Copyright"
	case MatterDedication:
		return "Dedication"
	case MatterEpigraph:
		return "Epigraph"
	case MatterForeword:
		return "Foreword"
	case MatterPreface:
		return "Preface"
	case MatterIntroduction:
		return "Introduction"
	case MatterAuthorsNote:
		return "Author's Note"
	case MatterDramatisPersonae:
		return "Dramatis Personae"
	case MatterAfterword:
		return "Afterword"
	case MatterAcknowledgments:
		return "Acknowledgments"
	case MatterAppendix:
		return "Appendix"
	case MatterGlossary:
		return "Glossary"
	case MatterAboutAuthor:
		return "About the Author"
	case MatterAlsoBy:
		return "Also by the Author"
	case MatterCustom:
		return "Section"
	default:
		return "Section"
	}
}

// IsPreTOCMatter reports whether a section appears before the Table of Contents.
func IsPreTOCMatter(p MatterPlacement, k MatterKind) bool {
	if p != MatterFront {
		return false
	}
	switch k {
	case MatterCopyright, MatterDedication, MatterEpigraph:
		return true
	case MatterForeword,
		MatterPreface,
		MatterIntroduction,
		MatterAuthorsNote,
		MatterDramatisPersonae,
		MatterAfterword,
		MatterAcknowledgments,
		MatterAppendix,
		MatterGlossary,
		MatterAboutAuthor,
		MatterAlsoBy,
		MatterCustom:
		return false
	default:
		return false
	}
}

// EffectiveMatterIncludeInTOC resolves whether entry should appear in the Table of Contents.
func EffectiveMatterIncludeInTOC(p MatterPlacement, entry MatterEntry) bool {
	if entry.IncludeInTOC != nil {
		return *entry.IncludeInTOC
	}
	return !IsPreTOCMatter(p, entry.Kind)
}

// MatterEPUBType returns the EPUB structural semantics (epub:type) value for a matter section.
func MatterEPUBType(p MatterPlacement, k MatterKind) string {
	switch k {
	case MatterCopyright:
		return "copyright-page"
	case MatterDedication:
		return "dedication"
	case MatterEpigraph:
		return "epigraph"
	case MatterForeword:
		return "foreword"
	case MatterPreface:
		return "preface"
	case MatterIntroduction:
		return "introduction"
	case MatterAfterword:
		return "afterword"
	case MatterAcknowledgments:
		return "acknowledgments"
	case MatterAppendix:
		return "appendix"
	case MatterGlossary:
		return "glossary"
	case MatterAuthorsNote,
		MatterDramatisPersonae,
		MatterAboutAuthor,
		MatterAlsoBy,
		MatterCustom:
		if p == MatterBack {
			return "backmatter"
		}
		return "frontmatter"
	default:
		if p == MatterBack {
			return "backmatter"
		}
		return "frontmatter"
	}
}

// SeriesBookEntry records one novel linked into a shared-world series.
type SeriesBookEntry struct {
	ID         string `json:"id"`
	BookNumber int    `json:"bookNumber"`
	Title      string `json:"title"`
	Path       string `json:"path"` // Relative path from series root to book directory
}

// SeriesManifest represents series.json at the root of a shared-world series.
type SeriesManifest struct {
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	Author      string            `json:"author"`
	Description string            `json:"description,omitempty"`
	CoverImage  string            `json:"coverImage,omitempty"`
	Created     string            `json:"created"`
	Modified    string            `json:"modified"`
	Books       []SeriesBookEntry `json:"books"`
	WritePolicy WritePolicy       `json:"writePolicy,omitempty"`
	Embed       EmbedConfig       `json:"embed,omitzero"`
	EPUB        EPUBConfig        `json:"epub,omitzero"`
}

// SettingBookEntry records one novel linked into a shared setting.
type SettingBookEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
}

// SettingSeriesEntry records one series linked into a shared setting.
type SettingSeriesEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
}

// SettingManifest represents setting.json at the root of a shared setting.
type SettingManifest struct {
	ID          string               `json:"id"`
	Title       string               `json:"title"`
	Description string               `json:"description,omitempty"`
	Tags        []string             `json:"tags,omitempty"`
	Created     string               `json:"created"`
	Modified    string               `json:"modified"`
	Books       []SettingBookEntry   `json:"books"`
	Series      []SettingSeriesEntry `json:"series,omitempty"`
	WritePolicy WritePolicy          `json:"writePolicy,omitempty"`
}

// BookManifest represents book.json in full NEO Editor compatibility.
type BookManifest struct {
	ID              string                `json:"id"`
	Title           string                `json:"title"`
	Subtitle        string                `json:"subtitle"`
	Series          string                `json:"series"`
	Author          string                `json:"author"`
	WordGoal        int                   `json:"wordGoal"`
	Created         string                `json:"created"`
	Modified        string                `json:"modified"`
	ChapterOrder    []string              `json:"chapterOrder"`
	TabNames        map[string]string     `json:"tabNames"`
	ChapterTitles   map[string]string     `json:"chapterTitles"`
	WordCount       int                   `json:"wordCount"`
	ChapterNotes    map[string]string     `json:"chapterNotes"`
	DailyCounts     map[string]DailyCount `json:"dailyCounts"`
	SectionNotes    map[string]string     `json:"sectionNotes"`
	LastPosition    LastPosition          `json:"lastPosition"`
	RemovedChapters []string              `json:"removedChapters"`
	CoverImage      string                `json:"coverImage,omitempty"`
	CoverMode       string                `json:"coverMode,omitempty"`
	UUID            string                `json:"uuid"`
	Print           PrintConfig           `json:"print"`
	Novel           *NovelMeta            `json:"novel,omitempty"`
}

// InlineEntityRef represents an explicit entity link span inside a paragraph.
type InlineEntityRef struct {
	EntityID string `json:"entityId"`
	Surface  string `json:"surface"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
}

// Paragraph is a single prose paragraph inside a scene.
type Paragraph struct {
	Index      int               `json:"index"`
	HTML       string            `json:"html"`
	PlainText  string            `json:"plainText"`
	EntityRefs []InlineEntityRef `json:"entityRefs,omitempty"`
}

// Scene represents a logical scene inside a chapter (split on <p class="scene-break">***</p>).
type Scene struct {
	ID          string      `json:"id"`
	ChapterID   string      `json:"chapterId"`
	ChapterNum  int         `json:"chapterNum"`
	SceneInChap int         `json:"sceneInChapter"`
	GlobalNum   int         `json:"globalNum"`
	Title       string      `json:"title,omitempty"`
	Paragraphs  []Paragraph `json:"paragraphs"`
	WordCount   int         `json:"wordCount"`
	HTML        string      `json:"html"`
	PlainText   string      `json:"plainText"`
}

// Chapter represents a loaded chapter file and its parsed scenes.
type Chapter struct {
	ID          string           `json:"id"`
	Number      int              `json:"number"`
	Title       string           `json:"title"`
	Notes       string           `json:"notes,omitempty"`
	Epigraph    *ChapterEpigraph `json:"epigraph,omitempty"`
	RawContent  string           `json:"rawContent"`
	ContentHash string           `json:"contentHash"`
	WordCount   int              `json:"wordCount"`
	Scenes      []Scene          `json:"scenes"`
}

// SceneSheet stores dramaturgical metadata for a scene in scenes/<chapter-id>.json.
type SceneSheet struct {
	ID            string      `json:"id"`
	ChapterID     string      `json:"chapterId"`
	SceneInChap   int         `json:"sceneInChapter"`
	Title         string      `json:"title"`
	Synopsis      string      `json:"synopsis,omitempty"`
	Status        SceneStatus `json:"status,omitempty"`
	POV           string      `json:"pov,omitempty"`
	LocationID    string      `json:"locationId,omitempty"`
	CastIDs       []string    `json:"castIds,omitempty"`
	Goal          string      `json:"goal,omitempty"`
	Conflict      string      `json:"conflict,omitempty"`
	Turn          string      `json:"turn,omitempty"`
	Change        string      `json:"change,omitempty"`
	Polarity      Polarity    `json:"polarity,omitempty"`
	ElapsedTime   string      `json:"elapsedTime,omitempty"`
	CausalLink    string      `json:"causalLink,omitempty"` // therefore | but | meanwhile | and_then
	SetupSceneIDs []string    `json:"setupSceneIds,omitempty"`
}

// Note represents a Story Bible card stored in notes/<type>/<id>.md.
type Note struct {
	ID                string            `yaml:"id"                          json:"id"`
	Type              NoteType          `yaml:"type"                        json:"type"`
	Title             string            `yaml:"title"                       json:"title"`
	Aliases           []string          `yaml:"aliases,omitempty"           json:"aliases,omitempty"`
	ContextualAliases []string          `yaml:"contextualAliases,omitempty" json:"contextualAliases,omitempty"`
	Fields            map[string]string `yaml:"fields,omitempty"            json:"fields,omitempty"`
	Assets            []string          `yaml:"assets,omitempty"            json:"assets,omitempty"`
	InjectInContext   bool              `yaml:"injectInContext,omitempty"   json:"injectInContext,omitempty"`
	SettingScope      string            `yaml:"settingScope,omitempty"      json:"settingScope,omitempty"`
	CanonLock         []string          `yaml:"canonLock,omitempty"         json:"canonLock,omitempty"`
	Body              string            `yaml:"-"                           json:"body"`
	ContentHash       string            `yaml:"-"                           json:"contentHash,omitempty"`
	FilePath          string            `yaml:"-"                           json:"filePath,omitempty"`
	SourceRoot        string            `yaml:"-"                           json:"sourceRoot,omitempty"`
	SourceScope       string            `yaml:"-"                           json:"sourceScope,omitempty"`
}

// Edge represents a typed link between any two entities or scenes.
type Edge struct {
	ID              string       `json:"id"`
	From            string       `json:"from"`
	To              string       `json:"to"`
	Category        EdgeCategory `json:"category"`
	Label           string       `json:"label,omitempty"`
	History         string       `json:"history,omitempty"`
	Stakes          string       `json:"stakes,omitempty"`
	Evolution       string       `json:"evolution,omitempty"`
	SetupSceneID    string       `json:"setupSceneId,omitempty"`
	ValidFromScene  int          `json:"validFromScene,omitempty"`
	ValidUntilScene int          `json:"validUntilScene,omitempty"`
	Weight          float64      `json:"weight,omitempty"`
}

// CommentScope defines the structural level a comment or todo targets.
type CommentScope string

const (
	ScopeBook      CommentScope = "book"
	ScopeAct       CommentScope = "act"
	ScopeChapter   CommentScope = "chapter"
	ScopeScene     CommentScope = "scene"
	ScopeParagraph CommentScope = "paragraph"
	ScopeSentence  CommentScope = "sentence"
	ScopeSpan      CommentScope = "span"
	ScopeNote      CommentScope = "note"
)

// CommentStatus tracks the lifecycle of an editorial todo or margin comment.
type CommentStatus string

const (
	CommentOpen       CommentStatus = "open"
	CommentInProgress CommentStatus = "in_progress"
	CommentResolved   CommentStatus = "resolved"
	CommentWontFix    CommentStatus = "wontfix"
	CommentOrphaned   CommentStatus = "orphaned"
)

// ReviewTag identifies a quick-review diagnostic tag assigned to a manuscript paragraph.
type ReviewTag string

const (
	ReviewTagSlow      ReviewTag = "SLOW"
	ReviewTagConfusing ReviewTag = "CONFUSING"
	ReviewTagClunky    ReviewTag = "CLUNKY"
	KindReviewTag      string    = "review_tag"
)

// Comment represents an editorial todo, margin note, or beta-reader item.
type Comment struct {
	ID               string        `json:"id"`
	ExternalID       string        `json:"externalId,omitempty"`
	Scope            CommentScope  `json:"scope"`
	TargetID         string        `json:"targetId"`
	SceneNum         int           `json:"sceneNum,omitempty"`
	ParagraphIdx     int           `json:"paragraphIdx,omitempty"`
	SentenceIdx      int           `json:"sentenceIdx,omitempty"`
	Quote            string        `json:"quote,omitempty"`
	Prefix           string        `json:"prefix,omitempty"`
	Suffix           string        `json:"suffix,omitempty"`
	SimHash          uint64        `json:"simHash,omitempty"`
	Kind             string        `json:"kind"`               // todo | comment | question | continuity | pacing | line_edit | ai_review | review_tag
	Tag              ReviewTag     `json:"tag,omitempty"`      // SLOW | CONFUSING | CLUNKY
	Severity         string        `json:"severity,omitempty"` // tier1_structural | tier2_character | tier3_pacing | tier4_continuity | nit
	Author           string        `json:"author"`
	Body             string        `json:"body"`
	SuggestedReplace string        `json:"suggestedReplacement,omitempty"`
	Status           CommentStatus `json:"status"`
	CreatedAt        time.Time     `json:"createdAt"`
	ResolvedAt       *time.Time    `json:"resolvedAt,omitempty"`
}

// Darling represents a cut passage preserved in NEO-compatible darlings.json.
type Darling struct {
	ID           string `json:"id"`
	HTML         string `json:"html"`
	Text         string `json:"text"`
	ChapterID    string `json:"chapterId"`
	ChapterLabel string `json:"chapterLabel"`
	Date         string `json:"date"`
}

// Sticky represents a chapter-level sticky note in NEO-compatible stickies.json.
type Sticky struct {
	ID        string `json:"id"`
	ChapterID string `json:"chapterId,omitempty"`
	Text      string `json:"text"`
	Color     string `json:"color,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

// AssetSlot identifies the purpose of a linked visual/media asset.
type AssetSlot string

const (
	AssetSlotPortrait          AssetSlot = "portrait"
	AssetSlotTurnaround        AssetSlot = "turnaround"
	AssetSlotLocationPlate     AssetSlot = "location_plate"
	AssetSlotSceneIllustration AssetSlot = "scene_illustration"
	AssetSlotMoodboard         AssetSlot = "moodboard"
	AssetSlotCover             AssetSlot = "cover"
)

// AssetMeta stores metadata and generation provenance in assets/<id>.json.
type AssetMeta struct {
	ID             string    `json:"id"`
	TargetID       string    `json:"targetId"`
	Slot           AssetSlot `json:"slot"`
	FileName       string    `json:"fileName"`
	MimeType       string    `json:"mimeType,omitempty"`
	Prompt         string    `json:"prompt,omitempty"`
	NegativePrompt string    `json:"negativePrompt,omitempty"`
	ReferenceIDs   []string  `json:"referenceIds,omitempty"`
	Provider       string    `json:"provider,omitempty"`
	Model          string    `json:"model,omitempty"`
	Seed           string    `json:"seed,omitempty"`
	Notes          string    `json:"notes,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
}

// JournalEntry records a single agent or CLI mutation in .novel/journal.jsonl.
type JournalEntry struct {
	Timestamp  time.Time `json:"timestamp"`
	Actor      string    `json:"actor"`
	Policy     string    `json:"policy"`
	Action     string    `json:"action"`
	Target     string    `json:"target"`
	Summary    string    `json:"summary"`
	WordsDelta int       `json:"wordsDelta,omitempty"`
}

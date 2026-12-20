package storage

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/darkliquid/novel/pkg/core"
)

const matterDir = "matter"

func validateRelativeID(id string) error {
	if id == "" || strings.TrimSpace(id) != id {
		return fmt.Errorf("storage: invalid id %q", id)
	}
	if id == "." || id == ".." ||
		strings.Contains(id, "..") ||
		strings.ContainsAny(id, `/\`) ||
		strings.ContainsRune(id, 0) ||
		!filepath.IsLocal(id) ||
		filepath.Base(id) != id {
		return fmt.Errorf("storage: invalid id %q", id)
	}
	return nil
}

func cloneBoolPtr(b *bool) *bool {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}

func cloneMatterEntry(e core.MatterEntry) core.MatterEntry {
	e.IncludeInTOC = cloneBoolPtr(e.IncludeInTOC)
	return e
}

func cloneMatterEntries(entries []core.MatterEntry) []core.MatterEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]core.MatterEntry, len(entries))
	for i, e := range entries {
		out[i] = cloneMatterEntry(e)
	}
	return out
}

func sanitizeTrimmed(s string) string {
	cleaned, _ := SanitizeText(s)
	return strings.TrimSpace(cleaned)
}

func (p *Project) matterFormatPath(id string) string {
	if p == nil || validateRelativeID(id) != nil {
		return ""
	}
	ext := extHTML
	if p.ProseFormat() == core.ProseFormatMarkdown {
		ext = extMD
	}
	return filepath.Join(p.Root, matterDir, id+ext)
}

func effectiveMatterTitle(entry core.MatterEntry) string {
	if t := strings.TrimSpace(entry.Title); t != "" {
		return t
	}
	return core.DefaultMatterTitle(entry.Kind)
}

func (p *Project) ensureNovelMeta() *core.NovelMeta {
	if p.Manifest.Novel == nil {
		p.Manifest.Novel = &core.NovelMeta{
			ProseFormat: core.ProseFormatNEOHTML,
			WritePolicy: core.WritePolicyAsk,
		}
	}
	return p.Manifest.Novel
}

func (p *Project) findMatterEntry(id string) (core.MatterPlacement, int, core.MatterEntry, bool) {
	if p == nil || p.Manifest.Novel == nil {
		return "", -1, core.MatterEntry{}, false
	}
	for i, e := range p.Manifest.Novel.FrontMatter {
		if e.ID == id {
			return core.MatterFront, i, cloneMatterEntry(e), true
		}
	}
	for i, e := range p.Manifest.Novel.BackMatter {
		if e.ID == id {
			return core.MatterBack, i, cloneMatterEntry(e), true
		}
	}
	return "", -1, core.MatterEntry{}, false
}

func (p *Project) matterSlicePtr(placement core.MatterPlacement) (*[]core.MatterEntry, error) {
	novel := p.ensureNovelMeta()
	switch placement {
	case core.MatterFront:
		return &novel.FrontMatter, nil
	case core.MatterBack:
		return &novel.BackMatter, nil
	default:
		return nil, fmt.Errorf("storage: invalid matter placement %q", placement)
	}
}

func encodeMatterContent(rawContent string, isMarkdown bool, format core.ProseFormat) (string, error) {
	if format == core.ProseFormatMarkdown {
		return encodeMatterMarkdown(rawContent, isMarkdown)
	}
	if isMarkdown {
		return MarkdownToNEOHTML(rawContent)
	}
	cleaned, _ := SanitizeHTML(rawContent)
	return cleaned, nil
}

func encodeMatterMarkdown(rawContent string, isMarkdown bool) (string, error) {
	var md string
	if isMarkdown {
		md, _ = SanitizeText(rawContent)
	} else {
		cleanHTML, _ := SanitizeHTML(rawContent)
		converted, err := NEOHTMLToMarkdown(cleanHTML)
		if err != nil {
			return "", err
		}
		md = converted
	}
	if md != "" && !strings.HasSuffix(md, "\n") {
		md += "\n"
	}
	return md, nil
}

// MatterPath resolves the file path for a front/back-matter ID under matter/,
// checking both .html and .md and returning "" if the ID is invalid.
func (p *Project) MatterPath(id string) string {
	if p == nil || validateRelativeID(id) != nil {
		return ""
	}
	ext := extHTML
	if p.ProseFormat() == core.ProseFormatMarkdown {
		ext = extMD
	}
	primary := filepath.Join(p.Root, matterDir, id+ext)
	if _, err := os.Stat(primary); err == nil {
		return primary
	}
	altExt := extMD
	if ext == extMD {
		altExt = extHTML
	}
	alt := filepath.Join(p.Root, matterDir, id+altExt)
	if _, err := os.Stat(alt); err == nil {
		return alt
	}
	return primary
}

// ListMatter returns cloned matter manifest entries for front, back, or combined
// (front followed by back when placement is "").
func (p *Project) ListMatter(placement core.MatterPlacement) []core.MatterEntry {
	if p == nil || p.Manifest.Novel == nil {
		return nil
	}
	switch placement {
	case core.MatterFront:
		return cloneMatterEntries(p.Manifest.Novel.FrontMatter)
	case core.MatterBack:
		return cloneMatterEntries(p.Manifest.Novel.BackMatter)
	case "":
		front := p.Manifest.Novel.FrontMatter
		back := p.Manifest.Novel.BackMatter
		if len(front) == 0 && len(back) == 0 {
			return nil
		}
		out := make([]core.MatterEntry, 0, len(front)+len(back))
		for _, e := range front {
			out = append(out, cloneMatterEntry(e))
		}
		for _, e := range back {
			out = append(out, cloneMatterEntry(e))
		}
		return out
	default:
		return nil
	}
}

// LoadMatter reads and parses a single front- or back-matter section by ID,
// flattening paragraphs across any parsed scenes into a single 0-indexed slice.
func (p *Project) LoadMatter(id string) (core.MatterSection, error) {
	if err := validateRelativeID(id); err != nil {
		return core.MatterSection{}, err
	}
	placement, _, entry, ok := p.findMatterEntry(id)
	if !ok {
		return core.MatterSection{}, fmt.Errorf("storage: matter %q not found", id)
	}

	mPath := p.MatterPath(id)
	rawBytes, err := os.ReadFile(mPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			rawBytes = nil
		} else {
			return core.MatterSection{}, fmt.Errorf("storage: read matter %q: %w", id, err)
		}
	}

	format := p.ProseFormat()
	if strings.HasSuffix(mPath, extMD) {
		format = core.ProseFormatMarkdown
	} else if strings.HasSuffix(mPath, extHTML) {
		format = core.ProseFormatNEOHTML
	}

	raw := string(rawBytes)
	scenes, err := ParseChapterContent(id, 1, raw, format)
	if err != nil {
		return core.MatterSection{}, err
	}

	paragraphs, htmlOut, plainOut, wordCount := flattenMatterParagraphs(scenes)

	return core.MatterSection{
		ID:           entry.ID,
		Placement:    placement,
		Kind:         entry.Kind,
		Title:        effectiveMatterTitle(entry),
		Attribution:  entry.Attribution,
		IncludeInTOC: core.EffectiveMatterIncludeInTOC(placement, entry),
		PreTOC:       core.IsPreTOCMatter(placement, entry.Kind),
		RawContent:   raw,
		ContentHash:  ContentHash(rawBytes),
		WordCount:    wordCount,
		Paragraphs:   paragraphs,
		HTML:         htmlOut,
		PlainText:    plainOut,
	}, nil
}

func flattenMatterParagraphs(scenes []core.Scene) ([]core.Paragraph, string, string, int) {
	var paragraphs []core.Paragraph
	var htmlBuf, plainBuf strings.Builder
	totalWords := 0

	for _, sc := range scenes {
		for _, para := range sc.Paragraphs {
			para.Index = len(paragraphs)
			paragraphs = append(paragraphs, para)
			if len(paragraphs) > 1 {
				plainBuf.WriteString("\n\n")
			}
			htmlBuf.WriteString(para.HTML)
			plainBuf.WriteString(para.PlainText)
			totalWords += CountWords(para.PlainText)
		}
	}

	return paragraphs, htmlBuf.String(), plainBuf.String(), totalWords
}

// LoadAllMatter loads all front-matter and back-matter sections in manifest order.
func (p *Project) LoadAllMatter() ([]core.MatterSection, []core.MatterSection, error) {
	if p == nil || p.Manifest.Novel == nil {
		return nil, nil, nil
	}
	frontEntries := p.Manifest.Novel.FrontMatter
	backEntries := p.Manifest.Novel.BackMatter

	front := make([]core.MatterSection, 0, len(frontEntries))
	for _, e := range frontEntries {
		sec, err := p.LoadMatter(e.ID)
		if err != nil {
			return nil, nil, err
		}
		front = append(front, sec)
	}

	back := make([]core.MatterSection, 0, len(backEntries))
	for _, e := range backEntries {
		sec, err := p.LoadMatter(e.ID)
		if err != nil {
			return nil, nil, err
		}
		back = append(back, sec)
	}

	return front, back, nil
}

// ResolveMatter resolves a matter section by exact ID, 1-based combined index,
// unique case-insensitive MatterKind, or case-insensitive title match.
func (p *Project) ResolveMatter(ref string) (core.MatterSection, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return core.MatterSection{}, errors.New("storage: empty matter reference")
	}

	all := p.ListMatter("")
	for _, e := range all {
		if e.ID == ref {
			return p.LoadMatter(e.ID)
		}
	}

	if num, err := strconv.Atoi(ref); err == nil {
		if num < 1 || num > len(all) {
			return core.MatterSection{}, fmt.Errorf("storage: matter #%d out of range (1..%d)", num, len(all))
		}
		return p.LoadMatter(all[num-1].ID)
	}

	if id, matched, err := resolveUniqueMatterMatch(all, func(e core.MatterEntry) bool {
		return strings.EqualFold(string(e.Kind), ref)
	}, "kind", ref); err != nil {
		return core.MatterSection{}, err
	} else if matched {
		return p.LoadMatter(id)
	}

	if id, matched, err := resolveUniqueMatterMatch(all, func(e core.MatterEntry) bool {
		return strings.EqualFold(effectiveMatterTitle(e), ref)
	}, "title", ref); err != nil {
		return core.MatterSection{}, err
	} else if matched {
		return p.LoadMatter(id)
	}

	return core.MatterSection{}, fmt.Errorf("storage: matter %q not found", ref)
}

func resolveUniqueMatterMatch(
	entries []core.MatterEntry,
	match func(core.MatterEntry) bool,
	label, ref string,
) (string, bool, error) {
	var hits []string
	for _, e := range entries {
		if match(e) {
			hits = append(hits, e.ID)
		}
	}
	if len(hits) == 1 {
		return hits[0], true, nil
	}
	if len(hits) > 1 {
		return "", false, fmt.Errorf("storage: ambiguous matter %s %q (%d matches)", label, ref, len(hits))
	}
	return "", false, nil
}

// CreateMatter validates, persists prose to matter/<id>.(html|md), registers the
// section in FrontMatter or BackMatter, and returns the loaded MatterSection.
func (p *Project) CreateMatter(
	placement core.MatterPlacement,
	entry core.MatterEntry,
	rawContent string,
	isMarkdown bool,
) (core.MatterSection, error) {
	if !core.ValidMatterKind(entry.Kind) {
		return core.MatterSection{}, fmt.Errorf("storage: invalid matter kind %q", entry.Kind)
	}
	if placement == "" {
		placement = core.DefaultMatterPlacement(entry.Kind)
	}
	if !core.ValidMatterPlacement(placement) {
		return core.MatterSection{}, fmt.Errorf("storage: invalid matter placement %q", placement)
	}

	entry.ID = strings.TrimSpace(entry.ID)
	if entry.ID == "" {
		entry.ID = "m-" + shortID()
	} else {
		if err := validateRelativeID(entry.ID); err != nil {
			return core.MatterSection{}, err
		}
		if _, _, _, exists := p.findMatterEntry(entry.ID); exists {
			return core.MatterSection{}, fmt.Errorf("storage: matter %q already exists", entry.ID)
		}
	}

	entry.Title = sanitizeTrimmed(entry.Title)
	entry.Attribution = sanitizeTrimmed(entry.Attribution)
	entry.IncludeInTOC = cloneBoolPtr(entry.IncludeInTOC)

	encoded, err := encodeMatterContent(rawContent, isMarkdown, p.ProseFormat())
	if err != nil {
		return core.MatterSection{}, err
	}

	mPath := p.matterFormatPath(entry.ID)
	if mPath == "" {
		return core.MatterSection{}, fmt.Errorf("storage: invalid id %q", entry.ID)
	}
	if err := WriteFileAtomic(mPath, []byte(encoded), filePerm); err != nil {
		return core.MatterSection{}, err
	}

	listPtr, err := p.matterSlicePtr(placement)
	if err != nil {
		return core.MatterSection{}, err
	}
	prev := *listPtr
	*listPtr = append(cloneMatterEntries(prev), entry)
	if err := p.SaveManifest(); err != nil {
		*listPtr = prev
		_ = os.Remove(mPath)
		return core.MatterSection{}, err
	}

	return p.LoadMatter(entry.ID)
}

// SaveMatter updates the prose file for an existing matter section and returns
// the reloaded MatterSection.
func (p *Project) SaveMatter(id, rawContent string, isMarkdown bool) (core.MatterSection, error) {
	if err := validateRelativeID(id); err != nil {
		return core.MatterSection{}, err
	}
	if _, _, _, ok := p.findMatterEntry(id); !ok {
		return core.MatterSection{}, fmt.Errorf("storage: matter %q not found", id)
	}

	mPath := p.MatterPath(id)
	format := p.ProseFormat()
	if strings.HasSuffix(mPath, extMD) {
		format = core.ProseFormatMarkdown
	} else if strings.HasSuffix(mPath, extHTML) {
		format = core.ProseFormatNEOHTML
	}

	encoded, err := encodeMatterContent(rawContent, isMarkdown, format)
	if err != nil {
		return core.MatterSection{}, err
	}
	if err := WriteFileAtomic(mPath, []byte(encoded), filePerm); err != nil {
		return core.MatterSection{}, err
	}

	return p.LoadMatter(id)
}

// UpdateMatterMeta updates metadata for an existing matter section, moving it
// between FrontMatter and BackMatter when placement changes. Empty placement or
// kind preserves the existing value; empty title or attribution resets/clears it,
// and a nil includeInTOC resets TOC inclusion to the kind's default.
func (p *Project) UpdateMatterMeta(
	id string,
	placement core.MatterPlacement,
	kind core.MatterKind,
	title, attribution string,
	includeInTOC *bool,
) (core.MatterSection, error) {
	if err := validateRelativeID(id); err != nil {
		return core.MatterSection{}, err
	}
	oldPlacement, oldIdx, entry, ok := p.findMatterEntry(id)
	if !ok {
		return core.MatterSection{}, fmt.Errorf("storage: matter %q not found", id)
	}

	if placement == "" {
		placement = oldPlacement
	}
	if !core.ValidMatterPlacement(placement) {
		return core.MatterSection{}, fmt.Errorf("storage: invalid matter placement %q", placement)
	}

	if kind == "" {
		kind = entry.Kind
	}
	if !core.ValidMatterKind(kind) {
		return core.MatterSection{}, fmt.Errorf("storage: invalid matter kind %q", kind)
	}

	entry.Kind = kind
	entry.Title = sanitizeTrimmed(title)
	entry.Attribution = sanitizeTrimmed(attribution)
	entry.IncludeInTOC = cloneBoolPtr(includeInTOC)

	novel := p.ensureNovelMeta()
	prevFront := novel.FrontMatter
	prevBack := novel.BackMatter

	oldListPtr, err := p.matterSlicePtr(oldPlacement)
	if err != nil {
		return core.MatterSection{}, err
	}
	if placement == oldPlacement {
		updated := cloneMatterEntries(*oldListPtr)
		updated[oldIdx] = entry
		*oldListPtr = updated
	} else {
		newListPtr, err := p.matterSlicePtr(placement)
		if err != nil {
			return core.MatterSection{}, err
		}
		*oldListPtr = slices.Delete(cloneMatterEntries(*oldListPtr), oldIdx, oldIdx+1)
		*newListPtr = append(cloneMatterEntries(*newListPtr), entry)
	}

	if err := p.SaveManifest(); err != nil {
		novel.FrontMatter = prevFront
		novel.BackMatter = prevBack
		return core.MatterSection{}, err
	}
	return p.LoadMatter(id)
}

// ReorderMatter reorders all entries within a placement using an exact permutation of IDs.
func (p *Project) ReorderMatter(placement core.MatterPlacement, orderedIDs []string) error {
	if !core.ValidMatterPlacement(placement) {
		return fmt.Errorf("storage: invalid matter placement %q", placement)
	}
	listPtr, err := p.matterSlicePtr(placement)
	if err != nil {
		return err
	}
	current := *listPtr
	if len(orderedIDs) != len(current) {
		return fmt.Errorf(
			"storage: reorder %s matter requires %d IDs, got %d",
			placement,
			len(current),
			len(orderedIDs),
		)
	}

	byID := make(map[string]core.MatterEntry, len(current))
	for _, e := range current {
		byID[e.ID] = cloneMatterEntry(e)
	}

	reordered := make([]core.MatterEntry, 0, len(orderedIDs))
	seen := make(map[string]bool, len(orderedIDs))
	for _, id := range orderedIDs {
		if seen[id] {
			return fmt.Errorf("storage: duplicate matter id %q in reorder list", id)
		}
		entry, ok := byID[id]
		if !ok {
			return fmt.Errorf("storage: unknown matter id %q in %s reorder list", id, placement)
		}
		seen[id] = true
		reordered = append(reordered, entry)
	}

	prev := *listPtr
	*listPtr = reordered
	if err := p.SaveManifest(); err != nil {
		*listPtr = prev
		return err
	}
	return nil
}

// MoveMatter shifts a matter section by delta (-1 up, +1 down) within its placement,
// clamping to slice bounds, and returns its new 0-based index.
func (p *Project) MoveMatter(id string, delta int) (int, error) {
	if err := validateRelativeID(id); err != nil {
		return 0, err
	}
	placement, idx, entry, ok := p.findMatterEntry(id)
	if !ok {
		return 0, fmt.Errorf("storage: matter %q not found", id)
	}
	listPtr, err := p.matterSlicePtr(placement)
	if err != nil {
		return 0, err
	}
	prev := *listPtr

	newIdx := max(0, min(idx+delta, len(prev)-1))
	if newIdx == idx {
		return idx, nil
	}

	updated := slices.Delete(cloneMatterEntries(prev), idx, idx+1)
	updated = slices.Insert(updated, newIdx, entry)
	*listPtr = updated
	if err := p.SaveManifest(); err != nil {
		*listPtr = prev
		return 0, err
	}
	return newIdx, nil
}

// DeleteMatter removes a matter section from book.json and deletes its files on disk.
func (p *Project) DeleteMatter(id string) error {
	if err := validateRelativeID(id); err != nil {
		return err
	}
	placement, idx, _, ok := p.findMatterEntry(id)
	if !ok {
		return fmt.Errorf("storage: matter %q not found", id)
	}
	listPtr, err := p.matterSlicePtr(placement)
	if err != nil {
		return err
	}
	prev := *listPtr
	*listPtr = slices.Delete(cloneMatterEntries(prev), idx, idx+1)
	if err := p.SaveManifest(); err != nil {
		*listPtr = prev
		return err
	}

	for _, ext := range []string{extHTML, extMD} {
		path := filepath.Join(p.Root, matterDir, id+ext)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("storage: remove matter file %q: %w", path, err)
		}
	}
	return nil
}

// SetChapterEpigraph sets or clears (when ep.Text is empty/whitespace) a chapter's epigraph.
func (p *Project) SetChapterEpigraph(chapterID string, ep core.ChapterEpigraph) error {
	if !slices.Contains(p.Manifest.ChapterOrder, chapterID) {
		return fmt.Errorf("storage: chapter %q not found", chapterID)
	}
	novel := p.ensureNovelMeta()
	text := sanitizeTrimmed(ep.Text)
	attr := sanitizeTrimmed(ep.Attribution)

	prev := novel.ChapterEpigraphs
	next := maps.Clone(prev)

	if text == "" {
		delete(next, chapterID)
		if len(next) == 0 {
			next = nil
		}
	} else {
		if next == nil {
			next = map[string]core.ChapterEpigraph{}
		}
		next[chapterID] = core.ChapterEpigraph{
			Text:        text,
			Attribution: attr,
		}
	}

	novel.ChapterEpigraphs = next
	if err := p.SaveManifest(); err != nil {
		novel.ChapterEpigraphs = prev
		return err
	}
	return nil
}

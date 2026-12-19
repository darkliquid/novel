package storage

import (
	"bytes"
	"errors"
	"fmt"
	stdhtml "html"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	xhtml "golang.org/x/net/html"

	"github.com/darkliquid/novel/pkg/core"
)

const sceneBreakHTML = `<p class="scene-break">***</p>`

type sceneBreakKind int

const (
	breakNone sceneBreakKind = iota
	breakLoose
	breakExplicit
)

var (
	wikiAliasRe  = regexp.MustCompile(`\[\[([^\]|\n]+)\|([^\]\n]+)\]\]`)
	wikiSimpleRe = regexp.MustCompile(`\[\[([^\]\n]+)\]\]`)
	atLinkRe     = regexp.MustCompile(`\[([^\]\n]+)\]\(@([a-zA-Z0-9_:-]+)\)`)
	sceneBreakRe = regexp.MustCompile(`(?m)^\s*(\*\s*\*\s*\*|---\s*$|___\s*$)\s*$`)
)

// ParseChapterContent parses chapter prose (NEO HTML or Markdown) into logical
// scenes and paragraphs.
func ParseChapterContent(chapterID string, chapterNum int, raw string, format core.ProseFormat) ([]core.Scene, error) {
	if format == core.ProseFormatMarkdown {
		return parseMarkdownChapter(chapterID, chapterNum, raw)
	}
	return ParseNEOHTML(chapterID, chapterNum, raw)
}

func parseMarkdownChapter(chapterID string, chapterNum int, raw string) ([]core.Scene, error) {
	raw, _ = SanitizeText(raw)
	if strings.TrimSpace(raw) == "" {
		return []core.Scene{newScene(chapterID, chapterNum, 1)}, nil
	}
	sections := sceneBreakRe.Split(raw, -1)
	var out strings.Builder
	for i, sec := range sections {
		if i > 0 {
			out.WriteString(sceneBreakHTML)
		}
		if strings.TrimSpace(sec) == "" {
			continue
		}
		htmlChunk, err := MarkdownToNEOHTML(sec)
		if err != nil {
			return nil, err
		}
		out.WriteString(htmlChunk)
	}
	return ParseNEOHTML(chapterID, chapterNum, out.String())
}

// ParseNEOHTML parses a NEO Editor HTML chapter file into scenes split by
// <p class="scene-break">***</p>.
func ParseNEOHTML(chapterID string, chapterNum int, rawHTML string) ([]core.Scene, error) {
	trimmed := strings.TrimSpace(rawHTML)
	if trimmed == "" {
		return []core.Scene{newScene(chapterID, chapterNum, 1)}, nil
	}

	wrapped := "<div>" + rawHTML + "</div>"
	root, err := xhtml.Parse(strings.NewReader(wrapped))
	if err != nil {
		return nil, fmt.Errorf("storage: parse neo html: %w", err)
	}

	container := findDivContainer(root)
	if container == nil {
		return nil, errors.New("storage: neo html missing container")
	}

	var scenes []core.Scene
	current := newScene(chapterID, chapterNum, 1)
	endedWithExplicitBreak := false

	for child := container.FirstChild; child != nil; child = child.NextSibling {
		bKind, p, ok, err := parseChildNode(child, len(current.Paragraphs))
		if err != nil {
			return nil, err
		}
		switch bKind {
		case breakExplicit:
			finalizeScene(&current)
			scenes = append(scenes, current)
			current = newScene(chapterID, chapterNum, len(scenes)+1)
			endedWithExplicitBreak = true
		case breakLoose:
			if len(current.Paragraphs) > 0 || len(scenes) == 0 {
				finalizeScene(&current)
				scenes = append(scenes, current)
				current = newScene(chapterID, chapterNum, len(scenes)+1)
			}
			endedWithExplicitBreak = false
		case breakNone:
			if ok {
				current.Paragraphs = append(current.Paragraphs, p)
				endedWithExplicitBreak = false
			}
		}
	}

	if len(current.Paragraphs) > 0 || len(scenes) == 0 || endedWithExplicitBreak {
		finalizeScene(&current)
		scenes = append(scenes, current)
	}

	return scenes, nil
}

func parseChildNode(child *xhtml.Node, idx int) (sceneBreakKind, core.Paragraph, bool, error) {
	if child.Type == xhtml.TextNode {
		text := strings.TrimSpace(child.Data)
		if text == "" {
			return breakNone, core.Paragraph{}, false, nil
		}
		if isSceneBreakText(text) {
			return breakLoose, core.Paragraph{}, false, nil
		}
		return breakNone, buildParagraph(idx, "<p>"+stdhtml.EscapeString(text)+"</p>", text, nil), true, nil
	}
	if child.Type != xhtml.ElementNode {
		return breakNone, core.Paragraph{}, false, nil
	}
	if bKind := classifySceneBreakNode(child); bKind != breakNone {
		return bKind, core.Paragraph{}, false, nil
	}
	plain, refs := extractPlainAndRefs(child)
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return breakNone, core.Paragraph{}, false, nil
	}
	var buf bytes.Buffer
	if err := xhtml.Render(&buf, child); err != nil {
		return breakNone, core.Paragraph{}, false, fmt.Errorf("storage: render paragraph: %w", err)
	}
	return breakNone, buildParagraph(idx, buf.String(), plain, refs), true, nil
}

// RenderNEOHTML serializes scenes back into sanitized NEO-compatible chapter HTML.
func RenderNEOHTML(scenes []core.Scene) string {
	if len(scenes) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, sc := range scenes {
		if i > 0 {
			sb.WriteString(sceneBreakHTML)
		}
		switch {
		case len(sc.Paragraphs) > 0:
			for _, p := range sc.Paragraphs {
				if strings.TrimSpace(p.HTML) != "" {
					cleanHTML, _ := SanitizeHTML(p.HTML)
					sb.WriteString(cleanHTML)
				} else if strings.TrimSpace(p.PlainText) != "" {
					cleanPlain, _ := SanitizeText(p.PlainText)
					sb.WriteString("<p>")
					sb.WriteString(stdhtml.EscapeString(cleanPlain))
					sb.WriteString("</p>")
				}
			}
		case strings.TrimSpace(sc.HTML) != "":
			cleanHTML, _ := SanitizeHTML(sc.HTML)
			sb.WriteString(cleanHTML)
		case strings.TrimSpace(sc.PlainText) != "":
			cleanPlain, _ := SanitizeText(sc.PlainText)
			for _, block := range splitBlocks(cleanPlain) {
				sb.WriteString("<p>")
				sb.WriteString(stdhtml.EscapeString(block))
				sb.WriteString("</p>")
			}
		}
	}
	return sb.String()
}

// MarkdownToNEOHTML converts Markdown prose (including *** scene breaks and
// [[id|alias]] / [alias](@type:id) inline entity links) to NEO-compatible HTML.
func MarkdownToNEOHTML(md string) (string, error) {
	md, _ = SanitizeText(md)
	trimmed := strings.TrimSpace(md)
	if trimmed == "" {
		return "", nil
	}

	sections := sceneBreakRe.Split(trimmed, -1)
	var out strings.Builder
	gm := goldmark.New(goldmark.WithRendererOptions(gmhtml.WithUnsafe()))

	nonEmptyCount := 0
	for _, sec := range sections {
		sec = strings.TrimSpace(sec)
		if sec == "" {
			continue
		}
		if nonEmptyCount > 0 {
			out.WriteString(sceneBreakHTML)
		}
		nonEmptyCount++

		converted := convertInlineMarkdownLinksToHTML(sec)
		var buf bytes.Buffer
		if err := gm.Convert([]byte(converted), &buf); err != nil {
			return "", fmt.Errorf("storage: markdown to html: %w", err)
		}
		htmlChunk := strings.TrimSpace(buf.String())
		// Remove newlines between tags to match NEO's compact HTML paragraphs.
		htmlChunk = strings.ReplaceAll(htmlChunk, "</p>\n<p>", "</p><p>")
		out.WriteString(htmlChunk)
	}
	return out.String(), nil
}

// NEOHTMLToMarkdown converts NEO HTML chapters into clean Markdown with ***
// scene breaks and [[entity|alias]] inline links.
func NEOHTMLToMarkdown(rawHTML string) (string, error) {
	scenes, err := ParseNEOHTML("tmp", 1, rawHTML)
	if err != nil {
		return "", err
	}
	var secOut []string
	for _, sc := range scenes {
		var paras []string
		for _, p := range sc.Paragraphs {
			mdPara := htmlParaToMarkdown(p.HTML)
			if strings.TrimSpace(mdPara) != "" {
				paras = append(paras, mdPara)
			}
		}
		secOut = append(secOut, strings.Join(paras, "\n\n"))
	}
	return strings.Join(secOut, "\n\n***\n\n"), nil
}

// CountWords counts lexical words in plain text.
func CountWords(plain string) int {
	count := 0
	inWord := false
	for _, r := range plain {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '’' {
			if !inWord {
				count++
				inWord = true
			}
		} else {
			inWord = false
		}
	}
	return count
}

func convertInlineMarkdownLinksToHTML(s string) string {
	s = wikiAliasRe.ReplaceAllStringFunc(s, func(m string) string {
		parts := wikiAliasRe.FindStringSubmatch(m)
		return fmt.Sprintf(
			`<span data-entity="%s">%s</span>`,
			stdhtml.EscapeString(strings.TrimSpace(parts[1])),
			stdhtml.EscapeString(parts[2]),
		)
	})
	s = wikiSimpleRe.ReplaceAllStringFunc(s, func(m string) string {
		parts := wikiSimpleRe.FindStringSubmatch(m)
		target := strings.TrimSpace(parts[1])
		return fmt.Sprintf(
			`<span data-entity="%s">%s</span>`,
			stdhtml.EscapeString(target),
			stdhtml.EscapeString(target),
		)
	})
	s = atLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		parts := atLinkRe.FindStringSubmatch(m)
		return fmt.Sprintf(
			`<span data-entity="%s">%s</span>`,
			stdhtml.EscapeString(strings.TrimSpace(parts[2])),
			stdhtml.EscapeString(parts[1]),
		)
	})
	return s
}

// HTMLParaToMarkdown converts a single NEO HTML paragraph into editable Markdown.
func HTMLParaToMarkdown(pHTML string) string {
	return htmlParaToMarkdown(pHTML)
}

// ParseMarkdownParagraphs converts edited Markdown into normalized NEO HTML/plain paragraphs.
func ParseMarkdownParagraphs(md string) ([]core.Paragraph, error) {
	trimmed := strings.TrimSpace(md)
	if trimmed == "" {
		return nil, nil
	}
	rawHTML, err := MarkdownToNEOHTML(trimmed)
	if err != nil {
		return nil, err
	}
	scenes, err := ParseNEOHTML("edit", 1, rawHTML)
	if err != nil {
		return nil, err
	}
	var out []core.Paragraph
	for _, sc := range scenes {
		for _, p := range sc.Paragraphs {
			p.Index = len(out)
			out = append(out, p)
		}
	}
	return out, nil
}

func htmlParaToMarkdown(pHTML string) string {
	wrapped := "<div>" + pHTML + "</div>"
	root, err := xhtml.Parse(strings.NewReader(wrapped))
	if err != nil {
		return pHTML
	}
	var sb strings.Builder
	walkHTMLToMarkdown(root, &sb)
	return strings.TrimSpace(sb.String())
}

func walkHTMLToMarkdown(n *xhtml.Node, sb *strings.Builder) {
	if n.Type == xhtml.TextNode {
		sb.WriteString(n.Data)
		return
	}
	if n.Type != xhtml.ElementNode {
		walkChildrenMarkdown(n, sb)
		return
	}
	switch n.Data {
	case "i", "em":
		sb.WriteString("*")
		walkChildrenMarkdown(n, sb)
		sb.WriteString("*")
	case "b", "strong":
		sb.WriteString("**")
		walkChildrenMarkdown(n, sb)
		sb.WriteString("**")
	case "span":
		if ent := attrVal(n, "data-entity"); ent != "" {
			var inner strings.Builder
			collectText(n, &inner)
			writeEntityLinkMarkdown(sb, ent, inner.String())
			return
		}
		walkChildrenMarkdown(n, sb)
	case "br":
		sb.WriteString("  \n")
	default:
		walkChildrenMarkdown(n, sb)
	}
}

func walkChildrenMarkdown(n *xhtml.Node, sb *strings.Builder) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkHTMLToMarkdown(c, sb)
	}
}

func writeEntityLinkMarkdown(sb *strings.Builder, ent, surface string) {
	sb.WriteString("[[")
	sb.WriteString(ent)
	if surface != ent {
		sb.WriteString("|")
		sb.WriteString(surface)
	}
	sb.WriteString("]]")
}

func sceneID(chapterID string, sceneInChap int) string {
	return fmt.Sprintf("%s#s%d", chapterID, sceneInChap)
}

func newScene(chapterID string, chapterNum, sceneInChap int) core.Scene {
	return core.Scene{
		ID:          sceneID(chapterID, sceneInChap),
		ChapterID:   chapterID,
		ChapterNum:  chapterNum,
		SceneInChap: sceneInChap,
	}
}

func finalizeScene(sc *core.Scene) {
	var htmlBuf, plainBuf strings.Builder
	totalWords := 0
	for i, p := range sc.Paragraphs {
		if i > 0 {
			plainBuf.WriteString("\n\n")
		}
		htmlBuf.WriteString(p.HTML)
		plainBuf.WriteString(p.PlainText)
		totalWords += CountWords(p.PlainText)
	}
	sc.HTML = htmlBuf.String()
	sc.PlainText = plainBuf.String()
	sc.WordCount = totalWords
}

func buildParagraph(idx int, pHTML, plain string, refs []core.InlineEntityRef) core.Paragraph {
	return core.Paragraph{
		Index:      idx,
		HTML:       pHTML,
		PlainText:  plain,
		EntityRefs: refs,
	}
}

func findDivContainer(n *xhtml.Node) *xhtml.Node {
	if n.Type == xhtml.ElementNode && n.Data == "div" {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findDivContainer(c); found != nil {
			return found
		}
	}
	return nil
}

func classifySceneBreakNode(n *xhtml.Node) sceneBreakKind {
	if n.Data == "hr" {
		return breakLoose
	}
	if n.Data == "p" {
		cls := attrVal(n, "class")
		if slices.Contains(strings.Fields(cls), "scene-break") {
			return breakExplicit
		}
		var sb strings.Builder
		collectText(n, &sb)
		if isSceneBreakText(strings.TrimSpace(sb.String())) {
			return breakLoose
		}
	}
	return breakNone
}

func isSceneBreakText(t string) bool {
	return t == "***" || t == "* * *" || t == "---" || t == "###"
}

func attrVal(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func collectText(n *xhtml.Node, sb *strings.Builder) {
	if n.Type == xhtml.TextNode {
		sb.WriteString(n.Data)
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		collectText(c, sb)
	}
}

func extractPlainAndRefs(n *xhtml.Node) (string, []core.InlineEntityRef) {
	var sb strings.Builder
	var refs []core.InlineEntityRef
	var walk func(*xhtml.Node)
	walk = func(cur *xhtml.Node) {
		if cur.Type == xhtml.TextNode {
			sb.WriteString(cur.Data)
			return
		}
		if cur.Type == xhtml.ElementNode {
			if cur.Data == "br" {
				sb.WriteString("\n")
				return
			}
			ent := attrVal(cur, "data-entity")
			if ent != "" {
				start := sb.Len()
				for c := cur.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
				end := sb.Len()
				refs = append(refs, core.InlineEntityRef{
					EntityID: ent,
					Surface:  sb.String()[start:end],
					Start:    start,
					End:      end,
				})
				return
			}
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return sb.String(), refs
}

func splitBlocks(plain string) []string {
	raw := strings.Split(strings.ReplaceAll(plain, "\r\n", "\n"), "\n\n")
	out := make([]string, 0, len(raw))
	for _, b := range raw {
		b = strings.TrimSpace(b)
		if b != "" {
			out = append(out, b)
		}
	}
	return out
}

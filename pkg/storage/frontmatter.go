package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/darkliquid/novel-mcp/pkg/core"
)

// ParseNoteMarkdown parses a Story Bible Markdown file with YAML frontmatter.
// It also handles MondoWrite's inline JSON `fiche:` field if encountered.
func ParseNoteMarkdown(idFallback string, raw []byte) (core.Note, error) {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return core.Note{
			ID:          idFallback,
			Type:        core.NoteTypeIdea,
			Title:       idFallback,
			Body:        strings.TrimSpace(text),
			ContentHash: ContentHash(raw),
		}, nil
	}

	rest := text[len("---\n"):]
	var yamlBlock, after string
	switch {
	case strings.Contains(rest, "\n---\n"):
		yamlBlock, after, _ = strings.Cut(rest, "\n---\n")
	case strings.HasSuffix(rest, "\n---"):
		yamlBlock, _ = strings.CutSuffix(rest, "\n---")
	default:
		return core.Note{}, errors.New("storage: unterminated YAML frontmatter")
	}

	body := strings.TrimSpace(after)

	var note core.Note
	if err := yaml.Unmarshal([]byte(yamlBlock), &note); err != nil {
		// Fallback for MondoWrite frontmatter lines that may contain unquoted inline JSON or colons.
		if parsed, fbErr := parseLooseFrontmatter(yamlBlock); fbErr == nil {
			note = parsed
		} else {
			return core.Note{}, fmt.Errorf("storage: parse note frontmatter: %w", err)
		}
	}

	if note.ID == "" {
		note.ID = idFallback
	}
	if note.Type == "" {
		note.Type = core.NoteTypeIdea
	}
	note.Body = body
	note.ContentHash = ContentHash(raw)
	return note, nil
}

// RenderNoteMarkdown serializes a Note into YAML frontmatter + Markdown body.
func RenderNoteMarkdown(note core.Note) ([]byte, error) {
	meta := struct {
		ID                string            `yaml:"id"`
		Type              core.NoteType     `yaml:"type"`
		Title             string            `yaml:"title"`
		Aliases           []string          `yaml:"aliases,omitempty"`
		ContextualAliases []string          `yaml:"contextualAliases,omitempty"`
		Fields            map[string]string `yaml:"fields,omitempty"`
		Assets            []string          `yaml:"assets,omitempty"`
		InjectInContext   bool              `yaml:"injectInContext,omitempty"`
	}{
		ID:                note.ID,
		Type:              note.Type,
		Title:             note.Title,
		Aliases:           note.Aliases,
		ContextualAliases: note.ContextualAliases,
		Fields:            note.Fields,
		Assets:            note.Assets,
		InjectInContext:   note.InjectInContext,
	}

	yamlBytes, err := yaml.Marshal(meta)
	if err != nil {
		return nil, fmt.Errorf("storage: marshal note frontmatter: %w", err)
	}

	var buf bytes.Buffer
	buf.WriteString("---\n")
	buf.Write(yamlBytes)
	buf.WriteString("---\n")
	if strings.TrimSpace(note.Body) != "" {
		buf.WriteString("\n")
		buf.WriteString(strings.TrimSpace(note.Body))
		buf.WriteString("\n")
	}
	return buf.Bytes(), nil
}

func parseLooseFrontmatter(yamlBlock string) (core.Note, error) {
	var note core.Note
	note.Fields = make(map[string]string)
	for line := range strings.SplitSeq(yamlBlock, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		switch key {
		case "id":
			note.ID = strings.Trim(val, `"`)
		case "type":
			note.Type = core.NoteType(strings.Trim(val, `"`))
		case "title":
			if strings.HasPrefix(val, `"`) {
				var unquoted string
				if err := json.Unmarshal([]byte(val), &unquoted); err == nil {
					note.Title = unquoted
					continue
				}
			}
			note.Title = val
		case "fiche":
			var fiche map[string]any
			if err := json.Unmarshal([]byte(val), &fiche); err == nil {
				for fk, fv := range fiche {
					note.Fields[fk] = fmt.Sprint(fv)
				}
			}
		case "image":
			if val != "" {
				note.Assets = append(note.Assets, strings.Trim(val, `"`))
			}
		}
	}
	if note.ID == "" && note.Title == "" {
		return core.Note{}, errors.New("empty loose frontmatter")
	}
	if len(note.Fields) == 0 {
		note.Fields = nil
	}
	return note, nil
}

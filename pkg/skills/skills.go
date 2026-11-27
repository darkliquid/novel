package skills

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	skillDirPerm  = 0o750
	skillFilePerm = 0o600
)

//go:embed assets/*/SKILL.md
var skillFS embed.FS

// Skill describes one embedded agent skill markdown document.
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

// List returns all embedded agent skills sorted alphabetically by name.
func List() ([]Skill, error) {
	entries, err := fs.ReadDir(skillFS, "assets")
	if err != nil {
		return nil, fmt.Errorf("skills: read embedded directory: %w", err)
	}
	var out []Skill
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		raw, rErr := fs.ReadFile(skillFS, filepath.ToSlash(filepath.Join("assets", ent.Name(), "SKILL.md")))
		if rErr != nil {
			continue
		}
		content := string(raw)
		name, desc := parseSkillFrontmatter(ent.Name(), content)
		out = append(out, Skill{
			Name:        name,
			Description: desc,
			Content:     content,
		})
	}
	slices.SortFunc(out, func(a, b Skill) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

// Get fetches a single embedded skill by full name (e.g. "novel-drafter") or
// short suffix (e.g. "drafter").
func Get(name string) (Skill, error) {
	want := strings.ToLower(strings.TrimSpace(name))
	if want == "" {
		return Skill{}, errors.New("skills: empty skill name")
	}
	all, err := List()
	if err != nil {
		return Skill{}, err
	}
	for _, sk := range all {
		lower := strings.ToLower(sk.Name)
		if lower == want || strings.TrimPrefix(lower, "novel-") == want {
			return sk, nil
		}
	}
	return Skill{}, fmt.Errorf("skills: unknown skill %q", name)
}

// Export writes the selected embedded skills (or all skills if names is empty)
// into destDir/<skill-name>/SKILL.md and returns the written file paths.
func Export(destDir string, names []string) ([]string, error) {
	if strings.TrimSpace(destDir) == "" {
		destDir = ".agents/skills"
	}
	selected, err := resolveSelectedSkills(names)
	if err != nil {
		return nil, err
	}
	written := make([]string, 0, len(selected))
	for _, sk := range selected {
		dir := filepath.Join(destDir, sk.Name)
		if err := os.MkdirAll(dir, skillDirPerm); err != nil {
			return nil, fmt.Errorf("skills: mkdir %q: %w", dir, err)
		}
		target := filepath.Join(dir, "SKILL.md")
		if err := storage.WriteFileAtomic(target, []byte(sk.Content), skillFilePerm); err != nil {
			return nil, err
		}
		written = append(written, target)
	}
	return written, nil
}

func resolveSelectedSkills(names []string) ([]Skill, error) {
	if len(names) == 0 {
		return List()
	}
	selected := make([]Skill, 0, len(names))
	for _, n := range names {
		sk, err := Get(n)
		if err != nil {
			return nil, err
		}
		selected = append(selected, sk)
	}
	return selected, nil
}

func parseSkillFrontmatter(fallbackName, content string) (string, string) {
	text := strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return fallbackName, ""
	}
	rest := text[len("---\n"):]
	fm, _, ok := strings.Cut(rest, "\n---")
	if !ok {
		return fallbackName, ""
	}
	name := fallbackName
	desc := ""
	for line := range strings.SplitSeq(fm, "\n") {
		k, v, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.Trim(strings.TrimSpace(v), `"'`)
		switch key {
		case "name":
			if val != "" {
				name = val
			}
		case "description":
			desc = val
		}
	}
	return name, desc
}

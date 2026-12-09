package skills

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/darkliquid/novel/pkg/storage"
)

const (
	skillDirPerm  = 0o750
	skillFilePerm = 0o600
	skillMainFile = "SKILL.md"
	assetsRoot    = "assets"
)

//go:embed assets
var skillFS embed.FS

// ReferenceFile describes an optional disclosed reference file bundled alongside SKILL.md.
type ReferenceFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Skill describes one embedded agent skill markdown document and any sibling references.
type Skill struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Content     string          `json:"content"`
	References  []ReferenceFile `json:"references,omitempty"`
}

// List returns all embedded agent skills sorted alphabetically by name.
func List() ([]Skill, error) {
	entries, err := fs.ReadDir(skillFS, assetsRoot)
	if err != nil {
		return nil, fmt.Errorf("skills: read embedded directory: %w", err)
	}
	var out []Skill
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		sk, ok, readErr := readEmbeddedSkill(ent.Name())
		if readErr != nil {
			return nil, readErr
		}
		if !ok {
			continue
		}
		out = append(out, sk)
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

// GetReference returns the content of a disclosed reference file belonging to sk.
func (s Skill) GetReference(relPath string) (ReferenceFile, error) {
	want := path.Clean(strings.TrimSpace(filepath.ToSlash(relPath)))
	for _, ref := range s.References {
		if ref.Path == want {
			return ref, nil
		}
	}
	return ReferenceFile{}, fmt.Errorf("skills: unknown reference %q for skill %q", relPath, s.Name)
}

// Export writes the selected embedded skills (or all skills if names is empty)
// into destDir/<skill-name>/SKILL.md along with any bundled sibling reference
// files, and returns the written file paths.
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
		paths, exportErr := exportSingleSkill(destDir, sk)
		if exportErr != nil {
			return nil, exportErr
		}
		written = append(written, paths...)
	}
	return written, nil
}

func readEmbeddedSkill(dirName string) (Skill, bool, error) {
	skillRoot := path.Join(assetsRoot, dirName)
	raw, err := fs.ReadFile(skillFS, path.Join(skillRoot, skillMainFile))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Skill{}, false, nil
		}
		return Skill{}, false, fmt.Errorf("skills: read %s: %w", dirName, err)
	}
	refs, err := readSkillReferences(skillRoot)
	if err != nil {
		return Skill{}, false, err
	}
	content := string(raw)
	name, desc := parseSkillFrontmatter(dirName, content)
	return Skill{
		Name:        name,
		Description: desc,
		Content:     content,
		References:  refs,
	}, true, nil
}

func readSkillReferences(skillRoot string) ([]ReferenceFile, error) {
	var refs []ReferenceFile
	err := fs.WalkDir(skillFS, skillRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(p, skillRoot+"/")
		if rel == skillMainFile || rel == p {
			return nil
		}
		data, rErr := fs.ReadFile(skillFS, p)
		if rErr != nil {
			return fmt.Errorf("skills: read reference %q: %w", p, rErr)
		}
		refs = append(refs, ReferenceFile{
			Path:    rel,
			Content: string(data),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("skills: walk references for %q: %w", skillRoot, err)
	}
	slices.SortFunc(refs, func(a, b ReferenceFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	return refs, nil
}

func exportSingleSkill(destDir string, sk Skill) ([]string, error) {
	dir := filepath.Join(destDir, sk.Name)
	if err := os.MkdirAll(dir, skillDirPerm); err != nil {
		return nil, fmt.Errorf("skills: mkdir %q: %w", dir, err)
	}
	written := make([]string, 0, 1+len(sk.References))
	mainTarget := filepath.Join(dir, skillMainFile)
	if err := storage.WriteFileAtomic(mainTarget, []byte(sk.Content), skillFilePerm); err != nil {
		return nil, err
	}
	written = append(written, mainTarget)
	for _, ref := range sk.References {
		refTarget := filepath.Join(dir, filepath.FromSlash(ref.Path))
		if err := os.MkdirAll(filepath.Dir(refTarget), skillDirPerm); err != nil {
			return nil, fmt.Errorf("skills: mkdir %q: %w", filepath.Dir(refTarget), err)
		}
		if err := storage.WriteFileAtomic(refTarget, []byte(ref.Content), skillFilePerm); err != nil {
			return nil, err
		}
		written = append(written, refTarget)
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

type skillFrontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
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
	var parsed skillFrontmatter
	if err := yaml.Unmarshal([]byte(fm), &parsed); err != nil {
		return fallbackName, ""
	}
	name := strings.TrimSpace(parsed.Name)
	if name == "" {
		name = fallbackName
	}
	desc := strings.Join(strings.Fields(parsed.Description), " ")
	return name, desc
}

package bible

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	dgraph "github.com/dominikbraun/graph"
	"github.com/google/uuid"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const filePerm = 0o640

// Graph holds all loaded Story Bible notes and edges for a project.
type Graph struct {
	Notes map[string]core.Note `json:"notes"`
	Edges []core.Edge          `json:"edges"`
}

// GraphLayer holds the Story Bible notes and edges loaded from a single root
// (a shared setting, a shared series World Bible, or the book-local overlay).
type GraphLayer struct {
	Root  string               `json:"root"`
	Scope string               `json:"scope"` // "setting:<id>" | "series" | "book"
	Notes map[string]core.Note `json:"notes"`
	Edges []core.Edge          `json:"edges"`
}

// SubgraphFilter constrains neighborhood traversal or visualization.
type SubgraphFilter struct {
	NodeTypes      []core.NoteType
	EdgeCategories []core.EdgeCategory
	CenterID       string
	Depth          int
	ChapterFilter  int // if > 0, keep edges valid at this scene/chapter index when set
}

// LoadGraphLayers loads notes and edges from each root in proj.BibleRoots() in
// precedence order without collapsing overrides across layers.
func LoadGraphLayers(proj *storage.Project) ([]GraphLayer, error) {
	roots := proj.BibleRoots()
	layers := make([]GraphLayer, 0, len(roots))
	for _, root := range roots {
		scope := classifyBibleRoot(proj, root)
		loadedNotes, err := loadNotesDir(filepath.Join(root, "notes"))
		if err != nil {
			return nil, err
		}
		for id, note := range loadedNotes {
			note.SourceRoot = root
			note.SourceScope = scope
			loadedNotes[id] = note
		}
		loadedEdges, err := loadEdgesFile(filepath.Join(root, "links", "edges.jsonl"))
		if err != nil {
			return nil, err
		}
		layers = append(layers, GraphLayer{
			Root:  root,
			Scope: scope,
			Notes: loadedNotes,
			Edges: loadedEdges,
		})
	}
	return layers, nil
}

func classifyBibleRoot(proj *storage.Project, root string) string {
	cleanRoot := filepath.Clean(root)
	if proj != nil {
		if cleanRoot == filepath.Clean(proj.Root) {
			return "book"
		}
		if proj.HasSharedBible() && cleanRoot == filepath.Clean(proj.SeriesRoot()) {
			return "series"
		}
	}
	raw, err := os.ReadFile(filepath.Join(cleanRoot, "setting.json"))
	if err == nil {
		var manifest core.SettingManifest
		if uErr := json.Unmarshal(raw, &manifest); uErr == nil && strings.TrimSpace(manifest.ID) != "" {
			return "setting:" + strings.TrimSpace(manifest.ID)
		}
	}
	return "setting:" + filepath.Base(cleanRoot)
}

// LoadGraph loads all notes from notes/<type>/<id>.md and edges from links/edges.jsonl
// across linked shared settings, the shared series World Bible (if linked), and book-local overlay.
func LoadGraph(proj *storage.Project) (*Graph, error) {
	layers, err := LoadGraphLayers(proj)
	if err != nil {
		return nil, err
	}
	notes := make(map[string]core.Note)
	var edges []core.Edge
	edgeIdxByID := make(map[string]int)

	for _, layer := range layers {
		maps.Copy(notes, layer.Notes)
		for _, e := range layer.Edges {
			if idx, exists := edgeIdxByID[e.ID]; exists && e.ID != "" {
				edges[idx] = e
				continue
			}
			if e.ID != "" {
				edgeIdxByID[e.ID] = len(edges)
			}
			edges = append(edges, e)
		}
	}
	return &Graph{Notes: notes, Edges: edges}, nil
}

func loadNotesDir(notesRoot string) (map[string]core.Note, error) {
	notes := make(map[string]core.Note)
	root, err := os.OpenRoot(notesRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return notes, nil
		}
		return nil, fmt.Errorf("bible: open notes root: %w", err)
	}
	defer func() { _ = root.Close() }()

	walkErr := fs.WalkDir(root.FS(), ".", func(relPath string, d fs.DirEntry, wErr error) error {
		if wErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return wErr
		}
		raw, readErr := root.ReadFile(relPath)
		if readErr != nil {
			return fmt.Errorf("bible: read note %q: %w", relPath, readErr)
		}
		idFallback := strings.TrimSuffix(d.Name(), ".md")
		note, parseErr := storage.ParseNoteMarkdown(idFallback, raw)
		if parseErr != nil {
			return fmt.Errorf("bible: parse note %q: %w", relPath, parseErr)
		}
		parent := filepath.Base(filepath.Dir(relPath))
		if note.Type == "" && core.ValidNoteType(core.NoteType(parent)) {
			note.Type = core.NoteType(parent)
		}
		note.FilePath = filepath.Join(notesRoot, relPath)
		notes[note.ID] = note
		return nil
	})
	return notes, walkErr
}

func loadEdgesFile(edgesPath string) ([]core.Edge, error) {
	rawEdges, err := os.ReadFile(edgesPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("bible: read edges: %w", err)
	}
	var edges []core.Edge
	sc := bufio.NewScanner(bytes.NewReader(rawEdges))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var edge core.Edge
		if uErr := json.Unmarshal([]byte(line), &edge); uErr != nil {
			return nil, fmt.Errorf("bible: parse edge line: %w", uErr)
		}
		edges = append(edges, edge)
	}
	if sErr := sc.Err(); sErr != nil {
		return nil, fmt.Errorf("bible: scan edges: %w", sErr)
	}
	return edges, nil
}

// UpsertNote validates, sanitizes, persists, and indexes a Story Bible note.
func UpsertNote(proj *storage.Project, g *Graph, note core.Note) (core.Note, error) {
	note.Title, _ = storage.SanitizeText(note.Title)
	note.Body, _ = storage.SanitizeText(note.Body)
	for i := range note.Aliases {
		note.Aliases[i], _ = storage.SanitizeText(note.Aliases[i])
	}
	for i := range note.ContextualAliases {
		note.ContextualAliases[i], _ = storage.SanitizeText(note.ContextualAliases[i])
	}
	if len(note.Fields) > 0 {
		cleanFields := make(map[string]string, len(note.Fields))
		for k, v := range note.Fields {
			ck, _ := storage.SanitizeText(k)
			cv, _ := storage.SanitizeText(v)
			cleanFields[ck] = cv
		}
		note.Fields = cleanFields
	}
	if note.Type == "" {
		note.Type = core.NoteTypeIdea
	}
	if !core.ValidNoteType(note.Type) {
		return core.Note{}, fmt.Errorf("bible: invalid note type %q", note.Type)
	}
	if strings.TrimSpace(note.Title) == "" {
		return core.Note{}, errors.New("bible: note title is required")
	}
	if note.ID == "" {
		slug := storage.Slugify(note.Title)
		if slug == "" {
			slug = strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
		}
		note.ID = slug
	}

	raw, err := storage.RenderNoteMarkdown(note)
	if err != nil {
		return core.Note{}, err
	}
	baseRoot := proj.BibleRoot()
	if strings.EqualFold(note.Fields["scope"], "book") {
		baseRoot = proj.Root
	}
	target := filepath.Join(baseRoot, "notes", string(note.Type), note.ID+".md")
	basePrefix := filepath.Clean(baseRoot) + string(filepath.Separator)
	if prev, ok := g.Notes[note.ID]; ok && prev.FilePath != "" && prev.FilePath != target &&
		strings.HasPrefix(filepath.Clean(prev.FilePath), basePrefix) {
		_ = os.Remove(prev.FilePath)
	}
	if err := storage.WriteFileAtomic(target, raw, filePerm); err != nil {
		return core.Note{}, err
	}
	note.FilePath = target
	note.ContentHash = storage.ContentHash(raw)
	g.Notes[note.ID] = note
	return note, nil
}

// DeleteNote removes a note and optionally cleans dangling edges pointing to it.
func DeleteNote(proj *storage.Project, g *Graph, idOrTitle string, pruneEdges bool) error {
	note, ok := ResolveNote(g, idOrTitle)
	if !ok {
		return fmt.Errorf("bible: note %q not found", idOrTitle)
	}
	if note.FilePath != "" {
		if err := os.Remove(note.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("bible: remove note file: %w", err)
		}
	}
	delete(g.Notes, note.ID)
	if pruneEdges {
		kept := g.Edges[:0]
		for _, e := range g.Edges {
			if e.From != note.ID && e.To != note.ID {
				kept = append(kept, e)
			}
		}
		g.Edges = kept
		return SaveEdges(proj, g.Edges)
	}
	return nil
}

// ResolveNote resolves a note by exact ID, case-insensitive title, or alias.
func ResolveNote(g *Graph, ref string) (core.Note, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return core.Note{}, false
	}
	if n, ok := g.Notes[ref]; ok {
		return n, true
	}
	if _, tail, ok := strings.Cut(ref, ":"); ok {
		if n, ok := g.Notes[tail]; ok {
			return n, true
		}
	}
	for _, n := range g.Notes {
		if strings.EqualFold(n.Title, ref) {
			return n, true
		}
	}
	for _, n := range g.Notes {
		for _, al := range n.Aliases {
			if strings.EqualFold(al, ref) {
				return n, true
			}
		}
	}
	return core.Note{}, false
}

// ListNotes returns sorted notes optionally filtered by type.
func ListNotes(g *Graph, filterType core.NoteType) []core.Note {
	out := make([]core.Note, 0, len(g.Notes))
	for _, n := range g.Notes {
		if filterType != "" && n.Type != filterType {
			continue
		}
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b core.Note) int {
		if a.Type != b.Type {
			return strings.Compare(string(a.Type), string(b.Type))
		}
		return strings.Compare(a.Title, b.Title)
	})
	return out
}

// AddOrUpdateEdge creates or updates an edge between two entity/scene IDs.
func AddOrUpdateEdge(proj *storage.Project, g *Graph, edge core.Edge) (core.Edge, error) {
	if edge.From == "" || edge.To == "" {
		return core.Edge{}, errors.New("bible: edge requires from and to")
	}
	if edge.Category == "" {
		edge.Category = core.EdgeRelationship
	}
	if edge.ID == "" {
		for _, existing := range g.Edges {
			if existing.From == edge.From && existing.To == edge.To && existing.Category == edge.Category &&
				(edge.Label == "" || existing.Label == edge.Label) {
				edge.ID = existing.ID
				break
			}
		}
		if edge.ID == "" {
			edge.ID = "edge-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
		}
	}

	replaced := false
	for i := range g.Edges {
		if g.Edges[i].ID == edge.ID {
			g.Edges[i] = edge
			replaced = true
			break
		}
	}
	if !replaced {
		g.Edges = append(g.Edges, edge)
	}
	if err := SaveEdges(proj, g.Edges); err != nil {
		return core.Edge{}, err
	}
	return edge, nil
}

// RemoveEdge removes edges matching id or (from, to).
func RemoveEdge(proj *storage.Project, g *Graph, id, from, to string) (int, error) {
	kept := make([]core.Edge, 0, len(g.Edges))
	removed := 0
	for _, e := range g.Edges {
		match := (id != "" && e.ID == id) || (id == "" && e.From == from && e.To == to)
		if match {
			removed++
			continue
		}
		kept = append(kept, e)
	}
	if removed > 0 {
		g.Edges = kept
		if err := SaveEdges(proj, g.Edges); err != nil {
			return 0, err
		}
	}
	return removed, nil
}

// SaveEdges atomically persists links/edges.jsonl.
func SaveEdges(proj *storage.Project, edges []core.Edge) error {
	var buf bytes.Buffer
	for _, e := range edges {
		b, err := json.Marshal(e)
		if err != nil {
			return fmt.Errorf("bible: marshal edge: %w", err)
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return storage.WriteFileAtomic(filepath.Join(proj.BibleRoot(), "links", "edges.jsonl"), buf.Bytes(), filePerm)
}

// Subgraph extracts a filtered neighborhood subgraph using dominikbraun/graph.
func Subgraph(g *Graph, filter SubgraphFilter) (*Graph, error) {
	includedNodes, filteredEdges := filterNodesAndEdges(g, filter)
	if filter.CenterID == "" {
		return &Graph{Notes: includedNodes, Edges: filteredEdges}, nil
	}

	centerID := filter.CenterID
	if centerNote, ok := ResolveNote(g, centerID); ok {
		centerID = centerNote.ID
	}
	if _, exists := includedNodes[centerID]; !exists {
		return &Graph{Notes: map[string]core.Note{}, Edges: nil}, nil
	}

	depth := filter.Depth
	if depth <= 0 {
		depth = 2
	}
	visited := bfsNeighborhood(centerID, depth, filteredEdges)

	subNodes := make(map[string]core.Note, len(visited))
	for id := range visited {
		if n, exists := includedNodes[id]; exists {
			subNodes[id] = n
		}
	}
	var subEdges []core.Edge
	for _, e := range filteredEdges {
		if _, ok1 := subNodes[e.From]; ok1 {
			if _, ok2 := subNodes[e.To]; ok2 {
				subEdges = append(subEdges, e)
			}
		}
	}
	return &Graph{Notes: subNodes, Edges: subEdges}, nil
}

func filterNodesAndEdges(g *Graph, filter SubgraphFilter) (map[string]core.Note, []core.Edge) {
	dg := dgraph.New(dgraph.StringHash)
	allowedTypes := make(map[core.NoteType]bool, len(filter.NodeTypes))
	for _, t := range filter.NodeTypes {
		allowedTypes[t] = true
	}
	allowedCats := make(map[core.EdgeCategory]bool, len(filter.EdgeCategories))
	for _, c := range filter.EdgeCategories {
		allowedCats[c] = true
	}

	includedNodes := make(map[string]core.Note)
	for id, n := range g.Notes {
		if len(allowedTypes) > 0 && !allowedTypes[n.Type] {
			continue
		}
		includedNodes[id] = n
		_ = dg.AddVertex(id)
	}

	var filteredEdges []core.Edge
	for _, e := range g.Edges {
		if len(allowedCats) > 0 && !allowedCats[e.Category] {
			continue
		}
		if filter.ChapterFilter > 0 && !edgeValidAtScene(e, filter.ChapterFilter) {
			continue
		}
		if _, ok := includedNodes[e.From]; !ok {
			continue
		}
		if _, ok := includedNodes[e.To]; !ok {
			continue
		}
		filteredEdges = append(filteredEdges, e)
		_ = dg.AddEdge(e.From, e.To)
	}
	return includedNodes, filteredEdges
}

func edgeValidAtScene(e core.Edge, scene int) bool {
	if e.ValidFromScene > 0 && scene < e.ValidFromScene {
		return false
	}
	if e.ValidUntilScene > 0 && scene > e.ValidUntilScene {
		return false
	}
	return true
}

func bfsNeighborhood(centerID string, depth int, edges []core.Edge) map[string]int {
	adj := make(map[string][]string)
	for _, e := range edges {
		adj[e.From] = append(adj[e.From], e.To)
		adj[e.To] = append(adj[e.To], e.From)
	}
	visited := map[string]int{centerID: 0}
	queue := []string{centerID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		d := visited[cur]
		if d >= depth {
			continue
		}
		for _, nxt := range adj[cur] {
			if _, seen := visited[nxt]; !seen {
				visited[nxt] = d + 1
				queue = append(queue, nxt)
			}
		}
	}
	return visited
}

// OrphanNotes returns notes that have zero incoming or outgoing edges.
func OrphanNotes(g *Graph) []core.Note {
	connected := make(map[string]bool, len(g.Notes))
	for _, e := range g.Edges {
		connected[e.From] = true
		connected[e.To] = true
	}
	var orphans []core.Note
	for _, n := range ListNotes(g, "") {
		if !connected[n.ID] {
			orphans = append(orphans, n)
		}
	}
	return orphans
}

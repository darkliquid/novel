package interop

import (
	"encoding/json"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/attribution"
	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const importFilePerm = 0o600

var (
	cosmosLinkRe   = regexp.MustCompile(`\[@([^\]\n]+)\]\(cosmos:([^)\n]+)\)`)
	iaTaggedSpanRe = regexp.MustCompile(`(?s)<span\s+data-ia="([^"]*)">(.+?)</span>`)
	iaSpanRe       = regexp.MustCompile(`</?span(?:\s+data-ia="[^"]*")?\s*>`)
)

type cosmosManifest struct {
	Title string `json:"title"`
	Plan  struct {
		Template string `json:"template"`
		Chapters []struct {
			ID     string   `json:"id"`
			Title  string   `json:"title"`
			Scenes []string `json:"scenes"`
		} `json:"chapters"`
	} `json:"plan"`
	Goals struct {
		Total   int `json:"total"`
		Scene   int `json:"scene"`
		Chapter int `json:"chapter"`
	} `json:"goals"`
	Pitch struct {
		Tagline   string `json:"tagline"`
		Logline   string `json:"logline"`
		Resume    string `json:"resume"`
		Comps     string `json:"comps"`
		Intention string `json:"intention"`
		Genre     string `json:"genre"`
		Cible     string `json:"cible"`
		POV       string `json:"pov"`
		Temps     string `json:"temps"`
		Ton       string `json:"ton"`
	} `json:"pitch"`
	Links []struct {
		ID     string `json:"id"`
		Source string `json:"source"`
		Target string `json:"target"`
		Label  string `json:"label"`
	} `json:"links"`
	Wires map[string]struct {
		Histoire  string `json:"histoire"`
		Enjeu     string `json:"enjeu"`
		Evolution string `json:"evolution"`
	} `json:"wires"`
	Setups map[string]string `json:"setups"`
}

// ImportResult summarizes imported entities and chapters from MondoWrite.
type ImportResult struct {
	Chapters int `json:"chapters"`
	Scenes   int `json:"scenes"`
	Notes    int `json:"notes"`
	Edges    int `json:"edges"`
}

// ImportMondoWrite converts a MondoWrite directory (cosmos.json, cartes/,
// manuscrit/, medias/) into a NEO-compatible novel project at dstDir.
func ImportMondoWrite(srcDir, dstDir string) (*storage.Project, ImportResult, error) {
	cosmosBytes, err := os.ReadFile(filepath.Join(srcDir, "cosmos.json"))
	if err != nil {
		return nil, ImportResult{}, fmt.Errorf("interop: read cosmos.json: %w", err)
	}
	var cm cosmosManifest
	if err := json.Unmarshal(cosmosBytes, &cm); err != nil {
		return nil, ImportResult{}, fmt.Errorf("interop: parse cosmos.json: %w", err)
	}

	proj, err := storage.InitProject(dstDir, cm.Title, "", core.ProseFormatNEOHTML)
	if err != nil {
		return nil, ImportResult{}, err
	}
	applyCosmosMetadata(proj, cm)
	clearDefaultChapter(proj)

	g, err := bible.LoadGraph(proj)
	if err != nil {
		return nil, ImportResult{}, err
	}
	sceneCards, notesCount := importMondoCards(srcDir, proj, g)
	sceneIDMap, totalScenes, err := importMondoChapters(srcDir, proj, cm, g, sceneCards)
	if err != nil {
		return nil, ImportResult{}, err
	}
	edgesCount := importMondoEdges(proj, g, cm, sceneIDMap)
	copyMondoMedias(srcDir, proj.Root)

	if _, err := proj.RecalcWordCount(); err != nil {
		return nil, ImportResult{}, err
	}

	return proj, ImportResult{
		Chapters: len(cm.Plan.Chapters),
		Scenes:   totalScenes,
		Notes:    notesCount,
		Edges:    edgesCount,
	}, nil
}

func applyCosmosMetadata(proj *storage.Project, cm cosmosManifest) {
	if cm.Goals.Total > 0 {
		proj.Manifest.WordGoal = cm.Goals.Total
	}
	if proj.Manifest.Novel == nil {
		return
	}
	proj.Manifest.Novel.Pitch = core.PitchInfo{
		Tagline:   cm.Pitch.Tagline,
		Logline:   cm.Pitch.Logline,
		Summary:   cm.Pitch.Resume,
		Comps:     cm.Pitch.Comps,
		Intention: cm.Pitch.Intention,
		Genre:     cm.Pitch.Genre,
		Audience:  cm.Pitch.Cible,
		POV:       cm.Pitch.POV,
		Tense:     cm.Pitch.Temps,
		Tone:      cm.Pitch.Ton,
	}
	proj.Manifest.Novel.Goals = core.GoalsConfig{
		Total:   cm.Goals.Total,
		Chapter: cm.Goals.Chapter,
		Scene:   cm.Goals.Scene,
	}
}

func clearDefaultChapter(proj *storage.Project) {
	if len(proj.Manifest.ChapterOrder) != 1 {
		return
	}
	defID := proj.Manifest.ChapterOrder[0]
	if root, err := os.OpenRoot(filepath.Join(proj.Root, "chapters")); err == nil {
		_ = root.Remove(filepath.Base(proj.ChapterPath(defID)))
		_ = root.Close()
	}
	delete(proj.Manifest.ChapterTitles, defID)
	delete(proj.Manifest.ChapterNotes, defID)
	proj.Manifest.ChapterOrder = nil
}

func importMondoCards(srcDir string, proj *storage.Project, g *bible.Graph) (map[string]core.Note, int) {
	cartesDir := filepath.Join(srcDir, "cartes")
	sceneCards := make(map[string]core.Note)
	entries, err := os.ReadDir(cartesDir)
	if err != nil {
		return sceneCards, 0
	}
	notesCount := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || strings.Contains(e.Name(), "(MondoWrite)") {
			continue
		}
		raw, readErr := os.ReadFile(filepath.Join(cartesDir, e.Name()))
		if readErr != nil {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".md")
		card, pErr := storage.ParseNoteMarkdown(id, raw)
		if pErr != nil {
			continue
		}
		if string(card.Type) == "scene" {
			sceneCards[card.ID] = card
			continue
		}
		card.Type = mapMondoType(string(card.Type))
		recordMondoIA(proj, attribution.NoteTargetID(card.ID), card.Body)
		card.Body = cleanMondoLinks(card.Body)
		if card.Type == core.NoteTypeRule && strings.EqualFold(card.Title, "Voice Profile") {
			card.InjectInContext = true
		}
		if _, uErr := bible.UpsertNote(proj, g, card); uErr == nil {
			notesCount++
		}
	}
	return sceneCards, notesCount
}

func importMondoChapters(
	srcDir string,
	proj *storage.Project,
	cm cosmosManifest,
	g *bible.Graph,
	sceneCards map[string]core.Note,
) (map[string]string, int, error) {
	manuscritDir := filepath.Join(srcDir, "manuscrit")
	sceneIDMap := make(map[string]string)
	totalScenes := 0

	for chIdx, mCh := range cm.Plan.Chapters {
		chID := mCh.ID
		if chID == "" {
			chID = fmt.Sprintf("ch-%02d", chIdx+1)
		}
		proj.Manifest.ChapterOrder = append(proj.Manifest.ChapterOrder, chID)
		proj.Manifest.ChapterTitles[chID] = mCh.Title
		proj.Manifest.ChapterNotes[chID] = ""

		var chScenes []core.Scene
		var chSheets []core.SceneSheet

		for sIdx, sid := range mCh.Scenes {
			totalScenes++
			sceneInChap := sIdx + 1
			newSID := fmt.Sprintf("%s#s%d", chID, sceneInChap)
			sceneIDMap[sid] = newSID

			rawMD, _ := os.ReadFile(filepath.Join(manuscritDir, sid+".md"))
			recordMondoIA(proj, newSID, string(rawMD))
			cleanMD := convertMondoProseToMarkdown(string(rawMD), g)
			htmlStr, _ := storage.MarkdownToNEOHTML(cleanMD)
			parsed, _ := storage.ParseNEOHTML(chID, chIdx+1, htmlStr)
			var sc core.Scene
			if len(parsed) > 0 {
				sc = parsed[0]
			}
			sc.ID = newSID
			sc.ChapterID = chID
			sc.ChapterNum = chIdx + 1
			sc.SceneInChap = sceneInChap
			sc.GlobalNum = totalScenes

			if card, ok := sceneCards[sid]; ok {
				sc.Title = card.Title
				chSheets = append(chSheets, core.SceneSheet{
					ID:          newSID,
					ChapterID:   chID,
					SceneInChap: sceneInChap,
					Title:       card.Title,
					Synopsis:    card.Fields["synopsis"],
					Status:      mapMondoStatus(card.Fields["statut"]),
					POV:         card.Fields["pov"],
					LocationID:  card.Fields["decor"],
					Goal:        card.Fields["but"],
					Conflict:    card.Fields["obstacle"],
					Turn:        card.Fields["tournant"],
					Change:      card.Fields["changement"],
					Polarity:    mapMondoPolarity(card.Fields["issue"]),
				})
			}
			chScenes = append(chScenes, sc)
		}
		if _, err := proj.SaveChapter(chID, chScenes); err != nil {
			return nil, 0, err
		}
		if len(chSheets) > 0 {
			if err := proj.SaveSceneSheets(chID, chSheets); err != nil {
				return nil, 0, err
			}
		}
	}
	return sceneIDMap, totalScenes, nil
}

func importMondoEdges(proj *storage.Project, g *bible.Graph, cm cosmosManifest, sceneIDMap map[string]string) int {
	edgesCount := 0
	for _, lnk := range cm.Links {
		from := remapSceneID(lnk.Source, sceneIDMap)
		to := remapSceneID(lnk.Target, sceneIDMap)
		cat := core.EdgeRelationship
		setupSID := ""
		if sID, ok := cm.Setups[lnk.ID]; ok {
			cat = core.EdgeSetupPayoff
			setupSID = remapSceneID(sID, sceneIDMap)
		}
		w := cm.Wires[lnk.ID]
		if _, eErr := bible.AddOrUpdateEdge(proj, g, core.Edge{
			ID:           lnk.ID,
			From:         from,
			To:           to,
			Category:     cat,
			Label:        lnk.Label,
			History:      w.Histoire,
			Stakes:       w.Enjeu,
			Evolution:    w.Evolution,
			SetupSceneID: setupSID,
		}); eErr == nil {
			edgesCount++
		}
	}
	return edgesCount
}

func remapSceneID(id string, sceneIDMap map[string]string) string {
	if mapped, ok := sceneIDMap[id]; ok {
		return mapped
	}
	return id
}

func copyMondoMedias(srcDir, dstRoot string) {
	mediasDir := filepath.Join(srcDir, "medias")
	entries, err := os.ReadDir(mediasDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			_ = copyFile(filepath.Join(mediasDir, e.Name()), filepath.Join(dstRoot, "assets", e.Name()))
		}
	}
}

func mapMondoType(t string) core.NoteType {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "personnage":
		return core.NoteTypeCharacter
	case "lieu":
		return core.NoteTypeLocation
	case "groupe":
		return core.NoteTypeFaction
	case "objet":
		return core.NoteTypeObject
	case "evenement":
		return core.NoteTypeEvent
	case "regle":
		return core.NoteTypeRule
	case "secret":
		return core.NoteTypeSecret
	case "intrigue":
		return core.NoteTypePlot
	case "theme":
		return core.NoteTypeTheme
	case "question":
		return core.NoteTypeQuestion
	default:
		return core.NoteTypeIdea
	}
}

func mapMondoStatus(s string) core.SceneStatus {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "aecrire":
		return core.StatusToWrite
	case "brouillon":
		return core.StatusDraft
	case "arevoir":
		return core.StatusToRevise
	case "revise":
		return core.StatusRevised
	case "fait":
		return core.StatusDone
	default:
		return core.StatusDraft
	}
}

func mapMondoPolarity(s string) core.Polarity {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "mieux":
		return core.PolarityPositive
	case "pire":
		return core.PolarityNegative
	case "pareil":
		return core.PolarityFlat
	default:
		return ""
	}
}

func recordMondoIA(proj *storage.Project, targetID, raw string) {
	matches := iaTaggedSpanRe.FindAllStringSubmatch(raw, -1)
	if len(matches) == 0 {
		return
	}
	var aiParts []string
	for _, m := range matches {
		cleaned := cleanMondoLinks(m[2])
		if strings.TrimSpace(cleaned) != "" {
			aiParts = append(aiParts, cleaned)
		}
	}
	if len(aiParts) > 0 {
		_, _ = attribution.RecordDiff(
			proj, targetID, "", strings.Join(aiParts, "\n"),
			proj.Manifest.Author, "mondowrite-import", attribution.ModeAI,
		)
	}
}

func cleanMondoLinks(text string) string {
	out := iaSpanRe.ReplaceAllString(text, "")
	out = cosmosLinkRe.ReplaceAllString(out, "[[$2|$1]]")
	return out
}

func convertMondoProseToMarkdown(text string, g *bible.Graph) string {
	out := iaSpanRe.ReplaceAllString(text, "")
	out = cosmosLinkRe.ReplaceAllStringFunc(out, func(m string) string {
		parts := cosmosLinkRe.FindStringSubmatch(m)
		label := parts[1]
		id := parts[2]
		if n, ok := g.Notes[id]; ok {
			return fmt.Sprintf(`<span data-entity="%s:%s">%s</span>`,
				stdhtml.EscapeString(string(n.Type)), stdhtml.EscapeString(n.ID), stdhtml.EscapeString(label))
		}
		return label
	})
	return out
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, importFilePerm)
	if err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	defer func() { _ = out.Close() }()
	_, err = io.Copy(out, in)
	return err
}

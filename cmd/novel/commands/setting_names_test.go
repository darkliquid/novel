package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/names"
	"github.com/darkliquid/novel/pkg/setting"
	"github.com/darkliquid/novel/pkg/storage"
)

func resetSettingAndNamesFlags() {
	flagProject = "."
	flagJSON = false

	settingInitTitle = ""
	settingInitDescription = ""
	settingInitTags = nil
	settingInitAlias = ""

	settingBuildFrom = nil
	settingBuildTitle = ""
	settingBuildDescription = ""
	settingBuildOutPlan = ""

	settingRemoveCopyReferenced = false

	settingPromotePlan = ""
	settingPromoteNotes = nil
	settingPromoteSharedOnly = false
	settingPromoteKeepOverlays = false
	settingPromoteDryRun = false

	settingCheckScanProse = false
	settingCheckFormat = formatText

	settingDossierSetting = ""
	settingDossierMaxExcerpts = defaultDossierLimit
	settingDossierFormat = formatMarkdown

	settingFixDryRun = false
	settingFixUseSuggestions = false
	settingFixOutPlan = ""
	settingFixSuggestComments = false
	settingFixApply = false
	settingFixPlan = ""
	settingFixAuthor = ""

	namesListType = ""
	namesListScanProse = false
	namesListFormat = formatText

	namesLookupScanProse = false
	namesCollisionsScanProse = false

	namesDenylistListScope = ""

	namesDenylistAddPattern = ""
	namesDenylistAddScope = ""
	namesDenylistAddTarget = ""
	namesDenylistAddMatch = string(names.MatchToken)
	namesDenylistAddCaseSensitive = false
	namesDenylistAddTypes = nil
	namesDenylistAddBooks = nil
	namesDenylistAddSeries = nil
	namesDenylistAddSettings = nil
	namesDenylistAddReason = ""
	namesDenylistAddSuggest = nil

	namesDenylistRemoveScope = ""
	namesDenylistRemoveTarget = ""

	namesDenylistCheckScanProse = false

	namesExceptionsAddScope = ""
	namesExceptionsAddTarget = ""
	namesExceptionsAddToken = ""
	namesExceptionsAddName = ""
	namesExceptionsAddEntities = nil
	namesExceptionsAddReason = ""

	namesExceptionsRemoveScope = ""
	namesExceptionsRemoveTarget = ""
}

func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	resetSettingAndNamesFlags()
	var outBuf, errBuf bytes.Buffer
	rootCmd.SetOut(&outBuf)
	rootCmd.SetErr(&errBuf)
	rootCmd.SetArgs(args)
	t.Cleanup(func() {
		resetSettingAndNamesFlags()
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
	})
	err := rootCmd.Execute()
	return outBuf.String(), err
}

func createTestBookWithNotes(t *testing.T, dir, title string, notes []core.Note) *storage.Project {
	t.Helper()
	proj, err := storage.InitProject(dir, title, "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject(%q): %v", dir, err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatalf("LoadGraph(%q): %v", dir, err)
	}
	for _, n := range notes {
		if _, err := bible.UpsertNote(proj, g, n); err != nil {
			t.Fatalf("UpsertNote(%q): %v", n.ID, err)
		}
	}
	return proj
}

func TestSettingCLIEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("NOVEL_USER_CONFIG", filepath.Join(tmp, "user-config", "config.json"))

	// 1. setting init with --alias
	initDir := filepath.Join(tmp, "init-world")
	out, err := runCLI(
		t,
		"--json",
		"setting", "init", initDir,
		"--title", "Glass Sea",
		"--description", "Archipelago setting",
		"--tag", "fantasy",
		"--alias", "glass",
	)
	if err != nil {
		t.Fatalf("setting init failed: %v\n%s", err, out)
	}
	var initResp struct {
		Root     string               `json:"root"`
		Alias    string               `json:"alias"`
		Manifest core.SettingManifest `json:"manifest"`
	}
	if err := json.Unmarshal([]byte(out), &initResp); err != nil {
		t.Fatalf("unmarshal setting init JSON: %v\n%s", err, out)
	}
	if initResp.Alias != "glass" || initResp.Manifest.Title != "Glass Sea" {
		t.Fatalf("unexpected setting init response: %+v", initResp)
	}

	// Verify setting list and info via @alias.
	listOut, err := runCLI(t, "--json", "setting", "list")
	if err != nil {
		t.Fatalf("setting list failed: %v\n%s", err, listOut)
	}
	if !strings.Contains(listOut, "glass") {
		t.Fatalf("expected alias glass in setting list:\n%s", listOut)
	}

	infoOut, err := runCLI(t, "setting", "info", "@glass")
	if err != nil {
		t.Fatalf("setting info @glass failed: %v\n%s", err, infoOut)
	}
	if !strings.Contains(infoOut, "Glass Sea") {
		t.Fatalf("expected Glass Sea in setting info:\n%s", infoOut)
	}

	// 2. Create two books with a shared location and an exact name collision.
	book1 := createTestBookWithNotes(t, filepath.Join(tmp, "book1"), "Tide of Ash", []core.Note{
		{ID: "loc-harbor", Type: core.NoteTypeLocation, Title: "Cinder Harbor"},
		{ID: "char-kael-1", Type: core.NoteTypeCharacter, Title: "Kael Voss"},
	})
	book2 := createTestBookWithNotes(t, filepath.Join(tmp, "book2"), "Salt & Iron", []core.Note{
		{ID: "loc-harbor-b2", Type: core.NoteTypeLocation, Title: "Cinder Harbor"},
		{ID: "char-kael-2", Type: core.NoteTypeCharacter, Title: "Kael Voss"},
	})

	// 3. setting build with --from and --out-plan.
	builtDir := filepath.Join(tmp, "built-setting")
	planPath := filepath.Join(tmp, "promote-plan.yaml")
	buildOut, err := runCLI(
		t,
		"--json",
		"setting", "build", builtDir,
		"--from", book1.Root,
		"--from", book2.Root,
		"--title", "Ash Archipelago",
		"--out-plan", planPath,
	)
	if err != nil {
		t.Fatalf("setting build failed: %v\n%s", err, buildOut)
	}
	var buildRep setting.BuildReport
	if err := json.Unmarshal([]byte(buildOut), &buildRep); err != nil {
		t.Fatalf("unmarshal build report: %v\n%s", err, buildOut)
	}
	if len(buildRep.MemberBooks) != 2 {
		t.Fatalf("expected 2 member books, got %d", len(buildRep.MemberBooks))
	}
	if len(buildRep.SharedCandidates) == 0 {
		t.Fatalf("expected shared candidates in build report: %+v", buildRep)
	}
	if _, err := os.Stat(planPath); err != nil {
		t.Fatalf("expected promote plan file at %s: %v", planPath, err)
	}

	// 4. setting check should report exact collision error and return non-nil error.
	checkOut, checkErr := runCLI(t, "setting", "check", builtDir, "--format", "json")
	if checkErr == nil {
		t.Fatalf("expected setting check to return error when exact collision exists\n%s", checkOut)
	}
	var checkRep setting.CheckReport
	if err := json.Unmarshal([]byte(checkOut), &checkRep); err != nil {
		t.Fatalf("unmarshal check report: %v\n%s", err, checkOut)
	}
	if checkRep.Summary.Errors == 0 {
		t.Fatalf("expected >0 errors in check report, got %+v", checkRep.Summary)
	}

	// 5. setting info on book1 shows linked setting.
	bookInfoOut, err := runCLI(t, "setting", "info", book1.Root)
	if err != nil {
		t.Fatalf("setting info book1 failed: %v\n%s", err, bookInfoOut)
	}
	if !strings.Contains(bookInfoOut, "Ash Archipelago") {
		t.Fatalf("expected linked setting in book info:\n%s", bookInfoOut)
	}
}

func TestNamesCLIEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("NOVEL_USER_CONFIG", filepath.Join(tmp, "user-config", "config.json"))

	book1 := createTestBookWithNotes(t, filepath.Join(tmp, "book1"), "First Book", []core.Note{
		{ID: "char-mira", Type: core.NoteTypeCharacter, Title: "Mira Thorne"},
		{ID: "loc-spire", Type: core.NoteTypeLocation, Title: "Obsidian Spire"},
	})
	book2 := createTestBookWithNotes(t, filepath.Join(tmp, "book2"), "Second Book", []core.Note{
		{ID: "char-devon", Type: core.NoteTypeCharacter, Title: "Devon Thorne"},
		{ID: "char-elara", Type: core.NoteTypeCharacter, Title: "Elara Vance"},
	})

	settingDir := filepath.Join(tmp, "shared-setting")
	if _, err := runCLI(
		t,
		"setting", "build", settingDir,
		"--from", book1.Root,
		"--from", book2.Root,
		"--title", "Shared Names World",
	); err != nil {
		t.Fatalf("setting build failed: %v", err)
	}

	// 1. names list (JSON + --type filter + CSV).
	listJSONOut, err := runCLI(t, "names", "list", settingDir, "--type", "character", "--format", "json")
	if err != nil {
		t.Fatalf("names list json failed: %v\n%s", err, listJSONOut)
	}
	var entries []names.NameEntry
	if err := json.Unmarshal([]byte(listJSONOut), &entries); err != nil {
		t.Fatalf("unmarshal names list: %v\n%s", err, listJSONOut)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 character entries, got %d: %+v", len(entries), entries)
	}

	listCSVOut, err := runCLI(t, "names", "list", settingDir, "--format", "csv")
	if err != nil {
		t.Fatalf("names list csv failed: %v\n%s", err, listCSVOut)
	}
	if !strings.Contains(listCSVOut, "raw_name,normalized,entity_id") || !strings.Contains(listCSVOut, "Mira Thorne") {
		t.Fatalf("unexpected CSV output:\n%s", listCSVOut)
	}

	// 2. names lookup.
	lookupOut, err := runCLI(t, "--json", "names", "lookup", "Thorne", settingDir)
	if err != nil {
		t.Fatalf("names lookup failed: %v\n%s", err, lookupOut)
	}
	var matches []names.NameEntry
	if err := json.Unmarshal([]byte(lookupOut), &matches); err != nil {
		t.Fatalf("unmarshal names lookup: %v\n%s", err, lookupOut)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches for Thorne, got %d: %+v", len(matches), matches)
	}

	// 3. names collisions detects shared token "thorne".
	colOut, err := runCLI(t, "--json", "names", "collisions", settingDir)
	if err != nil {
		t.Fatalf("names collisions failed: %v\n%s", err, colOut)
	}
	var cols []names.Collision
	if err := json.Unmarshal([]byte(colOut), &cols); err != nil {
		t.Fatalf("unmarshal collisions: %v\n%s", err, colOut)
	}
	if len(cols) != 1 || cols[0].Key != "thorne" {
		t.Fatalf("expected 1 token collision on thorne, got %+v", cols)
	}

	// 4. names exceptions add/list suppresses the collision.
	excAddOut, err := runCLI(
		t,
		"--json",
		"names", "exceptions", "add",
		"--scope", "setting",
		"--target", settingDir,
		"--token", "thorne",
		"--entity", "char-mira",
		"--entity", "char-devon",
		"--reason", "intentional clan name",
	)
	if err != nil {
		t.Fatalf("names exceptions add failed: %v\n%s", err, excAddOut)
	}

	excListOut, err := runCLI(t, "--json", "names", "exceptions", "list", settingDir)
	if err != nil {
		t.Fatalf("names exceptions list failed: %v\n%s", err, excListOut)
	}
	var excs []names.ExceptionEntry
	if err := json.Unmarshal([]byte(excListOut), &excs); err != nil {
		t.Fatalf("unmarshal exceptions list: %v\n%s", err, excListOut)
	}
	if len(excs) != 1 || excs[0].Token != "thorne" {
		t.Fatalf("expected 1 exception for thorne, got %+v", excs)
	}

	colAfterExcOut, err := runCLI(t, "--json", "names", "collisions", settingDir)
	if err != nil {
		t.Fatalf("names collisions after exception failed: %v\n%s", err, colAfterExcOut)
	}
	var colsAfter []names.Collision
	if err := json.Unmarshal([]byte(colAfterExcOut), &colsAfter); err != nil {
		t.Fatalf("unmarshal collisions after exception: %v\n%s", err, colAfterExcOut)
	}
	if len(colsAfter) != 0 {
		t.Fatalf("expected 0 collisions after adding exception, got %+v", colsAfter)
	}

	// 5. names denylist add/list/check.
	dlAddOut, err := runCLI(
		t,
		"--json",
		"names", "denylist", "add",
		"--pattern", "Elara",
		"--scope", "setting",
		"--target", settingDir,
		"--match", "token",
		"--reason", "overused AI name",
		"--suggest", "Bram",
	)
	if err != nil {
		t.Fatalf("names denylist add failed: %v\n%s", err, dlAddOut)
	}

	dlListOut, err := runCLI(t, "--json", "names", "denylist", "list", settingDir)
	if err != nil {
		t.Fatalf("names denylist list failed: %v\n%s", err, dlListOut)
	}
	var dl names.LayeredDenylist
	if err := json.Unmarshal([]byte(dlListOut), &dl); err != nil {
		t.Fatalf("unmarshal denylist list: %v\n%s", err, dlListOut)
	}
	if len(dl.Rules) != 1 || dl.Rules[0].Pattern != "Elara" {
		t.Fatalf("expected 1 denylist rule for Elara, got %+v", dl.Rules)
	}

	dlCheckOut, err := runCLI(t, "--json", "names", "denylist", "check", settingDir)
	if err != nil {
		t.Fatalf("names denylist check failed: %v\n%s", err, dlCheckOut)
	}
	var hits []names.DenylistHit
	if err := json.Unmarshal([]byte(dlCheckOut), &hits); err != nil {
		t.Fatalf("unmarshal denylist check: %v\n%s", err, dlCheckOut)
	}
	if len(hits) != 1 || hits[0].Entry.RawName != "Elara Vance" {
		t.Fatalf("expected 1 denylist hit on Elara Vance, got %+v", hits)
	}
}

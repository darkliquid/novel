package studio

import (
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
)

func sliceSentencesByRuneStarts(text string, starts []int) []string {
	runes := []rune(text)
	out := make([]string, 0, len(starts))
	for i, start := range starts {
		end := len(runes)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		out = append(out, strings.TrimSpace(string(runes[start:end])))
	}
	return out
}

func newTestMotionTextarea(val string, width, height int) textarea.Model {
	ed := textarea.New()
	ed.Prompt = ""
	ed.ShowLineNumbers = false
	ed.SetWidth(width)
	ed.SetHeight(height)
	ed.SetValue(val)
	ed.MoveToBegin()
	ed.Focus()
	return ed
}

func TestFindSentenceStartsHandlesFictionEdgeCases(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "abbreviations and single-letter initials",
			text: "Dr. J. K. Hale met Mr., Mrs., Ms. Vance, Prof. Reed, and St. Clair on U.S. soil vs. Europe (maps, logs, etc. in hand). Then they sailed.",
			want: []string{
				"Dr. J. K. Hale met Mr., Mrs., Ms. Vance, Prof. Reed, and St. Clair on U.S. soil vs. Europe (maps, logs, etc. in hand).",
				"Then they sailed.",
			},
		},
		{
			name: "decimals and currency values",
			text: "Pi is 3.14 and the lantern cost £12.50. She paid in silver.",
			want: []string{
				"Pi is 3.14 and the lantern cost £12.50.",
				"She paid in silver.",
			},
		},
		{
			name: "ellipsis before lowercase does not split",
			text: "\"Wait... did Mr. Hale leave?\" She asked.",
			want: []string{
				"\"Wait... did Mr. Hale leave?\"",
				"She asked.",
			},
		},
		{
			name: "ellipsis before uppercase splits",
			text: "He paused... Then turned.",
			want: []string{
				"He paused...",
				"Then turned.",
			},
		},
		{
			name: "quoted ellipsis before uppercase splits",
			text: "...\" She paused.",
			want: []string{
				"...\"",
				"She paused.",
			},
		},
		{
			name: "unicode ellipsis respects following case",
			text: "Wait… did he stay? He paused… Then left.",
			want: []string{
				"Wait… did he stay?",
				"He paused…",
				"Then left.",
			},
		},
		{
			name: "dialogue quotes brackets and markdown wrappers",
			text: "\"Run.\" She bolted. “Why?” He stared. (Now!) They jumped. *It echoed.* **Stop!** Silence fell.",
			want: []string{
				"\"Run.\"",
				"She bolted.",
				"“Why?”",
				"He stared.",
				"(Now!)",
				"They jumped.",
				"*It echoed.*",
				"**Stop!**",
				"Silence fell.",
			},
		},
		{
			name: "contractions and possessives before period",
			text: "He didn't. She left. The blade was Clara's. She reached. She wouldn’t. He sighed.",
			want: []string{
				"He didn't.",
				"She left.",
				"The blade was Clara's.",
				"She reached.",
				"She wouldn’t.",
				"He sighed.",
			},
		},
		{
			name: "opening single quote before abbreviation and lowercase single letter",
			text: "'Dr. Hale' arrived. They picked plan a. Then moved on.",
			want: []string{
				"'Dr. Hale' arrived.",
				"They picked plan a.",
				"Then moved on.",
			},
		},
		{
			name: "everyday fiction words not misclassified as abbreviations",
			text: "\"No.\" She closed the door. He sat. The sun rose.",
			want: []string{
				"\"No.\"",
				"She closed the door.",
				"He sat.",
				"The sun rose.",
			},
		},
		{
			name: "blank line paragraph breaks always start new sentence",
			text: "Chapter One\n\nFirst sentence. Second sentence.\n\nThird without period\n\nFourth.",
			want: []string{
				"Chapter One",
				"First sentence.",
				"Second sentence.",
				"Third without period",
				"Fourth.",
			},
		},
		{
			name: "empty and whitespace only",
			text: "   \n\n\t  ",
			want: []string{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			starts := findSentenceStarts(tc.text)
			got := sliceSentencesByRuneStarts(tc.text, starts)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("findSentenceStarts(%q)\nstarts = %v\ngot  = %#v\nwant = %#v", tc.text, starts, got, tc.want)
			}
		})
	}
}

func TestMoveEditorSentenceForwardAndBackward(t *testing.T) {
	t.Parallel()

	t.Run("multi-paragraph forward to EOF and backward to origin", func(t *testing.T) {
		t.Parallel()
		text := "First sentence. Second sentence!\n\nThird sentence? Fourth."
		ed := newTestMotionTextarea(text, 80, 10)

		type pos struct{ row, col int }
		fwdSteps := []pos{
			{0, 16}, // Second sentence!
			{2, 0},  // Third sentence?
			{2, 16}, // Fourth.
			{2, 23}, // EOF
		}
		for i, want := range fwdSteps {
			moveEditorSentence(&ed, 1)
			got := pos{ed.Line(), ed.Column()}
			if got != want {
				t.Fatalf("forward step %d: got %+v, want %+v", i+1, got, want)
			}
		}

		// From EOF, backward lands on start of current sentence first.
		moveEditorSentence(&ed, -1)
		if got := (pos{ed.Line(), ed.Column()}); got != (pos{2, 16}) {
			t.Fatalf("backward from EOF: got %+v, want {2 16}", got)
		}

		// From mid-sentence, backward lands on start of current sentence first.
		moveTextareaCursor(&ed, 2, 20)
		bwdSteps := []pos{
			{2, 16}, // start of current sentence ("Fourth.")
			{2, 0},  // Third sentence?
			{0, 16}, // Second sentence!
			{0, 0},  // First sentence.
			{0, 0},  // clamped at origin
		}
		for i, want := range bwdSteps {
			moveEditorSentence(&ed, -1)
			got := pos{ed.Line(), ed.Column()}
			if got != want {
				t.Fatalf("backward step %d: got %+v, want %+v", i+1, got, want)
			}
		}
	})

	t.Run("soft-wrapped long line keeps cursor visible inside viewport", func(t *testing.T) {
		t.Parallel()
		sentences := []string{
			"Sentence one begins here.",
			"Sentence two marches onward.",
			"Sentence three wraps cleanly.",
			"Sentence four pushes deeper.",
			"Sentence five crosses rows.",
			"Sentence six scrolls down.",
			"Sentence seven keeps going.",
			"Sentence eight nears bottom.",
			"Sentence nine almost done.",
			"Sentence ten finishes strong.",
		}
		text := strings.Join(sentences, " ")
		ed := newTestMotionTextarea(text, 25, 4)

		starts := findSentenceStarts(text)
		if len(starts) != len(sentences) {
			t.Fatalf("expected %d sentence starts, got %d (%v)", len(sentences), len(starts), starts)
		}

		assertVisible := func(step string) {
			t.Helper()
			rowOff := ed.LineInfo().RowOffset
			yOff := ed.ScrollYOffset()
			if rowOff < yOff || rowOff >= yOff+ed.Height() {
				t.Fatalf("%s: cursor visual row %d outside viewport [%d, %d)", step, rowOff, yOff, yOff+ed.Height())
			}
		}

		for i := 1; i < len(starts); i++ {
			moveEditorSentence(&ed, 1)
			if ed.Line() != 0 || ed.Column() != starts[i] {
				t.Fatalf("forward %d: got (%d, %d), want (0, %d)", i, ed.Line(), ed.Column(), starts[i])
			}
			assertVisible("forward")
		}
		if ed.ScrollYOffset() == 0 {
			t.Fatalf(
				"expected soft-wrapped viewport to scroll down, got ScrollYOffset=0 (RowOffset=%d)",
				ed.LineInfo().RowOffset,
			)
		}

		// Step to EOF and check visibility.
		moveEditorSentence(&ed, 1)
		if ed.Line() != 0 || ed.Column() != len([]rune(text)) {
			t.Fatalf("forward EOF: got (%d, %d), want (0, %d)", ed.Line(), ed.Column(), len([]rune(text)))
		}
		assertVisible("forward-eof")

		// Step all the way back to (0, 0).
		for i, wantCol := range slices.Backward(starts) {
			moveEditorSentence(&ed, -1)
			if ed.Line() != 0 || ed.Column() != wantCol {
				t.Fatalf("backward to %d: got (%d, %d), want (0, %d)", i, ed.Line(), ed.Column(), wantCol)
			}
			assertVisible("backward")
		}
		if ed.ScrollYOffset() != 0 {
			t.Fatalf("expected viewport to scroll back to top (0), got %d", ed.ScrollYOffset())
		}
	})
}

func TestMoveEditorParagraphUpAndDown(t *testing.T) {
	t.Parallel()

	t.Run("multi-paragraph buffer", func(t *testing.T) {
		t.Parallel()
		text := "Para one text.\n\nPara two text.\n\nPara three text."
		ed := newTestMotionTextarea(text, 80, 10)

		type pos struct{ row, col int }
		downSteps := []pos{
			{2, 0},  // start of para 2
			{4, 0},  // start of para 3
			{4, 16}, // end of para 3
		}
		for i, want := range downSteps {
			moveEditorParagraph(&ed, 1)
			got := pos{ed.Line(), ed.Column()}
			if got != want {
				t.Fatalf("down step %d: got %+v, want %+v", i+1, got, want)
			}
		}

		// Mid-para jumps to start of current para first.
		moveTextareaCursor(&ed, 4, 7)
		upSteps := []pos{
			{4, 0}, // start of para 3
			{2, 0}, // start of para 2
			{0, 0}, // start of para 1
			{0, 0}, // clamped at origin
		}
		for i, want := range upSteps {
			moveEditorParagraph(&ed, -1)
			got := pos{ed.Line(), ed.Column()}
			if got != want {
				t.Fatalf("up step %d: got %+v, want %+v", i+1, got, want)
			}
		}
	})

	t.Run("single-paragraph buffer", func(t *testing.T) {
		t.Parallel()
		text := "Only one paragraph here."
		ed := newTestMotionTextarea(text, 80, 10)

		moveEditorParagraph(&ed, 1)
		if ed.Line() != 0 || ed.Column() != len(text) {
			t.Fatalf("single-para down: got (%d, %d), want (0, %d)", ed.Line(), ed.Column(), len(text))
		}
		moveEditorParagraph(&ed, -1)
		if ed.Line() != 0 || ed.Column() != 0 {
			t.Fatalf("single-para up: got (%d, %d), want (0, 0)", ed.Line(), ed.Column())
		}
	})

	t.Run("multi-line paragraph blank separator and empty buffers", func(t *testing.T) {
		t.Parallel()
		text := "Line one\nLine two\n\nPara two\nLine b"
		ed := newTestMotionTextarea(text, 80, 10)

		// Mid second line of multi-line paragraph -> Up snaps to paragraph start (0, 0).
		moveTextareaCursor(&ed, 1, 4)
		moveEditorParagraph(&ed, -1)
		if ed.Line() != 0 || ed.Column() != 0 {
			t.Fatalf("multi-line para up: got (%d, %d), want (0, 0)", ed.Line(), ed.Column())
		}

		// Down skips wrapped continuation line straight to next paragraph at row 3.
		moveEditorParagraph(&ed, 1)
		if ed.Line() != 3 || ed.Column() != 0 {
			t.Fatalf("multi-line para down: got (%d, %d), want (3, 0)", ed.Line(), ed.Column())
		}

		// Down in final multi-line paragraph lands at end of its last line (4, 6).
		moveEditorParagraph(&ed, 1)
		if ed.Line() != 4 || ed.Column() != len("Line b") {
			t.Fatalf("multi-line para final down: got (%d, %d), want (4, %d)", ed.Line(), ed.Column(), len("Line b"))
		}

		// Cursor on blank separator line (row 2): Up goes to para 1 (0, 0), Down goes to para 2 (3, 0).
		moveTextareaCursor(&ed, 2, 0)
		moveEditorParagraph(&ed, -1)
		if ed.Line() != 0 || ed.Column() != 0 {
			t.Fatalf("blank separator up: got (%d, %d), want (0, 0)", ed.Line(), ed.Column())
		}
		moveTextareaCursor(&ed, 2, 0)
		moveEditorParagraph(&ed, 1)
		if ed.Line() != 3 || ed.Column() != 0 {
			t.Fatalf("blank separator down: got (%d, %d), want (3, 0)", ed.Line(), ed.Column())
		}

		// Empty and whitespace-only buffers stay safe.
		emptyEd := newTestMotionTextarea("", 80, 10)
		moveEditorParagraph(&emptyEd, 1)
		moveEditorParagraph(&emptyEd, -1)
		if emptyEd.Line() != 0 || emptyEd.Column() != 0 {
			t.Fatalf("empty buffer: got (%d, %d), want (0, 0)", emptyEd.Line(), emptyEd.Column())
		}

		wsEd := newTestMotionTextarea("   \n  ", 80, 10)
		moveEditorParagraph(&wsEd, 1)
		if wsEd.Line() != 1 || wsEd.Column() != 2 {
			t.Fatalf("whitespace buffer down: got (%d, %d), want (1, 2)", wsEd.Line(), wsEd.Column())
		}
		moveEditorParagraph(&wsEd, -1)
		if wsEd.Line() != 0 || wsEd.Column() != 0 {
			t.Fatalf("whitespace buffer up: got (%d, %d), want (0, 0)", wsEd.Line(), wsEd.Column())
		}
	})
}

func TestMoveEditorWordSafetyAndUnicodeMotion(t *testing.T) {
	t.Parallel()

	t.Run("left at origin empty and whitespace-only buffers never hang", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name string
			val  string
		}{
			{"non-empty at origin", "alpha beta"},
			{"empty buffer", ""},
			{"whitespace-only", "   \n  "},
		} {
			ed := newTestMotionTextarea(tc.val, 80, 6)
			if !moveEditorWord(&ed, -1) {
				t.Fatalf("%s: expected moveEditorWord(-1) at origin to handle safely", tc.name)
			}
			if ed.Line() != 0 || ed.Column() != 0 {
				t.Fatalf("%s: after left at origin got (%d, %d), want (0, 0)", tc.name, ed.Line(), ed.Column())
			}
			moveEditorWord(&ed, 1)
		}
	})

	t.Run("multi-byte UTF-8 across word sentence and paragraph jumps", func(t *testing.T) {
		t.Parallel()
		// Word jumps across line boundary use rune offsets ("café naïve" -> "naïve" starts at rune 5).
		wordEd := newTestMotionTextarea("café naïve\nrésumé", 80, 6)
		moveTextareaCursor(&wordEd, 1, 0)
		if !moveEditorWord(&wordEd, -1) {
			t.Fatal("expected word left across newline to be handled")
		}
		if wordEd.Line() != 0 || wordEd.Column() != 5 {
			t.Fatalf("UTF-8 word left across newline: got (%d, %d), want (0, 5)", wordEd.Line(), wordEd.Column())
		}
		moveTextareaCursor(&wordEd, 0, len([]rune("café naïve")))
		if !moveEditorWord(&wordEd, 1) {
			t.Fatal("expected word right across newline to be handled")
		}
		if wordEd.Line() != 1 || wordEd.Column() != 0 {
			t.Fatalf("UTF-8 word right across newline: got (%d, %d), want (1, 0)", wordEd.Line(), wordEd.Column())
		}

		// Sentence jump across multi-byte UTF-8.
		sentEd := newTestMotionTextarea("Café naïve. Résumé!", 80, 6)
		moveEditorSentence(&sentEd, 1)
		if sentEd.Line() != 0 || sentEd.Column() != 12 {
			t.Fatalf("UTF-8 sentence forward: got (%d, %d), want (0, 12)", sentEd.Line(), sentEd.Column())
		}
		moveEditorSentence(&sentEd, -1)
		if sentEd.Line() != 0 || sentEd.Column() != 0 {
			t.Fatalf("UTF-8 sentence backward: got (%d, %d), want (0, 0)", sentEd.Line(), sentEd.Column())
		}

		// Paragraph jump across multi-byte UTF-8.
		paraText := "Café naïve.\n\nRésumé déjà."
		paraEd := newTestMotionTextarea(paraText, 80, 6)
		moveEditorParagraph(&paraEd, 1)
		if paraEd.Line() != 2 || paraEd.Column() != 0 {
			t.Fatalf("UTF-8 para down 1: got (%d, %d), want (2, 0)", paraEd.Line(), paraEd.Column())
		}
		moveEditorParagraph(&paraEd, 1)
		wantEnd := len([]rune("Résumé déjà."))
		if paraEd.Line() != 2 || paraEd.Column() != wantEnd {
			t.Fatalf("UTF-8 para down 2: got (%d, %d), want (2, %d)", paraEd.Line(), paraEd.Column(), wantEnd)
		}
		moveEditorParagraph(&paraEd, -1)
		if paraEd.Line() != 2 || paraEd.Column() != 0 {
			t.Fatalf("UTF-8 para up 1: got (%d, %d), want (2, 0)", paraEd.Line(), paraEd.Column())
		}
		moveEditorParagraph(&paraEd, -1)
		if paraEd.Line() != 0 || paraEd.Column() != 0 {
			t.Fatalf("UTF-8 para up 2: got (%d, %d), want (0, 0)", paraEd.Line(), paraEd.Column())
		}
	})
}

func TestMoveEditorWordCrossesLineBoundariesAndFreesAltB(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Motion", []string{
			"alpha beta",
			"gamma delta",
		}),
	}); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := NewModel(snap, Options{Width: 120, Height: 30})
	if cmd := m.beginSceneRewrite(false); cmd == nil {
		t.Fatal("expected beginSceneRewrite(false) to focus editor")
	}

	// Cursor starts at end of "gamma delta" -> (2, 11).
	if m.editor.Line() != 2 || m.editor.Column() != len("gamma delta") {
		t.Fatalf("initial cursor = (%d, %d), want (2, %d)", m.editor.Line(), m.editor.Column(), len("gamma delta"))
	}

	// Alt+b moves word left and does NOT insert "**".
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	if m.editor.Line() != 2 || m.editor.Column() != 6 {
		t.Fatalf("after Alt+b: cursor = (%d, %d), want (2, 6)", m.editor.Line(), m.editor.Column())
	}
	if strings.Contains(m.editor.Value(), "**") {
		t.Fatalf("Alt+b should not insert **; value = %q", m.editor.Value())
	}

	// Alt+b again lands on col 0 of row 2 ("gamma").
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	if m.editor.Line() != 2 || m.editor.Column() != 0 {
		t.Fatalf("after second Alt+b: cursor = (%d, %d), want (2, 0)", m.editor.Line(), m.editor.Column())
	}

	// Alt+Left at col 0 crosses blank line onto previous non-empty line's last word start ("beta").
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	if m.editor.Line() != 0 || m.editor.Column() != 6 {
		t.Fatalf("after Alt+Left across blank line: cursor = (%d, %d), want (0, 6)", m.editor.Line(), m.editor.Column())
	}

	// Move to EOL of row 0 and press Alt+Right -> crosses blank line to first word start of row 2 ("gamma").
	moveTextareaCursor(&m.editor, 0, len("alpha beta"))
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt})
	if m.editor.Line() != 2 || m.editor.Column() != 0 {
		t.Fatalf(
			"after Alt+Right across blank line: cursor = (%d, %d), want (2, 0)",
			m.editor.Line(),
			m.editor.Column(),
		)
	}

	// Ctrl+B still inserts "**".
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if !strings.Contains(m.editor.Value(), "**gamma") {
		t.Fatalf("expected Ctrl+B to insert ** before gamma, got %q", m.editor.Value())
	}

	// Ctrl+Backspace deletes previous word; Ctrl+Delete deletes next word.
	m.editor.SetValue("one two three")
	m.editor.MoveToEnd()
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModCtrl})
	if m.editor.Value() != "one two " {
		t.Fatalf("after Ctrl+Backspace: value = %q, want %q", m.editor.Value(), "one two ")
	}
	m.editor.MoveToBegin()
	m.Update(tea.KeyPressMsg{Code: tea.KeyDelete, Mod: tea.ModCtrl})
	if m.editor.Value() != " two " {
		t.Fatalf("after Ctrl+Delete: value = %q, want %q", m.editor.Value(), " two ")
	}

	// Verify updated edit-mode footer hints for both scene rewrite and single-paragraph edit.
	frame := RenderFrame(m.snap, m.State())
	wantSceneHint := "Alt+←/→: Word  •  Ctrl+←/→: Sent  •  Ctrl+↑/↓: ¶  •  Ctrl+S: Save  •  Esc: Pause"
	if !strings.Contains(frame, wantSceneHint) {
		t.Fatalf("expected scene rewrite footer hint %q, got:\n%s", wantSceneHint, frame)
	}
	m.discardSceneRewrite()
	m.beginManuscriptEdit(EditParagraph)
	paraFrame := RenderFrame(m.snap, m.State())
	wantParaHint := "Alt+←/→: Word  •  Ctrl+←/→: Sent  •  Ctrl+↑/↓: ¶  •  Ctrl+S: Save  •  Esc: Cancel"
	if !strings.Contains(paraFrame, wantParaHint) {
		t.Fatalf("expected single-paragraph footer hint %q, got:\n%s", wantParaHint, paraFrame)
	}

	// Custom studio.keybindings override works inside handleEditorKey.
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Override", []string{
			"First sentence. Second sentence.",
		}),
	}); err != nil {
		t.Fatal(err)
	}
	snap2, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m2 := NewModel(snap2, Options{
		Width:  120,
		Height: 30,
		KeyOverrides: map[string][]string{
			"editor_sentence_right": {"alt+n"},
		},
	})
	m2.beginSceneRewrite(false)
	moveTextareaCursor(&m2.editor, 0, 0)
	m2.Update(tea.KeyPressMsg{Code: 'n', Mod: tea.ModAlt})
	if m2.editor.Line() != 0 || m2.editor.Column() != 16 {
		t.Fatalf(
			"custom editor_sentence_right (alt+n): cursor = (%d, %d), want (0, 16)",
			m2.editor.Line(),
			m2.editor.Column(),
		)
	}
}

func TestActiveEditorParagraphIndex(t *testing.T) {
	t.Parallel()

	val := "Para zero line one\nPara zero line two\n\nPara one single\n\n\nPara two line one\nPara two line two"
	cases := []struct {
		line      int
		wantIdx   int
		wantText  string
		wantTotal int
	}{
		{0, 0, "Para zero line one Para zero line two", 3},
		{1, 0, "Para zero line one Para zero line two", 3},
		{2, 0, "Para zero line one Para zero line two", 3}, // blank separator
		{3, 1, "Para one single", 3},
		{4, 1, "Para one single", 3}, // blank separator
		{5, 1, "Para one single", 3}, // second blank separator
		{6, 2, "Para two line one Para two line two", 3},
		{7, 2, "Para two line one Para two line two", 3},
		{99, 2, "Para two line one Para two line two", 3}, // out of bounds safe
	}
	for _, tc := range cases {
		idx, text, total := activeEditorParagraph(val, tc.line)
		if idx != tc.wantIdx || text != tc.wantText || total != tc.wantTotal {
			t.Fatalf("activeEditorParagraph(line=%d) = (%d, %q, %d), want (%d, %q, %d)",
				tc.line, idx, text, total, tc.wantIdx, tc.wantText, tc.wantTotal)
		}
	}

	idx, text, total := activeEditorParagraph("\nAlpha\n\nBeta", 0)
	if idx != 0 || text != "Alpha" || total != 2 {
		t.Fatalf("leading blank line: got (%d, %q, %d), want (0, %q, 2)", idx, text, total, "Alpha")
	}

	idx, text, total = activeEditorParagraph("   \n\n  ", 1)
	if idx != 0 || text != "" || total != 0 {
		t.Fatalf("blank buffer: got (%d, %q, %d), want (0, \"\", 0)", idx, text, total)
	}
}

func TestLiveEditorParagraphMotionUpdatesRefSync(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	paras := []string{
		"Harbor fog drifted over the granite pier while Clara checked the brass compass, counting the distant foghorn blasts across the freezing bay and noting every ship silhouette in her damp notebook.",
		"Inside the customs house, Inspector Hale spread three waxed ledgers across the oak counter, tracing faded shipping manifests from Glass Harbor and murmuring dates beneath the sputtering gas lamp.",
		"Beyond the iron warehouse doors, an engine coughed to life along the cobblestones, scattering gulls into the pale twilight as shadows slipped between stacked timber crates toward the midnight ferry.",
	}
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Harbor", paras),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := NewModel(snap, Options{
		Width:   120,
		Height:  16,
		Compare: "auto",
	})
	if cmd := m.beginSceneRewrite(false); cmd == nil {
		t.Fatal("expected beginSceneRewrite(false) to focus editor")
	}

	// Move to beginning via Ctrl+Home -> RefParaIdx syncs to 0.
	m.Update(tea.KeyPressMsg{Code: tea.KeyHome, Mod: tea.ModCtrl})
	if m.editor.Line() != 0 || m.State().RefParaIdx != 0 {
		t.Fatalf("after Ctrl+Home: line=%d RefParaIdx=%d, want 0/0", m.editor.Line(), m.State().RefParaIdx)
	}
	initialScroll := m.State().RefScrollOffset

	// Ctrl+Down twice moves to paragraph 2 and scrolls reference pane down.
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl})
	if m.State().RefParaIdx != 1 {
		t.Fatalf("after first Ctrl+Down: RefParaIdx=%d, want 1", m.State().RefParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl})
	if m.State().RefParaIdx != 2 {
		t.Fatalf("after second Ctrl+Down: RefParaIdx=%d, want 2", m.State().RefParaIdx)
	}
	if m.State().RefScrollOffset <= initialScroll {
		t.Fatalf("expected RefScrollOffset to advance from %d, got %d", initialScroll, m.State().RefScrollOffset)
	}

	// Ctrl+Up twice returns to paragraph 0 and scrolls reference pane back up.
	_, blinkCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl})
	if blinkCmd == nil {
		t.Fatal("expected focused editor motion key to return non-nil cursor blink cmd")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl})
	if m.State().RefParaIdx != 0 || m.State().RefScrollOffset != 0 {
		t.Fatalf("after two Ctrl+Up: RefParaIdx=%d RefScrollOffset=%d, want 0/0",
			m.State().RefParaIdx, m.State().RefScrollOffset)
	}

	// Discard rewrite, advance ParaIdx to 2, and verify EditParagraph does NOT clobber RefParaIdx.
	m.discardSceneRewrite()
	m.state.ParaIdx = 2
	m.alignRefScrollIfSynced()
	if m.State().RefParaIdx != 2 {
		t.Fatalf("normal mode ParaIdx=2: RefParaIdx=%d, want 2", m.State().RefParaIdx)
	}
	m.beginManuscriptEdit(EditParagraph)
	m.Update(tea.KeyPressMsg{Code: tea.KeyHome, Mod: tea.ModCtrl})
	if m.State().RefParaIdx != 2 {
		t.Fatalf("EditParagraph motion should not clobber RefParaIdx: got %d, want 2", m.State().RefParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// EditSceneClean from ParaIdx=2 resets RefParaIdx to 0 safely, then updates live as paragraphs are typed.
	if cmd := m.beginSceneRewrite(true); cmd == nil {
		t.Fatal("expected beginSceneRewrite(true) to focus editor")
	}
	if m.State().RefParaIdx != 0 {
		t.Fatalf("EditSceneClean initial RefParaIdx=%d, want 0", m.State().RefParaIdx)
	}
	typeEditorText(
		m,
		"Harbor fog drifted over the granite pier.\n\n"+
			"Inspector Hale spread waxed ledgers.\n\n"+
			"Beyond the iron warehouse doors, an engine coughed.",
	)
	if m.State().RefParaIdx != 2 {
		t.Fatalf("EditSceneClean after typing 3 paragraphs: RefParaIdx=%d, want 2", m.State().RefParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl})
	if m.State().RefParaIdx != 1 {
		t.Fatalf("EditSceneClean after stepping up to paragraph 1: RefParaIdx=%d, want 1", m.State().RefParaIdx)
	}
}

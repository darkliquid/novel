package lint_test

import (
	"context"
	"os/exec"
	"testing"

	"github.com/darkliquid/novel/pkg/lint"
)

func TestNativeProseLinter(t *testing.T) {
	t.Parallel()
	prose := `"I felt angry," she said softly.

Gavin saw the colour fade from the gray wall, then the color shifted to grey. It was not just damp, but a testament to decay. Gavin checked the lock. Gavin checked the hinge. Gavin checked the bolt.`

	rep := lint.AnalyzeNative(prose, false)
	if rep.QuoteStyle != "straight" {
		t.Fatalf("expected straight quotes, got %q", rep.QuoteStyle)
	}
	if len(rep.OpenerRuns) != 1 || rep.OpenerRuns[0].Word != "gavin" {
		t.Fatalf("expected opener run for 'gavin', got %+v", rep.OpenerRuns)
	}
	if len(rep.AIHits) < 2 {
		t.Fatalf("expected AI pattern hits (not_just_but, testament_to), got %+v", rep.AIHits)
	}
	if len(rep.SpellingDrifts) != 2 {
		t.Fatalf("expected 2 UK/US spelling drifts, got %+v", rep.SpellingDrifts)
	}
	if rep.Fingerprint == nil {
		t.Fatalf("expected Fingerprint report populated")
	}
}

func TestFingerprintDiagnosticsAndHotspots(t *testing.T) {
	t.Parallel()

	// Uniform rhythm + surface anomaly + AI tells + em-dashes + participial tails.
	aiLike := "Elena walked\u200B down the quiet hall—watching the shadows—searching for light, casting glances behind her. " +
		"The air was thick with dread—echoing through stone—pressing on her chest, leaving her breathless. " +
		"It was not just fear, but a profound sense of unease—a testament to the intricate tapestry. " +
		"She let out a breath she didn't know she was holding, feeling the cold stone beneath her boots.\n\n" +
		"Marcus watched the harbor gate slowly tonight. Marcus watched the harbor gate slowly tonight. " +
		"Marcus watched the harbor gate slowly tonight. Marcus watched the harbor gate slowly tonight. " +
		"Marcus watched the harbor gate slowly tonight. Marcus watched the harbor gate slowly tonight."

	rep := lint.AnalyzeNative(aiLike, false)
	fp := rep.Fingerprint
	if fp == nil {
		t.Fatalf("expected Fingerprint report")
	}
	if fp.RiskLevel != "high" {
		t.Fatalf("expected high risk level for AI-like prose, got %q (%+v)", fp.RiskLevel, fp)
	}
	if fp.SurfaceAnomalies.InvisibleChars == 0 {
		t.Fatalf("expected surface invisible char detected, got %+v", fp.SurfaceAnomalies)
	}
	if fp.EmDashesPer1K == 0 || fp.ParticipialTailsPer1K == 0 {
		t.Fatalf("expected non-zero em-dash and participial tail rates, got %+v", fp)
	}
	if len(fp.RepeatedNGrams) == 0 {
		t.Fatalf("expected repeated trigram hits, got none")
	}
	if len(fp.Hotspots) == 0 || fp.Hotspots[0].ParagraphIndex != 0 {
		t.Fatalf("expected paragraph 0 as top hotspot, got %+v", fp.Hotspots)
	}
	if len(fp.Guidance) == 0 {
		t.Fatalf("expected actionable guidance messages")
	}

	// Clean, rhythmically varied human prose should report low risk and zero hotspots.
	cleanProse := "Rain hit the tin roof. Elena pulled her coat tight, stepped past the rusted chain, and checked the dock ledger.\n\n" +
		"Three trawlers were missing. No lantern burned on the breakwater, though someone had left a wet rope coiled by the winch."
	cleanRep := lint.AnalyzeNative(cleanProse, false)
	if cleanRep.Fingerprint == nil || cleanRep.Fingerprint.RiskLevel != "low" ||
		len(cleanRep.Fingerprint.Hotspots) != 0 {
		t.Fatalf("expected low fingerprint risk and 0 hotspots for clean prose, got %+v", cleanRep.Fingerprint)
	}
}

func TestValeIntegrationIfAvailable(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("vale"); err != nil {
		t.Skip("vale not installed in PATH")
	}
	dir := t.TempDir()
	prose := "He felt angry and nodded his head. It was not just cold, but a testament to winter.\n"
	rep := lint.RunVale(context.Background(), dir, prose, "", false)
	if !rep.Available || rep.Error != "" {
		t.Fatalf("expected clean Vale run, got %+v", rep)
	}
	if len(rep.Findings) == 0 {
		t.Fatalf("expected Vale findings from NovelCraft/AITells, got 0")
	}
}

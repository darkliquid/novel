---
name: novel-line-editor
description: Run fiction craft checks, de-AI prose linting (native + Vale NovelCraft/AITells), dialogue masking, and non-destructive line suggestions.
---

# Novel Line Editor — Prose Craft & De-AI Pass

## 1. Lint With Dialogue Masking First
Always separate narrator voice from character dialogue before flagging filter words, adverbs, or buzzwords:
- **CLI:** `novel lint --scene <ref> --json` (add `--include-dialogue` to check dialogue too; `--no-vale` skips Vale)
- **MCP:** `lint_prose`

`novel` runs two complementary layers:
1. Native structural & statistical-fingerprint checks (filter verbs like *saw/felt/realized*, `-ly` dialogue tags, AI buzzwords/templates, surface Unicode/watermark anomalies, sentence/paragraph length burstiness CV, em-dash density, trailing participial clauses, repeated trigrams, and per-paragraph `fingerprint.hotspots`).
2. Embedded Vale styles (`NovelCraft/*` and `AITells/*`) when `vale` is on `PATH`.

## 2. Clean Surface Watermarks & Break Statistical Fingerprints
- **Automatic on save:** Every `novel` save path automatically strips invisible UTF-8/watermark characters (`U+200B`, `U+FEFF`, directional controls, Unicode tag blocks, stray variation selectors), normalizes anomalous spaces (`U+202F`, `U+00A0`, `U+2000`–`U+200A`) and non-breaking hyphens (`U+2011`), normalizes to Unicode NFC, and fixes context-aware Cyrillic/Greek/fullwidth homoglyphs while preserving literary punctuation (`—`, `–`, `…`, `“”‘’`) and emoji sequences.
- **For externally edited/imported files:** Run `novel clean --dry-run` then `novel clean` (creates a `pre-clean` snapshot before rewriting dirty files).
- **For statistical / stylometric fingerprints (`fingerprint.hotspots`):** Character sanitization alone cannot remove cryptographic token-distribution watermarks (SynthID-Text / Kirchenbauer green-lists) or uniform rhythm signatures. When `lint_prose` flags `medium`/`high` fingerprint hotspots:
  - Do **not** just swap isolated synonyms; perform genuine syntactic restructuring on flagged paragraphs.
  - Reorder clauses, vary sentence lengths (mix sharp beats with longer complex sentences), convert trailing participial clauses (`", sending..."`) into finite verbs, trim excessive em-dashes, and replace abstract clichés with scene-specific sensory detail.

## 3. Run the Deterministic Post-Draft Forensic Audit Gate
After per-scene `novel lint` and `novel stats --granularity scene --format json` (`get_granular_stats`), run the offline manuscript-wide forensic scanner instead of counting tells manually:
- **CLI:** `novel lint forensic --json` (add `--rule <id>` to drill into one metric, `--fail-on fail` for gate enforcement, or `--dump-rules` / `--rules <path>` for custom or non-English YAML rule packs)
- **MCP:** `forensic_lint`
- **Workflow reference:** `novel-prose-hygiene`'s [`references/forensic-audit-gate.md`](../novel-prose-hygiene/references/forensic-audit-gate.md)

Use the returned `metrics` cut budgets (`hitsToCeiling`, `hitsToTarget`), `why`/`guidance`, ranked `sceneHotspots`/`paragraphHotspots`, and `dossiers` (`openingsClosings`, `weather`, `ngrams`, `motifs`, `povHeadHops`, `timeline`) to target syntactic rewrites—then verify the remaining `semanticChecklist` items by judgment.
- Also check per-scene `SentenceLength.Burstiness`, `MATTR100` lexical variety, `EmDashesPer1k`, and `DialogueRatioPct`.

## 4. Propose or Apply Line Edits
- Under `comment-only` policy or review passes:
  - Attach exact quote + replacement via `add_comment` (`kind: line_edit`, `quote`, `suggestedReplacement`).
- When approved / in `autonomous` policy:
  - Apply via `apply_comment_suggestion` or `replace_passage` (both snapshot pre-edit versions and archive cut prose in `darlings.json`).
- Re-run `lint_prose` after applying edits to verify clean prose without introducing new tells.

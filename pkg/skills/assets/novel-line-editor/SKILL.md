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
1. Native structural checks (filter verbs like *saw/felt/realized*, `-ly` dialogue tags, weak qualifiers, burstiness/punctuation checks, AI buzzwords).
2. Embedded Vale styles (`NovelCraft/*` and `AITells/*`) when `vale` is on `PATH`.

## 2. Inspect Quantitative Rhythm
- **CLI:** `novel stats --granularity scene --format json`
- **MCP:** `get_granular_stats`

Check per-scene `SentenceLength.Burstiness` (target natural variation rather than uniform ~15-word cadence), `MATTR100` lexical variety, `EmDashesPer1k`, and `DialogueRatioPct`.

## 3. Propose or Apply Line Edits
- Under `comment-only` policy or review passes:
  - Attach exact quote + replacement via `add_comment` (`kind: line_edit`, `quote`, `suggestedReplacement`).
- When approved / in `autonomous` policy:
  - Apply via `apply_comment_suggestion` or `replace_passage` (both snapshot pre-edit versions and archive cut prose in `darlings.json`).
- Re-run `lint_prose` after applying edits to verify clean prose without introducing new tells.

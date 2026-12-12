---
name: novel-voice-study
description: Analyze reference manuscripts or author samples to extract quantitative stylometrics and persist a Story Bible Voice Profile rule card.
---

# Novel Voice Study — Stylometric Voice Profiling

## 1. Ingest a Reference Sample or Project
If analyzing an existing manuscript (`.epub` or `.md`):
- **CLI:** `novel import epub book.epub ./study-proj --derive-bible` or `novel import markdown draft.md ./study-proj`

## 2. Extract Baseline Voice Fingerprints
- **CLI:**
  - `novel stats --pos --granularity novel --json`
  - `novel stats --pos --granularity chapter --format csv --out chapter-voice.csv`
- **MCP:** `get_granular_stats`

Record key stylometric signatures:
- Sentence length average, median, standard deviation, burstiness (`stdev / avg`), and short/medium/long share (`<10w`, `10-24w`, `25+w`)
- Readability grade band (Flesch Reading Ease, Flesch-Kincaid Grade, Gunning Fog, SMOG)
- Lexical texture (`MATTR100`, `TTR`, contraction rate)
- POS texture (`POSProfile` via `--pos`: `NounPct`, `VerbPct`, `AdjPct`, `AdvPct`, `PronounPct`, `ModifierRatio`, `PassivePer1K`, `BeVerbPct`, `OpenerSyntaxPct`)
- Punctuation cadence per 1,000 words (`emDashesPer1k`, `semicolonsPer1k`, `exclamationsPer1k`, `questionsPer1k`, `ellipsesPer1k`)
- Dialogue share (`dialogueRatioPct`) and narrative pronoun balance

## 3. Persist the Voice Profile Card
Save the distilled profile as a Story Bible `rule` card injected into every `get_drafting_context` call (`injectInContext: true`):
- **MCP:** `upsert_note` with `type: "rule"`, `id: "voice-profile"`, `injectInContext: true`
- **CLI:** `novel note upsert --id voice-profile --type rule --title "Voice Profile" --body "..."`

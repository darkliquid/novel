# Deterministic Forensic Prose Audit Scanner (`novel lint forensic`) Design

**Date:** 2026-12-02  
**Status:** Draft for Review  
**Scope:** Replace the manual LLM counting rubric in `novel-prose-hygiene` (`references/forensic-audit-gate.md`) with a fast, offline, pure-Go, multi-language deterministic forensic linter exposed via `novel lint forensic` (CLI) and `forensic_lint` (MCP).

---

## 1. Overview & Goals

The Post-Draft Forensic Audit Gate currently lives as an LLM skill rubric (`pkg/skills/assets/novel-prose-hygiene/references/forensic-audit-gate.md`) asking an agent to manually audit 17 manuscript-wide per-10k quantitative ceilings and 5 qualitative structural checks. Relying on an LLM for quantitative scanning across an 80,000-word manuscript has three major weaknesses:

1. **Unreliable counting:** LLMs approximate rather than accurately count per-10k rates, n-gram frequencies, chapter length variance, and per-chapter weather distributions.
2. **Context cost & negative priming:** Loading large lists of clichés and mechanical patterns into agent context wastes tokens and risks priming the very tells being audited.
3. **No offline repeatability or CI gating:** Human editors working without an AI harness cannot run the gate locally or enforce deterministic pass/warn/fail checks.

This design moves the forensic gate into `novel`'s deterministic engine (`pkg/lint/forensic`) so it runs offline in milliseconds with `CGO_ENABLED=0`, returning structured, actionable revision guidance (`why`, `guidance`, exact cut budgets, ranked scene/paragraph hotspots, and structured dossiers) that both human editors and AI agents can consume directly.

### Goals
- Codify all **17 quantitative red-flag ceilings** with false-positive guards (stemming, irregular lemmas, stop-lists, dialogue-boundary scoping, and Story Bible `Gazetteer` disambiguation).
- Codify all **6 deterministic qualitative dossiers** (opening/closing line-up, weather monoculture map, top-30 content 2/3-gram spikes, motif/backstory recurrence tracker, POV head-hop heuristic, and timeline/date/age ledger + hygiene roll-up).
- Support **multi-language extensibility** from day one via declarative YAML rule packs, Unicode (`\p{L}`) tokenization, configurable quote pairs & abbreviations, and `github.com/blevesearch/snowballstem` (~20+ pure-Go Snowball stemmers).
- Ship an embedded default English pack (`en.yaml`) plus automatic project-local overrides and justified scene exemptions (`.novel/forensic.yaml`).
- Expose clean surfaces via **`novel lint forensic`** (CLI) and **`forensic_lint`** (read-only MCP tool), and update embedded skills/docs so agents consume the deterministic report and focus LLM judgment strictly on the remaining ~5 genuinely semantic checks.

### Non-Goals
- Interactive `novel studio` TUI views for forensic reports (deferred until CLI/MCP output is battle-tested).
- Full statistical/ML part-of-speech tagging or neural grammar checking (keep zero CGO, zero model weights, and cross-language YAML portability).
- Replacing `novel lint` (per-scene native + Vale linting) or `novel audit` (Story Bible & link integrity).

---

## 2. Architecture & Component Boundaries

All new code lives in a dedicated sub-package **`pkg/lint/forensic`**, leaving existing `pkg/lint` (`AnalyzeNative`, `FingerprintReport`, Vale) untouched and fast for per-scene and Studio linting.

### Dependencies
- Add **`github.com/blevesearch/snowballstem`** (pure-Go, zero CGO, zero transitive dependencies, officially generated Snowball stemmers across ~20+ languages).
- Reuse existing `gopkg.in/yaml.v3`, `pkg/core`, `pkg/storage`, `pkg/bible`, `pkg/linker`, and `pkg/lint`.

### New Files (`pkg/lint/forensic/`)
- **`doc.go`** — Package documentation.
- **`types.go`** — Rule-pack YAML structs (`RulePack`, `OverrideFile`, `SceneExemption`, `RuleDef`), scan options (`Options`), and output report structs (`Report`, `MetricResult`, `Hit`, `Hotspot`, `SceneHotspot`, `Dossiers`, `HygieneSummary`).
- **`stemmer.go`** — Pure-Go Snowball registry wrapping `github.com/blevesearch/snowballstem` language sub-packages (canonical names + ISO-639-1 aliases: `en`/`english`, `fr`/`french`, `de`/`german`, `es`/`spanish`, `it`/`italian`, `pt`/`portuguese`, `nl`/`dutch`, `sv`/`swedish`, `no`/`norwegian`, `da`/`danish`, `fi`/`finnish`, `ru`/`russian`, `ro`/`romanian`, `hu`/`hungarian`, `tr`/`turkish`, `ar`/`arabic`, `el`/`greek`, `id`/`indonesian`, `ca`/`catalan`, `eu`/`basque`, `ga`/`irish`, `lt`/`lithuanian`, `sr`/`serbian`, `ta`/`tamil`, `none`), paired with per-pack irregular lemma lookup (`clung → cling`, `spat → spit`, `sat → sit`).
- **`segment.go`** — Unicode-aware (`\p{L}`) word tokenizer, configurable quote-pair dialogue masker and dialogue-adjacency window mapper, and abbreviation-aware sentence splitter.
- **`rulepack.go`** — `const` declaration preceding `//go:embed rules/*.yaml` (preserving `//go:embed` under `racedetector` AST instrumentation), YAML loader, layered override merging, strict validation, and raw YAML dumper (`DumpPack`).
- **`rules/en.yaml`** — Embedded default English fiction forensic rule pack containing all 17 quantitative rules, weather lexicons, opener/closer templates, echo-crutch watchlists, interiority verbs, timeline patterns, quote pairs, abbreviations, stopwords, irregular lemmas, and `-ing`/`-ly` exception lists.
- **`scanner.go`** — Top-level entry points (`AnalyzeProject(proj, opts)` and `AnalyzeManuscript(input, pack, opts)` for pure unit testing), single-pass paragraph preparation (masked narrative, dialogue spans, tokens, Gazetteer character/entity mentions), rule dispatch, exemption accounting, cut-budget math, hotspot ranking, and gate verdict aggregation.
- **`metrics.go`** — Execution engines for `regex`, `lexicon` (stemmed/lemmatized + context guards), and `metric` (`short_fragments`, `chapter_length_cv`) rules, including Story Bible `Gazetteer` suppression for `passive_sat_props` and extra-tagging classification for `incidental_colour_fabric`.
- **`dossiers.go`** — Builders for the 6 qualitative dossiers (opening/closing line-up, weather monoculture map, top-30 content 2/3-gram spikes, motif/backstory recurrence tracker, POV head-hop heuristic, and timeline/date/age extraction ledger) plus hygiene roll-up integration (`storage.InspectTextAnomalies`, quote-style check, `linker.AuditManuscriptHygiene`).
- **`format.go`** — Concise terminal/Markdown scorecard renderer for CLI output (`FormatText`).

### Updated Files
- **`cmd/novel/commands/search_context_stats_lint.go`** — Register `lintForensicCmd` (`novel lint forensic`) as a subcommand of `lintCmd`.
- **`pkg/mcp/server.go`** — Register read-only MCP tool `forensic_lint` (`handleForensicLint`).
- **`pkg/skills/assets/novel-prose-hygiene/references/forensic-audit-gate.md`** — Replace the manual counting rubric with the `novel lint forensic` / `forensic_lint` workflow and concise semantic checklist.
- **`pkg/skills/assets/novel-line-editor/SKILL.md`**, **`novel-dev-editor/SKILL.md`**, **`novel-writer/SKILL.md`** — Point agents to `novel lint forensic` / `forensic_lint`.
- **`pkg/skills/skills_test.go`**, **`pkg/mcp/tools_test.go`**, **`cmd/novel/commands/cli_test.go`** — Update/add integration test coverage.
- **`README.md`**, **`docs/ARCHITECTURE.md`**, **`docs/index.html`** — Document `novel lint forensic` and `forensic_lint`.

---

## 3. Multi-Language Rule-Pack Schema & Layering

### 3.1 Resolution Precedence
Rule packs resolve in three layers (each layer validates before merging):
1. **Built-in language pack:** Selected by `--lang` / `opts.Lang` → else project override `extends` → else project `epub.language` base tag (e.g. `en-GB` → `en`) if an embedded pack exists → fallback `en`.
2. **Explicit custom pack (`--rules <path>` / `opts.RulesPath`):**
   - If `extends: ""`, acts as a standalone language pack (e.g., a complete `fr.yaml`).
   - If `extends: "<lang>"`, inherits the built-in pack and merges `overrides`, extra lexicons/patterns, and `exempt_scenes`.
3. **Auto-discovered project override (`<project>/.novel/forensic.yaml`):** Loaded automatically when present (unless `--rules` already points to it) to apply project-specific ceiling tweaks, `extra_motifs`, `extra_echo_phrases`, and `exempt_scenes`.

### 3.2 YAML Schema (`RulePack`)
```yaml
version: 1
language: en
stemmer: english               # snowballstem name or "none"
quote_pairs:
  - ["“", "”"]
  - ["\"", "\""]
abbreviations:
  - "Mr."
  - "Mrs."
  - "Ms."
  - "Dr."
  - "St."
  - "Prof."
  - "Sgt."
  - "Lt."
  - "Capt."
  - "Det."
  - "Insp."
  - "Jr."
  - "Sr."
  - "vs."
  - "etc."
  - "a.m."
  - "p.m."
  - "U.S."
  - "U.K."
stopwords: [a, an, and, are, as, at, be, by, for, from, had, has, have, he, her, his, i, in, is, it, of, on, or, she, that, the, their, them, they, this, to, was, were, with, you]
personal_pronouns: [i, he, she, we, they, you, who, someone, somebody, nobody, everyone]
irregular_lemmas:
  clung: cling
  spat: spit
  sat: sit
  said: say
  spoken: speak
  spoke: speak
  kept: keep
  held: hold
  felt: feel
  knew: know
  thought: think
  heard: hear
  saw: see
  seen: see

rules:
  - id: participial_tails
    name: "Trailing ', [verb]ing' clauses"
    category: syntax             # syntax | punctuation | dialogue | lexical | staging | structure
    scope: narrative             # narrative | full | dialogue | dialogue_adjacent | manuscript
    kind: regex                  # regex | lexicon | metric
    patterns:
      - ',\s+([\p{L}]{3,}ing)\b[^.!?\n]{0,80}[.!?…]'
    capture_word_group: 1        # optional capture group tested against exclude_words
    exclude_words: [during, including, regarding, concerning, morning, evening, ceiling, nothing, something, anything, everything, building, wedding, meeting, feeling, meaning, warning, lighting, railing, landing]
    # Optional fields used by lexicon/context-guarded rules:
    # terms: [...]               # stemmed/lemmatized wordlist (kind: lexicon)
    # exclude_patterns: [...]    # spans ignored before matching (e.g. clock times, "a flat", "to clean")
    # dialogue_window_tokens: 12 # max token distance from quote boundary (scope: dialogue_adjacent)
    # suppress_after_character: true # suppress match if preceded within 3 tokens by pronoun or Bible character
    # extra_context_pattern: '...'   # optional regex tagging nameless-extra context hits
    unit: per_10k                # per_10k | pct | cv_pct
    direction: max               # max | min | range
    ceiling: 75.0
    target: 60.0                 # for direction: range, use target_min / target_max + ceiling
    weight: 2                    # hotspot severity weight (1-3)
    why: "Frequent trailing participial clauses create a mechanical, breathless rhythm."
    guidance: "Rewrite trailing ', [verb]ing' tails as direct finite verbs or separate sentences rather than swapping synonyms."

dossiers:
  weather:
    wet_terms: [rain, drizzle, damp, mist, wet, soggy, puddle, downpour, sleet, overcast, shower, soaked, storm]
    dry_terms: [dry, sun, sunny, bright, clear, crisp, frost, frosty, warm, dust, dusty, blue, cloudless, indoor, indoors]
    warn_wet_chapter_share_pct: 50.0
    fail_wet_chapter_share_pct: 70.0
  openers:
    weather_atmosphere_terms: [rain, wind, sun, glare, fog, mist, frost, cloud, grey, gray, sky, smell, scent, odour, odor, air, damp, cold, heat, light, dawn, dusk, drizzle, shadow, morning, evening]
    thought_verbs: [thought, knew, wondered, remembered, felt, hated, wished, realized, realised, supposed, figured]
    max_weather_share_pct: 25.0
  closers:
    templates:
      - name: phone_ping
        pattern: '(?i)\b(?:phone|screen|mobile|handset)\b[^.!?\n]{0,60}\b(?:pinged|buzzed|vibrated|lit\s+up|chimed|flashed|rang)\b|\b(?:text|message|notification)\s+(?:came\s+through|arrived|popped\s+up|flashed)\b'
      - name: walk_off_dark
        pattern: '(?i)\b(?:hood|collar)\b[^.!?\n]{0,60}\b(?:walked|stepped|turned|headed|disappeared|vanished|slipped)\b|\b(?:walked|stepped|disappeared|vanished)\s+(?:off\s+)?into\s+the\s+(?:dark|night|rain|fog|mist|street|alley|shadows?)\b'
  echo_watchlist:
    - "stared at"
    - "let out a"
    - "both palms"
    - "clicked shut"
    - "chest heaving"
    - "voice cracked"
    - "hard enough to"
    - "for a beat"
    - "half a second"
    - "like smoke"
    - "razor-"
    - "didn't shout"
  pov_interiority_verbs: [thought, knew, realized, realised, wondered, felt, remembered, hoped, feared, sensed, wished, guessed, assumed, suspected]
  timeline_patterns:
    dates: '(?i)\b(?:(?:Monday|Tuesday|Wednesday|Thursday|Friday|Saturday|Sunday)|(?:Jan(?:uary)?|Feb(?:ruary)?|Mar(?:ch)?|Apr(?:il)?|May|Jun(?:e)?|Jul(?:y)?|Aug(?:ust)?|Sep(?:tember)?|Oct(?:ober)?|Nov(?:ember)?|Dec(?:ember)?)\s+\d{1,2}(?:st|nd|rd|th)?(?:,\s*\d{4})?|\b(?:19|20)\d{2}\b)'
    elapsed: '(?i)\b(?:(?:a|an|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|twenty|thirty|\d+)\s+(?:hours?|days?|weeks?|months?|years?)\s+(?:later|earlier|ago|back|before|after|on)|(?:the\s+)?(?:next|following|previous)\s+(?:morning|afternoon|evening|night|day|week|month))\b'
    ages: '(?i)\b(?:turned\s+(?:[a-z-]+|\d{1,3})|(?:[a-z-]+|\d{1,3})[\s-]years?[\s-]old|age\s+(?:of\s+)?\d{1,3}|in\s+(?:his|her|their)\s+(?:early|mid|late)?[\s-]?(?:twenties|thirties|forties|fifties|sixties|seventies|eighties))\b'

semantic_checklist:
  - "Character surprise continuity: verify no character acts surprised by a fact established in an earlier chapter."
  - "Institutional & jurisdiction realism: confirm police, legal, medical, and regulatory bodies hold real-world authority for the actions shown."
  - "Access & climax causality: verify revoked access stays revoked and climactic turns rely on human agency or earned ally setups."
  - "Antagonist nuance: check that institutional/corporate antagonists remain calm, polite, and right about at least one real constraint."
  - "Set-piece differentiation: ensure recurring action sequences add a new constraint, strip a safety net, or include a genuine protagonist failure."
```

### 3.3 Project Override & Scene Exemption Schema (`.novel/forensic.yaml`)
```yaml
extends: en
overrides:
  em_dashes:
    ceiling: 45
    target: 35
  incidental_colour_fabric:
    enabled: true
extra_motifs:
  - "brass key"
extra_echo_phrases:
  - "cold tea"
exempt_scenes:
  - scene: "12" # global scene number, chapter.scene ("3.2"), or scene ID
    rules: ["exact_telemetry", "crisp_mechanical_verbs"]
    reason: "Forensic crime-scene measurement beat"
```

---

## 4. Quantitative Rules, Disambiguation & Scoring

### 4.1 Complete Table of 17 Built-In English Rules

| # | Rule ID | Scope | Kind | Red-Flag Ceiling | Target Band | Disambiguation / False-Positive Guard |
| :-: | :--- | :--- | :--- | :---: | :---: | :--- |
| 1 | `participial_tails` | `narrative` | `regex` | `> 75 / 10k` | `≤ 60 / 10k` | Exclude non-participle `-ing` stop-list (`during`, `morning`, `ceiling`, `nothing`, `building`, `meeting`, etc.). |
| 2 | `mid_quote_choreography` | `full` | `regex` | `> 28 / 10k` | `≤ 22 / 10k` | Scans unmasked text for closing quote + attribution/action beat (`said, [verb]ing…`) + reopening quote in same paragraph. |
| 3 | `em_dashes` | `full` | `regex` | `> 40 / 10k` | `≤ 32 / 10k` | Matches `—` and `--`; matches `AnalyzeStylometrics` word-rate basis. |
| 4 | `narrative_colons` | `narrative` | `regex` | `> 18 / 10k` | `≤ 14 / 10k` | Excludes clock/split times (`\d{1,2}:\d{2}`), URL schemes (`https?:`), ratios (`\d+:\d+`), and line-start script/chat handles. |
| 5 | `speech_tag_adverbs` | `dialogue_adjacent` | `regex` | `> 2.0 / 10k` | `≤ 1.0 / 10k` | Speech verbs paired with `-ly` adverbs (minus `ly_exceptions`) or bare tone adjectives (`low`, `flat`, `dry`, `soft`, `quiet`, `cool`, `even`, `plain`). |
| 6 | `expressive_vocal_tags` | `dialogue_adjacent` | `lexicon` | `> 22 / 10k` | `≤ 16 / 10k` | Stemmed + irregular (`spat → spit`) vocal tags counted only within 12 tokens of a dialogue quote boundary in the paragraph (ignores *"the branch snapped"*). |
| 7 | `negative_parallelism` | `narrative` | `regex` | `> 2.5 / 10k` | `≤ 1.5 / 10k` | Combined `no X, no Y[,—] just/only`, `Not X[—–-] just Y`, `Not one / Not a single`, `not just/merely/only …, but`, `wasn't just …, it was`. |
| 8 | `short_fragments` | `narrative` | `metric` | `> 18%` of sents | `12–16%` | Abbreviation-aware sentence split on narrative prose (excludes standalone quoted dialogue replies). Reports top scenes by fragment %. |
| 9 | `subordination_crutches` | `narrative` | `regex` | `> 14 / 10k` | `≤ 10 / 10k` | Combined `without/before [verb]ing` (minus `-ing` stop-list) + `while [pronoun/det+noun/Name] [past-verb]`. |
| 10 | `gritty_monosyllables` | `narrative` | `lexicon` | `> 75 / 10k` | `≤ 60 / 10k` | 13 adjectives (`hard, sharp, cold, clean, thin, tight, dry, pale, flat, dull, raw, steady, neat` + comparatives/superlatives) with noun/verb guards (`a/the/my/his/her flat`, `to clean/dry`). |
| 11 | `crisp_mechanical_verbs` | `narrative` | `lexicon` (+ `patterns`) | `> 45 / 10k` | `≤ 35 / 10k` | Stemmed + irregular (`clung → cling`) mechanical verbs (`snap, crack, click, hiss, hum, cling, peel, slice, scrape, rattle, tap, brace, coil, whip`) plus `patterns` entry `\b(?:straight|clean)\s+(?:into|through|across|over|off|out|down|up|past|against|from|to)\b`. |
| 12 | `somatic_anatomy` | `narrative` | `lexicon` | `> 35 / 10k` | `≤ 28 / 10k` | Stemmed/singular+plural anatomy cluster (`rib, sternum, spine, collarbone, jaw, knuckle, throat, palm, shoulder`). |
| 13 | `exact_telemetry` | `narrative` | `regex` | `> 25 / 10k` | `≤ 18 / 10k` | Spelled/numeric quantities + distance/time/beat units (`two paces`, `twenty feet`, `half an inch`, `twenty minutes`), `twice`/`thrice`/`three times`, and routine prices (`£12.50`, `ten dollars`). |
| 14 | `passive_sat_props` | `narrative` | `regex` | `> 4.0 / 10k` | `≤ 2.5 / 10k` | `\bsat\s+(on|in|by|beside|behind|beneath|under|against|flush|bolted|fused|strapped|half-full|empty|quiet|dark)\b` — **suppressed** when preceded within 3 tokens by a personal pronoun or Story Bible `character` entity via `Gazetteer`. |
| 15 | `triadic_lists` | `narrative` | `regex` | `> 12 / 10k` | `≤ 9 / 10k` | Three-item parallel lists (`A, B, and C`) with bounded short item spans (1–5 words per item) excluding clause-level finite-verb boundaries. |
| 16 | `incidental_colour_fabric` | `narrative` | `lexicon` | `> 14 / 10k` | `≤ 10 / 10k` | `navy, olive, charcoal, slate, waxed, faded, tartan, mustard, burgundy, teal`. Tags hits as `extra_context: true` when appearing in sentences without named Story Bible cast or near indefinite extra nouns (`a man/woman/guard/clerk/stranger in…`). |
| 17 | `chapter_length_cv` | `manuscript` | `metric` | `< 10%` | `≥ 14%` | `stdev / mean × 100%` of chapter word counts (`direction: min`; `skipped` when `< 3` chapters). |

### 4.2 Normalization Basis & Cut Budgets
- **Word-count denominator:** Every `per_10k` rule normalizes over **non-exempt manuscript words** (`float64(hits) * 10000.0 / float64(max(1, nonExemptManuscriptWords))`) so rates match manuscript-wide per-10k benchmarks consistently across all 15 rate rules. Exempted scenes are removed from both numerator and denominator for the specific rules they exempt.
- **Cut budget calculation** (for `direction: max` rate rules):
  - `maxHitsAtCeiling = floor(ceiling * nonExemptWords / 10000.0)`
  - `maxHitsAtTarget = floor(target * nonExemptWords / 10000.0)`
  - `hitsToCeiling = max(0, hits - maxHitsAtCeiling)`
  - `hitsToTarget = max(0, hits - maxHitsAtTarget)`
  - For `short_fragments` (`pct`): converts excess percentage points into `sentencesToCombine` (`ceil((observedPct - ceiling) / 100 * totalNarrativeSentences)`).
  - For `chapter_length_cv` (`min`): reports shortest/longest chapter word counts, current CV %, and target spread guidance.

### 4.3 Gate Verdict & Ranked Hotspots
- **Per-rule status:**
  - `direction: max`: `observed > ceiling` → `fail`; `observed > target` → `warn`; else `pass`.
  - `direction: min`: `observed < ceiling` → `fail`; `observed < target` → `warn`; else `pass`.
  - `direction: range` (used by `short_fragments` with `ceiling: 18`, `target_min: 12`, `target_max: 16`): `observed > ceiling` → `fail`; `observed > target_max` → `warn`; `observed < target_min` → `pass` (low fragment share is not an AI-staccato failure, reported neutrally).
- **Qualitative gate triggers:**
  - Opening weather/atmosphere share `> 25%` (when `≥ 4` chapters) → elevates overall verdict to `fail` (matches Section 2.1).
  - Wet-weather chapter share `> 50%` (when `≥ 4` chapters) → elevates overall verdict to `warn` (or `fail` if `> 70%`).
  - Surface Unicode anomalies (`> 0`), mixed straight/curly quotes, or link/meta-leak hygiene errors (`unknown_link`, `raw_pipe`, `meta_leak` > 0) → elevates overall verdict to `fail` (matches Section 3 completion criterion).
- **Overall Verdict:** `skipped` (0 words) · `fail` (any `fail` metric or failing gate trigger) · `warn` (no `fail`, ≥1 `warn`) · `pass` (all passing).
- **Low-Sample Warning:** Attached when `wordCount < 1000` (`lowSampleWarning: true`) because per-10k projections amplify single hits on short excerpts.
- **Ranked Hotspots:**
  - **Scene hotspots:** Top `maxHotspots` scenes ranked by weighted fired-rule density per 1k words, reporting `chapterId`, `sceneNum`, `sceneTitle`, `wordCount`, `score`, `ruleCounts` map, and top paragraph excerpts.
  - **Paragraph hotspots:** Top `maxHotspots` paragraphs ranked by weighted rule hit score, reporting `chapterId`, `sceneNum`, `paragraphIndex`, `score`, `rules` fired, matched snippets, and a 120-rune excerpt.

---

## 5. The 6 Qualitative Dossiers

1. **Opening & Closing Line-Up (`dossiers.openingsClosings`):**
   - For each chapter: `chapterId`, `chapterIndex`, `chapterTitle`, `openingSentence`, `openingClass` (`dialogue` | `weather_atmosphere` | `thought` | `action_other`), `closingSentence`, `closingClass` (`phone_ping` | `walk_off_dark` | `other`).
   - Summary stats: `weatherOpeningPct`, `weatherExceedsLimit` (`> 25%` with `≥ 4` chapters), and `adjacentRepeats` (consecutive chapters sharing the same non-`other` opener or closer class).
2. **Weather Monoculture Map (`dossiers.weather`):**
   - Per chapter: `wetCount`, `dryCount`, `classification` (`wet` | `dry` | `mixed` | `none`), and `wetLeakCandidates` (when a chapter is predominantly dry/indoor with `1–2` stray wet-term hits, listing exact `(sceneNum, paraIdx, match, excerpt)`).
   - Summary: `wetChapterSharePct`, `dryContrastChapterSharePct`, `monocultureFlag`.
3. **Top-30 Content 2-Gram & 3-Gram Spikes (`dossiers.ngrams`):**
   - Tokenizes narrative prose, replaces Story Bible entity spans (via `Gazetteer`) with a sentinel boundary so character/location names never generate false n-grams, filters all-stopword grams, and returns `topBigrams` (up to 30) and `topTrigrams` (up to 30) with `phrase`, `count`, `chapterCount`, and sample locations (`≥ 3` occurrences).
   - Separate `echoWatchlistHits` list for explicit echoes from `dossiers.echo_watchlist` + `.novel/forensic.yaml` `extra_echo_phrases`, including counts and sample locations.
4. **Motif & Backstory Recurrence Tracker (`dossiers.motifs`):**
   - Tracks (a) Story Bible `object`, `rule`, `theme`, and `secret` cards via `Gazetteer`, (b) `extra_motifs` from `.novel/forensic.yaml`, and (c) automatically discovered recurring rare non-cast lemmas (content words with `len >= 4`, not in stopwords or cast/location names, appearing across `≥ 4` chapters, top 20 by chapter spread × mid-book concentration).
   - Reports per-motif `totalCount`, `chapterCount`, `midBookCount` (middle 50% of chapters), and `chapterCounts` breakdown so an editor sees middle-book over-explanation immediately.
5. **POV Head-Hop Heuristic (`dossiers.povHeadHops`):**
   - For each scene whose `SceneSheet.POV` is non-empty, resolves the POV character entity ID via `bible.ResolveNote`.
   - Scans narrative sentences for any *other* Story Bible `character` mention followed within 3 tokens by a verb in `dossiers.pov_interiority_verbs`, emitting `(chapterId, sceneNum, paraIdx, povCharacter, otherCharacter, verb, excerpt)`.
6. **Timeline / Date / Age Ledger + Hygiene Roll-Up (`dossiers.timeline` + `hygiene`):**
   - `dossiers.timeline`: Chronological list of extracted `date`, `elapsed`, and `age` mentions (`chapterId`, `sceneNum`, `paraIdx`, `kind`, `match`, `excerpt`), capped cleanly if huge (default up to 200 entries with `totalExtracted` count).
   - `hygiene`: Summarizes `surfaceAnomalies` (`storage.InspectTextAnomalies` across all chapters), `quoteStyle` (`curly` | `straight` | `mixed` | `none`), `linkIssues` (`linker.AuditManuscriptHygiene` count + breakdown by kind), and `orphanNotesCount`.

---

## 6. CLI, MCP & Skills Integration

### 6.1 CLI: `novel lint forensic`
Registered under `lintCmd` in [cmd/novel/commands/search_context_stats_lint.go](file:///home/darkliquid/Projects/novel-mcp/cmd/novel/commands/search_context_stats_lint.go):

```bash
novel lint forensic                             # Full manuscript scorecard + dossiers (text)
novel lint forensic --json                      # Full structured JSON report
novel lint forensic --rule participial_tails    # Inspect one or more rules with full hit list
novel lint forensic --lang en --rules ./fr.yaml # Run custom/non-English rule pack
novel lint forensic --fail-on fail              # Exit code 1 if verdict == fail (CI gate)
novel lint forensic --no-dossiers               # Quantitative scorecard + hotspots only
novel lint forensic --dump-rules                # Print active YAML rule pack to stdout
```

Flags:
- `--lang string` (default `""` — auto-detect from override / project `epub.language` / `en`)
- `--rules string` (default `""` — custom YAML file path)
- `--fail-on string` (`none` | `fail` | `warn`, default `none`)
- `--rule strings` (comma-separated or repeatable rule ID filter; expands `examples` up to 50 hits per filtered rule)
- `--no-dossiers bool` (default `false`)
- `--max-hotspots int` (default `15`)
- `--dump-rules bool` (default `false`; prints merged active YAML pack and exits `0` without scanning)

### 6.2 MCP Tool: `forensic_lint`
Registered as a read-only tool (`readOnlyAnnotations()`) in [pkg/mcp/server.go](file:///home/darkliquid/Projects/novel-mcp/pkg/mcp/server.go):

- **Input schema (`forensicLintIn`):**
  - `lang string` *(optional)*
  - `rulesPath string` *(optional)*
  - `includeDossiers *bool` *(optional, defaults to `true`)*
  - `maxHotspots int` *(optional, defaults to `15`)*
  - `ruleFilter []string` *(optional, filters metrics and expands match examples)*
- **Output:** `forensic.Report` JSON directly, including `semanticChecklist` so connected agents immediately know which ~5 judgment-only checks remain after fixing deterministic failures.

### 6.3 Skills & Documentation Updates
- **`novel-prose-hygiene/SKILL.md`:** Preserved as-is for Part I positive drafting defaults and pre-draft story locks.
- **`novel-prose-hygiene/references/forensic-audit-gate.md`:** Rewritten into a concise operational gate guide:
  1. Run `novel lint forensic --json` (`forensic_lint` MCP tool) — do not count patterns manually.
  2. Resolve every `fail` (and `warn`) metric by jumping to `hotspots`, respecting each metric's `guidance` and cut budget (syntactic restructuring, not synonym swaps), or recording a scene justification in `.novel/forensic.yaml`.
  3. Inspect `dossiers` (opener/closer table, weather leaks, top-30 n-grams, motif tracker, POV head-hop flags, timeline ledger).
  4. Run the remaining `semanticChecklist` manually (surprise continuity, institutional jurisdiction, revoked access, antagonist integrity, set-piece differentiation).
  5. Re-run `novel lint forensic --fail-on fail` until verdict is `pass` (or only justified `warn`s remain).
- **`novel-line-editor/SKILL.md`**, **`novel-dev-editor/SKILL.md`**, **`novel-writer/SKILL.md`:** Update command/tool references to `novel lint forensic` / `forensic_lint`.
- **`README.md`**, **`docs/ARCHITECTURE.md`**, **`docs/index.html`:** Document the new subcommand, MCP tool (updating read tool count 23 → 24), and multi-language YAML rule-pack extensibility.

---

## 7. Error Handling & Edge Cases

- **Rule-pack validation errors:** Invalid YAML syntax, unknown `extends` language, unknown `stemmer` identifier, invalid regex syntax, invalid `scope`/`kind`/`direction`, or missing `id` fail immediately with an error naming both file path and rule ID.
- **Invalid `--fail-on` value:** Rejected before scanning with an explicit error listing valid modes (`none`, `fail`, `warn`).
- **Unknown `--rule` ID:** Rejected before returning partial/misleading results, listing available rule IDs.
- **Empty or tiny manuscripts:**
  - `0` words → `verdict: "skipped"`, zero-safe denominators everywhere.
  - `< 1,000` words → scans normally and sets `lowSampleWarning: true`.
  - `< 3` chapters → `chapter_length_cv` marked `skipped`; opener/weather share gate failures require `≥ 4` chapters.
- **Missing Story Bible or SceneSheets:** `bible.LoadGraph` errors or empty graphs degrade cleanly (`Gazetteer == nil`); `passive_sat_props` falls back to pronoun suppression, `incidental_colour_fabric` still counts raw density, `ngrams` skips Bible masking, and `povHeadHops` skips scenes without a declared `POV`.
- **Lint & Race-Detector Compliance:** `CGO_ENABLED=0`, `const` declaration directly before `//go:embed`, zero mutable package globals under `pkg/lint/forensic`, shallow functions adhering to `.golangci.yml` (`funlen`, `gocognit`, `cyclop`, `mnd`, `golines`, `exhaustive`, `nonamedreturns`).

---

## 8. Testing & Verification Plan

1. **Rule-by-Rule Unit Tests (`pkg/lint/forensic/metrics_test.go`):**
   - Synthetic prose fixtures verifying positive detection, exact cut-budget math, AND negative false-positive guards for every one of the 17 rules:
     - `participial_tails`: catches `, tapping his pen.` and ignores `, during the meeting.` / `, morning light.`
     - `narrative_colons`: catches `He knew the truth: nothing remained.` and ignores `12:30`, `https://example.com`, `Alice: hello`.
     - `expressive_vocal_tags`: catches `"Stop," she snapped.` and ignores `The dry branch snapped in the wind.`
     - `passive_sat_props`: catches `The mug sat on the counter.` and suppresses `Mara sat on the bench.` (via Story Bible `Gazetteer`) and `He sat beside the door.` (via pronoun guard).
     - `gritty_monosyllables`: catches `sharp cold air` and ignores `a flat on Baker Street`, `to clean the floor`.
     - `short_fragments`: ignores `Mr. Smith arrived early.` (abbreviation guard) and standalone dialogue `"No."`.
     - `crisp_mechanical_verbs`: catches irregular `clung` via irregular lemma map and `straight into`.
2. **Multi-Language & Rule-Pack Layering Tests (`pkg/lint/forensic/rulepack_test.go`):**
   - Custom standalone French YAML rule pack exercising `stemmer: french`, `«…»` guillemet dialogue masking, French stopwords, and irregular lemma normalization.
   - `.novel/forensic.yaml` override merging (adjusted thresholds, `extra_motifs`, `exempt_scenes` excluded from failing count and surfaced in `exemptedHits`).
   - Validation failure tests (bad regex, unknown stemmer, unknown `extends`).
3. **Dossier Unit Tests (`pkg/lint/forensic/dossiers_test.go`):**
   - Opener/closer classification, `>25%` weather opener failure, adjacent repeat warnings.
   - Weather monoculture ratio and dry-chapter wet-leak extraction.
   - Top-30 content 2/3-grams with Story Bible character names excluded + echo watchlist hits.
   - Motif tracking across Bible cards, `extra_motifs`, and auto-discovered rare lemmas.
   - POV head-hop detection (flags non-POV character + interiority verb; ignores POV character and quoted dialogue).
   - Timeline/date/age extraction ledger and hygiene roll-up.
4. **CLI, MCP & Skills Integration Tests:**
   - CLI tests verifying `novel lint forensic`, `--json`, `--dump-rules`, `--rule`, `--no-dossiers`, and `--fail-on fail` exit behavior.
   - MCP tests in `pkg/mcp/tools_test.go` verifying `forensic_lint` read-only annotations, schema, and report payload.
   - Updated `pkg/skills/skills_test.go` verifying revised `forensic-audit-gate.md` reference content.
5. **Real-Manuscript Smoke Test & Full Quality Gate:**
   - Run `novel lint forensic` against local `test-novel/` (read-only; leave untracked) to verify real-world precision, speed, and report clarity.
   - Pass `mise run check` (`golangci-lint`, `govulncheck`, unit tests, and pure-Go `racedetector test ./...` with `CGO_ENABLED=0`) and `go build`.

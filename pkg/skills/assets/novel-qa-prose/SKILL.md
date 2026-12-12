---
name: novel-qa-prose
description: >-
  Run qualitative line-editing, style-drift and pastiche checks, and tiered
  AI-writing ("AI-ism") audits with never-inject guardrails on a `novel` project.
  Complements `novel-line-editor` and `novel-prose-hygiene` by layering qualitative
  craft and voice consistency on top of `novel lint` and `novel lint forensic`.
---

# Novel QA Prose — Qualitative Line Edit, Style Consistency & AI-Writing Audit

Elevate sentence-level craft, catch style/voice drift, and audit residual AI-writing patterns ("AI-isms") without sanding away the author's voice or injecting artificial drama.

## 1. Run Deterministic `novel` Linting First

Always run `novel`'s deterministic scanners before doing qualitative line review (see `novel-line-editor` and `novel-prose-hygiene` for full flags):
- **CLI:**
  - `novel overview --json` (verify `writePolicy`)
  - `novel edit-tools triage --view forensic` (failing/warning quantitative ceilings & top hotspots)
  - `novel lint --pos --scene <ref> --json` (dialogue-masked native + Vale checks, statistical fingerprint hotspots, plus pure-Go POS craft checks for syntactic `VBG`/`RB`/`IN` opener runs, tense drift, passive/progressive crutches, 3+ adjective stacks, and adverbial dialogue tags)
  - `novel edit-tools scan --pos-preset <passive|progressive|vbg-opener|adverb-tag>` (or `--pos <tag>` to locate exact syntactic hotspots across scenes)
  - `novel edit-tools triage --view stats --granularity chapter` (burstiness, MATTR, em-dashes/1k, voiceDriftZ)
  - `novel note list` (load the project's Voice Profile card from `novel-voice-study` and any `rule` cards defining style conventions)
  - Optional banned-name check: `novel names denylist check --scan-prose` (MCP: `denylist_check` with `scan_prose: true`) to catch overused AI-favorite proper nouns (e.g., *Vance*, *Mercer*, *Kael*) configured in global, setting, series, or book denylists alongside AI-ism tiers.
- **MCP:** `forensic_lint`, `lint_prose`, `get_granular_stats`, `list_notes`, `denylist_check`

Use deterministic output to jump straight to hotspots rather than counting tells by eye.

## 2. AI-Writing Audit (`detect` | `rewrite` | `edit`)

Load [`references/ai-writing-patterns.md`](./references/ai-writing-patterns.md) before running a full audit.

### Core Epistemic & Safety Rules
- **Signals, not proof:** Pattern density is statistical signal, never proof of authorship. Humans on autopilot produce the same shapes. Report the pattern, tier, and reason; let the author decide.
- **Modes & `writePolicy`:**
  - `detect` (default under `ask` and `comment-only`): Flag only, never rewrite. Output grouped P0/P1/P2 findings + assessment.
  - `rewrite` / `edit` (only under `autonomous` or explicit user request): Targeted minimal edits preserving already-human passages. Up to two editing passes.
- **Protected Content:** Never rewrite direct quotations, attributed passages, or in-world documents/tables; report findings inside protected regions without mutating them.
- **Fiction Carve-Outs:** Manufactured punchlines, staccato drama, fragments, anaphora, and deliberate repetition **pass** when they carry voice, comedy, or tension. Judge the *function*, not the shape.

### Severity Tiers
- **P0 — Credibility killers (`[CRITICAL]`):** Cutoff disclaimers, chatbot artifacts, unfilled placeholders (`[INSERT]`), vague attributions, significance inflation on routine events.
- **P1 — Obvious AI smell (`[MAJOR]`):** Tier 1A word violations, Tier 2 paragraph clusters (2+ in one paragraph), Tier 3 density spikes, sensory clichés (unearned ozone/copper/crackling air), binary escalation ("It wasn't just X. It was Y."), hollow closers, micro-expression fixation ("something shifted in their eyes"), synonym cycling, formulaic openings, hedge stacks.
- **P2 — Stylistic polish (`[MINOR]`):** Uniform sentence/paragraph length, copula avoidance, transition crutches, generic conclusions, over-reliance on em-dashes/ellipses.
- *(Note: Tier 1B words like `utilize` / `in order to` are clarity edits, **not** authorship signals — report them separately.)*

### Never-Inject Guardrails (Hard Rule on Any Rewrite)
A rewrite **fails** even if it clears every flag when it **adds**:
- Fabricated speaker perspective or invented specifics (unsupported numbers, names, dates, or mechanisms)
- Manufactured stakes ("now more than ever", "the stakes had never been higher")
- Forced contrarianism or performed candor ("let's be honest")
- Em-dash theatrics or staccato conversion (chopping normal sentences into fragment runs to fake rhythm)

**Subtract and sharpen; never invent.** Removal is half the job — over-polishing sands away idiosyncrasy and pushes human prose *toward* generic AI cadence.

## 3. Qualitative Line-Edit Craft Pass

Focus strictly on the sentence level (do not critique plot or macro structure):
1. **Sentence Architecture & Rhythm:** Mix long, flowing sentences with sharp, punchy ones. Flag 3+ consecutive sentences sharing the same length or opening word/structure (unless intentional anaphora).
2. **Sonic Texture (Euphony vs. Cacophony):** Read for sound. Flag accidental tongue-twisters, clunky consonant clusters, or unintended rhymes; match sonic texture to scene mood.
3. **Precision & Concreteness:** Replace abstract emotional assertions ("she felt profound grief") with physical, situational, or behavioural rendering; cut lazy adverbs patching weak verbs.
4. **Punctuation Restraint:** Flag em-dash crutches, melodramatic ellipses, and narrative exclamation points.

## 4. Style-Drift & Pastiche Enforcement

Compare prose in **500–1,000 word windows** against the project's Voice Profile / style rules (Story Bible notes) and the positive craft benchmarks in [`references/good-prose.md`](./references/good-prose.md).

Check: **Register**, **Sentence Shape**, **Diction**, **Figurative Language Density**, **Sensory Emphasis**, and **Good-Prose Qualities** (control of voice, varied cadence, precision, concreteness, subtext, restraint, compression).

- **Flag Style Drift** when a window deviates on 2+ dimensions simultaneously, a single dimension drifts across 3+ consecutive windows, or prose goes flat/metronomic.
- **Flag Pastiche** if prose imitates an influence *too* self-consciously rather than serving this book's own voice.
- **Respect Character Voice:** Variations confined to **dialogue or direct interior monologue** of a POV/speaking character are legitimate (log as pass-through). **Narration** does not get this exemption.
- **Correction Rule:** Drift accumulates forward — rewrite from the first drifting window forward, not backward.

## 5. Proposing & Applying Edits in `novel`

- Under `comment-only` (or review passes): attach exact `quote` + `suggestedReplacement` via:
  `novel comment add --scope scene --target <scene-id> --kind line_edit --body "[PROSE-<NNN>][P1] ..."` (or MCP `add_comment`).
- Under `autonomous` (when approved): apply via `novel comment apply`, `novel scene write` (with `expectedHash`), or `novel edit-tools replace --spec fixes.yaml --dry-run` (review every excerpt before applying).
- Re-run `novel edit-tools triage --view forensic` after edits to confirm ceilings improved without introducing new tells.

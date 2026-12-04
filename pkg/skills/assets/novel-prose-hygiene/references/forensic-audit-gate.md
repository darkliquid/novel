# Post-Draft Forensic Audit Gate

Run this workflow **only during post-draft revision and review** (never while drafting new scenes). Do **not** manually count frequencies or scan raw prose by eye—use `novel`'s offline deterministic forensic scanner so every ceiling, cut budget, hotspot, and dossier is exact.

## 1. Run the Deterministic Forensic Scanner

- **Compact Triage CLI (preferred to avoid parsing huge JSON blobs in scripts):**
  ```bash
  novel edit-tools triage --view forensic                            # Failing/warning cut budgets + top hotspots only
  novel edit-tools triage --view forensic --rule participial_tails   # Per-chapter hit counts + examples for one rule
  novel edit-tools triage --view forensic --section head-hops        # Single dossier: openings|weather|ngrams|motifs|head-hops|timeline
  novel edit-tools scan --check-punctuation --fail-on-match          # Catch spacing typos, stray Markdown, and broken quotes
  ```
- **Full CLI:**
  ```bash
  novel lint forensic --json                         # Full scorecard, cut budgets, hotspots, and 6 dossiers
  novel lint forensic --rule participial_tails       # Drill into one or more failing rules with expanded hits
  novel lint forensic --fail-on fail                 # CI / pre-publish gate (exits non-zero on verdict == fail)
  novel lint forensic --dump-rules                   # Export active YAML rule pack (to customize or translate)
  ```
- **MCP:** `forensic_lint` (optional args: `lang`, `rulesPath`, `includeDossiers`, `maxHotspots`, `ruleFilter`)

The scanner evaluates all **17 manuscript-wide quantitative ceilings** (trailing `, [verb]ing` tails, mid-quote action choreography, em-dashes, narrative colons, speech-tag adverbs/tone adjectives, dialogue-adjacent expressive vocal tags, negative parallelism, short fragments, subordination crutches, gritty monosyllables, crisp mechanical verbs, somatic anatomy, exact telemetry, Gazetteer-disambiguated passive `"sat"` prop staging, triadic lists, incidental colour/fabric tags, and chapter word-count CV) using pure-Go Snowball stemming, irregular lemma maps, and Story Bible disambiguation.

## 2. Work Down Failing & Warning Metrics

For each metric with `status: "fail"` or `"warn"`:
1. Read its `why`, `guidance`, and cut budget (`hitsToCeiling`, `hitsToTarget`).
2. Jump directly to the highest-density `sceneHotspots` and `paragraphHotspots` (or filter with `novel edit-tools triage --view forensic --rule <id>` / `ruleFilter`).
3. Perform genuine **syntactic restructuring** (reorder clauses, convert participial tails to finite verbs, vary sentence length, replace stock modifiers with concrete scene action) rather than isolated synonym swaps. If applying targeted exact-clause replacements across multiple chapters, use `novel edit-tools replace --spec fixes.yaml --dry-run` (with `expect_matches` guards) instead of ad-hoc scripts—and **never run blind global regex swaps** on prose, which corrupt surrounding syntax.
4. When a scene has an explicit artistic, sporting, or forensic justification for exceeding a ceiling, record an exemption in `<project>/.novel/forensic.yaml`:
   ```yaml
   extends: en
   exempt_scenes:
     - scene: "12"
       rules: ["exact_telemetry", "crisp_mechanical_verbs"]
       reason: "Forensic crime-scene measurement beat"
   ```

## 3. Review the 6 Deterministic Dossiers

Inspect `dossiers` emitted by `forensic_lint` / `novel lint forensic`:
1. **`openingsClosings`:** Review every chapter's opening and closing sentence side by side. Break any repeated closing template (`phone_ping`, `walk_off_dark`) and cut weather/atmosphere openings to `≤ 25%` of chapters.
2. **`weather`:** Verify deliberate dry/indoor contrast across at least half the manuscript and strip stray `leakCandidates` from predominantly dry chapters.
3. **`ngrams`:** Check `echoWatchlistHits` and top-30 Story-Bible-masked `topBigrams` / `topTrigrams` for accidental manuscript-wide echo crutches.
4. **`motifs`:** Inspect `bibleMotifs`, `customMotifs`, and recurring `autoLemmas` for mid-book over-explanation (`midBookCount`); trim routine middle-book reminders by 50–70%.
5. **`povHeadHops`:** Verify every flagged non-POV character interiority verb (`thought`, `knew`, `wondered`, etc.) and filter observations strictly through the active POV character.
6. **`timeline` & `hygiene`:** Scan the chronological `date` / `elapsed` / `age` extraction ledger for calendar arithmetic contradictions, and confirm `hygiene.passed == true` (zero surface anomalies via `novel clean`, consistent quote style, zero `unknown_link` / `raw_pipe` / `meta_leak` errors via `novel audit`).

## 4. Run the Remaining Semantic Checklist (Human / AI Judgment)

Finish with a targeted judgment pass on the items emitted in `report.semanticChecklist` that no deterministic scanner can prove alone:
- **Character surprise continuity:** verify no character acts surprised by a fact established earlier.
- **Institutional & jurisdiction realism:** confirm authorities hold real-world statutory power for the actions shown.
- **Access & climax causality:** verify revoked access stays revoked and climactic turns rely on human agency or earned ally setups.
- **Antagonist nuance:** keep institutional/corporate antagonists calm, polite, and right about at least one genuine constraint.
- **Set-piece differentiation:** ensure recurring action sequences add a new constraint, strip a safety net, or include a protagonist failure.

## 5. Completion Criterion

The forensic gate passes when `novel lint forensic --fail-on fail` returns `verdict: "pass"` (or only explicitly justified exemptions/warnings remain) and the `semanticChecklist` verifies clean across adjacent chapters.

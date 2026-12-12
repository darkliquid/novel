---
name: novel-dev-editor
description: Perform developmental editing, multi-granularity pacing audits, scene-to-scene trajectory checks, and continuity reviews.
---

# Novel Dev Editor — Structural & Continuity Review

## 1. Quantify Pacing Across All Granularities
Run multi-granularity telemetry before making structural diagnoses:
- **CLI:**
  - `novel edit-tools triage --view all` (compact forensic scorecard + grouped audit + aligned chapter stats table with words, dialogue%, burstiness, MATTR, em-dashes/1k, drift Z, and chapter CV%)
  - `novel edit-tools scan --word-counts --openings` (per-chapter word-count goal delta, CV%, and side-by-side chapter openings/closings)
  - `novel stats --pos --granularity all --json` (adds `POSProfile`: `ModRatio`, `Passive/1k`, `OpenerSyntaxPct`)
  - `novel stats --granularity scene --format csv --out scene-stats.csv`
  - `novel stats trajectory --pos --granularity scene --format csv --out scene-deltas.csv` (includes `ModifierRatioDelta`, `PassivePer1KDelta`)
  - `novel stats compare --pos --from latest --to working --granularity chapter`
  - `novel scene beats <scene-ref>` (zero-LLM deterministic SVO + Story Bible + verbatim dialogue beat extraction for fast pacing audits)
- **MCP:** `get_granular_stats`, `compare_stats`, `scene_beats`

Look for:
- **Quartile imbalances** (`QuartileSharePct`) and Act II bloat or rushed finales.
- **Chapter-length uniformity** (chapter word-count CV `< 10%`; target `≥ 14%` by pairing quiet fallout chapters with longer set pieces).
- **Polarity streaks** (`PolarityStreaks`, >= 3 consecutive identical scene polarities flattening tension).
- **Voice drift spikes** (`voiceDriftZ > 2.0`) between chapters/POV shifts.
- **Trajectory drops** (`wordCountDelta`, `dialogueDeltaPct`, `burstinessDelta`, plus `ModifierRatioDelta` and `PassivePer1KDelta` when `--pos` is enabled) where conflict slows down or prose grows passive/over-modified.

## 2. Audit Story Graph, Atmosphere & Plausibility Seams
- **CLI:** `novel edit-tools triage --view audit` (groups issues by `kind`, highlighting critical errors without drowning in `uncarded_noun`), `novel edit-tools scan --scope all --term <legacy-name>`, `novel audit`, `novel setting check --scan-prose` & `novel setting audit-dossier` (when linked to shared settings), `novel lint forensic --json`, `novel outline audit <framework>`, `novel viz setups`, `novel viz matrix`
- **Batch scene-sheet updates:** `novel edit-tools patch-sheets --spec sheets.yaml --dry-run` (or `--scene 1-5 --add-cast <id> --synopsis-append "..."`) to keep `scenes/*.json` in sync after structural revisions without hand-editing JSON.
- **MCP:** `audit_project`, `setting_check`, `setting_audit_dossier`, `forensic_lint`, `visualize_graph`

Flag:
- Unpaid setups (`setup_payoff` edges lacking payoff scenes) and orphan Bible cards with zero edges
- Recurring capitalized proper nouns missing a Story Bible card, stale legacy names across notes/edges/scenes, or cross-book setting/geography/canon drift (`setting_check` and `setting_audit_dossier`)
- Secret/meta-card leaks before their reveal scene, or characters surprised by facts already established earlier
- **Calendar, era & access seams:** elapsed-week/age math drift, legacy tech/statute anachronisms, weekday-vs-Sunday transit contradictions, jurisdiction mismatches, revoked-access climax holes, and unattended automated triggers
- **Structural repetition:** inspect `forensic_lint` dossiers (`openingsClosings` >25% weather/glare openers & repeated closing templates, `weather` monoculture, `motifs` mid-book over-explanation, `povHeadHops`, `timeline` ledger), plus verify action set pieces add new constraints/failures and antagonists stay nuanced (see `novel-prose-hygiene` `references/forensic-audit-gate.md`)

## 3. File Actionable Developmental Feedback
Anchor todos and structural questions cleanly without altering prose under `comment-only` policy:
- **CLI:** `novel comment add --scope scene --target <scene-id> --kind pacing --body "..."`
- **MCP:** `add_comment` (`scope`: `book | act | chapter | scene | paragraph | sentence | span | note`).

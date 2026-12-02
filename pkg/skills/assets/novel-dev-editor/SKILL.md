---
name: novel-dev-editor
description: Perform developmental editing, multi-granularity pacing audits, scene-to-scene trajectory checks, and continuity reviews.
---

# Novel Dev Editor — Structural & Continuity Review

## 1. Quantify Pacing Across All Granularities
Run multi-granularity telemetry before making structural diagnoses:
- **CLI:**
  - `novel stats --granularity all --json`
  - `novel stats --granularity scene --format csv --out scene-stats.csv`
  - `novel stats trajectory --granularity scene --format csv --out scene-deltas.csv`
  - `novel stats compare --from latest --to working --granularity chapter`
- **MCP:** `get_granular_stats`, `compare_stats`

Look for:
- **Quartile imbalances** (`QuartileSharePct`) and Act II bloat or rushed finales.
- **Chapter-length uniformity** (chapter word-count CV `< 10%`; target `≥ 14%` by pairing quiet fallout chapters with longer set pieces).
- **Polarity streaks** (`PolarityStreaks`, >= 3 consecutive identical scene polarities flattening tension).
- **Voice drift spikes** (`voiceDriftZ > 2.0`) between chapters/POV shifts.
- **Trajectory drops** (`wordCountDelta`, `dialogueDeltaPct`, `burstinessDelta`) where conflict slows down.

## 2. Audit Story Graph, Atmosphere & Plausibility Seams
- **CLI:** `novel audit`, `novel lint forensic --json`, `novel outline audit <framework>`, `novel viz setups`, `novel viz matrix`
- **MCP:** `audit_project`, `forensic_lint`, `visualize_graph`

Flag:
- Unpaid setups (`setup_payoff` edges lacking payoff scenes) and orphan Bible cards with zero edges
- Recurring capitalized proper nouns missing a Story Bible card, or stale legacy names across notes/edges/scenes
- Secret/meta-card leaks before their reveal scene, or characters surprised by facts already established earlier
- **Calendar, era & access seams:** elapsed-week/age math drift, legacy tech/statute anachronisms, weekday-vs-Sunday transit contradictions, jurisdiction mismatches, revoked-access climax holes, and unattended automated triggers
- **Structural repetition:** inspect `forensic_lint` dossiers (`openingsClosings` >25% weather/glare openers & repeated closing templates, `weather` monoculture, `motifs` mid-book over-explanation, `povHeadHops`, `timeline` ledger), plus verify action set pieces add new constraints/failures and antagonists stay nuanced (see `novel-prose-hygiene` `references/forensic-audit-gate.md`)

## 3. File Actionable Developmental Feedback
Anchor todos and structural questions cleanly without altering prose under `comment-only` policy:
- **CLI:** `novel comment add --scope scene --target <scene-id> --kind pacing --body "..."`
- **MCP:** `add_comment` (`scope`: `book | act | chapter | scene | paragraph | sentence | span | note`).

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
- **Polarity streaks** (`PolarityStreaks`, >= 3 consecutive identical scene polarities flattening tension).
- **Voice drift spikes** (`voiceDriftZ > 2.0`) between chapters/POV shifts.
- **Trajectory drops** (`wordCountDelta`, `dialogueDeltaPct`, `burstinessDelta`) where conflict slows down.

## 2. Audit Story Graph & Continuity
- **CLI:** `novel audit`, `novel outline audit <framework>`, `novel viz setups`, `novel viz matrix`
- **MCP:** `audit_project`, `visualize_graph`

Flag:
- Unpaid setups (`setup_payoff` edges lacking payoff scenes)
- Orphan Bible cards with zero edges
- Recurring capitalized proper nouns missing a Story Bible card
- Secret/meta-card leaks before their reveal scene

## 3. File Actionable Developmental Feedback
Anchor todos and structural questions cleanly without altering prose under `comment-only` policy:
- **CLI:** `novel comment add --scope scene --target <scene-id> --kind pacing --body "..."`
- **MCP:** `add_comment` (`scope`: `book | act | chapter | scene | paragraph | sentence | span | note`).

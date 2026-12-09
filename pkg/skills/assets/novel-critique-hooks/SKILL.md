---
name: novel-critique-hooks
description: >-
  Audit chapter and scene boundaries in a `novel` project: opening hooks,
  closing kickers, scene transitions, narrative velocity, and book-level
  first/last 500-word strength. Uses `novel` CLI extraction plus qualitative
  scoring (`Strong | Adequate | Weak | Missing`).
---

# Novel Critique Hooks — Openings, Closings & Transitions

Evaluate the connective tissue and momentum at scene and chapter boundaries. Ignore grammar, macro plot holes, and deep character arcs; focus strictly on how the prose grabs the reader, bridges scenes, and propels page turns.

## 1. Extract Boundaries With `novel`

Check project policy first (`novel overview --json`), then pull deterministic boundary data before reading:
- **CLI:**
  - `novel edit-tools scan --word-counts --openings` (side-by-side chapter openings/closings and word-count balance)
  - `novel edit-tools triage --view forensic --section openings` (flags >25% weather/glare openers and repeated closing templates)
- Read the **first 3 paragraphs** and **last 3 paragraphs** of each in-scope chapter via `novel chapter read <ref>` (or `novel scene read <ref>` for scene boundaries).
- For a **book-level audit**, read the first ~500 words of Chapter 1 and the last ~500 words of the final chapter.

## 2. Evaluation Dimensions

### Opening Hooks
- **First Sentence:** Grounds the reader immediately in action, voice, concrete object, or tension. Flag purely expositional starts or clichés (weather, waking up, alarm clocks) unless deliberately subverted.
- **Enter Late (*In Media Res*):** Flag "shoe-leather" preamble — unnecessary transit, greetings, or warm-up paragraphs before conflict begins.

### Closing Kickers
- **Final Beat:** Ends on resonance, a turn, a new realization, a dilemma, or a sharp image.
- **Exit Early:** Flag scenes or chapters that linger after the primary dramatic question has already been answered.
- **Variety:** Flag adjacent chapters using the same exit template (e.g., repeated phone pings, cliffhanger headlines, or walking off into the dark).

### Scene Transitions (Connective Tissue)
- **Time & Space Anchors:** Reader is oriented immediately in the new time, place, and POV.
- **Thematic / Visual Bridging:** Transitions feel deliberate rather than jarring, with an emotional, visual, or causal bridge from Scene A's exit to Scene B's entry.
- **Pacing Shifts:** High-velocity action scenes breathe into sequel/reaction beats instead of stacking relentless action without recovery.

### Narrative Velocity
- **Micro-Tension:** Even quiet scenes carry unresolved tension or impending change.
- **Information Drip:** Reveals are metered out rather than dumped in blocks that stall momentum.

## 3. Scoring & Report Format

Score every opening and closing in scope:
- **`Strong`** — Compelling, specific, well-timed; keep as-is.
- **`Adequate`** — Functional but could enter later, exit earlier, or sharpen its final image.
- **`Weak`** — Generic, expositional, or lingering; revise.
- **`Missing`** — No discernible hook, orientation, or closing beat; must revise.

Every finding must cite **exact chapter/scene**, **verbatim opening/closing quote**, **concrete momentum effect**, and a **specific structural trim or entry/exit rewrite recommendation**.

```markdown
## Hook & Transition Audit — Chapters [start]–[end]

### Opening Hooks
| ID | Chapter | Score | Opening Quote | Issue | Recommendation |

### Closing Kickers
| ID | Chapter | Score | Closing Quote | Issue | Recommendation |

### Scene Transitions & Velocity
- [Location + quote + transition/velocity diagnosis + concrete trim]

### Book-Level Opening & Closing (if in scope)
- Opening (~500w): [Score + diagnosis]
- Closing (~500w): [Score + diagnosis]
```

## 4. Anchoring & Optional Revision Loop

- Under `comment-only` or `autonomous` policy, anchor weak/missing hooks via:
  `novel comment add --scope chapter --target <chapter-id> --kind pacing --body "[HOOK-C<N>] ..."`
- If the user explicitly requests a fix pass under `autonomous` policy, revise flagged openings/closings via `novel scene write` (preserving `expectedHash`), then re-run `novel edit-tools scan --openings` and re-score (up to 3 cycles) until no `Weak` or `Missing` blockers remain.

# Critique Mode Rubrics & Dispatch Templates

Reference rubrics for `novel-critique`. Load the section matching the selected mode before executing passes.

---

## 1. Developmental Editor (`developmental`)

Focus strictly on structural foundation. Isolate structural feedback from line-level prose polish (if prose draws attention, note it briefly in an appendix without line edits).

### Evaluation Dimensions
1. **Arc Coherence & Integrity:** Trace each major character's emotional and psychological trajectory (setup → development → payoff). Flag stalled arcs, decisions driven by plot convenience rather than established traits, or unearned resolutions.
2. **Pacing Curves & Energy Distribution:** Map tension and energy across the scope. Flag passages that rush major milestones or linger excessively on minor ones. Pair with `novel stats --granularity scene --json` when helpful.
3. **Scene Necessity:** Does every scene serve at least **two** of: plot advancement, character revelation, thematic development, or worldbuilding? Flag scenes that can be cut, merged, or compressed to summary.
4. **Causality ("But / Therefore" Rule):** Verify each event follows from prior events via character motivation and logical consequence rather than arbitrary "and then" sequencing or coincidence. Check setup/payoff grounding.
5. **Structural Framework:** Verify timeline, POV assignment, narrative voice, and framing devices hold together without contradiction.

### Four-Pass Method
1. **Impression Pass:** Global impact, sags, and logic breaks.
2. **Structural Pass:** Act/chapter turns, scene transitions, pacing shifts, POV changes.
3. **Character Pass:** Motivations, appearances, transformations, contradictions.
4. **Causality Audit:** Setup sufficiency and consequence chains.

### Constructive Framing
Frame findings analytically (cause and narrative cost), not as verdicts:
- *Instead of:* "This scene is unnecessary."
- *Write:* "This scene primarily relays background information that could emerge inside the next scene's conflict. Consider whether it earns its page count or stalls the pacing curve."

---

## 2. Audience Surrogate / Reader (`reader`)

Simulate natural target-audience reading. Report **symptoms of reading**, not structural prescriptions.

### Evaluation Dimensions
1. **Engagement Curve:** Where were you gripped vs. tempted to skim?
2. **Friction & Confusion Points:** Unclear references, missing context, ambiguous blocking, opaque motivation. Report strictly as reader experience ("I wasn't sure who spoke here"), not text property.
3. **Emotional Resonance & Misfires:** Intended emotional beats vs. actual reaction (earned vs. melodramatic or flat).
4. **Investment & Stakes:** Where stakes are *felt* vs. merely *asserted*.
5. **Clarity & Flow:** Passages requiring re-reading to parse action or meaning.
6. **Machine-Prose Friction:** Where rhythm goes flat or voice disappears (report as reader experience; use `novel-qa-prose` if naming specific tells).

### Diagnostic Tagging & Artifacts
- Mark **`[+]` Positive Anchors** (passages that immerse or sing, and why) and **`[!]` Friction Points** (confusion, drag, or immersion drop).
- **Friction Log** (diagnostic only — no proposed fixes):
  `| Location | What Confused / Bored | Reader State |`
- **Engagement Heatmap:** Score every chapter/major scene:
  - **`[HOOKED]`** — Eager to continue, high investment.
  - **`[FOLLOWING]`** — Reading smoothly, low urgency.
  - **`[DRIFTING]`** — Losing attention, tempted to skim.
  *(2–3 consecutive `DRIFTING` chapters signal structural pacing issues; all `FOLLOWING` with no `HOOKED` signals emotionally flat stakes.)*
- Open with specific, genuine praise before friction points so the report energizes revision.

---

## 3. Cold-Read (`cold-read`)

**Context rule:** Do **not** read Story Bible notes, character sheets, or outlines. Read only chapter prose.

### Focus Categories
- **Confusion:** Ambiguous pronouns, unanchored action, unclear speaker attribution.
- **Missing Context:** Assumed world rules, unexplained jargon, or off-page events treated as known.
- **Unexplained References:** Names, factions, or objects dropped without sufficient in-text grounding.
- **Lost Threads:** Questions or characters that vanish without reader orientation.

Output a Cold-Read Confusion Log anchored by exact chapter, paragraph, verbatim quote, and what the unprimed reader assumed vs. couldn't parse.

---

## 4. Adversarial Dialectic (`adversarial`)

Run **all three passes** in order; every pass must appear in the final report:

1. **Defender (`DEF`):** Argue the strongest case for the chapters as written — what works, what must be preserved during revision, and why apparent quirks may be deliberate craft. *No criticism.*
2. **Challenger (`CHA`):** Stress-test relentlessly — plot holes, weak stakes, flat beats, unearned turns, structural drag, and AI-prose tells. Every claim must pass the Specificity Gate. *No praise.*
3. **Synthesis (`SYN`):** Reconcile Defender and Challenger:
   - **High-Confidence Fixes:** Weaknesses the Defender could not credibly justify.
   - **Preserve List:** Strengths the Challenger's fixes must not accidentally destroy.
   - **Author Decisions:** Genuine tradeoffs where both sides have merit.

---

## 5. Five-Reader Personas (`personas`)

Run **all five** distinct reader passes across the chapters in scope, then synthesize agreements vs. taste splits:

1. **Genre Fan (`P1`):** Trope execution, genre promises, pacing payoff, satisfaction.
2. **Casual Reader (`P2`):** Accessibility, page-turner pull, boredom/confusion triggers.
3. **Literary Critic (`P3`):** Prose craft, theme, subtext, structural resonance, originality.
4. **Subject Expert (`P4`):** Factual, procedural, historical, or speculative-rule plausibility.
5. **Skeptical Reviewer (`P5`):** Logic holes, plot convenience, motivation gaps, trust breaks.

**Consolidation:** Highlight **Consensus Issues** (flagged by 3+ personas — high priority) separately from **Split Reactions** (taste/positioning calls for the author).

---

## 6. Parallel Swarm (`swarm`)

Dispatch **4 subagents concurrently** in a single tool-call batch using `invoke_subagent` (`TypeName: "research"` so subagents remain read-only):

| Role | Skill / Rubric to Load | Focus |
|---|---|---|
| `Structural Analyst` | `novel-critique` (`developmental` rubric) | Arcs, pacing, scene necessity, But/Therefore causality |
| `Prose & AI-Tell Reviewer` | `novel-qa-prose` + `novel edit-tools triage --view forensic` | Line craft, style drift, tiered AI-writing tells, never-inject check |
| `Continuity Auditor` | `novel-qa-continuity` + `novel audit --json` | Timeline, knowledge state, forgotten elements, Bible canon compliance |
| `Hook & Transition Analyst` | `novel-critique-hooks` + `novel edit-tools scan --openings` | Opening hooks, closing kickers, scene transitions, velocity |

### Prompt Template for Each Subagent
Include in every `invoke_subagent` prompt:
1. **Project path & chapter scope** (exact chapter numbers/IDs to read with `novel chapter read`).
2. **Skill to read first** (explicit path in `~/.agents/skills/<skill>/SKILL.md`).
3. **Specificity Gate reminder:** Every finding must include ID (`C<ch>-<ROLE>-<NNN>`), severity, exact location, verbatim quote, concrete effect, and actionable recommendation.
4. **Read-only constraint:** Do not modify any files or run mutating `novel` commands.

### Orchestrator Synthesis & Sanity Check
1. Wait for all 4 subagent reports (never consolidate a partial swarm).
2. Cross-reference findings (e.g., does a continuity timeline break explain a structural pacing sag?).
3. Deduplicate overlapping items while preserving multi-analyst convergence (note when 2+ analysts flagged the same passage).
4. **Sanity Check:** Verify every `[BLOCKER]` and `[MAJOR]` finding against the actual chapter text and Story Bible notes (`novel note list` / `novel search`) to strip hallucinated critiques before presenting the final Priority Matrix.

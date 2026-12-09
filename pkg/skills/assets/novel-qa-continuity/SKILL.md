---
name: novel-qa-continuity
description: >-
  Run deep cross-chapter continuity, epistemic knowledge-state, forgotten-elements,
  cognitive-load, and reader-promise audits on a `novel` project. Layers semantic
  continuity QA on top of `novel audit`, `novel viz`, and `novel edit-tools triage`.
---

# Novel QA Continuity — Continuity, Knowledge State & Forgotten Elements

Stress-test a `novel` manuscript against itself and its Story Bible canon to catch timeline paradoxes, epistemic leaks, dropped threads, forgotten characters/objects, overloaded chapters, and broken reader promises.

## 1. Run Deterministic `novel` Checks First

Never count links, timelines, or setups manually before running `novel`'s built-in deterministic scanners:
- **CLI:**
  - `novel overview --json` (check `writePolicy`, chapters, series `sharedBibleRoot`)
  - `novel edit-tools triage --view audit` (grouped link, uncarded noun, and meta-leak audit)
  - `novel audit --json` (full Story Bible & entity hygiene audit)
  - `novel edit-tools triage --view forensic --section timeline` (chronological date/elapsed/age extraction ledger)
  - `novel edit-tools triage --view forensic --section head-hops` (POV interiority boundary checks)
  - `novel viz setups` and `novel viz matrix` (setup/payoff chains and entity presence matrix)
  - `novel outline audit` (if an outline framework is active)
- **MCP:** `project_overview`, `audit_project`, `forensic_lint`, `visualize_graph`

Load canon via `novel note list` / `novel note get <id>` / `novel search` (and `novel series` if part of a multi-book series).

**Canon Doctrine:** Story Bible notes and outlines are the source of truth. Flag draft contradictions as chapter issues; never silently rewrite Story Bible canon without explicit user approval.

## 2. Five Semantic Continuity Axes

Read in-scope chapters sequentially (`novel chapter read <ref>`) and audit:

1. **Chronological & Timeline Integrity:** Extract dates, weekdays, seasons, ages, travel durations, and elapsed-time phrases ("three days later"). Verify monotonic progression and calendar arithmetic.
2. **Epistemic Consistency (Knowledge State):** Track what each POV and major character knows at each chapter boundary. Flag characters acting on facts they have not yet learned, or acting surprised by facts already established earlier.
3. **Causal & Setup/Payoff Integrity:** Verify every major payoff has earlier setup and every prominent Chekhov's gun progresses toward development/payoff.
4. **Behavioral & Voice Consistency:** Cross-reference character decisions, skills, physical traits, and speech register against their Story Bible cards. Flag abrupt behavioral contradictions lacking narrative catalyst.
5. **World-Rule Compliance:** Check every invocation of magic, technology, geography, institutions, or social law against established Story Bible rules. Flag rules bent solely for plot convenience.

## 3. Forgotten Elements Scan

Track narrative elements through four lifecycle stages: **Setup → Chekhov's Gun → Development → Payoff**. An element is forgotten if it stalls after Setup or Chekhov's Gun.

Check four failure patterns:
- **Disappearing Characters:** Named characters appearing in 3+ consecutive chapters who then vanish for 5+ chapters without explanation (verify with `novel viz matrix`).
- **Unanswered Narrative Questions:** Explicit or implicit questions raised by characters, narration, or dramatic stakes without an answer or deliberate non-answer.
- **Items & MacGuffins:** Conspicuously described, named, or carried physical objects that never pay off.
- **Abandoned Subplots:** Divergent threads that neither resolve nor close explicitly.

Suggest one of four **Recovery Strategies** for each forgotten element:
- **Weave back in** (give it a role in an upcoming scene)
- **Cut explicitly** (show the thread ending, lost, or abandoned on-page)
- **Elevate to payoff** (make it central to a later turn)
- **Track as intentional** (record as a long-burn or series setup in a Story Bible note / `setup_payoff` link)

## 4. Deep Structural QA Ledgers

For full-manuscript or pre-publish QA, consult [`references/structural-audits.md`](./references/structural-audits.md) to run:
- **Knowledge State Matrix** (character vs. reader knowledge & dramatic irony map)
- **Question / Answer Accounting Ledger**
- **Cognitive Load Audit** (flagging chapters exceeding >7 named characters, >5 active threads, or >3 simultaneous open questions)
- **Reader Promise Keeping Audit** (genre, tone, structural, thematic, mystery, romantic, and content promises)

## 5. Severity & False-Positive Awareness

Tag every finding with chapter/scene location, verbatim quote evidence, and severity:
- **`[CRITICAL]`** — Impossible timeline paradox, dead character reappearing, or canon-shattering contradiction (blocking).
- **`[MAJOR]`** — Contradicts established Bible canon, broken main-plot causality, or forgotten POV character / Chekhov's gun.
- **`[MINOR]`** — Small physical/time-of-day mismatch or minor dropped thread fixable with a surgical edit.
- **`[ORPHAN THREAD]`** — Setup, character, or question that vanishes without resolution.
- **`[SUSPECT]`** — Ambiguous or potentially intentional deviation (unreliable narrator, deliberate deception, time jump, hidden world-rule exception). Never declare an intentional device a hard error without checking canon.

## 6. Anchor Findings in `novel`

Under `comment-only` or `autonomous` policy (when requested), file continuity items via:
- **CLI:** `novel comment add --scope scene --target <scene-id> --kind continuity --body "[CONT-<NNN>][SEVERITY] ..."`
- **MCP:** `add_comment`

---
name: novel-critique
description: >-
  Orchestrate structured, multi-lens novel critiques on a `novel` project:
  developmental (structural/alpha), reader experience (beta), cold-read
  (zero-context), adversarial dialectic (defender/challenger/synthesis),
  5-reader personas, comprehensive, or parallel multi-agent swarm via
  `invoke_subagent`. Enforces a strict Specificity Gate and `novel` write policies.
---

# Novel Critique — Multi-Mode Critique Orchestrator

Run structured external-reader critique passes against chapters, ranges, or a full manuscript in a `novel` repository. Critique evaluates the work as a reader or editor; it is distinct from self-editing and never mutates prose without explicit authorization.

## 1. Check Project State & Policy First

Always inspect the project before starting:
- **CLI:** `novel overview --json`
- **MCP:** `project_overview`

Respect `writePolicy`:
- `ask`: Read-only. Present the structured critique report directly.
- `comment-only`: May anchor findings as editorial comments (`novel comment add` / `add_comment`), never rewrite prose.
- `autonomous`: May anchor comments; only revise prose if the user explicitly asks to move from critique to revision.

## 2. Select Scope & Critique Mode

Choose scope: single chapter, chapter range (e.g., `3-8`), or batch (default up to 6 chapters per batch; reduce chapter count rather than skipping required passes).

| Mode | Required Passes (All Mandatory) | Best For |
|---|---|---|
| `developmental` | Developmental Editor (structural/alpha) | Early drafts, plot logic, arcs, pacing, scene necessity |
| `reader` | Audience Surrogate (experience/beta) | Near-complete drafts, engagement, confusion, emotional resonance |
| `cold-read` | Zero-context reader (no Bible/outline loaded) | Catching author-knowledge blind spots and missing grounding |
| `adversarial` | Defender → Challenger → Synthesis | Stress-testing before major revision; surfacing blind spots |
| `personas` | Genre Fan, Casual Reader, Literary Critic, Subject Expert, Skeptical Reviewer | Multi-perspective reception; separating consensus defects from taste |
| `swarm` | 4 parallel analysts via `invoke_subagent`: Structural, Prose/AI-Tell, Continuity, Hooks & Transitions | High-value chapters or pre-revision deep dives |
| `comprehensive` | `developmental` + `reader` (+ `cultural`/`domain` via `novel-critique-perspectives` when applicable) | Default pre-edit / pre-revise critique pass |

**Hard Rule — No Single-Reader Shortcuts:** Once a mode is selected, complete **every required pass** for that mode before consolidating. Never stop after the first pass or merge away a reader's perspective.

## 3. Load Context Once Per Batch

- **All modes EXCEPT `cold-read`:**
  - Read chapters via `novel chapter read <ref>` (or `novel scene read <ref>`).
  - Load canon once for the batch via `novel note list`, `novel note get <id>`, and `novel search "<characters, world rules, and terms in scope>" --json`.
  - If the project belongs to a series (`sharedBibleRoot` present), check `novel series` / `series_search` for series canon.
  - If the project belongs to one or more shared settings, include a `setting_check` (`novel setting check --format json`) summary in `developmental` and `comprehensive` critique modes so cross-book geography, `canonLock`, name-collision, and denylist findings surface alongside structural feedback.
  - **Canon Doctrine:** Treat Story Bible notes and outlines as source of truth. If a chapter contradicts canon, flag it as a chapter issue; never silently alter canon.
- **`cold-read` mode ONLY:**
  - Deliberately **do NOT** load Story Bible notes, outlines, or character sheets.
  - Read only the chapter prose (`novel chapter read <ref>`) so missing context, unexplained references, and assumed author knowledge surface naturally.

## 4. Execute Required Passes

Read [`references/critique-modes.md`](./references/critique-modes.md) for the exact evaluation rubrics, pass procedures, and `invoke_subagent` dispatch templates for each mode.

- **Single-agent modes** (`developmental`, `reader`, `cold-read`, `adversarial`, `personas`, `comprehensive`): Run each required pass in full, tagging every item with provenance ID `C<chapter>-<PASS>-<NNN>` (e.g., `C3-DEV-001`, `C3-READER-002`, `C3-DEF-001`, `C3-P1-001`).
- **`swarm` mode:** Dispatch all 4 read-only subagents **concurrently** in one turn using `invoke_subagent` (`TypeName: "research"` or `"self"` with read-only instructions):
  1. **Structural Analyst** — developmental rubric (`references/critique-modes.md`)
  2. **Prose & AI-Tell Reviewer** — `novel-qa-prose` + `novel edit-tools triage --view forensic`
  3. **Continuity Auditor** — `novel-qa-continuity` + `novel audit`
  4. **Hook & Transition Analyst** — `novel-critique-hooks` + `novel edit-tools scan --openings`
- **Sanity Check (Mandatory Before Reporting):** Before presenting consolidated findings, verify against the chapter text and Story Bible that no finding is hallucinated (e.g., flagging a "plot hole" that was already explained in the text or intentionally established in canon).

## 5. Enforce the Specificity Gate (Hard Rule)

Every critique item **must** pass all four criteria. Reject and drop any item that fails:

| Criterion | Pass | Fail (Reject) |
|---|---|---|
| **Location** | Chapter + scene/paragraph number or exact anchor | "early in the chapter", "somewhere in Act 2" |
| **Evidence** | Verbatim quote from the chapter | No quote or vague paraphrase |
| **Effect** | Concrete reader experience ("tension stalls because X") | "feels off", "weak", "doesn't work" |
| **Recommendation** | Specific actionable change ("cut paragraph 4; fold the clue into dialogue in scene 2") | "needs improvement", "tighten this up" |

*(Exception: in `reader` / `cold-read` Friction Logs, report reader experience without forcing premature rewrite prescriptions—location, quote, and reader state are still mandatory.)*

### Severity Calibration
- **`[BLOCKER]`** — Broken causality, missing arc, major continuity paradox, or fatal premise break; compounds if deferred.
- **`[MAJOR]`** — Significantly weakens tension, pacing, stakes, or clarity.
- **`[MINOR]`** — Localized drag, rushed transition, or small craft weakness.
- **`[PREFERENCE]`** — Valid alternative approach, not a defect.

## 6. Deliver & Optionally Anchor Findings

Present a consolidated **Priority Matrix** grouped by severity, followed by per-pass sections and a coverage checklist confirming every required pass completed.

Under `comment-only` or `autonomous` policy (when the user wants findings saved to the project), file high-priority items directly into `novel`:
- **CLI:** `novel comment add --scope scene --target <scene-id> --kind <pacing|continuity|line_edit|note> --body "[C3-DEV-001][MAJOR] ..."`
- **MCP:** `add_comment`

For specialized standalone passes, pair with:
- `novel-critique-hooks` (openings, closings, scene transitions)
- `novel-critique-perspectives` (cultural consultation & domain-expert review)
- `novel-dev-editor` (quantitative pacing telemetry via `novel stats` / `novel edit-tools triage`)

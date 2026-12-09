---
name: novel-qa-experience
description: >-
  Run a sequential reader-experience read-through on a `novel` project, auditing
  engagement curve, confusion points, immersion breaks (anachronisms, authorial
  intrusion, tone whipsaw), and reader-trust failures (coincidences, deus ex
  machina, stupid-for-plot, plot armor).
---

# Novel QA Experience — Read-Through, Immersion & Reader-Trust Audit

Simulate a continuous, sequential reader experience across chapters in a `novel` project. You are reading **as a reader, not a line editor** — ignore minor grammar polish and focus on engagement, clarity, immersion, and earned causality.

## 1. Setup & Era/Canon Grounding

1. Check project state & `writePolicy` via `novel overview --json`.
2. Inspect Story Bible era, setting, and world-rule cards (`novel note list` / `novel note get <id>`) so you know what counts as an anachronism or rule break for this book.
3. Determine scope (at least 3 consecutive chapters recommended, or the full manuscript).

## 2. Sequential Reader-Mode Pass

Read chapters **strictly in numerical order** via `novel chapter read 1`, `novel chapter read 2`, … without skipping ahead.

For each chapter, record a **Reader Experience Log**:
- **Engagement (1–5):** How compelled were you to keep reading?
- **Page-Turner Pull (1–5):** How strong was the pull into the next chapter?
- **Confusion Points:** Exact moments where blocking, speaker, motive, or geography blurred (with verbatim quote).
- **Emotional Highlights / Misfires:** Beats that landed vs. beats that felt unearned or flat.
- **Belief Breaks:** Moments where you thought "wait, would they really do that?"
- **Carried Understanding:** What the reader currently believes the stakes, goals, and open questions are leaving this chapter.

## 3. Immersion Break Audit

Flag passages that shatter the reader's immersive trance:

| Break Type | What to Flag |
|---|---|
| **Anachronism / Modernism** | Contemporary slang (`okay`, `cool`, `guys`, `basically`, `literally`, `whatever`) or modern concepts/tech leaking into historical, period, or secondary-world narration/dialogue |
| **Authorial Intrusion** | Narrator stepping outside POV to lecture, explain theme directly, or wink at the reader |
| **Meta-Reference** | Self-conscious references to tropes, "the plot," or storytelling mechanics (unless explicitly a meta-fiction work) |
| **Tone Whipsaw** | Unmotivated tonal shift (e.g., sitcom banter immediately inside unaddressed grief/horror) |
| **Logic Break** | Physical, spatial, or temporal impossibility inside a scene (character holding three objects, impossible sightline, instant travel) |
| **Info-Dump Voice** | Characters reciting encyclopedia background or rules they already both know ("As you know, Bob…") |

## 4. Reader-Trust Accounting (Convenience Audit)

AI-assisted and rushed drafts frequently optimize for **convenient resolution over earned cost**. Audit ruthlessly for trust-breaking shortcuts:

| Trust Violation | Signals & Patterns | Severity |
|---|---|---|
| **Deus Ex Machina** | Unforeshadowed ally arriving just in time, sudden hidden power/ability unlocking at crisis, miraculous escape with zero setup | **`[CRITICAL]`** (blocking) |
| **Convenient Coincidence** | "Happened to be," "just so happened," "at that exact moment," "right on cue" solving a problem rather than complicating one *(Rule: coincidence may get characters INTO trouble, never OUT of it)* | **`[MAJOR]`** |
| **Stupid-for-Plot** | Competent character ignoring an obvious option, failing to ask a basic question, or making an out-of-character blunder solely so the plot can happen | **`[MAJOR]`** |
| **Plot Armor / Unearned Escape** | Surviving lethal danger without cost, injury, sacrifice, or previously established skill/setup | **`[MAJOR]`** |
| **Convenient Timing** | Information, messages, or interruptions arriving at the exact second needed to prevent a hard choice | **`[MINOR]`–`[MAJOR]`** |

## 5. Report & Optional Critique-Revise Loop

Produce a **Reader Experience Report**:
1. **Engagement Curve Table:** `| Chapter | Engagement (1-5) | Page-Turner (1-5) | Confusion | Immersion Breaks | Trust Violations |`
   *(Flag 2+ consecutive chapters scoring ≤2 in Engagement as a structural sag.)*
2. **Findings Table:** Every item must include ID (`EXP-C<N>-<NNN>`), severity, exact location, verbatim quote, concrete reader-trust/immersion effect, and actionable fix.
3. **Verdict:** `Pass` (no blocking immersion/trust breaks) | `Conditional` (minor friction only) | `Fail` (blocking deus ex machina, belief breaks, or sustained engagement collapse).

Under `comment-only` or `autonomous` policy (when requested), file findings via:
`novel comment add --scope scene --target <scene-id> --kind pacing --body "[EXP-C<N>-<NNN>][SEVERITY] ..."`

If the user authorizes a fix pass under `autonomous` policy, revise blocking chapters via `novel scene write` (with `expectedHash`) and re-read affected chapters + neighbors (up to 3 cycles) until blocking immersion and trust failures clear.

# Deep Structural QA Ledgers

Prompt-driven structural QA templates for `novel-qa-continuity`. Use these on full drafts, act completions, or pre-publish reviews after running `novel audit`, `novel viz setups`, and `novel viz matrix`.

---

## 1. Knowledge State Matrix (Dramatic Irony Map)

Track per chapter what each key character knows vs. what the reader knows.

| Chapter | Character | Newly Learned (Source Scene) | Still Does Not Know | Reader Knows | Violation / Irony Note |
|---|---|---|---|---|---|

**Flag:**
- **Epistemic Violation (`[CRITICAL]`/`[MAJOR]`):** Character acts on, references, or reacts to information they had no on-page or plausible off-page way to learn.
- **Amnesia Violation (`[MAJOR]`):** Character acts surprised by or ignores crucial information they already possess.
- **Missed Dramatic Irony (Observation):** Reader knows a high-stakes truth that the POV character does not, but the scene misses the tension of that asymmetry.

---

## 2. Question / Answer Accounting Ledger

Track every explicit and implicit question raised by the narrative (mystery, character goal, mystery-box hook, plot question).

| ID | Question | Type | Raised (Ch/Scene) | Answered (Ch/Scene) | Status | Resolution Note |
|---|---|---|---|---|---|---|

Statuses: `Answered` | `Deliberately Unresolved` (must feel earned/intentional) | `Unanswered` (`[MAJOR]` if central, `[MINOR]` if peripheral).

**Rule:** Readers forgive deliberate ambiguity when the narrative acknowledges the mystery remains open; they resent questions the author simply forgot to answer.

---

## 3. Cognitive Load Audit

Measure concurrent reader load per chapter to catch chapters that overwhelm attention and trigger skimming.

### Default Thresholds
- **Named characters active in chapter:** warn above **7**
- **Active plot threads touched in chapter:** warn above **5**
- **Simultaneous open narrative questions:** warn above **3**

| Chapter | Named Characters | Active Threads | Open Questions | Overloaded? | Mitigation |
|---|---|---|---|---|---|

**Mitigations for overloaded chapters:** Split into two chapters, delay a secondary character's introduction, consolidate overlapping minor characters, or resolve/park one thread before opening another.

---

## 4. Reader Promise Keeping Audit

Verify that every explicit and implicit promise made to the reader in the Story Bible, Chapter 1 opening, and genre framing is paid off by the ending.

| Promise ID | Type | Promise Made | Declared In (Ch/Bible) | Paid Off In | Status | Evidence |
|---|---|---|---|---|---|---|

**Promise Types:**
- `genre` — Core genre contract (e.g., mystery fair-play solution, romance emotional resolution, thriller ticking-clock payoff)
- `tone` — Emotional register and stakes level established in the opening chapters
- `structural` — Framing device, dual timeline, countdown, or parallel-POV convergence
- `thematic` — Central moral/thematic tension explored rather than abandoned
- `mystery` — Central puzzle or secret teased early
- `romantic` — Relationship arc promised by chemistry/setup
- `content` — Boundaries and expectations established with the reader

Flag any unkept `genre`, `structural`, or central `mystery` promise as `[CRITICAL]` or `[MAJOR]`.

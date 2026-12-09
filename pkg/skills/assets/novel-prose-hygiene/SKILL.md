---
name: novel-prose-hygiene
description: Prose craft, continuity-lock, and de-AI hygiene reference for fiction planning, drafting, and revision. Load during outlining or drafting for positive prose defaults, or during developmental/line editing to run the disclosed post-draft forensic audit gate.
---

# Novel Prose Hygiene — Prevention Defaults & Audit Reference

Use **Part I** (this file) during outlining and drafting. It states positive craft targets so drafting context stays free of cliché lists that prime the patterns they try to ban.

**Post-draft revision / review branch:** Only *after* drafting is complete, run the deterministic offline scanner (`novel lint forensic` / MCP `forensic_lint`) and follow [`references/forensic-audit-gate.md`](references/forensic-audit-gate.md) to work down failing ceilings, inspect dossiers, and finish the remaining semantic checks.

---

## 1. Pre-Draft Story Locks (Before Chapter 1)

Record these locks on a `rule` Story Bible card (or `question` resolution note) before drafting Chapter 1:

- **Master Dated Calendar:** Fix exact dates, weekdays, birthdays, transit schedules (weekday vs. Sunday), and legal/commercial deadlines on one timeline. Compute every elapsed-time phrase ("six weeks back", "twelve days early") directly from it.
- **Era, Tech & Statute Lock:** Fix the exact story year and check every gadget, file format, fee, statute, and platform against that year. Frame older technology explicitly as retro rather than grafting legacy tech onto a contemporary ecosystem.
- **Institutional & Access Realism:**
  - Assign authority to the real-world body holding jurisdiction (e.g. territorial police on public highways vs. specialist railway police on stations), keeping statutory powers aligned with what they permit.
  - When an antagonist knows a protagonist is hostile or copied evidence, revoke the protagonist's access. If the plot requires insider re-entry, seed a reluctant ally's discomfort at least one chapter earlier so the assist is earned.
  - Trigger climactic actions through human agency or fixed public cues (a church bell, a rival's signal) rather than unattended automated machinery.
- **Antagonist Integrity:** Keep institutional and corporate antagonists calm, polite, and right about at least one genuine constraint through the climax. Let the protagonist wrestle with moral compromise on its own merits before any external fraud makes walking away easy.
- **Book-Distinct Prop Palette:** Pick a fresh set of everyday vehicles, workplace furniture, and background textures per book—even inside a shared series universe—so separate volumes never reuse the same signature kit.
- **Shared-Setting Canon & Name Denylists:** In books linked to one or more shared settings, honor Setting `canonLock` fields (immutable shared-world attributes) and check `names_lookup` / `denylist_check` (`novel names denylist check`) before coining new character, location, or business names so cross-book collisions and banned names never enter the draft.

## 2. Macro-Rhythm & Structural Variety

- **Chapter-Length Dynamic Range:** Vary chapter lengths by **±25–35%** (target CV ≥15%). Pair longer 4,000+ word set-piece chapters with shorter 1,600–2,400 word quiet aftermath chapters so tension has a low gear.
- **Weather Map:** Assign weather per chapter in the outline. Keep at least **60% of chapters dry, clear, bright, frosty, or indoor** so storms arrive as deliberate dramatic turns.
- **Five-Way Opening Rotation:** Rotate chapter openings across five entry points—(1) mid-dialogue, (2) immediate physical work or action, (3) blunt POV thought, (4) a concrete object or document, (5) an atmospheric establishing shot. Cap weather/smell/glare openers at **≤1 in 4 chapters**.
- **Closing Rotation:** End at least a third of chapters on quiet human images, unresolved silence, or ordinary domestic routine rather than incoming phone pings, cliffhanger headlines, or the protagonist pulling up a hood and walking off into the dark. Never repeat the same exit beat in adjacent chapters.
- **Differentiated Action Set Pieces:** Every recurring action sequence must introduce a new constraint, strip away a safety net, or include a genuine protagonist skill failure. Compress routine repetitions into crisp montage paragraphs.

## 3. Natural Dialogue Cadence

- **Naked Exchanges:** Let rapid back-and-forth run **3–6 lines in a row** with plain `said` or zero tags. Insert physical blocking only when the movement changes subtext, power, or pacing—not as automatic choreography inside every quote.
- **Plain Tags Carry Tone:** Let spoken lines carry their own volume and attitude. Default to `said`, `asked`, or bare unattributed exchanges; reserve expressive vocal verbs (`muttered`, `snapped`, `grunted`, `murmured`) for true acoustic shifts, and let dialogue stand without manner adverbs.
- **Subtext Over Briefings:** Characters speak obliquely, interrupt, and assume shared knowledge rather than reciting full contract clauses, timetables, insurance limits, or exact analytics aloud.
- **Varied Supporting Entrances:** Give recurring domestic and minor characters a fresh activity, mood, or interruption each time they enter a scene instead of replaying one fixed entrance routine.

## 4. Sentence Craft, Detail & Restraint

- **Finite Clauses Over Participial Tails:** Prefer direct finite clauses (`He set the mug on the bench.`) over stapling secondary trailing participials onto dialogue and movement.
- **Direct Assertion:** State what *is* present directly. Save symmetrical negation patterns for one or two landmark thematic turns across the whole novel.
- **Workhorse Punctuation:** Rely on full stops and commas as the default cadence. Hold em-dashes for genuine interruptions or abrupt pivots, and hold narrative colons for quoted text, readouts, or true lists.
- **Scene-Matched Burstiness:** Keep clipped short fragments for high-velocity action or shock; let quiet, domestic, and reflective scenes breathe in fuller, varied sentences.
- **One Telling Detail Per Beat:** Anchor each beat with one concrete sensory detail instead of stacking brand, fabric, colour swatch, exact measurement, and live metric. Use human approximation ("a few paces", "half an hour") unless forensic precision directly serves the plot. Leave incidental passersby uncoloured unless clothing tracks a clue or tactic.
- **Active Staging Verbs:** Place objects through character interaction, sightline, or specific physical verbs (`wedged`, `tilted`, `bolted`, `leaned`) rather than passive prop staging or repetitive prepositional openers.
- **Earned Motifs & Reader Trust:** Introduce personal backstory motifs and DIY kit specs once cleanly. Later callbacks earn their place through brief visual shorthand—never re-explain mechanics every other chapter.
- **Behavioural Emotion & Strict POV:** Express internal shifts through choices, understated dialogue, and outward action rather than recurring somatic anatomy cues or timed silence counts. Filter all lore and other characters' motives strictly through what the POV character observes or infers.
- **Stop on the Image:** When the final scene's action embodies the theme, end there and omit closing thesis-summary paragraphs.

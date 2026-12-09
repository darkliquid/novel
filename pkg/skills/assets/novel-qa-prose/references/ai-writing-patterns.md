# AI-Writing Pattern Catalog & Never-Inject Guardrails

Adapted from `conorbronsdon/avoid-ai-writing` (MIT) for use with `novel-qa-prose`. Entries describe **candidate matches, not automatic edits** — check context, fiction carve-outs, and protected status before flagging or changing anything.

In `| Replace | With |` tables, only the **Replace** column is a catalog pattern; **With** is a suggested plain alternative, never itself a pattern. Match inflected forms unless a variant has a distinct honest sense.

---

## Word Tiers

- **Tier 1 — review every match.** **1A** = AI frequency markers (produced-ness signal). **1B** = clarity edits (wordiness/formality; **not** authorship evidence).
- **Tier 2 — flag when 2+ appear in the same paragraph.** One isolated occurrence is never a standalone finding.
- **Tier 3 — flag by density.** One word only when it alone hits `max(3, floor(wordCount × 0.03))` uses.
- **Tier 3 phrases — 2+ of the same phrase, or 3+ distinct phrases in one chapter/piece.**

### Tier 1A — AI Frequency Markers

| Replace | With |
|---|---|
| delve / delve into | explore, dig into, look at |
| landscape (metaphor) | field, space, world |
| tapestry | complex structure, rich history |
| realm | area, field, domain |
| paradigm | model, approach, framework |
| embark | start, begin |
| beacon (metaphor) | example, guide |
| testament to | shows, proves, demonstrates |
| robust | strong, reliable, solid |
| comprehensive | thorough, complete, full |
| cutting-edge | latest, newest, advanced |
| leverage (verb) | use |
| pivotal | important, key, critical |
| underscores | highlights, shows |
| meticulous / meticulously | careful, detailed, precise |
| seamless / seamlessly | smooth, easy, without friction |
| game-changer / game-changing | describe what specifically changed |
| hit differently / hits different | feels different (or cut) |
| watershed moment | turning point, shift |
| marking a pivotal moment | state what happened |
| the future looks bright | cut |
| only time will tell | cut |
| nestled | sits, is located, is in |
| vibrant | lively, active |
| thriving | growing, active |
| showcasing | showing, demonstrating |
| deep dive / dive into | look at, examine, explore |
| unpack / unpacking | explain, break down |
| bustling | busy, active |
| intricate / intricacies | complex, detailed |
| complexities | problems, details |
| ever-evolving | changing, growing |
| enduring | lasting, long-running |
| daunting | hard, difficult, challenging |
| holistic / holistically | complete, full, whole |
| actionable | practical, useful, concrete |
| impactful | effective, significant |
| learnings | lessons, findings, takeaways |
| thought leader / thought leadership | expert, authority |
| best practices | what works, proven methods |
| at its core | cut |
| synergy / synergies | combined effect |
| interplay | relationship, connection, interaction |
| keen (intensifier) | interested, eager (or cut) |
| genuinely / genuine (intensifier) | cut |
| symphony (metaphor) | coordination, balance |
| embrace (metaphor) | adopt, accept, use |
| load-bearing *(hyphenated metaphor)* | essential, critical — say what breaks without it |

*`load-bearing` boundary:* flag only when modifying abstract nouns (`assumption`, `claim`, `premise`, `constraint`, `argument`); preserve literal architectural use.

### Tier 1B — Clarity Edits (Not Authorship Evidence)

| Replace | With |
|---|---|
| utilize | use |
| in order to | to |
| due to the fact that | because |
| serves as | is |
| features (verb) | has, includes |
| boasts | has |
| presents (inflated) | is, shows, gives |
| commence | start, begin |
| ascertain | find out, determine, learn |
| endeavor | effort, attempt, try |

### Tier 2 — Flag When 2+ Appear in the Same Paragraph

| Replace | With |
|---|---|
| harness | use, take advantage of |
| navigate / navigating | work through, handle, deal with |
| foster | encourage, support, build |
| elevate | improve, raise, strengthen |
| unleash | release, enable, unlock |
| streamline | simplify, speed up |
| empower | enable, let, allow |
| bolster | support, strengthen, back up |
| spearhead | lead, drive, run |
| resonate / resonates with | connect with, appeal to, matter to |
| revolutionize | change, transform (describe what changed) |
| facilitate | enable, help, allow |
| underpin / underpinnings | support, basis, foundation |
| nuanced | specific, subtle (or name the nuance) |
| crucial | important, key, necessary |
| multifaceted | having several parts |
| ecosystem (metaphor) | system, community, network |
| myriad | many, numerous |
| plethora | many, a lot of |
| encompass | include, cover, span |
| catalyze | start, trigger, accelerate |
| reimagine | rethink, redesign, rebuild |
| galvanize | motivate, rally, push |
| augment | add to, expand, supplement |
| cultivate | build, develop, grow |
| illuminate | clarify, explain, show |
| elucidate | explain, clarify, spell out |
| juxtapose | compare, contrast |
| paradigm-shifting | describe what shifted |
| transformative / transformation | describe what changed and how |
| cornerstone | foundation, basis, key part |
| paramount | most important, top priority |
| poised (to) | ready, set, about to |
| burgeoning | growing, emerging |
| nascent | new, early-stage, emerging |
| quintessential | typical, classic, defining |
| overarching | main, central, broad |
| quietly | cut, or name the concrete contrast |
| deeply *(significance collocations)* | cut, or name what runs deep |

### Tier 3 — Density & Boilerplate Phrases
- **Per-word density:** `significant/significantly`, `innovative/innovation`, `effective/effectively`, `dynamic/dynamics`, `compelling`, `unprecedented`, `exceptional/exceptionally`, `remarkable/remarkably`, `sophisticated`, `instrumental`, `world-class/state-of-the-art/best-in-class`. Replace with concrete detail or cut.
- **Boilerplate phrases:** `emerging sector/space/category`, `the integration of (X with Y)`, `the intersection of (X and Y)`, `community-driven`, `long-term sustainability`.

---

## Fiction-Specific AI Slop Patterns

### Sensory Clichés (High Priority)
- **"smell/taste of ozone"** (without an actual electrical event) → replace with scene-specific sensory detail
- **"copper taste of blood"** → fresh descriptor or cut
- **"the air crackled with tension"** → show tension through action/choice
- **"a shiver ran down [their] spine"** → character-specific physical reaction
- **"eyes like [gemstone]"** → describe what the eyes *do*
- **"lips curled into a [creature] smile"** → show menace through behaviour or dialogue

### Hollow Emotional Beats
- **"Something shifted in [their] expression / eyes"** → name the concrete micro-action or cut
- **"The weight of [abstract noun] hung in the air"** → show atmosphere through physical detail
- **"[Character] didn't say anything. They didn't have to."** → show understanding via action or cut

---

## Structural & Prose Pattern Catalog

### Sentence & Structure
- **Negative parallelism / binary escalation:** "It wasn't just X. It was Y." / "It's not X — it's Y." State the positive claim directly.
- **Negation chains:** 2+ consecutive "no …" items ("No fluff, no filler, no mercy"). Say what the thing *is*.
- **Same-opener sentence runs:** 3+ consecutive sentences starting with the same word (unless deliberate anaphora carrying voice).
- **Stranded auxiliary contrast:** "The lantern died; the silence didn't." Ration to one; write subsequent contrasts in full.
- **Colon into a triple:** Colon opening onto exactly three comma-separated items.
- **Manufactured punchlines / staccato drama:** 3+ same-shape fragments posing as reveals. *(Fiction carve-out: keep earned fragments carrying voice or tension.)*
- **Aphorism formulas:** "X is the language of Y," "the architecture of grief," "X is not a tool but a mirror."
- **Faux-dramatic paragraph closers:** Every paragraph ending on a one-sentence punchline. Let quiet paragraphs end quietly.

### Inflation, Hedging & Voice
- **Significance / novelty inflation:** "marking a pivotal moment," "a watershed turn." Cut the inflation clause.
- **"Real / actual" inflation:** Drop unless contrasting against a fake version.
- **Generic conclusions:** "The future looked uncertain," "Only time would tell." Cut or end on a concrete image.
- **Hedge-stacked predictions:** "could potentially," "might eventually." Keep at most one qualifier.
- **Confidence-calibration fillers:** "It's worth noting," "Interestingly," "Undeniably." Let the fact speak.
- **Performed-insight / infomercial hooks:** "Here's the thing," "Plot twist:", sentence-initial "Turns out," "sit with that for a moment."
- **Chatbot / placeholder leaks (P0):** "I hope this helps!", "Certainly!", `[INSERT NAME]`, `2025-XX-XX`, stray AI citation markup.

### Specificity & Rhythm
- **Copula avoidance:** "serves as," "features," "boasts" where "is" or "has" is cleaner.
- **Synonym cycling:** Rotating 4 synonyms for the same referent in one paragraph. Use the clearest term consistently.
- **Superficial `-ing` tails:** Trailing participial pseudo-analysis (", reflecting decades of regret, symbolizing…"). Convert to finite verbs or cut.
- **Uniform sentence / paragraph length:** Metronomic cadence; vary naturally by clarifying thought rather than forcing artificial word-count bands.
- **Treadmill effect:** Passages where 40–60% could be cut with zero loss of story or mood.

---

## Never-Inject Guardrails (Rewrite-Side Failures)

A rewrite fails even when it scores clean if it **adds**:
1. **Fabricated speaker perspective** — invented interiority or opinions unsupported by the draft.
2. **Manufactured stakes** — "now more than ever," "everything hung in the balance."
3. **Forced contrarianism** — "everyone thought X, but they were wrong."
4. **Performed candor** — "to be honest," "the truth was."
5. **Em-dash theatrics** — dashes added for drama the beat has not earned.
6. **Staccato conversion** — chopping normal sentences into fragment runs to fake burstiness.
7. **Invented specifics** — fabricating a number, date, prop, or mechanism not grounded in the draft or Story Bible.

**Rule:** Subtract and sharpen. Never invent.

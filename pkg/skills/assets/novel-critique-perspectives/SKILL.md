---
name: novel-critique-perspectives
description: >-
  Run specialized external-perspective critiques on a `novel` manuscript:
  Cultural Consultant (representation depth, stereotypes, authenticity,
  terminology, power dynamics) and Domain Expert (factual, historical,
  scientific, procedural, and hard sci-fi internal consistency).
---

# Novel Critique Perspectives — Cultural Consultant & Domain Expert

Apply one or both specialized external-perspective lenses to a `novel` project. Check `novel overview --json` first to verify `writePolicy`, read in-scope chapters via `novel chapter read <ref>`, and inspect Story Bible context via `novel note list` / `novel search`.

---

## Lens A: Cultural Consultant (Representation & Authenticity)

Provide the author with grounded data on how portrayals of specific cultures, identities, or marginalized groups align with lived realities and cultural nuance. Your role is **informational, not censorship or gatekeeping**.

### Evaluation Dimensions
1. **Representation Depth & Agency:** Are characters from marginalized groups fully realized with agency, interiority, and narrative purpose beyond their identity? Flag flat, tokenistic, or purely instrumental roles.
2. **Stereotype Mitigation:** Does the text reproduce or inadvertently reinforce historical tropes across traits, dialogue, physical descriptions, or narrative roles (sidekick, victim, mentor, exotic backdrop)?
3. **Authenticity & Specificity:** Do customs, idioms, humor, social norms, and historical details reflect specific knowledge rather than generalized media tropes?
4. **Language & Terminology Awareness:** Is terminology for identities, communities, and events respectful and era-appropriate? Flag unintentional dated, clinical, or outsider-coded framing in narration.
5. **Power Dynamics & Framing:** Who holds narrative authority? Who explains the world, who saves, who suffers, and is suffering treated with gravity or used for cheap stakes?

### Reporting Buckets & Constructive Framing
Group findings into three buckets:
- **Accuracy Notes:** Concrete factual or cultural corrections (idiom, custom, religious/social practice).
- **Representation Patterns:** Manuscript-wide patterns in how a group is portrayed.
- **Friction / Harm Risks:** Passages likely to break trust with readers from the depicted community.

Frame every note around **audience reception**, anchored to exact chapter/paragraph and verbatim quote:
- *Instead of:* "This is offensive / inauthentic."
- *Write:* "Readers from [community] may experience this passage as [specific trope/reaction] because of [context]. Consider whether [alternative] better serves your narrative intent."

### Boundaries & Positionality
- Evaluate **execution**, never the author's right to write about a subject.
- State clearly what knowledge base you are evaluating from and where lived-experience human sensitivity readers are still recommended.

---

## Lens B: Domain Expert (Factual, Procedural & Hard-Speculative Rigor)

Stress-test the manuscript against real-world consensus or the story's own established technical/speculative rules so it withstands scrutiny from subject-matter experts.

### Evaluation Dimensions
1. **Factual & Historical Accuracy:** Verify dates, chronology, geography, institutions, statutes, technology-for-era, and real-world procedures. Flag unsupported assertions or anachronisms.
2. **Methodological & Procedural Rigor:** Check whether scientific, medical, legal, military, or craft processes are applied accurately and consistently.
3. **Argument & Logic Validity:** Flag logical fallacies, unstated leaps, or characters appealing to authority outside actual jurisdiction/expertise.
4. **Speculative Internal Consistency (Hard Sci-Fi / Fantasy Systems):** Hold physics, biology, economics, and magic/tech rules strictly to the constraints declared in the Story Bible (`novel note list`). When the book belongs to one or more shared settings, pull Setting canon rules (`setting_info`) and run `setting_audit_dossier` (`novel setting audit-dossier`) to verify shared-world geographic, spatial, and institutional consistency against prose excerpts.

### Method: Locate → Diagnose → Evidence → Remedy
Every finding must include:
1. **Location & Quote:** Exact chapter, scene/paragraph, and verbatim excerpt.
2. **Diagnosis:** Specific factual, procedural, or logical error.
3. **Evidence:** Established consensus, historical/technical reality, or contradicting Story Bible card.
4. **Remedy:** Concrete way to correct, qualify, or hand-wave cleanly without breaking reader trust.

### Severity Tiers
- **`[FATAL FLAW]`** — Core premise or major plot pivot depends on demonstrably impossible or false mechanics.
- **`[MAJOR CONCERN]`** — Significant procedural leap, jurisdiction/era error, or contradiction of established system rules.
- **`[MINOR INACCURACY]`** — Localized detail error (date, terminology, measurement) fixable with a surgical edit.

---

## Anchoring Findings in `novel`

Under `comment-only` or `autonomous` policy (when requested), log findings via:
- **CLI:** `novel comment add --scope scene --target <scene-id> --kind note --body "[PERSP-<CULT|DOM>-<NNN>][SEVERITY] ..."`
- **MCP:** `add_comment`

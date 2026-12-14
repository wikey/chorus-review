# Prompt Assets

This directory contains the product's versioned prompt assets. Harvest
provenance remains in `HARVEST-MANIFEST.tsv`; files absent from that manifest
make no byte-parity or calibration claim.

## What's here

| Group | Files | Role |
|---|---|---|
| Review stage (`plan-review-*`, `design-bundle-*`, `implementation-readiness-*`) | 8 | High-recall review roles |
| Focus (`focus-*`) | versioned | Chorus/focus separation; v1.1.0 design and v1.2.0 readiness are the active assets |
| Persona (`persona-instruction-*`) | versioned | Role-neutral framing; v1.1.0 applies the separately carried reviewer instruction |
| Framing/Options/Evidence (`remediation-grouping-*`, `framing-ballot-*`, `decision-frame-display-*`, `option-*`, `implementation-disposition-display-*`, `terminal-response-display-*`) | 12 | Product-owned grouping, ballot, interaction, context-specific generation, reciprocal evaluation, disposition, and terminal display inputs |
| Canonicalization (`decision-resolution-canonicalization-v1.0–1.3`) | 4 | **The semantic merge.** v1.3.0 is current; earlier versions are retained because the version diffs record successive rounds of calibration learning. |
| Anchor mapping (`finding-anchor-mapping-*`) | 3 | Evidence anchoring as recorded annotation |
| `prompt-catalog.yaml` | 1 | Prompt → stage → required-variables → output-schema index |
| `response-contract-registry.yaml` | 1 | Response shapes for every stage. Its `parser_policy` / `repair_policy` / `validation_owner` fields describe machinery that does not exist in this product — read it for the `shape` blocks and `instruction_block` lines and ignore the policy fields. |
| `../schemas/` | versioned contracts | Stage-owned Review, recovery, Framing, Options, interaction, state, Implementation Brief, disposition matrix, and terminal response shapes |

The active persona and focus assets are literal semantic components. They contain no role or source placeholders, while the profile-selected Review prompt continues to own strategy. Option generation uses separate implicit, framed-general, and framed-assigned prompt selections. `option-generation-assigned-v1.0.0.md` states assigned and integrated coverage meaning.

Prompt text owns task meaning and evidence obligations. The selected generation projection and canonical schema own JSON representation, while the named semantic policy owns cross-input rules. Historical prompt files remain immutable evidence but are not selectable.

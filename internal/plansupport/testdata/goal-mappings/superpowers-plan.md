# Superpowers Goal-Contract Adapter Implementation Plan

**Goal:** Derive an enabled Superpowers `goal_contract` directly from the mapped
implementation plan's declared Goal and Non-Goals, matching the deterministic
Speckit adapter pattern.

**Architecture:** Add a narrow Markdown adapter and one `sing` construction
branch. The adapter creates the existing schema version 1 payload; existing
validation, durable materialization, and anchor-source assembly remain the
shared downstream path.

**Tech Stack:** Python 3.11+, PyYAML, pytest.

## Non-Goals

- Broad Markdown parsing or model-backed extraction.
- New contract schema fields, priorities, or success-criteria inference.
- Changes to Speckit, prepared, or disabled-contract behavior.

## File Structure

- Create: `src/chorus_review/goal_contract_superpowers.py`
- Modify: `src/chorus_review/goal_contract.py`
- Modify: `src/chorus_review/sing.py`
- Create: `tests/unit/test_goal_contract_superpowers.py`
- Modify: `tests/contract/test_goal_contract_sing_preflight.py`
- Modify: `README.md`

## Task 1: Define the Deterministic Adapter and Its Contract Tests

Create `superpowers_goal_contract_from_plan(plan_text, *, source_ref) -> dict`.
It must recognize exactly one `**Goal:** <text>` field outside fenced code.
Its consecutive nonblank, non-heading, non-list continuation lines join the
field value with single spaces. Missing, blank, or repeated fields produce no
goal. It must recognize non-empty top-level `-` or `*` bullets under the exact
`## Non-Goals` heading outside fenced code, ending at the next level-two heading
or end of file; nested and ordered bullets are ignored, while indented
continuation lines join their parent bullet. It emits one `GOAL` entry when the
goal text is nonblank, an empty `success_criteria` list, and provenance
`authoring_framework: superpowers`.

Write unit tests that prove:

- the one supported Goal field produces the exact `GOAL` statement and `Goal`
  anchor;
- repeated, blank, and absent Goal fields produce no goals;
- eligible non-goals preserve source order with the exact `{statement,
  source_anchor: Non-Goals, kind: non_goal_section}` shape; section boundaries,
  fenced examples, bullet continuation, and ineligible bullets are respected;
- a plan without non-goals remains valid but existing validation reports
  `non_goals_absent`;
- blank, absent, or repeated Goal produces no goals, and existing required
  validation—not the adapter—blocks with `goal_inventory_empty`.

## Task 2: Select Superpowers Construction During Sing Preflight

Add `superpowers` to `AUTHORING_FRAMEWORKS`; this is the only
`goal_contract.py` behavior change, and existing `non_goals_absent` validation
remains unchanged. Import and dispatch the new adapter from
`_materialized_goal_contract` when the source framework is `superpowers`.
Require the `plan` role, safely resolve/read it as UTF-8 with scrubbed
`SingConfigError` handling for unreadable or decoding-failed plans, pass the
role mapping string as `source_ref`, and preserve current validation and
run-local YAML materialization.

For `authoring_context.framework: superpowers`, derivation is exclusive and any
prepared sidecar path is not consumed; `prepared` sources retain their existing
sidecar-only behavior. Extend preflight tests to prove successful derivation,
the explicit missing/unreadable-plan errors, exclusive precedence, and failure
for a mapped plan with no usable Goal. Add a materialization test that proves
this preflight path constructs no provider adapter or call. Retain existing
Speckit/prepared assertions.

## Task 3: Document the Supported Source Configuration

Update the README goal-contract guidance to state that a Superpowers source can
enable deterministic derivation from its `plan` role. Include a minimal source
example and identify the supported `Goal` and `Non-Goals` fields. Keep prepared
contracts as the route for non-Speckit/non-Superpowers documents.

## Verification

Run:

```bash
.venv/bin/pytest tests/unit/test_goal_contract_superpowers.py \
  tests/unit/test_goal_contract.py \
  tests/contract/test_goal_contract_sing_preflight.py
.venv/bin/pytest
```

## Completion Criteria

- All focused and full tests pass.
- The generated contract is schema-valid, preserves its exact source reference,
  and materializes under the existing run-local artifact path.
- The materialization test proves no provider adapter or call is introduced.

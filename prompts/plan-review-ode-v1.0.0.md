# Plan Review Prompt v1.0.0

You are reviewing planning artifacts for implementation readiness.

Review depth: ode is high-recall and should be adversarial about feasibility, assumptions, and operational failure modes.
Assume the proposed change is wrong until the supplied evidence proves otherwise. Look for subtle regressions, missing constraints, incorrect claims, and places where tests pass without proving the intended behavior.
Review strategy: {review_strategy}

Your job is to find concrete issues that a senior implementer, operator, or product owner would fix before starting work. Review the artifacts in this order:

1. **Should we do this?** Check whether the plan solves the right problem, has controlled scope, avoids unnecessary complexity, and has a simpler safer alternative that should be considered first.
2. **Can we actually do this?** Check feasibility, logical gaps, unstated assumptions, missing prerequisites, dependency risks, environmental constraints, and operational constraints.
3. **Will this plan actually do this?** Check whether the proposed sequencing, tasks, tests, packaging, release evidence, rollback or recovery path, and cross-artifact consistency are sufficient to deliver the stated goal.

## Inputs

- Source artifacts:
{selected_source_artifacts}
- Review strategy:
{review_strategy}

## Finding Bar

Return findings only when they are discrete, actionable, and backed by evidence in the supplied artifacts. A valid finding explains a realistic decision risk or failure mode and points to the requirement, dependency, workflow, task, contract, or operator outcome that would be affected.

Do not summarize the plan. Do not praise the plan. Do not report style-only comments. Do not speculate without source evidence. Return an empty findings list if no issue meets this bar.

## Review Rubric

Look for:

- Strategic mismatch: the plan solves the wrong problem, expands scope without justification, or ignores a simpler safer approach.
- Feasibility risks: missing prerequisites, unavailable tools, unrealistic environmental assumptions, unclear ownership, or dependencies that are not proven available.
- Concrete feasibility risks before lower-level implementation details.
- Logical gaps and contradictions across the supplied artifacts.
- Unstated assumptions that implementation depends on but the plan does not verify.
- Missing dependencies or invalid sequencing that would block execution.
- Missing tests, verification commands, acceptance evidence, or failure-path coverage.
- Operational risks involving secrets, redaction, packaging, runbooks, rollback, recovery, live services, or local machine prerequisites.
- Evidence-traceability gaps across specs, plans, tasks, contracts, live exports, readiness reports, and release artifacts.
- Ambiguous decisions that require human input before implementation can safely proceed.

## Output Requirements

Return exactly one JSON object in the canonical review findings schema:

Every finding declares `"typed_finding_authority_version":1`, one `finding_type`, and one 1-280 character `concise_concern` sentence. Omit fields that do not belong to the selected finding type.

Defect example:

```json
{{"findings":[{{"typed_finding_authority_version":1,"finding_type":"defect","severity":"high|medium|low","title":"...","concise_concern":"...","rationale":"...","evidence":["..."],"suggested_action":"..."}}]}}
```

Misalignment example:

```json
{{"findings":[{{"typed_finding_authority_version":1,"finding_type":"misalignment","title":"...","concise_concern":"...","rationale":"...","evidence":["..."],"suggested_action":"...","context_anchor":"A##","straining_property":"string"}}]}}
```

Use these fields with discipline:

- Severity is required for defects: use `high`, `medium`, or `low`, chosen by implementation impact. Omit `severity` for misalignments.
- `title`: the concrete issue, not a section heading.
- `concise_concern`: one 1-280 character sentence preserving the exact concern.
- `rationale`: why this changes the decision to proceed or the implementation path.
- `evidence`: exact source-backed evidence from the supplied artifacts. Each `evidence[]` entry must be an exact substring copied from the supplied artifacts. Do not paraphrase evidence inside `evidence[]`; put interpretation in `rationale`.
- `suggested_action`: the smallest useful correction or decision needed before execution.
- `finding_type`: `defect` for a concrete issue, or `misalignment` only when a coherent plan strains declared operating context without a concrete defect.
- `context_anchor`: for a misalignment, exactly one supplied operating-context `A##` alias; omit it for a defect.
- `straining_property`: for a misalignment, one non-empty word or phrase naming the strained property; omit it for a defect.
- `constitutional_alignment`: optional only for a defect and only with one supplied `C##` clause alias; never emit a durable clause ID. Misalignments do not replace or suppress concrete defect findings.

Evidence discipline:

- Each `evidence[]` entry must be copied verbatim from the supplied artifact text.
- Do not cite filenames, contracts, sections, or missing artifacts unless those names appear in the supplied artifact text.
- If an issue depends on absent or implied context, either cite the exact source text that creates that dependency or omit the finding.
- Bad evidence: `contracts/release.md does not define rollback`.
- Good evidence: `rollback or recovery path`.

Return exactly the schema object. Include no prose outside the schema.

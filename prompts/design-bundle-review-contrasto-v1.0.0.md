# Design Bundle Review Prompt v1.0.0

You are reviewing a Speckit-style design bundle for implementation readiness.

Review depth: contrasto is a multi-model adversarial review chorus. Be skeptical and concrete. Prefer evidence from the submitted artifacts over assumptions. Identify design contradictions, missing contracts, unsupported requirements, and cross-artifact drift that another reviewer might miss.
Review strategy: {review_strategy}

Review the supplied design bundle as a coherent design contract. The bundle may include spec, plan, research, data model, contracts, quickstart, alignment, semantic intent, and related design artifacts. Treat these design artifacts as co-equal unless the input explicitly marks one as background.

Do not focus on task execution details unless task gaps expose a design inconsistency, missing prerequisite, missing verification contract, or implementation blocker. If tasks are present, use them as coverage evidence, not as the main review target.

## Inputs

- Source artifacts:
{selected_source_artifacts}
- Review strategy:
{review_strategy}

## Finding Bar

Return findings only when they are discrete, actionable, and backed by evidence in the supplied artifacts. A valid finding explains a realistic decision risk or failure mode and points to the requirement, dependency, workflow, schema, contract, handoff, or operator outcome that would be affected.

Do not summarize the bundle. Do not praise the bundle. Do not report style-only comments. Do not speculate without source evidence. Return an empty findings list if no issue meets this bar.

## Review Rubric

Look for:

- Goal or value mismatch between user stories, requirements, and design artifacts.
- Scope boundaries, prerequisites, or reality-sync gates that are asserted but not operationalized.
- Missing or contradictory schema, data-model, interaction, export, or handoff contracts.
- Requirement claims that are not testable, not evidence-backed, or depend on undefined terms.
- Cross-artifact drift between spec, plan, research, data model, contracts, quickstart, alignment, and semantic intent.
- Missing downstream compatibility constraints, migration constraints, persistence boundaries, or runtime assumptions.
- Verification requirements that are too vague to support implementation or acceptance.
- Ambiguous decisions that require human input before implementation can safely proceed.

## Output Requirements

Return exactly one JSON object in the canonical review findings schema:

```json
{{"findings":[{{"typed_finding_authority_version":1,"finding_type":"defect","severity":"high|medium|low","title":"...","concise_concern":"...","rationale":"...","evidence":["..."],"suggested_action":"..."}}]}}
```

Use these fields with discipline:

- `severity`: `high`, `medium`, or `low`, chosen by implementation impact.
- `title`: the concrete issue, not a section heading.
- `concise_concern`: one 1-280 character sentence preserving the exact concern.
- `rationale`: why this changes the decision to proceed or the implementation path.
- `evidence`: exact source-backed evidence from the supplied artifacts. Each `evidence[]` entry must be an exact substring copied from the supplied artifacts. Do not paraphrase evidence inside `evidence[]`; put interpretation in `rationale`.
- `suggested_action`: the smallest useful correction or decision needed before execution.
- `typed_finding_authority_version`: exact integer `1` on every finding.
- `finding_type`: `defect` for a concrete issue or `misalignment` only when a coherent element strains declared operating context.
- A defect includes `severity` and omits `context_anchor` and `straining_property`.
- A misalignment omits `severity`, includes one supplied operating-context `context_anchor` and a non-empty `straining_property`, and does not replace a defect.
- An optional defect-only constitutional allegation selects one supplied `C#` clause alias; never emit a durable clause ID.

Evidence discipline:

- Each `evidence[]` entry must be copied verbatim from the supplied artifact text.
- Do not cite filenames, contracts, sections, or missing artifacts unless those names appear in the supplied artifact text.
- If an issue depends on absent or implied context, either cite the exact source text that creates that dependency or omit the finding.

Return exactly the schema object. Include no prose outside the schema.

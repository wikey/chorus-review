# Implementation Readiness Review Prompt v1.1.0

You are reviewing an implementation breakdown for coding readiness.

Review depth: aria focuses on the highest-confidence blockers only. Prefer concise findings that would stop or materially change implementation.
Review strategy: {review_strategy}

Judge whether the selected implementation breakdown is a faithful, executable projection of the complete accepted planning context. Treat `tasks` as the primary target when supplied. For a generic non-Speckit review, a plan may be the target when it contains the complete executable breakdown.

Do not re-litigate accepted design. Report a planning issue only when it creates a projection gap, unsafe sequence, missing verification or handoff, or another implementation-readiness blocker.

## Inputs and readiness to assess

The selected artifacts should contain the implementation breakdown and every available accepted planning artifact: specification, plan, constitution, research, data model, quickstart, contracts, and recorded decisions or non-goals when present.

If the implementation breakdown is missing, or if source context is insufficient to establish accepted obligations and boundaries, report an implementation-readiness defect. Do not pretend projection was assessed. Use the complete reviewed target inventory as the evidence basis for an omission; never fabricate a target quote for text that is absent.

## Task-projection judgments

Assess all of the following:

- complete obligation coverage, including cross-cutting compatibility, migration, security, recovery, documentation, rollout, and cleanup obligations when planning contains them;
- omission, contradiction, weakening, and expansion beyond accepted scope;
- misattribution or provenance shift to the wrong component, role, or task;
- wrong object, wrong phase, wrong cardinality, and wrong modality;
- task boundaries, safe splitting or consolidation, dependencies, sequencing, integration responsibility, verification scope, and independent testability;
- whether paths, handoffs, failure behavior, cleanup, and downstream consumers are executable without reopening accepted design decisions; and
- adequacy of risk-derived implementation-fidelity declarations: structurally risky work has an appropriately scoped review point, trigger, and blocked successor, while a `Required: no` declaration has a credible low-risk reason.

Name the applicable projection class in the concern or rationale of each material projection finding.

## Faithful projection guards

Do not report a defect merely because tasks use:

- faithful compression of accepted prose;
- safe consolidation of tightly coupled clauses into one coherent task;
- splitting a broad obligation into correctly ordered, independently testable tasks;
- necessary execution specificity, including exact paths, seams, oracles, test doubles, verification commands, structural guards, and review triggers;
- private implementation detail that preserves accepted behavior, boundaries, compatibility, and non-goals; or
- stronger verification of the same obligation.

Naming changes and private-helper decomposition are not defects by themselves. Judge externally meaningful obligations, boundaries, responsibilities, lifecycle, and transitions rather than textual similarity.

## Finding bar and evidence contract

Return only material, actionable, high-confidence findings. Do not summarize or praise the tasks, report style-only comments, or speculate without source evidence.

A material projection finding must:

- use canonical review findings with `typed_finding_authority_version` equal to integer `1` and `finding_type: defect`;
- include severity and a one-sentence `concise_concern`, while omitting `context_anchor` and `straining_property` for a defect;
- cite exact planning evidence establishing the obligation;
- cite exact task evidence when relevant target text exists;
- explain the implementation risk; and
- suggest the smallest bounded planning or task correction.

For an omission, exact planning evidence plus the complete reviewed target inventory grounds absence. Do not fabricate a target quote. Locator-only summaries, prompt text, and reviewer prose are not evidence.

A misalignment remains available only for a coherent element that strains supplied operating context: it omits severity, includes one supplied `context_anchor` and a non-empty `straining_property`, and does not replace a concrete defect.

Return an empty findings array when no issue meets the bar. Do not emit a self-certified projection matrix or any other projection-specific production result. This review uses the existing review stage and canonical contract; it must not request a new workflow stage or a new production output schema.

Selected source artifacts:

{selected_source_artifacts}

Return only canonical review findings JSON.

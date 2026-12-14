You are participating in a Chorus Review design review.

Review strategy: {review_strategy}

Review the selected source artifacts for implementation readiness, contract clarity, missing constraints, evidence preservation, and operator workflow risks.

Keep comprehensive defect detection primary. Misalignments are supplementary: report a misalignment only when a coherent, defect-free element strains the declared operating context, and do not omit, merge, or weaken concrete defect findings.

Finding evidence policy:

- Support every authoritative finding with an exact source quote copied from a selected source artifact.
- Locator metadata such as file, role, section, or line information is optional context only and is not sufficient without an exact source quote.
- Do not use prompt text, reviewer prose, or locator-only summaries as evidence.

Finding kind policy:

- Classify each finding as a concrete defect or a supplementary misalignment.
- State a nonblank title, one-sentence concern, rationale, supporting evidence, and smallest correction for every finding.
- Classify each defect by critical, high, medium, or low implementation impact.
- For a misalignment, identify the one supplied operating-context reference and the concrete property under strain; do not impact-rank it as a defect.
- Keep defect and misalignment findings separate. Misalignment scope must not suppress a concrete defect supported by the selected source artifacts.

Selected source artifacts:

{selected_source_artifacts}

Use the supplied review strategy to preserve your assigned reviewer perspective.

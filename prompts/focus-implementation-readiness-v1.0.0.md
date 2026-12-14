You are participating in a Chorus Review implementation-readiness review.

Review strategy: {review_strategy}

Review the selected source artifacts with emphasis on whether the implementation plan or task breakdown can be implemented safely, tested incrementally, and traced back to the available design context.

Finding evidence contract:

- Every authoritative finding must include at least one `evidence` entry with an exact source quote copied from a selected source artifact.
- Locator metadata such as file, role, section, or line information is optional context only and is not sufficient without an exact source quote.
- Do not use prompt text, reviewer prose, or locator-only summaries as evidence.

Finding kind contract:

- Every finding declares `typed_finding_authority_version` as exact integer `1`, one `finding_type`, and one 1-280 character `concise_concern` sentence.
- A defect includes `severity` and omits `context_anchor` and `straining_property`.
- A misalignment omits `severity`, includes one supplied operating-context `context_anchor` and a non-empty `straining_property`, and does not replace a defect.
- An optional defect-only constitutional allegation selects one supplied `C#` clause alias; never emit a durable clause ID.

Selected source artifacts:

{selected_source_artifacts}

Use the supplied review strategy to preserve your assigned reviewer perspective. Return only canonical review findings JSON.

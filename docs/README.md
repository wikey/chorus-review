# Chorus Review Documentation

This is the documentation index for the source checkout. For release setup,
follow the README inside your verified release archive. Check that release's
notes for tested platforms, client and model combinations, outcomes, and gaps.

## Operate and inspect

[Agent operating instructions](agent-operating-instructions.md) — start or
resume a review and handle decisions with the operator.

1. [Operator guide](operator-guide.md) — set up your bundle and routes, start a
   review, inspect a run, and submit operator decisions.
2. [Review workflow](review-workflow.md) — Review, recovery, Framing, Options,
   Implementation Brief, disposition evidence, and terminal response.
3. [Configuration reference](configuration-reference.md) — installed authority,
   user-owned storage/catalogs, Review Bundle selectors and captured configuration.
4. [Inference clients](inference-clients.md) — route selection, partial launch
   templates for Pi and Claude Code, submission checks, and limits.
5. [Recovery and evidence](recovery-and-evidence.md) — log authority,
   typed cues, reports, archives, forks, failures, interrupts, and privacy.

## Develop and maintain

- [Developer guide](developer-guide.md) — source builds, checks, package ownership,
  and the optional [fixed-input offline exercise](developer-guide.md#optionally-run-the-fixture).
- [Architecture](architecture.md) — ownership boundaries, durable model, request
  custody, lifecycle, and negative invariants.
- [Documentation workflow](documentation-workflow.md) — evidence-first updates,
  mechanical checks, independent technical review, and operator editorial review.
- [Research context](research-context.md) — earlier design discussion, not the
  current workflow. [Review workflow](review-workflow.md) owns that sequence.

## Reading rules

- Current source, exact command output, configuration, schemas, and
  behavior-covering tests establish shipped behavior.
- Historical design material may improve explanation but is not implementation
  evidence.
- The user target catalog starts empty. Install your chosen clients, configure
  routes for the selected profile, and authorize their use separately. Examples
  do not activate a route or establish provider access.
- A generation projection helps a model produce a candidate. The stage's
  canonical decoder decides whether to accept it.
- Mechanical coverage, rank, grounding, or schema admission is evidence, not a
  product-quality or implementation-success claim.
- Future work is linked to GitHub Issues and is not phrased as current behavior.

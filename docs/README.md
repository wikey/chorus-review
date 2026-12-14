# Chorus Review Documentation

These pages describe the current Go source tree, its relocatable native bundle,
and the Aria, Contrasto, and Ode profiles. Use them for source reference,
operation, and contributor build or staging procedures.

For release setup, follow the README in your verified archive and check that
release's notes for tested platforms, client/model combinations, outcomes, and
gaps. Source builds and staging are not installation.

## Operate and inspect

[Agent operating instructions](agent-operating-instructions.md) — start or
resume a review and handle decisions with the operator.

1. [Operator guide](operator-guide.md) — bundle setup/verification, current
   command forms, offline fixture exercise, external-route effects, and limits.
2. [Review workflow](review-workflow.md) — Review, recovery, Framing, Options,
   Implementation Brief, disposition evidence, and terminal response.
3. [Configuration reference](configuration-reference.md) — installed authority,
   user-owned storage/catalogs, Review Bundle selectors and captured configuration.
4. [Inference clients](inference-clients.md) — the submission boundary, Pi, and
   Claude Code installation pointers, settings, capabilities, and defaults.
5. [Recovery and evidence](recovery-and-evidence.md) — log authority,
   typed cues, reports, archives, forks, failures, interrupts, and privacy.

## Develop and maintain

- [Developer guide](developer-guide.md) — source setup, checks, tests, fixtures,
  and package navigation.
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
- The installed profile aliases are provider-neutral. The ordinary user target
  catalog seed is empty. Use `--catalog fixture` to select the verified
  in-process offline targets. An external catalog requires operator configuration
  and separate authorization. Example routes are not activated routes.
- A fixture demonstrates deterministic offline behavior, not provider or route
  qualification.
- Pi, Claude Code, and Node remain operator-installed. Stable compatibility
  ranges and exact per-execution identity evidence do not install, update,
  qualify, or activate a client or route.
- A generation projection helps a model produce a candidate. The stage's
  canonical decoder decides whether to accept it.
- Mechanical coverage, rank, grounding, or schema admission is evidence, not a
  product-quality or implementation-success claim.
- Future work is linked to GitHub Issues and is not phrased as current behavior.

Contributor build/staging procedures remain in the source guides, separate from
the release archive's own README.

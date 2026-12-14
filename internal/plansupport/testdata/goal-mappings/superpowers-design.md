# Profile-Owned Goal Authority and Empty-Catalog Behavior Design

## Context

Chorus Review currently makes goal-contract extraction an opt-in property of a
`sing` source definition:

```yaml
goal_contract:
  enabled: true
```

That places a decision-resolution capability policy on the reviewed artifact
bundle. The dependency actually belongs to the selected review profile:

- Aria uses the non-portfolio path and does not depend on canonical goal or
  non-goal authority.
- Contrasto uses the deliberative portfolio funnel and benefits from goal and
  non-goal authority, but can still produce a useful degraded review without it.
- Ode uses the same deliberative funnel and requires goal authority rather than
  accepting degraded execution.

The current source-owned switch also leaves downstream absence behavior only
partially managed. When no goal contract is materialized, ordinary defects have
no goal, success-criterion, or non-goal anchors to select. The finding-anchor
mapping model can still be called even though `null` is the only legal result.
Portfolio members then receive context anchors but are not explicitly told that
`goals_served` and boundary amendments must be empty. Live run
`7e6aa28b-8377-4ee7-9790-0c8530154250` demonstrated the consequence: mapping
correctly returned null for every ordinary defect, but four portfolio attempts
reused operating-context aliases as goal or non-goal authority and failed
semantic validation.

The underlying validators are correct. `goals_served` may cite only goals or
success criteria, and an amendment must cite a canonical non-goal. The missing
piece is an explicit profile dependency and a derived runtime capability
contract for the empty-authority case.

## Goals

- Move goal-contract dependency policy from source definitions to review
  profiles.
- Make Contrasto prefer goal authority while permitting an explicit warned
  degraded mode.
- Make Ode require goal authority and fail before provider dispatch when it is
  unavailable.
- Keep Aria independent of goal-contract extraction.
- Derive Superpowers design-review goal authority from the one design document
  mapped to `spec`.
- Preserve Superpowers implementation-readiness extraction from the one
  implementation plan mapped to `plan`.
- Extract only declared Goals and Non-Goals from Superpowers design documents.
- Make empty correctness authority a harness-owned deterministic state rather
  than a model inference problem.
- Preserve strict authority-class validation without repairing invalid provider
  output.
- Add end-to-end fixture coverage for the complete no-goal-authority path.

## Non-Goals

- Do not add goal alignment as a new Review-stage finding axis.
- Do not expose goal or non-goal aliases to Review-stage finding generation.
- Do not extract Acceptance Criteria from Superpowers design documents.
- Do not split goal and non-goal source material into independent user-facing
  contracts.
- Do not require a finding's resolved authority anchor to equal a package's
  `goals_served` or an amendment's boundary anchor.
- Do not add public overrides for finding mappings, `goals_served`, or boundary
  amendments.
- Do not weaken wrong-class, stale-registry, budget, membership, or amendment
  linkage validation.
- Do not reinterpret operating-context or constitution authority as goal or
  non-goal authority.
- Do not mutate already materialized durable runs.

## Profile Policy

The review profile catalog owns goal-contract dependency policy:

```yaml
modes:
  - mode_id: aria
    # No goal_contract dependency.

  - mode_id: contrasto
    goal_contract:
      dependency: preferred

  - mode_id: ode
    goal_contract:
      dependency: required
```

The only supported dependency values are `preferred` and `required`. Omission
means that the profile does not request goal-contract materialization. The
resolved value is part of effective profile semantics and therefore contributes
to the effective profile digest and inference lock.

Aliases inherit the resolved profile policy. `standard` therefore behaves like
Contrasto and `high` behaves like Ode.

Profile validation rejects:

- an unsupported dependency value;
- a non-mapping `goal_contract` declaration;
- fields other than `dependency`;
- a goal-contract dependency on a `non_portfolio` profile.

Aria omits the policy rather than declaring a disabled value. This keeps the
configuration closed and avoids two representations of the same behavior.

## Source Responsibilities

The source definition identifies artifacts and their authoring framework; it no
longer decides whether the selected profile uses goal authority.

For deterministically derivable frameworks:

- `authoring_context.framework: speckit` continues to derive from the mapped
  Speckit source artifact using the existing adapter.
- `authoring_context.framework: superpowers` selects one of two deterministic
  grammars according to the mapped review artifact:
  - a design review with one `spec` role uses the design-document grammar;
  - implementation readiness with one `plan` role uses the existing
    implementation-plan grammar.

A Superpowers source requesting goal authority must expose exactly one of these
recognized roles. Exposing both is ambiguous and fails preflight; exposing
neither follows the selected profile's unavailable-authority policy.

The standard Superpowers gate source maps exactly one primary artifact. It does
not map the same document as both `spec` and `plan`, and design review does not
require a synthetic implementation plan.

Prepared sources may retain a source-owned file locator because artifact
location belongs to the source. That locator does not contain an enablement or
dependency policy. The profile remains the sole authority for whether the
contract is preferred or required:

```yaml
goal_contract:
  source: file
  path: goal-contract.yaml
```

Maintained source definitions remove `goal_contract.enabled`. New source
definitions that attempt to set dependency policy or the retired `enabled`
field are rejected so source and profile authority cannot conflict.

## Superpowers Design Extraction

Add a deterministic Superpowers design-document adapter alongside the existing
implementation-plan adapter.

The design adapter recognizes exact level-two headings outside fenced code:

- `## Goals`
- `## Non-Goals`

It captures non-empty top-level unordered-list items under each section.
Indented continuation lines are joined to their parent item with one space.
Nested lists, ordered lists, fenced examples, and content outside the two
sections are ignored. Collection ends at the next level-two heading or end of
file.

Each Goals item becomes one goal in source order with a stable generated ID
(`GOAL-001`, `GOAL-002`, and so on), null priority, and exact `Goals` source
provenance. Each Non-Goals item uses the existing structured non-goal
representation with `Non-Goals` source provenance. The adapter emits no success
criteria. In particular, it does not parse `## Acceptance Criteria`.

The implementation-plan adapter remains unchanged: it reads one exact
`**Goal:**` field plus top-level `## Non-Goals` bullets.

## Preflight Resolution

Preflight resolves profile policy before materializing goal authority:

1. Resolve the review profile and its goal-contract dependency.
2. Locate the framework adapter or prepared contract artifact.
3. Extract and validate the contract.
4. Materialize the run-local contract and anchor registry when valid.
5. Derive runtime authority capabilities from authenticated registry classes.
6. Persist both the dependency result and derived capabilities before provider
   dispatch.

The dependency matrix is:

| Profile dependency | Valid extractor or prepared contract | Authority unavailable |
| --- | --- | --- |
| Omitted | Do not materialize goal authority | Continue without warning |
| `preferred` | Materialize and validate | Warn, record degraded mode, and continue |
| `required` | Materialize and validate | Fail preflight before provider dispatch |

For `preferred`, unavailable includes an unsupported framework, a missing
prepared artifact, or deterministic extraction that yields no goals. These
conditions produce a structured `goal_contract_preferred_unavailable` warning.
For `required`, the equivalent condition produces the blocking
`goal_contract_required_unavailable` diagnostic.

A malformed supplied contract or an internally inconsistent extracted contract
remains an error for both policies. Preflight does not silently downgrade
corrupt authority to absence.

A valid contract with no Non-Goals remains valid. It records the existing
non-goal-absence diagnostic, preserves goal authority, and disables only
boundary-amendment capability.

Warnings are printed before provider dispatch and persisted in durable sing/run
metadata so export and resume retain the exact degraded-mode decision. Resume
uses the frozen policy, diagnostic, contract, and capability projection rather
than re-extracting current source files.

## Derived Authority Capabilities

The harness derives capabilities from the authenticated reference registry,
not directly from profile strings or model output:

```yaml
correctness_mapping_available: true | false
goal_citation_available: true | false
boundary_amendment_available: true | false
```

- `correctness_mapping_available` is true when at least one `goal`,
  `success_criterion`, or `non_goal` anchor exists.
- `goal_citation_available` is true when at least one `goal` or
  `success_criterion` anchor exists.
- `boundary_amendment_available` is true when at least one `non_goal` anchor
  exists and the portfolio amendment budget is greater than zero.

These are derived facts, not additional configuration switches. They remain
valid for low-level prepared authority combinations, including a registry that
contains non-goals but no goals, even though standard required goal-contract
validation does not construct that combination.

## Finding-Anchor Mapping

If ordinary defects exist and `correctness_mapping_available` is true, the
existing mapping provider call remains authoritative. It may select a supplied
goal, success criterion, non-goal, or explicit null.

If ordinary defects exist and `correctness_mapping_available` is false, the
harness skips the provider call and deterministically records one null mapping
per ordinary defect with a stable no-correctness-authority basis. It publishes
the same authenticated mapping finalization and successor normalized-findings
artifacts as the provider-backed path, but records no fabricated provider
attempt or result.

Constitutional defects and misalignments retain their existing deterministic
mapping behavior. Misalignment operating-context anchors therefore survive a
degraded goal-contract run without becoming legal correctness anchors.

Inference locks may still contain the configured mapping binding because the
binding is part of profile capability. Required-call accounting treats the
deterministic empty-catalog path as an explicit no-dispatch disposition rather
than a missing call.

## Remediation Portfolio

Portfolio generation still runs in degraded mode because package grouping,
disposition, effort budgeting, and member disagreement remain useful without
goal authority.

The portfolio request includes the derived authority capabilities and explicit
output rules:

| Available authority | Mapping | `goals_served` | Amendments |
| --- | --- | --- | --- |
| None | Deterministic null | Must be `[]` | Must be `[]`; every `amendment_ref` is null |
| Goal/success only | Provider may select supplied anchors or null | May cite supplied goal/success aliases | Must be `[]`; every `amendment_ref` is null |
| Goal and non-goal | Full mapping | May cite supplied goal/success aliases | May cite supplied non-goals within budget |
| Non-goal only in prepared authority | Provider may select supplied non-goals or null | Must be `[]` | May cite supplied non-goals within budget |

The prompt states the positive authority-class rules and the required empty
representations. It does not rely on a model to infer capability from an empty
or mixed authority catalog.

Validation remains fail-closed:

- nonempty `goals_served` is rejected when goal citation is unavailable;
- every nonempty `goals_served` token must authenticate as a goal or success
  criterion;
- any amendment is rejected when amendment capability is unavailable;
- every amendment boundary must authenticate as a non-goal;
- package/amendment links, motivation, exact finding coverage, and budget caps
  retain their existing checks.

The harness does not mutate an invalid provider response into the required
empty form. Explicit capability instructions prevent the error; validators
detect noncompliance.

`goals_served` remains persisted explanatory portfolio data. This change does
not introduce a new downstream policy consumer or require it to equal a
finding's resolved authority anchor.

Boundary amendments likewise remain a separate portfolio declaration. An
amendment requires canonical non-goal authority, but a motivated finding need
not itself map to that non-goal. Existing semantic-audit ownership for detecting
undeclared or dishonest boundary crossings remains unchanged.

## Harness And Override Behavior

Fixture provider responses remain the supported way to control model-authored
mapping and portfolio payloads in deterministic workflow tests. They may supply
null mappings, empty `goals_served`, and empty amendments, but production
mapping and portfolio semantic validators still run.

Canned calibration fixture output is not sufficient evidence for this feature
because that path bypasses provider request construction and the complete
semantic validators.

No public override is added for mappings, `goals_served`, or amendments.
Operator amendment interactions continue to select a generated variant or
decline all; operators do not author new amendments through that interaction.

Advanced workflows that supply prepared anchor authority must satisfy the same
resolved profile dependency and capability validation. A required profile
cannot bypass missing goal authority by supplying an unrelated context-only
anchor source. Forked mapping artifacts continue to receive full semantic
reauthentication. Portfolio artifacts resumed or overridden before diff must
receive equivalent full portfolio authority validation rather than relying only
on downstream Pydantic and membership checks.

## Testing

Add deterministic coverage for:

- source and packaged profile mirror parity;
- Aria with no goal-contract policy;
- Contrasto with `preferred` dependency;
- Ode with `required` dependency;
- profile aliases inheriting dependency policy;
- profile schema rejection of unsupported values and policy on non-portfolio
  profiles;
- effective profile digest and inference-lock identity including dependency;
- Superpowers design extraction from only `## Goals` and `## Non-Goals`;
- exclusion of Acceptance Criteria, nested/ordered bullets, and fenced examples;
- existing Superpowers implementation-plan extraction behavior;
- exact source provenance and stable source-order goal IDs;
- preflight policy crossed with supported/unsupported framework, valid/empty/
  malformed extraction, missing prepared artifact, and missing Non-Goals;
- warning display and durable warning/resume evidence;
- context-only authority with ordinary defects and misalignments;
- deterministic null mapping with zero mapping-provider calls and authenticated
  finalization evidence;
- goal-only authority allowing goal mapping and `goals_served` while rejecting
  amendments;
- full goal/non-goal authority preserving current portfolio behavior;
- prepared non-goal-only authority enforcing empty `goals_served` while allowing
  authenticated amendments;
- portfolio rejection of operating-context aliases in `goals_served` and
  amendment boundaries;
- portfolio rejection of nonempty amendments when no non-goal exists;
- actual fixture response-plan execution through production semantic validators;
- required-call accounting for deterministic no-dispatch mapping;
- full semantic revalidation of resumed or overridden portfolio artifacts.

The key end-to-end regression is:

```text
project operating context present
+ preferred goal contract unavailable
+ ordinary defects and misalignments
-> durable degraded-mode warning
-> empty correctness catalog
-> ordinary defects deterministically map to null
-> misalignments retain operating-context anchors
-> zero finding-mapping provider calls
-> all portfolio goals_served are empty
-> all amendment arrays are empty
-> portfolio generation and diff complete successfully
```

The existing portfolio calibration manifest's `operating_context_only` result is
not this regression: it describes a mapping lane while its frozen registry still
contains goal, success-criterion, and non-goal authority.

## Migration And Versioning

Update both source and packaged review-profile catalogs. Keep catalog schema
version 2, bump catalog version to `2.1.0`, and bump the changed Contrasto and
Ode mode versions to `2.1.0` because dependency policy changes effective profile
semantics. Aria remains at mode version `2.0.0` because it omits the new policy
and retains its prior behavior.

Migrate maintained source definitions away from `goal_contract.enabled`.
Prepared source definitions retain only their artifact locator. Update source
schema tests, examples, and documentation to make the profile/source ownership
split explicit.

Existing durable runs remain unchanged. Their generated workflows, effective
profile snapshots, inference locks, anchor registries, and provider evidence are
immutable. No compatibility reader or in-place evidence migration is added.

## Acceptance Criteria

- Goal-contract dependency is profile-owned and included in effective profile
  identity.
- Aria performs no goal extraction and emits no goal-dependency warning.
- Contrasto uses available goal authority and otherwise continues with a durable
  degraded-mode warning.
- Ode blocks before provider dispatch when goal authority is unavailable.
- Superpowers design review derives only Goals and Non-Goals from its design
  document without a synthetic plan role.
- Superpowers implementation readiness preserves its implementation-plan
  extraction grammar.
- An empty correctness catalog produces deterministic null ordinary-defect
  mappings with no mapping provider call.
- Missing goal citation authority forces empty `goals_served` through explicit
  prompt rules and strict validation.
- Missing non-goal authority forces empty amendments and null amendment refs
  through explicit prompt rules and strict validation.
- Existing goal/non-goal authority, portfolio budget, mapping, amendment,
  operator-interaction, and lineage behavior remains intact.
- Fixture tests exercise the complete no-goal-authority workflow through
  production validators.
- Persisted preflight diagnostics and capabilities remain stable across resume.

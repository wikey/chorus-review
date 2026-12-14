# Developer Guide

This guide covers the Go source checkout, not a published installer or live
provider qualification. Work in a clean isolated worktree at one authenticated
commit/tree. Do not pull credentials, user catalogs, run data, archives, or
unrelated changes into a documentation or implementation commit.

## Build and verify

The module declares Go 1.26.0. Use offline tests for source verification. Do
not select a live external provider catalog for those checks. On OS X, build
natively on arm64 with `CGO_ENABLED=1` and a working C toolchain and Darwin SDK.
`cmd/chorus-review/require_darwin_owner.go` requires the SDK-backed owner
backend at link time. A cgo-disabled build is not a substitute.

```sh
go mod verify
go test ./...
go vet ./...
go build -o /tmp/chorus-review ./cmd/chorus-review
go build -o /tmp/chorus-review-bundle ./cmd/chorus-review-bundle
go run ./cmd/doccheck --root . --manifest config/documentation-surfaces.yaml
git diff --check
```

`go test -race ./...` is available where resources permit. The accepted full
candidate gate uses `scripts/offline-gate.sh` in an isolated no-interface
network namespace with isolated HOME/XDG paths and traced checks for
credential-value opens, provider dispatch and route/catalog mutation. Running
the focused tests or an untraced normal suite is **not** a substitute for an
approved complete gate. Respect the named operation timeouts of the current
task. Do not silently split a gate or call a timeout a pass.

The installed fixture mode (`--catalog fixture`) runs in-process and does not
require an external fixture executable. Some tests build external fakes to
exercise process and MCP handling. These fakes are not installed routes. The six
installed-binary fixture journeys span Aria/Contrasto/Ode × design/readiness and
check v8 requests, selected lineage, actual terminal evidence and live/archive
inspection. Partial-stage journeys check Review-only and Framing-only completions.
None of these fixture passes qualifies an external client or provider.

### Stage an isolated offline exercise

Build from the exact source revision you want to stage. Use Linux amd64 or
the native OS X build setup above. The
stager writes an unarchived, relocatable bundle at a *nonexistent* output root.
It does not install or activate it.

```sh
mkdir -p bin
COMMIT=$(git rev-parse HEAD)
VERSION=v0.0.0-dev
go build -buildvcs=false -trimpath \
  -ldflags "-X github.com/wikey/chorus-review/internal/buildinfo.version=$VERSION -X github.com/wikey/chorus-review/internal/buildinfo.commit=$COMMIT" \
  -o bin/chorus-review ./cmd/chorus-review
go build -o bin/chorus-review-bundle ./cmd/chorus-review-bundle
bin/chorus-review-bundle \
  --source-root "$PWD" --layout "$PWD/config/bundle-layout-v1.json" \
  --binary "$PWD/bin/chorus-review" --output "$PWD/bundle-dev" \
  --version "$VERSION" --commit "$COMMIT"
bundle-dev/bin/chorus-review verify-bundle
```

#### Optionally run the fixture

Use [the seed setup](operator-guide.md#set-up-the-bundle-and-user-configuration)
in a disposable configuration directory with a separate absolute storage root.
Leave the ordinary target catalog empty. The installed generic Review Bundle
example is not fixture input.

Reproduce the exact three-source `spec`/`plan`/`constitution` bytes and Review
Bundle from `writeManagedFixtureReviewBundle` in
`internal/cli/managed_fixture_journey_test.go`. Keep the `S1/S2/S3` order, the
Spec Kit goal contract from `spec`, and the Spec Kit project guidance from
`constitution`. Other inputs refuse with a fixture-domain error. Use the
resulting absolute Review Bundle path and the IDs for the fixture catalog:

```sh
bundle-dev/bin/chorus-review sing \
  --profile aria-fixture --focus implementation-readiness-fixture \
  --review-bundle /absolute/path/to/fixture-review-bundle.yaml --catalog fixture
```

The in-process fixture needs no credentials, network calls, or external fixture
executor. Build, staging, bundle verification, and the fixture exercise check
local behavior. None qualifies a live route.

### Native build and exercise boundaries

The OS X source exercises use arm64 on OS X 27.2 with local APFS. Real Pi
and Claude Code each use an ordinary user catalog registration with a
user-chosen ID and a configured isolated fixture endpoint. Each records an
accepted attempt with joined live supervision and reaches a terminal Report.
The exercises use no product overlay and contact no real provider. They cover
those local launch and submission paths, not live authentication, provider
qualification, WSL, or archive verification.

Test the prepared launch from the captured catalog, including the actual
argv and rendered MCP config. `internal/run/native_catalog_dispatch.go`
selects the OS X owner from the supported wiring mode, platform backend, and
verified bundle target. It does not select by client, model, or credential.
`internal/run/native_attempt_entry.go` binds the owner to the synchronized
attempt entry. In `internal/inference/wiring.go`, keep the check for the one
finite Chorus server distinct from owner selection and launch. A client can
launch even when its wiring does not establish ordinary advancement.

Keep test origins and credentials out of product launch definitions. Cover
owner supervision separately from structured admission, attempt directory
cleanup, and the next effect. The [architecture](architecture.md#native-attempts)
explains what the controller can infer from the joined evidence.

## Package ownership

| Package | Boundary |
|---|---|
| `internal/bundle`, `internal/configassets` | closed physical installation, verified staged assets and independent inventories |
| `internal/catalog` | profile, focus, and prompt selection, Review Bundle capture, and compatible target resolution |
| `internal/request`, `internal/responsecontract` | v8 model requests, generation/canonical/semantic admission |
| `internal/inference`, `internal/managedfixture` | external MCP/process custody versus explicit in-process fixture |
| `internal/run` | controller, assignments, log reduction, v8 lifecycle and recovery |
| `internal/deliberate`, `internal/normalize` | domain transformations, finding identities and option projections |
| `internal/store` | run-local blobs, ordered log, append limits, locking, and report publication |
| `internal/report` | read-only factual twelve-section report projection |
| `internal/archive` | flat v3 log-anchored USTAR capture and ingress |
| `internal/cli` | exact command grammar, results, and refusals |
| `internal/doccheck`, `schemas` | doc syntax/budgets and compiled response contracts |

The CLI delegates to the run/domain packages. Workers return results to the
controller, which publishes the events. Domain packages never turn presentation
evidence into an operator Cue. Only admitted log facts and their rooted content authorize
continuation.

`internal/run` drives the full stage graph to an operator interaction, terminal
outcome, interruption, or refusal within one invocation. Healthy calls settle
and publish their outcomes before a successor consumes them. A selected start
or effect that applies no change is a refusal, not a successful return that
needs another invocation.

Without a stage graph, `acceptedWaveEffectsOnly` can finish permitted admitted
effects and return internal progress. It does not dispatch fresh work or
construct a successor. That result is not a public command boundary.

## Review completion and captured contracts

A new run records its completion-graph identity at creation. Flow and response
contract selection read that captured identity, never the presence of a result
reference. Supported pending runs keep their captured choices and schemas.

`ReviewCompletionRecordV1` contains only its schema, final candidate ref, and
processing outcome. Its committing event is `artifact_published` at the
`review_completion` step. The reducer binds `CompletedReviewRef` there once, and
step closure supplies `stage_finished.outcome` as the single completion signal.
Do not interpret the retained `review` step's status or the record's existence
as a second stage-status signal.

Consumers read findings and attribution through the completion record's final
candidate, including its normalized preview. Earlier Review-step publications
remain append-only evidence and can precede an adjustment. The shared
`reviewAuthorityPinV8` accessor prefers completion and falls back to the approved
record for supported captured runs. It does not select the flow. The factual
LISTEN summary leaves `roster_frozen` false even though downstream consumers
can derive their exact selected roles and targets from the completed candidate.

`TestReviewCompletionNativePublicationRestarts` exercises original CLI log cuts
before and after the completion publication and at the following input
presentation. These are deliberate log cuts, not natural process-crash claims.
Keep exact result refs, assignment/attempt identity, call counts, idempotent
reopening, and the absence of synthetic answers covered.
`TestReviewCompletionNativeCapturedApprovalCompatibility` exercises a genuine
captured approval contract with the current executable. Keep this distinct from
new-run completion and from unsupported retired generations.

## Adding or changing a current stage

Start with a behavior test that fails on the existing path, then implement the
smallest vertical source change and run focused, affected, and required full
checks. Keep the following owners consistent:

1. Canonical response schema, strict decoder, generation projection, and semantic
   validator each prove a different property. Generated schema files are not
   the independent expected oracle. A model's submitted bytes are never
   repaired by searching stdout or extracting JSON from prose.
2. Configuration selects only captured ID-only prompts, appropriate target
   projections and current stage assets. An editable display affects its
   interaction but does not authorize new response actions or alter model
   requests. Unselected prompt fields do not authorize a call.
3. Requests cite exact selected input refs and authorizations. The run root
   records selected bytes and verified bundle/fixture binding before first
   dispatch. A changed original file or deleted user catalog must not change
   continuation. Check selected prompt bytes, source aliases and role targets at
   the **real** request consumer, not merely the prompt catalog.
4. Producers declare direct typed input/output roots before later consumers
   read them. The v2 log stores content before publishing its complete bounded
   event. New artifact refs require explicit writer, reducer, live reader,
   archive, report, and recovery coverage. Avoid retaining a request or
   reconstructing a selected frame as a replacement authority.
5. Operator-owned choices require one captured brief, one current response
   schema, and local Cue validation. Invalid Cues append nothing and leave
   pending evidence unchanged. Complete valid answers can have separate logged
   effects repaired on restart. Do not answer twice or automatically relaunch a
   started/uncertain inference attempt.

`internal/run/parallel_calls.go` holds fixed contiguous batches and original
positions. Review-control and downstream recovery use captured authorization
and stage capacity. Test held peers and cleanup for true overlap, capacity one,
finite batches, interruption, and never-started continuation. Counting goroutines
or asserting time alone does not prove the contract. The maximum tested native
client overlap is 32, not a global runtime or provider cap. Test that cross-scored
Options complete eligible generation before evaluation and that Aria's
generated-only mode makes no evaluator calls.

Test the Framing chorus at each configured member count, the separate
`options_input` choice, generated and authored option choices, and factual
reports with unavailable evidence. Cover no-build outcomes, stops, and partial
runs. `stage_finished.outcome` and typed output must distinguish completed partial-stage work from a no-build
terminal observation. Change a model-visible prompt or mapping only with an
independent semantic check against the exact candidate. Do not approve an
asset using expectations derived solely from its own generator.

Test public `sing` and `cue` journeys to their next boundary, including an
unchanged pending brief on re-entry. `TestAttachedRunToBoundaryJourneys` covers
these paths. Keep controller-death and cleanup-capacity checks in installed-process
tests. Removing extra invocations must preserve call counts,
generation-before-evaluation order, and physical cleanup limits.

### Counsel admission, authoring, and readback

`internal/run/framing_semantic_counsel_input_v8.go` assembles role-local tasks.
Keep each role's own admitted original ballot and aliases separate from peer
ballots. The shared actual questions and verbatim answers omit generated
role-position records, not question wording or operator qualifications.
Question generation and operator inspection still consume complete ballots.
Test the actual request and captured recovery task, not just the builder.

`DecodeProblemCounselV2` binds support aliases once at fresh ingress.
`ValidateAdmittedProblemCounselV2` checks local identities, an exactly-once
selected-finding partition, own-contribution bundle membership, and captured
per-priority ceilings. Each assessed item counts once at its priority across
all dispositions. Advice and bundles do not count, and roles do not pool limits.
These checks do not establish classification quality, answer sufficiency,
rationale truth, or citation truth.

`problem_presentation_v8.go` reads recorded typed contributions without fresh
admission. Every assessed item projects a partial candidate regardless of basis
or disposition, with purpose/outcome/boundaries absent. Bundles are separately
addressable suggestions, not candidate Problems. Candidate materialization must
require complete operator meaning for surviving or copied Problems. Provenance
binds the exact contribution/local-item pair, including a bundle, rather than
inferring relevance from text or finding overlap.

Keep the submitted `ProblemOptionsInputV1` unchanged through request projection
and the Implementation Brief. Do not inherit omitted advice, create exploration
slots from classifications or restrictions, or reassess accepted selections on
reopening. Preserve allocation in general and assigned modes and the barrier
between generation and evaluation. Cover these boundaries with
`Test055CounselActualRequests`, `Test055CounselRecoveryRoleLocal`,
`Test055PortfolioExplicitAuthoring`,
`Test055OptionsActualSelectedInput`, `Test055AcceptedSelectionReopen`, and
`Test055OptionsWaveHeldGenerationHoldsEvaluation`.
Recorded-evidence tests use values that fail fresh admission to detect accidental
re-admission by presentations, reports, live inspection, or archive readers.

## Storage, transport, and security tests

The layout is `<storage_root>/<run-id>/run-log.jsonl` plus run-local blobs.
The closed set of entry kinds and 65,536-byte line bound are invariants. Test torn tails,
collisions, source deletion, locks, failures between content capture and append,
and recovery of never-started authorized calls. The log reducer cannot open a
live source, dispatch a client or use a report as input.

Flat v3 archives contain `manifest.json`, `run-log.jsonl`, optional report, and
inventoried blobs. Test digest and length tamper, omitted refs, relocation,
reader nonmutation, and the 100-byte ASCII USTAR path bound. Archive admission
checks identity and content but does not promise live continuation would pass
its additional captured-cross-ref checks. The `fork` CLI must refuse without
reading source or creating destination. Do not document or test it as a working
restoration path.

On Linux and OS X, external clients receive environment variables from the
process that starts Chorus. Chorus does not list or record those variables in
run evidence. Clients can use those variables, including credentials, and can
send source and incur charges. The in-process fixture does not launch a client,
use credentials, or contact a provider. Test the exact launch and MCP record,
timeout and cancellation observations, redaction, and absence of credential or
provider work in the offline gate.

Keep read-only inspection and restart tests separate from live owner tests.
Reopening uses admitted facts. It cannot infer a missing supervision join or
restore authority to signal. Cover the exact same-target retry and the separate
onward-wave choice, including refusal when the request, member, or disclosed
risk no longer matches.

## Documentation and commit boundary

Use [Documentation workflow](documentation-workflow.md) for exact Git custody,
source-backed claims, deterministic doc checks, independent technical review, and
operator editorial review. Report functional defects for a separate
implementation task rather than trying to fix them through prose. Keep commits
limited to their authorized paths and do not merge, install, activate, or release
from passing local tests alone.

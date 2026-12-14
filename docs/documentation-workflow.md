# Documentation Workflow

Documentation changes use ordinary Git custody and evidence. There is no
separate queue, lease, workflow registry, semantic policy engine, or
documentation acceptance database.

## Choose the mode

Use **baseline** mode when establishing or comprehensively reconciling the current
product documentation. Inspect the complete accepted product surface at one exact
commit/tree, including command behavior, configuration, schemas, tests, package
ownership, and historical presentation material selected by the task.

Use **feature-diff** mode after a feature or merge. Bind one exact clean base and
head, inspect the complete changed-path/diff set, then follow affected public and
private contracts far enough to find documentation impact. Do not turn a feature
pass into an unrelated baseline rewrite.

Both modes end in either:

- one separately reviewed documentation-only commit, or
- explicit no-change evidence explaining why the inspected delta changes no
  documentation contract.

## Freeze Git custody first

Before authoring, record:

- repository and isolated worktree
- branch, exact base/head commits, and trees
- clean/known status
- in-scope paths and excluded unrelated changes
- authoring and reviewer identities
- commands that may access credentials, providers, billing, or remote resources

Do not clean, reset, stash, stage, commit, or absorb unrelated work. A changed base,
non-fast-forward integration, altered consumed interface, or unexpected path
invalidates the prior diff boundary and requires a new exact comparison.

## Discover documentation impact

Inspect three classes:

1. **Standalone user/developer pages** — navigation, commands, configuration,
   lifecycle, limitations, recovery, security, and examples.
2. **Public in-code documentation** — package ownership and stable exported
   contracts.
3. **Critical private orchestration comments** — only non-obvious ownership,
   invariant, failure, side-effect, or decision boundaries.

Generated files and tests can be evidence but are not automatically documentation
targets. An obvious helper does not need narration. Report functional or typing
defects as separate implementation work and keep them out of the documentation
patch.

## Establish claim authority

For every behavior claim, prefer exact current evidence in this order:

1. source and canonical schema
2. exact command output and checked-in configuration
3. behavior-covering tests/fixtures
4. deterministic offline probes from the exact candidate.

Historical design documents can improve organization, terminology, and examples
after source confirmation. They never prove current implementation. Separate
current behavior from future work in historical material. Confirm current claims
against exact evidence before documenting them, and link future work to an
existing or separately proposed Issue.

Fixture execution proves deterministic fixture behavior only. Generated schemas,
successful host execution, canonical admission, grounding, scores, and coverage retain their
narrow meanings and must not be restated as provider qualification or product
success.

## Describe operational effects directly

Where applicable, prose must say that an action:

- writes managed files or immutable evidence
- launches local child processes
- reads configured credential/model paths
- transmits selected source to providers
- can cause provider charges
- retains unredacted sensitive bytes
- changes remote resources

Do not encode these facts in a generalized posture registry. Live calls,
credential reads, release/tag operations, GitHub mutation, and other
security-sensitive commands require the exact separately recorded authority
applicable to the task.

## Author within a fixed scope

Freeze exact target paths and line budgets before editing. Write at the audience
level owned by each target. Prefer one canonical owner per concept plus links
from navigation pages. Remove or consolidate stale pages when compatibility does
not require a redirect.

Package comments explain what a package owns and where its authority stops.
Declaration/private comments explain only selected stable boundaries. Avoid
line-by-line mechanics, design archaeology, speculation, and duplicate prose.

Aider or another authoring assistant is optional. It receives only exact target
files and a controller-written prompt after scope is chosen. It cannot select
scope, establish truth, approve accuracy, stage/commit, or replace reviewers.
Provider/credential/billing effects must be disclosed and authorized before use.

## Run bounded automation

Repository-owned permanent documentation automation is limited to deterministic
checks for:

- local Markdown destinations
- heading anchors
- manifest-backed page and aggregate line limits

Run:

```sh
go run ./cmd/doccheck --root . \
  --manifest config/documentation-surfaces.yaml
git diff --check
```

Also run formatting, focused tests, and affected full suites required by the
change. Temporary claim-level scripts/probes may support one task but do not
become a semantic policy engine.

Automation proves syntax, paths, budgets, and named test behavior. It does not
replace human accuracy or editorial judgment.

## Apply separate review authorities

Before committing, obtain all three dispositions:

1. **Automated accuracy evidence** — links/anchors/sizes, source/config/schema
   checks, tests, and changed-path custody.
2. **Independent technical review** — a code-literate non-author reviews
   developer prose, package docs, and selected private comments against exact
   source. This reviewer cannot edit, approve its own findings, or authorize
   continuation.
3. **Operator editorial review** — the operator reviews every user-facing page
   and any public `--help` prose for clarity, emphasis, examples, and acceptable
   wording.

The controller classifies findings, applies one bounded correction wave, reruns
covering evidence, and records final dispositions. An automated pass does not
waive either human review.

## Commit and integration boundary

Commit accepted documentation separately from functional/integration changes
only after the applicable independent technical and operator editorial review.
Record exact parent, commit, tree, changed paths, verification logs, reviewer
identities, findings/dispositions, and any no-change rationale.

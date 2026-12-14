# Configuration Reference

Fresh `sing` selects three IDs/paths and optionally the **literal** fixture
selector. `--catalog` is not an external-file flag.

```text
chorus-review sing --profile ID --focus ID --review-bundle CLEAN_ABSOLUTE [--catalog fixture]
chorus-review sing --run RUN
```

The executable verifies its bundle. The Review Bundle specifies the run's
inputs, while user configuration selects storage and catalogs. Chorus does
not scan the repository for inputs. `sing --run` uses captured facts rather
than selectors for a new run.

## User configuration and bundle boundaries

A fresh `sing` reads `chorus-review/config.yaml` under the OS user configuration
directory. See [user configuration setup](operator-guide.md#set-up-the-bundle-and-user-configuration).
A configuration template is installed at
`share/chorus-review/config/user-config-seed/config-template.yaml`:

```yaml
configuration_version: 1
profiles_catalog: profiles.yaml
focuses_catalog: focuses.yaml
prompts_catalog: prompts.yaml
target_catalog: target-catalog.yaml
storage_root: /absolute/path/to/chorus-review-runs
```

Copy the verified seed to a user-owned configuration directory and create
`config.yaml` there. Set `storage_root` to a **clean absolute** path. The four
catalog file names above resolve relative to that configuration directory. The
seed's ordinary v4 target catalog contains no clients or aliases. Configuring
external clients/aliases is a separate operator-owned act. `--catalog fixture`
selects the verified bundled in-process fixture catalog instead of that user
target catalog and selects the verified managed fixture profile/focus/prompt
assets. Fixture profile and focus IDs carry `-fixture`. This mode does not
qualify or activate an external route.

The installed `profile-catalog-v4`, `focus-catalog-v2`, and
`prompt-catalog-v2` are generated from the checked-in canonical semantic source
and must be verified as complete bundle members. They are user-editable copies
in the seed for normal new-run selection. Do not edit a verified physical bundle
in place or treat an unverified generated file as its own expected oracle. An
active run captures the selected files byte for byte, so later edits to user
copies do not change that run.

## Presented Review Bundle

The installed `share/chorus-review/examples/review-bundle.yaml` corresponds to
`packaging/assets/review-bundle-v1.example.yaml`:

```yaml
review_bundle_version: 1
source_base_dir: /absolute/path/to/presented-sources
sources:
  - source_ref: feature-spec
    artifact_role: spec
    file: spec.md
  - source_ref: implementation-plan
    artifact_role: plan
    file: plan.md
  - source_ref: project-guidance-input
    artifact_role: project-guidance-input
    file: project-guidance-v1.yaml
project_guidance:
  type: cr-native
  source_ref: project-guidance-input
```

Use exactly one `file` or `blob_ref` per selected source. Relative files resolve
against `source_base_dir`. Source aliases `S1`, `S2`, ... follow source order.
The bundle does **not** contain `storage_root`. It is not an instruction to
write inside the presented project. Required focus roles remain: `spec` for
design review, `plan` for implementation readiness. Preparation checks those
required roles and selected plan support, but **does not enforce the focus's
optional-role list as a source-disclosure allowlist**. All selected Review
sources except the specially projected native guidance can reach requests.
Inspect the explicit Bundle before authorizing an external client. Selected
files are captured exactly. Chorus rejects missing files rather than searching
elsewhere or silently repairing them.

For goals, select the built-in `speckit` adapter or a
[registered goal mapping](#goal-mappings). Project guidance can use `speckit`
or one `cr-native` v1 YAML document under artifact role
`project-guidance-input`. Native guidance is captured but its raw YAML is
excluded from model-visible sources. Its bounded JSON projection supplies one
`project-guidance` source. Unknown fields, duplicate YAML keys, aliases/merge
keys, invalid refs, or excess size fail. Malformed selected guidance blocks
dispatch even when optional. The external authoring prompt is an example and
is never executed by Chorus.

Goal support and guidance are optional for Aria. Contrasto requires a goal
contract, while Ode requires both a goal contract and guidance.

## Goal mappings

A goal mapping extracts declared goals and non-goals from one selected
Markdown source. It can capture explicit goal priorities too. It does not
infer priorities or generate requirements and success criteria from prose.
Mappings are data, not executable plugins, and extraction makes no model call.

### Registration and selection

Register a mapping in user `config.yaml`:

```yaml
goal_adapters:
  - adapter_id: superpowers-plan
    file: goal-mappings/superpowers-plan.yaml
```

The `file` must be a clean relative path beneath the configuration directory.
Mapping IDs must match `[a-z][a-z0-9-]{0,63}` and be unique. The built-in
`speckit` ID is reserved and needs no registration.

Select the mapping in the Review Bundle, using a `source_ref` already listed
in `sources`:

```yaml
goal_contract:
  type: superpowers-plan
  source_ref: plan
```

Chorus reads only the selected definition file. Its `adapter_id` must match
the registered ID. An unknown ID or invalid selected definition stops
preparation rather than selecting a substitute.

### Definition format

A definition is one YAML document with `goal_mapping_version: 1`, an
`adapter_id`, a required `goals` rule, and an optional `non_goals` rule.
Unknown fields, duplicate keys, YAML anchors, aliases, and merge keys are rejected.
The source checkout includes two examples:

| Definition | Document layout |
| --- | --- |
| [superpowers-plan.yaml](../config/examples/goal-mappings/superpowers-plan.yaml) | One `**Goal:**` paragraph and a `## Non-Goals` list |
| [superpowers-design.yaml](../config/examples/goal-mappings/superpowers-design.yaml) | Lists under `## Goals` and `## Non-Goals` |

The plan definition reads:

```yaml
goal_mapping_version: 1
adapter_id: superpowers-plan
goals:
  select: field
  match: '^[ \t]*\*\*Goal:\*\*[ \t]*(?P<statement>.*)$'
non_goals:
  select: section_items
  heading: '## Non-Goals'
  match: '^[-*+][ \t]+(?P<statement>.*)$'
```

The design definition uses a section rule for goals as well:

```yaml
goals:
  select: section_items
  heading: '## Goals'
  match: '^[-*+][ \t]+(?P<statement>.*)$'
```

Each rule has a `select` and a `match` pattern. The two selectors handle
continuation differently:

- `field` finds one matching field line and includes subsequent lines until
  a blank line, heading, list marker, code fence, or end of file. A second
  matching field line is an error, even if its captured statement is blank.
  This selector rejects the `heading` key.
- `section_items` requires a level-two `heading` such as `## Goals`. It reads
  unindented `-`, `*`, or `+` items beneath that heading, with a space or tab
  after the marker. Each item-start line must match the pattern. Indented,
  nonblank lines continue an item, but another list marker, blank line,
  heading, code fence, or unindented prose ends its continuation. A new
  level-one or level-two heading ends the section. Heading text must match
  exactly after surrounding whitespace is removed.

Fenced code blocks are ignored. Repeated matching sections add items in
source order. Chorus removes indentation from continuation lines and joins
the fragments with one space, preserving the other captured text. Statements
containing only spaces or tabs are omitted. Each extracted item records its
source and inclusive line range.

Patterns use Go regular-expression syntax and must match the whole starting
line. Each pattern must have exactly one named `(?P<statement>...)` capture.
Both rules can also capture `ref`, and the goal rule can capture `priority`.
These values come from the starting line only. Other named or unnamed
captures and counted repetitions such as `a{2}` are rejected. Use `(?:...)`
for grouping that does not capture.

When the `ref` capture is absent or empty, goals receive `GOAL-1`, `GOAL-2`,
and so on, while non-goals receive `NG-1`, `NG-2`, and so on. The number is
the item's position in its collection, including items with explicit refs.
Duplicate refs across both collections are rejected. Captured priorities are
kept as written rather than converted to a fixed scale. A priority containing
only spaces or tabs is omitted.

### Limits

| Input or result | Maximum |
| --- | --- |
| Registrations per configuration | 32 |
| Definition file | 65,536 bytes |
| Rules per definition | One goal rule and one optional non-goal rule |
| Each pattern | 1,024 UTF-8 bytes |
| Selected source | 1,048,576 bytes |
| Goals and non-goals combined | 512 items |
| Derived contract JSON | 1,048,576 bytes |
| Mapping-specific diagnostic message | 512 UTF-8 bytes |

### Inspect results and diagnose failures

An invalid registration, unknown selected ID, or unreadable or invalid
definition prevents run preparation. The `sing` error identifies the problem
so you can correct the configuration or file before starting a new run.

If a run was created, open its report's **Plan support** section. It links the
plan-support record and the captured definition. The record's `goal_contract`
entry contains `state`, `selection`, `diagnostics`, and (when a contract was
produced) `contract_ref`. `listen --format json` lists artifact paths under
`evidence_locations`, including the definition with artifact type
`chorus-review.goal-mapping-definition.v1` and the derived goal contract.

| Diagnostic code | What to check |
| --- | --- |
| `source_unavailable` | The selected source could not be read. Check the captured source record and its original file or blob reference. |
| `decode_failed` | The selected source must be valid UTF-8. |
| `source_parse_failed` | Check the reported line for a second field occurrence or a section item that fails its pattern. |
| `contract_parse_failed` | Check for duplicate refs or an item-count or JSON-size limit. |

Source-decoding, extraction, and contract-construction messages name the
mapping and selected source and are limited to 512 UTF-8 bytes. The shared
`source_unavailable` message names the source. Missing or empty goals stop
the review when the profile requires them. Malformed content stops it even
when goals are optional. These stops occur before any model call.

Chorus captures the selected definition once and stores the derived contract
without rewriting its bytes. Later requests and continuation use that
captured contract, and archives retain the same evidence. Editing or deleting
the original files does not change an existing run's inputs.

## Profile and target selection

Current v4 profiles use ID-only prompt references, an explicit
`framing_strategy`, and per-stage `max_parallel_calls` for Review, Framing, and
Options. All packaged profiles use `component_preserving_chorus`. Aria has one
generalist Framing member, Contrasto has three members, and Ode has five. Each
profile allows up to 100 immediate questions. Options are
`framed_general` generated-only (Aria), `framed_general` cross-scored
(Contrasto), or `framed_assigned` cross-scored (Ode).

### Stage concurrency

Use `max_parallel_calls` to fit a stage's parallel calls to your account's cap
or model server's capacity. For example, `2` groups consecutive calls into
batches of up to two. `0` lets all calls in a family run in parallel. Packaged
limits are `0` for Review and Framing and `9` for Options (separately for
generation and evaluation).

The limit governs a stage in one run, not provider activity, earlier uncertain
work, or other runs. Recovery uses the captured limit. Edits affect new runs only.
See [Native attempts and overlap](recovery-and-evidence.md#native-attempts-and-overlap).

### Target catalog

Linux and OS X v27+ use the same v4 user catalog. Each `clients` entry registers
one launch profile with its executable path, wiring, templates, and limits.
Each `aliases` entry references a client and names its provider, API, model,
options, and supported generation projections. The review profile selects
aliases. Each enabled task needs a target that supports its projection.
Select the catalog in `config.yaml`, not with `--catalog /path`. See the
[route setup and launch templates](inference-clients.md#choose-a-route).

Counsel targets must support `problem-counsel-v2-shared`, which projects
`chorus-review.problem-counsel.v2`. Counsel uses prompt ID
`framing-problem-counsel-v1` (file `framing-problem-counsel-v1.md`). The filename
does not determine its content or response contract. Check custom prompt content
against the current Counsel task and response contract. Packaged asset coherence does
not update user-owned prompt files or activate an external route.

External clients receive environment variables from the process that starts
Chorus. Chorus does not list or record those variables in run evidence. Clients
can use those variables, including credentials, and can send source and incur
charges or consume subscription usage.

V4 profiles **must specify** `automatic_fallback_tolerance`. Contrasto and Ode
set `1`, while Aria sets `0`. Initial Review can advance to the next captured
target only if a launch or wiring failure counts as pre-inference and captured
fallback tolerance and cleanup checks permit it. That classification does not
prove no provider was contacted. Later failures wait for operator recovery.

### Per-attempt client limits

| Field in `clients[].limits` | Inclusive range | Unit |
| --- | --- | --- |
| `timeout_ms` | 1–3,600,000 | milliseconds |
| `term_grace_ms` | 0–30,000 | milliseconds |
| `max_stdout_bytes` | 1–16,777,216 | bytes |
| `max_stderr_bytes` | 1–4,194,304 | bytes |

These ranges govern admission of per-attempt settings. They are not defaults
or recommendations and do not set a run-wide, spending, or token budget.

When preparing a new run, Chorus reports every decoded out-of-range limit it can
identify in the selected user or verified packaged catalog, even for unused
clients. Messages follow catalog entry order and the field order above. Each
names the one-based `clients` entry, field, decoded integer, inclusive range,
and unit. The integer may differ from its YAML spelling.

Strict YAML parse or type errors cause a generic refusal without range checks.
If decoding succeeds, unrepresentable limits get a generic note alongside any
range messages or a generic refusal on their own. The diagnostic does not echo
raw catalog text, client refs, credentials, or underlying errors.

The schema requires all four fields. In YAML, omitted or null `term_grace_ms`
is zero. Missing or null timeouts or output limits can trigger a generic refusal.
Chorus refuses before creating a managed run or launching a client. After you
fix the limits, later checks such as alias validation can reveal other faults.

Chorus uses the run's captured settings when it resumes from waiting for
recovery. Later catalog edits do not change those settings.

## Captured calls and strictness

Before initial dispatch, the run records the exact selected config inputs,
source package, physical bundle binding, prompts, schemas, supported
projections, selected targets, and fixture binding when selected. Fresh requests
use `chorus-review.executor-request.v8`. A model-call binding identifies
context, generation projection, canonical decoder, and semantic policy. A
model-facing prompt projection is not canonical admission. Provider content
must pass generation, canonical, and semantic checks. Operator-supplied recovery
responses have no observed generation, but must still pass canonical and semantic
checks.

Selected custom prompt bytes are captured and used exactly as selected. Chorus
does not inspect prose or filenames to substitute a default prompt, and it does
not automatically overwrite user-owned prompts. Later calls use the run's
captured assets rather than changed user copies.

Inputs are validated before dispatch at their owning boundary. Unknown fields,
invalid identities, missing selected assets or unsupported projection bindings
refuse rather than choosing substitute configuration. The run log and its
rooted content supply later requests. See
[recovery and evidence](recovery-and-evidence.md).

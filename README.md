# Chorus Review

**Stop bad plans before they become bad code.**

One fluent answer is not enough for a plan that matters. LLMs make it easy to spin up reviewers with different perspectives, but each added model brings more detail, duplication, and decision fatigue. Chorus Review uses structured disagreement to turn that volume into the decisions with the most leverage, the stances that genuinely compete, and a map of the option space. It helps you make informed planning decisions while keeping the process useful, proportionate, and human-centered.

Chorus Review orchestrates multi-agent review through configurable roles (product, QA, operations, documentation, and more), review depths (a single-model second opinion, a deliberative chorus, or deep review), and focuses (such as design review or implementation readiness). The bundled pieces can be combined or changed to fit your workflow. Every stage records durable evidence so you can trace each decision and learn which review process fits your needs. Runs can be continued from their captured log or inspected through deterministic archives.

Chorus packages its orchestration engine as one native Go executable with user-editable prompts and configuration in a verified bundle. It is designed to be invoked from a coding agent in any development workflow that produces a detailed plan or specification before implementation. Chorus delegates model access to operator-installed inference clients. The available APIs, subscriptions, and models depend on the configured launch path.

## Review the plan you already have

**Plans in, plans out.** Chorus Review sits between planning stages. It reviews planning documents so you and your agent can align on a well-considered plan before that plan authorizes more detailed planning or implementation.

Chorus does not dictate your software development or brainstorm-to-plan workflows. It works with the artifacts you are already producing and gets you review evidence, operator decisions, and an Implementation Brief that your planning workflow can carry into the next version of the plan.

Each run captures a Review Bundle listing exact files and their roles (such as `spec`, `plan`, `tasks`, `research`, or `contract`). You can present planning documents from different workflows.

### Connect Chorus to your planning workflow

A supporting agent can prepare the configuration and review inputs. You choose the routes, authorize the run, and answer each Chorus decision.

1. **Configure your inference routes:** Register each installed client in your user target catalog. Define aliases for the provider, API, and model you want each client to use, then select those aliases in your review profile. See [Choose a route](docs/inference-clients.md#choose-a-route).
2. **Fit Chorus to your repository:** Map the goals and priorities in your planning documents, and provide the development conventions that proposed remediations should follow. The [operator guide](docs/operator-guide.md#use-goals-from-your-planning-documents) walks through a mapping setup.
3. **Prepare the Review Bundle:** List the files Chorus should review and the role each plays. Select the goals and project guidance needed for the review.
4. **Place Chorus at planning gates:** Teach your agent when to start a review and which Review Bundle, focus, and profile to use. Link to the packaged [agent operating instructions](docs/agent-operating-instructions.md) from your project's instructions (such as `AGENTS.md`).

As you use Chorus Review more, you can adjust everything from the options and types of reviews you run at different points, the role and instruction prompts sent to models during review steps, or even the presentation instructions for each interaction.

### Match the focus to the gate and the profile to the stakes

A **focus** tells each role what question the review must answer. A **profile** independently selects the breadth of perspectives and the depth of deliberation.  The packaged focuses are:

| Focus | Planning gate | Required input |
|---|---|---|
| `design-review` | Review the proposed behavior and design before tasking | `spec` |
| `implementation-readiness` | Review whether the implementation plan is ready to guide coding | `plan` |

The packaged profiles provide starting points at different levels of effort.

| Profile | Review shape | Deliberation shape |
|---|---|---|
| **Aria** | One required generalist | Single-member chorus Framing and generated-only Options |
| **Contrasto** | Six roles with at least five selected | Three-member component-preserving Framing and two-member peer-evaluated Options |
| **Ode** | Eight roles with at least six selected | Five-member component-preserving Framing and three-member peer-evaluated Options |

The packaged `radical_pragmatist` Review role is deliberately more than a code simplifier. It questions the decision one level above the proposed implementation—or the highest level still open at the current review gate—by asking whether the evidenced problem should be solved now, whether the chosen mechanism is necessary, and whether removal, reuse, a process change, human-operated control, or bounded experiment could meet the goal with less irreversible commitment. When implementation is justified, it seeks the smallest safe, reversible, evidence-producing intervention without treating necessary safety, reliability, compatibility, auditability, or operator-control machinery as waste.

Focus and profile are independent, so you can use any packaged depth at either planning gate. Assuming you use both review gates in your work, we suggest normal feature work use Contrasto for design and Aria for implementation. More consequential work upgrades to Ode for design and Contrasto for implementation, while simple projects use Aria for both so you at least get a second opinion. If you find you want more or less of the deliberative features for your workflows, you can change any of those around, edit them freely, build your own, or turn entire stages off for different reviews.

The packaged profiles also differ in how much planning context they require. Goals and project guidance are optional for Aria. Contrasto requires goals, while Ode requires both goals and project guidance. Changing a profile affects new runs, not runs already in progress.

## Turn many reviews into an actionable decision

A fresh run uses the selected Review Bundle and configured profile and focus. Chorus pauses at each operator-owned choice. Model responses never supply those answers.

1. **Review** collects independent structured concerns, normalizes and grounds them, and returns the result when its configured response requirements are met. Unresolved roles wait for operator-directed recovery. Completion records processing, not approval of the findings.
2. **Framing** starts with an input selection, independent ballots, and any questions for the operator. Each Counsel role assesses the selected findings using its own original ballot and the shared actual questions and answers. Assessments and optional bundles inform the operator, who authors and authorizes the selected Problems. Chorus records that portfolio and its sources in the completed Framing output.
3. Options starts with a separate selection of work from that completed output and explicit guidance on what to explore. If you know the solutions you want for some of the review outputs, generally because the Framing questions you answered cover the whole issue or because you have had your agent investigate some of the `investigation-lead` items from a Framing counsel recommendation and come to a conclusion that way, you can specify those solutions as part of the Options input. The remaining issues you want to explore should be outlined as problem definitions and submitted to Options along with any design tensions exposed earlier in the run. This is similar to [design it twice](https://github.com/mattpocock/skills/blob/main/skills/engineering/codebase-design/DESIGN-IT-TWICE.md) with the ability to specify the dimensions to explore per-problem. Option stage members generate candidate solutions for each open Problem submitted. Contrasto and Ode also evaluate one another’s candidates. The operator chooses one complete solution for each open Problem. A no-build selection at Options input ends the run before generation.
4. **Report or Stop** follows the planning handoff. The operator's one factual implementation-report answer records what happened, what remains uncertain, and the terminal disposition. The operator can instead stop without a report. Neither the brief nor a report approves implementation or proves verification succeeded.

```text
Review Bundle + captured configuration → Review → completed Review result
  → Framing input → ballots/questions/counsel/portfolio/compilation
  → completed Framing output → Options input
      no-build → terminal
      Stop → terminal
      open Problems
        → generation → evaluation (only if configured) → Choice
        → shared planning handoff
      all answers bound (no model calls or Choice)
        → shared planning handoff
Shared planning handoff → Implementation Brief (planning input)
  → Report or Stop → terminal
```

Review-only and Framing-only configurations have distinct completed-stage terminal paths. Stops, no-build outcomes, and failed or interrupted runs retain their different facts. See the [workflow](docs/review-workflow.md).

The [research context](docs/research-context.md) page discusses earlier design ideas and structured disagreement. Use the [review workflow](docs/review-workflow.md) for the current sequence.

## Keep models, mechanics, and human authority separate

Each participant has a different job.

- **Models** contribute independent concerns, framing judgments, implementation options, and (when configured) peer evaluations.
- **Chorus** captures exact inputs, admits structured responses, records failures, normalizes and grounds findings, enforces workflow boundaries, computes mechanical coverage and ordering, and preserves the evidence.
- **The operator** directs recovery, selects Framing and Options inputs, authorizes work, chooses solutions, and supplies factual external-work accounting and terminal meaning.

Model output informs consequential decisions but does not answer them. Mechanical grounding, coverage, and scores remain evidence rather than truth or approval.  Chorus does not edit the reviewed project, implement the resulting brief, verify citation truth, infer risk acceptance, or select an option for the operator.

Chorus also preserves unavailable, refused, malformed, empty, interrupted, and partial outcomes. It does not search prose for hidden JSON, silently repair a response, or treat missing feedback as agreement. Recovery is an explicit operator action. A profile can permit bounded automatic fallback only after outcomes classified as pre-inference failures. Because Chorus cannot verify whether a misconfigured client contacted a provider before its submission channel failed, enabling fallback authorizes every target and its possible usage in the captured chain.

## Inspect, continue, and compare the evidence

Each current live run keeps an authoritative `run-log.jsonl`, run-local content-addressed blobs, and an optional derived `report.md`. Continuation reduces admitted log facts with captured content and uses that log-derived view to select the next step. Original selected files and catalogs are not reread for normal continuation. Started or uncertain attempts are never automatically redispatched.

`listen` inspects a live run or verified archive without appending or launching work. `archive` creates a flat v3 `.chorus` package from the logged snapshot, reproducible for the same bytes. The current `fork` command refuses with `fork_restoration_deferred`. It does not create a child or restore an archive.

Archives retain exact, unredacted source, model, operator, and evidence bytes.  They may contain sensitive or proprietary material even though credential stores are excluded. Inspect and protect an archive before sharing it.

## Use your own inference clients

On Linux, register a client that can call Chorus's structured submission tool over MCP stdio. Pi uses the bundled Pi adapter instead. OS X v27+ uses the same user catalog and launch modes (tested on OS X 27.2).

You install the clients and set up authentication with them. Chorus starts clients with the inherited environment and writes local run evidence. Live calls can send selected sources and incur charges or consume subscription usage.

Use [stage batching](docs/configuration-reference.md#stage-concurrency) to group parallel calls so they fit your account's parallel request cap or local model server capacity. For example, `2` schedules calls in batches of up to two, while `0` lets all calls in the family run in parallel. The setting applies to a stage in one Chorus run, not to all activity at the provider.

## Command surface

To start a review, use a verified bundle and user configuration, then select a profile, a focus, and a Review Bundle. Add `--catalog fixture` to use the bundled offline fixture catalog.

```text
chorus-review sing --profile ID --focus ID --review-bundle CLEAN_ABSOLUTE [--catalog fixture]
```

| Command | Purpose |
|---|---|
| `sing` | Start an explicitly configured review or continue an existing run |
| `listen` | Inspect a live run or verified archive without changing it |
| `cue` | Commit an operator answer and advance to the next decision or outcome |
| `fork` | Currently refuses restoration and does not create a run |
| `archive` | Create a deterministic, no-replace portable evidence package |
| `verify-bundle` | Verify an installed bundle tree without changing it |

The internal `mcp-submit` subcommand serves the submission tool to launched inference clients and is not an operator command. Commands that change a run emit one compact JSON result on stdout. Progress, warnings, and diagnostics use stderr. `listen` provides human-readable and structured read-only views.

## Release use and source build

For a release archive, follow the README in your verified archive and check that release's notes for tested platforms, client/model combinations, outcomes, and gaps.

This source tree supports staging a relocatable, unarchived bundle on Linux amd64 and OS X v27+ (tested on OS X 27.2). Staging is a contributor procedure, not installation, and does not activate a live route. The OS X catalog tests use a local fixture and do not qualify a provider or account. The `--catalog fixture` mode works only with its fixed set of three test documents and makes no provider calls or credential reads. The user target-catalog seed is empty. Configure and separately authorize an external route before using it.

The module declares Go 1.26.0. These commands verify the source tree and build the executable and bundle stager. They are contributor procedures rather than release installation instructions.

```sh
mkdir -p bin
go mod verify
go test ./...
go test -race ./...
go vet ./...
go build -o bin/chorus-review ./cmd/chorus-review
go build -o bin/chorus-review-bundle ./cmd/chorus-review-bundle
go run ./cmd/doccheck --root . --manifest config/documentation-surfaces.yaml
```

Follow the [developer guide](docs/developer-guide.md#stage-an-isolated-offline-exercise) to stage a development bundle and optionally exercise it with the offline fixture.

## Documentation

- [Documentation index](docs/README.md)
- [Operator guide](docs/operator-guide.md)
- [Review workflow](docs/review-workflow.md)
- [Configuration reference](docs/configuration-reference.md)
- [Inference clients](docs/inference-clients.md)
- [Recovery and evidence](docs/recovery-and-evidence.md)
- [Developer guide](docs/developer-guide.md)
- [Architecture](docs/architecture.md)

## License

Chorus Review is free software distributed under the GNU General Public License, version 3 or (at your option) any later version. See [LICENSE](LICENSE) and [COPYRIGHTS](COPYRIGHTS).

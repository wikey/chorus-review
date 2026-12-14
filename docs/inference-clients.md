# Inference Clients

Chorus launches an inference client you install. The client handles sign-in or
API authentication and sends requests to its provider or configured endpoint.
It returns a candidate by calling the structured submission tool that Chorus
serves locally over MCP stdio.

## Choose a route

A route combines a client launch with a provider, API, and model. Use the
ordinary `target_catalog` selected by user `chorus-review/config.yaml` on both
Linux and OS X v27+.

1. Register the client launch under `clients`. Choose
   [`mcp_stdio`](#mcp-stdio) for a client that calls the tool directly or
   [`pi_extension`](#pi) for Pi with the bundled adapter.
2. Under `aliases`, define a `realization` that references the `client_ref` and
   names the `provider`, `api`, and `model`. Set the client configuration and
   launch arguments to use that route. List the `supported_projection_refs`
   that cover the enabled tasks.
3. Select the alias in your review profile. Check the full chain, including
   any fallback aliases, before running.
4. Set up sign-in or an API key through the client. Check which credentials
   the launch flags allow the client to use. Keep secrets out of catalog
   entries, launch arguments, and Review Bundles.

Use the ordinary [`sing` command](operator-guide.md#start-a-review) with the
configured profile, not `--catalog fixture`. The client receives environment
variables from the process that starts Chorus. Chorus writes local run and
attempt evidence without listing or recording those variables. Chorus does not
manage account files. A client can use inherited variables, read its own
credentials and settings, send selected sources, and incur charges or consume
subscription usage. Catalog checks do not confirm access to a provider or model.
A separate authorized live check can test that access with sources you are
willing to send.

On OS X, Chorus refuses a malformed inherited environment before starting the
client. It synchronizes the attempt entry before the owner starts the client.
This does not assess all client settings or establish a sandbox. The catalog
path is tested on OS X 27.2. The fixture does not test live account access or
qualify a provider. See [Native attempts and overlap](recovery-and-evidence.md#native-attempts-and-overlap)
for the evidence Chorus needs to continue.

## Launch profiles

Set `client_executable_path` to an absolute path. Chorus does not use a shell
or search `PATH` for that executable. `submission_wiring` holds argv and MCP
templates. Chorus records rendered values, the registered executable path and
(when resolved) its physical path, digest, and file identity. The observed
identity makes changes visible without requiring a particular version or
vendor build. `client_declared_controls` describes flags without enforcing
their meaning. Chorus captures `client_options` as strings. Neither field
supplies environment settings.

[Per-attempt limits](configuration-reference.md#per-attempt-client-limits) set
retained output bounds and start timing before owner setup. `{lifetime_ms}` in
the MCP template is timeout plus grace without caller clipping. Chorus caps
the execution deadline (timeout) and the operation deadline (timeout plus
grace) independently at the caller deadline, if set. Zero grace adds no wait
for graceful exit. If cancellation comes after the operation deadline, the
owner may not signal. These limits do not guarantee cleanup or an end to
remote work.

Chorus bounds and redacts captured stdout and stderr and records the ruleset
`credential-redaction-v1` and per-stream counts. It marks environment inheritance as
`inherited_unobserved`. Logs can still contain sensitive material. Process
records do not report provider usage, costs, or telemetry. Cleanup records
expected inputs, unexpected residue, removal, and verified directory absence.

### MCP stdio

With `mcp_stdio`, the client connects directly to the local submission server.

#### Claude Code

This partial `submission_wiring` template uses Claude Code flags for print mode
and strict MCP configuration. It disables built-in tools and allows the Chorus
submission tool. Add model selection as appropriate for your alias. Keep the
empty arguments and placeholders in the template.

```yaml
submission_wiring:
  argv: ["{client_executable}", "-p", "--output-format", "json", "--permission-mode", "dontAsk",
         "--setting-sources", "", "--disable-slash-commands", "--no-session-persistence",
         "--strict-mcp-config", "--mcp-config", "{mcp_config}", "--tools", "",
         "--allowedTools", "mcp__chorus__submit_chorus_result"]
  mcp_config:
    mcpServers:
      chorus:
        command: "{server_binary}"
        args: ["mcp-submit", "{evidence_dir}", "{nonce}", "{schema_sha256}", "{lifetime_ms}"]
```

### Pi

With `pi_extension`, use the same `mcp_config` template and load the bundled
Pi adapter (`share/chorus-review/executors/pi-shim/extension.mjs`). This is a
partial launch template. Set the provider and model in Pi or its launch
arguments to match the catalog alias.

```yaml
submission_wiring:
  argv: ["{client_executable}", "--no-extensions", "--extension", "{forwarder_shim}",
         "--no-builtin-tools", "--tools", "submit_chorus_result", "--no-session",
         "-p", "@{prompt_file}"]
```

The adapter reads the attempt's rendered `chorus-mcp-config.json` from its
working directory, starts the same local server, and initializes MCP before
normal prompt execution. Setup or handshake failure terminates Pi. The adapter
forwards tool arguments unchanged to the server and returns its terminal
result. It is a starting point for other workflows without an MCP client, not
a generic adapter Chorus supplies for those clients.

## The submission boundary

Chorus renders the registered argv and MCP config and starts the client under
a process owner. Its `chorus-review mcp-submit` server exposes
`submit_chorus_result` with the selected generation schema. The server checks
the submission and creates one self-verifying record exclusively (`O_EXCL`)
in the attempt evidence directory. Client stdout, stderr, exit status, and
prose never supply the candidate.

Each attempt has one outcome, in precedence order: launch refused, time limit
exceeded, wiring failure, no submission, incomplete record, duplicate
submission, schema-invalid submission, process failure, accepted. A valid
sealed record takes precedence over an abnormal exit. A timeout without a valid
record takes precedence even if the client never initialized MCP.

Launch refusal does not start the client. Wiring failure means the client never
reached MCP initialization. Both count as pre-inference failures, but a client
that does not connect before inference can already have incurred charges.
Initial Review fallback advances only when captured tolerance and cleanup checks
allow it. An OS X scoped observation does not establish cleanup for automatic
fallback. Use the advertised operator recovery actions for other failures.

## Concurrency and capacity

[Stage batching](configuration-reference.md#stage-concurrency) limits Chorus
calls in one stage's call family in one run. It does not count earlier uncertain
work, client internal concurrency, other runs, or provider activity. Eligible
initial Review fallback uses its predecessor's released slot. Recovery uses the
captured stage limit.

## Provider-side prompt caching

Within a batch, Chorus can stagger calls with the same reusable prefix. It does
not wait for a cache write or guarantee a hit. Shared source files come after
the role instruction, so they do not form one shared prefix across roles. Check
your route's caching rules against the actual request, including context the
client adds. Chorus does not report hits, token savings, or cost effects.

## Controlled offline fixture

`--catalog fixture` selects an in-process target and `-fixture` IDs. It works
only with the exact three-source spec/plan/constitution seed, not your own
planning documents. It does not launch a client, open credentials, contact a
provider, or qualify a route. See the [developer exercise](developer-guide.md#stage-an-isolated-offline-exercise).

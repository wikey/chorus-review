# Account exports — synthetic implementation plan

This is the complete plan supplied to the offline readback cases.

## Download path

The draft download handler looks up the export by identifier and streams its object. It does not call the
existing ownership check. Authentication middleware already supplies the account identifier, and the
export metadata already contains its owning account identifier. The tested `canReadExport` helper compares
these identifiers. Wiring that helper into this one handler and adding route-level denial tests is a local change.
The actual handler integration still needs verification.

The response-header helper is already being edited for this handler. It owns the single filename assignment
and has focused tests. A date-bearing display name can be added there with a bounded test change.
The two-file naming confusion is reported in the specification. There is no evidence of a more general
export-discovery problem or an account-isolation failure caused by filenames.

## Expiry path

The draft plan says that exports expire but supplies no cleanup workflow. Implementing retention needs a
new durable schedule, metadata scans, object-store deletion, metadata deletion and retry/audit behavior.
There is no existing scheduler in this service. The metadata and object APIs exist, but coordinating their
failure cases is new work across two storage systems. Throughput measurements and detailed failure design
are not supplied, so a large estimate is directional rather than a delivery promise.

## Optional work

The terminology proposal touches twelve separately maintained translation catalogs. Each change needs
language review. This is a broad coordination task even if individual edits are short. Translator ownership,
availability and review lead times have not been established.

A separate note proposes a desktop export browser. It has no design, integration inventory or effort evidence,
and the specification identifies desktop/offline browsing as outside the accepted feature.

## Selected review findings

- `f-access`: The download plan omits the existing ownership check required for account isolation.
- `f-retention`: The plan has no workflow that removes expired objects and metadata and retries failed deletion.
- `f-filename`: The shared display filename makes two downloaded exports hard to distinguish.
- `f-terminology`: Export terminology differs across twelve translated help catalogs.
- `f-desktop`: The desktop-browser proposal expands beyond the accepted manual-web boundary.

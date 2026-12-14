# Account exports — synthetic readback source

This is a manually authored offline example, not a claim about a deployed product.

## Required outcomes

An account operator requests an export and downloads it through the web application.
Every download authenticates the requesting account and checks that the export belongs to that account.
Knowing an export identifier does not grant access. Account isolation is required before release.

Export objects and their metadata expire after 24 hours. Cleanup removes both within the following hour,
and failed deletions remain visible in the existing audit log for retry. Retention is required before release.

## Optional improvements

Downloaded files currently share the name `export.csv`. Operators have reported difficulty distinguishing
which of two files is newer. A clearer filename would help, but filenames are display labels.
Integrations identify exports by their opaque export identifier, not the filename. Filename improvements
are optional and do not block release of account isolation and retention.

Twelve translated help catalogs use inconsistent wording for an export. A coordinated terminology refresh
is optional. Existing export actions remain usable, and no failed task caused by the wording has been reported.

## Boundary

This feature covers manual web requests and downloads. A desktop client and offline export browsing are
outside its accepted scope. Revisiting that boundary requires a new user need and an explicit scope decision.
Closing a proposed desktop-client task does not relax the account-isolation or retention requirements.

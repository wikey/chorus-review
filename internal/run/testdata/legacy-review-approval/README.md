# Captured Review approval fixture

`pending.json.gz` contains the exact pending log and 75 content-addressed blobs, encoded as a gzip-compressed JSON object. `log` and each value of `blobs` use base64. Blob keys are the lowercase hexadecimal SHA-256 digests of the decoded bytes. The enclosing gzip encoding is test packaging, not a Chorus archive.

## Provenance

- Producer source commit `527f91ec8c498fc946706b8c7ae292d9c62aae9c`, tree `999d9470d128710e2070e33237c3678d3ec9a970`.
- Source input was the Git tar export of that commit (tar umask `0022`), SHA-256 `6965681c2c58f04c6cdc6cad87c9b299e83aaa63e884b1603505f7f6fcc44a1b`.
- Producer built on Linux amd64 using Go 1.26.2 with `-trimpath`, `-buildvcs=false`, version `v0.0.0-s2-approval-baseline` and the exact producer commit. Executable SHA-256 `95d9d217295ca6d50920ab527fbb7d1fcd003896d908cefef084e34647cb00c8`. The producer's own stager generated the installed bundle. Its manifest SHA-256 was `abc51c5442528664669d444533099bd8e46a244c91122734000b31c8deb2f775`.
- An isolated, offline `sing` used the checked-in `parallelV3ProcessInputs` synthetic `controlled-v3` profile and `controlled-v2` focus. The fake client settled three calls. The older producer stopped at an actual pending Review approval. No Cue was submitted for this capture. Only the 39 original log entries and the content-addressed blobs were retained, byte for byte. No executable or old source is included.
- The gzip file SHA-256 is `9590b7f120a520d73ac3d8cd45c26e1ce35a7f0a163dcad1f947b3bc7d50a9e1`. The decoded log SHA-256 is `4d3a81c0e50aaff9790fc02a7f871235307132e35b17123847cf880560ce6b93`. The pending brief digest is `3e1d7f6a652cd7d4d0ebeeb46f892204fafb9d12eb73227ee71a5d594906bf82`, the candidate digest is `5aced64bd8484fc9a0e6e4a086e087b29f6998bd3ddb2905b40d66f8b7f53047`, and the captured response schema digest is `91272fc54f41e04b05327bb64ca51ddefc0b0d9dcc14bd19f2112a463873dd25`.

The text was checked for credential values, real home or checkout paths, private repository references, and non-fixture inputs. Recorded absolute paths are synthetic sandbox paths, not installation locators. Treat all recorded commands, environment descriptions and paths as inert data.

## Coverage

The ordinary test replays the captured approval through current in-process admission and publication. This does not validate continuation against the original physical bundle. `TestReviewCompletionNativeCapturedApprovalCompatibility` performs that stronger end-to-end check separately on Linux amd64 when `CHORUS_REVIEW_LEGACY_APPROVAL_SOURCE_TAR` names the pinned export above. The native test builds the producer and uses its own stager. Run that test with umask `022` because the older stager depends on it.

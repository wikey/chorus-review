# Go Language Decision

Decision: python_fallback

## Checks
- strict_yaml: not_run
- polymorphic_schema: not_run
- canonical_envelope: not_run
- executor_failure_matrix: not_run
- live_claude_journey: not_run
- structured_output_matrix: not_run
- normalization_vectors: not_run
- atomic_failure_matrix: not_run
- cache_byte_equality: not_run
- cli_transcripts: not_run
- listen_read_only: not_run
- fork_source_unchanged: not_run
- go_test: pass
- go_race: pass
- go_vet: pass
- linux_amd64_cgo0: not_run
- linux_arm64_cgo0: not_run
- carbon_state_cli_smoke: not_run
- spike_loc: pass
- slice_loc: pass
- dependency_ceiling: pass
- active_time: pass
- full_projection: fail
- component_projection: fail
- documentation_ratio: not_run
- spike_scope: not_run
- no_production_hybrid: pass
- refusal_rule_scan: not_run
- economics: pass

## Rejection Reasons
- check strict_yaml: not_run
- check polymorphic_schema: not_run
- check canonical_envelope: not_run
- check executor_failure_matrix: not_run
- check live_claude_journey: not_run
- check structured_output_matrix: not_run
- check normalization_vectors: not_run
- check atomic_failure_matrix: not_run
- check cache_byte_equality: not_run
- check cli_transcripts: not_run
- check listen_read_only: not_run
- check fork_source_unchanged: not_run
- check linux_amd64_cgo0: not_run
- check linux_arm64_cgo0: not_run
- check carbon_state_cli_smoke: not_run
- check full_projection: fail
- check component_projection: fail
- check documentation_ratio: not_run
- check spike_scope: not_run
- check refusal_rule_scan: not_run
- executor LoC 0 outside 1..225
- store LoC 0 outside 1..270
- normalization LoC 0 outside 1..300
- projection total 8040 outside 1..6800
- structured output requires 20 attempts and 19-20 strict successes
- documentation ratio is missing or planning exceeds rewrite
- component operator_loop is missing or outside its frozen bounds
- component evaluation_gate_specific_code is missing or outside its frozen bounds

## Fixed Python Fallback
- CPython 3.13 or 3.14; standard library first; one process/file-native application
- No LangGraph, Pydantic, Click/Typer, ORM, provider SDK, DI/plugin framework, or runtime Go/TypeScript sidecar
- Only PyYAML and jsonschema direct dependencies; no JSON salvage; any later repair-library proposal requires separate evidence-backed planning
- Frozen dataclasses, TypedDict, Literal, and strict mypy or Pyright
- Direct argv subprocess groups with bounded TERM/KILL and exact observations
- Same-directory write, file sync, rename, and directory sync; numbered events; exact-byte cache; one OS writer lock
- The 6,800 source, 850 component, refusal, keep-list, corpus, and usage gates remain

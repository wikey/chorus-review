# Chorus Review Run Report

<a id="identity-status"></a>
## 1. Identity and status

**Section state:** complete

- Run: `"a2b23b49-b1a3-4b3d-a235-0423bd240f4b"`
- Status: `"terminal"`
- State revision: `"30"` ([state](state.yaml))
- Log: [observations](log.jsonl), `"30"` entries
- Profile / focus: `"contrasto"` / `"implementation-readiness"`

<a id="inputs-configuration"></a>
## 2. Inputs and configuration

**Section state:** complete

Selected configuration is captured; source paths below are provenance only.

- Profile catalog: [review profiles E-000001](#evidence-e-000001)
- Inference catalog: [inference E-000002](#evidence-e-000002)
- Focus catalog: [focuses E-000003](#evidence-e-000003)
- Effective resolution: [resolution E-000004](#evidence-e-000004)
- Source `"feature-spec"` (`"spec"`): `"materialized"` [captured bytes E-000005](#evidence-e-000005); recorded path `"/tmp/TestJourneyFixtures1985186570/002/input/spec.md"`
- Source `"plan"` (`"plan"`): `"materialized"` [captured bytes E-000006](#evidence-e-000006); recorded path `"/tmp/TestJourneyFixtures1985186570/002/input/plan.md"`

<a id="execution-summary"></a>
## 3. Execution summary

**Section state:** complete

- `"review"` / `"review"`: `"completed"`; `"6"` attempts, `"2"` outputs, `"0"` diagnostics
  - Roster: required `"systems_architect, radical_pragmatist"`; min successful `"5"`; selected `"6"`; composition `"true"`; frozen `"true"`
  - Role `"systems_architect"`: state `"selected"`; result `"nonempty"`
  - Role `"product_manager"`: state `"selected"`; result `"nonempty"`
  - Role `"documentation_writer"`: state `"selected"`; result `"nonempty"`
  - Role `"qa_contracts_engineer"`: state `"selected"`; result `"nonempty"`
  - Role `"runtime_reliability_engineer"`: state `"selected"`; result `"nonempty"`
  - Role `"radical_pragmatist"`: state `"selected"`; result `"nonempty"`
  - Pin `"systems_architect"`: target `"pi-codex-gpt-5.6-sol-high"`; attempt [attempt E-000007](#evidence-e-000007)
  - Pin `"product_manager"`: target `"pi-opencode-go-deepseek-v4-flash-high"`; attempt [attempt E-000008](#evidence-e-000008)
  - Pin `"documentation_writer"`: target `"pi-opencode-go-hy3-high"`; attempt [attempt E-000009](#evidence-e-000009)
  - Pin `"qa_contracts_engineer"`: target `"pi-opencode-go-glm-5.3-high"`; attempt [attempt E-000010](#evidence-e-000010)
  - Pin `"runtime_reliability_engineer"`: target `"pi-opencode-go-deepseek-v4-flash-high"`; attempt [attempt E-000011](#evidence-e-000011)
  - Pin `"radical_pragmatist"`: target `"pi-opencode-go-glm-5.3-high"`; attempt [attempt E-000012](#evidence-e-000012)
  - Attempt `"chorus-review.review-attempt.v1"`: role `"systems_architect"`; target `"pi-codex-gpt-5.6-sol-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; findings `"1"`; planned `"2026-08-21T18:51:11.543566897Z"`; started `"2026-08-21T18:51:11.544492162Z"`; evidence [attempt E-000007](#evidence-e-000007)
  - Attempt `"chorus-review.review-attempt.v1"`: role `"radical_pragmatist"`; target `"pi-opencode-go-glm-5.3-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; findings `"1"`; planned `"2026-08-21T18:51:11.548566897Z"`; started `"2026-08-21T18:51:11.548655244Z"`; evidence [attempt E-000012](#evidence-e-000012)
  - Attempt `"chorus-review.review-attempt.v1"`: role `"qa_contracts_engineer"`; target `"pi-opencode-go-glm-5.3-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; findings `"1"`; planned `"2026-08-21T18:51:11.548566897Z"`; started `"2026-08-21T18:51:11.548685601Z"`; evidence [attempt E-000010](#evidence-e-000010)
  - Attempt `"chorus-review.review-attempt.v1"`: role `"runtime_reliability_engineer"`; target `"pi-opencode-go-deepseek-v4-flash-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; findings `"1"`; planned `"2026-08-21T18:51:11.548566897Z"`; started `"2026-08-21T18:51:11.548698385Z"`; evidence [attempt E-000011](#evidence-e-000011)
  - Attempt `"chorus-review.review-attempt.v1"`: role `"documentation_writer"`; target `"pi-opencode-go-hy3-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; findings `"1"`; planned `"2026-08-21T18:51:11.548566897Z"`; started `"2026-08-21T18:51:11.548666134Z"`; evidence [attempt E-000009](#evidence-e-000009)
  - Attempt `"chorus-review.review-attempt.v1"`: role `"product_manager"`; target `"pi-opencode-go-deepseek-v4-flash-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; findings `"1"`; planned `"2026-08-21T18:51:11.548566897Z"`; started `"2026-08-21T18:51:11.548677245Z"`; evidence [attempt E-000008](#evidence-e-000008)
- `"framing"` / `"framing"`: `"completed"`; `"4"` attempts, `"8"` outputs, `"0"` diagnostics
  - Attempt `"chorus-review.inference-attempt.v1"`: role `"systems_architect"`; target `"pi-codex-gpt-5.6-sol-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; evidence [attempt E-000013](#evidence-e-000013)
  - Attempt `"chorus-review.inference-attempt.v1"`: role `"systems_architect"`; target `"pi-codex-gpt-5.6-sol-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; evidence [attempt E-000014](#evidence-e-000014)
  - Attempt `"chorus-review.inference-attempt.v1"`: role `"documentation_writer"`; target `"pi-opencode-go-hy3-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; evidence [attempt E-000015](#evidence-e-000015)
  - Attempt `"chorus-review.inference-attempt.v1"`: role `"radical_pragmatist"`; target `"pi-opencode-go-glm-5.3-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; evidence [attempt E-000016](#evidence-e-000016)
- `"options"` / `"options"`: `"completed"`; `"4"` attempts, `"6"` outputs, `"0"` diagnostics
  - Attempt `"chorus-review.inference-attempt.v1"`: role `"systems_architect"`; target `"pi-codex-gpt-5.6-sol-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; evidence [attempt E-000017](#evidence-e-000017)
  - Attempt `"chorus-review.inference-attempt.v1"`: role `"radical_pragmatist"`; target `"pi-opencode-go-glm-5.3-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; evidence [attempt E-000018](#evidence-e-000018)
  - Attempt `"chorus-review.inference-attempt.v1"`: role `"systems_architect"`; target `"pi-codex-gpt-5.6-sol-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; evidence [attempt E-000019](#evidence-e-000019)
  - Attempt `"chorus-review.inference-attempt.v1"`: role `"radical_pragmatist"`; target `"pi-opencode-go-glm-5.3-high"`; source `"fresh"`; availability `"provider_content"`; parse `"parsed"`; cache `"published"`; evidence [attempt E-000020](#evidence-e-000020)
- `"implementation-disposition"` / `"evidence"`: `"completed"`; `"0"` attempts, `"6"` outputs, `"0"` diagnostics

<a id="findings"></a>
## 4. Findings

**Section state:** complete

Normalized finding set: [evidence E-000021](#evidence-e-000021).
- `"finding-v1-432230bf4a5178b2dbc4963e3916e4d118d9b4ffdc82a61c8ad915ebf931da2e"` (`"low"`): `"Fixture finding for systems_architect"` — `"Fixture concern."`
  - Grounding `"0"`: `"verbatim"` at `"plan"` lines `"1"`–`"1"`
- `"finding-v1-b6afefa619f398fb03a202a6453b7526cde973744d3d0cd3b9e6db36d03eea91"` (`"low"`): `"Fixture finding for product_manager"` — `"Fixture concern."`
  - Grounding `"0"`: `"verbatim"` at `"plan"` lines `"1"`–`"1"`
- `"finding-v1-277910557f12964d67185e20a038ea606843c7a9a1bd4a9bb95911ab04371a8c"` (`"low"`): `"Fixture finding for documentation_writer"` — `"Fixture concern."`
  - Grounding `"0"`: `"verbatim"` at `"plan"` lines `"1"`–`"1"`
- `"finding-v1-e830f73480481ebedd352e4d01f9bc998996adca1e1ff08dfb7564305e95b997"` (`"low"`): `"Fixture finding for qa_contracts_engineer"` — `"Fixture concern."`
  - Grounding `"0"`: `"verbatim"` at `"plan"` lines `"1"`–`"1"`
- `"finding-v1-3a4c295ed085ace419867d8651ff7f05146441d367469e960d0682a2c552d6c7"` (`"low"`): `"Fixture finding for runtime_reliability_engineer"` — `"Fixture concern."`
  - Grounding `"0"`: `"verbatim"` at `"plan"` lines `"1"`–`"1"`
- `"finding-v1-776049315e819926ce495f00c1ad3a18c0f24323f3276576c8dcb418d48dc9f3"` (`"low"`): `"Fixture finding for radical_pragmatist"` — `"Fixture concern."`
  - Grounding `"0"`: `"verbatim"` at `"plan"` lines `"1"`–`"1"`

<a id="grouping-selection"></a>
## 5. Grouping and framing-member selection

**Section state:** complete

Initial grouping: [evidence E-000022](#evidence-e-000022); `"6"` units.
Predicted dissent-likelihood selection: [evidence E-000023](#evidence-e-000023). Eligible `"systems_architect, product_manager, documentation_writer, qa_contracts_engineer, runtime_reliability_engineer, radical_pragmatist"`; selected `"systems_architect, documentation_writer, radical_pragmatist"`; excluded/unknown `"none"`.
- Step `"1"`: selected before `"none"`; chose `"systems_architect"`; reason `"required"`; nearest `"zero vector"`; aggregate `"exclusive_low=10"`
- Step `"2"`: selected before `"systems_architect"`; chose `"radical_pragmatist"`; reason `"required"`; nearest `"zero vector"`; aggregate `"exclusive_low=10"`
- Step `"3"`: selected before `"systems_architect, radical_pragmatist"`; chose `"documentation_writer"`; reason `"farthest_first"`; nearest `"exclusive_low=2"`; aggregate `"exclusive_low=10"`

<a id="framing"></a>
## 6. Ballots, dissent, and operator frame

**Section state:** complete

- Parseable ballot evidence: `"3"`
- Framing record: [evidence E-000024](#evidence-e-000024); consensus units `"3"`; contested units `"3"`
- Operator frame: [evidence E-000025](#evidence-e-000025); objective `"Implement the fixture."`; groups `"1"`; constraints `"0"`

<a id="plan-support"></a>
## 7. Plan support

**Section state:** complete

Plan-support record: [evidence E-000026](#evidence-e-000026).
- `"goal_contract"`: requirement `"required"`; state `"present"`; diagnostics `"0"`
- `"project_guidance"`: requirement `"optional"`; state `"unrequested"`; diagnostics `"0"`

<a id="options-choice"></a>
## 8. Options and operator choice

**Section state:** complete

- Group `"frame-group-000001"`: [options evidence E-000027](#evidence-e-000027); candidates `"4"`; visible `"4"`; member failures `"0"`
- Operator choice `"option-choice-000001"` for `"frame-group-000001"`: origin `"listed"`; selected `"candidate-000001"`. [evidence E-000028](#evidence-e-000028)
Implementation Brief `"implementation-brief-000001"` contains `"3"` addressable elements. [evidence E-000029](#evidence-e-000029)

<a id="implementation-disposition"></a>
## 9. Implementation disposition

**Section state:** complete

Implementation Brief handoff: [evidence E-000029](#evidence-e-000029).
Disposition matrix: [evidence E-000030](#evidence-e-000030). Coverage `"3"` expected / `"3"` received; complete `"true"`.
- Missing: `"none"`; duplicate: `"none"`; unknown: `"none"`
- `"element-000001"`: `"implemented"`; citations `"0"`; remaining risks `"none"`; introduced risks `"none"`
- `"element-000002"`: `"implemented"`; citations `"0"`; remaining risks `"none"`; introduced risks `"none"`
- `"element-000003"`: `"implemented"`; citations `"0"`; remaining risks `"none"`; introduced risks `"none"`

<a id="terminal"></a>
## 10. Terminal response

**Section state:** complete

Terminal evidence: [evidence E-000031](#evidence-e-000031).
- Disposition: `"completed"`
- Rationale: `"fixture completed"`
- Accepted risks: `"none"`

<a id="unresolved"></a>
## 11. Unresolved and unavailable facts

**Section state:** complete

No unresolved or unavailable fact is recorded.

<a id="evidence-index"></a>
## 12. Evidence index

**Section state:** complete

<a id="evidence-e-000001"></a>
### E-000001 — chorus-review.review-profiles-catalog.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:53cb1c2ecc3a8a614d0b7fb7b27f736186caa6901fadedfa52098007701ae60b"` / `"12825"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/53/cb1c2ecc3a8a614d0b7fb7b27f736186caa6901fadedfa52098007701ae60b)

<a id="evidence-e-000002"></a>
### E-000002 — chorus-review.inference-catalog.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:ede493150ff977ad1a24412a93d204004984c8a6916a7fbe678af812b44db3be"` / `"1057"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ed/e493150ff977ad1a24412a93d204004984c8a6916a7fbe678af812b44db3be)

<a id="evidence-e-000003"></a>
### E-000003 — chorus-review.focus-catalog.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:27cba2ca5317558e995753301c57d5b7c39231b213336ed52169cab9f1ba8a4e"` / `"586"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/27/cba2ca5317558e995753301c57d5b7c39231b213336ed52169cab9f1ba8a4e)

<a id="evidence-e-000004"></a>
### E-000004 — chorus-review.configuration-resolution.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:0264e08fa03065cc809a8ffeec6b61ebea034e504e43fc925a7a9f9ce12fce18"` / `"9009"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/02/64e08fa03065cc809a8ffeec6b61ebea034e504e43fc925a7a9f9ce12fce18)

<a id="evidence-e-000005"></a>
### E-000005 — chorus-review.source-content.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:515824d9dbcd9adb8ed457520005269359fba1128f00a699e910f579a1d4334d"` / `"88"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/51/5824d9dbcd9adb8ed457520005269359fba1128f00a699e910f579a1d4334d)

<a id="evidence-e-000006"></a>
### E-000006 — chorus-review.source-content.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:ce4fe3e9158a7c2b1fc813a13a54f87958e3eebaa6050de4d1d11f2817968fd3"` / `"14"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ce/4fe3e9158a7c2b1fc813a13a54f87958e3eebaa6050de4d1d11f2817968fd3)

<a id="evidence-e-000007"></a>
### E-000007 — chorus-review.review-attempt.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:2647c37f8736b9b1d7de5adfac8aa49688ad382aa304391b9594e199f3be40fc"` / `"2396"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/26/47c37f8736b9b1d7de5adfac8aa49688ad382aa304391b9594e199f3be40fc)
- Semantic refs: `"attempt-systems_architect-0001"`

<a id="evidence-e-000008"></a>
### E-000008 — chorus-review.review-attempt.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:c8efe4c0db4562b00978b7c26720a219697f0755f65192e6ed5f11ad26e6510a"` / `"2451"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/c8/efe4c0db4562b00978b7c26720a219697f0755f65192e6ed5f11ad26e6510a)
- Semantic refs: `"attempt-product_manager-0001"`

<a id="evidence-e-000009"></a>
### E-000009 — chorus-review.review-attempt.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:4edca40de4201b7a0f6c512557d5e9b7d53d1946b9c8e65dd5d115de78ffd1a9"` / `"2433"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/4e/dca40de4201b7a0f6c512557d5e9b7d53d1946b9c8e65dd5d115de78ffd1a9)
- Semantic refs: `"attempt-documentation_writer-0001"`

<a id="evidence-e-000010"></a>
### E-000010 — chorus-review.review-attempt.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:21f87f1446387e4d0c6a674cda94fa49953b2b8d3ddf5b1f7a64a05b9db13ecc"` / `"2443"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/21/f87f1446387e4d0c6a674cda94fa49953b2b8d3ddf5b1f7a64a05b9db13ecc)
- Semantic refs: `"attempt-qa_contracts_engineer-0001"`

<a id="evidence-e-000011"></a>
### E-000011 — chorus-review.review-attempt.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:56fe0957ed45405ece3efffc25fa0824080ecbaff1a2c4ddfa4f24b446ff31ce"` / `"2477"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/56/fe0957ed45405ece3efffc25fa0824080ecbaff1a2c4ddfa4f24b446ff31ce)
- Semantic refs: `"attempt-runtime_reliability_engineer-0001"`

<a id="evidence-e-000012"></a>
### E-000012 — chorus-review.review-attempt.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:7c90eae8f440c50bf2a7987a217751ebebcb61c575f0228ff43a1dce93c0ad1b"` / `"2437"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/7c/90eae8f440c50bf2a7987a217751ebebcb61c575f0228ff43a1dce93c0ad1b)
- Semantic refs: `"attempt-radical_pragmatist-0001"`

<a id="evidence-e-000013"></a>
### E-000013 — chorus-review.inference-attempt.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:8a5c761556112dc0707cdf9d7afb1abe2a7ac52826d33da9477f2412c1b9929d"` / `"1223"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/8a/5c761556112dc0707cdf9d7afb1abe2a7ac52826d33da9477f2412c1b9929d)
- Semantic refs: `"attempt-framing-grouping"`

<a id="evidence-e-000014"></a>
### E-000014 — chorus-review.inference-attempt.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:e48160ab98832570934f8de38d6a653bd9dc916afbec960b1391a2773a72391c"` / `"1257"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/e4/8160ab98832570934f8de38d6a653bd9dc916afbec960b1391a2773a72391c)
- Semantic refs: `"attempt-framing-ballot-systems_architect"`

<a id="evidence-e-000015"></a>
### E-000015 — chorus-review.inference-attempt.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:1efe64f80fc5be88afd701ce88561866ef7b823f0c7d1c06fac83b88dd2b4db1"` / `"1264"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/1e/fe64f80fc5be88afd701ce88561866ef7b823f0c7d1c06fac83b88dd2b4db1)
- Semantic refs: `"attempt-framing-ballot-documentation_writer"`

<a id="evidence-e-000016"></a>
### E-000016 — chorus-review.inference-attempt.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:330c9ccb27cbfc5868a9d9030b94666609f9fc4624bd8260d9123c1158a8d729"` / `"1262"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/33/0c9ccb27cbfc5868a9d9030b94666609f9fc4624bd8260d9123c1158a8d729)
- Semantic refs: `"attempt-framing-ballot-radical_pragmatist"`

<a id="evidence-e-000017"></a>
### E-000017 — chorus-review.inference-attempt.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:3079fa2e99e5d2363baae2819ee9d79bac3a84809f0e4e4693df5f214a95423e"` / `"1269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/30/79fa2e99e5d2363baae2819ee9d79bac3a84809f0e4e4693df5f214a95423e)
- Semantic refs: `"attempt-options-generate-001-systems_architect"`

<a id="evidence-e-000018"></a>
### E-000018 — chorus-review.inference-attempt.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:5bffcdbaa6d04d463d2e94b892f961bacc510b8d16586ce218daa4e37fe443ef"` / `"1274"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/5b/ffcdbaa6d04d463d2e94b892f961bacc510b8d16586ce218daa4e37fe443ef)
- Semantic refs: `"attempt-options-generate-001-radical_pragmatist"`

<a id="evidence-e-000019"></a>
### E-000019 — chorus-review.inference-attempt.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:fa1d064d11f05a6dbbaa2892ce2b166a9e466350c32db83e0d58994a05e1c8d0"` / `"1269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/fa/1d064d11f05a6dbbaa2892ce2b166a9e466350c32db83e0d58994a05e1c8d0)
- Semantic refs: `"attempt-options-evaluate-001-systems_architect"`

<a id="evidence-e-000020"></a>
### E-000020 — chorus-review.inference-attempt.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:53072906110f1ee4a02b7b09621df50927904301d0cb093831b4a55695cf509a"` / `"1274"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/53/072906110f1ee4a02b7b09621df50927904301d0cb093831b4a55695cf509a)
- Semantic refs: `"attempt-options-evaluate-001-radical_pragmatist"`

<a id="evidence-e-000021"></a>
### E-000021 — chorus-review.normalized-findings.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:a48d97bbd949e8507f524b1ba97da21e4c1738b5fdc3cc79ac22f7096221413a"` / `"3784"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/a4/8d97bbd949e8507f524b1ba97da21e4c1738b5fdc3cc79ac22f7096221413a)
- Semantic refs: `"finding-v1-432230bf4a5178b2dbc4963e3916e4d118d9b4ffdc82a61c8ad915ebf931da2e, finding-v1-b6afefa619f398fb03a202a6453b7526cde973744d3d0cd3b9e6db36d03eea91, finding-v1-277910557f12964d67185e20a038ea606843c7a9a1bd4a9bb95911ab04371a8c, finding-v1-e830f73480481ebedd352e4d01f9bc998996adca1e1ff08dfb7564305e95b997, finding-v1-3a4c295ed085ace419867d8651ff7f05146441d367469e960d0682a2c552d6c7, finding-v1-776049315e819926ce495f00c1ad3a18c0f24323f3276576c8dcb418d48dc9f3"`

<a id="evidence-e-000022"></a>
### E-000022 — chorus-review.grouping.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:9b715029b41764bd64709f968f80d59169b54eadfde996ee245395c6c333c52e"` / `"1670"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/9b/715029b41764bd64709f968f80d59169b54eadfde996ee245395c6c333c52e)
- Semantic refs: `"unit-000001, unit-000002, unit-000003, unit-000004, unit-000005, unit-000006"`

<a id="evidence-e-000023"></a>
### E-000023 — chorus-review.framing-selection.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:9e268f29a9a2b94166766c4b5b85d659bbbd2d68c725178c2665e6be20dd4bc6"` / `"5629"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/9e/268f29a9a2b94166766c4b5b85d659bbbd2d68c725178c2665e6be20dd4bc6)

<a id="evidence-e-000024"></a>
### E-000024 — chorus-review.framing-record.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:134cc569d4a7f8019e6fb54ae3d4413ea6767996f5ef47aae52fc1660d07db2f"` / `"690"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/13/4cc569d4a7f8019e6fb54ae3d4413ea6767996f5ef47aae52fc1660d07db2f)

<a id="evidence-e-000025"></a>
### E-000025 — chorus-review.decision-frame.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:b864cdbc07f83bf63439d7d63f3e2fb9a104a2defa54c60a60bc92172aaa92cf"` / `"1015"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/b8/64cdbc07f83bf63439d7d63f3e2fb9a104a2defa54c60a60bc92172aaa92cf)
- Semantic refs: `"frame-group-000001"`

<a id="evidence-e-000026"></a>
### E-000026 — chorus-review.plan-support.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:ed42904e90337df9820281ad3eee7e912868b976a9afbf09eaf5a09db961a21a"` / `"417"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ed/42904e90337df9820281ad3eee7e912868b976a9afbf09eaf5a09db961a21a)

<a id="evidence-e-000027"></a>
### E-000027 — chorus-review.options-record.v1
- Content ref: `"sha256:57e32f26de75e029b97f9ffe710313cdea1b45b727c185cf3445b9d9d7a124b5"` / `"2933"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/57/e32f26de75e029b97f9ffe710313cdea1b45b727c185cf3445b9d9d7a124b5)
- Semantic refs: `"frame-group-000001, candidate-000001, candidate-000002, candidate-000003, candidate-000004"`

<a id="evidence-e-000028"></a>
### E-000028 — chorus-review.option-choice.v1
- Content ref: `"sha256:d5a4c98fb9160b8b58136faf1f80d37896bc3ce48dd6f53629087ffedae42093"` / `"369"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/d5/a4c98fb9160b8b58136faf1f80d37896bc3ce48dd6f53629087ffedae42093)
- Semantic refs: `"option-choice-000001, frame-group-000001"`

<a id="evidence-e-000029"></a>
### E-000029 — chorus-review.implementation-brief.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:b5fc8d6e4d48b68312cadad48f689b97b3349613575758c6cb1ed2259d1f1ae4"` / `"1400"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/b5/fc8d6e4d48b68312cadad48f689b97b3349613575758c6cb1ed2259d1f1ae4)
- Semantic refs: `"implementation-brief-000001, element-000001, element-000002, element-000003"`

<a id="evidence-e-000030"></a>
### E-000030 — chorus-review.disposition-matrix.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:dd318becac340edc720f1df6a535456bb0ab019a40b96accee2cb670469056bd"` / `"930"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/dd/318becac340edc720f1df6a535456bb0ab019a40b96accee2cb670469056bd)
- Semantic refs: `"implementation-brief-000001, element-000001, element-000002, element-000003"`

<a id="evidence-e-000031"></a>
### E-000031 — chorus-review.terminal-response.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:e3d1f88a3121008c38f6eda30e6bf3a6236472e59abdbf2c74a10dd1f6039971"` / `"166"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/e3/d1f88a3121008c38f6eda30e6bf3a6236472e59abdbf2c74a10dd1f6039971)

<a id="evidence-e-000032"></a>
### E-000032 — chorus-review.cue-response.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:0048bb5e363dc16167edf3010ac10de71dbacb6d11c2804647a00baa0ff9ec19"` / `"864"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/00/48bb5e363dc16167edf3010ac10de71dbacb6d11c2804647a00baa0ff9ec19)

<a id="evidence-e-000033"></a>
### E-000033 — chorus-review.wrapper-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:01b52704f177d957224d3f0737c7983344c88002f04063965ebb5b1bc9b8f9ef"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/01/b52704f177d957224d3f0737c7983344c88002f04063965ebb5b1bc9b8f9ef)

<a id="evidence-e-000034"></a>
### E-000034 — chorus-review.process-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:025e2420cf2ea289bc97efe94a0002a04957e3cf2314274b3b31f41844fb9084"` / `"47258"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/02/5e2420cf2ea289bc97efe94a0002a04957e3cf2314274b3b31f41844fb9084)

<a id="evidence-e-000035"></a>
### E-000035 — chorus-review.process-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:056909206245ae98d20138ecb83577d7629a527e1786407be7532cb53e8949d3"` / `"18098"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/05/6909206245ae98d20138ecb83577d7629a527e1786407be7532cb53e8949d3)

<a id="evidence-e-000036"></a>
### E-000036 — chorus-review.provider-content.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:07b8894cc08eb6357c5816cb4c3b0b45ada1371f459507aa9cac2081e5eeebeb"` / `"263"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/07/b8894cc08eb6357c5816cb4c3b0b45ada1371f459507aa9cac2081e5eeebeb)

<a id="evidence-e-000037"></a>
### E-000037 — chorus-review.wrapper-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:094c8a1ab790a27a3cfd1d8bc6b3bd8d23d551280ca4bbef5ecb9aa09bc9a617"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/09/4c8a1ab790a27a3cfd1d8bc6b3bd8d23d551280ca4bbef5ecb9aa09bc9a617)

<a id="evidence-e-000038"></a>
### E-000038 — chorus-review.review-resolution-display-prompt.v1
- Content ref: `"sha256:1144434584022088624e6a39dd85ddbf14d1701f55b22858e7224667ed13bbdc"` / `"267"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/11/44434584022088624e6a39dd85ddbf14d1701f55b22858e7224667ed13bbdc)

<a id="evidence-e-000039"></a>
### E-000039 — chorus-review.referenced-evidence.v1
- Content ref: `"sha256:11d777487ede4a8a9c8b5c23e6338cbeae39b1693f1044485dd44202df554172"` / `"814"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/11/d777487ede4a8a9c8b5c23e6338cbeae39b1693f1044485dd44202df554172)

<a id="evidence-e-000040"></a>
### E-000040 — chorus-review.schema.v4-framing-ballot-response-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:1476ea823fef08782d5dc703885882a376cb11d90ea9fa4a804773614813a491"` / `"1075"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/14/76ea823fef08782d5dc703885882a376cb11d90ea9fa4a804773614813a491)

<a id="evidence-e-000041"></a>
### E-000041 — chorus-review.stage-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:1596deedbded2fe4b93ae5daa0966b081127546ae7f9cc4eeb2ae08fd0dc8001"` / `"16927"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/15/96deedbded2fe4b93ae5daa0966b081127546ae7f9cc4eeb2ae08fd0dc8001)

<a id="evidence-e-000042"></a>
### E-000042 — chorus-review.stage-structured-value.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:1602a18af9d4b584167b00381daf23c4c6c049cecf752f29c8ef104c92c98028"` / `"818"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/16/02a18af9d4b584167b00381daf23c4c6c049cecf752f29c8ef104c92c98028)

<a id="evidence-e-000043"></a>
### E-000043 — chorus-review.stage-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:1684e9de9bce01ffb370aa69358ccc3fcc2d6addd0ea166c758fc081c4cffbdd"` / `"16190"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/16/84e9de9bce01ffb370aa69358ccc3fcc2d6addd0ea166c758fc081c4cffbdd)

<a id="evidence-e-000044"></a>
### E-000044 — chorus-review.prompt.option-choice-display@1.0.0, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:17005e5493353d17def13c9813cb0ff02a7e712eb6ab8a268b1146893a2691e9"` / `"237"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/17/005e5493353d17def13c9813cb0ff02a7e712eb6ab8a268b1146893a2691e9)

<a id="evidence-e-000045"></a>
### E-000045 — chorus-review.executor-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:1a54b0b24226d7cc09d5394215d85620534add3363b2b0730843cf6d5326477c"` / `"34556"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/1a/54b0b24226d7cc09d5394215d85620534add3363b2b0730843cf6d5326477c)

<a id="evidence-e-000046"></a>
### E-000046 — chorus-review.stage-call-plan.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:1f0f606da5762aefb35d07f7be1efb716a75a62cca7efa7e06aea8ff87e7e6f9"` / `"449"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/1f/0f606da5762aefb35d07f7be1efb716a75a62cca7efa7e06aea8ff87e7e6f9)

<a id="evidence-e-000047"></a>
### E-000047 — chorus-review.referenced-evidence.v1
- Content ref: `"sha256:202ddfb33d1e18537ac979d84e2d4cfdc5e7a2d93f67bc90d73d4a9e91e70df9"` / `"818"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/20/2ddfb33d1e18537ac979d84e2d4cfdc5e7a2d93f67bc90d73d4a9e91e70df9)

<a id="evidence-e-000048"></a>
### E-000048 — chorus-review.implementation-disposition-facts.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:20b7a8d03ac22f336547d041e7860c207726d67320d12e69ac8dee6bbcc3a8ce"` / `"273"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/20/b7a8d03ac22f336547d041e7860c207726d67320d12e69ac8dee6bbcc3a8ce)

<a id="evidence-e-000049"></a>
### E-000049 — chorus-review.schema.v4-options-record-v1.schema.json
- Content ref: `"sha256:2329f55f33f695b4f62e48d272ca52fef986ddb272138b86e144e2aabde2b131"` / `"1375"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/23/29f55f33f695b4f62e48d272ca52fef986ddb272138b86e144e2aabde2b131)

<a id="evidence-e-000050"></a>
### E-000050 — chorus-review.review-structured-value.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:243998dbf4c246326814c88938d38f7934ca62bf531402f15e7fa3481c9fa587"` / `"259"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/24/3998dbf4c246326814c88938d38f7934ca62bf531402f15e7fa3481c9fa587)

<a id="evidence-e-000051"></a>
### E-000051 — chorus-review.executor-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:243b3c6414ce3aa1151636454ebaa2bfcca8e7455f8ffd3537bbb411e68af9d0"` / `"34602"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/24/3b3c6414ce3aa1151636454ebaa2bfcca8e7455f8ffd3537bbb411e68af9d0)

<a id="evidence-e-000052"></a>
### E-000052 — chorus-review.prompt.implementation-disposition-display@1.0.0, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:25030fd0b656755a4b047c48cf87dbc33de5c5f02913b20b79bee88db2925c3c"` / `"331"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/25/030fd0b656755a4b047c48cf87dbc33de5c5f02913b20b79bee88db2925c3c)

<a id="evidence-e-000053"></a>
### E-000053 — chorus-review.review-record.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:25b6c876595093d0b2ceb9a4991e867b01bd1de3b8c38b9cdcb7d2082312fd8d"` / `"4195"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/25/b6c876595093d0b2ceb9a4991e867b01bd1de3b8c38b9cdcb7d2082312fd8d)

<a id="evidence-e-000054"></a>
### E-000054 — chorus-review.referenced-evidence.v1
- Content ref: `"sha256:288225f5f2111269c13180e2b29983cfd33851d24b237979a5d616aa6f863fb4"` / `"639"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/28/8225f5f2111269c13180e2b29983cfd33851d24b237979a5d616aa6f863fb4)

<a id="evidence-e-000055"></a>
### E-000055 — chorus-review.framing-ballot.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:28fc275dc3d26dd79b1e6068d70366484dbfb8944eb25785094aaa343c72452a"` / `"666"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/28/fc275dc3d26dd79b1e6068d70366484dbfb8944eb25785094aaa343c72452a)

<a id="evidence-e-000056"></a>
### E-000056 — chorus-review.process-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:2941c8457bcd8e96b794363b4da694d54193c3c8e5566e795d4c787405898156"` / `"47298"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/29/41c8457bcd8e96b794363b4da694d54193c3c8e5566e795d4c787405898156)

<a id="evidence-e-000057"></a>
### E-000057 — chorus-review.process-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:29e575ae2ba3b7ec401ceb0094ab4b29231d6636a2224c8e4fedc922f2f89631"` / `"18090"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/29/e575ae2ba3b7ec401ceb0094ab4b29231d6636a2224c8e4fedc922f2f89631)

<a id="evidence-e-000058"></a>
### E-000058 — chorus-review.executor-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:2a3563870695a1cf79355cf8cda56bf71bfec438771c680888d733a2e955420b"` / `"34617"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/2a/3563870695a1cf79355cf8cda56bf71bfec438771c680888d733a2e955420b)

<a id="evidence-e-000059"></a>
### E-000059 — chorus-review.wrapper-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:2fb6f9f04133c3186d4d28137d2173f3092294c30017e989fa0ea1bd4afd68d2"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/2f/b6f9f04133c3186d4d28137d2173f3092294c30017e989fa0ea1bd4afd68d2)

<a id="evidence-e-000060"></a>
### E-000060 — chorus-review.schema.v4-framing-record-v1.schema.json
- Content ref: `"sha256:30dbce5d8150d422ffb1bf00f7c8c807067233acac1e310e3d7c9fa501f65b30"` / `"769"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/30/dbce5d8150d422ffb1bf00f7c8c807067233acac1e310e3d7c9fa501f65b30)

<a id="evidence-e-000061"></a>
### E-000061 — chorus-review.prompt.review.v1
- Content ref: `"sha256:3136511be0b02cde45baeadb751c01b1974b09193a391634bde83aeb12aa89c4"` / `"2044"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/31/36511be0b02cde45baeadb751c01b1974b09193a391634bde83aeb12aa89c4)

<a id="evidence-e-000062"></a>
### E-000062 — chorus-review.prompt.decision-frame-display@1.1.0, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:31d01495605c456ca5de66314c3402f99a1ff99f0b107ef93439292dac349dc2"` / `"647"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/31/d01495605c456ca5de66314c3402f99a1ff99f0b107ef93439292dac349dc2)

<a id="evidence-e-000063"></a>
### E-000063 — chorus-review.cue-response.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:31f2dad6a449a1f47668ce961977b2223f97cd6688c43efd2316c1e110f43e53"` / `"255"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/31/f2dad6a449a1f47668ce961977b2223f97cd6688c43efd2316c1e110f43e53)

<a id="evidence-e-000064"></a>
### E-000064 — chorus-review.executor-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:339250c1823cff22517adef793c4855a97f995c3e45dc339cbbfefe1672e30bc"` / `"34613"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/33/9250c1823cff22517adef793c4855a97f995c3e45dc339cbbfefe1672e30bc)

<a id="evidence-e-000065"></a>
### E-000065 — chorus-review.wrapper-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:34758bdee3cc422c08b618d2e873f91c17972b7530750e296fcc0101c6e1129b"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/34/758bdee3cc422c08b618d2e873f91c17972b7530750e296fcc0101c6e1129b)

<a id="evidence-e-000066"></a>
### E-000066 — chorus-review.cue-response.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:35bed2b3e118ab25ffa5beb755d0f2fe76ca15eb2ac7524237aea56bc831bc95"` / `"309"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/35/bed2b3e118ab25ffa5beb755d0f2fe76ca15eb2ac7524237aea56bc831bc95)

<a id="evidence-e-000067"></a>
### E-000067 — chorus-review.schema.v4-dimension-brief-v1.schema.json
- Content ref: `"sha256:36385dffa994b522c274ecb83a841c4d856bc1616dfd7da48e519358e3618652"` / `"831"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/36/385dffa994b522c274ecb83a841c4d856bc1616dfd7da48e519358e3618652)

<a id="evidence-e-000068"></a>
### E-000068 — chorus-review.wrapper-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:384dc9fdfff1b0c32a734a96b15024d90762b28227f360fc4d69592afdd7534b"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/38/4dc9fdfff1b0c32a734a96b15024d90762b28227f360fc4d69592afdd7534b)

<a id="evidence-e-000069"></a>
### E-000069 — chorus-review.dispatch-wave.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:3a634b1dd858d183dfbfd2197a49d0d7721626a3f5daa8704da57c949624f3a3"` / `"1454"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/3a/634b1dd858d183dfbfd2197a49d0d7721626a3f5daa8704da57c949624f3a3)

<a id="evidence-e-000070"></a>
### E-000070 — chorus-review.schema.v4-option-choice-v1.schema.json
- Content ref: `"sha256:3bcee3864707d39995910414a7cb8cac6a99200fbdea680c83006b65002ce4c3"` / `"867"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/3b/cee3864707d39995910414a7cb8cac6a99200fbdea680c83006b65002ce4c3)

<a id="evidence-e-000071"></a>
### E-000071 — chorus-review.wrapper-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:3c28e098af801843181664f2a41f97911d11488948143de7913feaf2558750f2"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/3c/28e098af801843181664f2a41f97911d11488948143de7913feaf2558750f2)

<a id="evidence-e-000072"></a>
### E-000072 — chorus-review.schema.implementation-disposition-facts-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:3fec545f40db3c61a470c06806aaefa4050f0f4a855fb7a3f2d8acf4be0d8539"` / `"925"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/3f/ec545f40db3c61a470c06806aaefa4050f0f4a855fb7a3f2d8acf4be0d8539)

<a id="evidence-e-000073"></a>
### E-000073 — chorus-review.review-structured-value.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:42af910ed2f00bdada0ee2c1d4e44aa7b839812c134a0f83d07d50eab5b13b30"` / `"263"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/42/af910ed2f00bdada0ee2c1d4e44aa7b839812c134a0f83d07d50eab5b13b30)

<a id="evidence-e-000074"></a>
### E-000074 — chorus-review.process-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:476ad2dc76511074c0f63ee4e84979ad69a6922e91ac5f7b959913bb0044a725"` / `"23713"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/47/6ad2dc76511074c0f63ee4e84979ad69a6922e91ac5f7b959913bb0044a725)

<a id="evidence-e-000075"></a>
### E-000075 — chorus-review.prompt.focus.v1
- Content ref: `"sha256:4979be516c25a119201f3702f4b2bd5ace59a58064bbead4fbaf2766c0a1be93"` / `"4406"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/49/79be516c25a119201f3702f4b2bd5ace59a58064bbead4fbaf2766c0a1be93)

<a id="evidence-e-000076"></a>
### E-000076 — chorus-review.wrapper-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:4a95e2a7114fe319ff06673f4a2ebd5738efcc967cddbaa57576639c534542ef"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/4a/95e2a7114fe319ff06673f4a2ebd5738efcc967cddbaa57576639c534542ef)

<a id="evidence-e-000077"></a>
### E-000077 — chorus-review.schema.disposition-matrix-response-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:4b82b28a75cc87eb9cb3efc150c6876e528c523837a6c81ee489460a34d30815"` / `"2534"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/4b/82b28a75cc87eb9cb3efc150c6876e528c523837a6c81ee489460a34d30815)

<a id="evidence-e-000078"></a>
### E-000078 — chorus-review.review-resolution-response-schema.v1
- Content ref: `"sha256:4c44921aa6b75ade6fc9944b66553b91f045501c55a689618df5e515aab2b6e9"` / `"1363"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/4c/44921aa6b75ade6fc9944b66553b91f045501c55a689618df5e515aab2b6e9)

<a id="evidence-e-000079"></a>
### E-000079 — chorus-review.schema.disposition-matrix-v1.schema.json
- Content ref: `"sha256:4d3d08f6de6a85913ada5678158b1cd6dc070c2e99c5fdd0fd8f9c194cf43bb0"` / `"3875"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/4d/3d08f6de6a85913ada5678158b1cd6dc070c2e99c5fdd0fd8f9c194cf43bb0)

<a id="evidence-e-000080"></a>
### E-000080 — chorus-review.provider-content.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:4d4c66e7f479e6f0775bb27b3aa4d186ff9f3810434fec2192ba87368c0b4470"` / `"257"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/4d/4c66e7f479e6f0775bb27b3aa4d186ff9f3810434fec2192ba87368c0b4470)

<a id="evidence-e-000081"></a>
### E-000081 — chorus-review.stage-call-plan.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:4ee1d1ac6cfc47ea6ed3931107d2d6866bfda8768c5497fe5bdcedc830759a55"` / `"346"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/4e/e1d1ac6cfc47ea6ed3931107d2d6866bfda8768c5497fe5bdcedc830759a55)

<a id="evidence-e-000082"></a>
### E-000082 — chorus-review.referenced-evidence.v1
- Content ref: `"sha256:4ff30ab6df9072996acb0d6d599effa37747c38f96c65245238f1d46ec5a0218"` / `"274"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/4f/f30ab6df9072996acb0d6d599effa37747c38f96c65245238f1d46ec5a0218)

<a id="evidence-e-000083"></a>
### E-000083 — chorus-review.process-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:506005509c33a43b5bde63445f38be4a7d3ceacd4419233a9c87594dc03fad76"` / `"47310"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/50/6005509c33a43b5bde63445f38be4a7d3ceacd4419233a9c87594dc03fad76)

<a id="evidence-e-000084"></a>
### E-000084 — chorus-review.review-parse-fact.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:51319c610228621f2802f2470939bd1d53a2ec18ebdecd3930e02077f97a8349"` / `"73"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/51/319c610228621f2802f2470939bd1d53a2ec18ebdecd3930e02077f97a8349)

<a id="evidence-e-000085"></a>
### E-000085 — chorus-review.prompt.terminal-response-display@1.0.0, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:534ccb2cf7c6242d97cb8defc37e257092de4aae73ff333a63aeffbdc31d766a"` / `"332"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/53/4ccb2cf7c6242d97cb8defc37e257092de4aae73ff333a63aeffbdc31d766a)

<a id="evidence-e-000086"></a>
### E-000086 — chorus-review.framing-ballot.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:57fbc67f99be9eae52cffc25c67fdbbaa249a3c5f0a1a608b25cd8a2c76f2fdd"` / `"669"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/57/fbc67f99be9eae52cffc25c67fdbbaa249a3c5f0a1a608b25cd8a2c76f2fdd)

<a id="evidence-e-000087"></a>
### E-000087 — chorus-review.review-structured-value.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:5bc52dea096288786025f9a6da724d6d3fd8758ada0bf4640d5da7f6dd578454"` / `"262"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/5b/c52dea096288786025f9a6da724d6d3fd8758ada0bf4640d5da7f6dd578454)

<a id="evidence-e-000088"></a>
### E-000088 — chorus-review.framing-ballot.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:5e318493ac9221c3c77e76b65bcaedd6800fc2212a12e315b775650aca8377f6"` / `"667"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/5e/318493ac9221c3c77e76b65bcaedd6800fc2212a12e315b775650aca8377f6)

<a id="evidence-e-000089"></a>
### E-000089 — chorus-review.interaction-brief.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:6979f24d761f262376ba730a02c4428e3f2fc46c0fef333f125c7ded18d235de"` / `"12258"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/69/79f24d761f262376ba730a02c4428e3f2fc46c0fef333f125c7ded18d235de)
- Semantic refs: `"interaction-000001"`

<a id="evidence-e-000090"></a>
### E-000090 — chorus-review.provider-content.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:69b69b828c1e6a3c450cbaae738e9b6139af7868613dd9663a53f9cfd23c73ca"` / `"259"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/69/b69b828c1e6a3c450cbaae738e9b6139af7868613dd9663a53f9cfd23c73ca)

<a id="evidence-e-000091"></a>
### E-000091 — chorus-review.dimension-brief.v1
- Content ref: `"sha256:6a1eb9ff26b6fce10dfe4baa159cc811a5807f192444baa650c5ed6f0e0ec426"` / `"956"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/6a/1eb9ff26b6fce10dfe4baa159cc811a5807f192444baa650c5ed6f0e0ec426)

<a id="evidence-e-000092"></a>
### E-000092 — chorus-review.schema.v4-options-policy-v1.schema.json
- Content ref: `"sha256:6a25c055e1a5dc6003e7b82bd0d1e6e8b0d6b20c0db9db963c06cb2808c40cf2"` / `"696"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/6a/25c055e1a5dc6003e7b82bd0d1e6e8b0d6b20c0db9db963c06cb2808c40cf2)

<a id="evidence-e-000093"></a>
### E-000093 — chorus-review.schema.v4-inference-attempt-v1.schema.json
- Content ref: `"sha256:6e297a253fe46f4a599459aa40eadacfa6ee081d6365734dcbda321674a20ae9"` / `"1883"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/6e/297a253fe46f4a599459aa40eadacfa6ee081d6365734dcbda321674a20ae9)

<a id="evidence-e-000094"></a>
### E-000094 — chorus-review.prompt.option-generation@1.0.0
- Content ref: `"sha256:7463f5b00cf81720e75b2413febd690dddd3ea45d3ae189fba1318b52a45b18b"` / `"318"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/74/63f5b00cf81720e75b2413febd690dddd3ea45d3ae189fba1318b52a45b18b)

<a id="evidence-e-000095"></a>
### E-000095 — chorus-review.executor-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:7467f5b2c13722f3bb7020c90645dd3e5b3a0ae4803f65aacee8b56a9528880e"` / `"34608"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/74/67f5b2c13722f3bb7020c90645dd3e5b3a0ae4803f65aacee8b56a9528880e)

<a id="evidence-e-000096"></a>
### E-000096 — chorus-review.wrapper-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:74a156ab35d18842665aaa25423c95039376b4ef91d98e1d4b60c835a505f37c"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/74/a156ab35d18842665aaa25423c95039376b4ef91d98e1d4b60c835a505f37c)

<a id="evidence-e-000097"></a>
### E-000097 — chorus-review.referenced-evidence.v1
- Content ref: `"sha256:74c95e97672fb13c1f3d362688962a25df51ff8990636683b775fdcc1690fe29"` / `"639"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/74/c95e97672fb13c1f3d362688962a25df51ff8990636683b775fdcc1690fe29)

<a id="evidence-e-000098"></a>
### E-000098 — chorus-review.stage-structured-value.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:77d26e948093694e5366df3f0b3c1991ec406c294a51e0dce7eb542ca1e38ce5"` / `"639"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/77/d26e948093694e5366df3f0b3c1991ec406c294a51e0dce7eb542ca1e38ce5)

<a id="evidence-e-000099"></a>
### E-000099 — chorus-review.stage-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:786d6fe7329dc3a180da8b4a9001b02df1f0e6491d6fc11aa1389fa1e3b5d13c"` / `"7635"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/78/6d6fe7329dc3a180da8b4a9001b02df1f0e6491d6fc11aa1389fa1e3b5d13c)

<a id="evidence-e-000100"></a>
### E-000100 — chorus-review.interaction-brief.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:7aee8b841027bcc7141adebd5e8ba99a0b943f995718ae6ee85fa427c5aa7054"` / `"3038"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/7a/ee8b841027bcc7141adebd5e8ba99a0b943f995718ae6ee85fa427c5aa7054)
- Semantic refs: `"interaction-000004"`

<a id="evidence-e-000101"></a>
### E-000101 — chorus-review.option-candidates.v1
- Content ref: `"sha256:7c57a7a736378c94deaddc08f2610d1748486df9ddacf13a94fd8021987c06b0"` / `"2183"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/7c/57a7a736378c94deaddc08f2610d1748486df9ddacf13a94fd8021987c06b0)

<a id="evidence-e-000102"></a>
### E-000102 — chorus-review.schema.v4-option-choice-facts-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:7c7a124fb2db5e6f41bad08876fb2d4a5dbac20515854f8921dba6cc95f72a97"` / `"405"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/7c/7a124fb2db5e6f41bad08876fb2d4a5dbac20515854f8921dba6cc95f72a97)

<a id="evidence-e-000103"></a>
### E-000103 — chorus-review.wrapper-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:8145bbd8d5cd96e8020d6c2bcd8fed93dd8343d03b0655e22c2226a4cd13fba6"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/81/45bbd8d5cd96e8020d6c2bcd8fed93dd8343d03b0655e22c2226a4cd13fba6)

<a id="evidence-e-000104"></a>
### E-000104 — chorus-review.stage-call-plan.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:82a0d3eb99017a8b014f23b6438d45e206df799d2c2437e6d116f9be636b1945"` / `"346"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/82/a0d3eb99017a8b014f23b6438d45e206df799d2c2437e6d116f9be636b1945)

<a id="evidence-e-000105"></a>
### E-000105 — chorus-review.prompt.framing-ballot@1.0.0
- Content ref: `"sha256:87e854de471a263c514be50b433aa3b67f37b7e81d0089b2b068c66e02aa4d98"` / `"304"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/87/e854de471a263c514be50b433aa3b67f37b7e81d0089b2b068c66e02aa4d98)

<a id="evidence-e-000106"></a>
### E-000106 — chorus-review.terminal-response-facts.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:88c13b47929613b78c854bfa57b34c92099e1c7904a987414eeaf09ffc788717"` / `"1210"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/88/c13b47929613b78c854bfa57b34c92099e1c7904a987414eeaf09ffc788717)

<a id="evidence-e-000107"></a>
### E-000107 — chorus-review.interaction-brief.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:892c2512f3796100a45a9e3f2c1d0a5dee21e821a0db8d6f7caddf60b08733d1"` / `"4580"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/89/2c2512f3796100a45a9e3f2c1d0a5dee21e821a0db8d6f7caddf60b08733d1)
- Semantic refs: `"interaction-000002"`

<a id="evidence-e-000108"></a>
### E-000108 — chorus-review.stage-structured-value.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:8adaff818cf6193a9940f88aca5011c7d65bc8a95446fb98f740c0feffbbe72e"` / `"753"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/8a/daff818cf6193a9940f88aca5011c7d65bc8a95446fb98f740c0feffbbe72e)

<a id="evidence-e-000109"></a>
### E-000109 — chorus-review.stage-call-plan.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:9229ab38c4551e9381827e78b649f3bb30217686706e77fbad9b4b9107cd0431"` / `"165"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/92/29ab38c4551e9381827e78b649f3bb30217686706e77fbad9b4b9107cd0431)

<a id="evidence-e-000110"></a>
### E-000110 — chorus-review.schema.v4-option-choice-response-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:93079c52b4b67ebacaabf3275ff5faaabf98e252495bc0047b1dfae168018b9e"` / `"842"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/93/079c52b4b67ebacaabf3275ff5faaabf98e252495bc0047b1dfae168018b9e)

<a id="evidence-e-000111"></a>
### E-000111 — chorus-review.schema.terminal-response-facts-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:9720e12ed70214e33b041c265bcadbc0359cdccaf4dc2a12312b88b16f6ae317"` / `"3465"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/97/20e12ed70214e33b041c265bcadbc0359cdccaf4dc2a12312b88b16f6ae317)

<a id="evidence-e-000112"></a>
### E-000112 — chorus-review.process-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:9752d24cc7794714ab7192ddac8460e0c1fb9da67d00731d442a3c4bb01ada36"` / `"23725"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/97/52d24cc7794714ab7192ddac8460e0c1fb9da67d00731d442a3c4bb01ada36)

<a id="evidence-e-000113"></a>
### E-000113 — chorus-review.review-resolution-facts-schema.v1
- Content ref: `"sha256:a273b1d321ff73de8b93fb21767131cb7be53f9a17acc106c6e9221de1559aa8"` / `"1785"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/a2/73b1d321ff73de8b93fb21767131cb7be53f9a17acc106c6e9221de1559aa8)

<a id="evidence-e-000114"></a>
### E-000114 — chorus-review.schema.v4-decision-frame-response-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:a3cf11f66c8957360b8ff4a6c3901b513860b8ae901f8a69eb79ff4f3e224467"` / `"1707"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/a3/cf11f66c8957360b8ff4a6c3901b513860b8ae901f8a69eb79ff4f3e224467)

<a id="evidence-e-000115"></a>
### E-000115 — chorus-review.stage-structured-value.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:a64865dfa8ba87697a9d50df0240a0d97f5450e0ed0205e1cea1445c2739289b"` / `"677"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/a6/4865dfa8ba87697a9d50df0240a0d97f5450e0ed0205e1cea1445c2739289b)

<a id="evidence-e-000116"></a>
### E-000116 — chorus-review.executor-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:a76c5a009dd40961e7dd85556cb09999c8571b0c5f7297361fbeff1006cf275b"` / `"34583"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/a7/6c5a009dd40961e7dd85556cb09999c8571b0c5f7297361fbeff1006cf275b)

<a id="evidence-e-000117"></a>
### E-000117 — chorus-review.process-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:a7b71c7000b4748765a41b4b08f2aa48e766fd0150255edd208f811d9ec30d98"` / `"24586"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/a7/b71c7000b4748765a41b4b08f2aa48e766fd0150255edd208f811d9ec30d98)

<a id="evidence-e-000118"></a>
### E-000118 — chorus-review.schema.implementation-brief-v1.schema.json
- Content ref: `"sha256:a8240f533276475298a8faa64ff9f6f8247aa8e147af433a56115591b4cc5d39"` / `"1677"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/a8/240f533276475298a8faa64ff9f6f8247aa8e147af433a56115591b4cc5d39)

<a id="evidence-e-000119"></a>
### E-000119 — chorus-review.schema.v4-option-evaluations-response-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:a973bc79c0f5d93a6e497a3175f87df0917f08b77ffe983d45b2a5b758e42c5b"` / `"1294"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/a9/73bc79c0f5d93a6e497a3175f87df0917f08b77ffe983d45b2a5b758e42c5b)

<a id="evidence-e-000120"></a>
### E-000120 — chorus-review.review-structured-value.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:aa57df0ac86d7e4d00e78b8d49ad7d3a49830a789ad36cb4e7b17d91d5ed5971"` / `"257"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/aa/57df0ac86d7e4d00e78b8d49ad7d3a49830a789ad36cb4e7b17d91d5ed5971)

<a id="evidence-e-000121"></a>
### E-000121 — chorus-review.review-structured-value.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:abc885f46ea82e6faa3e0022877ea3f9b5812e9b71a69acec30dcee3010834a7"` / `"270"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ab/c885f46ea82e6faa3e0022877ea3f9b5812e9b71a69acec30dcee3010834a7)

<a id="evidence-e-000122"></a>
### E-000122 — chorus-review.stage-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:acab88e4e00ac30c41c420cad75d06dc6ad133c2629dd76fb665243fe5d99fb4"` / `"12213"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ac/ab88e4e00ac30c41c420cad75d06dc6ad133c2629dd76fb665243fe5d99fb4)

<a id="evidence-e-000123"></a>
### E-000123 — chorus-review.schema.v4-grouping-response-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:adfd68e8130ee37f3aff48dfcbaeee69dbde02535261c8114d214a8da038a220"` / `"616"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ad/fd68e8130ee37f3aff48dfcbaeee69dbde02535261c8114d214a8da038a220)

<a id="evidence-e-000124"></a>
### E-000124 — chorus-review.wrapper-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:ae39c7e775bb08fb1f9b28b03a1cb1a854a0080e710fb557cf01d0f546cf15d0"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ae/39c7e775bb08fb1f9b28b03a1cb1a854a0080e710fb557cf01d0f546cf15d0)

<a id="evidence-e-000125"></a>
### E-000125 — chorus-review.interaction-brief.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:b08f10390fba79acb17a9ca6d3c534fadad73f4dfd95cd56c6956aaefcf43dbf"` / `"1227"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/b0/8f10390fba79acb17a9ca6d3c534fadad73f4dfd95cd56c6956aaefcf43dbf)
- Semantic refs: `"interaction-000003"`

<a id="evidence-e-000126"></a>
### E-000126 — chorus-review.stage-structured-value.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:b22156f2c05b6e0e82f8ca1ab6aec14bcd1749b193839b1045686658ccca29a2"` / `"639"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/b2/2156f2c05b6e0e82f8ca1ab6aec14bcd1749b193839b1045686658ccca29a2)

<a id="evidence-e-000127"></a>
### E-000127 — chorus-review.provider-content.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:b28a25b9629c70fe039be5751c3ea68799fef5e5bdff38787e2c9791bc539610"` / `"270"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/b2/8a25b9629c70fe039be5751c3ea68799fef5e5bdff38787e2c9791bc539610)

<a id="evidence-e-000128"></a>
### E-000128 — chorus-review.wrapper-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:b2d6959a1ddca66b82cd4131337aa1fd4b47f3af2612bc7640122e436f28e892"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/b2/d6959a1ddca66b82cd4131337aa1fd4b47f3af2612bc7640122e436f28e892)

<a id="evidence-e-000129"></a>
### E-000129 — chorus-review.deliberation-assets.v1
- Content ref: `"sha256:b558fd52d7a346d6704ff6cd8d6ae43267c03dc69f9f6026bb777c04729ed7b5"` / `"1091"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/b5/58fd52d7a346d6704ff6cd8d6ae43267c03dc69f9f6026bb777c04729ed7b5)

<a id="evidence-e-000130"></a>
### E-000130 — chorus-review.prompt.persona.v1
- Content ref: `"sha256:b58c03853af64ed52de8071d9f278a8818d537213490cdab9ede4ef5ac433863"` / `"146"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/b5/8c03853af64ed52de8071d9f278a8818d537213490cdab9ede4ef5ac433863)

<a id="evidence-e-000131"></a>
### E-000131 — chorus-review.options-policy.v1
- Content ref: `"sha256:b8156103ca1058dba8c6b3896e8132dbd16741fde8ba14b5390a2efc824e2746"` / `"152"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/b8/156103ca1058dba8c6b3896e8132dbd16741fde8ba14b5390a2efc824e2746)

<a id="evidence-e-000132"></a>
### E-000132 — chorus-review.stage-structured-value.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:bb35d1de1954c2852e10117a9f50bdb8bed29bd704b2ca4803a45e4dd4fa9ed3"` / `"814"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/bb/35d1de1954c2852e10117a9f50bdb8bed29bd704b2ca4803a45e4dd4fa9ed3)

<a id="evidence-e-000133"></a>
### E-000133 — chorus-review.source-map.v1, chorus-review.log-evidence.v1
- Content ref: `"sha256:c099586a1b3b37b359b95b1a8f676a3a620beede2558675ef464ffc10bd37d13"` / `"276"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/c0/99586a1b3b37b359b95b1a8f676a3a620beede2558675ef464ffc10bd37d13)

<a id="evidence-e-000134"></a>
### E-000134 — chorus-review.wrapper-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:c56d781fc577d6cfef680a3fd8db321c37af2c81f3ccd85298a5eb2388a2c93a"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/c5/6d781fc577d6cfef680a3fd8db321c37af2c81f3ccd85298a5eb2388a2c93a)

<a id="evidence-e-000135"></a>
### E-000135 — chorus-review.process-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:c8803bde31bfc4e422cdf15c5bf293b34f22749bb44af17af44f222687ced446"` / `"12062"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/c8/803bde31bfc4e422cdf15c5bf293b34f22749bb44af17af44f222687ced446)

<a id="evidence-e-000136"></a>
### E-000136 — chorus-review.schema.v4-framing-interaction-facts-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:c93327724dd943cc2ea4725bb2639dc9420f34649ab279ea1db63eaf023e28c8"` / `"2269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/c9/3327724dd943cc2ea4725bb2639dc9420f34649ab279ea1db63eaf023e28c8)

<a id="evidence-e-000137"></a>
### E-000137 — chorus-review.stage-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:ca4f6b3d4d9a6eeb37a579c19a90419df8f896febaeb408c94e810a1d891de80"` / `"16947"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ca/4f6b3d4d9a6eeb37a579c19a90419df8f896febaeb408c94e810a1d891de80)

<a id="evidence-e-000138"></a>
### E-000138 — chorus-review.prompt.option-peer-evaluation@1.0.0
- Content ref: `"sha256:ca67b1048940d7b145e6cb8054a1df0de3c69f07eb5f2bc4b9697c9650685cd9"` / `"285"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ca/67b1048940d7b145e6cb8054a1df0de3c69f07eb5f2bc4b9697c9650685cd9)

<a id="evidence-e-000139"></a>
### E-000139 — chorus-review.provider-content.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:cc27c04e4ab21adc2a47f47f5c3ce87006a45ee681ba37519e38819e5d41b325"` / `"262"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/cc/27c04e4ab21adc2a47f47f5c3ce87006a45ee681ba37519e38819e5d41b325)

<a id="evidence-e-000140"></a>
### E-000140 — chorus-review.wrapper-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:cd8510f75eb6c950ca58c25fa0172b4d528cfdaa8b33e82cce948da5bc7c70c9"` / `"269"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/cd/8510f75eb6c950ca58c25fa0172b4d528cfdaa8b33e82cce948da5bc7c70c9)

<a id="evidence-e-000141"></a>
### E-000141 — chorus-review.referenced-evidence.v1
- Content ref: `"sha256:d1956b622f6aba05320459d75b0f8c72a871fb749dfbb7ed45f842170f348e08"` / `"677"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/d1/956b622f6aba05320459d75b0f8c72a871fb749dfbb7ed45f842170f348e08)

<a id="evidence-e-000142"></a>
### E-000142 — chorus-review.schema.terminal-response-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:d5009dc165681e2ef958023933f0c8d5cc6e15b9a0e28533a352e2870eee2df2"` / `"2614"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/d5/009dc165681e2ef958023933f0c8d5cc6e15b9a0e28533a352e2870eee2df2)

<a id="evidence-e-000143"></a>
### E-000143 — chorus-review.review-response-schema.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:d5766bd2a3e7ef9dfb3fd326811b593eb2f4ce1febddc1014deba035cf80a202"` / `"2440"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/d5/766bd2a3e7ef9dfb3fd326811b593eb2f4ce1febddc1014deba035cf80a202)

<a id="evidence-e-000144"></a>
### E-000144 — chorus-review.provider-content.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:d7ab212ac46344a4bdfac7712eca55e6cc4f6d45d57aed89b5fed547e81e8859"` / `"260"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/d7/ab212ac46344a4bdfac7712eca55e6cc4f6d45d57aed89b5fed547e81e8859)

<a id="evidence-e-000145"></a>
### E-000145 — chorus-review.schema.v4-decision-frame-v1.schema.json
- Content ref: `"sha256:dad692bf2f886f4805d1c495a0fe9d4db9e5d2f31dfe20ff88942e9fc909d6ce"` / `"805"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/da/d692bf2f886f4805d1c495a0fe9d4db9e5d2f31dfe20ff88942e9fc909d6ce)

<a id="evidence-e-000146"></a>
### E-000146 — chorus-review.review-structured-value.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:e0b3909f268ac6f248c219ff37efeefedcfa293723becec8ab2dcdb24977850c"` / `"260"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/e0/b3909f268ac6f248c219ff37efeefedcfa293723becec8ab2dcdb24977850c)

<a id="evidence-e-000147"></a>
### E-000147 — chorus-review.stage-structured-value.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:e0da8f37681fbb4b7d850f6ed8ab29b6f071c936e37d008197ba9cf0112cd57a"` / `"753"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/e0/da8f37681fbb4b7d850f6ed8ab29b6f071c936e37d008197ba9cf0112cd57a)

<a id="evidence-e-000148"></a>
### E-000148 — chorus-review.process-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:e26d8118f992c648eae125a8dc1883fcb27e470ca1d7a2a461000295f91da0b5"` / `"47289"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/e2/6d8118f992c648eae125a8dc1883fcb27e470ca1d7a2a461000295f91da0b5)

<a id="evidence-e-000149"></a>
### E-000149 — chorus-review.process-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:eb93297cc416a0074619eb3249479cf16aefca32e5f400752cd448e2429c4909"` / `"18078"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/eb/93297cc416a0074619eb3249479cf16aefca32e5f400752cd448e2429c4909)

<a id="evidence-e-000150"></a>
### E-000150 — chorus-review.schema.v4-option-candidates-response-v1.schema.json, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:ec54ec2a3c781539d460eefe621a45f4c389f949df64dbd1394dab2f764bcc28"` / `"1684"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ec/54ec2a3c781539d460eefe621a45f4c389f949df64dbd1394dab2f764bcc28)

<a id="evidence-e-000151"></a>
### E-000151 — chorus-review.cue-response.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:ee76e3e78ff73638e1cdfdc089f4b4c0881e8065849977622ad50a3057dbba79"` / `"629"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ee/76e3e78ff73638e1cdfdc089f4b4c0881e8065849977622ad50a3057dbba79)

<a id="evidence-e-000152"></a>
### E-000152 — chorus-review.process-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:eed466e249cccf0c83c4c306a8ab631d4a72eb8fb19f40dd7a1a7e8d55829ac9"` / `"47278"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ee/d466e249cccf0c83c4c306a8ab631d4a72eb8fb19f40dd7a1a7e8d55829ac9)

<a id="evidence-e-000153"></a>
### E-000153 — chorus-review.process-observation.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:f29fe72c0b6093b506cbbe5a3d662376b748b7856739e4b58feca050ad0c5e76"` / `"24610"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/f2/9fe72c0b6093b506cbbe5a3d662376b748b7856739e4b58feca050ad0c5e76)

<a id="evidence-e-000154"></a>
### E-000154 — chorus-review.stage-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:f8fb6bb6dc04908bdbe5713b676c81799c5be0f8b57da14e6e14c2440986854a"` / `"12205"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/f8/fb6bb6dc04908bdbe5713b676c81799c5be0f8b57da14e6e14c2440986854a)

<a id="evidence-e-000155"></a>
### E-000155 — chorus-review.prompt.remediation-grouping@1.0.0
- Content ref: `"sha256:f9f2e5683e781654fe74e37e6d23e36298e150650df66ad649c8f17f67928a7a"` / `"291"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/f9/f2e5683e781654fe74e37e6d23e36298e150650df66ad649c8f17f67928a7a)

<a id="evidence-e-000156"></a>
### E-000156 — chorus-review.stage-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:fb6e651e87a687fef386c63397f6aec949f9c8cbbf4eef1155dab2fc71d07777"` / `"12197"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/fb/6e651e87a687fef386c63397f6aec949f9c8cbbf4eef1155dab2fc71d07777)

<a id="evidence-e-000157"></a>
### E-000157 — chorus-review.process-observation.v1, chorus-review.log-evidence.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:fdb845015d977d5fad133d407db81832419d53ce4d69f3fde27bf4d5a3450030"` / `"47210"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/fd/b845015d977d5fad133d407db81832419d53ce4d69f3fde27bf4d5a3450030)

<a id="evidence-e-000158"></a>
### E-000158 — chorus-review.stage-parse-fact.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:fde1c2d2ca7aed82dd2cd464f6cb92ab3097a3208d19c5abc73e913921ccd772"` / `"15"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/fd/e1c2d2ca7aed82dd2cd464f6cb92ab3097a3208d19c5abc73e913921ccd772)

<a id="evidence-e-000159"></a>
### E-000159 — chorus-review.stage-request.v1, chorus-review.referenced-evidence.v1
- Content ref: `"sha256:ff914c28fa44391d1525b6ac6114a36c8a35574045f13dcd44c8a76ec5c2dd71"` / `"16194"` bytes
- Availability: `"available"`
- Open: [blob](../../blobs/sha256/ff/914c28fa44391d1525b6ac6114a36c8a35574045f13dcd44c8a76ec5c2dd71)

<a id="evidence-e-000160"></a>
### E-000160 — Log run_created
- Log sequence: `"1"`
- Open: [log](log.jsonl)

<a id="evidence-e-000161"></a>
### E-000161 — Log attempt_finished
- Log sequence: `"2"`
- Open: [log](log.jsonl)

<a id="evidence-e-000162"></a>
### E-000162 — Log attempt_finished
- Log sequence: `"3"`
- Open: [log](log.jsonl)

<a id="evidence-e-000163"></a>
### E-000163 — Log attempt_finished
- Log sequence: `"4"`
- Open: [log](log.jsonl)

<a id="evidence-e-000164"></a>
### E-000164 — Log attempt_finished
- Log sequence: `"5"`
- Open: [log](log.jsonl)

<a id="evidence-e-000165"></a>
### E-000165 — Log attempt_finished
- Log sequence: `"6"`
- Open: [log](log.jsonl)

<a id="evidence-e-000166"></a>
### E-000166 — Log attempt_finished
- Log sequence: `"7"`
- Open: [log](log.jsonl)

<a id="evidence-e-000167"></a>
### E-000167 — Log stage_finished
- Log sequence: `"8"`
- Open: [log](log.jsonl)

<a id="evidence-e-000168"></a>
### E-000168 — Log stage_started
- Log sequence: `"9"`
- Open: [log](log.jsonl)

<a id="evidence-e-000169"></a>
### E-000169 — Log stage_started
- Log sequence: `"10"`
- Open: [log](log.jsonl)

<a id="evidence-e-000170"></a>
### E-000170 — Log attempt_finished
- Log sequence: `"11"`
- Open: [log](log.jsonl)

<a id="evidence-e-000171"></a>
### E-000171 — Log artifact_published
- Log sequence: `"12"`
- Open: [log](log.jsonl)

<a id="evidence-e-000172"></a>
### E-000172 — Log stage_started
- Log sequence: `"13"`
- Open: [log](log.jsonl)

<a id="evidence-e-000173"></a>
### E-000173 — Log attempt_finished
- Log sequence: `"14"`
- Open: [log](log.jsonl)

<a id="evidence-e-000174"></a>
### E-000174 — Log attempt_finished
- Log sequence: `"15"`
- Open: [log](log.jsonl)

<a id="evidence-e-000175"></a>
### E-000175 — Log attempt_finished
- Log sequence: `"16"`
- Open: [log](log.jsonl)

<a id="evidence-e-000176"></a>
### E-000176 — Log interaction_requested
- Log sequence: `"17"`
- Open: [log](log.jsonl)

<a id="evidence-e-000177"></a>
### E-000177 — Log interaction_answered
- Log sequence: `"18"`
- Open: [log](log.jsonl)

<a id="evidence-e-000178"></a>
### E-000178 — Log stage_started
- Log sequence: `"19"`
- Open: [log](log.jsonl)

<a id="evidence-e-000179"></a>
### E-000179 — Log attempt_finished
- Log sequence: `"20"`
- Open: [log](log.jsonl)

<a id="evidence-e-000180"></a>
### E-000180 — Log attempt_finished
- Log sequence: `"21"`
- Open: [log](log.jsonl)

<a id="evidence-e-000181"></a>
### E-000181 — Log stage_started
- Log sequence: `"22"`
- Open: [log](log.jsonl)

<a id="evidence-e-000182"></a>
### E-000182 — Log attempt_finished
- Log sequence: `"23"`
- Open: [log](log.jsonl)

<a id="evidence-e-000183"></a>
### E-000183 — Log attempt_finished
- Log sequence: `"24"`
- Open: [log](log.jsonl)

<a id="evidence-e-000184"></a>
### E-000184 — Log interaction_requested
- Log sequence: `"25"`
- Open: [log](log.jsonl)

<a id="evidence-e-000185"></a>
### E-000185 — Log stage_finished
- Log sequence: `"26"`
- Open: [log](log.jsonl)

<a id="evidence-e-000186"></a>
### E-000186 — Log interaction_requested
- Log sequence: `"27"`
- Open: [log](log.jsonl)

<a id="evidence-e-000187"></a>
### E-000187 — Log interaction_answered
- Log sequence: `"28"`
- Open: [log](log.jsonl)

<a id="evidence-e-000188"></a>
### E-000188 — Log interaction_requested
- Log sequence: `"29"`
- Open: [log](log.jsonl)

<a id="evidence-e-000189"></a>
### E-000189 — Log run_terminal
- Log sequence: `"30"`
- Open: [log](log.jsonl)

<a id="evidence-e-000190"></a>
### E-000190 — State
- State revision: `"30"`
- Open: [state](state.yaml)

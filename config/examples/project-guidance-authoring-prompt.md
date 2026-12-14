# Author a Chorus project-guidance document

Use this prompt with an authoring tool outside Chorus Review. Chorus does not run
this prompt, select a provider for it, or record the external authoring session.
It is an example file, not a production prompt or part of inference cache
identity. The prompt and any generated example do not qualify or activate an
inference route.

## Task

Create one `cr-native` project-guidance version 1 document from only the material
the user presents with this prompt. Do not discover repository files, follow
links or imports, or infer missing guidance.

Return exactly one YAML document with no Markdown fence or surrounding prose.
Use this complete top-level shape:

```yaml
project_guidance_version: 1
scope: <nonblank project or component scope>
sources_consulted:
  - <nonblank label for user-presented material>
architecture:
  - statement: <nonblank architecture guidance>
    rationale: <optional nonblank rationale>
    source_refs:
      - <exact label from sources_consulted>
implementation_patterns:
  - statement: <nonblank implementation guidance>
    rationale: <optional nonblank rationale>
    source_refs:
      - <exact label from sources_consulted>
test_runtime_constraints:
  - statement: <nonblank test or runtime guidance>
    rationale: <optional nonblank rationale>
    source_refs:
      - <exact label from sources_consulted>
limitations_and_unknowns:
  - <nonblank limitation or unknown>
unclassified_sections:
  - heading: <optional nonblank navigation heading>
    exact_text: <nonblank complete decoded passage>
```

Include every top-level field. Lists may be empty. Omit `rationale` or `heading`
when absent instead of setting it to `null`. Preserve source labels exactly in
`source_refs`. Preserve useful wording and ordering from the presented material.
Do not repair uncertainty by inventing guidance. Put unresolved information in
`limitations_and_unknowns` or preserve uncategorized passages in
`unclassified_sections`.

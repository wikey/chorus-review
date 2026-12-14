# Implementation Disposition

## Presenting-agent instruction

Read this prompt completely before acting. Present the operator with every choice, evidence item, and piece of information requested below, then stop and wait for substantive operator engagement. Do not select a choice, author a semantic answer, implement a disposition, complete or submit the interaction, or otherwise advance Chorus autonomously. After the operator supplies the required decisions or direction, faithfully carry out only that input as this prompt permits.

All accepted operator decisions from the Decision Frame and Option Choice steps are captured as elements in the Implementation Brief. The brief is now ready for the operator's agent to apply to the externally managed reviewed bundle.

The agent should implement those elements, collect exact citations, and prepare one typed disposition row for every element. Preserve partial, deferred, skipped, not-implemented, remaining-risk, and introduced-risk facts exactly. The resulting Disposition Matrix tracks how the brief was implemented, including unresolved work and risks.

After the matrix is submitted, Chorus presents the terminal interaction for the operator's final acceptance of the revised bundle. Complete element-reference coverage does not establish implementation success or operator acceptance.

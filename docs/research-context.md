# Research Context

Chorus Review starts from a practical problem. A consequential software plan can contain several valid concerns that point towards different actions. A reliability reviewer may identify a real failure mode, a compatibility reviewer may show that the obvious fix breaks an existing contract, and a product-minded reviewer may question whether the feature should be built at all. A strong generalist model may be able to find every one of those concerns. The remaining problem is deciding what they mean together without allowing one fluent synthesis to settle the matter before the person responsible for the plan has seen the disagreement.

This problem is not new, and it is not dependent on current language models remaining at their present level of capability. Chorus applies established ideas from structured decision making, design rationale, and software inspection to a new workflow in which models can produce far more review material than a person can reasonably evaluate as an unstructured collection.

## 1. Structured disagreement predates LLMs

Organisations have long used deliberate disagreement to improve consequential decisions. Dialectical inquiry asks participants to develop and compare competing interpretations, while devil's advocacy gives someone the explicit job of challenging an emerging position.  The evidence[^1][^2] does not support the simplistic conclusion that disagreement is always better. It *does* support treating the way disagreement is organised as an important part of the decision process rather than as an interpersonal failure to be smoothed away.

Design-rationale systems like gIBIS[^3] and "Questions, Options, and Criteria"[^4] approached the same problem from another direction.  They focused on capturing the structural relationships between positions so those tensions could remain visible after the meeting or conversation ended. In both cases, the important idea was not simply to produce more opinions. It was to preserve the relationship between a decision, the positions taken on it, and the reasons supporting those positions.

Chorus uses this same general pattern. Review findings retain their sources and role provenance. Framing members ballot on the findings, then each Counsel role assesses them using its own original ballot and the shared actual questions and verbatim operator answers. Resolution basis, disposition, priority, and effort remain separate judgments. Optional bundles propose joint consideration without replacing member assessments. These contributions remain visible rather than being reconciled into a model-authored compromise. The operator authors and authorizes the selected Problems. The [review workflow](review-workflow.md) describes that sequence.

This distinction matters because structured disagreement is not the same as manufactured opposition. A useful system must be able to show genuine agreement when the evidence supports it, preserve a minority position when it does not, and avoid treating model confidence or vote count as authorization. The goal is not to create conflict. It is to prevent consequential conflict from disappearing inside a summary.

## 2. Software review already uses directed perspectives

Software engineering has never relied on one undifferentiated idea of review. Active Design Reviews organised review around targeted questions rather than a general meeting.[^5] Perspective-Based Reading gave requirements reviewers procedures based on stakeholder perspectives. Architecture practices make a similar separation. Kruchten's 4+1 View Model uses several concurrent views because developers, operators, and other stakeholders ask different questions of the same architecture.[^6] ATAM uses stakeholder scenarios and quality attributes to expose sensitivities and trade-offs that are difficult to see in a single description of a system.[^7]

These methods do not assume that the perspectives are independent truths. They use perspective as a way of directing attention. For Chorus, the packaged roles define review work: which questions to ask, which evidence to look for, and which kinds of failure or misalignment to report. Separate calls keep those contributions visible. Counsel excludes peer ballots and generated role-position summaries, but roles still share the actual question wording and operator answers. This separation does not make the outputs statistically independent, guarantee that a role will find something useful, or turn repeated concerns into truth. Their value is in directing and preserving review attention.

## 3. Won't the next release of my favorite Frontier model do all this?

The part of Chorus most directly exposed to model improvement is the number of calls required during Review. A sufficiently capable generalist may be able to apply every relevant perspective in one pass and return the same useful concerns as a larger role roster. This would be an important improvement. It would reduce latency, cost, duplicate findings, and the amount of evidence the operator has to navigate.

What does not disappear automatically are the distinctions between finding, framing, and resolving. Perspective breadth can collapse at any of these stages. An omnibus model may correctly identify two competing review goals but frame one as a requirement and the other as a manageable implementation detail. When asked for options, it may identify the full set of practical choices but develop them to different degrees or order them to make the model's preferred direction appear like the logical choice.[^8][^9]

To provide the operator with the same advice as a structured chorus, an omnibus model would therefore need to do more than identify the same findings, framings, and options. It would need to also capture the structural tensions between those elements and present them in a way that is at least as effective at directing user review to the elements of a plan that will best support informed decision making. Chorus is built to keep those steps visible: preserve the findings, expose the competing dispositions, and let the operator decide which obligations enter the plan.

## 4. Present evidence boundary

Chorus Review is an implementation of established review and deliberation ideas for an environment where models can both broaden review and quietly absorb decision authority. Its multi-role profiles offer a way to make perspective and disagreement inspectable today. As generalist review improves, the number of calls may shrink, but the need to decide which evidence matters, which tensions remain open, and who authorizes the resulting plan does not disappear simply because the model becomes more capable.

Regardless of whether you use Chorus with a single model as a second opinion on your plans or as a full deliberative harness for multi-perspective review, Chorus will give you a consistent evidence record of inputs used, configurations set, and decisions made. These durable records should help you understand your own agent-supported decision making over time and evaluate what processes and tools are valuable to your work.

The literature above explains why directed perspectives and structured disagreement are reasonable design choices. It does not prove that the current Chorus profiles produce better reviews or better decisions than a strong single-model workflow or a proactive reviewer. As a free software project we hope you can help demonstrate that for yourself and we would love to hear what you find.

## References

The linked sources are selected peer-reviewed anchors, with the exception of the 1998 ATAM technical report. They provide context rather than a systematic review or validation of Chorus Review.

[^1]: David M. Schweiger, William R. Sandberg, and James W. Ragan, “Group Approaches for Improving Strategic Decision Making: A Comparative Analysis of Dialectical Inquiry, Devil's Advocacy, and Consensus,” *Academy of Management Journal* 29, no. 1 (1986): 51–71. [doi:10.2307/255859](https://doi.org/10.2307/255859).

[^2]: Charles R. Schwenk, “Effects of Devil's Advocacy and Dialectical Inquiry on Decision Making: A Meta-Analysis,” *Organizational Behavior and Human Decision Processes* 47, no. 1 (1990): 161–176. [doi:10.1016/0749-5978(90)90051-A](https://doi.org/10.1016/0749-5978(90)90051-A).

[^3]: Jeff Conklin and Michael L. Begeman, “gIBIS: A Hypertext Tool for Exploratory Policy Discussion,” in *Proceedings of the 1988 ACM Conference on Computer-Supported Cooperative Work* (1988), 140–152. [doi:10.1145/62266.62278](https://doi.org/10.1145/62266.62278).

[^4]: Allan MacLean, Richard M. Young, Victoria M. E. Bellotti, and Thomas P. Moran, “Questions, Options, and Criteria: Elements of Design Space Analysis,” *Human–Computer Interaction* 6, nos. 3–4 (1991): 201–250. [doi:10.1207/s15327051hci0603&4_2](https://doi.org/10.1207/s15327051hci0603%264_2).

[^5]: David L. Parnas and David M. Weiss, “Active Design Reviews: Principles and Practices,” *Journal of Systems and Software* 7, no. 4 (1987): 259–265. [doi:10.1016/0164-1212(87)90025-2](https://doi.org/10.1016/0164-1212(87)90025-2).

[^6]: Philippe Kruchten, “The 4+1 View Model of Architecture,” *IEEE Software* 12, no. 6 (1995): 42–50. [doi:10.1109/52.469759](https://doi.org/10.1109/52.469759).

[^7]: Rick Kazman, Mark Klein, Mario Barbacci, Tom Longstaff, and Howard Lipson, *The Architecture Tradeoff Analysis Method* (Software Engineering Institute, Carnegie Mellon University, 1998). [doi:10.21236/ADA350761](https://doi.org/10.21236/ADA350761).

[^8]: Amos Tversky and Daniel Kahneman, “The Framing of Decisions and the Psychology of Choice,” *Science* 211, no. 4481 (1981): 453–458. [doi:10.1126/science.7455683](https://doi.org/10.1126/science.7455683).

[^9]: Joel Huber, John W. Payne, and Christopher Puto, “Adding Asymmetrically Dominated Alternatives: Violations of Regularity and the Similarity Hypothesis,” *Journal of Consumer Research* 9, no. 1 (1982): 90–98. [doi:10.1086/208899](https://doi.org/10.1086/208899).

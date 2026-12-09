# Model-driven retrieval is the only path

The mode flag was scaffolding. Once the model path was green on guidance and better on the real downvoted answers, keeping `auto` meant maintaining two retrieval paths, two prompt shapes, and a grounding check that read a different source depending on the mode. The old pre-retrieved pack was also the path that produced the answers the beta downvoted.

Retrieval is now the model path only. `RETRIEVAL_MODE`, the pre-retrieved `Facts` and `Guidance` request fields, the `<facts>` and `<guidance>` prompt blocks, and the combined engine call are gone. The bot resolves identity before the model, then the agent calls `SearchFacts`, `SearchGuidance`, and `read_page`. The grounding check reads the text and guidance the tools returned, so a tested-build check can see a guide the agent found. Eval without answers runs the two lane methods as a corpus check; eval with answers grades the agent's searches.

The cost is no runtime switch. A bad deploy is fixed by reverting the commit and redeploying, not by flipping an environment variable. The model path's answer length and source variance are now the baseline, so prompt and eval tuning continue against that baseline. The benefit is one path to reason about, one prompt shape, and no way for an old pack to leak into a new answer.

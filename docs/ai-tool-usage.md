# AI Tool Usage

This system was designed and implemented in structured collaboration with Claude (Anthropic). A short, honest account of how the work was actually done.

## Workflow

1. **Brainstorming.** The assignment was turned into a clarified problem statement through a sequential clarifying-question pass — scope, scale targets, constraints, what "2-3× beyond baseline" means in practice. From the clarified problem, two-to-three architectural variants were drafted with explicit trade-off tables (split storage vs. collapsed; hybrid vs. dense-only; cross-encoder vs. larger embeddings). One was recommended with reasoning; the engineer chose.

2. **Design spec.** Written section by section with explicit user approval gates between sections — no advancing past §3 until §1-§2 were signed off. The result is the ~2100-line spec in `docs/superpowers/specs/`. **Every research citation in that document was verified against primary sources via web search** before being included. Where a paper could not be located or its claims diverged from the spec text, the citation was removed or rewritten. Two cases of this happened during writing.

3. **Implementation plan.** Decomposed the spec into TDD-structured tasks: each task is shaped as *failing test → minimal implementation → passing test → commit*. Tasks were sized to be independently reviewable; dependencies between tasks were explicit. The plan itself was reviewed and edited by the engineer before any code was written.

4. **Implementation.** Subagent-driven execution: each task got a fresh subagent with the relevant slice of the spec and plan. Every completed task went through a two-stage review — first against the spec (did it build what was specified?), then against code-quality standards (is it idiomatic, tested, observable?). Failures bounced back to the subagent with specific remediation; successes were committed. The engineer reviewed every diff before commit.

5. **Debugging.** Real bugs surfaced and got fixed in flight. The most consequential one: the gateway's retriever adapter was conflating `chunk_id` (Qdrant point key, UUIDv5 of `doc_id + offset`) with `doc_id` (parent doc), so RRF was deduping on the wrong key and the hydration mget was querying with chunk-shaped IDs against a parent-doc index. The symptom was empty hits despite Qdrant returning candidates. Fix landed as `c9c6e7e` after the search benchmark exposed the failure end-to-end.

## On the division of labor

The AI did not replace engineering judgment; it compressed the time between deciding and shipping. Every architectural decision, every dependency, every commit message, every benchmark number was reviewed by the engineer. The AI's value was in (a) producing first drafts faster than typing them, (b) recalling the IR and distributed-systems literature without re-deriving it, and (c) holding the full spec in working context during implementation so cross-cutting concerns (tracing, tenant filtering, deadline propagation) didn't drift between modules.

The engineer's value was in saying no — to gold-plating, to citation inflation, to clever-but-fragile implementations, to scope creep — and in the parts that don't surface in any artifact: deciding which trade-offs to actually take.

The benchmark number on the README — +8.5% nDCG@10 over BM25 on NFCorpus, 323 queries — was produced by the running system on a single laptop. It is what it is; we did not tune to it.

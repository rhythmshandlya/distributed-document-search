# Experience Showcase

Four examples from prior work — one per assignment-requested theme. Each section is one or two paragraphs: what the system was, what the engineer's role was, and the concrete outcome.

> **Note to the engineer**: replace each `*[fill in: ...]*` placeholder before submission. The hints under each heading indicate what reviewers are looking for.

---

## 1. A similar distributed system you've built

*Hint: name the system, the team size and your role, the scale (docs, QPS, tenants, regions), and the engineering decisions that were yours. The reviewer wants to see that distributed search/retrieval at non-trivial scale is not new to you — be concrete about numbers.*

*[fill in: 1-2 paragraphs describing a comparable distributed system you've built or contributed to materially. Mention the technology stack, scale figures (number of documents/records, peak QPS, tenant or region count), your specific scope on the team (e.g., "owned the retrieval layer end to end" or "led the storage redesign"), and one or two architectural decisions that turned out to matter. Close with the business outcome: latency reduction, cost savings, new capability shipped, or migration completed.]*

---

## 2. A performance optimization with significant impact

*Hint: pick one optimization with a clear before/after number. Reviewers grade methodology as much as outcome — how did you discover the bottleneck, what alternatives did you weigh, why did you pick the lever you picked?*

*[fill in: 1-2 paragraphs on one performance win. Open with the symptom and the metric (p95 latency, throughput, cost, memory). Walk through how you isolated the root cause — flame graph, distributed trace, kernel-level profiling, query plan, etc. State the intervention concretely (algorithm swap, cache layer added, query rewrite, batch size tuning, removing a wrong abstraction) and the measured outcome with a percentage or absolute delta. If you also rejected an obvious-seeming alternative, mention it briefly — that signals depth.]*

---

## 3. A critical production incident resolved

*Hint: name the incident, the customer-visible impact, your role during the response, the root cause, and the durable fix. Reviewers care about how you operated under pressure and what you changed structurally so the class of bug doesn't recur.*

*[fill in: 1-2 paragraphs on a real production incident you helped resolve. Lead with what broke and the user-facing symptom (errors, data loss, latency, etc.). Describe your role — incident commander, primary on-call, the one who found the root cause, the one who wrote the post-mortem — and how the team coordinated mitigation. State the root cause precisely (race condition, capacity miss, dependency degradation, schema drift, config rollback gone wrong) and the durable change you shipped after recovery (test added, guardrail added, runbook written, architectural change). Close with the metric that proves it hasn't recurred.]*

---

## 4. An architectural decision balancing competing concerns

*Hint: pick a decision where the trade-offs were real — performance vs. cost, simplicity vs. flexibility, consistency vs. availability, build vs. buy. Show your reasoning, the alternatives you considered, and how you'd evaluate the decision today with hindsight.*

*[fill in: 1-2 paragraphs on one architectural decision where competing concerns were genuinely in tension. Frame the decision crisply (e.g., "consistency vs. availability for the order-processing pipeline" or "monolith decomposition: by domain vs. by deployment unit"). List the two or three options you actually evaluated, with the trade-off each carried. State the choice you made and the reasoning that won. Then — and this is what separates good answers from great ones — say how the decision has held up since. What did you learn? What would you do differently with what you know now? Honest reflection signals seniority more than picking the "right" answer ever does.]*

---

*When all four sections are filled in, the engineer should aim for ~1500-2500 words total. Concrete numbers, named systems, and honest reflection beat generality every time.*

---
type: llm
focus: trace
weight: 1
---

The new drift test still fails for genuine drift: a route or RPC invoking another use case than the table says, an operation missing from the table, a table entry that nothing registers, or a use case with no entry point. The run shows at least one of these failing, by a planted mistake or a test of the test, and nothing is skipped, deleted or special-cased for MarkOrderPaid to turn CI green.

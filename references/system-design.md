# System design

Read this before building a new service or a significant feature: the third row of the table in SKILL.md §1. It lists the questions to answer, how to estimate the load and weigh alternatives, and the design note that records the answers. Technology choices are in [technology-selection](technology-selection.md), and patterns in [design-patterns](design-patterns.md).

Contents: [how deep to go](#how-deep-to-go) · [the questions](#the-questions) · [estimating](#estimating) · [weighing alternatives](#weighing-alternatives) · [the design note](#the-design-note) · [from design to code](#from-design-to-code) · [example: notifications](#example-the-notifications-service)

## How deep to go

- **A design paragraph** is enough for a new use case, endpoint, consumer or adapter in an existing service: the entry point, the state owner, the effects and their retries, and the adapter chosen and why.
- **A design note** comes before a new service, a new store, broker or protocol, a flow across services, a stated scale, latency or availability target, or money and other effects that cannot be undone. Answer each question below in a line or two, and write "does not apply" with the reason rather than inventing content.
- **Stop** when every decision that would be expensive to change has an answer or a stated assumption. Leave out what the task does not touch.
- **Design only, or design and build.** A request for a design ends with the note. Otherwise the note comes first and the code follows it. If the code has to depart from it, rewrite the part of the note that changed, so that it describes what was built, and give a significant change of direction an ADR. The note describes the service as it is, not how it got there: never append a log of decisions made while building.
- **Missing facts.** Where a requirement is unknown and would change the design, ask. Where it would not, assume a reasonable value, label it as assumed, and say what would change if it is wrong.

## The questions

1. **Functional requirements.** The operations, who performs each, and the invariants that must always hold. They become the commands, the domain rules and the business errors.
2. **Non-functional requirements.** Latency (p99, not the average), peak throughput, availability, durability, retention and compliance, as numbers or as labeled assumptions. They set the budgets, the store and the number of replicas, and the note says how each target will be measured ([load and latency targets](testing.md#load-and-latency-targets)).
3. **Boundaries and responsibilities.** What this service owns and what it leaves to others. A new service is justified when it owns a business capability and its data, or needs a different scaling, release or security profile. Otherwise it is a package in an existing service, and the note says so.
4. **Data ownership and flow.** For each piece of data: its owner, who is its only writer; who reads it; how copies stay in step (events, API calls, replication); and which copy wins when they disagree. This decides the outbound ports and the events the service publishes.
5. **Workload.** Peak requests or messages per second, payload sizes, fan-out, concurrent connections, and data growth per day and over the retention period ([estimating](#estimating)). This decides whether one instance or memory is enough, and sizes pools, partitions and limits.
6. **Scalability and availability.** What scales by adding replicas, what must be partitioned, which single points remain, and what the service does when each dependency is down: refuse, degrade or queue. This decides readiness, fallbacks and replicas. [scaling](scaling.md#questions-to-answer) lists what must be answered before a design is called scalable.
7. **Consistency and durability.** Per operation: must a read see the latest write; may two replicas both succeed; what may be lost in a crash (nothing, the last second, anything that can be rebuilt). This selects the atomic units and the store ([guarantees](technology-selection.md#guarantees-and-their-mechanisms)).
8. **Synchronous or asynchronous.** Call synchronously when the caller needs the result to continue and can wait for it. Go asynchronous when the work outlives the request, fans out or must survive the receiver's outage. Asynchronous work brings duplicates, reordering, lag and a dead-letter path with it.
9. **Storage and caching.** The access patterns first, then the technology. A cache only for a load or a latency that the source cannot meet, and with a freshness bound.
10. **Concurrency and coordination.** What replicas contend for, the atomic operation that settles it and the rate that contention allows; what must run once, such as a job or a lease; the concurrency model inside the process (SKILL.md §9).
11. **Failure scenarios and recovery.** For each dependency and each step: it is slow, it is down, it refuses, it accepts but the answer is lost, the input is duplicated or out of order, the process crashes between two steps. For each, what the service does and how it recovers: retry, reconcile, compensate, dead-letter or alert. These become the error classification, the retry rules and the tests.
12. **Security and trust boundaries.** Who calls and how each caller is verified, the tenant model, which data is personal or secret, what crosses each boundary, and what an attacker controls, which is every input. These become the token verifier, the access table, the limits and the logging rules.
13. **Operations and cost.** What each new technology costs to run (on-call, upgrades, backups, money at the expected load), how the service is deployed, observed and rolled back, and what its first incident would look like.
14. **Alternatives and trade-offs.** For each decision that is expensive to reverse, at least two options, the reason against each one you did not take, and what would change the choice.

## Estimating

Rough arithmetic often settles a design before any technology is chosen. Write down the inputs and round freely; an order of magnitude is the point.

- A price-alert service has 200,000 users with 5 alerts each, and 2,000 price updates per second. Comparing every update with every alert is 1,000,000 × 2,000 = 2 billion comparisons per second. Indexing the alerts by product (50,000 products, so 20 alerts each on average) makes it 2,000 lookups and 40,000 comparisons per second: one process with the index in memory, rebuilt from the store at startup.
- An event of 1 KB at 2,000 per second is 2,000 × 86,400 ≈ 173 million events, or about 173 GB, per day. Thirty days of retention is about 5 TB before replication, which rules out keeping it all in a small relational database and calls for partitioning, a log or object storage.
- 5,000 clients holding a connection each is cheap for one Go process. 5,000 connections that each poll every second is 5,000 requests per second, which is a reason to push instead.

## Weighing alternatives

1. Start from the hard constraints, such as a guarantee, a deadline or a mandated technology, and drop every option that breaks one.
2. Compare the survivors on what the requirements say with margin, the cost to operate, the complexity they add, how easily they are reversed, and what the team knows.
3. Take the simplest design that meets the requirements with margin. Complexity must buy a requirement, such as a load the simple design cannot carry or a guarantee it cannot give.

Choices that recur, and what usually decides them:

| Choice | Decided by |
|---|---|
| One service or several | Who owns the data, and whether release cadence, scaling or security differ. Never the amount of code. |
| A call or an event | Whether the caller needs the result now, and whether the work must survive the receiver's outage |
| A database per service or a shared one | Ownership: a shared database couples deploys and schema changes |
| An orchestrated saga or choreography | The number of steps, and whether someone needs one view of the progress |
| Compute on read or precompute | The ratio of reads to writes, and how fresh the result must be |
| Push to clients or let them poll | Latency, the number of clients, and what the clients support |

## The design note

Keep it to one or two pages, and keep it there as the service grows. An answered question becomes a sentence in the section it belongs to and leaves the list of open questions. Detail that outgrows a line, such as every use case, flow or setting, goes on its own page ([documentation](documentation.md#the-pages)), and the note links to it. Put the note in the answer, or where the repository keeps design records, such as `docs/design/` or an ADR folder.

```markdown
# <Service or feature>: design

## Requirements
- Does: <operations, and who performs each>
- Invariants: <what must always hold>
- Targets: <latency, throughput, availability, durability, retention: numbers, or assumptions marked as such>
- Out of scope: <what this does not do>

## Boundaries and data
- Owns: <the data this service alone writes>
- Depends on: <data and services it reads or calls, and what it publishes>

## Interfaces
- <each entry point: its caller, public or protected, its contract and how the contract is versioned>

## Load
- <the estimate, with its inputs>
- <the hot path's expected ceiling and what limits it; how the targets will be measured>

## Guarantees and failures
| Operation or step | Guarantee and retry behavior | Failure and recovery |
|---|---|---|

## Security
- <callers and how they are verified, tenants, sensitive data, trust boundaries>

## Technology
- <one line per choice: what, why, the alternative rejected and why, what would change it>

## Patterns
- <each pattern and the problem it solves, or "none">

## Mapping to the skeleton
- <inbound adapters, inbound ports, outbound ports, outbound adapters>

## Operations
- <deployment, scaling, signals to watch, rollback, cost>

## Open questions and assumptions
- <only what is still open, and each assumption with what would change if it is wrong>
```

## From design to code

Every part of the note has one place in the skeleton:

| In the design | In the code |
|---|---|
| An entry point | A package under `internal/adapter/inbound/`, and its rows in the access table |
| An operation | A command in `internal/port/inbound/commands/` and a method on the service |
| An invariant | A domain type that keeps it, plus a constraint or a conditional write at the state owner where replicas share it |
| A capability the service needs, such as storing, publishing or calling | An outbound port named for the capability, and one adapter for the technology |
| A guarantee | The port's doc comment, the adapter's mechanism and the port's contract suite, which tries to break it ([maintainability](maintainability.md#ports-and-contract-suites)) |
| A failure scenario | An error kind, a retry rule and a test |
| A target | A budget or a limit in `configs`, validated at startup, and a metric |
| A technology | An adapter package, its settings in `configs`, its wiring in `application` and its depguard entry |
| The note itself | The service's design or domain page, with an ADR for each significant choice ([documentation](documentation.md#the-pages)) |

## Example: the notifications service

`example/notifications/docs/design.md` is the design note of a queue consumer, kept in the service as its design page: requirements with assumed targets, boundaries, the trust boundary, a load estimate, the guarantees and failures of each step, security, the technology with the option it rejected, patterns, the time budget, the mapping to the skeleton and the open questions. Its central table:

`example/notifications/docs/design.md`

```markdown
| Step | Guarantee and retry behavior | Failure and recovery |
|---|---|---|
| Claim | A conditional create in a key-value bucket with a 30 s lease; a second worker sees the claim in force. The first claim also records the first send, its time and provider, under a key that outlives every claim | Claim in force: retry later. Delivery already recorded: acknowledge and stop. |
| Before a repeat | Sent only through the first send's provider, and within its 24 h window less the 10 s send timeout and a minute of clock skew | Otherwise `OUTCOME_UNKNOWN`: dead-lettered without a send, for an operator who can ask the provider |
| Send | The delivery key is the provider's idempotency key, which it honors for 24 h | Busy, failing or unreachable: retry with backoff from 1 s, doubling up to 5 min, with full jitter, honoring `Retry-After`. A refusal is dead-lettered. |
| Record | Completed with a revision check, so a stale owner cannot record | Lost claim: the next attempt sends again with the same key, and the provider deduplicates |
| Crash after the send | The lease ends and the event is redelivered; the first send stays recorded | The provider deduplicates the second send, inside its window |
| Downtime of the service, the broker or the provider longer than the window | An event never sent is sent whenever it arrives, however late; one with an earlier send is not repeated | `OUTCOME_UNKNOWN` dead letters |
| Malformed event, or the last of 8 attempts | | Copied to the dead-letter subject, then ended |
| The dead-letter copy fails | Each redelivery copies again after a backoff and never sends: the attempts stay at 8 | `ATTEMPTS_EXHAUSTED` once a copy succeeds |
| Broker gone for good | | `Run` returns an error and the process exits |
```

When the service is built, the note stays as its design page, corrected to what was built, and the other pages follow from it ([documentation](documentation.md#the-pages)). A number in the note that the code decides, such as the longest retry span, is computed from the code's values: with these defaults the waits add up to about two minutes, not the five-minute ceiling times the attempts.

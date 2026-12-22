# Service documentation

Read this when you create a service, change behavior that callers, operators or maintainers can see, or review a service's documentation. The documentation lives in the service's repository and changes with the code. This page covers which pages a service needs, what each holds, how to write only what is true, the tests that keep it true, the validators, and the final review. `// ...` marks omitted lines.

Contents: [the pages](#the-pages) · [what each page holds](#what-each-page-holds) · [write what is true](#write-what-is-true) · [keep the docs true](#keep-the-docs-true) · [validate what tools can check](#validate-what-tools-can-check) · [update with the change](#update-with-the-change) · [the final review](#the-final-review)

## The pages

| Deliverable | Holds | Orders: HTTP, gRPC, PostgreSQL | Notifications: a consumer | Thumbnails: small and stateless |
|---|---|---|---|---|
| README | purpose, boundaries, dependencies, setup, local run, tests, a working example, links | `README.md` | `README.md` | `README.md`, which holds every other page as a section |
| Domain and architecture | glossary, invariants, ownership, trust boundaries, adapters, trade-offs | `docs/domain.md` | `README.md` (glossary), `docs/design.md` | `README.md` |
| Interface contracts | the machine-readable contract and what it cannot say | `api/openapi.yaml`, `orders.proto` in `contracts`, the RPC guide in `docs/api.md` | `api/asyncapi.yaml` | `api/openapi.yaml` |
| API usage | permissions, examples, limits, errors, retries, compatibility | `docs/api.md` | `docs/events.md` | `README.md` |
| Business flows | a section per use case: a diagram where there are decisions to show, a few sentences for the common path; a state diagram per lifecycle | `docs/flows.md` | `docs/flows.md` | `README.md`, one flow and no lifecycle |
| Data and operations | storage, configuration, startup and shutdown, logs, troubleshooting, recovery, deployment | `docs/operations.md` | `docs/operations.md` | `README.md`, no storage |
| Maintenance | where a change goes, a worked change, adding an adapter, decisions | `docs/maintenance.md`, `docs/adr/` | `docs/maintenance.md`, `docs/adr/` | `README.md` |

- Write the pages the service needs, and leave out what does not apply: no section for a store the service does not have, and no template headings without content. A one-line answer to a question a reader will ask is content: "There is no list operation, so nothing is paginated."
- Write each fact once, on the page its reader opens, and link to it from the others. The docs grow with what the service does differently, not with the number of its operations: a table row, a sentence or a link usually says enough for an operation like the others.
- A small service combines short sections in one README, as `thumbnails` does. Move a section to a page of its own once it serves one kind of reader and has grown long enough that the others scroll past it.
- Reuse the repository's conventions: its docs folder, its page names, its docs site. Where a contract can generate a reference, such as an OpenAPI renderer, link the generated view instead of copying the schema into prose.
- The contract is the one authority for shapes: routes, fields, types, bounds, status codes. The prose holds what a schema cannot: why, in which order, what to do after a failure, and what is guaranteed.

## What each page holds

**README.** One paragraph of purpose: what the service does and for whom. Boundaries: what it owns, what it does not, who calls it. A dependencies table: each dependency, what it is used for and what happens when it is unavailable. Setup and a local run with commands that work, the required configuration, the test commands, one working example, and a table of the deeper pages.

**Domain and architecture.** The glossary ([domain-language](domain-language.md#the-glossary)). The invariants, each with its authoritative place ([maintainability](maintainability.md#one-place-per-rule)). Ownership of each piece of state. The trust boundaries: who is verified where, and what is assumed of the network. An architecture diagram of the adapters and ports. A table that traces each business action from its entry point to its use case, flow and tests. The trade-offs, each with what would change it.

**Interface contracts.**

- HTTP: OpenAPI 3.1 in `api/openapi.yaml`. Every route and method, the `operationId` of a new operation equal to its use case's name in lowerCamel (a published one keeps its ID, and a legacy one is marked `deprecated: true`), each operation's permission as a security scope and `security: []` for public routes, parameters and bodies with bounds and units, and every error response with an example.
- gRPC: the `.proto`, without comments, whose names say what each element is, and an RPC guide in the API page that describes every RPC (request, response, permission, retry behavior, error reasons), every field (meaning, units, bounds, presence) and every enum value, with metadata, deadlines and examples ([grpc](grpc.md#proto-rules)).
- Events: AsyncAPI 3 in `api/asyncapi.yaml`, or versioned schemas with a page per channel. Channels, the operations the service sends and receives, message headers and payloads with bounds, and examples. The channel page states delivery and ordering guarantees, retries and dead letters.
- A command-line tool, a job or a stream: commands and flags with exit codes; a job's schedule, input, output and whether a rerun is safe; a stream's message types, limits, keepalives and how to resume.

**API usage.** Written for a caller who reads nothing else: how to authenticate and which permission each operation needs; requests and responses that a test has run; validation rules, units and limits; success responses; a reasons table with what to do for each reason; failures without a reason, such as 504 and 500; deadlines; which operations are safe to retry, which need an idempotency key, and what a lost response means; pagination where an operation returns a list; and the compatibility policy, which says what may appear within a version and what never changes.

**Business flows.** A section per use case, under a heading named exactly like the use case. Draw a Mermaid sequence diagram for a use case with something to show: a write and its atomic boundary, a call to another service, an asynchronous step, a change of lifecycle state, or a decision that sends callers down different paths. Show the caller, the decisions, the state changes and the atomic boundary: where the transaction or the conditional write begins and ends, as `BEGIN` and `COMMIT` steps or a `rect` block. Under the diagram, a failures table gives what happens, what the caller sees, the state afterwards and the recovery, including a lost response and a retry. A use case on the common path, such as a read that verifies the caller, checks the input, reads and maps errors as every other operation does, gets a few sentences instead: what it reads, in which scope, and anything that differs from the common path (`example/orders/docs/flows.md` § GetOrder). A diagram that repeats another with different names costs every reader and every change, and shows nothing new. Add a `stateDiagram-v2` for each lifecycle with meaningful states, such as an order's status or a delivery's claim, whose transitions are the domain's.

**Data and operations.** Storage: entities and relationships (a diagram or a table per store), constraints, migrations and how to apply them, retention and cleanup. Configuration: a table of every variable with its default and meaning, the required ones marked, and the secrets named but never shown. Startup, readiness and shutdown, in the order they happen. Observability: the log messages and their fields, the metrics, and what is missing, labeled. Troubleshooting: symptom, cause, action. Safe recovery, such as replaying dead letters. Deployment and rollback: what must stay compatible between releases.

**Maintenance.** Where each kind of change goes, a worked example of a likely change, how to add an adapter, which contracts and pages to update, compatibility and migrations, and the decisions ([maintainability](maintainability.md#show-where-the-next-change-goes)).

## Write what is true

- Document implemented behavior. Before writing a sentence about what the service does, find the code that does it. What you cannot find in the code is not a fact about the service.
- Label everything else, with these words in bold so a reader can search for them: **Assumption:** what the service relies on outside the repository, such as TLS terminated by the platform; **Limitation:** a known gap, such as no metrics; **Proposed:** an improvement that is not built.
- Never invent endpoints, infrastructure such as manifests or dashboards that do not exist, operational guarantees such as an availability target nobody set, secrets or their values, or test results. Secrets appear by name, as the configuration code reads them.
- **A guarantee names its proof.** "Exactly one replica runs this job" or "a failing event does not block the others" is followed by the test that shows it, as a code span (`TestAFailingMessageDoesNotBlockTheOthers`). A test checks that each named test exists, and a reviewer checks that it proves the sentence. A guarantee without a test is an **Assumption** or a **Limitation**. Comparing names alone lets a false sentence pass.
- Quote numbers from the code: limits, defaults, timeouts and retry schedules come from the constants and the configuration, and a test compares them. Compute derived numbers, such as the longest retry span, from the code's values.
- Make examples real: a test sends each request to the service and compares the response, or the example is labeled as illustrative. Use placeholders such as `<PNG 640x480>` for bodies a page cannot show, and let the test generate and check them.
- Write for the reader of each page: a caller, an operator or a maintainer. Prefer short sentences, tables for facts that repeat, and the glossary's terms only.

## Keep the docs true

A drift test reads a fact from a page or a contract and compares it with the code that the fact describes, in both directions: everything the code has is documented, and everything documented exists. It sits next to that code, so the failure points at the change that caused it, and it says which page to update. `common/doccheck` reads the Markdown and YAML for these tests ([shared-modules](shared-modules.md#commondoccheck)).

`example/orders/internal/application/test/docs_test.go`

```go
func TestReasonsAreDocumented(t *testing.T) {
	visible, internal := map[string]bool{}, map[string]bool{}
	for _, r := range doccheck.Reasons(t) {
		if r.Kind == errs.Internal {
			internal[r.Name] = true
		} else {
			visible[r.Name] = true
		}
	}
	compareReasons(t, "docs/api.md", "Errors", visible)
	compareReasons(t, "docs/operations.md", "Internal reasons", internal)
}
// ...
func compareReasons(t *testing.T, page, section string, want map[string]bool) {
	t.Helper()
	documented := map[string]bool{}
	for _, row := range doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, page), section)) {
		documented[doccheck.Text(row["Reason"])] = true
	}
	for name := range want {
		if !documented[name] {
			doccheck.Errorf(t, "the code returns %s, which %s § %s does not list", name, page, section)
		}
	}
	for name := range documented {
		if !want[name] {
			doccheck.Errorf(t, "%s § %s lists %s, which the code does not return here", page, section, name)
		}
	}
}
```

The examples check each kind of fact once. Paths are under `example/`.

| Fact | Documented in | Compared with | Test |
|---|---|---|---|
| Routes, methods, permissions | `api/openapi.yaml` | the route table and its policies | `orders/.../httpapi/test/openapi_test.go`: `TestRoutesMatchTheOpenAPIContract` |
| Each operation invokes the use case it is bound to | the use-case table in `docs/domain.md` | a call to every registered route and RPC with a recording fake, and the use case that ran (`doccheck.UseCaseOf`) | `TestRoutesInvokeTheirUseCases`, `TestRPCsInvokeTheirUseCases` |
| JSON fields | OpenAPI schemas | the response types, by reflection | `TestJSONTypesMatchTheSchemas` |
| RPCs and their permissions | the RPC guide in `docs/api.md` | the generated service descriptor and the policy table | `orders/.../grpcapi/test/rpcguide_test.go` |
| Proto fields and enum values | the RPC guide's field table and the statuses table in `docs/api.md` | the field names of every message an RPC takes or returns, and the enum's values | `TestRPCGuideDescribesEveryField`, `TestOrderStatusesTableMatchesTheContract` |
| Error reasons and their statuses | the reasons tables | every `errs.New` in the module, and the error mapping | `TestReasonsAreDocumented`, `TestReasonsTableMatchesTheStatusCodes` |
| Limits | the limits table, the contract's bounds and the glossary rows that name a limit's constant | the domain's constants | `TestLimitsAreDocumented`, `TestGlossaryMatchesTheCode` |
| Configuration | the configuration table | the `env` tags, defaults and required checks | `orders/configs/test/config_test.go`: `TestConfigurationTableMatchesTheCode` |
| Event fields, headers, subjects, dead-letter reasons | `api/asyncapi.yaml`, `docs/events.md` | the event type, the consumer and the default subjects | `notifications/.../consumer/test/asyncapi_test.go`, `notifications/configs/test/docs_test.go` |
| A provider's answers | the table in `docs/operations.md` | the client's classification of each status | `notifications/.../mailclient/test/docs_test.go` |
| A flow per use case, showing that use case | the headings of `docs/flows.md` and their diagrams | the inbound port's methods, with a diagram for each that writes or has another effect; the routes the use-case table binds to the section's use case, and the calls to other services that the code makes for it; the reasons and settings the code has | `TestEveryUseCaseHasAFlow`, `TestFlowsShowTheirOwnUseCase` |
| Lifecycles | the state diagrams | the domain's transitions or the stored statuses | `TestLifecycleMatchesTheDomain`, `TestDeliveryLifecycleMatchesTheStatuses` |
| Storage | the data diagram | the migration's tables and columns | `orders/.../postgres/test/docs_test.go`: `TestDataDiagramMatchesTheSchema` |
| Examples | the `http` and `json` blocks | the real handler, or the whole service with an embedded broker | `TestDocumentedHTTPExamples`, `TestDocumentedRPCExamples`, `TestDocumentedExamplesRunEndToEnd` |
| The use-case table | `docs/domain.md` or the README | the inbound port, and the routes and RPCs the contracts declare; at least one entry point per use case | `TestUseCaseTableMatchesTheContracts` |
| Files and tests the docs name | code spans ending in `.go`, and code spans naming a `TestXxx` | the module's files and its declared tests | `TestNamedFilesAndTestsExist` (`doccheck.GoFiles`, `doccheck.TestNames`) |

- Parse the structure the page already has: headings, the first table of a section, code spans, fenced blocks, and in a diagram the names the code also has: routes, use-case calls, reasons. Do not add markers to the prose for the tests' sake, and do not compare sentences.
- Check a fact against what the code does where you can, not against a naming convention: a probe that calls each registered operation proves its binding, where comparing names forbids a legitimate legacy name and still misses a handler that calls the wrong use case.
- Fail with the page, the section and the fact: "the code returns ORDER_NOT_FOUND, which docs/api.md § Errors does not list". `doccheck.Errorf` adds the hint to update the documentation and the code together.
- Test the test once: break the page on purpose, as a planted mistake, and watch the test fail before you trust it.

## Validate what tools can check

Pin each tool's version in CI. These versions were run against the examples.

| What | Tool | Command |
|---|---|---|
| OpenAPI | Redocly CLI | `npx @redocly/cli@2.91.0 lint api/openapi.yaml` |
| AsyncAPI | AsyncAPI CLI | `npx @asyncapi/cli@3.6.0 validate api/asyncapi.yaml` |
| Protobuf | buf | `buf lint`, `buf breaking --against '.git#branch=main'`, then `buf generate` and `git diff --exit-code gen/` |
| Mermaid diagrams | mermaid-cli | `npx @mermaid-js/mermaid-cli@11.17.1 -i docs/flows.md -o /tmp/flows.md`, for each page with a diagram: it fails on a diagram that does not parse |
| Relative links and anchors | this skill's `scripts/check-links.py` | `python3 <skill>/scripts/check-links.py .` |
| Everything else | the drift tests | `go test ./...` |

mermaid-cli drives a headless Chrome through Puppeteer. Where Chrome is installed already, skip Puppeteer's download with `PUPPETEER_SKIP_DOWNLOAD=true` and pass a configuration file with `-p` that names the browser's `executablePath`.

## Update with the change

A change that alters behavior updates, in the same change, every page and contract that describes it, and only those:

| Change | Update |
|---|---|
| A limit | the constant, the contract's bound, the limits table, an error message that states the limit, an example that shows it |
| A new or changed error reason | the reasons table with what to do, the contract's error examples, and an example if callers will meet it |
| A new use case | the port, the contract, the use-case table, a flow, the permissions, the glossary, an example |
| A new setting | the configuration table, and the README if it is required |
| A new adapter or dependency | the README's dependencies, the configuration, the trade-offs, an ADR if it replaces a decision |
| A rename that is not published | the glossary and the code; the wire keeps its name ([domain-language](domain-language.md#vendor-and-legacy-names)) |

Run `go test ./...` first: the drift tests list what the change left out of date.

## The final review

Answer three questions with the evidence, a page and its section, or name the gap:

1. **Can a teammate trace a business action from its entry point to its outcome?** The use-case table names the route or RPC, the use case, the flow and the tests. The names are the same in each, and the flow shows the decisions, state changes and failures.
2. **Can they add another implementation without rewriting unrelated code?** The port states its guarantees in domain terms, a contract suite tests them, and the maintenance page lists the packages an adapter touches and the ones it does not.
3. **Can a caller use the service and recover from failure using the docs alone?** The API page states the permissions, limits and reasons, says what to do after each failure and after a lost response, and its examples were run by a test.

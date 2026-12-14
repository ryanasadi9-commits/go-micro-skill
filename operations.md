# Operating Go services: practices for people

These are the team and release practices that the original rulebook mixed into its coding rules. They describe how people run releases, own shared code and retire contracts. An assistant cannot follow them while generating code, so the skill does not load this file. It points here when code depends on one of them.

## Ownership

- Every service, shared module (`common`, `contracts`) and proto package has a named owning team, recorded where your organization keeps such records.
- Owners of shared modules keep the dependency lists small, publish release notes that mark breaking changes, and document the upgrade path for each one.
- A change to `contracts` is reviewed by the owner of the service that implements the contract.

## Releases and rollout

- Before rollout, check that required configuration is present, readiness reflects the service's ability to serve, and the stop budgets fit the platform: `SHUTDOWN_DRAIN_DELAY` plus `SHUTDOWN_TIMEOUT` is less than `terminationGracePeriodSeconds`.
- Roll out gradually. Watch error rates, latency and saturation, and roll back on regressions.
- Every release can run next to the previous one: during a rolling deploy both serve traffic against the same schema and the same contracts.
- A rollback must be as safe as the rollout. Do not ship a release whose rollback would need a schema change.
- Record failing or skipped checks in the release notes as they are, never as passed.

## Database changes across releases

A change that removes or renames anything takes several releases:

1. **Expand.** Add the new column, table or index in a backward-compatible way, for example as nullable or with a default.
2. **Migrate.** Deploy code that writes both shapes and reads either. Backfill in bounded, resumable batches, and verify the result.
3. **Switch.** Deploy code that uses only the new shape.
4. **Contract.** In a later release, after the previous release can no longer roll back onto the old shape, remove the old column or index.

Before a destructive step, assess lock duration, rollback compatibility and recovery, and schedule it for a window with enough capacity. Migrations that need long locks or large rewrites get a written plan and an owner on call.

## Contract versions

- Clients and servers deploy independently. Test mixed versions: a new client against the old server, and an old client against the new server.
- A new major version (`v2`) runs next to the old one. Give consumers a migration window with a published date.
- Retire an old version only after metrics or access logs confirm that nothing still calls it.
- Removed fields are `reserved`, and their numbers and names are never reused.

## Shared module upgrades

- Services pin released versions of shared modules and upgrade on their own schedule. Upgrade one service at a time and run its full test suite.
- Security fixes in shared modules come with a deadline by which every dependent service must upgrade, and the owner tracks it.

## Incidents and data

- Idempotency keys are kept for longer than the longest client retry window. Changing the retention period is a contract change for clients.
- Operations that ended in an ambiguous state, such as a provider that timed out after accepting a request, go to a review queue with an owner. They are never left for automatic retries.
- Cross-tenant administrative access is authorized per use, logged, and reviewed.

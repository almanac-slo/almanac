# ADR-0056: Application responsibilities

- Status: accepted
- Created: 2026-12-12
- Accepted: 2026-12-12
- Approval: Maintainer authorized the nine application boundary changes.
- Related specs: [Backfill](../specs/0008-backfill-and-repair.md), [Protocol](../specs/0009-agent-protocol-and-ownership.md), [API and CLI](../specs/0010-api-and-cli.md), [UI](../specs/0012-user-interface.md)
- Supersedes / superseded by: none

## Context

HTTP resources duplicate request parsing. Agent execution, delivery and lease
decisions share mutable state. The datasource browser derives usage from a
limited scan of SLI pages that can finish after a newer refresh.

## Decision

Share transport mechanics while preserving route-specific limits and errors.
Separate SLI operations from datasource diagnostics. Keep the agent's existing
lock and admission model, with distinct owners for live buffering, scheduling,
execution and session reconciliation. Decode each message into a validated
payload before dispatch. Attach usage to datasource reads in the backend and
scope browser work to the current request. Check dependency direction in tests.

## Alternatives considered

A framework for handlers would obscure resource-specific rules. Additional
worker queues would complicate lease transitions. Client-side scans cannot
guarantee exact totals across pages.

## Consequences

Keep existing CLI output, wire validation and live capacity. Usage metadata is
additive and must respect session visibility. Regenerate clients with the API.

## Revisit conditions

Revisit if resource visibility or the agent's concurrency model changes.

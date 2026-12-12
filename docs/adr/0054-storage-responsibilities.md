# ADR-0054: Separate storage, calculation and scheduling responsibilities

- Status: accepted
- Created: 2026-12-12
- Accepted: 2026-12-12
- Approval: Maintainer authorized the storage review recommendations and implementation.
- Related specs: [Storage](../specs/0007-storage-and-retention.md), [Operational reads](../specs/0019-backend-performance-and-derived-data.md)
- Supersedes / superseded by: none

## Context

Storage callers repeat session cleanup and authority checks. Independent read
paths classify the same evidence differently. Scheduled work and pure calculation
rules are hard to exercise separately from PostgreSQL.

## Decision

Keep SQL, pool admission, locks, snapshots and publication fences together in
storage. Pair each authenticated transaction with its authority and cleanup.
Keep calculation rules in the existing SLI and SLO packages, with explicit
times and no transport dependencies. Use one mapping for SLO response metadata.
Separate scheduler lifetimes and bounded work dispatch from database operations.
Keep the existing derived payload format and application entry points.

## Alternatives considered

Moving all SQL behind repository interfaces would add indirection without
removing duplicated policy. Moving authorization outside transactions would
separate checks from the state they protect.

## Consequences

Pure policy can be tested without PostgreSQL. Storage still handles serialized
projections because their publication and recovery depend on the persisted
format. Callers that detach a snapshot must reacquire authority before publishing.

## Revisit conditions

Revisit when another persistence engine, independent worker deployment or a
new projection format requires a different boundary.

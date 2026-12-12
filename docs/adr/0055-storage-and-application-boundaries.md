# ADR-0055: Storage and application boundaries

- Status: accepted
- Created: 2026-12-12
- Accepted: 2026-12-12
- Approval: Maintainer requested completion of phases 3–8 of the storage plan.
- Related specs: [Storage](../specs/0007-storage-and-retention.md), [Backfill](../specs/0008-backfill-and-repair.md), [Operational reads](../specs/0019-backend-performance-and-derived-data.md), [Extrema](../specs/0020-cumulative-slo-calculation.md)
- Supersedes / superseded by: none. Extends [ADR-0054](0054-storage-responsibilities.md).

## Context

HTTP generation used to determine the format of persisted projections. Changes
to measurement policy and scheduling also required editing transaction code.

## Decision

Keep independent typed operational projections with compatibility tests against
the HTTP contract. Preserve the current JSON format and receipt metadata.
Move calculation, compilation, planning and retry policy into packages that can
run without PostgreSQL. Storage owns SQL, authentication, fences, locks, and
atomic publication. Use a single runtime argument for each pooled operation.
Check dependencies in ordinary Go tests.

## Alternatives considered

Aliasing generated responses would keep storage coupled to HTTP generation.
Converting via JSON on every request would add work to the read path.
Moving transaction boundaries across service calls would risk mixed snapshots.

## Consequences

Projection changes require coordinated contract reviews. A domain rule can
change independently of a query or pool. Preserve the existing bounded workers
and separate historical admission.

## Revisit conditions

Revisit when stored and served versions need different compatibility lifetimes.

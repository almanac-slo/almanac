# Storage reliability and ownership

Approved implementation scope, 2026-12-12. Preserve public contracts and canonical data.

1. Reproduce and fix projection integrity, active job visibility, replay after
   retention splits, eligible gap ordering and equal-time agent status. Verify
   with PostgreSQL fixtures, including healthy siblings, limits and restart-safe receipts.
2. Move pure decisions into SLI/SLO packages, unify SLO mapping, simplify
   authenticated transactions and separate worker scheduling from database work.
Verify integrated storage and application paths and publish dependent PRs.

Governing contracts include [storage](../specs/0007-storage-and-retention.md),
[backfill](../specs/0008-backfill-and-repair.md),
[ownership](../specs/0009-agent-protocol-and-ownership.md) and
[derived data](../specs/0019-backend-performance-and-derived-data.md).

## Application boundaries under [ADR-0055](../adr/0055-storage-and-application-boundaries.md)

3. Isolate operational projections. Check persisted fields, nullability and JSON keys against HTTP.
4. Separate historical admission, sweep planning and retry policy. Preserve receipts and active leases.
5. Move alert claim orchestration out of SQL adapters. Preserve pinned cutoffs and failure budgets.
6. Separate maintenance window planning and compilation. Check grid edges and paged unions.
7. Extract derived scheduling and operational response assembly. Preserve exact samples and authority.
8. Standardize runtime injection and enforce import boundaries. Check pool choice and cancellation.

Use focused package tests for each boundary. CI owns broad suites.

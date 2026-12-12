# Storage reliability and ownership

Approved implementation scope, 2026-12-12. Preserve public contracts and canonical data.

1. Reproduce and fix projection integrity, active job visibility, replay after
   retention splits, eligible gap ordering and equal-time agent status. Verify
   with PostgreSQL fixtures, including healthy siblings, limits and restart-safe receipts.
2. Move pure decisions into SLI/SLO packages, unify SLO mapping, simplify
   authenticated transactions and separate worker scheduling from database work.
3. Verify integrated storage and application paths and publish dependent PRs.

Governing contracts include [storage](../specs/0007-storage-and-retention.md),
[backfill](../specs/0008-backfill-and-repair.md),
[ownership](../specs/0009-agent-protocol-and-ownership.md) and
[derived data](../specs/0019-backend-performance-and-derived-data.md).

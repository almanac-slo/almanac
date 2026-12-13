# ADR-0057: Run performance benchmarks on demand

- Status: accepted
- Created: 2026-12-13
- Accepted: 2026-12-13
- Approval: Maintainer requested disabling nightly runs at this stage.
- Related specs: [SPEC-0014](../specs/0014-delivery-and-verification.md), [SPEC-0019](../specs/0019-backend-performance-and-derived-data.md)
- Supersedes / superseded by: supersedes only the nightly schedule in [ADR-0033](0033-simple-test-suite.md).

## Context

The scheduled benchmark interrupted post-merge verification on main.

## Decision

Run `make test-perf` on demand locally or via the manual standard CI profile.

## Alternatives considered

A separate concurrency group would avoid cancellation but retain the nightly cost.

## Consequences

Performance acceptance criteria remain unchanged. Detecting drift between releases
now requires an explicit run.

## Revisit conditions

Reconsider scheduling when routine performance monitoring is needed.

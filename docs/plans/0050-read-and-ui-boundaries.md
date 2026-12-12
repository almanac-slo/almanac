# Authenticated reads and application responsibilities

Continue [ADR-0055](../adr/0055-storage-and-application-boundaries.md) and
[ADR-0056](../adr/0056-application-responsibilities.md) without changing the
API, database schema, authority model or page layout.

1. Reproduce concurrent session touches and recover whole authenticated alert
   reads without retaining partial results or retrying writes.
2. Batch reassignment reads on datasource pages and agent configuration loads.
   Preserve ordering, lookahead, assignment visibility and configuration limits.
3. Isolate configuration assembly and secret release from ownership transitions.
4. Separate agent client validation, transport failures and lifecycle operations.
5. Separate SLI navigation, list, create and detail work. Preserve draft recovery,
   cancellation, history and [the retained reference](../design/slo-visual-reference.md).
6. Review agent and authentication screens for independent workflows. Preserve
   session expiry, permissions, one-time secrets and keyboard navigation.
7. Protect the resulting boundaries with focused regression checks.

Use focused PostgreSQL, Go and browser checks under [testing](../testing.md).
Hosted CI verifies each dependency before merge.

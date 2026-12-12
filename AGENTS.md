# Working on Almanac

Almanac is a single-tenant, multi-user Go application for collecting SLIs,
measuring SLOs, error budgets and burn rates, reporting and alerting.

## Start or resume

- Inspect git state and preserve unrelated work. Use the primary checkout only
  for git inspection and worktree management. Every task, including reviews and
  documentation, needs its own branch and worktree under the ignored `.worktrees/`.
  Create or verify it without asking for separate permission.
- Read applicable directory instructions. For delivery, check [status](docs/status.md),
  the active plan or task, its branch and current evidence. Verify previous results
  and running services before relying on them.
- Follow accepted specs and ADRs, including later amendments. Drafts are proposals.
  Resolve conflicts with the maintainer before the affected change and continue
  independent authorized work.

## Ownership and authorization

- One primary agent owns delivery. Delegate only when independent work lets the
  primary agent make useful progress concurrently.
- Complete authorized work autonomously. The maintainer approves new specs,
  ADRs and changes to scope, public contracts or architecture. Record explicit
  conversation approval once. Routine fixes within accepted contracts can proceed.
- Commit, push, publish and merge only when authorized. Publishing a PR does
  not authorize merging. For unattended delivery, use verified native stacked
  PRs against their dependencies. Follow the workflow for feedback and merging.

## Required reading by task

| Work | Read before starting |
| --- | --- |
| Delivery, implementation, delegation or PRs | [Ways of working](docs/ways-of-working.md) and [task format](docs/tasks/README.md) for task records |
| Setup, commands or verification | [Command discipline](docs/commands.md) and [testing strategy](docs/testing.md) |
| Behavior or design | Applicable [specs](docs/specs/README.md), [ADRs](docs/adr/README.md) and plan. Use the [documentation map](docs/README.md) and [review guide](docs/review-guide.md) for context. |
| Storage or application boundaries | [ADR-0054](docs/adr/0054-storage-responsibilities.md), [ADR-0055](docs/adr/0055-storage-and-application-boundaries.md) and [ADR-0056](docs/adr/0056-application-responsibilities.md) |
| UI | [Design system](web/DESIGN_SYSTEM.md), applicable [approved mocks](docs/design/mocks/README.md) and [screen decisions](docs/review-guide.md#recommended-reading-order) |

## Architecture and engineering

- Define the observable outcome and acceptance criteria first. Keep changes
  small and independently reviewable. Preserve behavior when refactoring and
  check affected callers, persisted data, generated contracts and tests.
- Keep calculations, business policy and scheduling independent of SQL and
  transport. Storage owns SQL, transactions, authority checks, locks, snapshots
  and atomic publication. Keep HTTP and CLI concerns at their entry points.
  Separate independent responsibilities and test dependency direction.
- Prefer simple, idiomatic Go. Reuse existing code where it fits. Introduce
  interfaces where consumers need them. Remove obsolete paths when safe.
  Explain new dependencies and record architectural decisions in an ADR first.
- Before Go edits, read the full Modern Go list for the version in `go.mod` and
  relevant explanations. From the host run
  `make shell CMD='make generate GENERATE_MODE=go-guidelines'`.
  Report unavailable tooling or a version mismatch.
- Propagate cancellation through I/O, bound concurrency and retries, and handle
  shutdown, partial failures and stale responses explicitly. Protect credentials
  in storage, logs, responses and artifacts. Regenerate from source contracts
  instead of editing generated output. Preserve license notices.
- Keep this file focused on durable rules. Update affected guidance with the
  change. Use the spec and ADR templates and separate four-digit sequences.
  Supersede accepted ADRs with linked decisions. Record progress in tasks and
  status updates. Keep private conversations and temporary investigations unpublished.

## Product constraints

- Only remote `almanac-agent` instances perform external collection and datasource
  diagnostics. The backend ingests agent and custom-producer observations into
  PostgreSQL. Each datasource has one assigned agent. Preserve versioned configuration,
  capabilities and heartbeats. Distinguish reachability, collection progress and freshness.
- Backfill and repair are best effort. Isolate their resources and channels from
  live schedules and the live result buffer.
- Use explicit time inputs, units, precision, boundaries and aggregation rules.
  Distinguish missing, stale, partial and zero-traffic data. Missing is never success.
- [Exclusions](docs/specs/0016-maintenance-exclusions.md) preserve raw measurements.
  [Active maintenance](docs/specs/0023-maintenance-management.md) also suppresses
  scoped SLO notifications. Manual silences affect delivery independently.
  [Annotations](docs/specs/0017-slo-timeline-annotations.md) provide context.
- Reuse shared controls and charts. Demonstrate their states in the catalogue.
  Compare actual pages with current approved references side by side. Preserve
  navigation, typography, tokens, both themes, mobile and keyboard accessibility.

## Verification and delivery

- Build, test and ship through Docker. Follow the command catalog as written.
  During unattended work, leave unavailable operations pending and continue
  without bypasses or new approval requests. Pass these rules to delegates.
- Reproduce reported defects before fixing them. Add a regression test that
  fails before the fix when practical. Derive expected values independently.
- Run the smallest relevant checks. Docs and tooling need focused verification.
  CI owns broad PR suites. Explain any concrete reason for broader local checks
  before running them. Diagnose failures and run the implicated selection locally.
  Preserve failures. Never weaken checks, disable auth, raise timeouts or rerun
  tests to manufacture a pass.
- Exercise affected journeys on the isolated deployment with real dependencies.
  Protect operator data, credentials and previews. Verify host HTTPS readiness
  before announcing availability. Reveal the initial password only via `make credentials`.
- Verify accuracy and measure browser performance on first visits and cache misses under
  [SPEC-0019](docs/specs/0019-backend-performance-and-derived-data.md) and
  [ADR-0025](docs/adr/0025-fast-operational-journeys-and-tracing.md). Operational
  lists (10/20 rows), SLO details and range or burn changes must be usable
  in under 1,000 ms, preferably within 500 ms. Normal navigation cannot wait
  for preparation jobs. Report missing instrumentation.
- Report checks, results, durations and gaps. Only mark integrated, verified work
  done. For authorized merges, verify current PR heads, required checks and the
  result on the target branch.

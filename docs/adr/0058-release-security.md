# ADR-0058: Isolate verification from publication

- Status: accepted
- Created: 2026-12-13
- Accepted: 2026-12-13
- Approval: Maintainer approved CI hardening and Chainguard Static for both runtimes.
- Related specs: [SPEC-0013](../specs/0013-runtime-and-operations.md), [SPEC-0014](../specs/0014-delivery-and-verification.md)
- Supersedes / superseded by: none

## Context

Contributors can change build scripts, actions, packages and tests. Some suites
control the runner's Docker daemon. Treat the entire runner as untrusted once
it executes checkout code. With one maintainer, a mandatory independent PR
approval would block ordinary changes.

## Decision

Run verification on disposable hosted runners with read-only repository access,
no persisted checkout credentials, no signing identity and no publication
credentials. Pin external actions to full commit IDs. Check workflows with
actionlint and offline zizmor in digest-pinned containers. Limit public artifacts
to intended evidence. Use a single CI gate for PRs including workflow-only edits.

Keep [ADR-0029](0029-platform-agnostic-development-and-verification.md)'s two
published images. Use digest-pinned Chainguard Static for each runtime and keep
shell-based bootstrap and fixture tooling in local build stages only.

Keep publication explicit. A privileged job must never run the checkout, load
its build cache or execute its artifacts. Decide package ownership and who can
grant write access before enabling publication. A manual confirmation by the
initiator can catch mistakes, but cannot protect against that account's compromise.

## Alternatives considered

Scratch requires maintaining our own trust bundle. A separate publishing repository
can isolate package permissions if the source repository lacks inherited write
access. It adds administration and still shares the risk of a common owner.

## Consequences

A green CI gate alone cannot protect against someone authorized to rewrite the
workflow. Protect the default branch and release tags, review dependency updates
and verify package permissions separately. Offline linting cannot check live
advisories. Local shell helpers cannot serve as production image smoke tests.

## Revisit conditions

Revisit approval policy when another maintainer joins and publishing isolation
before granting package access or sharing runners.

# ADR-0061: Separate protected release jobs in Almanac

- Status: accepted
- Created: 2026-12-13
- Accepted: 2026-12-13
- Approval: The maintainer chose to keep publication in almanac-slo/almanac with separate protected jobs. Enabling writes remains a separate decision.
- Related specs: [SPEC-0013](../specs/0013-runtime-and-operations.md), [SPEC-0014](../specs/0014-delivery-and-verification.md)
- Supersedes / superseded by: none

## Context

[ADR-0058](0058-release-security.md) isolates verification from publication.
Building and testing a release executes repository code and gives some jobs
control of a Docker daemon. Publishing requires access to externally visible
packages. The single maintainer needs a deliberate release step without a
second contributor.

## Decision

Keep the release workflow in `almanac-slo/almanac`. Use separate protected
jobs on fresh hosted runners for signing and publishing. Neither job may
check out source, restore build caches or execute the candidate. Keep
ordinary CI, rehearsals and candidate builds read-only with no signing
identity. Never promote a PR build directly.

Bind the reviewed commit, version and image and chart digests together.
Sign only those identities. Publish only the verified bytes covered by the
signatures. Reject mismatches and stop on incomplete evidence. Keep signing
authority out of the publisher and registry writes out of the signer.

## Alternatives considered

A dedicated repository could restrict which repository can write packages.
It adds cross-repository handoff and access management. Running all steps
in one job would expose release privileges to build tools and dependencies.

## Consequences

Job separation limits what compromised build tools can access. A maintainer
who can change workflows or protection rules remains trusted. Environment
approval applies to jobs that reference that environment. It cannot prevent
another workflow from requesting package permissions. Review repository and
package grants before enabling writes, including [automatic access inheritance](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility).

## Revisit conditions

Reconsider a separate repository if package permissions must be isolated
from source maintainers. Revisit independent review when a second maintainer
can approve releases.

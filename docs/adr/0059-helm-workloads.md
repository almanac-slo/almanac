# ADR-0059: Independent restricted Helm workloads

- Status: accepted
- Created: 2026-12-13
- Accepted: 2026-12-13
- Approval: Maintainer approved separate secure server and agent charts with mounted credentials.
- Related specs: [SPEC-0013](../specs/0013-runtime-and-operations.md), [SPEC-0004](../specs/0004-identity-and-access.md)
- Supersedes / superseded by: none

## Context

An agent identity has one owner. The combined server uses external PostgreSQL
and explicit schema upgrades. Both binaries require private regular files.
A projected Secret readable by group fails that check.

## Decision

Install each identity separately with one replica and a Recreate strategy.
Use digest references, dedicated service accounts without API tokens, restricted
containers, TLS and explicit network peers. Keep database upgrades separate
from serving. Scope ingress to selected clients and expose only a ClusterIP.

Project selected Secret keys into a digest-pinned non-root BusyBox init
container. It copies them as UID 10001 with a private umask into a bounded
memory volume. Mount the result read-only into the application. Never pass
secret contents through Helm values or environment variables.

## Alternatives considered

Root-only projection is unreadable by the workload. Making all group-readable
files acceptable weakens the file contract. A Kubernetes-specific reader in
each application would couple installation details to application code.

## Consequences

The init image is part of the credential trust boundary and needs the same
review as runtime dependencies. Rotation requires pod replacement. Policies
require an enforcing CNI and review of other additive policies in the namespace.
Recreate allows downtime and does not replace server and agent ownership checks.

## Revisit conditions

Revisit for live rotation, multi-owner support or an approved secret provider
that supplies private files directly.

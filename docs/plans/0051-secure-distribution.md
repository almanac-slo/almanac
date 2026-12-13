# Secure distribution

Follow [ADR-0058](../adr/0058-release-security.md) and
[SPEC-0013](../specs/0013-runtime-and-operations.md). Track delivery separately
from enabling public package writes.

1. Harden CI and review dependency updates. Exercise the CI gate on both
   application and workflow-only changes before requiring it on main.
2. Separate local bootstrap from production images. Run the static binaries
   as UID 10001 on read-only filesystems without capabilities. Verify both
   architectures, TLS and absence of acceptance-only features.
3. Qualify secret projection and rotation without weakening private file
   checks. Verify startup, readiness and shutdown.
4. Ship separate server and agent charts. Validate schemas, restricted admission,
   outbound policy enforcement, migrations, upgrades and real collection.
5. Confirm the proposed `ghcr.io/almanac-slo` namespace and release permissions. Rehearse an explicit release
   from a verified protected commit. Verify OCI digests, signatures, SBOMs,
   provenance and vulnerability policy before publishing images or charts.
6. Review isolation independently and rehearse install, recovery and rollback.
7. Finish with PostgreSQL least privilege. Separate migration and runtime grants,
   including bounded partition creation and retention. Verify live ingestion,
   historical repair and pruning with restricted credentials before recommending
   production grants.

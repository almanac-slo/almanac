# Secure distribution

Follow [ADR-0058](../adr/0058-release-security.md),
[ADR-0061](../adr/0061-protected-release-jobs.md) and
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

## Proposed release checks before enabling writes

1. Dispatch from protected `main`. Verify the selected SHA against push CI.
   Build once without credentials. Record the run, attempt, version, commit,
   both image indexes, platform manifests, SBOMs, provenance and both chart
   digests. Keep chart and image repositories distinct. Include the chart
   init image in vulnerability review.
2. On a fresh read-only runner, retrieve only the candidate from that run
   and attempt. Recompute digests, verify each platform and evidence subject,
   and check each chart references the matching image index. Reject extra
   artifacts, missing scans, malformed inputs or an occupied version.
3. Show the verified release details before approval. Restrict both
   [protected environments](https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments)
   to the main branch. Allow the sole maintainer to confirm a deployment
   they initiated. Keep administrator bypass disabled.
4. Give only the signing job OIDC access. Produce detached signatures over
   the verified release manifest. Before upload, verify the issuer, repository,
   workflow identity, ref, commit and signed digests. Limit package writes
   to the publishing job. Pin all tools, serialize publication and verify
   remote digests before announcing success.
5. Rehearse rejection of a modified chart, substituted image, wrong signer,
   stale commit and duplicate version without registry writes. Exercise
   recovery from a partial publish without overwriting a conflicting tag.
   Confirm GHCR grants, tag protection and explicit publication authorization
   separately. The local `make publish` rebuilds and cannot promote this candidate.

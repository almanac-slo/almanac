# Release security checks

Use this checklist before granting publishing access or making a public release.
[ADR-0058](adr/0058-release-security.md) defines the trust boundary.
[Plan 0051](plans/0051-secure-distribution.md) tracks outstanding work.

## Source and identity

- Require PRs, prohibit force pushes and deletion on main, and require
  `CI gate` from GitHub Actions. Confirm a workflow-only PR and an application
  PR both report the gate. Confirm a failing suite blocks it.
- Keep required approvals at zero while the only reviewer is also the PR author.
  Review the diff manually, including workflow, build, deployment and dependency
  changes. Add independent approval and dismiss stale reviews when a second
  maintainer can review.
- Require strong account authentication, protect recovery credentials and
  minimize repository writers. Restrict release tag creation and prevent updates
  and deletion. Review bypass actors explicitly.
- Verify the tag resolves to the intended tested main commit. Reject arbitrary
  head refs and unreviewed workflow inputs. Check effective Actions permissions,
  allowed actions, package inheritance and environment restrictions after any
  repository transfer. Recheck the [private reporting link](../SECURITY.md).

## Publication boundary

- Keep PRs on ephemeral runners. Never give them a production network, package
  write permissions, cloud identity, signing permissions or deployment credentials.
  Assume Docker daemon access compromises the entire job.
- Build from a clean checkout without restoring PR artifacts or caches. Test
  the exact OCI outputs. Record each platform digest and the parent index digest.
  Review vulnerability results for every runtime and the credential-staging image.
- Inspect who can grant package writes. A source repository with package write
  access can contain another workflow requesting that permission. An environment
  approval on one workflow alone does not prevent this. If that risk is
  unacceptable, grant writes solely to a separately controlled publisher and
  remove inherited source-repository access. Test the denial before first use.
- Use a protected environment for the explicit publication job. A sole maintainer
  may confirm their own deployment with self-review prevention disabled. This
  confirmation cannot contain a compromised maintainer account.
- Publish verified blobs by digest. Do not execute checkout scripts, inspect
  untrusted archives by extracting them on a privileged runner, or grant a
  registry publisher cluster credentials. Keep package writes and identity
  permissions scoped to the jobs that require them.

## Acceptance

Verify signatures against the expected issuer, workflow identity and repository.
Check provenance against the approved commit, SBOM subjects against published
digests and chart defaults against the signed image indexes. Test anonymous pulls
from a clean client and reject a mismatched signer or digest. Preserve a signed
release manifest and confirm rollback and database recovery before announcing
availability. No release is authorized by a passing PR alone.

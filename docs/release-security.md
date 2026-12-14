# Release security checks

Use this checklist before granting publishing access or making a public release.
[ADR-0058](adr/0058-release-security.md) defines the trust boundary.
[Plan 0051](plans/0051-secure-distribution.md) tracks outstanding work.

## Prepare a candidate

Use **Actions → Release** on `main` with a stable version such as `1.2.3`
and leave **publish** unchecked. The workflow verifies push CI, builds on a
fresh runner and checks the candidate on another. Inspect the audit summary
and the scan logs. Unsigned candidate and verified archives are public Actions
artifacts for one day. Never use a PR artifact as a release. Use **Release
rehearsal** instead for a disposable run without uploads.

## Configure publication

Publication defaults to off. Before setting the repository variable
`ALMANAC_RELEASES_ENABLED=true`, complete the checks below with the maintainer.
Keep it unset for rehearsals. No personal token or long-lived signing key
belongs in the workflow.

1. Set an active tag ruleset named `release-tags` for `v*` with no exclusions
   or bypass actors. Restrict updates and deletions. Limit creation separately
   to trusted releasers. Use a lightweight tag `v1.2.3` pointing directly to
   the tested main SHA for the selected version.
2. Create [environments](https://github.com/almanac-slo/almanac/settings/environments)
   `release-sign` and `release-publish`. Select the single branch `main` and no
   tags, require the maintainer as reviewer, allow self-review and disable
   administrator bypass. Do not add environment secrets.
3. Check organization package creation and [repository access](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility).
   Review automatic inheritance before the first upload. Grant the minimum
   Actions access to `almanac-slo/almanac` for the five packages below. Remove
   other writers. Review visibility independently before making anything public.

| GHCR path under `ghcr.io/almanac-slo/` | Content |
| --- | --- |
| `almanac`, `almanac-agent` | Linux image indexes, platform images and attestations |
| `charts/almanac`, `charts/almanac-agent` | Helm OCI charts pinned to the respective image indexes |
| `releases` | Signed manifest and Sigstore bundle |

## Promote a version

After explicit release authorization, dispatch **Release** with **publish**
checked. Review this new run's SHA, version, archive checksums, OCI digests
and scans before approving signing. The approval applies to this run only.
Cosign signs `release.json` with the workflow identity. Review the signing
result before approving publication. The publisher verifies the signature,
commit and checksums, checks for existing tags, copies the four verified
archives, checks remote digests and writes the signed release record last.
All five registry tags use the same version without the `v` prefix.

The registry operations are not atomic. Other writers could change tags
between checks. Consumers must verify the signed record and use digests.
For a partial upload, stop, preserve the run evidence, compare remote digests
with the approved manifest and investigate any discrepancy. Keep the previous
known-good version deployed. Use a new version for recovery. Never overwrite
an occupied tag or use `make publish` to complete a partial release.

To verify a pulled release record, use `cosign verify-blob` with
`--bundle release.sigstore.json`, issuer `https://token.actions.githubusercontent.com`,
identity `https://github.com/almanac-slo/almanac/.github/workflows/release.yaml@refs/heads/main`
and the independently trusted commit using `--certificate-github-workflow-sha`.
Check the signed version and commit before comparing each fetched OCI digest
and downloaded chart package SHA-256 with its entry in `release.json`.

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

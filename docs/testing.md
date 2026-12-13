# Testing

How Almanac is tested ([ADR-0033](adr/0033-simple-test-suite.md)). Everything runs in the dev
container ([ADR-0029](adr/0029-platform-agnostic-development-and-verification.md)); the commands
are in [commands](commands.md).

## Layers

| Command | What it proves | Speed | When |
| --- | --- | --- | --- |
| `make test` | Formatting, vet, generated code, docs links, the agent launcher, Go and web unit tests | about a minute | application changes |
| `make test-integration` | Go code against real PostgreSQL and the real binaries: constraints, transactions, persistence, auth, agents, CLI | a few minutes | database, protocol, API or runtime changes |
| `make test-browser` | The UI catalogue in light, dark, intermediate and mobile setups; the production build | about two minutes | UI changes |
| `make test-e2e` | The critical user journeys on a fresh Compose stack of the real images | a few minutes | affected user journeys or deployment changes |
| `make test-smoke` | Exact SLO budgets and one browser navigation pass across the four SLI/SLO pages | depends on image cache and stack startup | local cross-layer SLI/SLO checks |
| `make test-perf` | Page speed and exact values of the SLO list, SLO detail, SLI list and SLI detail on a seeded fleet | depends on fleet preparation and runner | on demand for fleet-scale acceptance and performance investigations |

`make check` runs the first three. Local verification starts with the smallest selection
that covers the changed behavior. Documentation, skills, CI configuration and development
tooling use their focused link, syntax and behavior checks; they do not require application
suites, images or benchmarks. A tooling change that affects application deployment or runtime
also exercises that specific affected journey.

For a deployed SLI/SLO change, use the smoke fixture when exact budgets and
navigation cover the changed behavior. Select the affected end-to-end test when
the change needs a particular interaction, provider or workflow. For example,
maintenance scheduling needs its own journey, and the smoke fixture verifies
the baseline SLI/SLO pages. Use the full performance suite for scale and latency
claims. Prefer hosted runs for smoke and performance checks when they are
available for the branch, especially when the local microVM runs on a laptop.

A failed CI job is a reason to inspect its log and artifacts, not to run the entire suite
locally. After diagnosing and correcting the failure, select the implicated test, for example
`make test-e2e ARGS='e2e/resource-tables.spec.ts'`. Keep unaffected passing evidence. Broaden
local checks only when a concrete shared-impact risk or explicit acceptance requirement
needs them, and explain that reason before execution. CI runs the broad PR gates; a
focused local pass does not waive a required CI gate.

Every PR and push to main runs `make check-workflows`. The main ruleset requires
**CI gate** from GitHub Actions (app ID 15368). The gate requires
workflow checks, all four application suites and native AMD64 and ARM64
`make check-runtimes` jobs for application changes. Runtime checks verify the
configured user, CA bundle path and absence of local helpers. They launch both
commands without network, capabilities or a writable root. The agent must
reject missing credentials. The same jobs run `make check-charts` for Helm lint,
[helm-unittest](https://github.com/helm-unittest/helm-unittest) in strict mode,
negative schema cases and synthetic private-file staging. Write chart assertions
in each chart's `tests/*_test.yaml` using its non-secret `ci.yaml` fixture.
The plugin expects a snapshot directory even for assertion-only tests, so
keep the empty directory markers for read-only runs. Tests stay out of packaged
charts through `.helmignore`. The AMD64 job also runs `make test-helm` on the same images.
It starts a privileged K3s node on a disposable hosted runner with no host ports,
deployment credentials or publishing access. K3s provides a network policy
controller and Restricted admission. The job loads images into its private
containerd and uses synthetic PostgreSQL and VictoriaMetrics fixtures. It
requires migration, HTTPS onboarding, denial after removing the client label,
server upgrade without the bootstrap credential, authenticated agent connection
and a measured 99/100 observation. Rotate the agent token with zero overlap,
remove datasource egress and replace the pod. Require a later failed collection
reported over the allowed backend connection. Roll back the Helm policy and
require a newer 99/100 observation using the rotated Secret. This exercises
K3s network enforcement and configuration rollback on a disposable cluster.

Changes to Go dependencies, production Dockerfiles, charts or release scripts and manual standard
runs also exercise `make check-release` on AMD64. A fresh Buildx builder exports
local OCI indexes for Linux AMD64 and ARM64. Verify each platform's runtime user,
SPDX and SLSA subjects, then render temporary Helm packages with the index digests.
Each SPDX inventory must contain Go package identifiers. A digest-pinned
[Grype](https://oss.anchore.com/docs/guides/vulnerability/scan-targets/)
container fetches a fresh vulnerability database without build inputs. Separate
offline scans of the four inventories and corresponding image archives fail on High or Critical findings,
including those without fixes. Database and scanner errors also fail the job.
Review lower severities in the job logs before release. The rehearsal verifies
runtime layers, copies both image and both chart OCI archives offline with
digest-pinned ORAS, and scans the pinned chart init image for both platforms.
It excludes the browser dependency tree and grants no signing or publication
access. The manifest records each archive checksum and OCI digest, including
the chart package layer digests. The default rehearsal discards all outputs.

For a manual rehearsal, select **Actions → Release rehearsal → Run workflow**
on `main` after push CI finishes. A read-only job checks the active required
check and the successful gate in the latest push CI run for that commit. It
rejects other refs and a commit superseded before verification finishes.
A separate runner checks out that SHA and runs `make check-release`. Review
the verified SHA and CI run ID in the first job and the four scans and rendered
image digests in the second. No packages are retained or published.

The separate [Release workflow](release-security.md) tests the artifact handoff
on fresh runners. PRs touching its preparation, publication or release scripts
exercise only the read-only preparation workflow with version `0.0.0`.
Only the manual workflow can request the protected jobs. Release preparation
retains unsigned build and verified artifacts for one day.

Markdown, docs,
agent guidance, workflow and Dependabot configuration alone skip application
suites. Missing comparison history runs all suites. Manual profiles keep their
own jobs. Checkout credentials are ephemeral. Keep raw end-to-end reports,
traces and startup diagnostics local. CI uploads selected design screenshots
and explicit benchmark results only.

Performance runs are on demand only
under [ADR-0057](adr/0057-on-demand-performance.md).
For a smoke check on a hosted runner, open the **CI** workflow in GitHub Actions,
select **Run workflow**, pick your branch, and choose the **smoke** profile. Its
separate concurrency group lets regular CI for the same branch continue.
An explicit manual `alert-cpu-control` profile instead runs two independent
200-SLO diagnostics, with server/client CPUs shared or split. Both require at
least four available CPUs and keep the server and client at two CPUs each. This
isolates CPU placement, while memory, storage and kernel resources remain shared;
it does not replace remote-client or full acceptance evidence. Only allowlisted
diagnostic artifacts are uploaded, never authentication files or browser traces.
The default manual `standard` profile retains the ordinary suites and performance run.
For attribution, the alert diagnostic additionally accepts `backfill=omitted-diagnostic`
to omit its synthetic historical SQL writer while retaining live ingestion, all
800 baseline calls, ten API clients and eighty browser journeys. This reduced
workload cannot establish capacity acceptance. `backfill=enabled` remains the
default complete control. The staged profile records the mode and planned work;
writer timestamps, when enabled, disclose the elapsed offered-write pressure.
In one checkout, run `make check` and `make test-e2e` sequentially: the catalogue
runner clears `web/test-results`, which contains the E2E runner's output directory.
CI jobs have separate workspaces and do not share these artifacts.

## Where a test belongs

- **Unit** (Go `_test.go`, web `web/tests/*.test.tsx`): calculations, validation, state transitions,
  formatting, components, keyboard and error states. Most tests live here. No network or database.
- **Integration** (Go files with `//go:build integration`, functions named `TestIntegration…`):
  anything whose correctness depends on PostgreSQL, the HTTP stack, TLS, the agent protocol or the
  real executables. Every test calls `t.Parallel()` and gets its own database from
  `testpostgres.Database(t)`; never share a database or a fixed port between tests.
- **Catalogue** (`web/browser/*.spec.ts`): how shared controls and charts look and behave in every
  theme and size, against the design-system page. Visual and layout checks go here, not in journeys.
- **End-to-end** (`web/e2e/*.spec.ts`): a user journey through the real UI on the real stack. The
  journey under test uses the UI; set up anything else through the API helper (`e2e/support/api.ts`).
  Assert outcomes a user sees, not markup details.
- **Performance** (`web/perf/`): page timings and exact values on the seeded fleet. Add a page here
  only when it is a main area under [SPEC-0019](specs/0019-backend-performance-and-derived-data.md).

## Rules

- **No retries.** A flaky test is a bug: fix the cause or delete the test with a recorded reason.
  Never rerun until green, and never raise a timeout to hide slowness.
- **Deterministic time and data.** Pass explicit times into calculations. End-to-end tests wait for
  a condition (`expect.poll`, `toPass`), never a fixed sleep.
- **Independent expected values.** Derive expectations from the inputs (for example, 99 good of
  100 against a 99.9% target leaves −900% of the budget), not by copying the implementation.
- **Missing is never success.** Test that missing, stale, partial and zero-traffic data are shown
  as such.
- **Credentials stay out of output.** Fixtures use disposable secrets; never print real ones.
- **Reproduce a reported bug first**, then fix it with a test that fails without the fix.

## End-to-end and performance stacks

`scripts/e2e.sh` starts a fresh stack under the project name `almanac-e2e` on ports 18188, 18528
and 19528, runs Playwright, and removes the stack. It never touches the `make run` stack or its
data. `E2E_KEEP=1` keeps the stack for inspection; `sh scripts/e2e.sh down` (inside
`make shell SOCKET=1`) removes it. The HTML report, with screenshots and traces of failures, is
`.local/e2e/report/index.html`; raw results stay in the dev container's test-results volume, because
trace recording on the macOS bind mount fails.

Use `make test-smoke` when you need a quick check of the deployed SLI/SLO pages. It signs
in through onboarding, seeds three SLIs and three SLOs across three services in a fresh
PostgreSQL database, and writes one day of history with real agent provenance. It checks
the exact remaining budgets and navigates the four pages once in one browser worker.
The runner reports build, startup and Playwright timings. It starts VictoriaMetrics and
VictoriaTraces, the providers needed by this fixture. Run any feature-specific or other
provider journeys through `make test-e2e` with `ARGS`. Run only one isolated stack target
at a time because these targets share the deployment name and ports.

The app and agent Docker builds share a builder-local Go compilation cache. Edits to
source or embedded assets still rebuild the current checkout. Matching compiled
packages can be reused across image builds while the builder retains its cache.
The image builds require BuildKit through Docker Buildx.

Normal suites use an in-memory PostgreSQL fixture. For a long retained-history
experiment whose database and WAL would crowd the host's RAM, explicitly set
`E2E_POSTGRES_STORAGE=disk` on setup, subsequent direct Playwright commands and
cleanup. This selects [the disk overlay](../compose.e2e.disk.yaml) and a
project-owned volume removed by the existing `down --volumes` cleanup. Record the
storage mode in performance evidence; a storage change requires a fresh baseline,
not comparison as though the environment were unchanged. Preserve any retained
fixture before replacing its mounts. No latency budget or workload limit changes.

The performance suite uses the same stack with `playwright.perf.config.ts`. It seeds 20 SLIs and
20 SLOs with `PERF_DAYS` of history (35 by default), checks the exact budgets, then times each page
`PERF_RUNS` times cold and through in-app navigation. The budget is < 1,000 ms at the 95th
percentile. Results are in `.local/perf/results.json`. Traces of every load are in the stack's
VictoriaTraces while it runs (`E2E_KEEP=1`), for finding where time goes.

## Coverage

`make coverage` runs the unit and integration tests with coverage of `internal/...` and writes
`.local/coverage/go.html`. Use it to find untested code, not as a target to game.


## Isolated alert engine acceptance

Ordinary binaries start the shared calculation/preparation runner and select
alert evaluation with `components=backend,ui,alerts` or `backend,alerts`. The
`alertacceptance` build tag adds fixed-retention and private pause controls to
that same runner; ordinary binaries exclude those fixture controls. `compose.e2e.alerts.yaml` selects this
build only for the isolated `almanac-e2e` project, using disk-backed PostgreSQL and
a read-only fixture control directory. It is not a production activation switch.

The initial deployed smoke uses:

```sh
make shell SOCKET=1 CMD='E2E_ALERT_ACCEPTANCE=1 E2E_ALERT_RETENTION_START=2025-11-16T19:00:00Z E2E_KEEP=1 E2E_CONFIG=playwright.alert-engine.config.ts sh scripts/e2e.sh'
```

Supply the explicit canonical retention cutoff for the fixture's run date; the
example corresponds to the recorded 2026-11-16 run and 365-day source retention.
The default size-one workload proves deployed creation/acknowledgement, not
capacity. The runner logs its actual bounds before starting. Isolated functional results
do not establish capacity; the maintainer explicitly deferred capacity checks
while authorizing ordinary local operation on 2026-11-16.

The private `pause` marker stops evaluation only. `pause-source` stops the source/
current calculation loop; collection, ingestion and independent processors remain
running. The rollover scenario requests its source pause 60 seconds before the
boundary and requires the normal source loop's between-turn acknowledgement within
30 seconds and before rollover. Late or unconfirmed pauses fail with retained
request/failure events; installing a marker alone does not certify quiescence.
Fresh fixture startup clears both markers. Existing queues and immutable
journals remain the evidence for resumed work; controls cannot advance cursors or
rewrite calculations. Keep failure artifacts private and publish only allowlisted
fixture IDs, numerical evidence, timings and source/image identities.


The ordinary one-policy functional journey uses the normal binary and existing
component configuration:

```sh
E2E_POSTGRES_STORAGE=disk make test-e2e ARGS='e2e/alert-engine.spec.ts --workers=1'
```

It collects live provider data, fires a supported custom one-minute condition,
acknowledges through the real UI and resolves the same occurrence after actual
healthy measurements arrive. Historical setup is limited to the isolated fixture.
This check neither invokes the 100/200-policy workload nor measures capacity.

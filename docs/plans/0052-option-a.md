# Option A rollout

Build on the signed-in navigation change. Keep the real data, URLs, access
checks, command recovery and focus management throughout. Keep the prototype’s
fake records and preview controls out of the application.

1. Apply the shared visual foundation to the catalogue, forms, lists, dialogs
   and account screens. In both themes, a selected duration should be visually
   distinct from the action that submits it. Inspect narrow screens, focus,
   disabled controls and error messages.
2. Migrate the operational journeys. Test SLI history and recovery, SLO ranges
   and burn windows, exact values, coverage gaps and maintenance comparison.
   Check service dependencies in both directions. Verify incident onset,
   acknowledgement, policy evidence and timeline navigation.
3. Exercise datasource authentication and reassignment, agent credential
   lifecycle, maintenance scheduling, user administration and sign-out.
   Verify that permissions, confirmations and secret handling survive navigation.

Use the [UI contract](../specs/0012-user-interface.md), the
[design guide](../../web/DESIGN_SYSTEM.md) and [testing strategy](../testing.md).
Review catalogue and deployed journeys on the combined branch before merging.
Measure SLI and SLO navigation separately from the visual checks.

## Verification

Navigation is in [PR 201](https://github.com/almanac-slo/almanac/pull/201).
The foundation branch at 8461248 includes the responsive SLO comparison,
service graph and alert changes. Focused UI tests passed after correcting
font, border and independent reference differences. Deployed smoke passed.
On the 20-objective, 35-day fixture, the maximum of ten cold loads was
300 ms for SLO list, 192 ms for SLO detail, 150 ms for SLI list and 162 ms
for SLI detail. The first deployed selection passed 15 of 16 journeys.
The Loki agent became unreachable with no observations. An isolated Loki
journey passed with unchanged assertions. The cause remains unconfirmed.

The dependent [maintenance agenda](../specs/0023-maintenance-management.md#agenda-filters)
uses a single read snapshot for the week totals and the requested page.
Exercise the end-exclusive midnight boundary, filtered cursor and a day
with more windows than the page size. The expiry regression reproduced a
stale Upcoming row. After the fix, all 28 scheduling tests passed in 2.29 s
and three deployed checks passed in 22.4 s. The clock regression uses a
simulated server clock. Check the latest CI results on
[PR 212](https://github.com/almanac-slo/almanac/pull/212) before merging.

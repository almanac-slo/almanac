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

# ADR-0060: Option A across Almanac

- Status: accepted
- Created: 2026-12-13
- Accepted: 2026-12-13
- Approval: Maintainer approved Option A across the application and its guidance.
- Related specs: [SPEC-0012](../specs/0012-user-interface.md)
- Supersedes / superseded by: visual treatment only in [ADR-0028](0028-unified-operational-ui.md), [ADR-0031](0031-list-grammar-and-button-roles.md), [ADR-0035](0035-settings-and-local-user-administration.md), [ADR-0036](0036-service-catalog.md), [ADR-0046](0046-sli-measurements-and-collection-detail.md), [ADR-0049](0049-slo-budget-in-context-detail.md)

## Context

The reviewed navigation and operational screens use a simpler hierarchy.
The previous references prescribe different type, colors and chart layouts.

## Decision

Use the [shared foundation](../../web/DESIGN_SYSTEM.md) for account screens,
navigation, operational pages and administration. Lead with identity and
current state, keep charts and their inspection controls together and put
supporting evidence in labelled sections. Keep selection distinct from submission.
The approved layouts replace prior pixel geometry. Preserve permissions, recovery,
measurement semantics, keyboard access and all existing data and actions.

## Alternatives considered

Keeping the earlier palette would reduce migration work but give navigation
and content different visual languages.

## Consequences

Maintain independent visual fixtures with the new design. Compare both themes
at desktop, intermediate and mobile widths. Verify deployed journeys separately.

## Revisit conditions

Reconsider if contrast, information density, interaction or measured speed
regresses in real use.

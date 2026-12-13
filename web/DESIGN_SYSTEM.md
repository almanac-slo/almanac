# Almanac design system

This guide records the shared visual foundation and the controls demonstrated in
the local `/design-system` development catalogue. The production root uses these
controls for local sign-in, restricted password setup and the signed-in application shell.

## Foundations

[Option A](../docs/adr/0060-option-a.md) applies to all pages. Pair the
[symbol](public/almanac.svg) with Almanac in system sans. Use 650 weight
headings, tabular measurements and monospace for code and technical labels.
Use a 216 px sidebar, 76 px when collapsed, and a labelled drawer through 860 px.

| Role | Light | Dark |
| --- | --- | --- |
| Background | #ffffff | #15151e |
| Secondary surface | #f6f6fa | #1e1e2b |
| Text | #202133 | #f3f3fc |
| Primary action | #5942da | #b4a6ff |
| Selection ink | #4933c5 | #c7bcff |
| Selection wash | #eeebff | #312956 |
| Healthy | #087658 | #53d7ae |
| Warning | #955600 | #ffc76a |
| Breach | #bd3450 | #ff8fa3 |

Use [tokens.css](src/styles/tokens.css) for exact values. Reserve solid indigo
for the primary action. Show selected durations and filters with ink on a wash.
Use a visible outline for secondary actions including Refresh. Lead details with
the current state. Give charts breathing room and keep point values available
by pointer, keyboard and touch. Keep gaps visible.

Status text uses the `--status-*` foreground tokens with `--good-wash`,
`--warn-wash`, `--crit-wash` or `--neutral-wash`. Do not use the brand action
color to communicate a warning. Components consume tokens; feature styles own
composition only.

Spacing follows 4, 8, 12, 16, 20, 24, 32, 48 and 64 px (`--almanac-space-*` and
their `--space-*` semantic aliases; `--space-5` is the 20 px gap between form
section cards and below page heads, as in the approved mocks; `--space-12` and `--space-16` are 48 and
64 px). Controls are 38 px high on fine pointers and 44 px on coarse pointers.
Controls and panels use 7 px corners (`--radius-sm`); the general radius is 9
px. Focus is visible: buttons, links and other controls show a 3 px semantic outline; text
inputs, selects, the search field, filter pills and query editors show one accent border on
the field itself instead, with no offset ring ([ADR-0032](../docs/adr/0032-centred-list-tables-and-data-state-vocabulary.md)). Motion uses `--motion` (120
ms, reduced to 0 ms by the preference rule). Dialogs use `--layer-dialog` (20)
and the shared `--dialog-scrim` token.

## Shared controls

Import controls from `src/components/ui/` and prefer native semantics:

- `Button` variants map to roles ([ADR-0031](../docs/adr/0031-list-grammar-and-button-roles.md)):
  **primary** is the one main action of a view (create on a list, save on a form,
  the main action of a detail page; at most one per view, and the confirming
  action of a dialog); **outline** is secondary (other safe actions, Cancel);
  **ghost** is quiet (Copy, overflow; icon-only buttons need a label and
  a tooltip); **link** is an inline row or in-text action (Change, Revoke, with
  the `ui-danger-link` class when destructive); **danger-outline** starts a
  destructive action ("Delete…") in the danger zone at the end of a detail page;
  filled **danger** only confirms a destructive action inside its dialog;
  **selected** is the pressed state of a toggle with `aria-pressed`, never an
  action. Buttons default to `type="button"`; pending actions are disabled and
  announced as busy.
- `TextField` and `SelectField` require an id and visible label; hints and errors
  are programmatically associated. Select options are native options for fixed
  small choices; pickers that need state context use the type-ahead `Combobox`
  below, under [ADR-0028](../docs/adr/0028-unified-operational-ui.md).
- `TextareaField` matches `TextField` for multi-line text, with an `optional` label suffix.
- `StatusBadge` pairs a readable status with a distinct mark for healthy, warning,
  breached, no-data and stale states.
- `Panel` is a semantic section with a heading and content, not a nested card.
- `Dialog` is controlled by `open` and `onClose`; native dialog behavior supports
  Escape and focus containment, with focus restoration through `triggerRef`.
- Theme selection lives under Settings → Your account through `ThemeChoice`.
  `initializeTheme` applies the persisted choice before rendering any route;
  both controls default to system preference and tolerate unavailable storage.
  The authenticated sidebar and mobile menu have no separate theme toggle.
- `RoleChip` shares the 24 px status-chip geometry with a neutral outline and no
  status mark. Role labels are Viewer, Editor and Admin (`administrator` in the API).
  User role pickers match option labels only; descriptions explain permissions
  without broadening search matches. Their selected value uses the shared summary.
- Settings uses tabs and shared form sections. Its sparse user table separates
  full name/email and shares spare width naturally across columns; the SLI/SLO
  first-column sizing rule remains unchanged ([ADR-0035](../docs/adr/0035-settings-and-local-user-administration.md)).
- `Switch` uses a native checkbox with switch semantics, persistent label, hint,
  checked state text and visible thumb position.
- `DatePicker` validates `YYYY-MM-DD` calendar dates and opens a shared native
  dialog containing a Monday-first, keyboard-navigable month grid.
  Maintenance scheduling uses the same calendar with a highlighted date range
  and 24-hour UTC time fields for both endpoints. Custom backfill ranges use
  the calendar for each endpoint and separate UTC time fields.
- `LoadingIndicator` announces an indeterminate status with a transform-only
  moving segment and a static reduced-motion state in the component catalogue.
  Product pages use stable content and accessible pending state instead of visible
  loading messages, bars or placeholder flashes. Keep existing records on same-view
  refreshes, prevent unsafe pending actions, and distinguish pending, empty and
  failed reads.
- `ApplicationShell` groups destinations under Reliability, Operations and
  Administration. On desktop the sidebar can collapse to labelled icons. Its
  width follows the current shell instance. The mobile drawer always shows
  full labels, contains keyboard focus and restores it on close. Keep session
  recovery and sign-out available in both layouts. Use the shared navigation
  styles on every route, including Settings.
- `MeasurementChoiceCards` explains the supported event-count mode and keeps
  unsupported collection modes disabled with an availability reason.
- `QueryEditor` preserves a native labelled textarea with provider language context (PromQL, LogsQL, TraceQL or LogQL) and
  scroll-synchronized, screen-reader-hidden line numbers.
- `SliRecentStrip` plots the bounded interval states without assigning an SLO
  target classification. Its native details table exposes exact counts, interval
  timestamps and coverage labels from the same list projection; lists pass
  `exactValues={false}` and leave exact counts to the SLI page.
- `SliMeasurementsChart` is the bounded detail plot under [ADR-0046](../docs/adr/0046-sli-measurements-and-collection-detail.md).
  Its line and aligned collection squares use the same inspected intervals and exact
  counts. Received, failed, missing, partial, zero-traffic and known-empty states
  remain distinct; only nonzero observed counts have ratios. Hover, one keyboard
  stop with arrow/Home/End/Escape controls, and touch inspection expose exact values.
  Touch details sit below the plot. Both themes and unavailable states appear in
  the chart catalogue. Green marks received counts, never an SLO verdict.

Operational controls (ADR-0028), demonstrated in the catalogue's Operational section:

- `StatusMark` shows a shape, a label and an optional one-line mono reason. The
  shape carries the tone: filled circle healthy, triangle warning, square breached,
  open circle stale, dashed circle none. The label names the reason (Breached,
  Burning fast, Not reporting) and must never contradict the group containing it.
  Marks go on a status line under a heading, never inside it. SLI health names
  the state of the data, not a verdict: Up to date, Stale, Waiting for data, Query
  error, Partial data, Zero traffic. Only SLOs judge (ADR-0032).
- `SegmentedControl` is a radiogroup of buttons for one choice among a few fixed
  options, with optional counts, disabled options carrying a title, roving tabindex
  and arrow keys.
- `ChoiceChips` shows presets as chips plus a dashed “Custom…” chip that reveals an
  input; the value applies as typed, the chip relabels itself with the formatted
  value, and the input collapses on Enter or blur. `validate` reports an error under
  the field; the owning form rejects invalid values on submit.
- `Combobox` is a labelled text input with a filtered listbox. Options carry a
  status mark, a secondary line and a disabled state; keyboard navigation uses
  arrows, Home/End, Enter and Escape; a no-match row can offer an action. The
  selection collapses to a `SelectionSummary` whose Change action returns focus to
  the input. Supplying `onSearch` delegates filtering to the caller; returned
  options are not filtered again by display text. This preserves API matches on
  UUIDs, labels and other metadata. Local pickers keep their normal text filter.
  The opt-in compact selected presentation keeps the control height unchanged for
  aligned form rows, with the selected title and a labelled Change action. Context
  stays below the control; existing summary-card consumers keep their layout.
- `InlineValue` presents an editable value as text until activated. Its owner holds
  the active editor and raw draft; typing updates that draft, Enter/blur normalizes,
  and Escape restores the original text. Input and display use matching geometry,
  padded suffixes and associated errors. Invalid values remain visible and cannot
  silently submit the previous value. The alert-policy catalogue demonstrates it.
  Multi-select callers can show selected chips below search with
  `multiple.placement: 'below'`. Search retains its width and one focus border,
  and removing a chip returns focus to search. The Operational catalogue shows
  both inline dependencies and the search-first maintenance picker.
- `SelectionSummary` shows status, title, badge, detail, optional message and
  action; the warning variant uses the warning wash.
- `FormSection` and `FormActions` compose create and edit forms as numbered
  steps: a heading row with the step, the title, an optional control (such as the
  measurement kind) and a right-aligned mono hint, then a body that stacks fields
  and `ui-form-grid` two-column rows. `FormActions` closes the form with a mono
  note on the left and the buttons on the right. Forms use the full content width;
  a muted section marks a step that cannot be configured yet.
- `PageHeader`, `Toolbar`, `SearchField`, `FilterSelect`, `RefreshButton`,
  `StatusChip` and `Pager` compose every list ([ADR-0031](../docs/adr/0031-list-grammar-and-button-roles.md)):
  the page title and the page's one primary action share a line, with no count
  subline and no "Updated" line (a summary is only a form's intro sentence); the
  toolbar is one aligned row of search (with a `/` shortcut that does not fire
  while typing elsewhere), the segmented health filter, any secondary filter as a
  `FilterSelect` pill, then `ToolbarSpacer` and an outlined `RefreshButton` whose
  tooltip holds the last refresh time; failed refreshes are reported by the page's
  notice. Rows lead with the name as the link; health is a `StatusChip` in the
  second column whose reason appears only when the state needs attention; "UTC"
  sits in the header of a column that shows times. List tables carry
  `ui-list-table` ([ADR-0032](../docs/adr/0032-centred-list-tables-and-data-state-vocabulary.md)):
  the name column is left-aligned and takes the spare width; every other column
  is as wide as its widest item, centred, with equal side padding, so neighbouring
  columns are evenly spaced; cells align to the name's first line (24 px). Each
  cell answers one question: one value, with exact counts, times and reasons in
  its tooltip; secondary lines use `ui-list-table__sub`. The SLO urgency groups
  apply the same rule through one grid shared by subgrid rows; a row opens on
  click unless text was selected or an inner link was used, with no overlay. The pager always shows
  position, per-page and previous/next. Detail pages use a breadcrumb line above
  the title, the actions on the title line and a quiet refresh.
- Hints, errors and sublines are 13 px minimum; 12 px is reserved for labels, axis
  ticks and captions. `--card-inset` (24 px, 14 px at or below 860 px) governs
  card headers, bodies, first/last table cells, pagers and lane labels.

## Maintenance agenda

Use the shared segmented control for All, Upcoming and History. Keep the
UTC date picker and All dates reset aligned along the bottom. Give each
weekday its own pressable button with month, date and window count. Use
the server counts across all pages. Keep the selected date visible when
changing lifecycle. Display start and end as 24-hour UTC clocks above dates.

## Catalogue and scope

Run `make setup` once to install locked dependencies and Chromium. `make preview`
serves the development catalogue at `http://127.0.0.1:5198/design-system`.
`make build` typechecks and creates production assets. `make test` runs the
component suite; `make test-browser` runs the Chromium checks at desktop,
intermediate and 360 px mobile widths in both themes, the production build and the
production exclusion check.

The catalogue demonstrates actual shared control exports and local-only state,
including the signed-in application shell. It includes palette and type specimens,
disabled/pending/invalid/empty/loading/
error/long-content examples, switches, date selection, a working dialog, SLI
measurement/query controls, and a lazy charts section. Its local save example completes only when the explicit
finish control is pressed. It is imported only by the development build; examples
do not imply application data, authentication or backend operation.

## Timeline charts and exact values

Timeline charts use the shared wrappers in `src/components/charts/`. Each lane
shares the declared UTC range and step; missing samples and absent expected steps
break lines, while numeric partial samples use a distinct marker. Partial samples
with no numeric value remain gaps. Zero remains numeric.
Units, range, UTC timezone and coverage meaning are shown next to every plot.
Charts are SVG rendered, theme-aware, resize-aware and bounded to 1,500 plotted
points per series. Chart values are display inputs only; the browser does not
calculate SLOs, budgets or burn rates.

Operational lanes can display server-supplied target and burn reference lines and
share either UTC or local display time. Keep their controls and exact-value actions
available when chart loading, validation or rendering fails. Budget sparklines also
break at partial coverage; they must not connect across an unknown interval.

By default, pair every chart with `ExactValuesTable`, backed by the same sample objects. It
shows exact decimal strings and coverage in a keyboard-focusable scroll region,
with controlled pages of at most 50 rows. Keep missing, partial, zero-traffic,
known-empty, expired and not-applicable labels distinct in charts, tooltips and
tables. Known-empty, expired and not-applicable samples remain gaps, never numeric
zero. Synthetic catalogue fixtures must be explicitly labelled and
must never look like live service data.

The selected alert-detail cards under [SPEC-0022](../docs/specs/0022-alert-management-ui.md)
use opt-in `TimelineChartView` point inspection instead of a separate exact-values
table. Hover, persistent touch and arrows/Home/End expose the supplied exact values,
timestamps and gap reasons; Escape, blur and outside taps dismiss inspection. The
ordinary chart renderer and table pairing remain unchanged for existing consumers.
An optional series palette choice preserves the selected recent/sustained colors
without changing default chart colors.


Resource lists for agents, datasources and SLIs opt into `ResourceTableHead`,
`ResourceTableMobileSort`, `useResourceTable`, `ui-resource-panel` and
`ui-resource-table`, using the services table as the visual reference. These
styles leave the SLO layout unchanged. Column buttons expose `aria-sort`;
mobile keeps sorting through a select and direction button. Whole-row navigation
uses `resourceRowClick`; the first cell remains a real link, and selections,
modifier clicks and inner controls remain independent. The catalogue demonstrates
these exports with explicitly local records.

Global sorting collects complete cursor pages on demand, then filters, sorts and
paginates the snapshot. Collection is serial and cancellable; failures and cursor
cycles are actionable, and incomplete snapshots are never shown as sorted results.
Names and status labels sort alphabetically, counts and cadence numerically;
missing values sort last in either direction. SLI recent strips sort by observed
interval count, and the latest sample sorts by its good-to-total ratio, as stated
in the column tooltips. This is list ordering only, not an SLO evaluation.


Resource pages feed denied ordinary reads into the table's stable `readFailed`
callback, and guard accepted parent responses with `readGuard`. A rejection clears
both sorted and fallback rows, aborts the active scan and prevents earlier reads
from restoring cached data. A newly confirmed read can restore the view. Retry
controls stay visible when sorting is cleared. Long secondary names wrap within
200 px, with keyboard-accessible horizontal overflow as a fallback.

SLO detail uses a full-width budget panel followed by recent burn and
attainment. Pair those two panels above 1120 px. Stack them on smaller
screens. Keep completed days and supporting disclosures below the plots.
Use a subtle series shadow and a separate gradient per chart. Preserve
[exact point inspection](../docs/adr/0049-slo-budget-in-context-detail.md)
on keyboard, pointer and touch. SLI detail keeps the interval counts and
coverage legend with the measurements plot.

The selected alert occurrence list demonstrates its own supplied-page composition
in the catalogue. Keep alert identity and linked SLO separate, paired burn evidence
visible, acknowledgement in the row, and filters behind compact column/toolbar
controls. The selected A reference keeps the SLO identity left aligned alongside
the alert identity; state, evidence, duration and actions stay centred. At narrow
widths the table scrolls within its labelled region. Server group totals and
lifecycle remain authoritative; the presentation never downloads all pages to
filter or group them, computes alert truth, or optimistically acknowledges a row.

Alert policies use the shared resource-panel/table styles and status chips, with
the pager inside the panel and labelled mobile rows. Occurrence Active/History
selection uses the shared segmented control in the toolbar; Policies is a secondary
title-row action. Alert details keep current measurements visible and group the
calculation, original firing measurements and technical provenance under one
collapsed Evidence details disclosure. Reduced chart detail is a quiet note beside
the plot, separate from missing-history or failed-read notices.

Success feedback uses the shared `Toast`: fixed placement, a persistent polite
live region, a labelled dismiss button and a five-second timer paused while the
pointer or keyboard is reading it. Each notification has a new ID so repeating
the same message restarts the full dismissal period. It never takes focus automatically or shifts
page content; empty notifications remain outside layout. The Operational catalogue
demonstrates it. Alert details use a compact status/duration line, reserve prose
for exceptional states, and expose calculations/original evidence after one
expansion. Technical metadata and initially collapsed lifecycle history stay quiet.

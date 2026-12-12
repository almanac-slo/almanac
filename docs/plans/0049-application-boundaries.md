# Application boundaries

Under [ADR-0056](../adr/0056-application-responsibilities.md), verify each change
against its existing callers before publishing dependent PRs.

1. Share HTTP mechanics and preserve media, timeout, header and size rules.
2. Separate SLI client and CLI work, preserving profile locks and diagnostic retries.
3. Isolate live buffer ordering, eviction, retry ownership and loss accounting.
4. Separate scheduling from execution, preserving capacity and cancellation.
5. Isolate lease time and reconciliation, including interrupted transitions.
6. Decode typed protocol messages once, preserving mandatory fields and lease binding.
7. Return exact datasource usage with bounded samples and reject stale refreshes.
8. Separate list, editor and diagnostic responsibilities without changing layout.
9. Check dependency direction automatically and verify the merged stack.

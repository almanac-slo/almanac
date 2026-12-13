# Almanac documentation

Start with [AGENTS.md](../AGENTS.md) for project constraints and ways of working.
Then read [SPEC-0001: System overview](specs/0001-system-overview.md) and the specs
and ADRs relevant to the task. Use the indexes below for the current design
records and their acceptance status. Follow amendments and supersession links
in the records themselves. See [delivery status](status.md) for implementation
evidence and remaining scope.

| Location | What belongs here |
| --- | --- |
| [specs/](specs/README.md) | What the application must do and how we will verify it |
| [adr/](adr/README.md) | Why we chose a consequential technical approach |
| `plans/` (when needed) | Implementation tasks linked to accepted specifications |
| [status.md](status.md) | Delivery progress, evidence, and known gaps |
| [review-guide.md](review-guide.md) | Reading order and historical design review context |
| [ways-of-working.md](ways-of-working.md) | Primary-agent delivery and optional parallel delegation |
| [tasks/](tasks/README.md) | Task briefs, handoffs and acceptance evidence |
| [commands.md](commands.md) | Docker setup, approved command forms and execution rules |
| [testing.md](testing.md) | Fast local feedback and integrated/release verification gates |
| [release-security.md](release-security.md) | Source protections, publisher access and artifact verification |

Keep documentation about Almanac itself. Update affected documents alongside code,
and distinguish requirements, decisions, implementation status, and evidence.

## Local code review

The repository includes the
[Almanac code review skill](../.agents/skills/almanac-code-review/SKILL.md).
In Codex, type `$almanac-code-review` or select it through `/skills`.
For example:

```text
$almanac-code-review review my uncommitted changes
$almanac-code-review review this branch against feat/its-dependency
$almanac-code-review focus on performance
```

The skill reviews without applying fixes or publishing comments. It selects relevant
lenses, follows Almanac's accepted contracts, and reports findings and verification
gaps. Codex discovers skills under `.agents/skills/`; restart Codex if it does not
appear. No global installation or plugin is required.

[Trace and log datasources](trace-log-datasources.md) covers optional local sources,
provider queries, event populations and SLO semantics.

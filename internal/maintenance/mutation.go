package maintenance

import (
	"slices"
	"time"
)

type Exclusion struct {
	Start, End time.Time
	SloIDs     []string
	Tombstone  bool
}

type Mutation struct {
	Operation     string
	Before, After Exclusion
}

type Decision int

const (
	Invalid Decision = iota
	Forbidden
	Allowed
)

// Permission is evaluated again after lock waits and before commit.
func (m Mutation) Permission(admin bool, now time.Time) Decision {
	if now.IsZero() {
		return Invalid
	}
	old, next := m.Before, m.After
	switch m.Operation {
	case "cancel":
		if !old.Start.After(now) {
			return Forbidden
		}
	case "withdraw":
		if old.Start.After(now) {
			return Invalid
		}
	case "end":
		if old.Start.After(now) || !old.End.After(now) || !next.End.After(now) || !next.End.Before(old.End) {
			return Forbidden
		}
		return Allowed
	case "create", "edit":
	default:
		return Invalid
	}
	if !admin && ((!old.Start.IsZero() && !old.Start.After(now)) || !next.Start.After(now)) {
		return Forbidden
	}
	return Allowed
}

type Change struct {
	SloID                     string
	Included, CoverageChanged bool
	Start, End                time.Time
}

// Changes includes removed and added SLOs in lock order. Metadata-only changes
// still advance state but have no affected interval.
func (m Mutation) Changes() []Change {
	old, next := m.Before, m.After
	ids := append(slices.Clone(old.SloIDs), next.SloIDs...)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	changes := make([]Change, 0, len(ids))
	for _, id := range ids {
		was := !old.Tombstone && slices.Contains(old.SloIDs, id)
		in := !next.Tombstone && slices.Contains(next.SloIDs, id)
		c := Change{SloID: id, Included: in}
		switch {
		case was && in:
			if !old.Start.Equal(next.Start) || !old.End.Equal(next.End) {
				c.Start, c.End = old.Start, old.End
				if next.Start.Before(c.Start) {
					c.Start = next.Start
				}
				if next.End.After(c.End) {
					c.End = next.End
				}
			}
		case was:
			c.Start, c.End = old.Start, old.End
		case in:
			c.Start, c.End = next.Start, next.End
		}
		c.CoverageChanged = !c.Start.IsZero()
		changes = append(changes, c)
	}
	return changes
}

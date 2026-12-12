package maintenance

import "time"

type Event struct {
	Revision                    int64
	Start, End                  time.Time
	Included, Scoped, Tombstone bool
}

func (e Event) ValidAfter(cursor int64) bool {
	return e.Revision == cursor+1 && ValidTime(e.Start.UTC()) && ValidTime(e.End.UTC()) && e.Start.Before(e.End) && (!e.Included || e.Scoped && !e.Tombstone)
}

// Union carries the open interval across ordered membership pages.
type Union struct {
	Start, End   time.Time
	CumulativeUs int64
}

// Add returns the closed interval when a gap opens.
func (u *Union) Add(start, end time.Time) (closed Union) {
	if start.After(u.End) {
		closed = u.Flush()
	}
	if u.Start.IsZero() {
		u.Start = start
	}
	if end.After(u.End) {
		u.End = end
	}
	return closed
}

func (u *Union) Flush() Union {
	// UTC seconds through year 9999 fit in microseconds but can exceed time.Duration.
	u.CumulativeUs += u.End.UnixMicro() - u.Start.UnixMicro()
	closed := *u
	u.Start, u.End = time.Time{}, time.Time{}
	return closed
}

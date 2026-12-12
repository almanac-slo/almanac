package maintenance

import (
	"testing"
	"time"
)

func TestUnionContinuesAcrossPages(t *testing.T) {
	at := func(sec int64) time.Time { return time.Unix(sec, 0).UTC() }
	u := Union{Start: at(1), End: at(4), CumulativeUs: 1_000_000}
	for _, pair := range [][2]int64{{2, 3}, {4, 6}} {
		if closed := u.Add(at(pair[0]), at(pair[1])); !closed.Start.IsZero() {
			t.Fatalf("unexpected split %v", closed)
		}
	}
	if closed := u.Add(at(7), at(8)); closed != (Union{at(1), at(6), 6_000_000}) {
		t.Fatalf("first interval %v", closed)
	}
	if closed := u.Flush(); closed != (Union{at(7), at(8), 7_000_000}) {
		t.Fatalf("last interval %v", closed)
	}
}

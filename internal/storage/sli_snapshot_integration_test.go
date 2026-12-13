//go:build integration

package storage

import (
	"testing"
	"time"
)

func TestIntegrationSliReadSnapshot(t *testing.T) {
	t.Parallel()
	s := newSelfHealFixture(t, "snapshot", true)
	ctx := t.Context()
	if _, err := s.conn.Exec(ctx, `UPDATE public.almanac_sli_measurements SET activated_at=$2 WHERE sli_id=$1`, s.sliID, s.historyStart); err != nil {
		t.Fatal(err)
	}
	proof := DatasourceProof{SessionVerifier: s.f.verifier}
	read := func() (SliRecord, error) {
		return GetSli(ctx, s.f.databaseURL, proof, s.sliID, s.clock)
	}
	before, err := read()
	if err != nil || before.LatestObservation == nil || before.LastObservationAt == nil {
		t.Fatalf("expected seeded observations, err %v", err)
	}
	// Let all three hours settle so every minute should be observed.
	s.now = s.at.Add(time.Duration(before.SettlingDelaySeconds) * time.Second)
	observer := integrationConnect(t, s.f.databaseURL)
	defer closeIntegrationConn(observer)
	write, err := s.conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollbackTransaction(write)
	// Pause all three readers between loading the definition and reading observations.
	if _, err := write.Exec(ctx, `
LOCK TABLE public.almanac_sli_observations IN ACCESS EXCLUSIVE MODE;
UPDATE public.almanac_slis SET version = version + 1;
DELETE FROM public.almanac_sli_observations`); err != nil {
		t.Fatal(err)
	}
	type result struct {
		record SliRecord
		err    error
	}
	done := make(chan result, 1)
	go func() {
		record, err := read()
		done <- result{record, err}
	}()
	type counts struct {
		name      string
		got, want int
		err       error
	}
	results := make(chan counts, 2)
	go func() {
		page, err := ListSliObservations(ctx, s.f.databaseURL, proof, s.sliID, 10, "", s.clock)
		results <- counts{"history", len(page.Items), 10, err}
	}()
	go func() {
		chart, err := ReadSliMeasurementChart(ctx, s.f.databaseURL, s.runtime, proof, s.sliID, "3h", s.clock)
		observed := 0
		for _, bucket := range chart.Buckets {
			observed += int(bucket.Observed)
		}
		results <- counts{"chart", observed, 180, err}
	}()
	waitForQueryWaiters(t, observer, "%name: ListSliObservations%", 2)
	waitForQueryWaiters(t, observer, "%name: BucketSliMeasurements%", 1)
	if err := write.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err != nil || got.record.Version != before.Version || got.record.LatestObservation == nil || got.record.LastObservationAt == nil {
		t.Errorf("mixed snapshot: version %d, last observation %v, err %v", got.record.Version, got.record.LastObservationAt, got.err)
	}
	for range 2 {
		count := <-results
		if count.err != nil || count.got != count.want {
			t.Errorf("%s: got %d observations, want %d, err %v", count.name, count.got, count.want, count.err)
		}
	}
	after, err := readDuringSessionTouch(t, s, proof, read)
	if err != nil || after.Version != before.Version+1 || after.LatestObservation != nil || after.LastObservationAt != nil {
		t.Fatalf("after commit: version %d, last observation %v, err %v", after.Version, after.LastObservationAt, err)
	}
}

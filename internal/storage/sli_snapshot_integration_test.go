//go:build integration

package storage

import "testing"

func TestIntegrationSliReadSnapshot(t *testing.T) {
	t.Parallel()
	s := newSelfHealFixture(t, "snapshot", true)
	ctx := t.Context()
	proof := DatasourceProof{SessionVerifier: s.f.verifier}
	read := func() (SliRecord, error) {
		return GetSli(ctx, s.f.databaseURL, proof, s.sliID, s.clock)
	}
	before, err := read()
	if err != nil || before.LatestObservation == nil || before.LastObservationAt == nil {
		t.Fatalf("expected seeded observations, err %v", err)
	}
	observer := integrationConnect(t, s.f.databaseURL)
	defer closeIntegrationConn(observer)
	write, err := s.conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollbackTransaction(write)
	// Pause the reader between loading the definition and reading observations.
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
	waitForQueryWaiters(t, observer, "%name: ListSliObservations%", 1)
	if err := write.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err != nil || got.record.Version != before.Version || got.record.LatestObservation == nil || got.record.LastObservationAt == nil {
		t.Errorf("mixed snapshot: version %d, last observation %v, err %v", got.record.Version, got.record.LastObservationAt, got.err)
	}
	after, err := readDuringSessionTouch(t, s, proof, read)
	if err != nil || after.Version != before.Version+1 || after.LatestObservation != nil || after.LastObservationAt != nil {
		t.Fatalf("after commit: version %d, last observation %v, err %v", after.Version, after.LastObservationAt, err)
	}
}

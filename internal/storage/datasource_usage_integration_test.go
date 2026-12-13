//go:build integration

package storage

import (
	"slices"
	"testing"
	"time"

	"github.com/almanac-slo/almanac/internal/sli"
)

func TestIntegrationDatasourceUsage(t *testing.T) {
	t.Parallel()
	s := newSelfHealFixture(t, "usage", true)
	proof := DatasourceProof{SessionVerifier: s.f.verifier}
	list := func(include bool) DatasourceRecord {
		t.Helper()
		page, err := ListDatasources(t.Context(), s.f.databaseURL, proof, 1, "", include, s.clock)
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("list count %d: %v", len(page.Items), err)
		}
		return page.Items[0]
	}
	source := list(false)
	if source.Usage != nil {
		t.Fatal("unexpected usage in default response")
	}
	for _, name := range []string{"usage-z", "usage-a", "usage-b"} {
		s.now = s.now.Add(time.Second)
		_, err := CreateSli(t.Context(), s.f.databaseURL, CreateSliInput{Proof: proof, Name: name, DisplayName: name, DatasourceID: source.ID, MeasurementKind: sli.MeasurementKindEventCounts, ComponentMode: sli.ComponentModeIntervalCount, GoodQuery: "good", TotalQuery: "total", IdempotencyKey: name, RequestID: name, Now: s.clock})
		if err != nil {
			t.Fatal(err)
		}
	}
	detail, err := GetDatasource(t.Context(), s.f.databaseURL, source.ID, proof, true, s.clock)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range []DatasourceRecord{list(true), detail} {
		if record.Usage == nil || record.Usage.Count != 4 || !slices.Equal(record.Usage.Names, []string{"usage", "usage-z", "usage-a"}) {
			t.Fatalf("usage = %+v", record.Usage)
		}
	}
}

func TestIntegrationDatasourceUsageSnapshot(t *testing.T) {
	t.Parallel()
	s := newSelfHealFixture(t, "snapshot", true)
	proof := DatasourceProof{SessionVerifier: s.f.verifier}
	ctx := t.Context()
	page, err := ListDatasources(ctx, s.f.databaseURL, proof, 1, "", false, s.clock)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("initial page: %v, %d items", err, len(page.Items))
	}
	source := page.Items[0]
	observer := integrationConnect(t, s.f.databaseURL)
	defer closeIntegrationConn(observer)
	write, err := s.conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollbackTransaction(write)
	// Stop both readers after settings, before reassignment and usage.
	if _, err := write.Exec(ctx, `
LOCK TABLE public.almanac_datasource_reassignments IN ACCESS EXCLUSIVE MODE;
UPDATE public.almanac_datasources SET version = version + 1, display_name = 'Changed';
INSERT INTO public.almanac_slis (id, name, display_name, created_at, updated_at)
VALUES (gen_random_uuid(), 'second', 'Second', now(), now());
INSERT INTO public.almanac_sli_measurements (sli_id, revision, datasource_id, agent_id,
    measurement_kind, component_mode, good_query, total_query, effective_from, created_at)
SELECT s.id, 1, m.datasource_id, m.agent_id, m.measurement_kind, m.component_mode,
       m.good_query, m.total_query, m.effective_from, s.created_at
FROM public.almanac_sli_measurements m CROSS JOIN public.almanac_slis s WHERE s.name = 'second'`); err != nil {
		t.Fatal(err)
	}
	type result struct {
		record DatasourceRecord
		err    error
	}
	done := make(chan result, 2)
	go func() {
		record, err := GetDatasource(ctx, s.f.databaseURL, source.ID, proof, true, s.clock)
		done <- result{record, err}
	}()
	go func() {
		page, err := ListDatasources(ctx, s.f.databaseURL, proof, 1, "", true, s.clock)
		if len(page.Items) != 1 {
			done <- result{err: err}
			return
		}
		done <- result{page.Items[0], err}
	}()
	waitForQueryWaiters(t, observer, "%name: %DatasourceReassignment%", 2)
	if err := write.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got := <-done
		if got.err != nil || got.record.Version != source.Version || got.record.Usage == nil || got.record.Usage.Count != 1 {
			t.Errorf("version %d, usage %+v, err %v", got.record.Version, got.record.Usage, got.err)
		}
	}
	// A concurrent session touch must retry the read with a fresh snapshot.
	current, err := readDuringSessionTouch(t, s, proof, func() (DatasourceRecord, error) {
		return GetDatasource(ctx, s.f.databaseURL, source.ID, proof, true, s.clock)
	})
	if err != nil || current.Version != source.Version+1 || current.Usage == nil || current.Usage.Count != 2 {
		t.Fatalf("after commit: version %d, usage %+v, err %v", current.Version, current.Usage, err)
	}
}

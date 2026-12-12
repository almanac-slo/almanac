//go:build integration

package storage

import (
	"slices"
	"testing"
	"time"

	"github.com/dsolsona/almanac/internal/sli"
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

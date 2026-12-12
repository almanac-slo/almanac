//go:build integration

package storage

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type transactionSetupCounter struct{ calls, reassignmentReads atomic.Int64 }

func (c *transactionSetupCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(data.SQL)), "SET LOCAL ") {
		c.calls.Add(1)
	}
	if strings.HasPrefix(data.SQL, "-- name: GetDatasourceReassignment ") || strings.HasPrefix(data.SQL, "-- name: ListDatasourceReassignments ") {
		c.reassignmentReads.Add(1)
	}
	return ctx
}

func (*transactionSetupCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Explicit-runtime callers must not first apply standalone bounds; normal HTTP
// callers supply both runtime forms and must not configure the transaction twice.
func TestIntegrationPooledAgentReadConfiguresBoundsOnce(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t)
	for _, mode := range []string{"context", "explicit", "both"} {
		t.Run(mode, func(t *testing.T) {
			runtime, counter := tracedRuntime(t, f.databaseURL, InteractiveTraffic)
			ctx := t.Context()
			if mode != "explicit" {
				ctx = runtime.Bind(ctx)
			}
			var explicit *Runtime
			if mode != "context" {
				explicit = runtime
			}
			clock := func() time.Time { return f.base.Add(time.Minute) }
			authTx, err := beginPooledSessionTx(ctx, f.databaseURL, explicit, f.verifier, clock, pgx.TxOptions{}, "administrator")
			if err != nil {
				t.Fatal(err)
			}
			defer authTx.close()
			var lock, statement, jit string
			if err := authTx.tx.QueryRow(ctx, "SELECT current_setting('lock_timeout'),current_setting('statement_timeout'),current_setting('jit')").Scan(&lock, &statement, &jit); err != nil {
				t.Fatal(err)
			}
			if lock != "250ms" || statement != "2s" || jit != "off" {
				t.Errorf("pooled bounds = %s/%s/%s, want 250ms/2s/off", lock, statement, jit)
			}
			if err := authTx.commit(ctx); err != nil {
				t.Fatal(err)
			}
			if calls := counter.calls.Load(); calls != 1 {
				t.Errorf("protected read made %d transaction-configuration round trips, want 1", calls)
			}
		})
	}
}

func tracedRuntime(t *testing.T, databaseURL string, class TrafficClass) (*Runtime, *transactionSetupCounter) {
	t.Helper()
	counter := new(transactionSetupCounter)
	config, err := runtimePoolConfig(databaseURL, class)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.Tracer = counter
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	runtime := &Runtime{databaseURL: databaseURL}
	runtime.pools[class] = pool
	runtime.compatible.Store(true)
	return runtime, counter
}

func TestIntegrationExplicitRuntimeUsesPooledOwnershipBounds(t *testing.T) {
	t.Parallel()
	f := newAgentFixture(t)
	input := f.input("ownership-bounds", "bounds")
	if _, err := CreateAgent(t.Context(), f.databaseURL, input); err != nil {
		t.Fatal(err)
	}
	runtime, counter := tracedRuntime(t, f.databaseURL, LiveTraffic)
	id, _ := canonicalUUID(input.CredentialID)
	state, err := beginAgentOwnershipTransaction(t.Context(), f.databaseURL, id, input.CredentialVerifier, runtime)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAgentOwnershipTransaction(state)
	var lock, statement string
	if err := state.tx.QueryRow(t.Context(), "SELECT current_setting('lock_timeout'),current_setting('statement_timeout')").Scan(&lock, &statement); err != nil {
		t.Fatal(err)
	}
	if lock != "250ms" || statement != "5s" {
		t.Fatalf("pooled ownership bounds = %s/%s", lock, statement)
	}
	if got := counter.calls.Load(); got != 1 {
		t.Fatalf("ownership setup calls = %d, want 1", got)
	}
}

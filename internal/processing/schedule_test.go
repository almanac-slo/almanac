package processing

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestRunCancelsWhileIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan struct{})
		turns := 0
		go func() {
			defer close(done)
			Run(ctx, func(context.Context) time.Time {
				turns++
				return time.Now().Add(time.Hour)
			})
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case <-done:
			if turns != 1 {
				t.Fatalf("got %d turns, want one", turns)
			}
		default:
			t.Fatal("idle worker did not stop on cancellation")
		}
	})
}

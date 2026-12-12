package processing

import (
	"context"
	"errors"
	"sync"
)

type AlertResult struct {
	Claimed, Evaluations, Repeated, Gaps, BeforeActivation, Pending, Failed, Stale int
}

// ProcessAlerts claims only work that can start immediately. Finish a wave
// before claiming more so the lease budget is spent on evaluation.
func ProcessAlerts[T any](ctx context.Context, limit, concurrency int, claimBatch func(int) ([]T, error), evaluate func(T) (string, error)) (AlertResult, error) {
	var total AlertResult
	var failures []error
	for total.Claimed < limit {
		if err := ctx.Err(); err != nil {
			return total, errors.Join(append(failures, err)...)
		}
		count := min(concurrency, limit-total.Claimed)
		claims, err := claimBatch(count)
		if err != nil {
			return total, errors.Join(append(failures, err)...)
		}
		if len(claims) == 0 {
			break
		}
		total.Claimed += len(claims)
		outcomes := make([]struct {
			kind string
			err  error
		}, len(claims))
		var wave sync.WaitGroup
		for index, claim := range claims {
			wave.Go(func() { outcomes[index].kind, outcomes[index].err = evaluate(claim) })
		}
		wave.Wait()
		for _, outcome := range outcomes {
			switch outcome.kind {
			case "evaluation":
				total.Evaluations++
			case "repeat":
				total.Repeated++
			case "before_activation":
				total.BeforeActivation++
			case "gap":
				total.Gaps++
			case "pending":
				total.Pending++
			case "failed":
				total.Failed++
			case "stale":
				total.Stale++
			}
			if outcome.err != nil {
				failures = append(failures, outcome.err)
			}
		}
	}
	return total, errors.Join(failures...)
}

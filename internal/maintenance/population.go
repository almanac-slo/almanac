package maintenance

import (
	"math/big"
	"time"

	"github.com/almanac-slo/almanac/internal/slo"
)

type Population struct {
	Good, Total                                      *big.Rat
	Expected, Observed, KnownEmpty, ZeroTraffic      int64
	FirstObservation, LastObservation, LatestReceipt *time.Time
}

func AddPopulation(to *Population, from Population) {
	to.Good.Add(to.Good, from.Good)
	to.Total.Add(to.Total, from.Total)
	to.Expected += from.Expected
	to.Observed += from.Observed
	to.KnownEmpty += from.KnownEmpty
	to.ZeroTraffic += from.ZeroTraffic
	if from.FirstObservation != nil && (to.FirstObservation == nil || from.FirstObservation.Before(*to.FirstObservation)) {
		to.FirstObservation = new(*from.FirstObservation)
	}
	if from.LastObservation != nil && (to.LastObservation == nil || from.LastObservation.After(*to.LastObservation)) {
		to.LastObservation = new(*from.LastObservation)
	}
	if from.LatestReceipt != nil && (to.LatestReceipt == nil || from.LatestReceipt.After(*to.LatestReceipt)) {
		to.LatestReceipt = new(*from.LatestReceipt)
	}
}

func Totals(eligible, excluded Population, unknown bool) slo.WindowTotals {
	receipt := eligible.LatestReceipt
	if unknown {
		receipt = nil
	}
	return slo.WindowTotals{Good: eligible.Good, Total: eligible.Total, Observed: eligible.Observed, KnownEmpty: eligible.KnownEmpty, ZeroTraffic: eligible.ZeroTraffic, FirstObservation: eligible.FirstObservation, LastObservation: eligible.LastObservation, LatestReceipt: receipt, Excluded: slo.ExclusionTotals{Good: excluded.Good, Total: excluded.Total, Observed: excluded.Observed, KnownEmpty: excluded.KnownEmpty}}
}

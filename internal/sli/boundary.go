package sli

import "time"

func FloorBoundary(value time.Time, cadence time.Duration) time.Time {
	return time.UnixMicro(value.UTC().UnixMicro() / cadence.Microseconds() * cadence.Microseconds()).UTC()
}

func CeilBoundary(value time.Time, cadence time.Duration) time.Time {
	boundary := FloorBoundary(value, cadence)
	if boundary.Before(value) {
		boundary = boundary.Add(cadence)
	}
	return boundary
}

package storage

import (
	"github.com/almanac-slo/almanac/internal/maintenance"
	"github.com/almanac-slo/almanac/internal/slo"
)

type maintenanceWindowRange = slo.WindowRange
type maintenanceWindowLimits = maintenance.WindowLimits
type maintenanceWindowPlan = maintenance.WindowPlan
type maintenancePlannedWindow = maintenance.PlannedWindow

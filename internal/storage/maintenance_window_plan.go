package storage

import (
	"github.com/dsolsona/almanac/internal/maintenance"
	"github.com/dsolsona/almanac/internal/slo"
)

type maintenanceWindowRange = slo.WindowRange
type maintenanceWindowLimits = maintenance.WindowLimits
type maintenanceWindowPlan = maintenance.WindowPlan
type maintenancePlannedWindow = maintenance.PlannedWindow

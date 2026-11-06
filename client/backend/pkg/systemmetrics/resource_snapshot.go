package systemmetrics

import "time"

// Public process-visible observations. Nil is unknown; these values do not
// establish that the collector can see the whole physical host.
type ResourceSnapshot struct {
	At                time.Time
	CPUPercent        *float64
	CPUWindowSeconds  float64
	MemoryTotal       *uint64
	MemoryAvailable   *uint64
	MemoryUsed        *uint64
	DockerMemoryTotal *uint64
	DiskTotal         *uint64
	DiskUsed          *uint64
}

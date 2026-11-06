package api

// containerCPUPercent is shared by Full and Community. Prefer online_cpus:
// cgroup v2 does not populate percpu_usage. Older daemons use the array length.
// Keep the existing zero fallback for an unavailable sample and do not clamp
// to 100: a container can consume more than one CPU.
func containerCPUPercent(cpu, previousCPU, system, previousSystem uint64, online uint32, perCPU int) float64 {
	// Check counters before unsigned subtraction. A restarted container or
	// daemon can reset them; underflow must not become a huge usage spike.
	if cpu <= previousCPU || system <= previousSystem {
		return 0
	}
	cpus := float64(online)
	if cpus == 0 {
		if perCPU <= 0 {
			return 0
		}
		cpus = float64(perCPU)
	}
	return float64(cpu-previousCPU) / float64(system-previousSystem) * cpus * 100
}

// JSON consumers receive null for unavailable windows, not a fabricated idle
// sample. The numeric compatibility helper above remains reusable in callers
// that explicitly need a zero fallback.
func containerCPUReading(cpu, previousCPU, system, previousSystem uint64, online uint32, perCPU int) (any, bool) {
	if (online == 0 && perCPU <= 0) || previousSystem == 0 || system <= previousSystem || cpu < previousCPU {
		return nil, false
	}
	return containerCPUPercent(cpu, previousCPU, system, previousSystem, online, perCPU), true
}

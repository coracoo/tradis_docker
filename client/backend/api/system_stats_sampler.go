package api

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/gin-gonic/gin"
)

// One backend-owned producer, independent from HTTP subscribers. A slow target
// has its own budget; samples from other targets remain usable.
var systemStatsObserver = struct {
	sync.RWMutex
	observe func(context.Context)
}{}

// Optional consumers share this producer's lifecycle; registration itself
// never starts collection. Community leaves this observer unset.
func SetSystemStatsObserver(observe func(context.Context)) {
	systemStatsObserver.Lock()
	defer systemStatsObserver.Unlock()
	systemStatsObserver.observe = observe
}

func RunSystemStatsSampler(ctx context.Context) error {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var workers sync.WaitGroup
	defer workers.Wait()
	for ctx.Err() == nil {
		workers.Add(1)
		go func() {
			defer workers.Done()
			round, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			sampleSystemStats(round)
		}()
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
	return nil
}

func sampleSystemStats(ctx context.Context) {
	pruneSystemMetricHistory(ctx)
	// Host metrics publish before the container lock. A slow Docker stats
	// response cannot starve the shared five-second resource observations.
	host := sampleLocalSystemMetric(ctx)
	systemStatsObserver.RLock()
	observer := systemStatsObserver.observe
	systemStatsObserver.RUnlock()
	if observer != nil {
		bounded, stop := context.WithTimeout(ctx, 3*time.Second)
		observer(bounded)
		stop()
	}
	// Defensive serialization also protects test/manual callers. HTTP never
	// acquires this mutex and therefore never waits for the producer.
	if !systemStatsRefreshMu.TryLock() {
		return
	}
	defer systemStatsRefreshMu.Unlock()
	stats, sampleErr := readSystemContainerStats(ctx)
	if errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	if sampleErr != nil && len(stats) == 0 {
		markSystemSampleFailure(sampleErr)
		return
	}
	now := time.Now()
	systemStatsCache.Lock()
	defer systemStatsCache.Unlock()
	partial := sampleErr != nil
	if partial {
		// Restore only current failed targets, never containers that disappeared.
		var failure *containerStatsPartialError
		if errors.As(sampleErr, &failure) {
			wanted := make(map[string]bool, len(failure.IDs))
			for _, id := range failure.IDs {
				wanted[id] = true
			}
			if previous, ok := systemStatsCache.data["container_stats"].([]gin.H); ok {
				for _, item := range previous {
					id, _ := item["container_id"].(string)
					captured, _ := item["sampled_at"].(int64)
					if !wanted[id] || captured == 0 || now.Sub(time.UnixMilli(captured)) >= time.Minute {
						continue
					}
					clone := gin.H{}
					for key, value := range item {
						clone[key] = value
					}
					clone["stale"] = true
					stats = append(stats, clone)
				}
			}
		}
	}
	response := gin.H{"memory_percent": nil, "disk_percent": nil,
		"container_stats": stats, "timestamp": now.Unix(), "cached": false, "stale": partial, "partial": partial}
	response["cpu_percent"], response["cpu_sample_ready"], response["cpu_sample_stale"] = host.CPUPercent, host.CPUPercent != nil, host.At.IsZero()
	response["cpu_sample_window_ms"], response["cpu_sampled_at"] = int64(host.CPUWindowSeconds*1000), int64(0)
	if !host.At.IsZero() {
		response["cpu_sampled_at"] = host.At.UnixMilli()
	}
	if host.MemoryUsed != nil && host.MemoryTotal != nil && *host.MemoryTotal > 0 {
		response["memory_percent"] = float64(*host.MemoryUsed) / float64(*host.MemoryTotal) * 100
	}
	if host.DiskUsed != nil && host.DiskTotal != nil && *host.DiskTotal > 0 {
		response["disk_percent"] = float64(*host.DiskUsed) / float64(*host.DiskTotal) * 100
	}
	if partial {
		response["error_code"] = "DOCKER_STATS_PARTIAL"
		response["message"] = "部分容器采样失败，保留最近有效样本"
	}
	systemStatsCache.data = response
	systemStatsCache.publishedAt = now
	systemStatsCache.lastError = sampleErr
	if !partial {
		systemStatsCache.updatedAt = now
	}
}

func markSystemSampleFailure(err error) {
	systemStatsCache.Lock()
	systemStatsCache.lastError = err
	systemStatsCache.Unlock()
}

type containerStatsPartialError struct {
	IDs   []string
	Cause error
}

func (e *containerStatsPartialError) Error() string {
	return fmt.Sprintf("container statistics unavailable for %d containers", len(e.IDs))
}
func (e *containerStatsPartialError) Unwrap() error { return e.Cause }

var containerSampleAttempts = struct {
	sync.Mutex
	at map[string]time.Time
}{at: make(map[string]time.Time)}

func collectContainerStatsBounded(ctx context.Context, targets []types.Container, sample func(context.Context, types.Container) (gin.H, error)) ([]gin.H, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return []gin.H{}, nil
	}
	ordered := append([]types.Container(nil), targets...)
	// Least-recently-attempted first avoids starving later containers when the
	// round budget expires. Failed targets do not monopolize subsequent rounds.
	containerSampleAttempts.Lock()
	current := make(map[string]time.Time, len(ordered))
	for _, target := range ordered {
		current[target.ID] = containerSampleAttempts.at[target.ID]
	}
	containerSampleAttempts.at = current
	sort.SliceStable(ordered, func(i, j int) bool { return current[ordered[i].ID].Before(current[ordered[j].ID]) })
	containerSampleAttempts.Unlock()
	results := make([]gin.H, len(ordered))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for worker := 0; worker < min(8, len(ordered)); worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range jobs {
				if ctx.Err() != nil {
					continue
				}
				containerSampleAttempts.Lock()
				containerSampleAttempts.at[ordered[index].ID] = time.Now()
				containerSampleAttempts.Unlock()
				bounded, cancel := context.WithTimeout(ctx, 3*time.Second)
				item, err := sample(bounded, ordered[index])
				cancel()
				if err == nil {
					results[index] = item
				}
			}
		}()
	}
dispatch:
	for index := range ordered {
		select {
		case jobs <- index:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(jobs)
	workers.Wait()
	valid := make([]gin.H, 0, len(results))
	failed := make([]string, 0)
	for index, item := range results {
		if item == nil {
			failed = append(failed, ordered[index].ID)
		} else {
			valid = append(valid, item)
		}
	}
	if len(failed) > 0 {
		return valid, &containerStatsPartialError{IDs: failed, Cause: ctx.Err()}
	}
	return valid, nil
}

func shortContainerID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

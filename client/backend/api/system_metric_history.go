package api

// Public local performance history. Collection belongs to the existing backend
// producer; HTTP readers never start resource sampling.
import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"dockerpanel/backend/pkg/database"
	tradisdocker "dockerpanel/backend/pkg/docker"
	"dockerpanel/backend/pkg/systemmetrics"
	"github.com/gin-gonic/gin"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/mem"
)

// Restarts keep the same local observation scope; CPU baseline warmup and
// missing intervals remain visible in the persisted sample counts.
const systemMetricGeneration = "process-visible-v1"

var readLocalMetricIdentity = defaultLocalMetricIdentity
var readHostMetricSnapshot = defaultHostMetricSnapshot
var resolveSystemMetricIdentity = resolveEditionSystemMetricIdentity

var systemMetricCache = struct {
	sync.RWMutex
	active     map[string]database.SystemMetricIdentity
	latest     map[string]systemmetrics.ResourceSnapshot
	capacities map[string]uint64
	pruned     time.Time
}{active: map[string]database.SystemMetricIdentity{}, latest: map[string]systemmetrics.ResourceSnapshot{}, capacities: map[string]uint64{}}

func metricIdentityKey(identity database.SystemMetricIdentity) string {
	raw, _ := json.Marshal(identity)
	return string(raw)
}

func defaultLocalMetricIdentity(ctx context.Context) (database.SystemMetricIdentity, error) {
	cli, err := tradisdocker.NewDockerClientWithContext(ctx)
	if err != nil {
		return database.SystemMetricIdentity{}, err
	}
	defer cli.Close()
	// A configured TCP Engine can be on another host. Controller /proc values
	// must never be presented as that Engine's resource observations.
	if !strings.HasPrefix(cli.DaemonHost(), "unix://") {
		return database.SystemMetricIdentity{}, errors.New("Docker process visibility is not established")
	}
	info, err := cli.Info(ctx)
	if err != nil || info.ID == "" {
		return database.SystemMetricIdentity{}, errors.New("Docker identity is unavailable")
	}
	if info.MemTotal > 0 {
		systemMetricCache.Lock()
		systemMetricCache.capacities[info.ID] = uint64(info.MemTotal)
		systemMetricCache.Unlock()
	}
	return database.SystemMetricIdentity{EnvironmentID: database.LocalEnvironmentID, DaemonID: info.ID, Vantage: "runtime_process", Generation: systemMetricGeneration}, nil
}

func defaultHostMetricSnapshot(ctx context.Context) (systemmetrics.ResourceSnapshot, error) {
	result := systemmetrics.ResourceSnapshot{At: time.Now().UTC()}
	cpu := currentHostCPUSnapshot()
	if cpu.Ready && !cpu.Stale && !cpu.SampledAt.IsZero() && time.Since(cpu.SampledAt) <= 10*time.Second {
		value := cpu.Percent
		result.CPUPercent, result.CPUWindowSeconds = &value, cpu.Window.Seconds()
	}
	if memory, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		result.MemoryTotal, result.MemoryAvailable, result.MemoryUsed = &memory.Total, &memory.Available, &memory.Used
	}
	if storage, err := disk.UsageWithContext(ctx, "/"); err == nil {
		result.DiskTotal, result.DiskUsed = &storage.Total, &storage.Used
	}
	return result, ctx.Err()
}

func sampleLocalSystemMetric(ctx context.Context) systemmetrics.ResourceSnapshot {
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	before, err := readLocalMetricIdentity(bounded)
	if err != nil {
		return systemmetrics.ResourceSnapshot{}
	}
	value, err := readHostMetricSnapshot(bounded)
	if err != nil {
		return systemmetrics.ResourceSnapshot{}
	}
	after, err := readLocalMetricIdentity(bounded)
	if err != nil || before != after || bounded.Err() != nil {
		return systemmetrics.ResourceSnapshot{}
	}
	systemMetricCache.RLock()
	ceiling := systemMetricCache.capacities[before.DaemonID]
	systemMetricCache.RUnlock()
	if ceiling > 0 {
		value.DockerMemoryTotal = &ceiling
	}
	_ = publishSystemMetric(bounded, before, value)
	return value
}

func pruneSystemMetricHistory(ctx context.Context) {
	systemMetricCache.Lock()
	prune := time.Since(systemMetricCache.pruned) >= time.Hour
	if prune {
		systemMetricCache.pruned = time.Now()
	}
	systemMetricCache.Unlock()
	if prune {
		bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if database.PruneSystemMetricHistory(bounded, time.Now().UTC()) != nil {
			systemMetricCache.Lock()
			systemMetricCache.pruned = time.Time{}
			systemMetricCache.Unlock()
		}
	}
}

// Legacy dashboard fields remain stable while their data now comes from one
// process-visible sample. Missing values never become zero utilization.
func systemMetricInfoFields(environment, daemon string, now time.Time) gin.H {
	fields := gin.H{"CpuUsage": nil, "CpuSampleReady": false, "CpuSampleStale": true, "MemUsage": nil, "DiskTotal": nil, "DiskUsage": nil}
	id, ok := activeSystemMetricIdentity(environment)
	if !ok || id.DaemonID != daemon {
		return fields
	}
	value, ok := systemMetricSnapshot(id, now)
	if !ok {
		return fields
	}
	fields["CpuUsage"] = value.CPUPercent
	fields["CpuSampleReady"] = value.CPUPercent != nil
	fields["CpuSampleStale"] = false
	fields["CpuSampleWindowMs"] = int64(value.CPUWindowSeconds * 1000)
	fields["CpuSampledAt"] = value.At.UnixMilli()
	fields["MemUsage"] = value.MemoryUsed
	fields["DiskTotal"] = value.DiskTotal
	fields["DiskUsage"] = value.DiskUsed
	if value.MemoryTotal != nil {
		fields["MemTotal"] = value.MemoryTotal
	}
	return fields
}

func copyMetricSnapshot(value systemmetrics.ResourceSnapshot) systemmetrics.ResourceSnapshot {
	if value.CPUPercent != nil {
		v := *value.CPUPercent
		value.CPUPercent = &v
	}
	for _, field := range []**uint64{&value.MemoryTotal, &value.MemoryAvailable, &value.MemoryUsed, &value.DockerMemoryTotal, &value.DiskTotal, &value.DiskUsed} {
		if *field != nil {
			v := **field
			*field = &v
		}
	}
	return value
}

func publishSystemMetric(ctx context.Context, identity database.SystemMetricIdentity, sample systemmetrics.ResourceSnapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sample = copyMetricSnapshot(sample)
	if cpu := sample.CPUPercent; cpu != nil && (math.IsNaN(*cpu) || math.IsInf(*cpu, 0) || *cpu < 0 || *cpu > 100 || sample.CPUWindowSeconds <= 0 || sample.CPUWindowSeconds > 10) {
		sample.CPUPercent = nil
	}
	if sample.MemoryTotal == nil || *sample.MemoryTotal == 0 || *sample.MemoryTotal > 1<<50 {
		sample.MemoryTotal, sample.MemoryAvailable, sample.MemoryUsed = nil, nil, nil
	} else {
		if sample.MemoryAvailable != nil && *sample.MemoryAvailable > *sample.MemoryTotal {
			sample.MemoryAvailable = nil
		}
		if sample.MemoryUsed != nil && *sample.MemoryUsed > *sample.MemoryTotal {
			sample.MemoryUsed = nil
		}
	}
	if sample.DiskTotal == nil || *sample.DiskTotal == 0 || sample.DiskUsed == nil || *sample.DiskUsed > *sample.DiskTotal {
		sample.DiskTotal, sample.DiskUsed = nil, nil
	}
	if err := database.RecordSystemMetricSample(ctx, identity, sample); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	systemMetricCache.Lock()
	defer systemMetricCache.Unlock()
	systemMetricCache.active[identity.EnvironmentID] = identity
	key := metricIdentityKey(identity)
	if current := systemMetricCache.latest[key]; current.At.Before(sample.At) {
		systemMetricCache.latest[key] = copyMetricSnapshot(sample)
	}
	return nil
}

func systemMetricSnapshot(identity database.SystemMetricIdentity, now time.Time) (systemmetrics.ResourceSnapshot, bool) {
	systemMetricCache.RLock()
	value, ok := systemMetricCache.latest[metricIdentityKey(identity)]
	systemMetricCache.RUnlock()
	if !ok || now.Sub(value.At) > 30*time.Second || value.At.Sub(now) > 5*time.Second {
		return systemmetrics.ResourceSnapshot{}, false
	}
	return copyMetricSnapshot(value), true
}

func activeSystemMetricIdentity(environment string) (database.SystemMetricIdentity, bool) {
	systemMetricCache.RLock()
	defer systemMetricCache.RUnlock()
	id, ok := systemMetricCache.active[environment]
	return id, ok
}

func localMetricHistoryIdentity(ctx context.Context, environment string) (database.SystemMetricIdentity, bool, error) {
	if environment != database.LocalEnvironmentID {
		return database.SystemMetricIdentity{}, false, errors.New("unsupported environment")
	}
	id, err := readLocalMetricIdentity(ctx)
	if err == nil {
		return id, true, nil
	}
	if previous, ok := activeSystemMetricIdentity(environment); ok {
		return previous, false, nil
	}
	return database.SystemMetricIdentity{}, false, nil
}

type systemMetricHistoryPoint struct {
	At                 time.Time `json:"at"`
	CPUAverage         *float64  `json:"cpuAverage"`
	CPUMax             *float64  `json:"cpuMax"`
	CPUSamples         int       `json:"cpuSamples"`
	MemoryUsedAverage  *float64  `json:"memoryUsedAverage"`
	MemoryUsedMax      *uint64   `json:"memoryUsedMax"`
	MemoryAvailableMin *uint64   `json:"memoryAvailableMin"`
	MemorySamples      int       `json:"memorySamples"`
	DiskUsedAverage    *float64  `json:"diskUsedAverage"`
	DiskUsedMax        *uint64   `json:"diskUsedMax"`
	DiskSamples        int       `json:"diskSamples"`
	ExpectedSamples    int       `json:"expectedSamples"`
	ValidSamples       int       `json:"validSamples"`
}
type systemMetricHistoryView struct {
	State           string                     `json:"state"`
	From            time.Time                  `json:"from"`
	Until           time.Time                  `json:"until"`
	IntervalSeconds int                        `json:"intervalSeconds"`
	ExpectedSamples int                        `json:"expectedSamples"`
	ValidSamples    int                        `json:"validSamples"`
	Coverage        float64                    `json:"coverage"`
	Points          []systemMetricHistoryPoint `json:"points"`
	Limitations     []string                   `json:"limitations"`
}

func metricHistoryView(buckets []database.SystemMetricBucket, from, until time.Time, current bool) systemMetricHistoryView {
	step := time.Minute
	if until.Sub(from) > 24*time.Hour || len(buckets) > 1440 {
		step = time.Hour
	}
	view := systemMetricHistoryView{State: "unknown", From: from, Until: until, IntervalSeconds: int(step.Seconds()), ExpectedSamples: max(1, int(math.Ceil(until.Sub(from).Seconds()/5))), Points: []systemMetricHistoryPoint{}, Limitations: []string{"记录的是采集进程可见的数据，未证明整机视图；缺失样本不按空闲计算。", "CPU峰值是已观察窗口的最高平均负载，不是瞬时峰值或推理性能。"}}
	for i := 0; i < len(buckets); {
		at := buckets[i].At.Truncate(step)
		point := systemMetricHistoryPoint{At: at, ExpectedSamples: int(step.Seconds() / 5)}
		cpuSum, cpuWeight, memorySum, diskSum := 0.0, 0.0, 0.0, 0.0
		for i < len(buckets) && buckets[i].At.Truncate(step).Equal(at) {
			b := buckets[i]
			if b.ConnectionOverlap {
				view.Limitations = appendMetricOverlapLimitation(view.Limitations)
			}
			i++
			point.ValidSamples += b.ValidSamples
			point.CPUSamples += b.CPUSamples
			cpuSum += b.CPUSum
			cpuWeight += b.CPUWeight
			if b.CPUMax != nil && (point.CPUMax == nil || *b.CPUMax > *point.CPUMax) {
				v := *b.CPUMax
				point.CPUMax = &v
			}
			point.MemorySamples += b.MemoryUsedSamples
			memorySum += b.MemoryUsedSum
			if b.MemoryUsedMax != nil && (point.MemoryUsedMax == nil || *b.MemoryUsedMax > *point.MemoryUsedMax) {
				v := *b.MemoryUsedMax
				point.MemoryUsedMax = &v
			}
			if b.MemoryAvailableMin != nil && (point.MemoryAvailableMin == nil || *b.MemoryAvailableMin < *point.MemoryAvailableMin) {
				v := *b.MemoryAvailableMin
				point.MemoryAvailableMin = &v
			}
			point.DiskSamples += b.DiskSamples
			diskSum += b.DiskUsedSum
			if b.DiskUsedMax != nil && (point.DiskUsedMax == nil || *b.DiskUsedMax > *point.DiskUsedMax) {
				v := *b.DiskUsedMax
				point.DiskUsedMax = &v
			}
		}
		if cpuWeight > 0 {
			v := cpuSum / cpuWeight
			point.CPUAverage = &v
		}
		if point.MemorySamples > 0 {
			v := memorySum / float64(point.MemorySamples)
			point.MemoryUsedAverage = &v
		}
		if point.DiskSamples > 0 {
			v := diskSum / float64(point.DiskSamples)
			point.DiskUsedAverage = &v
		}
		view.ValidSamples += point.ValidSamples
		view.Points = append(view.Points, point)
	}
	view.Coverage = math.Min(1, float64(view.ValidSamples)/float64(view.ExpectedSamples))
	if view.ValidSamples > 0 {
		view.State = "partial"
		if view.Coverage >= 1 {
			view.State = "ready"
		}
	}
	if !current && len(view.Points) > 0 {
		view.State = "historical"
	}
	return view
}

func getSystemMetricHistory(c *gin.Context) {
	environment, ok := requestEnvironmentScope(c)
	if !ok {
		return
	}
	now := time.Now().UTC()
	until := now
	from := now.Truncate(time.Minute).Add(-1439 * time.Minute)
	for key, dst := range map[string]*time.Time{"from": &from, "until": &until} {
		if value := c.Query(key); value != "" {
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				respondError(c, 400, "请选择有效的历史时间范围", nil)
				return
			}
			*dst = parsed.UTC()
		}
	}
	if until.After(now) {
		until = now
	}
	if from.Before(now.Add(-database.SystemMetricRetention)) || !until.After(from) || until.Sub(from) > database.SystemMetricRetention {
		respondError(c, 400, "历史查询范围为最近30天", nil)
		return
	}
	id, current, err := resolveSystemMetricIdentity(c.Request.Context(), environment)
	if err != nil {
		respondError(c, http.StatusForbidden, "无法读取所选设备的性能历史", nil)
		return
	}
	buckets := []database.SystemMetricBucket{}
	if id.DaemonID != "" {
		buckets, err = database.QuerySystemMetricHistorySegments(c.Request.Context(), id, from, until)
	}
	if err != nil {
		respondError(c, 503, "性能历史暂时无法读取", nil)
		return
	}
	c.JSON(200, metricHistoryView(buckets, from, until, current))
}

func appendMetricOverlapLimitation(values []string) []string {
	const message = "重连分段落在同一分钟时，样本计数和平均值保守采用一个分段，已观察的峰值与最低可用内存仍保留；该分钟覆盖率可能偏低。"
	for _, value := range values {
		if value == message {
			return values
		}
	}
	return append(values, message)
}

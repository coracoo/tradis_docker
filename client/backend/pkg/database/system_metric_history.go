package database

// Public local metrics storage. Remote collection and NAS consumers live in
// Full-only adapters; this package never contacts a host or an Agent.
import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	system "dockerpanel/backend/pkg/systemmetrics"
)

const SystemMetricRetention = 30 * 24 * time.Hour

// Identity separates observations across hosts, visibility scopes and collector
// generations. It is internal evidence, not a user-facing label.
type SystemMetricIdentity struct {
	EnvironmentID   string `json:"environmentId"`
	DaemonID        string `json:"daemonId"`
	Vantage         string `json:"vantage"`
	AgentInstanceID string `json:"agentInstanceId"`
	Generation      string `json:"generation"`
}

type SystemMetricBucket struct {
	At                 time.Time `json:"at"`
	LastObservedAt     time.Time `json:"lastObservedAt"`
	FirstValidAt       time.Time `json:"firstValidAt"`
	LastValidAt        time.Time `json:"lastValidAt"`
	TimedValidSamples  int       `json:"timedValidSamples"`
	MaxValidGapSeconds int64     `json:"maxValidGapSeconds"`
	ConnectionOverlap  bool      `json:"connectionOverlap,omitempty"`
	Samples            int       `json:"samples"`
	ValidSamples       int       `json:"validSamples"`
	CPUSamples         int       `json:"cpuSamples"`
	CPUSum             float64   `json:"cpuSum"`
	CPUWeight          float64   `json:"cpuWeight"`
	CPUMax             *float64  `json:"cpuMax"`
	MemorySamples      int       `json:"memorySamples"`
	MemoryUsedSamples  int       `json:"memoryUsedSamples"`
	MemoryUsedSum      float64   `json:"memoryUsedSum"`
	MemoryUsedMax      *uint64   `json:"memoryUsedMax"`
	MemoryAvailableMin *uint64   `json:"memoryAvailableMin"`
	MemoryTotalMin     *uint64   `json:"memoryTotalMin"`
	MemoryTotalMax     *uint64   `json:"memoryTotalMax"`
	DockerMemoryMin    *uint64   `json:"dockerMemoryMin"`
	DockerMemoryMax    *uint64   `json:"dockerMemoryMax"`
	DiskSamples        int       `json:"diskSamples"`
	DiskUsedSum        float64   `json:"diskUsedSum"`
	DiskUsedMax        *uint64   `json:"diskUsedMax"`
	DiskTotalMin       *uint64   `json:"diskTotalMin"`
	DiskTotalMax       *uint64   `json:"diskTotalMax"`
}

func createSystemMetricHistoryTables() error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS system_metric_history (
		source_id TEXT NOT NULL,
		bucket_start INTEGER NOT NULL,
		last_observed_at INTEGER NOT NULL,
		identity_json TEXT NOT NULL DEFAULT '{}',
		bucket_json TEXT NOT NULL,
		PRIMARY KEY(source_id,bucket_start)
	);
	CREATE INDEX IF NOT EXISTS idx_system_metric_history_time ON system_metric_history(bucket_start)`)
	if err != nil {
		return err
	}
	return ensureTableColumns("system_metric_history", []columnSpec{{Name: "identity_json", AddColumnSQL: "identity_json TEXT NOT NULL DEFAULT '{}'"}})
}

func systemMetricSourceID(identity SystemMetricIdentity) (string, error) {
	for _, required := range []string{identity.EnvironmentID, identity.DaemonID, identity.Vantage, identity.Generation} {
		if strings.TrimSpace(required) == "" || len(required) > 1024 {
			return "", errors.New("metric source identity is incomplete")
		}
	}
	if len(identity.AgentInstanceID) > 1024 {
		return "", errors.New("metric collector identity is invalid")
	}
	raw, _ := json.Marshal(identity)
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:]), nil
}

// RecordSystemMetricSample performs one atomic minute-bucket update. Replayed
// or out-of-order observations cannot increase counts or restore old values.
func RecordSystemMetricSample(ctx context.Context, identity SystemMetricIdentity, sample system.ResourceSnapshot) error {
	if db == nil {
		return errors.New("database is not initialized")
	}
	source, err := systemMetricSourceID(identity)
	if err != nil {
		return err
	}
	if sample.At.IsZero() || sample.At.Unix() < 0 {
		return errors.New("metric observation time is invalid")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	at := sample.At.UTC().Truncate(time.Minute)
	bucket := SystemMetricBucket{At: at}
	var previous string
	var last int64
	err = tx.QueryRowContext(ctx, `SELECT last_observed_at,bucket_json FROM system_metric_history WHERE source_id=? AND bucket_start=?`, source, at.Unix()).Scan(&last, &previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		if sample.At.UnixNano() <= last {
			return nil
		}
		if len(previous) > 16<<10 || json.Unmarshal([]byte(previous), &bucket) != nil || !bucket.At.Equal(at) {
			return errors.New("metric bucket is invalid")
		}
	}
	bucket.LastObservedAt = sample.At.UTC()
	bucket.Samples++
	valid := false
	if cpu := sample.CPUPercent; cpu != nil && !math.IsNaN(*cpu) && !math.IsInf(*cpu, 0) && *cpu >= 0 && *cpu <= 100 && sample.CPUWindowSeconds > 0 && sample.CPUWindowSeconds <= 10 {
		bucket.CPUSamples++
		bucket.CPUSum += *cpu * sample.CPUWindowSeconds
		bucket.CPUWeight += sample.CPUWindowSeconds
		if bucket.CPUMax == nil || *cpu > *bucket.CPUMax {
			v := *cpu
			bucket.CPUMax = &v
		}
		valid = true
	}
	if total := sample.MemoryTotal; total != nil && *total > 0 && *total <= 1<<50 {
		if available := sample.MemoryAvailable; available != nil && *available <= *total {
			bucket.MemorySamples++
			metricMinMax(&bucket.MemoryTotalMin, &bucket.MemoryTotalMax, *total)
			metricMinMax(&bucket.MemoryAvailableMin, nil, *available)
			valid = true
		}
		if used := sample.MemoryUsed; used != nil && *used <= *total {
			bucket.MemoryUsedSamples++
			bucket.MemoryUsedSum += float64(*used)
			metricMinMax(nil, &bucket.MemoryUsedMax, *used)
		}
	}
	if ceiling := sample.DockerMemoryTotal; ceiling != nil && *ceiling > 0 && *ceiling <= 1<<50 {
		metricMinMax(&bucket.DockerMemoryMin, &bucket.DockerMemoryMax, *ceiling)
	}
	if total, used := sample.DiskTotal, sample.DiskUsed; total != nil && used != nil && *total > 0 && *used <= *total {
		bucket.DiskSamples++
		bucket.DiskUsedSum += float64(*used)
		metricMinMax(nil, &bucket.DiskUsedMax, *used)
		metricMinMax(&bucket.DiskTotalMin, &bucket.DiskTotalMax, *total)
	}
	if valid {
		if bucket.FirstValidAt.IsZero() {
			bucket.FirstValidAt = sample.At.UTC()
		}
		if !bucket.LastValidAt.IsZero() {
			bucket.MaxValidGapSeconds = max(bucket.MaxValidGapSeconds, int64(math.Ceil(sample.At.Sub(bucket.LastValidAt).Seconds())))
		}
		bucket.LastValidAt = sample.At.UTC()
		bucket.TimedValidSamples++
		bucket.ValidSamples++
	}
	raw, err := json.Marshal(bucket)
	if err != nil {
		return err
	}
	identityJSON, _ := json.Marshal(identity)
	_, err = tx.ExecContext(ctx, `INSERT INTO system_metric_history(source_id,bucket_start,last_observed_at,identity_json,bucket_json) VALUES(?,?,?,?,?)
		ON CONFLICT(source_id,bucket_start) DO UPDATE SET last_observed_at=excluded.last_observed_at,bucket_json=excluded.bucket_json`, source, at.Unix(), sample.At.UnixNano(), string(identityJSON), string(raw))
	if err != nil {
		return err
	}
	return tx.Commit()
}

func metricMinMax(minimum, maximum **uint64, value uint64) {
	if minimum != nil && (*minimum == nil || value < **minimum) {
		v := value
		*minimum = &v
	}
	if maximum != nil && (*maximum == nil || value > **maximum) {
		v := value
		*maximum = &v
	}
}

func QuerySystemMetricHistory(ctx context.Context, identity SystemMetricIdentity, from, until time.Time) ([]SystemMetricBucket, error) {
	result := []SystemMetricBucket{}
	if db == nil {
		return result, errors.New("database is not initialized")
	}
	source, err := systemMetricSourceID(identity)
	if err != nil {
		return result, err
	}
	if until.Before(from) || until.Sub(from) > 32*24*time.Hour {
		return result, errors.New("metric query range is invalid")
	}
	rows, err := db.QueryContext(ctx, `SELECT bucket_json FROM system_metric_history WHERE source_id=? AND bucket_start>=? AND bucket_start<=? ORDER BY bucket_start LIMIT 46081`, source, from.UTC().Truncate(time.Minute).Unix(), until.Unix())
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var bucket SystemMetricBucket
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if len(raw) > 16<<10 || json.Unmarshal([]byte(raw), &bucket) != nil {
			return nil, fmt.Errorf("metric bucket is invalid")
		}
		result = append(result, bucket)
	}
	return result, rows.Err()
}

func PruneSystemMetricHistory(ctx context.Context, now time.Time) error {
	if db == nil {
		return errors.New("database is not initialized")
	}
	_, err := db.ExecContext(ctx, `DELETE FROM system_metric_history WHERE bucket_start<?`, now.Add(-SystemMetricRetention).UTC().Truncate(time.Minute).Unix())
	return err
}

// LatestSystemMetricIdentity recovers a historical segment after restart.
// Callers must label it historical unless it matches their current live source.
func LatestSystemMetricIdentity(ctx context.Context, environment, daemon, vantage string, instances ...string) (SystemMetricIdentity, bool, error) {
	var identity SystemMetricIdentity
	if db == nil {
		return identity, false, errors.New("database is not initialized")
	}
	var source, raw string
	instance := ""
	if len(instances) > 0 {
		instance = instances[0]
	}
	err := db.QueryRowContext(ctx, `SELECT source_id,identity_json FROM system_metric_history
		WHERE json_valid(identity_json) AND json_extract(identity_json,'$.environmentId')=?
		AND (?='' OR json_extract(identity_json,'$.daemonId')=?) AND json_extract(identity_json,'$.vantage')=?
		AND (?='' OR json_extract(identity_json,'$.agentInstanceId')=?)
		ORDER BY last_observed_at DESC,source_id LIMIT 1`, environment, daemon, daemon, vantage, instance, instance).Scan(&source, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return identity, false, nil
	}
	if err != nil {
		return identity, false, err
	}
	if len(raw) > 8<<10 || json.Unmarshal([]byte(raw), &identity) != nil {
		return identity, false, errors.New("metric source is invalid")
	}
	key, err := systemMetricSourceID(identity)
	if err != nil || key != source {
		return SystemMetricIdentity{}, false, errors.New("metric source binding is invalid")
	}
	return identity, true, nil
}

package database

// Public persistence readers contain no remote transport or private NAS code.
import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// QuerySystemMetricHistorySegments reuses validated observations across remote
// reconnects. Writes and live caches retain the complete generation identity.
// Local observations already use a stable process-visible generation.
func QuerySystemMetricHistorySegments(ctx context.Context, identity SystemMetricIdentity, from, until time.Time) ([]SystemMetricBucket, error) {
	if identity.AgentInstanceID == "" {
		return QuerySystemMetricHistory(ctx, identity, from, until)
	}
	if db == nil {
		return nil, errors.New("database is not initialized")
	}
	if _, err := systemMetricSourceID(identity); err != nil {
		return nil, err
	}
	if until.Before(from) || until.Sub(from) > 32*24*time.Hour {
		return nil, errors.New("metric query range is invalid")
	}
	rows, err := db.QueryContext(ctx, `SELECT source_id,identity_json,bucket_json FROM system_metric_history
		WHERE bucket_start>=? AND bucket_start<=? AND json_valid(identity_json)
		AND json_extract(identity_json,'$.environmentId')=? AND json_extract(identity_json,'$.daemonId')=?
		AND json_extract(identity_json,'$.vantage')=? AND json_extract(identity_json,'$.agentInstanceId')=?
		ORDER BY bucket_start,last_observed_at,source_id LIMIT 200001`, from.UTC().Truncate(time.Minute).Unix(), until.Unix(), identity.EnvironmentID, identity.DaemonID, identity.Vantage, identity.AgentInstanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []SystemMetricBucket{}
	count := 0
	for rows.Next() {
		count++
		if count > 200000 {
			return nil, errors.New("too many metric segments")
		}
		var source, rawIdentity, rawBucket string
		if err := rows.Scan(&source, &rawIdentity, &rawBucket); err != nil {
			return nil, err
		}
		var stored SystemMetricIdentity
		var bucket SystemMetricBucket
		if len(rawIdentity) > 8<<10 || len(rawBucket) > 16<<10 || json.Unmarshal([]byte(rawIdentity), &stored) != nil || json.Unmarshal([]byte(rawBucket), &bucket) != nil {
			return nil, errors.New("metric segment is invalid")
		}
		key, err := systemMetricSourceID(stored)
		if err != nil || key != source {
			return nil, errors.New("metric segment binding is invalid")
		}
		if n := len(result); n > 0 && result[n-1].At.Equal(bucket.At) {
			previous := result[n-1]
			// Without raw frames, overlap cannot be deduplicated exactly. Keep
			// one count/average set, while retaining every observed extreme.
			if previous.ValidSamples > bucket.ValidSamples || previous.ValidSamples == bucket.ValidSamples && previous.LastObservedAt.After(bucket.LastObservedAt) {
				previous, bucket = bucket, previous
			}
			mergeMetricExtremes(&bucket, previous)
			bucket.ConnectionOverlap = true
			result[n-1] = bucket
		} else {
			result = append(result, bucket)
		}
	}
	return result, rows.Err()
}

func mergeMetricExtremes(into *SystemMetricBucket, other SystemMetricBucket) {
	if other.CPUMax != nil && (into.CPUMax == nil || *other.CPUMax > *into.CPUMax) {
		v := *other.CPUMax
		into.CPUMax = &v
	}
	for _, pair := range []struct {
		min, max  **uint64
		low, high *uint64
	}{
		{&into.MemoryAvailableMin, nil, other.MemoryAvailableMin, nil},
		{nil, &into.MemoryUsedMax, nil, other.MemoryUsedMax},
		{&into.MemoryTotalMin, &into.MemoryTotalMax, other.MemoryTotalMin, other.MemoryTotalMax},
		{&into.DockerMemoryMin, &into.DockerMemoryMax, other.DockerMemoryMin, other.DockerMemoryMax},
		{nil, &into.DiskUsedMax, nil, other.DiskUsedMax},
		{&into.DiskTotalMin, &into.DiskTotalMax, other.DiskTotalMin, other.DiskTotalMax},
	} {
		if pair.low != nil {
			metricMinMax(pair.min, nil, *pair.low)
		}
		if pair.high != nil {
			metricMinMax(nil, pair.max, *pair.high)
		}
	}
}

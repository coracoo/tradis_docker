package api

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Shared display-only snapshot. Mutations must still inspect live resources.
// Returned bytes are owned by each caller. Empty successful lists are valid.
type responseSnapshot struct {
	Data       []byte
	CapturedAt time.Time
	Mode       string
	identity   *resourceDisplayIdentity
	sequence   uint64
}
type responseSnapshotFlight struct {
	done       chan struct{}
	cancel     context.CancelFunc
	generation uint64
	result     responseSnapshot
	err        error
	nextFetch  func(context.Context) ([]byte, error)
	next       *responseSnapshotFlight
}
type responseSnapshotCache struct {
	mu              sync.Mutex
	ttl, budget     time.Duration
	generation      uint64
	value           responseSnapshot
	loaded          bool
	dirty           bool
	failure         error
	failedAt        time.Time
	flight          *responseSnapshotFlight
	persistenceKind string
	restoreStarted  atomic.Bool
}

func newResponseSnapshotCache(ttl, budget time.Duration, persistenceKind ...string) *responseSnapshotCache {
	cache := &responseSnapshotCache{ttl: ttl, budget: budget}
	if len(persistenceKind) > 0 {
		cache.persistenceKind = persistenceKind[0]
	}
	return cache
}
func (cache *responseSnapshotCache) Invalidate() {
	cache.mu.Lock()
	cache.generation++
	cache.dirty = true
	cache.failure = nil
	if cache.flight != nil {
		cache.flight.cancel()
		// Preserve queued reader demand; its successor uses the latest generation.
	}
	cache.mu.Unlock()
}

func (cache *responseSnapshotCache) Read(ctx context.Context, force bool, fetch func(context.Context) ([]byte, error)) (responseSnapshot, error) {
	if cache.persistenceKind != "" && cache.restoreStarted.CompareAndSwap(false, true) && !force {
		cache.mu.Lock()
		generation, cold := cache.generation, !cache.loaded && cache.flight == nil
		cache.mu.Unlock()
		if cold {
			value, ok := loadResourceDisplaySnapshot(ctx, cache.persistenceKind)
			cache.mu.Lock()
			if ok && !cache.loaded && cache.flight == nil && generation == cache.generation {
				cache.value, cache.loaded, cache.dirty = value, true, true
			}
			cache.mu.Unlock()
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return responseSnapshot{}, err
		}
		cache.mu.Lock()
		if !force && cache.loaded && !cache.dirty && time.Since(cache.value.CapturedAt) < cache.ttl {
			result := cloneResponseSnapshot(cache.value, "hit")
			cache.mu.Unlock()
			return result, nil
		}
		serveStale := !force && cache.loaded
		if err := resourceReadContext().Err(); err != nil {
			result := cloneResponseSnapshot(cache.value, "stale")
			cache.mu.Unlock()
			if serveStale {
				return result, nil
			}
			return responseSnapshot{}, err
		}
		if !force && cache.failure != nil && time.Since(cache.failedAt) < resourceReadRetryDelay {
			result, err := cloneResponseSnapshot(cache.value, "stale"), cache.failure
			cache.mu.Unlock()
			if serveStale {
				return result, nil
			}
			return responseSnapshot{}, err
		}
		flight := cache.flight
		if flight == nil {
			flight = cache.startFlight(fetch)
		} else if flight.generation != cache.generation {
			// Coalesce a successor while the canceled producer finishes exiting.
			flight.nextFetch = fetch
		}
		if serveStale {
			result := cloneResponseSnapshot(cache.value, "stale")
			cache.mu.Unlock()
			return result, nil
		}
		cache.mu.Unlock()
		for {
			select {
			case <-ctx.Done():
				return responseSnapshot{}, ctx.Err()
			case <-flight.done:
			}
			cache.mu.Lock()
			current, next := flight.generation == cache.generation, flight.next
			cache.mu.Unlock()
			if !current {
				if next != nil {
					flight = next
					continue
				}
				break
			}
			if flight.err != nil {
				return responseSnapshot{}, flight.err
			}
			return cloneResponseSnapshot(flight.result, "miss"), nil
		}
	}
}
func cloneResponseSnapshot(value responseSnapshot, mode string) responseSnapshot {
	value.Data = append([]byte(nil), value.Data...)
	value.Mode = mode
	return value
}

// startFlight requires cache.mu and never overlaps an existing producer.
func (cache *responseSnapshotCache) startFlight(fetch func(context.Context) ([]byte, error)) *responseSnapshotFlight {
	ctx, cancel := context.WithTimeout(resourceReadContext(), cache.budget)
	flight := &responseSnapshotFlight{done: make(chan struct{}), generation: cache.generation, cancel: cancel}
	cache.flight = flight
	go cache.produce(ctx, flight, fetch)
	return flight
}

func (cache *responseSnapshotCache) produce(ctx context.Context, flight *responseSnapshotFlight, fetch func(context.Context) ([]byte, error)) {
	defer flight.cancel()
	if cache.persistenceKind != "" {
		ctx = resourceDisplayScanContext(ctx)
	}
	data, err := safeSnapshotFetch(ctx, fetch)
	if err == nil {
		err = ctx.Err()
	}
	result := responseSnapshot{Data: append([]byte(nil), data...), CapturedAt: time.Now(), Mode: "miss"}
	cache.mu.Lock()
	var persist responseSnapshot
	flight.result = result
	flight.err = err
	if flight.generation == cache.generation {
		cache.failure = err
		cache.failedAt = time.Now()
		if err == nil {
			if cache.persistenceKind != "" {
				persist = resourceDisplaySnapshot(ctx, result.Data, result.CapturedAt)
			}
			cache.value = result
			cache.loaded = true
			cache.dirty = false
		}
	}
	if cache.flight == flight {
		cache.flight = nil
		if flight.generation != cache.generation && flight.nextFetch != nil && resourceReadContext().Err() == nil {
			flight.next = cache.startFlight(flight.nextFetch)
		}
	}
	cache.mu.Unlock()
	if persist.identity != nil {
		queueResourceDisplaySnapshot(cache.persistenceKind, persist)
	}
	close(flight.done)
}

func safeSnapshotFetch(ctx context.Context, fetch func(context.Context) ([]byte, error)) (data []byte, err error) {
	defer func() {
		if recover() != nil {
			data = nil
			err = errors.New("snapshot producer failed")
		}
	}()
	return fetch(ctx)
}

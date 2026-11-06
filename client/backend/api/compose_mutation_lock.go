package api

// Shared Full / Community project mutation coordination.
import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

func composeProjectMutationKey(project string) string {
	if !filepath.IsAbs(project) {
		project = filepath.Join(getProjectsBaseDir(), project)
	}
	absolute, err := filepath.Abs(project)
	if err == nil {
		project = absolute
	}
	return filepath.Clean(project)
}

func composeProjectMutationMutex(project string) *sync.Mutex {
	value, _ := composeProjectMutationLocks.LoadOrStore(composeProjectMutationKey(project), &sync.Mutex{})
	return value.(*sync.Mutex)
}

type composeMutationLeaseKey struct{}
type composeMutationLease struct {
	key    string
	active atomic.Bool
	parent *composeMutationLease
}

// A job retains the lease through preflight, mutation and verification. Its
// synchronous runner may reuse that lease while independent jobs still wait.
func withComposeProjectMutation(ctx context.Context, project string) (context.Context, func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ctx, nil, err
	}
	key := composeProjectMutationKey(project)
	parent, _ := ctx.Value(composeMutationLeaseKey{}).(*composeMutationLease)
	for lease := parent; lease != nil; lease = lease.parent {
		if lease.key == key && lease.active.Load() {
			return ctx, func() {}, nil
		}
	}
	mutex := composeProjectMutationMutex(project)
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for !mutex.TryLock() {
		select {
		case <-ctx.Done():
			return ctx, nil, ctx.Err()
		case <-ticker.C:
		}
	}
	if err := ctx.Err(); err != nil {
		mutex.Unlock()
		return ctx, nil, err
	}
	lease := &composeMutationLease{key: key, parent: parent}
	lease.active.Store(true)
	var once sync.Once
	release := func() { once.Do(func() { lease.active.Store(false); mutex.Unlock() }) }
	return context.WithValue(ctx, composeMutationLeaseKey{}, lease), release, nil
}

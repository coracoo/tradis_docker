package api

import (
	"context"
	"dockerpanel/backend/pkg/docker"
	"sync"
	"time"
)

const resourceReadRetryDelay = 15 * time.Second

var resourceReads = struct {
	sync.RWMutex
	ctx context.Context
}{ctx: context.Background()}

// SetResourceReadContext binds shared display producers to the backend lifecycle.
// A nil context restores the default for standalone use and test cleanup.
func SetResourceReadContext(ctx context.Context) {
	docker.SetResourceEventHandler(invalidateDockerInventoryEvent)
	if ctx == nil {
		ctx = context.Background()
	}
	resourceReads.Lock()
	resourceReads.ctx = ctx
	resourceReads.Unlock()
}

func resourceReadContext() context.Context {
	resourceReads.RLock()
	defer resourceReads.RUnlock()
	return resourceReads.ctx
}

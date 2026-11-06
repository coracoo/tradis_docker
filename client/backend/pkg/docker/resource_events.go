package docker

// Public local inventory invalidation; the existing logger owns the event stream.
import (
	"github.com/docker/docker/api/types/events"
	"sync"
)

var resourceEventObserver struct {
	sync.RWMutex
	fn func(events.Message)
}

func SetResourceEventHandler(fn func(events.Message)) {
	resourceEventObserver.Lock()
	resourceEventObserver.fn = fn
	resourceEventObserver.Unlock()
}
func NotifyResourceEvent(event events.Message) {
	resourceEventObserver.RLock()
	fn := resourceEventObserver.fn
	resourceEventObserver.RUnlock()
	if fn != nil {
		fn(event)
	}
}

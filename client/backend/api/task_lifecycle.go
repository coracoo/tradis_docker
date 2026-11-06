package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"dockerpanel/backend/pkg/background"
	"dockerpanel/backend/pkg/database"
	"github.com/gin-gonic/gin"
)

// Shared Full/Community lifecycle for local, non-resumable tasks. main injects
// its existing runner; isolated API tests can use the default runner.
var localTaskLifecycle = struct {
	sync.RWMutex
	runner *background.Runner
}{runner: background.New(context.Background())}

func SetTaskBackgroundRunner(runner *background.Runner) {
	if runner == nil {
		return
	}
	localTaskLifecycle.Lock()
	localTaskLifecycle.runner = runner
	localTaskLifecycle.Unlock()
}

func localTaskRunner() *background.Runner {
	localTaskLifecycle.RLock()
	defer localTaskLifecycle.RUnlock()
	return localTaskLifecycle.runner
}

func launchLocalTask(taskID string, timeout time.Duration, run func(context.Context)) bool {
	parent, release, accepted := localTaskRunner().Acquire("local-task:" + taskID)
	if !accepted {
		_ = database.InterruptLocalTask(taskID, "服务正在关闭，任务未启动")
		return false
	}
	var ctx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(parent, timeout)
	} else {
		ctx, cancel = context.WithCancel(parent)
	}
	registerComposeTaskCancel(taskID, cancel)
	go func() {
		defer release()
		defer cancel()
		defer unregisterComposeTaskCancel(taskID)
		defer func() {
			if recover() != nil {
				_ = database.InterruptLocalTask(taskID, "任务意外中断，请核对执行结果后重试")
			} else if ctx.Err() != nil {
				_ = database.InterruptLocalTask(taskID, "任务已中断，请核对执行结果后重试")
			}
		}()
		run(ctx)
	}()
	return true
}

func rejectClosingTask(c *gin.Context) {
	respondError(c, http.StatusServiceUnavailable, "服务正在关闭，请稍后重试", nil)
}

package api

import (
	"database/sql"
	"dockerpanel/backend/pkg/database"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func isFinishedTaskStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "success", "error", "failed", "completed", "waiting_input", "cancelled", "canceled":
		return true
	default:
		return false
	}
}

// Local-only operations must never silently reinterpret a remote target.
func localEnvironmentScope(c *gin.Context) (string, bool) {
	environmentID, ok := requestEnvironmentScope(c)
	if !ok {
		return "", false
	}
	if environmentID != database.LocalEnvironmentID {
		respondError(c, 400, "当前版本仅支持本机环境", nil)
		return "", false
	}
	return environmentID, true
}

func streamDatabaseTaskEvents(c *gin.Context, taskID string) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		respondError(c, 400, "任务ID不能为空", nil)
		return
	}
	environmentID, ok := localEnvironmentScope(c)
	if !ok {
		return
	}
	streamDatabaseTaskEventsInEnvironment(c, environmentID, taskID)
}

func streamDatabaseTaskEventsInEnvironment(c *gin.Context, environmentID, taskID string) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		respondError(c, 400, "任务ID不能为空", nil)
		return
	}

	// Resolve scope/existence before committing a streaming response. A missing
	// task is not a task that is still running, and must not hold an idle SSE.
	if _, err := database.GetTaskInEnvironment(environmentID, taskID); err != nil {
		status, code, message := 503, "TASK_READ_FAILED", "暂时无法读取任务"
		if errors.Is(err, sql.ErrNoRows) {
			status, code, message = 404, "TASK_NOT_FOUND", "任务不存在或已清理"
		}
		respondErrorWithCode(c, status, code, message, nil)
		return
	}
	setSSEHeaders(c)
	ctx := c.Request.Context()
	afterSeq := sseNextIDFromLastEventID(c) - 1
	if afterSeq < 0 {
		afterSeq = 0
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	writeLine := func(seq int64, payload any) {
		sseWriteJSONEvent(c, seq, "message", payload)
		c.Writer.Flush()
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		logs, err := database.GetTaskLogsAfterInEnvironment(environmentID, taskID, afterSeq, 500)
		if err != nil {
			// Control errors must not consume the next persisted log cursor.
			writeLine(afterSeq, gin.H{"type": "error", "code": "TASK_LOG_READ_FAILED", "message": "读取任务日志失败", "retryable": true})
			return
		}
		for _, r := range logs {
			writeLine(r.Seq, gin.H{"type": strings.TrimSpace(r.Type), "message": r.Message, "time": r.Time})
			afterSeq = r.Seq
		}
		// A full page can still have persisted logs behind it. Drain those pages
		// before emitting the terminal result, otherwise reconnecting clients can
		// permanently miss the tail of a completed task.
		if len(logs) == 500 {
			continue
		}

		t, terr := database.GetTaskInEnvironment(environmentID, taskID)
		if terr != nil {
			code, message, retryable := "TASK_READ_FAILED", "暂时无法读取任务", true
			if errors.Is(terr, sql.ErrNoRows) {
				code, message, retryable = "TASK_NOT_FOUND", "任务不存在或已清理", false
			}
			writeLine(afterSeq, gin.H{"type": "error", "code": code, "message": message, "retryable": retryable})
			return
		}
		if isFinishedTaskStatus(t.Status) {
			// Logs can be committed between the page read and the terminal-state
			// read. Recheck after observing the terminal state before closing SSE.
			tail, err := database.GetTaskLogsAfterInEnvironment(environmentID, taskID, afterSeq, 1)
			if err != nil {
				writeLine(afterSeq, gin.H{"type": "error", "code": "TASK_LOG_READ_FAILED", "message": "读取任务日志失败", "retryable": true})
				return
			}
			if len(tail) != 0 {
				continue
			}
			payload := gin.H{"type": "result", "status": strings.ToLower(strings.TrimSpace(t.Status)), "taskId": taskID, "error": t.Error}
			if t.Type == "compose_update" {
				// Only the update summary is public here; other task results may contain private data.
				var result struct {
					PullFailures   []composePullFailure   `json:"pullFailures,omitempty"`
					ServiceUpdates []composeServiceUpdate `json:"serviceUpdates,omitempty"`
				}
				if json.Unmarshal([]byte(t.ResultJSON), &result) == nil && (len(result.PullFailures) > 0 || len(result.ServiceUpdates) > 0) {
					payload["result"] = result
				}
			}
			writeLine(afterSeq+1, payload)
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(c.Writer, ": ping\n\n")
			c.Writer.Flush()
		case <-time.After(800 * time.Millisecond):
		}
	}
}

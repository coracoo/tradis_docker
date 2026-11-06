package api

// PUBLIC: local image update check feedback shared by Full and Community.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"dockerpanel/backend/pkg/settings"
)

const imageUpdateCheckReportKey = "image_update_check_report"

type imageUpdateCheckFailure struct {
	RepoTag string `json:"repoTag"`
	Message string `json:"message"`
}

type imageUpdateCheckReport struct {
	CheckedAt             string                    `json:"checkedAt"`
	Status                string                    `json:"status"`
	CheckedCount          int                       `json:"checkedCount"`
	FailedCount           int                       `json:"failedCount"`
	SkippedCount          int                       `json:"skippedCount"`
	FoundUpdates          int                       `json:"foundUpdates"`
	Failures              []imageUpdateCheckFailure `json:"failures"`
	Error                 string                    `json:"error,omitempty"`
	LastSuccessfulCheckAt string                    `json:"lastSuccessfulCheckAt,omitempty"`
}

type storedImageUpdateCheckReport struct {
	Target string                  `json:"target"`
	Report *imageUpdateCheckReport `json:"report"`
}

func loadImageUpdateCheckReport(target string) (*imageUpdateCheckReport, error) {
	raw, err := settings.GetValue(imageUpdateCheckReportKey)
	if err != nil || raw == "" {
		return nil, err
	}
	var stored storedImageUpdateCheckReport
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return nil, fmt.Errorf("读取镜像检测结果失败: %w", err)
	}
	if stored.Target != target {
		return nil, nil
	}
	return stored.Report, nil
}

func saveImageUpdateCheckReport(target string, report *imageUpdateCheckReport, runErr error) error {
	report.CheckedAt = time.Now().Format(time.RFC3339Nano)
	report.FailedCount = len(report.Failures)
	report.Status = "success"
	if runErr != nil || (report.FailedCount > 0 && report.FailedCount == report.CheckedCount) {
		report.Status = "failed"
	} else if report.FailedCount > 0 || report.SkippedCount > 0 {
		report.Status = "partial"
	}
	previous, err := loadImageUpdateCheckReport(target)
	if err != nil {
		return err
	}
	if previous != nil {
		report.LastSuccessfulCheckAt = previous.LastSuccessfulCheckAt
	}
	if report.Status == "success" {
		report.LastSuccessfulCheckAt = report.CheckedAt
	}
	raw, err := json.Marshal(storedImageUpdateCheckReport{Target: target, Report: report})
	if err != nil {
		return err
	}
	return settings.SetValue(imageUpdateCheckReportKey, string(raw))
}

// Registry errors can contain signed URLs, credentials and response bodies.
// Persist only actionable categories, never the raw upstream error text.
func imageUpdateFailureMessage(err error) string {
	message := ""
	if err != nil {
		message = strings.ToLower(err.Error())
	}
	switch {
	case strings.Contains(message, "timeout"), strings.Contains(message, "timed out"), strings.Contains(message, "deadline exceeded"):
		return "连接超时，请检查网络、代理或镜像源后重试。"
	case strings.Contains(message, "unauthorized"), strings.Contains(message, "authentication"), strings.Contains(message, "denied"), strings.Contains(message, "401"), strings.Contains(message, "403"):
		return "仓库认证失败或无权限，请检查镜像名称和仓库凭证后重试。"
	case strings.Contains(message, "429"), strings.Contains(message, "rate limit"), strings.Contains(message, "toomanyrequests"):
		return "仓库请求受限，请稍后重试或配置可用的镜像源。"
	case strings.Contains(message, "manifest unknown"), strings.Contains(message, "name unknown"), strings.Contains(message, "not found"), strings.Contains(message, "404"):
		return "未找到该镜像标签，请核对仓库和标签，私有镜像请检查凭证。"
	case strings.Contains(message, "no such host"), strings.Contains(message, "dns"), strings.Contains(message, "lookup "):
		return "无法解析镜像仓库地址，请检查 DNS 和镜像源设置后重试。"
	case err == nil:
		return "仓库未返回可核验的镜像摘要，请检查镜像标签和镜像源后重试。"
	default:
		return "无法获取镜像摘要，请检查网络、代理、镜像源或仓库凭证后重试。"
	}
}

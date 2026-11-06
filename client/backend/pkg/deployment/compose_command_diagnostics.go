package deployment

// Public / Community shared: Controller and Agent use the same command diagnostics.
import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"

	"dockerpanel/backend/pkg/logging"
	"dockerpanel/backend/pkg/secrets"
)

const commandDiagnosticLimit = 8192
const commandLineLimit = 16 * 1024

var commandANSI = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
var commandQuotedSecret = regexp.MustCompile(`(?i)((?:["']?[a-z0-9_.-]*(?:password|passwd|pwd|secret|token|api[_-]?key|authorization|cookie|credential|private[_-]?key)[a-z0-9_.-]*["']?)\s*[:=]\s*)(?:"[^"\r\n]*"|'[^'\r\n]*')`)
var commandEnvAssignment = regexp.MustCompile(`\b([A-Z_][A-Z0-9_]*\s*=\s*)(?:"[^"\r\n]*"|'[^'\r\n]*'|[^\s,;]+)`)

func safeCommandDiagnostic(text string) string {
	text = commandANSI.ReplaceAllString(text, "")
	text = strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
	text = commandQuotedSecret.ReplaceAllString(text, "${1}"+secrets.RedactedValue)
	text = commandEnvAssignment.ReplaceAllString(text, "${1}"+secrets.RedactedValue)
	return strings.TrimSpace(logging.RedactText(secrets.RedactString(text)))
}

func boundedCommandTail(text string, limit int) string {
	if len(text) > limit {
		return "…" + strings.ToValidUTF8(text[len(text)-limit:], "")
	}
	return text
}

type composeCommandOutputError struct {
	message string
	cause   error
}

func (err *composeCommandOutputError) Error() string { return err.message }
func (err *composeCommandOutputError) Unwrap() error { return err.cause }

// ExecutionErrorDiagnostic is a presentation value, never an execution input.
// StructuredError deliberately has a generic public headline; task results need
// the underlying diagnostic as well, without exposing unbounded command output.
func ExecutionErrorDiagnostic(err error) string {
	if err == nil {
		return ""
	}
	var structured *StructuredError
	if errors.As(err, &structured) && structured.Unwrap() != nil {
		err = structured.Unwrap()
	}
	message := safeCommandDiagnostic(err.Error())
	if len(message) > commandDiagnosticLimit+2048 {
		return strings.ToValidUTF8(message[:512], "") + "\n…\n" + boundedCommandTail(message, commandDiagnosticLimit+1536)
	}
	return message
}

// VerificationFailureMessage presents observed container state rather than
// replacing every startup failure with the same public error code.
func VerificationFailureMessage(result VerificationResult, err error) string {
	lines := []string{"服务启动检查未通过，请查看异常容器"}
	for index, issue := range result.Issues {
		if index == 12 {
			lines = append(lines, fmt.Sprintf("另有 %d 项异常，请查看任务详情", len(result.Issues)-index))
			break
		}
		name := strings.TrimSpace(issue.Container)
		if name == "" {
			name = "部署项目"
		}
		reason := "未通过启动检查"
		switch issue.Code {
		case "container_not_running":
			state, _ := issue.Details["state"].(string)
			switch state {
			case "restarting":
				reason = "反复重启"
			case "exited":
				reason = "进程已退出"
			case "created":
				reason = "已创建但尚未运行"
			default:
				reason = "未运行"
			}
			if exit, exists := issue.Details["exitCode"]; exists {
				switch value := exit.(type) {
				case int:
					reason += fmt.Sprintf("（退出码 %d）", value)
				case float64:
					reason += fmt.Sprintf("（退出码 %.0f）", value)
				}
			}
			if issue.Details["reasonCode"] == "unexpected_service_completion" {
				reason += "；如为初始化任务，需在 Compose 中明确完成依赖"
			}
		case "container_health_starting":
			reason = "健康检查仍在启动阶段"
		case "container_unhealthy":
			reason = "健康检查未通过"
		case "container_health_unknown":
			reason = "健康状态无法识别"
		case "containers_not_found":
			reason = "未找到项目容器"
		case "container_predates_job":
			reason = "容器早于本次任务，尚未确认本次部署已生效"
		case "container_creation_unknown":
			reason = "无法确认容器创建时间"
		case "port_unreachable":
			reason = "服务端口不可达"
		}
		// A container such as supabase-auth is not an auth credential assignment.
		// Keep the separator distinct while retaining normal secret filtering.
		lines = append(lines, name+" · "+reason)
	}
	if len(result.Issues) == 0 && err != nil {
		lines = append(lines, ExecutionErrorDiagnostic(err))
	}
	return safeCommandDiagnostic(strings.Join(lines, "\n"))
}

// CommandOutputError keeps the real cause for cancellation/exit-code handling.
// Exit codes alone cannot distinguish a missing image from authentication or
// network failures, so the summary is derived only from actual diagnostics.
func CommandOutputError(err error, diagnostic string) error {
	if err == nil {
		return nil
	}
	diagnostic = boundedCommandTail(safeCommandDiagnostic(diagnostic), commandDiagnosticLimit+2048)
	headline := composeCommandFailureSummary(diagnostic)
	cause := safeCommandDiagnostic(err.Error())
	if len(cause) > 1024 {
		cause = strings.ToValidUTF8(cause[:512], "") + "…" + strings.ToValidUTF8(cause[len(cause)-512:], "")
	}
	message := headline + "：" + cause
	if diagnostic != "" {
		message += "\n" + diagnostic
	} else {
		message += "；命令未返回具体诊断，请查看目标设备的 Docker / Compose 日志。"
	}
	return &composeCommandOutputError{message: message, cause: err}
}

func composeCommandFailureSummary(diagnostic string) string {
	lower := strings.ToLower(diagnostic)
	has := func(values ...string) bool {
		for _, value := range values {
			if strings.Contains(lower, value) {
				return true
			}
		}
		return false
	}
	switch {
	case has("no matching manifest", "does not match the specified platform"):
		return "镜像不支持目标设备架构，请选择支持该架构的镜像"
	case has("manifest unknown", "manifest for ") && has("not found", "manifest unknown"):
		return "镜像或标签不存在，请检查镜像名称和标签"
	case has("pull access denied", "repository does not exist or may require"):
		return "镜像不可访问，请确认镜像存在且已配置私有仓库授权"
	case has("unauthorized", "authentication required", "incorrect username or password", "authorization failed"):
		return "镜像仓库认证失败，请检查仓库授权"
	case has("toomanyrequests", "too many requests", "pull rate limit"):
		return "镜像仓库请求受限，请稍后重试或配置仓库授权"
	case has("no such host", "temporary failure in name resolution"):
		return "镜像仓库域名解析失败，请检查目标设备的 DNS"
	case has("i/o timeout", "context deadline exceeded", "tls handshake timeout", "connection timed out", "client.timeout"):
		return "网络连接超时，请检查目标设备到镜像仓库的网络或代理"
	case has("x509:", "certificate verify failed", "server gave http response to https client"):
		return "TLS 证书校验失败或仓库协议不匹配，请检查仓库配置"
	case has("connection refused", "network is unreachable", "no route to host", "cannot connect to the docker daemon", "is the docker daemon running"):
		return "无法连接目标服务，请检查 Docker、镜像仓库或代理连接"
	case has("address already in use", "port is already allocated"):
		return "目标端口已被占用，请修改端口后重新检查"
	case has("no space left on device", "disk quota exceeded"):
		return "目标设备磁盘空间不足或配额已满，请释放空间后重试"
	case has("permission denied", "operation not permitted", "read-only file system"):
		return "目标设备访问权限不足或目录只读，请检查目录和 Docker 权限"
	case has("conflict.", "already in use by container", "already exists"):
		return "目标资源存在冲突，请检查同名容器、网络或数据卷"
	case has("invalid mount config", "mount path must be absolute", "bind source path does not exist"):
		return "挂载路径无效，请检查目标设备上的路径"
	case has("failed to solve", "failed to build", "executor failed"):
		return "镜像构建失败，请根据构建详情检查 Dockerfile 和依赖"
	default:
		return "命令执行失败"
	}
}

// Keep both a bounded tail and the last explicit failures: another service's
// progress must not push a useful error out of the final result.
type commandDiagnostics struct {
	tail, failures string
}

func (diagnostics *commandDiagnostics) append(line string) {
	diagnostics.tail = boundedCommandTail(diagnostics.tail+"\n"+line, commandDiagnosticLimit)
	if composeCommandFailureSummary(line) != "命令执行失败" || strings.Contains(strings.ToLower(line), "error") || strings.Contains(strings.ToLower(line), "failed") {
		diagnostics.failures = boundedCommandTail(diagnostics.failures+"\n"+line, 2048)
	}
}

func (diagnostics *commandDiagnostics) text() string {
	if diagnostics.failures != "" && !strings.Contains(diagnostics.tail, strings.TrimSpace(diagnostics.failures)) {
		return strings.TrimSpace(diagnostics.tail + "\n" + diagnostics.failures)
	}
	return strings.TrimSpace(diagnostics.tail)
}

// Discard oversized lines as a whole rather than exposing a partial credential.
// Continue draining so later failure lines still reach the result. os/exec owns
// the copy goroutines, retaining its cancellation and WaitDelay semantics.
type commandLineWriter struct {
	line       []byte
	discarding bool
	emit       func(string)
}

func (writer *commandLineWriter) Write(data []byte) (int, error) {
	size := len(data)
	for len(data) > 0 {
		end := bytes.IndexAny(data, "\r\n")
		chunk := data
		if end >= 0 {
			chunk = data[:end]
		}
		if !writer.discarding {
			if len(writer.line)+len(chunk) > commandLineLimit {
				writer.line, writer.discarding = nil, true
			} else {
				writer.line = append(writer.line, chunk...)
			}
		}
		if end < 0 {
			break
		}
		writer.flush()
		data = data[end+1:]
	}
	return size, nil
}

func (writer *commandLineWriter) flush() {
	if writer.discarding {
		writer.emit("[省略过长的命令输出行]")
	} else if len(writer.line) > 0 {
		writer.emit(string(writer.line))
	}
	writer.line, writer.discarding = writer.line[:0], false
}

func commandValueRedactor(command *exec.Cmd) func(string) string {
	var values []string
	for _, entry := range command.Environ() {
		key, value, _ := strings.Cut(entry, "=")
		if value != "" && secrets.IsSensitiveKey(key) {
			values = append(values, value)
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	return func(text string) string {
		for _, value := range values {
			text = strings.ReplaceAll(text, value, secrets.RedactedValue)
		}
		return safeCommandDiagnostic(text)
	}
}

// RunComposeStreamCommand preserves line streaming while returning a useful,
// bounded, redacted failure even when no log consumer is attached.
func RunComposeStreamCommand(command *exec.Cmd, onLine func(string)) error {
	var mu sync.Mutex
	var diagnostics commandDiagnostics
	redact := commandValueRedactor(command)
	emit := func(raw string) {
		line := redact(raw)
		if line == "" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		diagnostics.append(line)
		if onLine != nil {
			onLine(line)
		}
	}
	stdout, stderr := &commandLineWriter{emit: emit}, &commandLineWriter{emit: emit}
	command.Stdout, command.Stderr = stdout, stderr
	err := command.Run()
	stdout.flush()
	stderr.flush()
	if err == nil {
		return nil
	}
	return CommandOutputError(err, diagnostics.text())
}

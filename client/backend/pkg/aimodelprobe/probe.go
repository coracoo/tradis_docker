// Package aimodelprobe provides a bounded, harmless function-call diagnostic.
// Public Full/Community: it has no Harness, NAS or operating-system tools.
package aimodelprobe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"dockerpanel/backend/pkg/aihttp"
)

type Config struct {
	BaseURL, APIKey, Model, Protocol string
	MaxTokens                        int
}

type Stage struct {
	OK        bool   `json:"ok"`
	Verified  bool   `json:"verified"`
	Code      string `json:"code,omitempty"`
	Message   string `json:"message"`
	LatencyMs int64  `json:"latencyMs,omitempty"`
}

type Result struct {
	Format    Stage  `json:"format"`
	RoundTrip Stage  `json:"roundTrip"`
	Scope     string `json:"scope"`
}

// Definition shares the existing NAS tradis_probe contract. No model-returned
// name is dispatched: only its exact fixed argument shape can get a challenge.
func Definition() map[string]any {
	return map[string]any{"type": "function", "function": map[string]any{"name": "tradis_probe", "description": "Return a harmless fixed test token; no NAS or system actions.", "parameters": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"token"}, "properties": map[string]any{"token": map[string]any{"type": "string", "enum": []string{"TRADIS"}}}}}}
}

func CheckTools(ctx context.Context, client *aihttp.Client, config Config) Result {
	result := Result{Format: Stage{Code: "unverified", Message: "工具调用格式尚未验证"}, RoundTrip: Stage{Code: "unverified", Message: "工具往返尚未验证"}, Scope: "noop_function_roundtrip"}
	if client == nil {
		client = aihttp.New(aihttp.UtilityPolicy())
	}
	client = client.WithProtocol(config.Protocol)
	if config.MaxTokens < 1 || config.MaxTokens > 8192 {
		config.MaxTokens = 2048
	}
	messages := []any{map[string]string{"role": "user", "content": "Call tradis_probe with token TRADIS. After receiving its result, reply with only the exact challenge value from the tool result. Do not call any other function."}}
	payload := map[string]any{"model": config.Model, "messages": messages, "tools": []any{Definition()}, "max_tokens": config.MaxTokens, "stream": false}
	started := time.Now()
	first, err := client.ChatCompletions(ctx, config.BaseURL, config.APIKey, payload)
	if err != nil {
		result.Format = failedStage(err)
		return result
	}
	assistant, err := assistantMessage(first.Body)
	if err != nil {
		result.Format.Code = "invalid_tool_call"
		return result
	}
	calls, ok := assistant["tool_calls"].([]any)
	if !ok || len(calls) != 1 {
		result.Format.Code = "tool_call_not_observed"
		return result
	}
	call, ok := calls[0].(map[string]any)
	if !ok {
		result.Format.Code = "invalid_tool_call"
		return result
	}
	function, ok := call["function"].(map[string]any)
	id, idOK := call["id"].(string)
	if !ok || call["type"] != "function" || !idOK || id == "" || len(id) > 256 || strings.ContainsFunc(id, unicode.IsControl) || function["name"] != "tradis_probe" {
		result.Format.Code = "invalid_tool_call"
		return result
	}
	var arguments map[string]any
	encoded, ok := function["arguments"].(string)
	if !ok || json.Unmarshal([]byte(encoded), &arguments) != nil || len(arguments) != 1 || arguments["token"] != "TRADIS" {
		result.Format.Code = "invalid_tool_call"
		return result
	}
	result.Format = Stage{OK: true, Verified: true, Code: "observed_tool_format", Message: "已验证本次无操作函数的调用格式", LatencyMs: time.Since(started).Milliseconds()}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		result.RoundTrip.Code = "probe_unavailable"
		return result
	}
	challenge := hex.EncodeToString(nonce[:])
	toolBody, _ := json.Marshal(map[string]string{"challenge": challenge})
	messages = append(messages, assistant, map[string]string{"role": "tool", "tool_call_id": id, "name": "tradis_probe", "content": string(toolBody)})
	payload["messages"] = messages
	started = time.Now()
	second, err := client.ChatCompletions(ctx, config.BaseURL, config.APIKey, payload)
	if err != nil {
		result.RoundTrip = failedStage(err)
		return result
	}
	answer, err := assistantMessage(second.Body)
	content, _ := answer["content"].(string)
	more, _ := answer["tool_calls"].([]any)
	if err != nil || strings.TrimSpace(content) != challenge || len(more) != 0 {
		result.RoundTrip.Code = "tool_return_not_observed"
		return result
	}
	result.RoundTrip = Stage{OK: true, Verified: true, Code: "observed_noop_roundtrip", Message: "已验证本次无操作工具的结果回传", LatencyMs: time.Since(started).Milliseconds()}
	return result
}

func assistantMessage(body []byte) (map[string]any, error) {
	var response struct {
		Choices []struct {
			Message map[string]any `json:"message"`
		} `json:"choices"`
	}
	if len(body) > 4<<20 || json.Unmarshal(body, &response) != nil || len(response.Choices) != 1 || response.Choices[0].Message["role"] != "assistant" {
		return nil, errors.New("invalid assistant message")
	}
	return response.Choices[0].Message, nil
}

func failedStage(err error) Stage {
	code := "provider"
	var typed *aihttp.Error
	if errors.As(err, &typed) {
		code = string(typed.Kind)
	}
	return Stage{Code: code, Message: "本次工具能力检测未完成"}
}

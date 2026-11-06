package aimodelcatalog

const (
	deepseekSource = "https://api-docs.deepseek.com/api/list-models/"
	kimiSource     = "https://platform.kimi.com/docs/api/models-overview"
	minimaxSource  = "https://platform.minimax.io/docs/api-reference/text-chat-openai"
	claudeSource   = "https://platform.claude.com/docs/en/models/overview"
)

var catalog = []Entry{
	{ID: "deepseek-flash", Aliases: []string{"deepseek-v4-flash", "deepseek-v4-flash-vision-exp"}, Provider: "deepseek", Name: "DeepSeek V4.1 Flash", ContextWindow: 1048576, MaxOutputTokens: 393216, DefaultOutputTokens: 8192, SharedBudget: true,
		Source: deepseekSource, VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat, ProtocolOpenAIResponses, ProtocolAnthropicMessages},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "optional", ReasoningEfforts: []string{"low", "high", "max"}, Temperature: "non-thinking-only", TopP: "supported", ToolChoices: []string{"auto", "none"}}},
	{ID: "deepseek-v4-pro", Provider: "deepseek", Name: "DeepSeek V4 Pro", ContextWindow: 1048576, MaxOutputTokens: 393216, DefaultOutputTokens: 8192, SharedBudget: true,
		Source: deepseekSource, VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat, ProtocolOpenAIResponses, ProtocolAnthropicMessages},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "optional", ReasoningEfforts: []string{"low", "high", "max"}, Temperature: "non-thinking-only", TopP: "supported", ToolChoices: []string{"auto", "none"}}},
	{ID: "qwen3.8-max", Provider: "qwen", Name: "通义千问 3.8 Max", ContextWindow: 1000000, MaxInputTokens: 991808, MaxThinkingInputTokens: 983616, MaxThinkingTokens: 262144, MaxOutputTokens: 131072, DefaultOutputTokens: 8192, SharedBudget: true,
		Source: "https://www.alibabacloud.com/help/en/model-studio/qwen3-8-max", VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "optional", Temperature: "supported", TopP: "supported", ToolChoices: []string{"auto", "none"}}},
	{ID: "qwen3.8-flash", Provider: "qwen", Name: "通义千问 3.8 Flash", ContextWindow: 1000000, MaxInputTokens: 991808, MaxThinkingInputTokens: 983616, MaxThinkingTokens: 262144, MaxOutputTokens: 131072, DefaultOutputTokens: 8192, SharedBudget: true,
		Source: "https://www.alibabacloud.com/help/en/model-studio/qwen3-8-flash", VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "optional", Temperature: "supported", TopP: "supported", ToolChoices: []string{"auto", "none"}}},
	{ID: "kimi-k3", Provider: "kimi", Name: "Kimi K3", ContextWindow: 1048576, MaxOutputTokens: 1048576, DefaultOutputTokens: 16384, SharedBudget: true,
		Source: "https://platform.kimi.com/docs/guide/kimi-k3-quickstart", Sources: []string{"https://www.kimi.com/help/kimi-api/api-troubleshooting"}, VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat, ProtocolOpenAIResponses, ProtocolAnthropicMessages},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "required", ReasoningEfforts: []string{"low", "high", "max"}, Temperature: "fixed", TopP: "fixed", ToolChoices: []string{"auto", "none", "required"}}},
	{ID: "kimi-k2.6", Provider: "kimi", Name: "Kimi K2.6", ContextWindow: 262144, MaxOutputTokens: 262144, DefaultOutputTokens: 8192, SharedBudget: true,
		Source: kimiSource, Sources: []string{"https://www.kimi.com/help/kimi-api/api-troubleshooting"}, VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "optional", Temperature: "fixed", TopP: "fixed", ToolChoices: []string{"auto", "none"}}},
	{ID: "glm-5.3-flash", Provider: "glm", Name: "GLM 5.3 Flash", ContextWindowLabel: "1M", MaxOutputTokens: 131072, DefaultOutputTokens: 16384, SharedBudget: true,
		Source: "https://docs.z.ai/guides/vlm/glm-5.3-flash", Sources: []string{"https://docs.z.ai/api-reference/llm/chat-completion"}, VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "required", ReasoningEfforts: []string{"low", "high", "max"}, Temperature: "supported", TopP: "supported", ToolChoices: []string{"auto"}}},
	{ID: "glm-5.3", Provider: "glm", Name: "GLM 5.3", ContextWindowLabel: "1M", MaxOutputTokens: 131072, DefaultOutputTokens: 16384, SharedBudget: true,
		Source: "https://docs.z.ai/guides/llm/glm-5.3", Sources: []string{"https://docs.z.ai/api-reference/llm/chat-completion"}, VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat, ProtocolOpenAIResponses, ProtocolAnthropicMessages},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "required", ReasoningEfforts: []string{"low", "high", "max"}, Temperature: "supported", TopP: "supported", ToolChoices: []string{"auto"}}},
	{ID: "MiniMax-M3.1-Flash", Provider: "minimax", Name: "MiniMax M3.1 Flash", ContextWindow: 1000000, MaxOutputTokens: 524288, DefaultOutputTokens: 16384, SharedBudget: true,
		Source: minimaxSource, Sources: []string{"https://platform.minimax.io/docs/api-reference/text-openai-api"}, VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat, ProtocolOpenAIResponses, ProtocolAnthropicMessages},
		Capabilities:  Capabilities{ToolCalling: true, Thinking: "required", ReasoningEfforts: []string{"low", "medium", "high", "xhigh", "max"}, Temperature: "fixed", TopP: "fixed"},
		FieldEvidence: []FieldEvidence{{Fields: []string{"capabilities.temperature", "capabilities.topP"}, Source: minimaxSource, VerifiedAt: "2026-10-25"}}},
	{ID: "MiniMax-M3", Provider: "minimax", Name: "MiniMax M3", ContextWindow: 1000000, MaxOutputTokens: 524288, DefaultOutputTokens: 8192, SharedBudget: true,
		Source: minimaxSource, Sources: []string{"https://platform.minimax.io/docs/api-reference/text-openai-api"}, VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat, ProtocolOpenAIResponses, ProtocolAnthropicMessages},
		Capabilities:  Capabilities{ToolCalling: true, Thinking: "optional", Temperature: "fixed", TopP: "fixed"},
		FieldEvidence: []FieldEvidence{{Fields: []string{"capabilities.temperature", "capabilities.topP"}, Source: minimaxSource, VerifiedAt: "2026-10-25"}}},
	{ID: "gpt-6-astra", Provider: "openai", Name: "GPT-6 Astra", ContextWindow: 1050000, MaxOutputTokens: 128000, DefaultOutputTokens: 16384, SharedBudget: true,
		Source: "https://developers.openai.com/api/docs/models/gpt-6-astra", VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIResponses},
		Capabilities: Capabilities{ToolCalling: true, ToolProtocol: ProtocolOpenAIResponses, Thinking: "required", Temperature: "non-thinking-only", TopP: "non-thinking-only"}},
	{ID: "gpt-6.1-sol", Provider: "openai", Name: "GPT-6.1 Sol", ContextWindow: 1050000, MaxOutputTokens: 128000, DefaultOutputTokens: 8192, SharedBudget: true,
		Source: "https://developers.openai.com/api/docs/models/gpt-6.1-sol", VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIResponses, ProtocolOpenAIChat},
		Capabilities: Capabilities{ToolCalling: true, ToolProtocol: ProtocolOpenAIResponses, Thinking: "optional", Temperature: "non-thinking-only", TopP: "non-thinking-only"}},
	{ID: "gpt-6-luna", Provider: "openai", Name: "GPT-6 Luna", ContextWindow: 1050000, MaxOutputTokens: 128000, DefaultOutputTokens: 8192, SharedBudget: true,
		Source: "https://developers.openai.com/api/docs/models/gpt-6-luna", VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIResponses, ProtocolOpenAIChat},
		Capabilities: Capabilities{ToolCalling: true, ToolProtocol: ProtocolOpenAIResponses, Thinking: "optional", Temperature: "non-thinking-only", TopP: "non-thinking-only"}},
	{ID: "claude-opus-5-5", Provider: "anthropic", Name: "Claude Opus 5.5", ContextWindowLabel: "1M", MaxOutputTokensLabel: "128K", DefaultOutputTokens: 8192, SharedBudget: true,
		Source: claudeSource, VerifiedAt: VerifiedAt, Protocols: []string{ProtocolAnthropicMessages},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "unknown", Temperature: "unknown", TopP: "unknown"}},
	{ID: "claude-sonnet-5-5", Provider: "anthropic", Name: "Claude Sonnet 5.5", ContextWindowLabel: "1M", MaxOutputTokensLabel: "128K", DefaultOutputTokens: 8192, SharedBudget: true,
		Source: "https://platform.claude.com/docs/en/models/sonnet-5-5/overview", VerifiedAt: VerifiedAt, Protocols: []string{ProtocolAnthropicMessages},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "unknown", Temperature: "unknown", TopP: "unknown"}},
	{ID: "claude-haiku-5-5", Provider: "anthropic", Name: "Claude Haiku 5.5", ContextWindowLabel: "1M", MaxOutputTokensLabel: "128K", DefaultOutputTokens: 8192, SharedBudget: true,
		Source: claudeSource, VerifiedAt: VerifiedAt, Protocols: []string{ProtocolAnthropicMessages},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "unknown", Temperature: "unknown", TopP: "unknown"}},
	{ID: "gemini-3.8-flash", Provider: "google", Name: "Gemini 3.8 Flash", MaxInputTokens: 1048576, MaxOutputTokens: 65536, DefaultOutputTokens: 8192,
		Source: "https://ai.google.dev/gemini-api/docs/models/gemini-3.8-flash", VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "unknown", Temperature: "unknown", TopP: "unknown", NativeUnsupported: true}},
	{ID: "gemini-4-argon", Provider: "google", Name: "Gemini 4 Argon", ContextWindow: 1048576, MaxOutputTokens: 1048576, DefaultOutputTokens: 8192, SharedBudget: true,
		Source: "https://ai.google.dev/gemini-api/docs/latest-model", VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "unknown", Temperature: "unknown", TopP: "unknown", NativeUnsupported: true}},
	{ID: "gemini-3.5-flash-lite", Provider: "google", Name: "Gemini 3.5 Flash Lite", MaxInputTokens: 1048576, MaxOutputTokens: 65536, DefaultOutputTokens: 8192,
		Source: "https://ai.google.dev/gemini-api/docs/models/gemini-3.5-flash-lite", VerifiedAt: VerifiedAt, Protocols: []string{ProtocolOpenAIChat},
		Capabilities: Capabilities{ToolCalling: true, Thinking: "unknown", Temperature: "unknown", TopP: "unknown", NativeUnsupported: true}},
}

var presets = []Preset{
	newPreset("deepseek-chat", "DeepSeek 官方 · Chat", "deepseek", "https://api.deepseek.com", ProtocolOpenAIChat, "deepseek-flash", "deepseek-flash").
		withEvidence("2026-10-25", "https://api-docs.deepseek.com/", deepseekSource),
	newPreset("qwen-chat", "通义千问官方 · Chat", "qwen", "https://dashscope.aliyuncs.com/compatible-mode/v1", ProtocolOpenAIChat, "qwen3.8-max", "qwen3.8-flash").
		withEvidence("2026-10-25", "https://www.alibabacloud.com/help/en/model-studio/base-url"),
	newPreset("siliconflow-cn", "硅基流动 · 国内", "siliconflow", "https://api.siliconflow.cn/v1", ProtocolOpenAIChat, "", "").
		withEvidence("2026-10-26", "https://docs.siliconflow.cn/docs/api/chat-completions-post"),
	// An API endpoint example only: no installed model or deployment limits are assumed.
	newPreset("ollama", "Ollama", "ollama", "http://127.0.0.1:11434/v1", ProtocolOpenAIChat, "", "").
		withEvidence("2026-10-25", "https://docs.ollama.com/api/openai-compatibility", "https://docs.ollama.com/api/tags", "https://docs.ollama.com/api-reference/show-model-details", "https://docs.ollama.com/api/ps"),
	newPreset("kimi-chat", "Kimi 官方 · Chat", "kimi", "https://api.moonshot.cn/v1", ProtocolOpenAIChat, "kimi-k3", "kimi-k2.6").
		withEvidence("2026-10-25", "https://platform.kimi.com/docs/guide/kimi-k3-quickstart"),
	newPreset("glm-chat", "GLM 官方国际 API · Chat", "glm", "https://api.z.ai/api/paas/v4", ProtocolOpenAIChat, "glm-5.3-flash", "glm-5.3-flash").
		withEvidence("2026-10-25", "https://docs.z.ai/api-reference/llm/chat-completion"),
	newPreset("minimax-chat", "MiniMax 官方 · Chat", "minimax", "https://api.minimax.io/v1", ProtocolOpenAIChat, "MiniMax-M3.1-Flash", "MiniMax-M3").
		withEvidence("2026-10-25", "https://platform.minimax.io/docs/api-reference/text-openai-api"),
	newPreset("deepseek-responses", "DeepSeek 官方 · Responses", "deepseek", "https://api.deepseek.com", ProtocolOpenAIResponses, "deepseek-flash", "deepseek-flash").
		withEvidence("2026-10-25", "https://api-docs.deepseek.com/guides/responses_api/"),
	newPreset("deepseek-anthropic", "DeepSeek 官方 · Anthropic", "deepseek", "https://api.deepseek.com/anthropic/v1", ProtocolAnthropicMessages, "deepseek-flash", "deepseek-flash").
		withEvidence("2026-10-25", "https://api-docs.deepseek.com/guides/anthropic_api/"),
	newPreset("minimax-anthropic", "MiniMax 官方 · Anthropic", "minimax", "https://api.minimax.io/anthropic/v1", ProtocolAnthropicMessages, "MiniMax-M3.1-Flash", "MiniMax-M3").
		withEvidence("2026-10-25", "https://platform.minimax.io/docs/api-reference/text-anthropic-api"),
	newPreset("openai-responses", "OpenAI 官方 · Responses", "openai", "https://api.openai.com/v1", ProtocolOpenAIResponses, "gpt-6.1-sol", "gpt-6-luna").
		withEvidence(VerifiedAt, "https://platform.openai.com/docs/api-reference/responses"),
	newPreset("anthropic-messages", "Anthropic 官方 · Messages", "anthropic", "https://api.anthropic.com/v1", ProtocolAnthropicMessages, "claude-sonnet-5-5", "claude-haiku-5-5").
		withEvidence(VerifiedAt, "https://platform.claude.com/docs/en/api/messages"),
}

func newPreset(id, name, provider, baseURL, protocol, model, utilityModel string) Preset {
	preset := Preset{ID: id, Name: name, Provider: provider, BaseURL: baseURL, Protocol: protocol, Model: model, UtilityModel: utilityModel, MaxTokens: ResolveOutputTokens(model, 0, 0), Kind: "application-recommendation"}
	if provider == "ollama" || provider == "siliconflow" {
		preset.Kind = "api-endpoint-example"
		preset.RuntimeDiscoveryRequired = true
	}
	return preset
}

func (preset Preset) withEvidence(verifiedAt, source string, sources ...string) Preset {
	preset.Source = source
	preset.Sources = append([]string(nil), sources...)
	preset.VerifiedAt = verifiedAt
	return preset
}

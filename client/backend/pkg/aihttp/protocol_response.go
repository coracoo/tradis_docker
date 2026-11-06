package aihttp

import (
	"encoding/json"
	"strings"
)

func normalizeCompletion(body []byte, protocol, endpoint, model string) ([]byte, error) {
	response, err := objectValue(body)
	if err != nil {
		return nil, err
	}
	if protocol == protocolChat {
		return normalizeChatReasoning(body, response, endpoint, model)
	}
	message := rawObject{"role": raw("assistant"), "content": raw("")}
	var content, refusal strings.Builder
	calls := []json.RawMessage{}
	finish := "stop"
	if protocol == protocolResponses {
		if textField(response, "status") != "completed" {
			return nil, errProtocolContract
		}
		var output []rawObject
		if json.Unmarshal(response["output"], &output) != nil || output == nil {
			return nil, errProtocolContract
		}
		for _, item := range output {
			if status := textField(item, "status"); status != "" && status != "completed" {
				return nil, errProtocolContract
			}
			switch textField(item, "type") {
			case "message":
				var parts []rawObject
				if json.Unmarshal(item["content"], &parts) != nil {
					return nil, errProtocolContract
				}
				for _, part := range parts {
					switch textField(part, "type") {
					case "output_text":
						content.WriteString(textField(part, "text"))
					case "refusal":
						refusal.WriteString(textField(part, "refusal"))
					default:
						return nil, errProtocolContract
					}
				}
			case "function_call":
				id, name := textField(item, "call_id"), textField(item, "name")
				var arguments string
				if id == "" || name == "" || json.Unmarshal(item["arguments"], &arguments) != nil {
					return nil, errProtocolContract
				}
				calls = append(calls, raw(map[string]any{"id": id, "type": "function", "function": map[string]any{"name": name, "arguments": arguments}}))
			case "reasoning":
				// Retained verbatim in private state, never ordinary content.
			default:
				return nil, errProtocolContract
			}
		}
	} else {
		if textField(response, "type") != "message" || textField(response, "role") != "assistant" {
			return nil, errProtocolContract
		}
		var blocks []rawObject
		if json.Unmarshal(response["content"], &blocks) != nil || blocks == nil {
			return nil, errProtocolContract
		}
		for _, block := range blocks {
			switch textField(block, "type") {
			case "text":
				content.WriteString(textField(block, "text"))
			case "tool_use":
				id, name := textField(block, "id"), textField(block, "name")
				if id == "" || name == "" {
					return nil, errProtocolContract
				}
				if _, err := objectValue(block["input"]); err != nil {
					return nil, err
				}
				calls = append(calls, raw(map[string]any{"id": id, "type": "function", "function": map[string]any{"name": name, "arguments": string(block["input"])}}))
			case "thinking", "redacted_thinking":
				// Signed/redacted blocks are replay-only data.
			default:
				return nil, errProtocolContract
			}
		}
		if len(calls) > 0 && textField(response, "stop_reason") != "tool_use" {
			return nil, errProtocolContract
		}
		switch textField(response, "stop_reason") {
		case "end_turn", "stop_sequence":
		case "max_tokens":
			finish = "length"
		case "tool_use":
			if len(calls) == 0 {
				return nil, errProtocolContract
			}
		case "refusal":
			finish = "content_filter"
			refusal.WriteString(content.String())
		default:
			return nil, errProtocolContract
		}
	}
	message["content"] = raw(content.String())
	seenCalls := make(map[string]struct{}, len(calls))
	for _, value := range calls {
		call, err := objectValue(value)
		if err != nil {
			return nil, err
		}
		id := textField(call, "id")
		if _, duplicate := seenCalls[id]; duplicate {
			return nil, errProtocolContract
		}
		seenCalls[id] = struct{}{}
	}
	if len(calls) > 0 {
		message["tool_calls"] = raw(calls)
		if finish != "length" {
			finish = "tool_calls"
		}
	}
	if refusal.Len() > 0 {
		message["refusal"] = raw(refusal.String())
		finish = "content_filter"
	}
	message[ProviderStateKey] = makeProviderState(protocol, endpoint, model, body)
	result := rawObject{"choices": raw([]any{map[string]any{"index": 0, "message": message, "finish_reason": finish}})}
	for _, key := range []string{"id", "model", "created", "stop_sequence", "stop_reason", "stop_details"} {
		if value, ok := response[key]; ok {
			result[key] = value
		}
	}
	if usage, ok := response["usage"]; ok {
		normalized, err := normalizeProtocolUsage(usage, protocol)
		if err != nil {
			return nil, err
		}
		result["usage"] = normalized
	}
	return json.Marshal(result)
}

func normalizeProtocolUsage(usage json.RawMessage, protocol string) (json.RawMessage, error) {
	fields, err := objectValue(usage)
	if err != nil {
		return nil, err
	}
	copy := copyRawObject(fields)
	if protocol == protocolResponses {
		for source, target := range map[string]string{"input_tokens": "prompt_tokens", "output_tokens": "completion_tokens", "input_tokens_details": "prompt_tokens_details", "output_tokens_details": "completion_tokens_details"} {
			if value, ok := fields[source]; ok {
				copy[target] = value
			}
		}
	} else if value, ok := fields["output_tokens"]; ok {
		copy["completion_tokens"] = value
	}
	return raw(copy), nil
}

func normalizeChatReasoning(body []byte, response rawObject, endpoint, model string) ([]byte, error) {
	var choices []rawObject
	if json.Unmarshal(response["choices"], &choices) != nil {
		return body, nil
	}
	changed := false
	for _, choice := range choices {
		message, err := objectValue(choice["message"])
		if err != nil {
			continue
		}
		private := false
		for _, key := range []string{"reasoning_content", "reasoning", "reasoning_details"} {
			if value, ok := message[key]; ok && string(value) != "null" {
				private = true
			}
		}
		if !private {
			continue
		}
		original := raw(message)
		for _, key := range []string{"reasoning_content", "reasoning", "reasoning_details"} {
			delete(message, key)
		}
		message[ProviderStateKey] = makeProviderState(protocolChat, endpoint, model, original)
		choice["message"] = raw(message)
		changed = true
	}
	if !changed {
		return body, nil
	}
	response["choices"] = raw(choices)
	return json.Marshal(response)
}

package aihttp

import (
	"encoding/json"
	"errors"
	"strings"
)

func encodeNativeRequest(request rawObject, protocol, endpoint, model string) (rawObject, error) {
	messages, err := requestMessages(request)
	if err != nil {
		return nil, err
	}
	result := rawObject{}
	for _, key := range []string{"model", "temperature", "top_p", "stream"} {
		if value, ok := request[key]; ok {
			result[key] = value
		}
	}
	if value, ok := request["n"]; ok && string(value) != "1" {
		return nil, errors.New("AI protocol supports one response per request")
	}
	if protocol == protocolResponses {
		result["store"] = raw(false)
		for _, key := range []string{"reasoning", "include", "text", "metadata", "parallel_tool_calls"} {
			if value, ok := request[key]; ok {
				result[key] = value
			}
		}
		if effort, ok := request["reasoning_effort"]; ok {
			var value string
			if json.Unmarshal(effort, &value) != nil || value == "" {
				return nil, errProtocolContract
			}
			reasoning, _ := objectValue(result["reasoning"])
			if reasoning == nil {
				if _, exists := result["reasoning"]; exists {
					return nil, errProtocolContract
				}
				reasoning = rawObject{}
			}
			if previous, exists := reasoning["effort"]; exists && string(previous) != string(effort) {
				return nil, errors.New("conflicting AI reasoning effort controls")
			}
			reasoning["effort"] = effort
			result["reasoning"] = raw(reasoning)
		}
		if value, ok := request["max_tokens"]; ok {
			result["max_output_tokens"] = value
		}
		if value, ok := request["max_completion_tokens"]; ok {
			result["max_output_tokens"] = value
		}
		if value, ok := request["stop"]; ok && string(value) != "null" && string(value) != "[]" {
			return nil, errors.New("Responses protocol does not support Chat stop sequences")
		}
		input, err := responsesInput(messages, protocol, endpoint, model)
		if err != nil {
			return nil, err
		}
		result["input"] = raw(input)
	} else {
		if _, ok := request["reasoning_effort"]; ok {
			return nil, errors.New("Anthropic protocol requires native thinking controls")
		}
		result["max_tokens"] = request["max_tokens"]
		if value, ok := request["max_completion_tokens"]; ok {
			result["max_tokens"] = value
		}
		if len(result["max_tokens"]) == 0 {
			result["max_tokens"] = raw(1024)
		}
		for _, key := range []string{"thinking", "metadata", "top_k"} {
			if value, ok := request[key]; ok {
				result[key] = value
			}
		}
		if stop, ok := request["stop"]; ok {
			var one string
			if json.Unmarshal(stop, &one) == nil {
				stop = raw([]string{one})
			}
			result["stop_sequences"] = stop
		}
		turns, system, err := anthropicInput(messages, protocol, endpoint, model)
		if err != nil {
			return nil, err
		}
		result["messages"] = raw(turns)
		if len(system) > 0 {
			result["system"] = raw(system)
		}
	}
	if tools, ok := request["tools"]; ok {
		var definitions []rawObject
		if json.Unmarshal(tools, &definitions) != nil {
			return nil, errProtocolContract
		}
		converted := make([]rawObject, 0, len(definitions))
		for _, definition := range definitions {
			if textField(definition, "type") != "function" {
				return nil, errors.New("only local function tools are supported")
			}
			function, err := objectValue(definition["function"])
			if err != nil || textField(function, "name") == "" {
				return nil, errProtocolContract
			}
			item := copyRawObject(function)
			if protocol == protocolResponses {
				item["type"] = raw("function")
			} else {
				if p, ok := item["parameters"]; ok {
					item["input_schema"] = p
					delete(item, "parameters")
				} else {
					item["input_schema"] = raw(map[string]any{"type": "object", "properties": map[string]any{}})
				}
				delete(item, "strict")
			}
			converted = append(converted, item)
		}
		result["tools"] = raw(converted)
	}
	if choice, ok := request["tool_choice"]; ok {
		converted, err := nativeToolChoice(choice, protocol)
		if err != nil {
			return nil, err
		}
		result["tool_choice"] = converted
	}
	if value, ok := request["parallel_tool_calls"]; ok && protocol == protocolAnthropic {
		var parallel bool
		if json.Unmarshal(value, &parallel) != nil {
			return nil, errProtocolContract
		}
		choice, _ := objectValue(result["tool_choice"])
		if choice == nil {
			choice = rawObject{"type": raw("auto")}
		}
		choice["disable_parallel_tool_use"] = raw(!parallel)
		result["tool_choice"] = raw(choice)
	}
	return result, nil
}

func nativeToolChoice(choice json.RawMessage, protocol string) (json.RawMessage, error) {
	var mode string
	if json.Unmarshal(choice, &mode) == nil {
		if mode != "auto" && mode != "none" && mode != "required" {
			return nil, errProtocolContract
		}
		if protocol == protocolResponses {
			return choice, nil
		}
		if mode == "required" {
			mode = "any"
		}
		return raw(map[string]string{"type": mode}), nil
	}
	value, err := objectValue(choice)
	if err != nil || textField(value, "type") != "function" {
		return nil, errProtocolContract
	}
	function, err := objectValue(value["function"])
	if err != nil {
		return nil, err
	}
	if textField(function, "name") == "" {
		return nil, errProtocolContract
	}
	kind := "function"
	if protocol == protocolAnthropic {
		kind = "tool"
	}
	return raw(map[string]string{"type": kind, "name": textField(function, "name")}), nil
}

func responsesInput(messages []rawObject, protocol, endpoint, model string) ([]json.RawMessage, error) {
	items := make([]json.RawMessage, 0, len(messages))
	for _, message := range messages {
		role := textField(message, "role")
		if state, ok := message[ProviderStateKey]; ok {
			if role != "assistant" {
				return nil, errProviderState
			}
			original, err := readProviderState(state, protocol, endpoint, model)
			if err != nil {
				return nil, err
			}
			var output []json.RawMessage
			if json.Unmarshal(original["output"], &output) != nil || output == nil {
				return nil, errProviderState
			}
			items = append(items, output...)
			continue
		}
		if role == "tool" {
			id := textField(message, "tool_call_id")
			if id == "" {
				return nil, errProtocolContract
			}
			items = append(items, raw(rawObject{"type": raw("function_call_output"), "call_id": raw(id), "output": message["content"]}))
			continue
		}
		if role != "system" && role != "developer" && role != "user" && role != "assistant" {
			return nil, errProtocolContract
		}
		content, err := nativeContent(message["content"], protocol, role)
		if err != nil {
			return nil, err
		}
		if len(content) > 0 {
			items = append(items, raw(map[string]any{"type": "message", "role": role, "content": content}))
		}
		if calls, ok := message["tool_calls"]; ok {
			var list []rawObject
			if json.Unmarshal(calls, &list) != nil {
				return nil, errProtocolContract
			}
			for _, call := range list {
				fn, err := objectValue(call["function"])
				if err != nil {
					return nil, err
				}
				items = append(items, raw(rawObject{"type": raw("function_call"), "call_id": call["id"], "name": fn["name"], "arguments": fn["arguments"]}))
			}
		}
	}
	return items, nil
}

func anthropicInput(messages []rawObject, protocol, endpoint, model string) ([]rawObject, []json.RawMessage, error) {
	turns := make([]rawObject, 0, len(messages))
	system := []json.RawMessage{}
	appendTurn := func(role string, blocks []json.RawMessage) {
		if len(turns) > 0 && textField(turns[len(turns)-1], "role") == role {
			var previous []json.RawMessage
			_ = json.Unmarshal(turns[len(turns)-1]["content"], &previous)
			turns[len(turns)-1]["content"] = raw(append(previous, blocks...))
			return
		}
		turns = append(turns, rawObject{"role": raw(role), "content": raw(blocks)})
	}
	for _, message := range messages {
		role := textField(message, "role")
		if state, ok := message[ProviderStateKey]; ok {
			if role != "assistant" {
				return nil, nil, errProviderState
			}
			original, err := readProviderState(state, protocol, endpoint, model)
			if err != nil {
				return nil, nil, err
			}
			var blocks []json.RawMessage
			if json.Unmarshal(original["content"], &blocks) != nil || blocks == nil {
				return nil, nil, errProviderState
			}
			appendTurn(role, blocks)
			continue
		}
		blocks, err := nativeContent(message["content"], protocol, role)
		if err != nil {
			return nil, nil, err
		}
		if role == "system" || role == "developer" {
			system = append(system, blocks...)
			continue
		}
		if role == "tool" {
			id := textField(message, "tool_call_id")
			if id == "" {
				return nil, nil, errProtocolContract
			}
			appendTurn("user", []json.RawMessage{raw(map[string]any{"type": "tool_result", "tool_use_id": id, "content": blocks})})
			continue
		}
		if role != "user" && role != "assistant" {
			return nil, nil, errProtocolContract
		}
		if calls, ok := message["tool_calls"]; ok {
			var list []rawObject
			if json.Unmarshal(calls, &list) != nil {
				return nil, nil, errProtocolContract
			}
			for _, call := range list {
				fn, err := objectValue(call["function"])
				if err != nil {
					return nil, nil, err
				}
				var arguments string
				if json.Unmarshal(fn["arguments"], &arguments) != nil {
					return nil, nil, errProtocolContract
				}
				input, err := objectValue([]byte(arguments))
				if err != nil {
					return nil, nil, err
				}
				blocks = append(blocks, raw(rawObject{"type": raw("tool_use"), "id": call["id"], "name": fn["name"], "input": raw(input)}))
			}
		}
		appendTurn(role, blocks)
	}
	return turns, system, nil
}

func nativeContent(content json.RawMessage, protocol, role string) ([]json.RawMessage, error) {
	blocks := []json.RawMessage{}
	if len(content) == 0 || string(content) == "null" {
		return blocks, nil
	}
	var text string
	if json.Unmarshal(content, &text) == nil {
		if text == "" {
			return blocks, nil
		}
		kind := "text"
		if protocol == protocolResponses {
			kind = "input_text"
			if role == "assistant" {
				kind = "output_text"
			}
		}
		return []json.RawMessage{raw(map[string]string{"type": kind, "text": text})}, nil
	}
	var parts []rawObject
	if json.Unmarshal(content, &parts) != nil {
		return nil, errProtocolContract
	}
	for _, part := range parts {
		kind := textField(part, "type")
		switch kind {
		case "text", "input_text", "output_text":
			copy := copyRawObject(part)
			kind = "text"
			if protocol == protocolResponses {
				kind = "input_text"
				if role == "assistant" {
					kind = "output_text"
				}
			}
			copy["type"] = raw(kind)
			blocks = append(blocks, raw(copy))
		case "image_url":
			image, err := objectValue(part["image_url"])
			if err != nil {
				return nil, err
			}
			address := textField(image, "url")
			if protocol == protocolResponses {
				item := rawObject{"type": raw("input_image"), "image_url": raw(address)}
				if detail, ok := image["detail"]; ok {
					item["detail"] = detail
				}
				blocks = append(blocks, raw(item))
			} else {
				source := map[string]string{"type": "url", "url": address}
				if strings.HasPrefix(address, "data:") {
					metadata, data, ok := strings.Cut(strings.TrimPrefix(address, "data:"), ",")
					if !ok || !strings.HasSuffix(metadata, ";base64") {
						return nil, errProtocolContract
					}
					source = map[string]string{"type": "base64", "media_type": strings.TrimSuffix(metadata, ";base64"), "data": data}
				}
				blocks = append(blocks, raw(map[string]any{"type": "image", "source": source}))
			}
		case "input_image", "input_file":
			if protocol != protocolResponses {
				return nil, errProtocolContract
			}
			blocks = append(blocks, raw(part))
		case "image", "document":
			if protocol != protocolAnthropic {
				return nil, errProtocolContract
			}
			blocks = append(blocks, raw(part))
		default:
			return nil, errors.New("unsupported AI content block")
		}
	}
	return blocks, nil
}

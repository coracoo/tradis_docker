package aihttp

import "encoding/json"

type anthropicStreamState struct {
	message rawObject
	blocks  map[int]rawObject
	partial map[int]string
	closed  map[int]bool
}

func (state *anthropicStreamState) observe(event rawObject) (json.RawMessage, string, error) {
	kind := textField(event, "type")
	if kind == "ping" {
		return nil, "", nil
	}
	if kind == "message_start" {
		if state.message != nil {
			return nil, "", errProtocolContract
		}
		message, err := objectValue(event["message"])
		if err != nil {
			return nil, "", err
		}
		state.message = message
		return nil, "", nil
	}
	if state.message == nil {
		return nil, "", errProtocolContract
	}
	var index int
	if kind == "content_block_start" || kind == "content_block_delta" || kind == "content_block_stop" {
		if json.Unmarshal(event["index"], &index) != nil || index < 0 {
			return nil, "", errProtocolContract
		}
	}
	switch kind {
	case "content_block_start":
		if state.blocks[index] != nil {
			return nil, "", errProtocolContract
		}
		block, err := objectValue(event["content_block"])
		if err != nil {
			return nil, "", err
		}
		state.blocks[index] = block
		if textField(block, "type") == "text" {
			return nil, textField(block, "text"), nil
		}
	case "content_block_delta":
		block := state.blocks[index]
		if block == nil || state.closed[index] {
			return nil, "", errProtocolContract
		}
		delta, err := objectValue(event["delta"])
		if err != nil {
			return nil, "", err
		}
		field := ""
		switch textField(delta, "type") {
		case "text_delta":
			if textField(block, "type") != "text" {
				return nil, "", errProtocolContract
			}
			field = "text"
		case "thinking_delta":
			if textField(block, "type") != "thinking" {
				return nil, "", errProtocolContract
			}
			field = "thinking"
		case "signature_delta":
			if textField(block, "type") != "thinking" {
				return nil, "", errProtocolContract
			}
			field = "signature"
		case "input_json_delta":
			if textField(block, "type") != "tool_use" {
				return nil, "", errProtocolContract
			}
			state.partial[index] += textField(delta, "partial_json")
		case "citations_delta":
			var citations []json.RawMessage
			_ = json.Unmarshal(block["citations"], &citations)
			block["citations"] = raw(append(citations, delta["citation"]))
		default:
			return nil, "", errProtocolContract
		}
		if field != "" {
			text := textField(delta, field)
			block[field] = raw(textField(block, field) + text)
			if field == "text" {
				return nil, text, nil
			}
		}
	case "content_block_stop":
		block := state.blocks[index]
		if block == nil || state.closed[index] {
			return nil, "", errProtocolContract
		}
		if textField(block, "type") == "tool_use" && state.partial[index] != "" {
			input := json.RawMessage(state.partial[index])
			if _, err := objectValue(input); err != nil {
				return nil, "", err
			}
			block["input"] = input
		}
		state.closed[index] = true
	case "message_delta":
		delta, err := objectValue(event["delta"])
		if err != nil {
			return nil, "", err
		}
		for key, value := range delta {
			state.message[key] = value
		}
		if update, ok := event["usage"]; ok {
			usage, err := objectValue(update)
			if err != nil {
				return nil, "", err
			}
			previous, _ := objectValue(state.message["usage"])
			if previous == nil {
				previous = rawObject{}
			}
			for key, value := range usage {
				previous[key] = value
			}
			state.message["usage"] = raw(previous)
		}
	case "message_stop":
		blocks := make([]json.RawMessage, len(state.blocks))
		for i := range blocks {
			if state.blocks[i] == nil || !state.closed[i] {
				return nil, "", errProtocolContract
			}
			blocks[i] = raw(state.blocks[i])
		}
		state.message["content"] = raw(blocks)
		return raw(state.message), "", nil
	}
	return nil, "", nil
}

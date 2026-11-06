package aihttp

import (
	"bufio"
	"encoding/json"
	"io"
	"sort"
	"strings"
)

// Chat stays byte-compatible unless a provider emits private reasoning. Only
// that separate field is moved into the connection-bound replay state.
func translateChatStream(source io.Reader, writer io.Writer, endpoint, model string) error {
	scanner := bufio.NewScanner(source)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	message := rawObject{"role": raw("assistant")}
	calls := map[int]rawObject{}
	private, finished := false, false
	var content strings.Builder
	emitState := func() error {
		if !private {
			return nil
		}
		message["content"] = raw(content.String())
		if len(calls) > 0 {
			indices := make([]int, 0, len(calls))
			for i := range calls {
				indices = append(indices, i)
			}
			sort.Ints(indices)
			ordered := make([]rawObject, 0, len(calls))
			for _, i := range indices {
				ordered = append(ordered, calls[i])
			}
			message["tool_calls"] = raw(ordered)
		}
		state := makeProviderState(protocolChat, endpoint, model, raw(message))
		return emitChatFrame(writer, rawObject{ProviderStateKey: state}, "", nil)
	}
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "[DONE]" {
				if err := emitState(); err != nil {
					return err
				}
				_, err := io.WriteString(writer, line+"\n\n")
				return err
			}
			frame, err := objectValue([]byte(data))
			if err == nil {
				var choices []rawObject
				if json.Unmarshal(frame["choices"], &choices) == nil && len(choices) > 0 {
					choice := choices[0]
					if finish := textField(choice, "finish_reason"); finish != "" {
						finished = true
					}
					delta, _ := objectValue(choice["delta"])
					changed := false
					for _, key := range []string{"reasoning_content", "reasoning", "reasoning_details"} {
						if value, ok := delta[key]; ok && string(value) != "null" {
							var text string
							if json.Unmarshal(value, &text) == nil {
								message[key] = raw(textField(message, key) + text)
							} else {
								var list []json.RawMessage
								if json.Unmarshal(value, &list) == nil {
									var previous []json.RawMessage
									_ = json.Unmarshal(message[key], &previous)
									message[key] = raw(append(previous, list...))
								} else {
									message[key] = value
								}
							}
							private, changed = true, true
							delete(delta, key)
						}
					}
					content.WriteString(textField(delta, "content"))
					var fragments []rawObject
					if json.Unmarshal(delta["tool_calls"], &fragments) == nil {
						for _, fragment := range fragments {
							var index int
							_ = json.Unmarshal(fragment["index"], &index)
							call := calls[index]
							if call == nil {
								call = rawObject{"type": raw("function")}
								calls[index] = call
							}
							if id := textField(fragment, "id"); id != "" {
								call["id"] = raw(id)
							}
							fn, _ := objectValue(call["function"])
							if fn == nil {
								fn = rawObject{}
							}
							part, _ := objectValue(fragment["function"])
							for _, key := range []string{"name", "arguments"} {
								fn[key] = raw(textField(fn, key) + textField(part, key))
							}
							call["function"] = raw(fn)
						}
					}
					if changed {
						choice["delta"] = raw(delta)
						frame["choices"] = raw(choices)
						line = "data: " + string(raw(frame))
					}
				}
			}
		}
		if _, err := io.WriteString(writer, line+"\n"); err != nil {
			return err
		}
	}
	if scanner.Err() != nil {
		return errProtocolContract
	}
	if private {
		if !finished {
			return io.ErrUnexpectedEOF
		}
		return emitState()
	}
	return nil
}

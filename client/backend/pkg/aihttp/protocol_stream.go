package aihttp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
)

type protocolStreamBody struct {
	*io.PipeReader
	upstream io.Closer
	cancel   context.CancelFunc
	once     sync.Once
}

func (body *protocolStreamBody) Close() error {
	body.once.Do(func() { body.cancel(); _ = body.upstream.Close() })
	return body.PipeReader.Close()
}

func translateCompletionStream(response *http.Response, protocol, endpoint, model string, cancel context.CancelFunc) *http.Response {
	reader, writer := io.Pipe()
	upstream := response.Body
	copy := *response
	copy.Header = response.Header.Clone()
	copy.ContentLength = -1
	copy.Header.Del("Content-Length")
	copy.Body = &protocolStreamBody{PipeReader: reader, upstream: upstream, cancel: cancel}
	sse := strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream")
	go func() {
		defer upstream.Close()
		defer cancel()
		var err error
		if !sse {
			var body []byte
			body, err = io.ReadAll(io.LimitReader(upstream, 4*1024*1024+1))
			if len(body) > 4*1024*1024 {
				err = errProtocolContract
			}
			if err == nil {
				body, err = normalizeCompletion(body, protocol, endpoint, model)
			}
			if err == nil {
				_, err = writer.Write(body)
			}
		} else if protocol == protocolChat {
			err = translateChatStream(upstream, writer, endpoint, model)
		} else {
			err = translateNativeStream(upstream, writer, protocol, endpoint, model)
		}
		if err != nil {
			_ = writer.CloseWithError(errProtocolContract)
		} else {
			_ = writer.Close()
		}
	}()
	return &copy
}

func emitChatFrame(writer io.Writer, delta rawObject, finish string, usage json.RawMessage) error {
	choice := rawObject{"index": raw(0), "delta": raw(delta)}
	if finish != "" {
		choice["finish_reason"] = raw(finish)
	}
	frame := rawObject{"choices": raw([]rawObject{choice})}
	if len(usage) > 0 {
		frame["usage"] = usage
	}
	_, err := io.WriteString(writer, "data: "+string(raw(frame))+"\n\n")
	return err
}

func emitNativeCompletion(writer io.Writer, body []byte, emitted string) error {
	response, err := objectValue(body)
	if err != nil {
		return err
	}
	var choices []rawObject
	if json.Unmarshal(response["choices"], &choices) != nil || len(choices) != 1 {
		return errProtocolContract
	}
	message, err := objectValue(choices[0]["message"])
	if err != nil {
		return err
	}
	text := textField(message, "content")
	if !strings.HasPrefix(text, emitted) {
		return errProtocolContract
	}
	if remainder := strings.TrimPrefix(text, emitted); remainder != "" {
		if err := emitChatFrame(writer, rawObject{"content": raw(remainder)}, "", nil); err != nil {
			return err
		}
	}
	delta := rawObject{}
	for _, key := range []string{ProviderStateKey, "refusal"} {
		if value, ok := message[key]; ok {
			if key == "refusal" && text != "" && textField(message, key) == text {
				continue
			}
			delta[key] = value
		}
	}
	if value, ok := message["tool_calls"]; ok {
		var calls []rawObject
		if json.Unmarshal(value, &calls) != nil {
			return errProtocolContract
		}
		for index, call := range calls {
			call["index"] = raw(index)
		}
		delta["tool_calls"] = raw(calls)
	}
	if err := emitChatFrame(writer, delta, textField(choices[0], "finish_reason"), response["usage"]); err != nil {
		return err
	}
	_, err = io.WriteString(writer, "data: [DONE]\n\n")
	return err
}

func translateNativeStream(source io.Reader, writer io.Writer, protocol, endpoint, model string) error {
	var emitted strings.Builder
	anthropic := anthropicStreamState{blocks: map[int]rawObject{}, partial: map[int]string{}, closed: map[int]bool{}}
	process := func(data string) (bool, error) {
		if data == "" {
			return false, nil
		}
		event, err := objectValue([]byte(data))
		if err != nil {
			return false, err
		}
		kind := textField(event, "type")
		if kind == "error" || kind == "response.failed" || kind == "response.incomplete" {
			return false, errProtocolContract
		}
		var final json.RawMessage
		if protocol == protocolResponses {
			switch kind {
			case "response.output_text.delta":
				text := textField(event, "delta")
				emitted.WriteString(text)
				if err := emitChatFrame(writer, rawObject{"content": raw(text)}, "", nil); err != nil {
					return false, err
				}
			case "response.completed":
				final = event["response"]
			}
		} else {
			var text string
			final, text, err = anthropic.observe(event)
			if err != nil {
				return false, err
			}
			if text != "" {
				emitted.WriteString(text)
				if err := emitChatFrame(writer, rawObject{"content": raw(text)}, "", nil); err != nil {
					return false, err
				}
			}
		}
		if len(final) > 0 {
			canonical, err := normalizeCompletion(final, protocol, endpoint, model)
			if err != nil {
				return false, err
			}
			return true, emitNativeCompletion(writer, canonical, emitted.String())
		}
		return false, nil
	}
	scanner := bufio.NewScanner(source)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var lines []string
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if len(lines) > 0 {
				done, err := process(strings.Join(lines, "\n"))
				if err != nil {
					return err
				}
				if done {
					return nil
				}
				lines = nil
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			lines = append(lines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if scanner.Err() != nil {
		return errProtocolContract
	}
	if len(lines) > 0 {
		done, err := process(strings.Join(lines, "\n"))
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	return io.ErrUnexpectedEOF
}

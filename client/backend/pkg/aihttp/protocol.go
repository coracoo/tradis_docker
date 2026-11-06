package aihttp

// Public: protocol translation shared by Free AI and the private Agent adapter.
import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"dockerpanel/backend/pkg/aimodelcatalog"
)

const ProviderStateKey = "tradis_provider_state"
const protocolChat = "openai-chat"
const protocolResponses = "openai-responses"
const protocolAnthropic = "anthropic-messages"
const anthropicVersion = "2023-06-01"

var errProtocolContract = errors.New("AI protocol response is invalid or incomplete")
var errProviderState = errors.New("AI provider state does not match this connection")

type rawObject = map[string]json.RawMessage

// WithProtocol returns a copy; transports, timeouts and connection pools remain shared.
// An invalid selection is rejected by the next request, never replaced by Chat.
func (c *Client) WithProtocol(protocol string) *Client {
	copy := *c
	copy.protocol = strings.TrimSpace(protocol)
	return &copy
}

// EncodeCompletionPayload measures precisely the deterministic JSON used by
// ChatCompletions/OpenChatCompletions, without sending a request.
func (c *Client) EncodeCompletionPayload(baseURL string, payload any) ([]byte, error) {
	_, body, _, err := c.prepareCompletion(baseURL, payload)
	if err != nil {
		return nil, &Error{Kind: ErrorInvalidRequest, Cause: err}
	}
	return body, nil
}

func selectedProtocol(value string) (string, error) {
	if value == "" {
		return protocolChat, nil
	}
	switch value {
	case protocolChat, protocolResponses, protocolAnthropic:
		return value, nil
	}
	return "", errors.New("unsupported AI protocol")
}

func CompletionURL(baseURL, protocol string) (string, error) {
	protocol, err := selectedProtocol(strings.TrimSpace(protocol))
	if err != nil {
		return "", err
	}
	suffix := "/chat/completions"
	if protocol == protocolResponses {
		suffix = "/responses"
	}
	if protocol == protocolAnthropic {
		suffix = "/messages"
	}
	return protocolURL(baseURL, suffix)
}

func protocolURL(baseURL, suffix string) (string, error) {
	baseURL, err := normalizeBaseURL(baseURL)
	if err != nil {
		return "", err
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(parsed.Path, "/")
	for _, known := range []string{"/chat/completions", "/responses", "/messages"} {
		if strings.HasSuffix(strings.ToLower(path), known) {
			path = path[:len(path)-len(known)]
			break
		}
	}
	parsed.Path = path + suffix
	return parsed.String(), nil
}

func (c *Client) authenticate(req *http.Request, apiKey string) {
	if c.protocol == protocolAnthropic {
		req.Header.Set("anthropic-version", anthropicVersion)
		if strings.TrimSpace(apiKey) != "" {
			req.Header.Set("x-api-key", strings.TrimSpace(apiKey))
		}
		return
	}
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}
}

// Go strips only selected headers on redirects; x-api-key also needs an
// explicit origin boundary, including scheme and effective port.
func sameOriginAIRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("AI redirect limit exceeded")
	}
	if len(via) == 0 {
		return nil
	}
	origin := func(value *url.URL) string {
		if value.User != nil {
			return ""
		}
		port := value.Port()
		if port == "" {
			switch strings.ToLower(value.Scheme) {
			case "https":
				port = "443"
			case "http":
				port = "80"
			}
		}
		return strings.ToLower(value.Scheme) + "\x00" + strings.ToLower(value.Hostname()) + "\x00" + port
	}
	if origin(request.URL) == "" || origin(request.URL) != origin(via[0].URL) {
		return http.ErrUseLastResponse
	}
	return nil
}

func raw(value any) json.RawMessage { data, _ := json.Marshal(value); return data }
func textField(object rawObject, key string) string {
	var value string
	_ = json.Unmarshal(object[key], &value)
	return value
}
func objectValue(data json.RawMessage) (rawObject, error) {
	var v rawObject
	if json.Unmarshal(data, &v) != nil || v == nil {
		return nil, errProtocolContract
	}
	return v, nil
}
func copyRawObject(value rawObject) rawObject {
	copy := make(rawObject, len(value))
	for k, v := range value {
		copy[k] = v
	}
	return copy
}

type providerState struct {
	Version  int             `json:"version"`
	Protocol string          `json:"protocol"`
	Binding  string          `json:"binding"`
	Body     json.RawMessage `json:"body"`
}

func stateBinding(protocol, endpoint, model string) string {
	digest := sha256.Sum256([]byte(protocol + "\x00" + endpoint + "\x00" + model))
	return hex.EncodeToString(digest[:])
}
func makeProviderState(protocol, endpoint, model string, body json.RawMessage) json.RawMessage {
	return raw(providerState{1, protocol, stateBinding(protocol, endpoint, model), body})
}
func readProviderState(state json.RawMessage, protocol, endpoint, model string) (rawObject, error) {
	var value providerState
	if json.Unmarshal(state, &value) != nil || value.Version != 1 || value.Protocol != protocol || value.Binding != stateBinding(protocol, endpoint, model) {
		return nil, errProviderState
	}
	object, err := objectValue(value.Body)
	if err != nil {
		return nil, errProviderState
	}
	return object, nil
}

func (c *Client) prepareCompletion(baseURL string, payload any) (string, []byte, string, error) {
	protocol, err := selectedProtocol(c.protocol)
	if err != nil {
		return "", nil, "", err
	}
	endpoint, err := CompletionURL(baseURL, protocol)
	if err != nil {
		return "", nil, "", err
	}
	body, err := preparedPayloadJSON(payload)
	if err != nil {
		return "", nil, "", errors.New("cannot encode AI request")
	}
	if protocol == protocolChat && !strings.Contains(string(body), `"`+ProviderStateKey+`"`) {
		var legacy rawObject
		_ = json.Unmarshal(body, &legacy)
		return endpoint, body, textField(legacy, "model"), nil
	}
	request, err := objectValue(body)
	if err != nil {
		return "", nil, "", errors.New("AI request must be an object")
	}
	model := textField(request, "model")
	if protocol == protocolChat {
		// Preserve the exact canonical JSON when there is no private state to replay.
		messages, err := requestMessages(request)
		if err != nil {
			return "", nil, "", err
		}
		for _, message := range messages {
			if state, ok := message[ProviderStateKey]; ok {
				if textField(message, "role") != "assistant" {
					return "", nil, "", errProviderState
				}
				original, err := readProviderState(state, protocol, endpoint, model)
				if err != nil {
					return "", nil, "", err
				}
				for _, key := range []string{"reasoning_content", "reasoning", "reasoning_details"} {
					if value, ok := original[key]; ok {
						message[key] = value
					}
				}
				delete(message, ProviderStateKey)
			}
		}
		request["messages"] = raw(messages)
	} else {
		if model == "" {
			return "", nil, "", errors.New("AI model is required")
		}
		request, err = encodeNativeRequest(request, protocol, endpoint, model)
		if err != nil {
			return "", nil, "", err
		}
	}
	body, err = json.Marshal(request)
	return endpoint, body, model, err
}

func preparedPayloadJSON(payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var object map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if decoder.Decode(&object) != nil || object == nil {
		return body, nil
	}
	model, _ := object["model"].(string)
	if _, known := aimodelcatalog.Lookup(model); !known {
		return body, nil
	}
	return json.Marshal(aimodelcatalog.PrepareChatPayload(object))
}

func requestMessages(request rawObject) ([]rawObject, error) {
	var messages []rawObject
	if json.Unmarshal(request["messages"], &messages) != nil || messages == nil {
		return nil, errors.New("AI messages are required")
	}
	for _, message := range messages {
		if message == nil {
			return nil, errProtocolContract
		}
	}
	return messages, nil
}

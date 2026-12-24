package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type ProviderConfig struct {
	BaseURL            string
	ProxyURL           string // only for AI requests, empty falls back to the proxy environment variables
	APIKey             string
	Model              string
	TimeoutSeconds     int
	DefaultTemperature float64
	DefaultMaxTokens   int
	MaxInputBytes      int
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// ToolCalls are set by the model, ToolCallID links the result of one of them
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	// ReasoningContent has to be sent back together with the tool calls, some models refuse to go on without it
	ReasoningContent string `json:"reasoning_content,omitempty"`
}

type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
	// ExtraContent belongs to the provider and has to be sent back unchanged
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool is something the model can ask the server to do
type Tool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
}

// requestError is an answer of the AI service other than success
type requestError struct {
	StatusCode int
	message    string
}

func (e *requestError) Error() string { return e.message }

type CompletionOptions struct {
	Temperature *float64 `json:"temperature,omitempty"`
	MaxTokens   int      `json:"maxTokens,omitempty"`
	Tools       []Tool   `json:"-"`
	ToolChoice  string   `json:"-"` // auto or none, only used with Tools
}

type Provider interface {
	CompleteText(ctx context.Context, cfg ProviderConfig, messages []Message, options CompletionOptions) (string, error)
}

type OpenAICompatibleProvider struct{}

func (OpenAICompatibleProvider) CompleteText(
	ctx context.Context,
	cfg ProviderConfig,
	messages []Message,
	options CompletionOptions,
) (string, error) {
	message, err := OpenAICompatibleProvider{}.Chat(ctx, cfg, messages, options)
	return message.Content, err
}

// Chat returns the whole message of the model, which can be a request to run tools
func (OpenAICompatibleProvider) Chat(
	ctx context.Context,
	cfg ProviderConfig,
	messages []Message,
	options CompletionOptions,
) (Message, error) {
	if strings.TrimSpace(cfg.APIKey) == "" || strings.TrimSpace(cfg.Model) == "" {
		return Message{}, fmt.Errorf("ai provider config is incomplete")
	}
	if len(messages) == 0 {
		return Message{}, fmt.Errorf("ai provider messages are empty")
	}

	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com"
	}
	timeoutSeconds := cfg.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 5
	}
	temperature := cfg.DefaultTemperature
	if options.Temperature != nil {
		temperature = *options.Temperature
	}
	maxTokens := cfg.DefaultMaxTokens
	if options.MaxTokens > 0 {
		maxTokens = options.MaxTokens
	}

	reqBody := map[string]interface{}{
		"model":       cfg.Model,
		"messages":    messages,
		"temperature": temperature,
	}
	if maxTokens > 0 {
		reqBody["max_tokens"] = maxTokens
	}
	if len(options.Tools) > 0 {
		tools := make([]map[string]interface{}, 0, len(options.Tools))
		for _, tool := range options.Tools {
			tools = append(tools, map[string]interface{}{"type": "function", "function": tool})
		}
		reqBody["tools"], reqBody["tool_choice"] = tools, options.ToolChoice
	}

	data, err := json.Marshal(reqBody)
	if err != nil {
		return Message{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/chat/completions", bytes.NewReader(data))
	if err != nil {
		return Message{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+cfg.APIKey)

	client, err := newHTTPClient(cfg.ProxyURL, timeoutSeconds)
	if err != nil {
		return Message{}, err
	}
	resp, err := client.Do(request)
	if err != nil {
		return Message{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		bodyText := strings.TrimSpace(string(rawBody))
		failure := &requestError{StatusCode: resp.StatusCode, message: "ai request failed: " + resp.Status}
		if bodyText != "" {
			failure.message += ": " + bodyText
		}
		return Message{}, failure
	}

	var payload struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return Message{}, err
	}
	if len(payload.Choices) == 0 {
		return Message{}, fmt.Errorf("ai response is empty")
	}
	message := payload.Choices[0].Message
	message.Role, message.Content = "assistant", strings.TrimSpace(message.Content)
	return message, nil
}

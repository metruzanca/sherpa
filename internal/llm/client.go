// Package llm provides small OpenRouter chat and embedding clients.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/charmbracelet/log"
)

const defaultBaseURL = "https://openrouter.ai/api/v1"

// maxRetryTokens is the largest completion budget a truncation retry may use.
const maxRetryTokens = 12000

// truncationError reports a completion that stopped at the token limit and
// returned no content, so a retry with the same budget cannot succeed.
type truncationError struct {
	FinishReason string
}

func (e *truncationError) Error() string {
	return fmt.Sprintf("openrouter returned an empty response (finish_reason=%s)", e.FinishReason)
}

// Image references an image the model can see.
type Image struct {
	Label  string
	URL    string
	Detail string
}

// Message is one OpenAI-compatible chat message.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	Images     []Image    `json:"-"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// contentPart is one piece of a multimodal user message.
type contentPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *imageURLPart `json:"image_url,omitempty"`
}

type imageURLPart struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

// MarshalJSON sends null content for an assistant message that only contains
// tool calls. Some providers reject an empty string there. When images are
// attached, content becomes the multimodal part array the model expects.
func (m Message) MarshalJSON() ([]byte, error) {
	type wireMessage struct {
		Role       string     `json:"role"`
		Content    any        `json:"content"`
		ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
		ToolCallID string     `json:"tool_call_id,omitempty"`
	}
	wire := wireMessage{
		Role:       m.Role,
		Content:    m.Content,
		ToolCalls:  m.ToolCalls,
		ToolCallID: m.ToolCallID,
	}
	if len(m.Images) > 0 {
		parts := make([]contentPart, 0, len(m.Images)*2+1)
		if strings.TrimSpace(m.Content) != "" {
			parts = append(parts, contentPart{Type: "text", Text: m.Content})
		}
		for _, image := range m.Images {
			if strings.TrimSpace(image.URL) == "" {
				continue
			}
			label := strings.TrimSpace(image.Label)
			if label == "" {
				label = "image"
			}
			parts = append(parts, contentPart{Type: "text", Text: label})
			parts = append(parts, contentPart{Type: "image_url", ImageURL: &imageURLPart{
				URL:    image.URL,
				Detail: strings.TrimSpace(image.Detail),
			}})
		}
		wire.Content = parts
	} else if len(m.ToolCalls) > 0 && strings.TrimSpace(m.Content) == "" {
		wire.Content = nil
	}
	return json.Marshal(wire)
}

// ToolCall is a function call requested by the model.
type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

// ToolCallFunction carries the function name and JSON arguments.
type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool is a function tool offered to the model.
type Tool struct {
	Type     string        `json:"type"`
	Function *ToolFunction `json:"function,omitempty"`
}

// ToolFunction is the function schema inside a Tool.
type ToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// Usage reports token usage.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ChatClient calls OpenRouter's chat completions endpoint.
type ChatClient struct {
	APIKey          string
	AppName         string
	AppURL          string
	Model           string
	BaseURL         string
	MaxTokens       int
	Temperature     *float64
	ReasoningEffort string
	RetryDelay      time.Duration
	HTTPClient      *http.Client
}

type chatRequest struct {
	Model       string           `json:"model"`
	Messages    []Message        `json:"messages"`
	MaxTokens   int              `json:"max_tokens,omitempty"`
	Temperature *float64         `json:"temperature,omitempty"`
	Tools       []Tool           `json:"tools,omitempty"`
	ToolChoice  string           `json:"tool_choice,omitempty"`
	Reasoning   *reasoningConfig `json:"reasoning,omitempty"`
}

type reasoningConfig struct {
	Effort string `json:"effort,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content   string     `json:"content"`
			Reasoning string     `json:"reasoning"`
			ToolCalls []ToolCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage Usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Code    any    `json:"code"`
	} `json:"error"`
}

// Chat sends a conversation and returns the assistant message.
func (c *ChatClient) Chat(ctx context.Context, system string, messages []Message, tools []Tool) (Message, Usage, error) {
	return c.ChatLimit(ctx, system, messages, tools, c.MaxTokens)
}

// ChatLimit sends a conversation with a per-request completion budget.
func (c *ChatClient) ChatLimit(ctx context.Context, system string, messages []Message, tools []Tool, maxTokens int) (Message, Usage, error) {
	if maxTokens <= 0 {
		maxTokens = c.MaxTokens
	}
	if strings.TrimSpace(c.Model) == "" {
		return Message{}, Usage{}, errors.New("openrouter model is empty")
	}
	if len(messages) == 0 {
		return Message{}, Usage{}, errors.New("no messages to send")
	}
	if resolveAPIKey(ctx, c.APIKey) == "" {
		return Message{}, Usage{}, errors.New("openrouter API key is empty")
	}

	if system = strings.TrimSpace(system); system != "" {
		messages = append([]Message{{Role: "system", Content: system}}, messages...)
	}

	request := chatRequest{
		Model:       c.Model,
		Messages:    messages,
		MaxTokens:   maxTokens,
		Temperature: c.Temperature,
		Tools:       tools,
	}
	if len(tools) > 0 {
		request.ToolChoice = "auto"
	}
	if effort := strings.TrimSpace(c.ReasoningEffort); effort != "" {
		request.Reasoning = &reasoningConfig{Effort: effort}
	}

	body, err := json.Marshal(request)
	if err != nil {
		return Message{}, Usage{}, fmt.Errorf("cannot encode request: %w", err)
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			var apiErr *APIError
			fields := []any{"attempt", attempt + 1, "err", lastErr}
			if errors.As(lastErr, &apiErr) {
				fields = append(fields, "status", apiErr.StatusCode)
			}
			fields = append(fields, "max_tokens", request.MaxTokens)
			log.Warn("openrouter retry", fields...)
			delay := c.RetryDelay
			if delay <= 0 {
				delay = 750 * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return Message{}, Usage{}, ctx.Err()
			case <-time.After(delay):
			}
		}
		message, usage, retry, err := c.do(ctx, body)
		if err == nil {
			return message, usage, nil
		}
		lastErr = err

		// A completion that stopped at the token limit with no content cannot
		// improve while the budget stays the same. Give the retry more room.
		var truncated *truncationError
		if errors.As(err, &truncated) && request.MaxTokens > 0 {
			next := request.MaxTokens * 2
			if next > maxRetryTokens {
				next = maxRetryTokens
			}
			if next > request.MaxTokens {
				request.MaxTokens = next
				if body, err = json.Marshal(request); err != nil {
					return Message{}, Usage{}, fmt.Errorf("cannot encode request: %w", err)
				}
				continue
			}
		}
		if !retry {
			break
		}
	}
	return Message{}, Usage{}, lastErr
}

func (c *ChatClient) do(ctx context.Context, body []byte) (Message, Usage, bool, error) {
	baseURL := strings.TrimRight(c.BaseURL, "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Message{}, Usage{}, false, fmt.Errorf("cannot create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+resolveAPIKey(ctx, c.APIKey))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HTTP-Referer", c.AppURL)
	req.Header.Set("X-Title", c.AppName)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return Message{}, Usage{}, true, fmt.Errorf("openrouter request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Message{}, Usage{}, true, fmt.Errorf("cannot read openrouter response: %w", err)
	}

	if resp.StatusCode >= http.StatusBadRequest {
		retry := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError
		var apiErr chatResponse
		if json.Unmarshal(data, &apiErr) == nil && apiErr.Error != nil {
			return Message{}, Usage{}, retry, &APIError{StatusCode: resp.StatusCode, Message: apiErr.Error.Message}
		}
		return Message{}, Usage{}, retry, &APIError{StatusCode: resp.StatusCode, Message: truncate(string(data), 300)}
	}

	var parsed chatResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return Message{}, Usage{}, true, fmt.Errorf("cannot decode openrouter response: %w", err)
	}
	if parsed.Error != nil {
		return Message{}, parsed.Usage, false, &APIError{StatusCode: resp.StatusCode, Message: parsed.Error.Message}
	}
	if len(parsed.Choices) == 0 {
		return Message{}, parsed.Usage, true, errors.New("openrouter returned no choices")
	}

	choice := parsed.Choices[0]
	message := Message{
		Role:      "assistant",
		Content:   strings.TrimSpace(choice.Message.Content),
		ToolCalls: choice.Message.ToolCalls,
	}
	if message.Content == "" && len(message.ToolCalls) == 0 {
		if choice.FinishReason == "length" {
			return Message{}, parsed.Usage, true, &truncationError{FinishReason: choice.FinishReason}
		}
		return Message{}, parsed.Usage, true, fmt.Errorf(
			"openrouter returned an empty response (finish_reason=%s)", choice.FinishReason,
		)
	}
	return message, parsed.Usage, false, nil
}

func (c *ChatClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

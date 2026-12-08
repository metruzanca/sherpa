package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMessageMarshalsTextOnly(t *testing.T) {
	data, err := json.Marshal(Message{Role: "user", Content: "hello"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if got := string(data); !strings.Contains(got, `"content":"hello"`) || strings.Contains(got, "image_url") {
		t.Fatalf("unexpected text message: %s", got)
	}
}

func TestMessageMarshalsImages(t *testing.T) {
	data, err := json.Marshal(Message{
		Role:    "user",
		Content: "what do you think?",
		Images: []Image{{
			Label:  "Current message image: build.png",
			URL:    "https://cdn.discordapp.com/build.png",
			Detail: "auto",
		}},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var wire struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL struct {
				URL    string `json:"url"`
				Detail string `json:"detail"`
			} `json:"image_url"`
		} `json:"content"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(wire.Content) != 3 {
		t.Fatalf("expected text, label, image parts, got %d", len(wire.Content))
	}
	if wire.Content[0].Text != "what do you think?" {
		t.Fatalf("unexpected text part: %#v", wire.Content[0])
	}
	if wire.Content[1].Text != "Current message image: build.png" {
		t.Fatalf("unexpected label part: %#v", wire.Content[1])
	}
	if wire.Content[2].ImageURL.URL != "https://cdn.discordapp.com/build.png" {
		t.Fatalf("unexpected image url: %#v", wire.Content[2])
	}
	if wire.Content[2].ImageURL.Detail != "auto" {
		t.Fatalf("unexpected detail: %#v", wire.Content[2])
	}
}

func TestMessageToolCallKeepsNullContent(t *testing.T) {
	data, err := json.Marshal(Message{Role: "assistant", ToolCalls: []ToolCall{{ID: "1"}}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), `"content":null`) {
		t.Fatalf("expected null content: %s", data)
	}
}

func TestChatLimitRaisesBudgetOnTruncation(t *testing.T) {
	var budgets []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			MaxTokens int `json:"max_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
		}
		budgets = append(budgets, request.MaxTokens)
		w.Header().Set("Content-Type", "application/json")
		if len(budgets) == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""},"finish_reason":"length"}],"usage":{"completion_tokens":1000}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()

	client := &ChatClient{
		APIKey:     "test",
		Model:      "test",
		BaseURL:    server.URL,
		MaxTokens:  4000,
		RetryDelay: time.Millisecond,
	}
	message, _, err := client.Chat(context.Background(), "system", []Message{{Role: "user", Content: "hi"}}, nil)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if message.Content != "ok" {
		t.Fatalf("unexpected content: %q", message.Content)
	}
	if len(budgets) != 2 || budgets[0] != 4000 || budgets[1] != 8000 {
		t.Fatalf("unexpected budgets: %v", budgets)
	}
}

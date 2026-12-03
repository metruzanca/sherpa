package llm

import (
	"encoding/json"
	"strings"
	"testing"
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

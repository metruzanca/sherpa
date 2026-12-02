package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestChatUsesContextAPIKey(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message":       map[string]any{"content": "ok"},
				"finish_reason": "stop",
			}},
		})
	}))
	defer server.Close()

	client := &ChatClient{
		APIKey:  "sk-or-v1-base",
		Model:   "test-model",
		BaseURL: server.URL,
	}
	if _, _, err := client.Chat(context.Background(), "", []Message{{Role: "user", Content: "hi"}}, nil); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer sk-or-v1-base" {
		t.Fatalf("expected base key, got %q", gotAuth)
	}

	ctx := WithAPIKey(context.Background(), "sk-or-v1-guild")
	if _, _, err := client.Chat(ctx, "", []Message{{Role: "user", Content: "hi"}}, nil); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer sk-or-v1-guild" {
		t.Fatalf("expected guild key, got %q", gotAuth)
	}
}

func TestChatRequiresAKey(t *testing.T) {
	client := &ChatClient{Model: "test-model"}
	if _, _, err := client.Chat(context.Background(), "", []Message{{Role: "user", Content: "hi"}}, nil); err == nil {
		t.Fatal("expected an error when both keys are empty")
	}
}

func TestEmbeddingUsesContextAPIKey(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{
				"embedding": []float32{1, 2, 3},
				"index":     0,
			}},
		})
	}))
	defer server.Close()

	client := &EmbeddingClient{
		APIKey:    "sk-or-v1-base",
		ModelName: "test-embedding",
		BaseURL:   server.URL,
		Dimension: 3,
	}
	ctx := WithAPIKey(context.Background(), "sk-or-v1-guild")
	if _, err := client.Embed(ctx, []string{"hello"}); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer sk-or-v1-guild" {
		t.Fatalf("expected guild key, got %q", gotAuth)
	}
}

func TestChatKeyRejection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"message": "invalid key"},
		})
	}))
	defer server.Close()

	client := &ChatClient{APIKey: "sk-or-v1-bad", Model: "test-model", BaseURL: server.URL}
	_, _, err := client.Chat(context.Background(), "", []Message{{Role: "user", Content: "hi"}}, nil)
	if !IsKeyError(err) {
		t.Fatalf("expected a key error, got %v", err)
	}
}

func TestIsKeyError(t *testing.T) {
	keyStatuses := []int{http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden}
	for _, status := range keyStatuses {
		if !IsKeyError(&APIError{StatusCode: status}) {
			t.Fatalf("status %d should be a key error", status)
		}
		if !IsKeyError(fmt.Errorf("wrapped: %w", &APIError{StatusCode: status})) {
			t.Fatalf("wrapped status %d should be a key error", status)
		}
	}
	if IsKeyError(&APIError{StatusCode: http.StatusTooManyRequests}) {
		t.Fatal("429 should not be a key error")
	}
	if IsKeyError(&APIError{StatusCode: http.StatusInternalServerError}) {
		t.Fatal("500 should not be a key error")
	}
	if IsKeyError(errors.New("plain error")) {
		t.Fatal("plain error should not be a key error")
	}
}

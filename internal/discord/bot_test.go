package discord

import (
	"strings"
	"testing"
	"time"
)

func TestChunkText(t *testing.T) {
	text := strings.Repeat("This is a long answer about damage scaling. ", 120)
	chunks := chunkText(text, 100)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	for _, chunk := range chunks {
		if len([]rune(chunk)) > 100 {
			t.Fatalf("chunk too large: %d", len([]rune(chunk)))
		}
	}
}

func TestCleanPrompt(t *testing.T) {
	got := cleanPrompt("<@123> what does <@!123> Serration do?", "123")
	if got != "what does  Serration do?" {
		t.Fatalf("unexpected prompt %q", got)
	}
}

func TestMentionsBot(t *testing.T) {
	if !mentionsBot("hey <@123>", "123") {
		t.Fatal("expected mention to match")
	}
	if !mentionsBot("hey <@!123>", "123") {
		t.Fatal("expected nickname mention to match")
	}
	if mentionsBot("hey <@456>", "123") {
		t.Fatal("unexpected mention match")
	}
}

func TestRateLimiter(t *testing.T) {
	limiter := newRateLimiter(time.Hour)
	if !limiter.Allow("user") {
		t.Fatal("first request should pass")
	}
	if limiter.Allow("user") {
		t.Fatal("second request should be limited")
	}
	if !limiter.Allow("other") {
		t.Fatal("different user should pass")
	}
}

package discord

import (
	"context"
	"errors"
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

type fakeAuthorizer struct {
	key string
	ok  bool
	err error
}

func (f fakeAuthorizer) GuildKey(_ context.Context, _ string) (string, bool, error) {
	return f.key, f.ok, f.err
}

func TestGuildKey(t *testing.T) {
	bot := &Bot{Access: fakeAuthorizer{key: " sk-or-v1-guild ", ok: true}}
	key, ok, err := bot.guildKey(context.Background(), "123456789012345678")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || key != "sk-or-v1-guild" {
		t.Fatalf("unexpected key %q ok=%t", key, ok)
	}

	bot = &Bot{Access: fakeAuthorizer{key: "sk-or-v1-guild", ok: false}}
	if _, ok, err := bot.guildKey(context.Background(), "123456789012345678"); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("expected a missing guild to be denied")
	}

	bot = &Bot{Access: fakeAuthorizer{key: " ", ok: true}}
	if _, ok, err := bot.guildKey(context.Background(), "123456789012345678"); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("expected an empty key to be denied")
	}

	bot = &Bot{Access: fakeAuthorizer{err: errors.New("db down")}}
	if _, ok, err := bot.guildKey(context.Background(), "123456789012345678"); err == nil || ok {
		t.Fatal("expected the lookup error to propagate")
	}

	bot = &Bot{Access: fakeAuthorizer{key: "sk-or-v1-guild", ok: true}}
	if _, ok, err := bot.guildKey(context.Background(), ""); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("expected an empty guild id to be denied")
	}
}

func TestDenialMessages(t *testing.T) {
	bot := &Bot{Config: Config{AccessContact: "helper"}}
	denial := bot.denialMessage()
	if !strings.Contains(denial, "isn't authorized") || !strings.Contains(denial, "helper") {
		t.Fatalf("unexpected denial message %q", denial)
	}
	if strings.Contains(strings.ToLower(denial), "key") {
		t.Fatalf("denial message must not mention a key: %q", denial)
	}

	keyError := bot.keyErrorMessage()
	if !strings.Contains(keyError, "isn't working") || !strings.Contains(keyError, "helper") {
		t.Fatalf("unexpected key error message %q", keyError)
	}
}

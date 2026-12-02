package discord

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/metruzanca/sherpa/internal/kb"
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
	access kb.GuildAccess
	ok     bool
	err    error
}

func (f fakeAuthorizer) GuildAccess(_ context.Context, _ string) (kb.GuildAccess, bool, error) {
	return f.access, f.ok, f.err
}

func TestGuildAccess(t *testing.T) {
	bot := &Bot{Access: fakeAuthorizer{access: kb.GuildAccess{APIKey: " sk-or-v1-guild "}, ok: true}}
	access, ok, err := bot.guildAccess(context.Background(), "123456789012345678")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || access.APIKey != "sk-or-v1-guild" {
		t.Fatalf("unexpected access %+v ok=%t", access, ok)
	}

	bot = &Bot{Access: fakeAuthorizer{access: kb.GuildAccess{APIKey: "sk-or-v1-guild"}}}
	if _, ok, err := bot.guildAccess(context.Background(), "123456789012345678"); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("expected a missing guild to be denied")
	}

	bot = &Bot{Access: fakeAuthorizer{access: kb.GuildAccess{APIKey: " "}, ok: true}}
	if _, ok, err := bot.guildAccess(context.Background(), "123456789012345678"); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("expected an empty key to be denied")
	}

	bot = &Bot{Access: fakeAuthorizer{err: errors.New("db down")}}
	if _, ok, err := bot.guildAccess(context.Background(), "123456789012345678"); err == nil || ok {
		t.Fatal("expected the lookup error to propagate")
	}

	bot = &Bot{Access: fakeAuthorizer{access: kb.GuildAccess{APIKey: "sk-or-v1-guild"}, ok: true}}
	if _, ok, err := bot.guildAccess(context.Background(), ""); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("expected an empty guild id to be denied")
	}
}

func TestHasAnyRole(t *testing.T) {
	if !hasAnyRole([]string{"a", "b"}, []string{"c", "b"}) {
		t.Fatal("expected a role match")
	}
	if hasAnyRole([]string{"a"}, []string{"b"}) {
		t.Fatal("unexpected role match")
	}
	if hasAnyRole(nil, []string{"a"}) {
		t.Fatal("an empty allowlist must not match")
	}
	if hasAnyRole([]string{"a"}, nil) {
		t.Fatal("a member with no roles must not match")
	}
}

func TestHasAdministrator(t *testing.T) {
	guild := &discordgo.Guild{
		ID:      "guild",
		OwnerID: "owner",
		Roles: []*discordgo.Role{
			{ID: "guild", Permissions: discordgo.PermissionSendMessages},
			{ID: "admin", Permissions: discordgo.PermissionAdministrator},
		},
	}
	if !hasAdministrator(guild, []string{"admin"}) {
		t.Fatal("expected the admin role to pass")
	}
	if hasAdministrator(guild, nil) {
		t.Fatal("a member with no roles must not pass")
	}
	if hasAdministrator(&discordgo.Guild{
		ID: "guild",
		Roles: []*discordgo.Role{
			{ID: "guild", Permissions: discordgo.PermissionSendMessages},
		},
	}, nil) {
		t.Fatal("unexpected administrator match")
	}
}

func TestMemberAllowedByRole(t *testing.T) {
	bot := &Bot{}
	member := &discordgo.Member{Roles: []string{"role-a"}}
	allowed, err := bot.memberAllowed("guild", "user", member, []string{"role-a"})
	if err != nil {
		t.Fatal(err)
	}
	if !allowed {
		t.Fatal("expected the role to grant access")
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

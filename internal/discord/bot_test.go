package discord

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/metruzanca/sherpa/internal/kb"
)

const (
	testGuildID = "123456789012345678"
	testUserID  = "423456789012345678"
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

func TestSuppressLinkPreviews(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "masked link",
			in:   "Serration adds [base damage](https://wiki.warframe.com/w/Serration).",
			want: "Serration adds [base damage](<https://wiki.warframe.com/w/Serration>).",
		},
		{
			name: "link with parentheses",
			in:   "[Vinquibus](https://wiki.warframe.com/w/Vinquibus_(Primary)) leads.",
			want: "[Vinquibus](<https://wiki.warframe.com/w/Vinquibus_(Primary)>) leads.",
		},
		{
			name: "multiple links",
			in:   "[A](https://wiki.warframe.com/w/A) and [B](https://wiki.warframe.com/w/B)",
			want: "[A](<https://wiki.warframe.com/w/A>) and [B](<https://wiki.warframe.com/w/B>)",
		},
		{
			name: "already suppressed",
			in:   "[Serration](<https://wiki.warframe.com/w/Serration>)",
			want: "[Serration](<https://wiki.warframe.com/w/Serration>)",
		},
		{
			name: "no links",
			in:   "No links here.",
			want: "No links here.",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := suppressLinkPreviews(test.in); got != test.want {
				t.Fatalf("suppressLinkPreviews(%q) = %q, want %q", test.in, got, test.want)
			}
		})
	}
}

func TestNormalizeChatLinks(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "suppressed link",
			in:   "[Vinquibus](<https://wiki.warframe.com/w/Vinquibus_(Primary)>)",
			want: "[Vinquibus](https://wiki.warframe.com/w/Vinquibus_(Primary))",
		},
		{
			name: "plain link",
			in:   "[Serration](https://wiki.warframe.com/w/Serration)",
			want: "[Serration](https://wiki.warframe.com/w/Serration)",
		},
		{
			name: "no link",
			in:   "No links here.",
			want: "No links here.",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := normalizeChatLinks(test.in); got != test.want {
				t.Fatalf("normalizeChatLinks(%q) = %q, want %q", test.in, got, test.want)
			}
		})
	}
}

func TestReplyTextNormalizesChatLinks(t *testing.T) {
	message := &discordgo.Message{Content: "[Serration](<https://wiki.warframe.com/w/Serration>)"}
	want := "[Serration](https://wiki.warframe.com/w/Serration)"
	if got := replyText(message); got != want {
		t.Fatalf("replyText() = %q, want %q", got, want)
	}
}

func TestReplyChainFollowsReferencesOldestFirst(t *testing.T) {
	botID := "bot"
	start := &discordgo.Message{
		ID:        "3",
		ChannelID: "chan",
		Author:    &discordgo.User{ID: botID, Username: "sherpa"},
		MessageReference: &discordgo.MessageReference{
			MessageID: "2",
			ChannelID: "chan",
		},
	}
	messages := map[string]*discordgo.Message{
		"2": {
			ID:        "2",
			ChannelID: "chan",
			Content:   "and on shotguns?",
			Author:    &discordgo.User{ID: "user", Username: "tester"},
			MessageReference: &discordgo.MessageReference{
				MessageID: "1",
				ChannelID: "chan",
			},
		},
		"1": {
			ID:        "1",
			ChannelID: "chan",
			Content:   "what does Serration do?",
			Author:    &discordgo.User{ID: "user", Username: "tester"},
		},
	}
	fetch := func(channelID, messageID string) (*discordgo.Message, error) {
		message, ok := messages[messageID]
		if !ok {
			return nil, errors.New("not found")
		}
		return message, nil
	}

	chain := replyChain(start, "4", 6, fetch)
	if len(chain) != 2 || chain[0].ID != "1" || chain[1].ID != "2" {
		t.Fatalf("unexpected chain order: %+v", chain)
	}
	turns := replyTurns(chain, botID)
	if len(turns) != 2 {
		t.Fatalf("expected 2 turns, got %d", len(turns))
	}
	if turns[0].Content != "what does Serration do?" || turns[0].Role != "user" {
		t.Fatalf("unexpected first turn: %+v", turns[0])
	}
	if turns[1].Content != "and on shotguns?" || turns[1].Role != "user" {
		t.Fatalf("unexpected second turn: %+v", turns[1])
	}
}

func TestReplyChainIncludesAssistantTurns(t *testing.T) {
	botID := "bot"
	start := &discordgo.Message{
		ID:        "4",
		ChannelID: "chan",
		MessageReference: &discordgo.MessageReference{
			MessageID: "3",
			ChannelID: "chan",
		},
	}
	messages := map[string]*discordgo.Message{
		"3": {
			ID:        "3",
			ChannelID: "chan",
			Content:   "Serration adds base damage.",
			Author:    &discordgo.User{ID: botID, Username: "sherpa"},
			MessageReference: &discordgo.MessageReference{
				MessageID: "2",
				ChannelID: "chan",
			},
		},
		"2": {
			ID:        "2",
			ChannelID: "chan",
			Content:   "what does Serration do?",
			Author:    &discordgo.User{ID: "user", Username: "tester"},
		},
	}
	fetch := func(channelID, messageID string) (*discordgo.Message, error) {
		return messages[messageID], nil
	}

	turns := replyTurns(replyChain(start, "5", 6, fetch), botID)
	if len(turns) != 2 {
		t.Fatalf("expected 2 turns, got %d", len(turns))
	}
	if turns[0].Role != "user" || turns[1].Role != "assistant" {
		t.Fatalf("unexpected roles: %q, %q", turns[0].Role, turns[1].Role)
	}
}

func TestReplyChainStopsAtLimit(t *testing.T) {
	start := &discordgo.Message{
		ID:        "4",
		ChannelID: "chan",
		MessageReference: &discordgo.MessageReference{
			MessageID: "3",
			ChannelID: "chan",
		},
	}
	messages := map[string]*discordgo.Message{
		"3": {
			ID:        "3",
			ChannelID: "chan",
			MessageReference: &discordgo.MessageReference{
				MessageID: "2",
				ChannelID: "chan",
			},
		},
		"2": {
			ID:        "2",
			ChannelID: "chan",
			MessageReference: &discordgo.MessageReference{
				MessageID: "1",
				ChannelID: "chan",
			},
		},
	}
	fetched := 0
	fetch := func(channelID, messageID string) (*discordgo.Message, error) {
		fetched++
		return messages[messageID], nil
	}

	chain := replyChain(start, "5", 1, fetch)
	if len(chain) != 1 || chain[0].ID != "3" {
		t.Fatalf("unexpected chain: %+v", chain)
	}
	if fetched != 1 {
		t.Fatalf("expected 1 fetch, got %d", fetched)
	}
}

func TestReplyChainStopsOnFetchError(t *testing.T) {
	start := &discordgo.Message{
		ID:        "2",
		ChannelID: "chan",
		MessageReference: &discordgo.MessageReference{
			MessageID: "1",
			ChannelID: "chan",
		},
	}
	fetch := func(channelID, messageID string) (*discordgo.Message, error) {
		return nil, errors.New("gone")
	}
	if chain := replyChain(start, "3", 6, fetch); len(chain) != 0 {
		t.Fatalf("expected empty chain, got %+v", chain)
	}
}

func TestReplyChainStopsOnLoop(t *testing.T) {
	start := &discordgo.Message{
		ID:        "2",
		ChannelID: "chan",
		MessageReference: &discordgo.MessageReference{
			MessageID: "1",
			ChannelID: "chan",
		},
	}
	loop := &discordgo.Message{
		ID:        "1",
		ChannelID: "chan",
		MessageReference: &discordgo.MessageReference{
			MessageID: "1",
			ChannelID: "chan",
		},
	}
	fetch := func(channelID, messageID string) (*discordgo.Message, error) {
		return loop, nil
	}
	chain := replyChain(start, "3", 6, fetch)
	if len(chain) != 1 {
		t.Fatalf("expected the loop to stop, got %+v", chain)
	}
}

func TestRetrievalQueryKeepsPromptFirst(t *testing.T) {
	referenced := &discordgo.Message{Content: strings.Repeat("long answer about weapon stats. ", 100)}
	query := retrievalQuery("what about shotguns?", referenced)
	if !strings.HasPrefix(query, "what about shotguns?") {
		t.Fatalf("prompt should lead the query: %q", query[:60])
	}
	if len([]rune(query)) > 1000 {
		t.Fatalf("query too long: %d", len([]rune(query)))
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

func TestMessageLink(t *testing.T) {
	got := messageLink("1", "2", "3")
	want := "https://discord.com/channels/1/2/3"
	if got != want {
		t.Fatalf("unexpected link %q", got)
	}
	if messageLink("", "2", "3") != "" {
		t.Fatal("expected empty link without a guild")
	}
}

func TestKeepTypingRefreshes(t *testing.T) {
	var calls atomic.Int64
	stop := keepTyping(func() error {
		calls.Add(1)
		return nil
	}, 10*time.Millisecond)
	defer stop()

	eventually := func(want int64) bool {
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			if calls.Load() >= want {
				return true
			}
			time.Sleep(5 * time.Millisecond)
		}
		return false
	}

	if !eventually(1) {
		t.Fatal("expected an immediate typing indicator")
	}
	if !eventually(2) {
		t.Fatal("expected the typing indicator to refresh")
	}

	stop()
	stop() // stopping twice must be safe.
	after := calls.Load()
	time.Sleep(40 * time.Millisecond)
	if got := calls.Load(); got != after {
		t.Fatalf("typing kept refreshing after stop: %d more calls", got-after)
	}
}

func TestGuardRecoversPanic(t *testing.T) {
	called := false
	handler := guard("test", func(_ *discordgo.Session, _ *discordgo.Ready) {
		called = true
		panic("boom")
	})
	handler(nil, &discordgo.Ready{})
	if !called {
		t.Fatal("expected the handler to run")
	}

	// A handler that returns normally must still be called.
	called = false
	handler = guard("test", func(_ *discordgo.Session, _ *discordgo.Ready) {
		called = true
	})
	handler(nil, &discordgo.Ready{})
	if !called {
		t.Fatal("expected the handler to run")
	}
}

func TestAllowWithoutLimiter(t *testing.T) {
	if !allow(nil, "user") {
		t.Fatal("a missing limiter should not block")
	}
	limiter := newRateLimiter(time.Hour)
	if !allow(limiter, "user") {
		t.Fatal("first request should pass")
	}
	if allow(limiter, "user") {
		t.Fatal("second request should be limited")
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

type fakeTracker struct {
	tracked  []kb.User
	claims   int
	claimed  bool
	trackErr error
	claimErr error
}

func (f *fakeTracker) TrackUser(_ context.Context, user kb.User) error {
	f.tracked = append(f.tracked, user)
	return f.trackErr
}

func (f *fakeTracker) ClaimDisclaimer(_ context.Context, _ string) (bool, error) {
	f.claims++
	return f.claimed, f.claimErr
}

func TestTrackUse(t *testing.T) {
	tracker := &fakeTracker{claimed: true}
	bot := &Bot{Users: tracker, Config: Config{BetaMode: true}}

	notice := bot.trackUse(context.Background(), testGuildID, testUserID, "tester", "The Tester")
	if !notice {
		t.Fatal("expected the first use to claim the notice")
	}
	if len(tracker.tracked) != 1 {
		t.Fatalf("expected one tracked user, got %d", len(tracker.tracked))
	}
	user := tracker.tracked[0]
	if user.ID != testUserID || user.Username != "tester" || user.DisplayName != "The Tester" || user.GuildID != testGuildID {
		t.Fatalf("unexpected tracked user: %#v", user)
	}
	if tracker.claims != 1 {
		t.Fatalf("expected one claim, got %d", tracker.claims)
	}

	// A user who already saw the notice still gets tracked.
	tracker.claimed = false
	if bot.trackUse(context.Background(), testGuildID, testUserID, "tester", "") {
		t.Fatal("expected the second use to skip the notice")
	}
	if len(tracker.tracked) != 2 {
		t.Fatalf("expected the second use to be tracked, got %d", len(tracker.tracked))
	}
}

func TestTrackUseWithoutBetaMode(t *testing.T) {
	tracker := &fakeTracker{claimed: true}
	bot := &Bot{Users: tracker, Config: Config{BetaMode: false}}

	if bot.trackUse(context.Background(), testGuildID, testUserID, "tester", "") {
		t.Fatal("beta mode is off, no notice should be sent")
	}
	if len(tracker.tracked) != 1 {
		t.Fatal("tracking should run even when beta mode is off")
	}
	if tracker.claims != 0 {
		t.Fatal("beta mode is off, the notice must not be claimed")
	}
}

func TestTrackUseSkipsWithoutTracker(t *testing.T) {
	bot := &Bot{Config: Config{BetaMode: true}}
	if bot.trackUse(context.Background(), testGuildID, testUserID, "tester", "") {
		t.Fatal("no tracker should mean no notice")
	}
}

func TestTrackUseSkipsEmptyUser(t *testing.T) {
	tracker := &fakeTracker{claimed: true}
	bot := &Bot{Users: tracker, Config: Config{BetaMode: true}}
	if bot.trackUse(context.Background(), testGuildID, "", "tester", "") {
		t.Fatal("an empty user id should mean no notice")
	}
	if len(tracker.tracked) != 0 {
		t.Fatal("an empty user id should not be tracked")
	}
}

func TestTrackUseSurvivesStorageErrors(t *testing.T) {
	tracker := &fakeTracker{claimed: true, trackErr: errors.New("db down")}
	bot := &Bot{Users: tracker, Config: Config{BetaMode: true}}
	if bot.trackUse(context.Background(), testGuildID, testUserID, "tester", "") {
		t.Fatal("a tracking error should mean no notice")
	}
	if tracker.claims != 0 {
		t.Fatal("a tracking error must not claim the notice")
	}

	tracker = &fakeTracker{claimErr: errors.New("db down")}
	bot = &Bot{Users: tracker, Config: Config{BetaMode: true}}
	if bot.trackUse(context.Background(), testGuildID, testUserID, "tester", "") {
		t.Fatal("a claim error should mean no notice")
	}
}

func TestBetaDisclaimer(t *testing.T) {
	bot := &Bot{Config: Config{AccessContact: "metruzanca"}}
	notice := bot.betaDisclaimer()
	for _, want := range []string{"beta", "wiki", "live market data", sourceURL, "metruzanca", "/about"} {
		if !strings.Contains(notice, want) {
			t.Errorf("default notice is missing %q: %q", want, notice)
		}
	}
	bot = &Bot{Config: Config{BetaDisclaimer: " custom notice "}}
	if got := bot.betaDisclaimer(); got != "custom notice" {
		t.Fatalf("unexpected custom notice %q", got)
	}
}

type fakeUserMemory struct {
	facts    []string
	turns    []kb.UserTurn
	appended []kb.UserTurn
	cleared  bool
	err      error
}

func (f *fakeUserMemory) UserFacts(_ context.Context, _ string, _, _ int) ([]string, error) {
	return f.facts, f.err
}

func (f *fakeUserMemory) RecentTurns(_ context.Context, _ string, _, _ int) ([]kb.UserTurn, error) {
	return f.turns, f.err
}

func (f *fakeUserMemory) AppendTurn(_ context.Context, _ string, turn kb.UserTurn, _ kb.TurnLimits) error {
	if f.err != nil {
		return f.err
	}
	f.appended = append(f.appended, turn)
	return nil
}

func (f *fakeUserMemory) ClearMemory(_ context.Context, _ string) error {
	f.cleared = true
	return f.err
}

func TestMemoryTurns(t *testing.T) {
	turns := memoryTurns([]kb.UserTurn{
		{Role: "user", Content: "what should I build?"},
		{Role: "assistant", Content: "Start with Serration."},
		{Role: "user", Content: ""},
	}, "tester")
	if len(turns) != 2 {
		t.Fatalf("expected 2 turns, got %d: %+v", len(turns), turns)
	}
	if turns[0].Role != "user" || turns[0].Author != "tester" {
		t.Fatalf("unexpected user turn: %+v", turns[0])
	}
	if turns[1].Role != "assistant" || turns[1].Author != "" {
		t.Fatalf("unexpected assistant turn: %+v", turns[1])
	}
}

func TestLoadUserContext(t *testing.T) {
	memory := &fakeUserMemory{
		facts: []string{"plays on PS5"},
		turns: []kb.UserTurn{{Role: "user", Content: "hello"}},
	}
	bot := &Bot{
		Memory: memory,
		Config: Config{MemoryMaxFacts: 8, MemoryMaxChars: 1000, MemoryTurnMessages: 6, MemoryTurnChars: 1500},
	}
	got := bot.loadUserContext(context.Background(), testUserID, true)
	if len(got.Facts) != 1 || got.Facts[0] != "plays on PS5" {
		t.Fatalf("unexpected facts: %v", got.Facts)
	}
	if len(got.Turns) != 1 || got.Turns[0].Content != "hello" {
		t.Fatalf("unexpected turns: %+v", got.Turns)
	}

	got = bot.loadUserContext(context.Background(), testUserID, false)
	if len(got.Facts) != 1 {
		t.Fatalf("expected facts without turns: %+v", got)
	}
	if len(got.Turns) != 0 {
		t.Fatalf("expected no turns when not requested: %+v", got.Turns)
	}
}

func TestLoadUserContextSkipsWithoutMemory(t *testing.T) {
	bot := &Bot{}
	got := bot.loadUserContext(context.Background(), testUserID, true)
	if len(got.Facts) != 0 || len(got.Turns) != 0 {
		t.Fatalf("expected empty context, got %+v", got)
	}
}

func TestStoreTurns(t *testing.T) {
	memory := &fakeUserMemory{}
	bot := &Bot{Memory: memory}
	user := kb.UserTurn{Role: "user", Content: "question", SourceMessageID: "1"}
	assistant := kb.UserTurn{Role: "assistant", Content: "answer", SourceMessageID: "1"}
	if err := bot.storeTurns(context.Background(), testUserID, user, assistant, kb.TurnLimits{}); err != nil {
		t.Fatal(err)
	}
	if len(memory.appended) != 2 {
		t.Fatalf("expected 2 appended turns, got %d", len(memory.appended))
	}
	if memory.appended[0].Role != "user" || memory.appended[1].Role != "assistant" {
		t.Fatalf("unexpected appended turns: %+v", memory.appended)
	}
}

func TestIsFollowUp(t *testing.T) {
	followUps := []string{
		"What if arcane efficiency is active?",
		"How much longer if molt efficiency is active?",
		"What about Primed Continuity?",
		"And if I add Narrow Minded?",
	}
	for _, prompt := range followUps {
		if !isFollowUp(prompt) {
			t.Fatalf("expected follow-up: %q", prompt)
		}
	}
	selfContained := []string{
		"give me a list of all arcanes that affect frame duration",
		"What does Serration do?",
		"Where does Blood Rush drop?",
	}
	for _, prompt := range selfContained {
		if isFollowUp(prompt) {
			t.Fatalf("did not expect follow-up: %q", prompt)
		}
	}
}

func TestConversationContextKeepsNewestTurns(t *testing.T) {
	turns := []kb.UserTurn{
		{Role: "user", Content: "What is the duration of Gauss' Redline?"},
		{Role: "assistant", Content: "Redline lasts 30 seconds at max rank."},
		{Role: "user", Content: "How much longer if Molt Efficiency is active?"},
		{Role: "assistant", Content: strings.Repeat("x", 400)},
	}
	got := conversationContext(turns)
	if len(got) != 3 {
		t.Fatalf("expected 3 turns, got %d", len(got))
	}
	if got[0] != "Redline lasts 30 seconds at max rank." {
		t.Fatalf("expected oldest first, got %q", got[0])
	}
	if len([]rune(got[2])) != 300 {
		t.Fatalf("expected the newest turn to be capped, got %d chars", len([]rune(got[2])))
	}
}

func TestRatingVote(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "up", in: thumbsUp, want: "up"},
		{name: "down", in: thumbsDown, want: "down"},
		{name: "unrelated", in: "🔥", want: ""},
		{name: "empty", in: "", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ratingVote(test.in); got != test.want {
				t.Fatalf("ratingVote(%q) = %q, want %q", test.in, got, test.want)
			}
		})
	}
}

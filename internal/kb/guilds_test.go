package kb

import (
	"context"
	"path/filepath"
	"testing"
)

const testGuildID = "123456789012345678"

func TestGuildUpsertAndLookup(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.UpsertGuild(ctx, Guild{
		ID:     testGuildID,
		Name:   "Clan Server",
		APIKey: "sk-or-v1-first",
	}); err != nil {
		t.Fatal(err)
	}

	key, ok, err := store.GuildKey(ctx, testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || key != "sk-or-v1-first" {
		t.Fatalf("unexpected key %q ok=%t", key, ok)
	}

	// Rotating the key with an empty name keeps the stored name.
	if err := store.UpsertGuild(ctx, Guild{
		ID:     testGuildID,
		APIKey: "sk-or-v1-second",
	}); err != nil {
		t.Fatal(err)
	}
	guilds, err := store.ListGuilds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(guilds) != 1 {
		t.Fatalf("expected one guild, got %d", len(guilds))
	}
	if guilds[0].Name != "Clan Server" {
		t.Fatalf("name was not preserved: %q", guilds[0].Name)
	}
	key, ok, err = store.GuildKey(ctx, testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || key != "sk-or-v1-second" {
		t.Fatalf("key was not rotated: %q ok=%t", key, ok)
	}
}

func TestGuildRemove(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.UpsertGuild(ctx, Guild{ID: testGuildID, APIKey: "sk-or-v1-key"}); err != nil {
		t.Fatal(err)
	}
	removed, err := store.RemoveGuild(ctx, testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if !removed {
		t.Fatal("expected guild to be removed")
	}
	if _, ok, err := store.GuildKey(ctx, testGuildID); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("removed guild should not be authorized")
	}
	removed, err = store.RemoveGuild(ctx, testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if removed {
		t.Fatal("second remove should report false")
	}
}

func TestGuildValidation(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	cases := []Guild{
		{ID: "123", APIKey: "sk-or-v1-key"},
		{ID: "not-a-guild-id", APIKey: "sk-or-v1-key"},
		{ID: testGuildID, APIKey: "   "},
	}
	for _, guild := range cases {
		if err := store.UpsertGuild(ctx, guild); err == nil {
			t.Fatalf("expected validation error for %+v", guild)
		}
	}

	if _, ok, err := store.GuildKey(ctx, ""); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("empty guild id should not be authorized")
	}
}

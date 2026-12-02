package kb

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

const (
	testGuildID = "123456789012345678"
	testRoleID  = "223456789012345678"
	testRoleTwo = "323456789012345678"
)

func TestGuildUpsertAndLookup(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.UpsertGuild(ctx, Guild{
		ID:           testGuildID,
		Name:         "Clan Server",
		APIKey:       "sk-or-v1-first",
		AllowedRoles: []string{testRoleID},
	}); err != nil {
		t.Fatal(err)
	}

	access, ok, err := store.GuildAccess(ctx, testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || access.APIKey != "sk-or-v1-first" {
		t.Fatalf("unexpected key %q ok=%t", access.APIKey, ok)
	}
	if len(access.AllowedRoles) != 1 || access.AllowedRoles[0] != testRoleID {
		t.Fatalf("unexpected roles %v", access.AllowedRoles)
	}

	// Rotating the key with an empty name keeps the stored name and roles.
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
	if len(guilds[0].AllowedRoles) != 1 || guilds[0].AllowedRoles[0] != testRoleID {
		t.Fatalf("roles were not preserved: %v", guilds[0].AllowedRoles)
	}
	access, ok, err = store.GuildAccess(ctx, testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || access.APIKey != "sk-or-v1-second" {
		t.Fatalf("key was not rotated: %q ok=%t", access.APIKey, ok)
	}
}

func TestGuildUpdateAndRotate(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.UpsertGuild(ctx, Guild{
		ID:           testGuildID,
		Name:         "Old Name",
		APIKey:       "sk-or-v1-key",
		AllowedRoles: []string{testRoleID},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateGuild(ctx, testGuildID, "New Name", []string{testRoleTwo, testRoleID, testRoleID}); err != nil {
		t.Fatal(err)
	}
	access, ok, err := store.GuildAccess(ctx, testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || access.Name != "New Name" {
		t.Fatalf("unexpected access %+v ok=%t", access, ok)
	}
	if len(access.AllowedRoles) != 2 {
		t.Fatalf("expected two unique roles, got %v", access.AllowedRoles)
	}
	if access.APIKey != "sk-or-v1-key" {
		t.Fatalf("update must not change the key: %q", access.APIKey)
	}

	if err := store.RotateGuildKey(ctx, testGuildID, "sk-or-v1-new"); err != nil {
		t.Fatal(err)
	}
	access, ok, err = store.GuildAccess(ctx, testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || access.APIKey != "sk-or-v1-new" {
		t.Fatalf("unexpected rotated key %q ok=%t", access.APIKey, ok)
	}

	if err := store.UpdateGuild(ctx, testGuildID, "New Name", nil); err != nil {
		t.Fatal(err)
	}
	access, _, err = store.GuildAccess(ctx, testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if len(access.AllowedRoles) != 0 {
		t.Fatalf("expected empty roles, got %v", access.AllowedRoles)
	}

	if err := store.UpdateGuild(ctx, "423456789012345678", "Missing", nil); !errors.Is(err, ErrGuildNotFound) {
		t.Fatalf("expected ErrGuildNotFound, got %v", err)
	}
	if err := store.RotateGuildKey(ctx, "423456789012345678", "sk-or-v1-new"); !errors.Is(err, ErrGuildNotFound) {
		t.Fatalf("expected ErrGuildNotFound, got %v", err)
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
	if _, ok, err := store.GuildAccess(ctx, testGuildID); err != nil {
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
		{ID: testGuildID, APIKey: "sk-or-v1-key", AllowedRoles: []string{"not-a-role"}},
	}
	for _, guild := range cases {
		if err := store.UpsertGuild(ctx, guild); err == nil {
			t.Fatalf("expected validation error for %+v", guild)
		}
	}

	if _, ok, err := store.GuildAccess(ctx, ""); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("empty guild id should not be authorized")
	}
}

func TestNormalizeRoleIDs(t *testing.T) {
	roles, err := NormalizeRoleIDs([]string{
		" ",
		"<@&" + testRoleID + ">",
		testRoleTwo,
		testRoleID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 2 || roles[0] != testRoleID || roles[1] != testRoleTwo {
		t.Fatalf("unexpected roles %v", roles)
	}
	if _, err := NormalizeRoleIDs([]string{"<@&bad>"}); err == nil {
		t.Fatal("expected an invalid role error")
	}
	empty, err := NormalizeRoleIDs(nil)
	if err != nil {
		t.Fatal(err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected an empty slice, got %#v", empty)
	}
}

func TestMaskKey(t *testing.T) {
	cases := map[string]string{
		"":                          "",
		"short":                     "*****",
		"sk-or-v1-1234567890abcdef": "sk-or-...cdef",
	}
	for input, want := range cases {
		if got := MaskKey(input); got != want {
			t.Fatalf("MaskKey(%q) = %q, want %q", input, got, want)
		}
	}
}

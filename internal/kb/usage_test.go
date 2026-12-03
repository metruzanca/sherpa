package kb

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestUsageSummaryAndGuildUsage(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.TrackUser(ctx, User{ID: "111111111111111111", Username: "one", GuildID: "211111111111111111"}); err != nil {
		t.Fatal(err)
	}
	if err := store.TrackUser(ctx, User{ID: "111111111111111111", Username: "one", GuildID: "211111111111111111"}); err != nil {
		t.Fatal(err)
	}
	if err := store.TrackUser(ctx, User{ID: "311111111111111111", Username: "two", GuildID: "411111111111111111"}); err != nil {
		t.Fatal(err)
	}

	summary, err := store.UsageSummary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if summary.TotalUsers != 2 || summary.TotalUses != 3 {
		t.Fatalf("unexpected summary %+v", summary)
	}
	if summary.Active24h != 2 || summary.Active7d != 2 || summary.Active30d != 2 || summary.New7d != 2 {
		t.Fatalf("unexpected active counts %+v", summary)
	}

	usage, err := store.GuildUsageByGuild(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := usage["211111111111111111"]
	if first.Users != 1 || first.Uses != 2 || first.LastSeen.IsZero() {
		t.Fatalf("unexpected guild usage %+v", first)
	}

	single, err := store.GuildUsageFor(ctx, "411111111111111111")
	if err != nil {
		t.Fatal(err)
	}
	if single.Users != 1 || single.Uses != 1 {
		t.Fatalf("unexpected single guild usage %+v", single)
	}
}

func TestDeleteUser(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	if err := store.TrackUser(ctx, User{ID: "111111111111111111", Username: "one"}); err != nil {
		t.Fatal(err)
	}
	removed, err := store.DeleteUser(ctx, "111111111111111111")
	if err != nil {
		t.Fatal(err)
	}
	if !removed {
		t.Fatal("user was not removed")
	}
	users, err := store.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 0 {
		t.Fatalf("expected no users, got %d", len(users))
	}
	if _, err := store.DeleteUser(ctx, "999999999999999999"); err != nil {
		t.Fatal(err)
	}
}

func TestRecentRunsAndItemSnapshot(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	id, err := store.BeginRun(ctx, "warframe-wiki")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.FinishRun(ctx, id, "ok", 10, 4, 20, 1, "note"); err != nil {
		t.Fatal(err)
	}
	runs, err := store.RecentRuns(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].SourceID != "warframe-wiki" || runs[0].Seen != 10 || runs[0].Status != "ok" {
		t.Fatalf("unexpected runs %+v", runs)
	}
	if runs[0].StartedAt.IsZero() || runs[0].FinishedAt.IsZero() {
		t.Fatalf("run times were not recorded: %+v", runs[0])
	}

	info, err := store.ItemSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != "" || info.Items != 0 {
		t.Fatalf("unexpected item snapshot %+v", info)
	}
}

func TestGuildErrorRoundTrip(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	guildID := "123456789012345678"
	if err := store.UpsertGuild(ctx, Guild{ID: guildID, APIKey: "sk-or-v1-key"}); err != nil {
		t.Fatal(err)
	}

	if err := store.RecordGuildError(ctx, guildID, "key"); err != nil {
		t.Fatal(err)
	}
	guild, ok, err := store.Guild(ctx, guildID)
	if err != nil || !ok {
		t.Fatalf("guild lookup failed: ok=%t err=%v", ok, err)
	}
	if guild.LastErrorKind != "key" || guild.LastErrorAt.IsZero() {
		t.Fatalf("error was not recorded: %+v", guild)
	}

	if err := store.ClearGuildError(ctx, guildID); err != nil {
		t.Fatal(err)
	}
	guild, _, err = store.Guild(ctx, guildID)
	if err != nil {
		t.Fatal(err)
	}
	if guild.LastErrorKind != "" || !guild.LastErrorAt.IsZero() {
		t.Fatalf("error was not cleared: %+v", guild)
	}
}

func TestSourceFreshness(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	if err := store.UpsertSource(ctx, SourceRecord{ID: "curated", Name: "Curated", Kind: "curated_markdown"}); err != nil {
		t.Fatal(err)
	}
	ok, err := store.UpsertDocument(ctx, Document{
		ID:          "doc1",
		SourceID:    "curated",
		ExternalID:  "guide",
		Title:       "Guide",
		ContentHash: "hash",
		FetchedAt:   time.Now().UTC().Format(time.RFC3339),
		Status:      "active",
	}, []ChunkInput{{Heading: "H", Text: "body", ContentHash: "chash"}}, [][]float32{{0, 0, 0}})
	if err != nil || !ok {
		t.Fatalf("upsert failed: ok=%t err=%v", ok, err)
	}
	sources, err := store.SourceFreshness(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].SourceID != "curated" || sources[0].Documents != 1 {
		t.Fatalf("unexpected sources %+v", sources)
	}
}

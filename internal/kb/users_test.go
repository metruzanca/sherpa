package kb

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

const (
	testUserID  = "423456789012345678"
	testUserTwo = "523456789012345678"
)

func TestTrackUser(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "users.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.TrackUser(ctx, User{
		ID:          testUserID,
		Username:    "tester",
		DisplayName: "The Tester",
		GuildID:     testGuildID,
	}); err != nil {
		t.Fatal(err)
	}

	users, err := store.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 {
		t.Fatalf("expected one user, got %d", len(users))
	}
	if users[0].Uses != 1 {
		t.Fatalf("expected one use, got %d", users[0].Uses)
	}
	if users[0].Username != "tester" || users[0].DisplayName != "The Tester" {
		t.Fatalf("unexpected names %q %q", users[0].Username, users[0].DisplayName)
	}
	if users[0].FirstSeen.IsZero() || users[0].LastSeen.IsZero() {
		t.Fatal("expected timestamps to be recorded")
	}

	// A second use increments the count and keeps the first-seen time.
	firstSeen := storeUserFirstSeen(t, store, ctx, testUserID)
	if err := store.TrackUser(ctx, User{
		ID:       testUserID,
		Username: "renamed",
	}); err != nil {
		t.Fatal(err)
	}
	users, err = store.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if users[0].Uses != 2 {
		t.Fatalf("expected two uses, got %d", users[0].Uses)
	}
	if users[0].Username != "renamed" {
		t.Fatalf("expected the username to update, got %q", users[0].Username)
	}
	if users[0].DisplayName != "The Tester" {
		t.Fatalf("empty display name erased the stored value: %q", users[0].DisplayName)
	}
	if users[0].GuildID != testGuildID {
		t.Fatalf("empty guild id erased the stored value: %q", users[0].GuildID)
	}
	if !users[0].FirstSeen.Equal(firstSeen) {
		t.Fatalf("first seen changed: %v vs %v", users[0].FirstSeen, firstSeen)
	}

	activity, err := store.UsageActivity(ctx, time.Now().UTC().AddDate(0, 0, -1))
	if err != nil {
		t.Fatal(err)
	}
	if len(activity) != 1 || activity[0].Uses != 2 {
		t.Fatalf("unexpected daily uses %+v", activity)
	}
	start, err := store.UsageStart(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if start != time.Now().UTC().Format("2006-01-02") {
		t.Fatalf("unexpected usage start %q", start)
	}
}

func TestTrackUserRejectsInvalidID(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "users.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if err := store.TrackUser(context.Background(), User{ID: "not-a-snowflake"}); err == nil {
		t.Fatal("expected an invalid user id to fail")
	}
}

func TestClaimDisclaimerOnlyOnce(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "users.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.TrackUser(ctx, User{ID: testUserID}); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimDisclaimer(ctx, testUserID)
	if err != nil {
		t.Fatal(err)
	}
	if !claimed {
		t.Fatal("expected the first claim to succeed")
	}
	claimed, err = store.ClaimDisclaimer(ctx, testUserID)
	if err != nil {
		t.Fatal(err)
	}
	if claimed {
		t.Fatal("expected the second claim to fail")
	}

	// An unknown user cannot claim the notice.
	claimed, err = store.ClaimDisclaimer(ctx, testUserTwo)
	if err != nil {
		t.Fatal(err)
	}
	if claimed {
		t.Fatal("expected an unknown user claim to fail")
	}
}

func storeUserFirstSeen(t *testing.T, store *Store, ctx context.Context, id string) time.Time {
	t.Helper()
	users, err := store.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range users {
		if user.ID == id {
			return user.FirstSeen
		}
	}
	t.Fatalf("user %s not found", id)
	return time.Time{}
}

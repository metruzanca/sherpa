package kb

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func openMemoryStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "memory.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestRememberFactDedupesAndEvictsOldest(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()
	limits := MemoryLimits{MaxFacts: 2, MaxFactChars: 200, MaxFactsChars: 1000}

	for _, fact := range []string{"plays on PS5", "mains Mesa", "is mastery rank 12"} {
		stored, err := store.RememberFact(ctx, testUserID, fact, limits)
		if err != nil {
			t.Fatal(err)
		}
		if !stored {
			t.Fatalf("expected %q to be stored", fact)
		}
	}

	facts, err := store.UserFacts(ctx, testUserID, 10, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 2 {
		t.Fatalf("expected 2 facts, got %d: %v", len(facts), facts)
	}
	if facts[0] != "mains Mesa" || facts[1] != "is mastery rank 12" {
		t.Fatalf("unexpected facts after eviction: %v", facts)
	}

	// Saving an existing fact replaces it and moves it to the newest slot.
	if _, err := store.RememberFact(ctx, testUserID, "plays on PS5", limits); err != nil {
		t.Fatal(err)
	}
	facts, err = store.UserFacts(ctx, testUserID, 10, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 2 {
		t.Fatalf("expected 2 facts after replace, got %d: %v", len(facts), facts)
	}
	if facts[0] != "is mastery rank 12" || facts[1] != "plays on PS5" {
		t.Fatalf("unexpected facts after replace: %v", facts)
	}
}

func TestRememberFactNormalizesAndTruncates(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()
	limits := MemoryLimits{MaxFacts: 4, MaxFactChars: 20, MaxFactsChars: 100}

	if _, err := store.RememberFact(ctx, testUserID, "  plays   on \n PS5  ", limits); err != nil {
		t.Fatal(err)
	}
	facts, err := store.UserFacts(ctx, testUserID, 10, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || facts[0] != "plays on PS5" {
		t.Fatalf("unexpected normalized fact: %v", facts)
	}

	long := strings.Repeat("a", 50)
	if _, err := store.RememberFact(ctx, testUserID, long, limits); err != nil {
		t.Fatal(err)
	}
	facts, err = store.UserFacts(ctx, testUserID, 10, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 2 {
		t.Fatalf("expected 2 facts, got %d: %v", len(facts), facts)
	}
	if got := len([]rune(facts[1])); got != 20 {
		t.Fatalf("expected a 20-character fact, got %d: %q", got, facts[1])
	}
}

func TestUserFactsHonorsCharCap(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()
	limits := MemoryLimits{MaxFacts: 8, MaxFactChars: 50, MaxFactsChars: 60}

	if _, err := store.RememberFact(ctx, testUserID, strings.Repeat("a", 40), limits); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RememberFact(ctx, testUserID, strings.Repeat("b", 40), limits); err != nil {
		t.Fatal(err)
	}

	facts, err := store.UserFacts(ctx, testUserID, 8, 60)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 {
		t.Fatalf("expected the oldest fact to be evicted, got %d: %v", len(facts), facts)
	}
	if !strings.HasPrefix(facts[0], "b") {
		t.Fatalf("expected the newest fact to survive: %q", facts[0])
	}
}

func TestForgetFact(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()
	limits := MemoryLimits{}

	if _, err := store.RememberFact(ctx, testUserID, "plays on PS5", limits); err != nil {
		t.Fatal(err)
	}
	removed, err := store.ForgetFact(ctx, testUserID, "  plays on   ps5 ")
	if err != nil {
		t.Fatal(err)
	}
	if !removed {
		t.Fatal("expected the fact to be removed")
	}
	facts, err := store.UserFacts(ctx, testUserID, 10, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 0 {
		t.Fatalf("expected no facts, got %v", facts)
	}
}

func TestAppendTurnTrimsAndDedupes(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()
	limits := TurnLimits{MaxTurns: 4, MaxChars: 1000, MaxTurnChars: 100}

	for i := 0; i < 5; i++ {
		if err := store.AppendTurn(ctx, testUserID, UserTurn{
			Role:            "user",
			Content:         string(rune('a' + i)),
			SourceMessageID: string(rune('1' + i)),
		}, limits); err != nil {
			t.Fatal(err)
		}
	}
	turns, err := store.RecentTurns(ctx, testUserID, 10, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 4 {
		t.Fatalf("expected 4 turns, got %d: %+v", len(turns), turns)
	}
	if turns[0].Content != "b" || turns[3].Content != "e" {
		t.Fatalf("unexpected turns: %+v", turns)
	}

	// A redelivered message is ignored.
	if err := store.AppendTurn(ctx, testUserID, UserTurn{
		Role:            "user",
		Content:         "duplicate",
		SourceMessageID: "5",
	}, limits); err != nil {
		t.Fatal(err)
	}
	turns, err = store.RecentTurns(ctx, testUserID, 10, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, turn := range turns {
		if turn.Content == "duplicate" {
			t.Fatalf("duplicate turn was stored: %+v", turns)
		}
	}
}

func TestRecentTurnsHonorsCharCap(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()
	limits := TurnLimits{MaxTurns: 10, MaxChars: 20, MaxTurnChars: 20}

	for i := 0; i < 3; i++ {
		if err := store.AppendTurn(ctx, testUserID, UserTurn{
			Role:            "user",
			Content:         strings.Repeat("x", 10),
			SourceMessageID: string(rune('1' + i)),
		}, limits); err != nil {
			t.Fatal(err)
		}
	}
	turns, err := store.RecentTurns(ctx, testUserID, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 {
		t.Fatalf("expected 2 turns to fit, got %d", len(turns))
	}
}

func TestClearMemory(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()

	if _, err := store.RememberFact(ctx, testUserID, "mains Mesa", MemoryLimits{}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendTurn(ctx, testUserID, UserTurn{
		Role: "user", Content: "hello", SourceMessageID: "1",
	}, TurnLimits{}); err != nil {
		t.Fatal(err)
	}

	if err := store.ClearMemory(ctx, testUserID); err != nil {
		t.Fatal(err)
	}
	facts, err := store.UserFacts(ctx, testUserID, 10, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 0 {
		t.Fatalf("expected facts to be cleared, got %v", facts)
	}
	turns, err := store.RecentTurns(ctx, testUserID, 10, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 0 {
		t.Fatalf("expected turns to be cleared, got %+v", turns)
	}
}

func TestRememberFactRejectsInvalidUser(t *testing.T) {
	store := openMemoryStore(t)
	if _, err := store.RememberFact(context.Background(), "not-a-snowflake", "fact", MemoryLimits{}); err == nil {
		t.Fatal("expected an invalid user id to fail")
	}
	if err := store.AppendTurn(context.Background(), "not-a-snowflake", UserTurn{
		Role: "user", Content: "hello", SourceMessageID: "1",
	}, TurnLimits{}); err == nil {
		t.Fatal("expected an invalid user id to fail")
	}
}

func TestMemoryUsers(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()

	if _, err := store.RememberFact(ctx, testUserID, "mains Mesa", MemoryLimits{}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RememberFact(ctx, testUserID, "plays on PS5", MemoryLimits{}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RememberFact(ctx, testUserTwo, "wants Protea Prime", MemoryLimits{}); err != nil {
		t.Fatal(err)
	}

	users, err := store.MemoryUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 {
		t.Fatalf("expected 2 users with memory, got %+v", users)
	}
	found := map[string][]string{}
	for _, user := range users {
		if len(user.Facts) == 0 {
			t.Fatalf("user %s has no facts", user.UserID)
		}
		for _, fact := range user.Facts {
			found[user.UserID] = append(found[user.UserID], fact.Fact)
		}
	}
	if len(found[testUserID]) != 2 || len(found[testUserTwo]) != 1 {
		t.Fatalf("unexpected facts per user: %+v", found)
	}
}

func TestDeleteUserClearsMemory(t *testing.T) {
	store := openMemoryStore(t)
	ctx := context.Background()

	if err := store.TrackUser(ctx, User{ID: testUserID, Username: "tester"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RememberFact(ctx, testUserID, "mains Mesa", MemoryLimits{}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendTurn(ctx, testUserID, UserTurn{
		Role: "user", Content: "hello", SourceMessageID: "1",
	}, TurnLimits{}); err != nil {
		t.Fatal(err)
	}

	removed, err := store.DeleteUser(ctx, testUserID)
	if err != nil {
		t.Fatal(err)
	}
	if !removed {
		t.Fatal("expected the user to be removed")
	}
	facts, err := store.UserFacts(ctx, testUserID, 10, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 0 {
		t.Fatalf("expected facts to be removed, got %v", facts)
	}
	turns, err := store.RecentTurns(ctx, testUserID, 10, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 0 {
		t.Fatalf("expected turns to be removed, got %+v", turns)
	}
}

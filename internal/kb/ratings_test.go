package kb

import (
	"context"
	"path/filepath"
	"testing"
)

const (
	testRatingGuildID   = "1413979391352111248"
	testRatingChannelID = "1578101939080536217"
	testRatingMessageID = "1578551819225800807"
	testRatingUserID    = "423456789012345678"
)

func TestResponseRatings(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	link := "https://discord.com/channels/" + testRatingGuildID + "/" + testRatingChannelID + "/" + testRatingMessageID
	const question = "What mods should I put on my rifle first?"
	const text = "Use Serration and Split Chamber first."
	if err := store.RecordAnswer(ctx, testRatingMessageID, testRatingGuildID, testRatingChannelID, link, question, text); err != nil {
		t.Fatal(err)
	}
	// Registering the same answer twice is harmless.
	if err := store.RecordAnswer(ctx, testRatingMessageID, testRatingGuildID, testRatingChannelID, link, question, text); err != nil {
		t.Fatal(err)
	}

	up, down, err := store.ResponseRatings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(up) != 0 || len(down) != 0 {
		t.Fatalf("unvoted answer should not appear: up=%d down=%d", len(up), len(down))
	}

	recorded, err := store.SetResponseRating(ctx, testRatingMessageID, "up", testRatingUserID)
	if err != nil {
		t.Fatal(err)
	}
	if !recorded {
		t.Fatal("vote on a registered answer was ignored")
	}
	up, down, err = store.ResponseRatings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(up) != 1 || len(down) != 0 {
		t.Fatalf("unexpected piles: up=%d down=%d", len(up), len(down))
	}
	if up[0].Link != link || up[0].Question != question || up[0].Text != text || up[0].Vote != "up" || up[0].VoterID != testRatingUserID {
		t.Fatalf("unexpected rating %+v", up[0])
	}

	// The newest vote replaces the old one and moves the answer to the other pile.
	if _, err := store.SetResponseRating(ctx, testRatingMessageID, "down", testRatingUserID); err != nil {
		t.Fatal(err)
	}
	up, down, err = store.ResponseRatings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(up) != 0 || len(down) != 1 {
		t.Fatalf("unexpected piles after changing vote: up=%d down=%d", len(up), len(down))
	}

	recorded, err = store.SetResponseRating(ctx, "1578551819225800808", "up", testRatingUserID)
	if err != nil {
		t.Fatal(err)
	}
	if recorded {
		t.Fatal("vote on an unregistered message should be ignored")
	}
	if _, err := store.SetResponseRating(ctx, testRatingMessageID, "sideways", testRatingUserID); err == nil {
		t.Fatal("invalid vote should fail")
	}
}

func TestRecordAnswerValidation(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.RecordAnswer(ctx, "bad", testRatingGuildID, testRatingChannelID, "https://discord.com/channels/1/2/3", "question", "text"); err == nil {
		t.Fatal("invalid message id should fail")
	}
	if err := store.RecordAnswer(ctx, testRatingMessageID, testRatingGuildID, testRatingChannelID, "", "question", "text"); err == nil {
		t.Fatal("empty link should fail")
	}
}

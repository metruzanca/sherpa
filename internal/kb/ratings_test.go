package kb

import (
	"context"
	"path/filepath"
	"testing"
)

const (
	testRatingGuildID    = "1413979391352111248"
	testRatingChannelID  = "1578101939080536217"
	testRatingMessageID  = "1578551819225800807"
	testRatingMessageTwo = "1578551819225800809"
	testRatingUserID     = "423456789012345678"
)

func TestResponseRatings(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	linkOne := "https://discord.com/channels/" + testRatingGuildID + "/" + testRatingChannelID + "/" + testRatingMessageID
	linkTwo := "https://discord.com/channels/" + testRatingGuildID + "/" + testRatingChannelID + "/" + testRatingMessageTwo
	const questionOne = "What mods should I put on my rifle first?"
	const textOne = "Use Serration and Split Chamber first."
	const questionTwo = "Why does my build not work?"
	const textTwo = "You are missing multishot."
	for _, answer := range []struct {
		id, link, question, text string
	}{
		{testRatingMessageID, linkOne, questionOne, textOne},
		{testRatingMessageTwo, linkTwo, questionTwo, textTwo},
	} {
		if err := store.RecordAnswer(ctx, answer.id, testRatingGuildID, testRatingChannelID, answer.link, answer.question, answer.text); err != nil {
			t.Fatal(err)
		}
	}
	// Registering the same answer twice is harmless.
	if err := store.RecordAnswer(ctx, testRatingMessageID, testRatingGuildID, testRatingChannelID, linkOne, questionOne, textOne); err != nil {
		t.Fatal(err)
	}

	ratings, err := store.ResponseRatings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ratings) != 0 {
		t.Fatalf("unvoted answers should not appear: %d", len(ratings))
	}

	if recorded, err := store.SetResponseRating(ctx, testRatingMessageID, "up", testRatingUserID); err != nil {
		t.Fatal(err)
	} else if !recorded {
		t.Fatal("vote on a registered answer was ignored")
	}
	if recorded, err := store.SetResponseRating(ctx, testRatingMessageTwo, "down", testRatingUserID); err != nil {
		t.Fatal(err)
	} else if !recorded {
		t.Fatal("vote on the second registered answer was ignored")
	}

	// Both votes share one queue, newest first.
	ratings, err = store.ResponseRatings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ratings) != 2 {
		t.Fatalf("unexpected queue length %d", len(ratings))
	}
	if ratings[0].MessageID != testRatingMessageTwo || ratings[0].Vote != "down" {
		t.Fatalf("unexpected newest rating %+v", ratings[0])
	}
	if ratings[1].MessageID != testRatingMessageID || ratings[1].Vote != "up" {
		t.Fatalf("unexpected oldest rating %+v", ratings[1])
	}
	if ratings[1].Link != linkOne || ratings[1].Question != questionOne || ratings[1].Text != textOne || ratings[1].VoterID != testRatingUserID {
		t.Fatalf("unexpected rating %+v", ratings[1])
	}

	// Dismissing removes the row from the queue but keeps it in the table.
	resolved, err := store.ResolveResponseRating(ctx, testRatingMessageID)
	if err != nil {
		t.Fatal(err)
	}
	if !resolved {
		t.Fatal("open rating was not resolved")
	}
	ratings, err = store.ResponseRatings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ratings) != 1 || ratings[0].MessageID != testRatingMessageTwo {
		t.Fatalf("unexpected queue after resolve %+v", ratings)
	}
	var resolvedAt string
	if err := store.db.QueryRow(`SELECT resolved_at FROM response_ratings WHERE message_id = ?`, testRatingMessageID).Scan(&resolvedAt); err != nil {
		t.Fatal(err)
	}
	if resolvedAt == "" {
		t.Fatal("resolved row was not marked")
	}
	if resolved, err := store.ResolveResponseRating(ctx, testRatingMessageID); err != nil {
		t.Fatal(err)
	} else if resolved {
		t.Fatal("already resolved rating changed again")
	}
	if resolved, err := store.ResolveResponseRating(ctx, "1578551819225800808"); err != nil {
		t.Fatal(err)
	} else if resolved {
		t.Fatal("unknown rating was resolved")
	}

	// The newest vote replaces the old one.
	if _, err := store.SetResponseRating(ctx, testRatingMessageTwo, "up", testRatingUserID); err != nil {
		t.Fatal(err)
	}
	ratings, err = store.ResponseRatings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ratings) != 1 || ratings[0].Vote != "up" {
		t.Fatalf("unexpected queue after changing vote %+v", ratings)
	}

	if recorded, err := store.SetResponseRating(ctx, "1578551819225800808", "up", testRatingUserID); err != nil {
		t.Fatal(err)
	} else if recorded {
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

package kb

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSaveSuggestionReplacesOneUser(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	messageID := "123456789012345678"
	if err := store.SaveSuggestion(ctx, AnswerSuggestion{
		MessageID:  messageID,
		GuildID:    "923456789012345678",
		ChannelID:  "823456789012345678",
		UserID:     "223456789012345678",
		UserName:   "alice",
		Question:   "what is Serration?",
		Answer:     "Serration adds base damage.",
		Suggestion: "It adds 165% at max rank.",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSuggestion(ctx, AnswerSuggestion{
		MessageID:  messageID,
		GuildID:    "923456789012345678",
		ChannelID:  "823456789012345678",
		UserID:     "223456789012345678",
		UserName:   "alice",
		Question:   "what is Serration?",
		Answer:     "Serration adds base damage.",
		Suggestion: "At max rank it is +165%.",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSuggestion(ctx, AnswerSuggestion{
		MessageID:  messageID,
		GuildID:    "923456789012345678",
		ChannelID:  "823456789012345678",
		UserID:     "323456789012345678",
		UserName:   "bob",
		Question:   "what is Serration?",
		Answer:     "Serration adds base damage.",
		Suggestion: "+165% base damage at max rank.",
	}); err != nil {
		t.Fatal(err)
	}

	got, err := store.SuggestionsFor(ctx, []string{messageID, messageID, "999999999012345678"})
	if err != nil {
		t.Fatal(err)
	}
	list := got[messageID]
	if len(list) != 2 {
		t.Fatalf("suggestions = %#v", got)
	}
	byUser := make(map[string]string, len(list))
	for _, suggestion := range list {
		byUser[suggestion.UserID] = suggestion.Suggestion
	}
	if byUser["223456789012345678"] != "At max rank it is +165%." {
		t.Fatalf("alice suggestion was not replaced: %#v", list)
	}
	if byUser["323456789012345678"] != "+165% base damage at max rank." {
		t.Fatalf("bob suggestion missing: %#v", list)
	}
	if list[0].CreatedAt.IsZero() || list[0].UpdatedAt.IsZero() {
		t.Fatalf("timestamps = %#v", list[0])
	}
	if _, ok := got["999999999012345678"]; ok {
		t.Fatal("unexpected suggestions for an unrelated message")
	}
}

func TestSaveSuggestionRejectsEmpty(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SaveSuggestion(context.Background(), AnswerSuggestion{
		MessageID: "123456789012345678",
		UserID:    "223456789012345678",
	}); err == nil {
		t.Fatal("expected an empty suggestion to fail")
	}
}

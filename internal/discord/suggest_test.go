package discord

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestSuggestionMessageID(t *testing.T) {
	if got, ok := suggestionMessageID("suggest:123456789012345678", suggestionButtonPrefix); !ok || got != "123456789012345678" {
		t.Fatalf("got %q, %v", got, ok)
	}
	if _, ok := suggestionMessageID("other:123", suggestionButtonPrefix); ok {
		t.Fatal("unrelated custom id matched")
	}
	if _, ok := suggestionMessageID("suggest:", suggestionButtonPrefix); ok {
		t.Fatal("empty id matched")
	}
}

func TestModalValue(t *testing.T) {
	components := []discordgo.MessageComponent{
		&discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			&discordgo.TextInput{CustomID: suggestionInputID, Value: "Serration gives 165%."},
		}},
	}
	if got := modalValue(components, suggestionInputID); got != "Serration gives 165%." {
		t.Fatalf("modal value = %q", got)
	}
	if got := modalValue(components, "other"); got != "" {
		t.Fatalf("unexpected value for another input: %q", got)
	}
}

func TestSuggestionEmbed(t *testing.T) {
	embed := suggestionEmbed("What is Serration?", "It gives 165% base damage.", "alice")
	if embed.Title != "Suggested answer" {
		t.Fatalf("title = %q", embed.Title)
	}
	if len(embed.Fields) != 3 {
		t.Fatalf("fields = %#v", embed.Fields)
	}
	if embed.Fields[0].Name != "Question" || embed.Fields[1].Name != "Suggested answer" || embed.Fields[2].Name != "Submitted by" {
		t.Fatalf("fields = %#v", embed.Fields)
	}
	if !strings.Contains(embed.Fields[1].Value, "165%") {
		t.Fatalf("suggestion = %q", embed.Fields[1].Value)
	}
	if embed.Footer == nil || !strings.Contains(embed.Footer.Text, "not a verified answer") {
		t.Fatalf("footer = %#v", embed.Footer)
	}
}

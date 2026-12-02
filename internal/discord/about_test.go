package discord

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/metruzanca/sherpa/internal/config"
)

func TestAboutCommand(t *testing.T) {
	command := aboutCommand()
	if command.Name != aboutCommandName {
		t.Fatalf("command name = %q", command.Name)
	}
	if command.Description == "" {
		t.Fatal("about command needs a description")
	}
	if len(command.Options) != 0 {
		t.Fatalf("about command should not take options: %#v", command.Options)
	}
}

func TestAboutEmbed(t *testing.T) {
	profile := &config.Profile{Game: config.GameConfig{
		Name:        "warframe",
		DisplayName: "Warframe",
	}}
	embed := aboutEmbed(profile, "helper", true)

	if embed.Title == "" {
		t.Fatal("expected a title")
	}
	if !strings.Contains(embed.Description, "Warframe questions") {
		t.Fatalf("unexpected description %q", embed.Description)
	}
	for _, name := range []string{"Ask a question", "Item stats", "Limits", "Access"} {
		if _, ok := embedField(embed, name); !ok {
			t.Errorf("missing %q field", name)
		}
	}
	if value, _ := embedField(embed, "Access"); !strings.Contains(value, "helper") {
		t.Fatalf("access field should name the contact: %q", value)
	}
	if embed.Footer == nil || embed.Footer.Text != "Beta build" {
		t.Fatalf("unexpected footer: %#v", embed.Footer)
	}
}

func TestAboutEmbedFallbacks(t *testing.T) {
	embed := aboutEmbed(nil, "", false)
	if !strings.Contains(embed.Description, "game questions") {
		t.Fatalf("unexpected description %q", embed.Description)
	}
	if embed.Title == "" {
		t.Fatal("expected a title without a profile")
	}
	if embed.Footer != nil {
		t.Fatalf("no footer expected outside beta: %#v", embed.Footer)
	}
	if value, _ := embedField(embed, "Access"); strings.Contains(value, "contact") {
		t.Fatalf("access field should not name an empty contact: %q", value)
	}
}

func TestAboutEmbedUsesGameNameFallback(t *testing.T) {
	profile := &config.Profile{Game: config.GameConfig{Name: "warframe"}}
	embed := aboutEmbed(profile, "", false)
	if !strings.Contains(embed.Description, "warframe questions") {
		t.Fatalf("expected the game name fallback, got %q", embed.Description)
	}
}

func TestInteractionNames(t *testing.T) {
	member := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		Member: &discordgo.Member{
			Nick: "Nickname",
			User: &discordgo.User{
				ID:         testUserID,
				Username:   "tester",
				GlobalName: "Global Name",
			},
		},
	}}
	if got := interactionUserName(member); got != "tester" {
		t.Fatalf("username = %q", got)
	}
	if got := interactionDisplayName(member); got != "Nickname" {
		t.Fatalf("display name = %q", got)
	}

	user := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		User: &discordgo.User{ID: testUserID, Username: "tester", GlobalName: "Global Name"},
	}}
	if got := interactionUserName(user); got != "tester" {
		t.Fatalf("username = %q", got)
	}
	if got := interactionDisplayName(user); got != "Global Name" {
		t.Fatalf("display name = %q", got)
	}

	empty := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{}}
	if got := interactionUserName(empty); got != "" {
		t.Fatalf("username = %q", got)
	}
	if got := interactionDisplayName(empty); got != "" {
		t.Fatalf("display name = %q", got)
	}
}

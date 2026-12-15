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
	if !strings.Contains(embed.Description, "wiki bot") {
		t.Fatalf("description should say what the bot is: %q", embed.Description)
	}
	if !strings.Contains(embed.Description, "facts") || !strings.Contains(embed.Description, "opinions") {
		t.Fatalf("description should set the facts and opinions expectation: %q", embed.Description)
	}
	for _, name := range []string{"Ask a question", "Item stats", "Opinions", "Limits", "Access", "Contributing", "Screenshots"} {
		if _, ok := embedField(embed, name); !ok {
			t.Errorf("missing %q field", name)
		}
	}
	if value, _ := embedField(embed, "Ask a question"); !strings.Contains(value, "/ask") {
		t.Fatalf("ask field should name the /ask command: %q", value)
	}
	if value, _ := embedField(embed, "Opinions"); !strings.Contains(value, "gives a recommendation") {
		t.Fatalf("opinions field should name curated guides: %q", value)
	}
	if value, _ := embedField(embed, "Contributing"); !strings.Contains(value, sourceURL) || !strings.Contains(value, "curated/warframe") {
		t.Fatalf("contributing field should link the repo and the guide folder: %q", value)
	}
	if value, _ := embedField(embed, "Contributing"); !strings.Contains(value, "helper") {
		t.Fatalf("contributing field should offer the Discord contact: %q", value)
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
	if !strings.Contains(embed.Description, "wiki bot") {
		t.Fatalf("unexpected description %q", embed.Description)
	}
	if strings.Contains(embed.Description, "Warframe") {
		t.Fatalf("no profile should mean no game name: %q", embed.Description)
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
	if value, _ := embedField(embed, "Contributing"); strings.Contains(value, "DM") {
		t.Fatalf("contributing field should not offer an empty contact: %q", value)
	}
}

func TestAboutEmbedUsesGameNameFallback(t *testing.T) {
	profile := &config.Profile{Game: config.GameConfig{Name: "warframe"}}
	embed := aboutEmbed(profile, "", false)
	if !strings.Contains(embed.Description, "warframe wiki bot") {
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

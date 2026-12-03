package discord

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/metruzanca/sherpa/internal/kb"
)

func intPtr(value int) *int {
	return &value
}

func TestInteractionFromBot(t *testing.T) {
	if !interactionFromBot(&discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			Member: &discordgo.Member{User: &discordgo.User{Bot: true}},
		},
	}) {
		t.Fatal("expected member bot to be detected")
	}
	if !interactionFromBot(&discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			User: &discordgo.User{Bot: true},
		},
	}) {
		t.Fatal("expected user bot to be detected")
	}
	if interactionFromBot(&discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			Member: &discordgo.Member{User: &discordgo.User{Bot: false}},
		},
	}) {
		t.Fatal("human member should not be treated as a bot")
	}
	if interactionFromBot(&discordgo.InteractionCreate{Interaction: &discordgo.Interaction{}}) {
		t.Fatal("empty interaction should not be treated as a bot")
	}
}

func embedField(embed *discordgo.MessageEmbed, name string) (string, bool) {
	for _, field := range embed.Fields {
		if field.Name == name {
			return field.Value, true
		}
	}
	return "", false
}

func TestLookupCommand(t *testing.T) {
	command := lookupCommand()
	if command.Name != lookupCommandName {
		t.Fatalf("command name = %q", command.Name)
	}
	if len(command.Options) != 1 {
		t.Fatalf("expected one option, got %d", len(command.Options))
	}
	option := command.Options[0]
	if option.Name != "item" || option.Type != discordgo.ApplicationCommandOptionString {
		t.Fatalf("unexpected option: %#v", option)
	}
	if !option.Required || !option.Autocomplete {
		t.Fatal("item option must be required and autocompleted")
	}
}

func TestOptionString(t *testing.T) {
	options := []*discordgo.ApplicationCommandInteractionDataOption{
		{Name: "item", Value: "  Primed Continuity  "},
	}
	value, ok := optionString(options, "item")
	if !ok || value != "Primed Continuity" {
		t.Fatalf("optionString = %q, %v", value, ok)
	}
	if _, ok := optionString(options, "other"); ok {
		t.Fatal("unexpected option match")
	}
}

func TestItemEmbedWeapon(t *testing.T) {
	item := kb.Item{
		Name:        "Soma Prime",
		Category:    "Primary",
		ItemType:    "Rifle",
		MasteryRank: intPtr(7),
		WikiURL:     "https://wiki.warframe.com/w/Soma_Prime",
		ImageURL:    "https://wiki.warframe.com/images/SomaPrime.png",
		Stats: map[string]float64{
			"total_damage":    12,
			"crit_chance":     30,
			"crit_multiplier": 3,
			"status_chance":   10,
			"fire_rate":       15,
			"magazine_size":   200,
			"reload_time":     3,
			"multishot":       1,
			"accuracy":        28.5714,
		},
		Units: map[string]string{
			"crit_chance":     "%",
			"crit_multiplier": "x",
			"status_chance":   "%",
			"fire_rate":       "attacks/sec",
			"reload_time":     "s",
		},
	}
	embed := itemEmbed(item)
	if embed.Title != "Soma Prime" || embed.URL != item.WikiURL {
		t.Fatalf("unexpected title or URL: %#v", embed)
	}
	if embed.Description != "Primary · Rifle" {
		t.Fatalf("unexpected description %q", embed.Description)
	}
	if embed.Footer == nil || embed.Footer.Text != "WFCD item data" {
		t.Fatalf("unexpected footer: %#v", embed.Footer)
	}
	if embed.Thumbnail != nil {
		t.Fatalf("weapon cards should not use a thumbnail: %#v", embed.Thumbnail)
	}
	if embed.Image != nil {
		t.Fatalf("weapon cards should not use an image: %#v", embed.Image)
	}

	want := map[string]string{
		"Total Damage":  "12",
		"Crit Chance":   "30%",
		"Crit Damage":   "3x",
		"Status Chance": "10%",
		"Fire Rate":     "15 attacks/sec",
		"Magazine":      "200",
		"Reload":        "3s",
		"Multishot":     "1",
		"Accuracy":      "28.57",
		"Mastery":       "7",
	}
	for name, value := range want {
		got, ok := embedField(embed, name)
		if !ok || got != value {
			t.Errorf("%s = %q, %v, want %q", name, got, ok, value)
		}
	}
}

func TestItemEmbedModImage(t *testing.T) {
	item := kb.Item{
		Name:     "Primed Convulsion",
		Category: "Mods",
		ItemType: "Secondary Mod",
		Rarity:   "Legendary",
		Tradable: true,
		WikiURL:  "https://wiki.warframe.com/w/Primed_Convulsion",
		ImageURL: "https://wiki.warframe.com/images/PrimedConvulsionMod.png",
		Effects:  []string{"+165% <DT_ELECTRICITY_COLOR>Electricity"},
		Stats: map[string]float64{
			"max_rank":   10,
			"base_drain": 6,
		},
		Units: map[string]string{},
	}
	embed := itemEmbed(item)
	if embed.Title != "Primed Convulsion" || embed.URL != item.WikiURL {
		t.Fatalf("unexpected title or URL: %#v", embed)
	}
	if embed.Image == nil || embed.Image.URL != item.ImageURL {
		t.Fatalf("unexpected image: %#v", embed.Image)
	}
	if embed.Thumbnail != nil {
		t.Fatalf("image mods should not use a thumbnail: %#v", embed.Thumbnail)
	}
	if embed.Description != "" || len(embed.Fields) != 0 || embed.Footer != nil {
		t.Fatalf("image mods should only show the title and image: %#v", embed)
	}
}

func TestItemEmbedModWithoutImage(t *testing.T) {
	item := kb.Item{
		Name:     "Unfused Artifact",
		Category: "Mods",
		ItemType: "Plexus Mod",
		Rarity:   "Common",
		WikiURL:  "https://wiki.warframe.com/w/Unfused_Artifact",
		Effects:  []string{"+10% Something"},
		Stats: map[string]float64{
			"max_rank":   3,
			"base_drain": 4,
		},
		Units: map[string]string{},
	}
	embed := itemEmbed(item)
	if embed.Description != "Plexus Mod · Common" {
		t.Fatalf("unexpected description %q", embed.Description)
	}
	if value, ok := embedField(embed, "At Max Rank"); !ok || value != "+10% Something" {
		t.Fatalf("unexpected effects field: %q, %v", value, ok)
	}
	if value, ok := embedField(embed, "Max Rank"); !ok || value != "3" {
		t.Fatalf("unexpected max rank field: %q, %v", value, ok)
	}
	if value, ok := embedField(embed, "Base Drain"); !ok || value != "4" {
		t.Fatalf("unexpected drain field: %q, %v", value, ok)
	}
	if embed.Image != nil || embed.Thumbnail != nil {
		t.Fatalf("mod without an image should use the text card: %#v", embed)
	}
}

func TestItemEmbedWarframe(t *testing.T) {
	item := kb.Item{
		Name:        "Rhino Prime",
		Category:    "Warframes",
		ItemType:    "Warframe",
		MasteryRank: intPtr(0),
		Stats: map[string]float64{
			"health":       270,
			"shield":       455,
			"armor":        290,
			"energy":       100,
			"sprint_speed": 1,
		},
		Units: map[string]string{},
	}
	embed := itemEmbed(item)
	if embed.Description != "Warframe" {
		t.Fatalf("unexpected description %q", embed.Description)
	}
	want := map[string]string{
		"Health":       "270",
		"Shield":       "455",
		"Armor":        "290",
		"Energy":       "100",
		"Sprint Speed": "1",
		"Mastery":      "0",
	}
	for name, value := range want {
		got, ok := embedField(embed, name)
		if !ok || got != value {
			t.Errorf("%s = %q, %v, want %q", name, got, ok, value)
		}
	}
}

func TestItemEmbedNoStats(t *testing.T) {
	embed := itemEmbed(kb.Item{Name: "Balla", Category: "Melee", ItemType: "Zaw Component"})
	if !strings.Contains(embed.Description, "No stats available for this item.") {
		t.Fatalf("unexpected description %q", embed.Description)
	}
	if len(embed.Fields) != 0 {
		t.Fatalf("unexpected fields: %#v", embed.Fields)
	}
}

func TestCleanEffects(t *testing.T) {
	got := cleanEffects([]string{"+165% <DT_ELECTRICITY_COLOR>Electricity", " ", "+55% Ability Duration"})
	want := "+165% Electricity\n+55% Ability Duration"
	if got != want {
		t.Fatalf("cleanEffects = %q, want %q", got, want)
	}
}

func TestItemEmbedUnreleased(t *testing.T) {
	item := kb.Item{
		Name:       "Primed Streamline",
		Category:   "Mods",
		ItemType:   "Warframe Mod",
		WikiURL:    "https://wiki.warframe.com/w/Primed_Streamline",
		ImageURL:   "https://wiki.warframe.com/images/PrimedStreamlineMod.png",
		Unreleased: true,
	}
	embed := itemEmbed(item)
	if embed.Footer == nil || !strings.Contains(embed.Footer.Text, "not obtainable") {
		t.Fatalf("expected an unreleased footer: %#v", embed.Footer)
	}
}

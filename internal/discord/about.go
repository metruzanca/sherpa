package discord

import (
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/config"
)

const (
	aboutCommandName = "about"
	aboutColor       = 0x5865f2
)

func aboutCommand() *discordgo.ApplicationCommand {
	return guildCommand(&discordgo.ApplicationCommand{
		Name:        aboutCommandName,
		Description: "Show what the bot can do",
	})
}

func (b *Bot) handleAbout(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{aboutEmbed(b.Profile, b.Config.AccessContact, b.Config.BetaMode)},
			AllowedMentions: &discordgo.MessageAllowedMentions{
				Parse: []discordgo.AllowedMentionType{},
			},
		},
	}); err != nil {
		log.Error("cannot send about card", "err", err, "guild", i.GuildID, "channel", i.ChannelID)
		return
	}
	log.Info("about served",
		"guild", i.GuildID,
		"name", guildName(s, i.GuildID),
		"channel", i.ChannelID,
		"user", interactionUserID(i),
	)
}

// aboutEmbed describes the bot's capabilities and its limits. The game name
// comes from the profile so the core stays game-agnostic.
func aboutEmbed(profile *config.Profile, contact string, beta bool) *discordgo.MessageEmbed {
	name := config.BotName()
	game := gameName(profile)

	description := fmt.Sprintf("%s is a wiki bot: strong on facts, weak on opinions. Niche gear that is secretly great may not get its due.", name)
	if game != "" {
		description = fmt.Sprintf("%s is a %s wiki bot: strong on facts, weak on opinions. Niche gear that is secretly great may not get its due.", name, game)
	}

	fields := []*discordgo.MessageEmbedField{
		{
			Name:  "Ask a question",
			Value: "Mention the bot or reply to one of its messages in a channel, or run `/ask` where the app is installed, including DMs with a user install. Answers cite the sources they use.",
		},
		{
			Name:  "Why an answer",
			Value: "React with ❓ on any of its answers to see whether a source was missing, retrieval missed it, or the answer had it and used it wrong. Anyone with access can use it.",
		},
		{
			Name:  "Item stats",
			Value: "`/lookup item:<name>` shows a card with current stats, straight from item data. No model involved.",
		},
		{
			Name:  "Opinions",
			Value: "Where Sherpa has a guide for the gear, it gives a recommendation instead of a generic summary, and that list grows as guides are added.",
		},
		{
			Name:  "Memory",
			Value: "The bot remembers a few personal details you share, like your platform or main, so it does not ask twice. They are treated as personal context, never as game facts. Use `/memory` to see or clear them.",
		},
		{
			Name:  "Limits",
			Value: "Answers come only from curated sources, so a missing topic gets a refusal instead of a guess. Prices come from live warframe.market listings, with the Sellers tab as the normal value. Check anything you plan to trade.",
		},
	}

	access := "This server needs an allowed role to use commands."
	if trimmed := strings.TrimSpace(contact); trimmed != "" {
		access = fmt.Sprintf("This server needs an allowed role to use commands. Ask a server admin, or contact %s.", trimmed)
	}
	fields = append(fields, &discordgo.MessageEmbedField{Name: "Access", Value: access})

	contributing := fmt.Sprintf("Answers get better when people write guides. Guides live in `curated/warframe/` in the [project repository](%s). Corrections and new guides are welcome.", sourceURL)
	if trimmed := strings.TrimSpace(contact); trimmed != "" {
		contributing = fmt.Sprintf("Answers get better when people write guides. Guides live in `curated/warframe/` in the [project repository](%s). Corrections and new guides are welcome, and if GitHub is unfamiliar, just DM %s.", sourceURL, trimmed)
	}
	fields = append(fields, &discordgo.MessageEmbedField{Name: "Contributing", Value: contributing})
	fields = append(fields, &discordgo.MessageEmbedField{
		Name:  "Screenshots",
		Value: "The model can read screenshots. Attach one to a mention, or reply to an image and mention Sherpa. Build critique from a screenshot alone is the direction, but the guides are not written for it yet, so the advice may be rough. Worth a try if you want a second pair of eyes.",
	})

	footer := ""
	if beta {
		footer = "Beta build"
	}

	embed := &discordgo.MessageEmbed{
		Title:       name,
		Description: description,
		Color:       aboutColor,
		Fields:      fields,
	}
	if footer != "" {
		embed.Footer = &discordgo.MessageEmbedFooter{Text: footer}
	}
	return embed
}

func gameName(profile *config.Profile) string {
	if profile == nil {
		return ""
	}
	if name := strings.TrimSpace(profile.Game.DisplayName); name != "" {
		return name
	}
	return strings.TrimSpace(profile.Game.Name)
}

package discord

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/charmbracelet/log"
)

const memoryCommandName = "memory"

func memoryCommand() *discordgo.ApplicationCommand {
	return guildCommand(&discordgo.ApplicationCommand{
		Name:        memoryCommandName,
		Description: "View or clear what the bot remembers about you",
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionString,
				Name:        "action",
				Description: "View saved facts or clear them",
				Required:    true,
				Choices: []*discordgo.ApplicationCommandOptionChoice{
					{Name: "view", Value: "view"},
					{Name: "clear", Value: "clear"},
				},
			},
		},
	})
}

func (b *Bot) handleMemory(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if b.Memory == nil {
		b.respondInteractionError(s, i, "Memory is not available right now.")
		return
	}
	action, _ := optionString(i.ApplicationCommandData().Options, "action")
	userID := interactionUserID(i)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "clear":
		if err := b.Memory.ClearMemory(ctx, userID); err != nil {
			log.Error("cannot clear user memory", "err", err, "user", userID, "guild", i.GuildID)
			b.respondInteractionError(s, i, "I couldn't clear that just now. Try again in a moment.")
			return
		}
		b.respondInteractionNote(s, i, "Cleared. I won't remember anything from our earlier conversations.")
		log.Info("user memory cleared", "user", userID, "guild", i.GuildID)
	case "view":
		facts, err := b.Memory.UserFacts(ctx, userID, b.Config.MemoryMaxFacts, b.Config.MemoryMaxChars)
		if err != nil {
			log.Error("cannot read user memory", "err", err, "user", userID, "guild", i.GuildID)
			b.respondInteractionError(s, i, "I couldn't read that just now. Try again in a moment.")
			return
		}
		if len(facts) == 0 {
			b.respondInteractionNote(s, i, "I don't have anything saved about you yet. Tell me something lasting, like your platform or main, and I'll keep it.")
			return
		}
		var out strings.Builder
		out.WriteString("Here's what I remember about you:\n")
		for _, fact := range facts {
			fmt.Fprintf(&out, "- %s\n", fact)
		}
		out.WriteString("\nUse `/memory action:clear` to remove it.")
		b.respondInteractionNote(s, i, out.String())
	default:
		b.respondInteractionError(s, i, "Pick view or clear and try again.")
	}
}

// respondInteractionNote sends an ephemeral message that is only visible to the
// user who ran the command.
func (b *Bot) respondInteractionNote(s *discordgo.Session, i *discordgo.InteractionCreate, message string) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: message,
			Flags:   discordgo.MessageFlagsEphemeral,
			AllowedMentions: &discordgo.MessageAllowedMentions{
				Parse: []discordgo.AllowedMentionType{},
			},
		},
	}); err != nil {
		log.Error("cannot send interaction note", "err", err, "channel", i.ChannelID)
	}
}

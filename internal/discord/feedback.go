package discord

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/charmbracelet/log"
)

const (
	answerUpID    = "answer:up"
	answerDownID  = "answer:down"
	answerTraceID = "answer:trace"

	feedbackOpenPrefix  = "feedback:"
	feedbackModalPrefix = "feedback-modal:"
	feedbackInputID     = "feedback"
)

// answerComponents returns the action row attached to a public answer message.
func answerComponents(ratingsEnabled bool) []discordgo.MessageComponent {
	buttons := make([]discordgo.MessageComponent, 0, 3)
	if ratingsEnabled {
		buttons = append(buttons,
			discordgo.Button{
				Label:    "Helpful",
				Emoji:    &discordgo.ComponentEmoji{Name: "👍"},
				Style:    discordgo.SuccessButton,
				CustomID: answerUpID,
			},
			discordgo.Button{
				Label:    "Wrong",
				Emoji:    &discordgo.ComponentEmoji{Name: "👎"},
				Style:    discordgo.DangerButton,
				CustomID: answerDownID,
			},
		)
	}
	buttons = append(buttons, discordgo.Button{
		Label:    "Why this answer?",
		Style:    discordgo.SecondaryButton,
		CustomID: answerTraceID,
	})
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: buttons},
	}
}

// answerActions returns the action row for this bot's current config.
func (b *Bot) answerActions() []discordgo.MessageComponent {
	return answerComponents(b.Config.RatingsEnabled && b.Ratings != nil)
}

// onAnswerButton handles the buttons attached to an answer message.
func (b *Bot) onAnswerButton(s *discordgo.Session, i *discordgo.InteractionCreate, customID string) {
	if !b.authorizeComponent(s, i) {
		return
	}
	switch customID {
	case answerUpID:
		b.onVoteButton(s, i, "up")
	case answerDownID:
		b.onVoteButton(s, i, "down")
	case answerTraceID:
		b.serveTraceInteraction(s, i)
	}
}

// onVoteButton records the vote and, for a down vote, prompts the user with an
// ephemeral message that leads to the feedback modal.
func (b *Bot) onVoteButton(s *discordgo.Session, i *discordgo.InteractionCreate, vote string) {
	if !b.Config.RatingsEnabled || b.Ratings == nil {
		b.respondInteractionError(s, i, "Ratings are not available right now.")
		return
	}
	messageID := interactionMessageID(i)
	if messageID == "" {
		b.respondInteractionError(s, i, "I can't find the answer this belongs to.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	recorded, err := b.Ratings.SetResponseRating(ctx, messageID, vote, interactionUserID(i))
	cancel()
	if err != nil {
		log.Error("cannot store response rating", "err", err, "message", messageID, "vote", vote, "guild", i.GuildID)
		b.respondInteractionError(s, i, "I couldn't save that. Try again in a moment.")
		return
	}
	if !recorded {
		b.respondInteractionError(s, i, "I can't find the answer this belongs to.")
		return
	}
	log.Info("answer rated",
		"message", messageID,
		"vote", vote,
		"guild", i.GuildID,
		"channel", i.ChannelID,
		"user", interactionUserID(i),
	)
	if vote == "down" {
		b.respondInteractionPrompt(s, i,
			"Please tell us why this is wrong.",
			[]discordgo.MessageComponent{feedbackPromptRow(messageID)},
		)
		return
	}
	b.respondInteractionPrompt(s, i, "Thanks for the feedback.", nil)
}

// feedbackPromptRow is the button on the ephemeral down-vote message. Pressing
// it opens the feedback modal.
func feedbackPromptRow(messageID string) discordgo.ActionsRow {
	return discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{
			Label:    "Tell us what's wrong",
			Style:    discordgo.PrimaryButton,
			CustomID: feedbackOpenPrefix + messageID,
		},
	}}
}

// onFeedbackButton opens the feedback modal from the ephemeral prompt.
func (b *Bot) onFeedbackButton(s *discordgo.Session, i *discordgo.InteractionCreate, customID string) {
	messageID, ok := componentMessageID(customID, feedbackOpenPrefix)
	if !ok {
		return
	}
	if !b.authorizeComponent(s, i) {
		return
	}
	if err := s.InteractionRespond(i.Interaction, feedbackModal(messageID)); err != nil {
		log.Warn("cannot open feedback modal", "err", err, "guild", i.GuildID, "channel", i.ChannelID)
	}
}

// feedbackModal builds the private correction form for one answer.
func feedbackModal(messageID string) *discordgo.InteractionResponse {
	return feedbackModalResponse(
		feedbackModalPrefix+messageID,
		"What's wrong with this answer?",
		"What is wrong, and what should it say?",
		"Tell us what the answer should say instead.",
		feedbackInputID,
	)
}

// onFeedbackSubmit saves the private feedback for review and confirms it to the
// author. Unlike a trace suggestion, it is not posted in the channel.
func (b *Bot) onFeedbackSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, messageID string) {
	if !b.authorizeComponent(s, i) {
		return
	}
	text := strings.TrimSpace(modalValue(i.ModalSubmitData().Components, feedbackInputID))
	if len([]rune(text)) < 3 {
		b.respondInteractionError(s, i, "Write what is wrong first.")
		return
	}
	if len([]rune(text)) > suggestionMaxChars {
		b.respondInteractionError(s, i, fmt.Sprintf("Keep the feedback under %d characters.", suggestionMaxChars))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := b.recordSuggestion(ctx, i, messageID, text); err != nil {
		if errors.Is(err, errSuggestionUnavailable) {
			b.respondInteractionError(s, i, "Feedback is not available right now.")
			return
		}
		b.reportSuggestionError(s, i, messageID, err)
		return
	}
	b.respondInteractionPrompt(s, i, "Saved. Thanks for helping improve the answers.", nil)
	log.Info("answer feedback",
		"guild", i.GuildID,
		"channel", i.ChannelID,
		"message", messageID,
		"user", interactionUserID(i),
		"chars", len([]rune(text)),
	)
}

// respondInteractionPrompt sends an ephemeral message to the user who
// triggered the component interaction.
func (b *Bot) respondInteractionPrompt(s *discordgo.Session, i *discordgo.InteractionCreate, content string, components []discordgo.MessageComponent) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content:         content,
			Flags:           discordgo.MessageFlagsEphemeral,
			Components:      components,
			AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
		},
	}); err != nil {
		log.Error("cannot send interaction prompt", "err", err, "guild", i.GuildID, "channel", i.ChannelID)
	}
}

// interactionMessageID returns the message a component is attached to.
func interactionMessageID(i *discordgo.InteractionCreate) string {
	if i == nil || i.Message == nil {
		return ""
	}
	return i.Message.ID
}

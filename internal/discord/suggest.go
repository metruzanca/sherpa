package discord

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/kb"
)

const (
	suggestionButtonPrefix = "suggest:"
	suggestionModalPrefix  = "suggest-modal:"
	suggestionInputID      = "suggestion"
	suggestionMaxChars     = 1000
	suggestionColor        = 0x22c55e
)

var (
	errSuggestionUnavailable = errors.New("suggestions are not available")
	errSuggestionNoAnswer    = errors.New("answer not found")
)

// componentMessageID reads an answer message id out of a component custom id.
func componentMessageID(customID, prefix string) (string, bool) {
	if !strings.HasPrefix(customID, prefix) {
		return "", false
	}
	id := strings.TrimSpace(strings.TrimPrefix(customID, prefix))
	if id == "" {
		return "", false
	}
	return id, true
}

// onMessageComponent routes answer buttons, feedback buttons, and the
// suggestion button on a trace message. It never relies on slash commands.
func (b *Bot) onMessageComponent(s *discordgo.Session, i *discordgo.InteractionCreate) {
	customID := i.MessageComponentData().CustomID
	switch {
	case customID == answerUpID || customID == answerDownID || customID == answerTraceID:
		b.onAnswerButton(s, i, customID)
	case strings.HasPrefix(customID, feedbackOpenPrefix):
		b.onFeedbackButton(s, i, customID)
	case strings.HasPrefix(customID, suggestionButtonPrefix):
		b.onSuggestionButton(s, i, customID)
	}
}

// onSuggestionButton opens the suggestion modal from a trace message.
func (b *Bot) onSuggestionButton(s *discordgo.Session, i *discordgo.InteractionCreate, customID string) {
	messageID, ok := componentMessageID(customID, suggestionButtonPrefix)
	if !ok {
		return
	}
	if !allow(b.suggest, interactionUserID(i)) {
		b.respondInteractionError(s, i, "One at a time. Try that again in a moment.")
		return
	}
	if !b.authorizeComponent(s, i) {
		return
	}
	if err := s.InteractionRespond(i.Interaction, feedbackModalResponse(
		suggestionModalPrefix+messageID,
		"Submit a correct answer",
		"What should the answer be?",
		"This will be posted in the channel for others to see.",
		suggestionInputID,
	)); err != nil {
		log.Warn("cannot open suggestion modal", "err", err, "guild", i.GuildID, "channel", i.ChannelID)
	}
}

// modalResponse builds a one-input modal response.
func feedbackModalResponse(customID, title, label, placeholder, inputID string) *discordgo.InteractionResponse {
	return &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID: customID,
			Title:    title,
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{Components: []discordgo.MessageComponent{
					discordgo.TextInput{
						CustomID:    inputID,
						Label:       label,
						Style:       discordgo.TextInputParagraph,
						Placeholder: placeholder,
						Required:    true,
						MinLength:   3,
						MaxLength:   suggestionMaxChars,
					},
				}},
			},
		},
	}
}

// onModalSubmit handles both the suggestion modal and the answer feedback
// modal.
func (b *Bot) onModalSubmit(s *discordgo.Session, i *discordgo.InteractionCreate) {
	customID := i.ModalSubmitData().CustomID
	if messageID, ok := componentMessageID(customID, suggestionModalPrefix); ok {
		b.onSuggestionSubmit(s, i, messageID)
		return
	}
	if messageID, ok := componentMessageID(customID, feedbackModalPrefix); ok {
		b.onFeedbackSubmit(s, i, messageID)
	}
}

// onSuggestionSubmit saves the suggestion, confirms to the author, and posts
// it under the trace so the channel can see it and avoid repeats.
func (b *Bot) onSuggestionSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, messageID string) {
	if !b.authorizeComponent(s, i) {
		return
	}
	text := strings.TrimSpace(modalValue(i.ModalSubmitData().Components, suggestionInputID))
	if len([]rune(text)) < 3 {
		b.respondInteractionError(s, i, "Write what the answer should be first.")
		return
	}
	if len([]rune(text)) > suggestionMaxChars {
		b.respondInteractionError(s, i, fmt.Sprintf("Keep the suggestion under %d characters.", suggestionMaxChars))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	question, err := b.recordSuggestion(ctx, i, messageID, text)
	if err != nil {
		b.reportSuggestionError(s, i, messageID, err)
		return
	}
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "Saved. It is posted in the channel for others to see.",
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	}); err != nil {
		log.Warn("cannot confirm suggestion", "err", err, "guild", i.GuildID, "channel", i.ChannelID)
	}
	author := interactionDisplayName(i)
	if author == "" {
		author = interactionUserName(i)
	}
	b.postSuggestion(s, i, question, text, author)
	log.Info("answer suggestion",
		"guild", i.GuildID,
		"channel", i.ChannelID,
		"message", messageID,
		"user", interactionUserID(i),
		"chars", len([]rune(text)),
	)
}

// recordSuggestion stores one user's text for an answer and returns the
// question it belongs to.
func (b *Bot) recordSuggestion(ctx context.Context, i *discordgo.InteractionCreate, messageID, text string) (string, error) {
	if b.Store == nil {
		return "", errSuggestionUnavailable
	}
	question, answer := b.suggestionContext(ctx, messageID)
	if strings.TrimSpace(question) == "" && strings.TrimSpace(answer) == "" {
		return "", errSuggestionNoAnswer
	}
	author := interactionDisplayName(i)
	if author == "" {
		author = interactionUserName(i)
	}
	if err := b.Store.SaveSuggestion(ctx, kb.AnswerSuggestion{
		MessageID:  messageID,
		GuildID:    i.GuildID,
		ChannelID:  i.ChannelID,
		UserID:     interactionUserID(i),
		UserName:   author,
		Question:   question,
		Answer:     answer,
		Suggestion: text,
	}); err != nil {
		return "", fmt.Errorf("cannot save suggestion: %w", err)
	}
	return question, nil
}

// reportSuggestionError maps a record failure to an ephemeral message.
func (b *Bot) reportSuggestionError(s *discordgo.Session, i *discordgo.InteractionCreate, messageID string, err error) {
	switch {
	case errors.Is(err, errSuggestionUnavailable):
		b.respondInteractionError(s, i, "Suggestions are not available right now.")
	case errors.Is(err, errSuggestionNoAnswer):
		b.respondInteractionError(s, i, "I can't find the answer this belongs to.")
	default:
		log.Error("cannot save suggestion", "err", err, "guild", i.GuildID, "message", messageID, "user", interactionUserID(i))
		b.respondInteractionError(s, i, "I couldn't save that. Try again in a moment.")
	}
}

// postSuggestion replies under the trace message. If the trace is gone, it
// posts in the channel instead.
func (b *Bot) postSuggestion(s *discordgo.Session, i *discordgo.InteractionCreate, question, suggestion, author string) {
	send := &discordgo.MessageSend{
		Embeds:          []*discordgo.MessageEmbed{suggestionEmbed(question, suggestion, author)},
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	}
	if i.Message != nil && i.Message.ID != "" {
		send.Reference = &discordgo.MessageReference{
			MessageID: i.Message.ID,
			ChannelID: i.ChannelID,
			GuildID:   i.GuildID,
		}
	}
	if _, err := s.ChannelMessageSendComplex(i.ChannelID, send); err != nil && send.Reference != nil {
		log.Warn("cannot reply with suggestion; posting without reference", "err", err, "guild", i.GuildID, "channel", i.ChannelID)
		send.Reference = nil
		if _, err := s.ChannelMessageSendComplex(i.ChannelID, send); err != nil {
			log.Warn("cannot post suggestion", "err", err, "guild", i.GuildID, "channel", i.ChannelID)
		}
	}
}

// suggestionContext finds the question and answer a suggestion belongs to.
func (b *Bot) suggestionContext(ctx context.Context, messageID string) (string, string) {
	if b.Store != nil {
		if trace, ok, err := b.Store.DebugTraceFor(ctx, messageID); err == nil && ok {
			return trace.Question, trace.Answer
		}
	}
	if b.Ratings != nil {
		if rating, ok, err := b.Ratings.ResponseRatingFor(ctx, messageID); err == nil && ok {
			return rating.Question, rating.Text
		}
	}
	return "", ""
}

// authorizeComponent applies the same gate as a normal Discord entry point:
// an authorized guild, its key, and an allowed member role.
func (b *Bot) authorizeComponent(s *discordgo.Session, i *discordgo.InteractionCreate) bool {
	if interactionFromBot(i) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	access, ok, err := b.guildAccess(ctx, i.GuildID)
	if err != nil {
		log.Error("cannot check guild access", "err", err, "guild", i.GuildID)
	}
	if !ok {
		b.respondInteractionError(s, i, b.denialMessage())
		return false
	}
	member := i.Member
	if member == nil {
		if fetched, err := s.GuildMember(i.GuildID, interactionUserID(i)); err == nil {
			member = fetched
		}
	}
	allowed, err := b.memberAllowed(i.GuildID, interactionUserID(i), member, access.AllowedRoles)
	if err != nil {
		log.Error("cannot check member roles", "err", err, "guild", i.GuildID, "user", interactionUserID(i))
		allowed = false
	}
	if !allowed {
		b.respondInteractionError(s, i, roleDenialMessage)
		return false
	}
	return true
}

// modalValue reads one text input out of a submitted modal.
func modalValue(components []discordgo.MessageComponent, customID string) string {
	for _, component := range components {
		row, ok := component.(*discordgo.ActionsRow)
		if !ok {
			continue
		}
		for _, child := range row.Components {
			input, ok := child.(*discordgo.TextInput)
			if !ok || input.CustomID != customID {
				continue
			}
			return input.Value
		}
	}
	return ""
}

// suggestionEmbed is the public message under the trace.
func suggestionEmbed(question, suggestion, author string) *discordgo.MessageEmbed {
	fields := make([]*discordgo.MessageEmbedField, 0, 3)
	if question = strings.TrimSpace(question); question != "" {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:  "Question",
			Value: truncateText(question, 500),
		})
	}
	fields = append(fields, &discordgo.MessageEmbedField{
		Name:  "Suggested answer",
		Value: truncateText(suggestion, suggestionMaxChars),
	})
	if author = strings.TrimSpace(author); author != "" {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:  "Submitted by",
			Value: truncateText(author, 100),
		})
	}
	return &discordgo.MessageEmbed{
		Title:  "Suggested answer",
		Color:  suggestionColor,
		Fields: fields,
		Footer: &discordgo.MessageEmbedFooter{Text: "A suggestion, not a verified answer."},
	}
}

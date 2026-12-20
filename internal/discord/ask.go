package discord

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/config"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
)

const (
	askCommandName = "ask"
	// User-installed apps are limited to five follow-up messages when the app
	// is not installed in the server. Editing the deferred response carries the
	// first chunk, and the rest fit in the follow-ups.
	maxAskChunks = 5
)

func askCommand() *discordgo.ApplicationCommand {
	integrationTypes := []discordgo.ApplicationIntegrationType{
		discordgo.ApplicationIntegrationGuildInstall,
		discordgo.ApplicationIntegrationUserInstall,
	}
	contexts := []discordgo.InteractionContextType{
		discordgo.InteractionContextGuild,
		discordgo.InteractionContextBotDM,
		discordgo.InteractionContextPrivateChannel,
	}
	return &discordgo.ApplicationCommand{
		Name:             askCommandName,
		Description:      "Ask a game question",
		IntegrationTypes: &integrationTypes,
		Contexts:         &contexts,
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionString,
				Name:        "question",
				Description: "What do you want to know?",
				Required:    true,
			},
		},
	}
}

// guildCommand keeps a command limited to the guild install and guild channel
// context, even when the app also supports user installs.
func guildCommand(command *discordgo.ApplicationCommand) *discordgo.ApplicationCommand {
	integrationTypes := []discordgo.ApplicationIntegrationType{
		discordgo.ApplicationIntegrationGuildInstall,
	}
	contexts := []discordgo.InteractionContextType{
		discordgo.InteractionContextGuild,
	}
	command.IntegrationTypes = &integrationTypes
	command.Contexts = &contexts
	return command
}

// commandsForScope clears global-only context fields when registering guild
// commands for local development. Discord rejects contexts and integration
// types on guild-scoped commands.
func commandsForScope(commands []*discordgo.ApplicationCommand, guildID string) []*discordgo.ApplicationCommand {
	if strings.TrimSpace(guildID) == "" {
		return commands
	}
	out := make([]*discordgo.ApplicationCommand, 0, len(commands))
	for _, command := range commands {
		if command == nil {
			continue
		}
		copied := *command
		copied.IntegrationTypes = nil
		copied.Contexts = nil
		out = append(out, &copied)
	}
	return out
}

// askEphemeral keeps user-installed answers private in guild channels. Answers
// in DMs, including user-install private channels, stay visible to everyone in
// the conversation, and guild-installed answers stay visible so feedback and
// trace work there.
func askEphemeral(i *discordgo.InteractionCreate) bool {
	if i == nil || i.Interaction == nil {
		return true
	}
	switch i.Context {
	case discordgo.InteractionContextBotDM, discordgo.InteractionContextPrivateChannel:
		return false
	case discordgo.InteractionContextGuild:
		_, guildInstalled := i.AuthorizingIntegrationOwners[discordgo.ApplicationIntegrationGuildInstall]
		return !guildInstalled
	default:
		return true
	}
}

func (b *Bot) userDenialMessage() string {
	return fmt.Sprintf(
		"Your Discord account isn't set up for %s yet. Use it in a server where you have an allowed role, or DM %s on Discord to get set up.",
		config.BotName(), b.Config.AccessContact,
	)
}

func (b *Bot) handleAsk(s *discordgo.Session, i *discordgo.InteractionCreate, access kb.GuildAccess, guildID string) {
	start := time.Now()
	userID := interactionUserID(i)
	prompt := ""
	if options := i.ApplicationCommandData().Options; len(options) > 0 {
		prompt, _ = optionString(options, "question")
	}
	if prompt == "" {
		b.respondInteractionError(s, i, "Ask a question and try again.")
		return
	}
	if !allow(b.limiter, userID) {
		b.respondInteractionError(s, i, "One at a time. Try that again in a moment.")
		return
	}
	if b.Retriever == nil || b.Agent == nil {
		b.respondInteractionError(s, i, "I can't answer questions right now.")
		return
	}

	ephemeral := askEphemeral(i)
	data := &discordgo.InteractionResponseData{}
	if ephemeral {
		data.Flags = discordgo.MessageFlagsEphemeral
	}
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: data,
	}); err != nil {
		log.Error("cannot defer ask command", "err", err, "guild", guildID, "channel", i.ChannelID, "user", userID)
		return
	}

	useCtx, cancelUse := context.WithTimeout(context.Background(), 2*time.Second)
	notice := b.trackUse(useCtx, guildID, userID, interactionUserName(i), interactionDisplayName(i))
	cancelUse()
	if notice {
		defer b.sendBetaNoticeEphemeral(s, i)
	}

	select {
	case b.sem <- struct{}{}:
		defer func() { <-b.sem }()
	case <-time.After(b.Config.QueueWait):
		b.queueDrops.Add(1)
		log.Warn("answer queue full",
			"guild", guildID,
			"user", userID,
			"channel", i.ChannelID,
			"message", i.ID,
			"wait", b.Config.QueueWait,
		)
		b.respondInteractionAnswer(s, i, "I'm handling a lot of questions right now. Give me a moment and try again.", ephemeral, nil)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), b.Config.Timeout)
	defer cancel()
	ctx = llm.WithAPIKey(ctx, access.APIKey)

	answer := b.answer(ctx, answerRequest{
		GuildID:   guildID,
		ChannelID: i.ChannelID,
		UserID:    userID,
		Username:  interactionUserName(i),
		Prompt:    prompt,
		QueryText: prompt,
		SourceID:  i.ID,
		Start:     start,
	})
	if answer.Err != nil {
		b.errors.Add(1)
		b.recordGuildError(guildID, answer.Err)
		message := "I couldn't put an answer together just now. Try again in a moment."
		if answer.Stage == "retrieval" {
			message = "I hit a problem looking that up. Try again in a moment."
		} else if llm.IsKeyError(answer.Err) {
			message = b.keyErrorMessage()
		}
		b.respondInteractionAnswer(s, i, message, ephemeral, nil)
		return
	}

	response := answer.Response
	if strings.TrimSpace(response.Text) == "" {
		b.errors.Add(1)
		log.Warn("empty answer",
			"guild", guildID,
			"user", userID,
			"channel", i.ChannelID,
			"message", i.ID,
			"retrieval", answer.RetrievalTime,
			"agent", answer.AgentTime,
			"tool_calls", response.ToolCalls,
		)
		b.respondInteractionAnswer(s, i, "I couldn't put an answer together just now. Try again in a moment.", ephemeral, nil)
		return
	}

	// Feedback buttons and trace replies only work when the answer lives in a
	// guild channel where the bot is installed and the response is public.
	buttons := strings.TrimSpace(i.GuildID) != "" && !ephemeral
	var components []discordgo.MessageComponent
	if buttons {
		components = b.answerActions()
	}
	last := b.respondInteractionAnswer(s, i, response.Text, ephemeral, components)
	if buttons {
		b.registerAnswer(i.GuildID, i.ChannelID, prompt, last)
		b.saveTrace(i.GuildID, i.ChannelID, prompt, answer.Query, answer.FactType, answer.Retrieval, answer.Trace, &response, last)
	}
	b.answered.Add(1)
	b.clearGuildError(guildID)
	b.saveTurns(guildID, i.ChannelID, userID, i.ID, answer.ResolvedPrompt, response.Text)

	log.Info("answered",
		"guild", guildID,
		"name", guildName(s, guildID),
		"channel", i.ChannelID,
		"user", userID,
		"message", i.ID,
		"kind", "ask",
		"fact_type", answer.FactType,
		"searched", response.Searched,
		"tool_events", len(response.ToolEvents),
		"items", len(answer.Retrieval.Items),
		"tool_calls", response.ToolCalls,
		"memory_facts", answer.MemoryFacts,
		"memory_writes", response.MemoryWrites,
		"links", response.Links,
		"invalid_links", response.InvalidLinks,
		"refused", response.Refused,
		"refusal_reason", response.RefusalReason,
		"prompt_tokens", response.Usage.PromptTokens,
		"completion_tokens", response.Usage.CompletionTokens,
		"retrieval", answer.RetrievalTime,
		"agent", answer.AgentTime,
		"latency", time.Since(start),
	)
}

// respondInteractionAnswer replaces the deferred thinking message with the
// answer and sends any remaining chunks as follow-ups. Components go on the
// last chunk.
func (b *Bot) respondInteractionAnswer(s *discordgo.Session, i *discordgo.InteractionCreate, text string, ephemeral bool, components []discordgo.MessageComponent) *discordgo.Message {
	chunks := chunkText(suppressLinkPreviews(text), 1990)
	if len(chunks) > maxAskChunks {
		chunks = chunks[:maxAskChunks]
		chunks[len(chunks)-1] = truncateRunes(chunks[len(chunks)-1], 1988) + "…"
	}
	var last *discordgo.Message
	emptyMentions := &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	for index, chunk := range chunks {
		lastChunk := index == len(chunks)-1
		if index == 0 {
			content := chunk
			edit := &discordgo.WebhookEdit{
				Content:         &content,
				AllowedMentions: emptyMentions,
			}
			if lastChunk && len(components) > 0 {
				edit.Components = &components
			}
			sent, err := s.InteractionResponseEdit(i.Interaction, edit)
			if err != nil {
				log.Error("cannot edit ask response", "err", err, "channel", i.ChannelID)
				params := &discordgo.WebhookParams{
					Content:         chunk,
					AllowedMentions: emptyMentions,
				}
				if ephemeral {
					params.Flags = discordgo.MessageFlagsEphemeral
				}
				if lastChunk && len(components) > 0 {
					params.Components = components
				}
				if sent, err = s.FollowupMessageCreate(i.Interaction, true, params); err != nil {
					log.Error("cannot send ask follow-up", "err", err, "channel", i.ChannelID)
					return last
				}
			}
			last = sent
			continue
		}
		params := &discordgo.WebhookParams{
			Content:         chunk,
			AllowedMentions: emptyMentions,
		}
		if ephemeral {
			params.Flags = discordgo.MessageFlagsEphemeral
		}
		if lastChunk && len(components) > 0 {
			params.Components = components
		}
		sent, err := s.FollowupMessageCreate(i.Interaction, true, params)
		if err != nil {
			log.Error("cannot send ask follow-up", "err", err, "channel", i.ChannelID)
			return last
		}
		last = sent
	}
	return last
}

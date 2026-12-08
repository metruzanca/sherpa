package discord

import (
	"context"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/agent"
	"github.com/metruzanca/sherpa/internal/diagnose"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
	"github.com/metruzanca/sherpa/internal/retrieve"
)

const (
	traceColor = 0x8b5cf6
	traceTitle = "Why this answer"
)

// isTraceReaction matches the unicode question mark. A custom emoji with the
// same name carries an ID and must not trigger a trace.
func isTraceReaction(emoji *discordgo.Emoji) bool {
	return emoji != nil && emoji.ID == "" && emoji.Name == traceEmoji
}

// onTraceReaction serves one trace per message. The request is throttled per
// user and per message, because a reaction can be toggled repeatedly.
func (b *Bot) onTraceReaction(s *discordgo.Session, r *discordgo.MessageReactionAdd) {
	if r.GuildID == "" || r.ChannelID == "" || r.MessageID == "" || b.Retriever == nil {
		return
	}
	if !allow(b.explain, r.UserID) {
		return
	}
	go b.serveTrace(s, r)
}

// serveTrace rebuilds the retrieval behind an answer and replies with the
// stage that explains it. It never calls the model, so a trace costs only one
// embedding request on the guild key.
func (b *Bot) serveTrace(s *discordgo.Session, r *discordgo.MessageReactionAdd) {
	if s == nil || s.State == nil || s.State.User == nil {
		return
	}
	botID := s.State.User.ID
	if botID == "" {
		return
	}

	timeout := b.Config.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	accessCtx, cancelAccess := context.WithTimeout(ctx, 2*time.Second)
	access, ok, err := b.guildAccess(accessCtx, r.GuildID)
	cancelAccess()
	if err != nil || !ok {
		return
	}
	member := r.Member
	if fetched, err := s.GuildMember(r.GuildID, r.UserID); err == nil {
		member = fetched
	}
	allowed, err := b.memberAllowed(r.GuildID, r.UserID, member, access.AllowedRoles)
	if err != nil || !allowed {
		return
	}
	if !allow(b.traceMessage, r.MessageID) {
		return
	}
	ctx = llm.WithAPIKey(ctx, access.APIKey)

	message, err := s.ChannelMessage(r.ChannelID, r.MessageID)
	if err != nil || message == nil || message.Author == nil || message.Author.ID != botID {
		return
	}
	if isTraceMessage(message) {
		return
	}

	question, _ := b.questionBehind(ctx, s, r.ChannelID, message)
	if strings.TrimSpace(question) == "" {
		b.sendTraceText(s, r, "I can't reconstruct the question behind that answer.")
		return
	}

	prompt := normalizeChatLinks(cleanPrompt(question, botID))
	if strings.TrimSpace(prompt) == "" {
		b.sendTraceText(s, r, "I can't reconstruct the question behind that answer.")
		return
	}
	query := prompt
	if b.Profile != nil {
		query = b.Profile.ExpandAbbreviations(query)
	}
	factType := "mechanics"
	if b.Profile != nil {
		factType = b.Profile.DetectFactType(query)
	}

	trace := &retrieve.Trace{}
	result, err := b.Retriever.Retrieve(ctx, retrieve.Options{Query: query, FactType: factType, Trace: trace})
	if err != nil {
		log.Warn("trace retrieval failed", "err", err, "guild", r.GuildID, "channel", r.ChannelID, "message", r.MessageID)
		b.sendTraceText(s, r, "I couldn't rebuild the retrieval for that answer.")
		return
	}

	subjects := b.traceSubjects(ctx, trace, result)
	sourceURLs := make([]string, 0, len(result.Facts))
	for _, fact := range result.Facts {
		if fact.URL != "" {
			sourceURLs = append(sourceURLs, fact.URL)
		}
	}
	verdict := diagnose.Classify(diagnose.Input{
		Answer:     normalizeChatLinks(message.Content),
		Refused:    agent.IsRefusal(message.Content),
		Facts:      len(result.Facts),
		Guidance:   len(result.Guidance),
		Items:      len(result.Items),
		SourceURLs: sourceURLs,
		Subjects:   subjects,
	})

	b.sendTraceEmbed(s, r, traceEmbed(verdict))
	log.Info("answer traced",
		"guild", r.GuildID,
		"channel", r.ChannelID,
		"message", r.MessageID,
		"user", r.UserID,
		"stage", string(verdict.Stage),
		"subjects", len(subjects),
		"facts", len(result.Facts),
		"guidance", len(result.Guidance),
		"strong", !result.Weak,
	)
}

// questionBehind recovers the question an answer replied to. The reply
// reference covers single-message answers; the ratings row covers a later chunk
// of a multi-message answer, which carries no reference of its own.
func (b *Bot) questionBehind(ctx context.Context, s *discordgo.Session, channelID string, message *discordgo.Message) (string, string) {
	if message.ReferencedMessage != nil && strings.TrimSpace(message.ReferencedMessage.Content) != "" {
		return message.ReferencedMessage.Content, "reference"
	}
	if message.MessageReference != nil && message.MessageReference.MessageID != "" {
		ref, err := s.ChannelMessage(channelID, message.MessageReference.MessageID)
		if err == nil && ref != nil && strings.TrimSpace(ref.Content) != "" {
			return ref.Content, "reference"
		}
	}
	if b.Ratings != nil {
		rating, ok, err := b.Ratings.ResponseRatingFor(ctx, message.ID)
		if err == nil && ok && strings.TrimSpace(rating.Question) != "" {
			return rating.Question, "rating"
		}
	}
	return "", ""
}

// traceSubjects turns the retrieval trace into the classifier's input. A wiki
// title must be covered by the corpus to count. An item is covered by WFCD, and
// a matched guide is a source in reach even though it has no public link.
func (b *Bot) traceSubjects(ctx context.Context, trace *retrieve.Trace, result retrieve.Result) []diagnose.Subject {
	if b.Store == nil || trace == nil {
		return nil
	}
	seen := make(map[string]bool)
	subjects := make([]diagnose.Subject, 0, len(trace.Mentioned)+len(trace.Items)+len(result.Guidance))
	add := func(subject diagnose.Subject) {
		key := strings.ToLower(strings.TrimSpace(subject.Name))
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		subjects = append(subjects, subject)
	}

	titles := append(append([]string{}, trace.Mentioned...), trace.ContextTitles...)
	for _, title := range titles {
		covered, err := b.Store.CorpusCovers(ctx, title)
		if err != nil {
			continue
		}
		url, retrieved := factTitleURL(result.Facts, title)
		add(diagnose.Subject{
			Name:      title,
			InCorpus:  covered,
			Retrieved: retrieved || hasGuideTitle(result.Guidance, title),
			URL:       url,
		})
	}
	for _, name := range trace.Items {
		url, retrieved := itemURL(result.Items, name)
		add(diagnose.Subject{
			Name:      name,
			InCorpus:  true,
			Retrieved: retrieved,
			URL:       url,
		})
	}
	for _, guide := range result.Guidance {
		add(diagnose.Subject{Name: guide.Title, InCorpus: true, Retrieved: true, Guide: true})
	}
	return subjects
}

func factTitleURL(facts []kb.Chunk, title string) (string, bool) {
	for _, fact := range facts {
		if strings.EqualFold(fact.Title, title) {
			return fact.URL, true
		}
	}
	return "", false
}

func hasGuideTitle(guidance []kb.Guidance, title string) bool {
	for _, guide := range guidance {
		if strings.EqualFold(guide.Title, title) {
			return true
		}
	}
	return false
}

func itemURL(items []kb.Item, name string) (string, bool) {
	for _, item := range items {
		if strings.EqualFold(item.Name, name) {
			return item.WikiURL, true
		}
	}
	return "", false
}

func isTraceMessage(message *discordgo.Message) bool {
	if message == nil {
		return false
	}
	for _, embed := range message.Embeds {
		if embed != nil && embed.Title == traceTitle {
			return true
		}
	}
	return false
}

// traceEmbed renders the verdict. It carries titles and stages only, never
// chunk text, scores, or raw retrieval warnings.
func traceEmbed(verdict diagnose.Verdict) *discordgo.MessageEmbed {
	embed := &discordgo.MessageEmbed{
		Title:       traceTitle,
		Description: verdict.Sentence,
		Color:       traceColor,
		Footer: &discordgo.MessageEmbedFooter{
			Text: "Replay against the current corpus, not the prompt used at answer time.",
		},
	}
	if len(verdict.Looked) > 0 {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:  "Looked at",
			Value: embedList(verdict.Looked),
		})
	}
	if len(verdict.Missing) > 0 {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:  "Not found",
			Value: embedList(verdict.Missing),
		})
	}
	if strings.TrimSpace(verdict.Next) != "" {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:  "Next",
			Value: embedList([]string{verdict.Next}),
		})
	}
	return embed
}

// embedList keeps a field inside Discord's 1024 character limit.
func embedList(items []string) string {
	text := strings.Join(items, "\n")
	runes := []rune(text)
	if len(runes) <= 1000 {
		return text
	}
	return string(runes[:1000]) + "..."
}

func (b *Bot) sendTraceText(s *discordgo.Session, r *discordgo.MessageReactionAdd, text string) {
	b.sendTrace(s, r, &discordgo.MessageSend{Content: text})
}

func (b *Bot) sendTraceEmbed(s *discordgo.Session, r *discordgo.MessageReactionAdd, embed *discordgo.MessageEmbed) {
	b.sendTrace(s, r, &discordgo.MessageSend{Embeds: []*discordgo.MessageEmbed{embed}})
}

func (b *Bot) sendTrace(s *discordgo.Session, r *discordgo.MessageReactionAdd, data *discordgo.MessageSend) {
	data.Reference = &discordgo.MessageReference{
		MessageID: r.MessageID,
		ChannelID: r.ChannelID,
		GuildID:   r.GuildID,
	}
	data.AllowedMentions = &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}
	if _, err := s.ChannelMessageSendComplex(r.ChannelID, data); err != nil {
		log.Warn("cannot send trace", "err", err, "guild", r.GuildID, "channel", r.ChannelID, "message", r.MessageID)
	}
}

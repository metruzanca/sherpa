package discord

import (
	"context"
	"encoding/json"
	"fmt"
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
	// traceExcerptChars keeps the source snippet readable next to the answer.
	traceExcerptChars = 240
)

// traceRecord is everything one answer's trace embed needs. It is stored as
// JSON so the explanation survives a corpus change.
type traceRecord struct {
	Question   string             `json:"question"`
	Query      string             `json:"query"`
	FactType   string             `json:"fact_type"`
	CapturedAt time.Time          `json:"captured_at"`
	Verdict    diagnose.Verdict   `json:"verdict"`
	Subjects   []diagnose.Subject `json:"subjects"`
	Trace      *retrieve.Trace    `json:"trace"`
	Facts      []traceFact        `json:"facts"`
	Items      []traceItem        `json:"items"`
	Deprecated []tracePage        `json:"deprecated,omitempty"`
	Weak       bool               `json:"weak"`
	Myth       bool               `json:"myth"`
	Warnings   []string           `json:"warnings,omitempty"`
	Model      bool               `json:"model,omitempty"`
	Tools      []traceTool        `json:"tools,omitempty"`
	Response   traceResponse      `json:"response"`
}

// traceTool is one tool call the agent made. Model mode does its retrieval
// inside the tool loop, so this is where its sources appear in a trace.
type traceTool struct {
	Name       string   `json:"name"`
	Round      int      `json:"round"`
	DurationMS int64    `json:"duration_ms,omitempty"`
	Query      string   `json:"query,omitempty"`
	Lane       string   `json:"lane,omitempty"`
	Facts      int      `json:"facts,omitempty"`
	Guidance   int      `json:"guidance,omitempty"`
	Sources    []string `json:"sources,omitempty"`
	Error      bool     `json:"error,omitempty"`
}

type traceFact struct {
	Title     string  `json:"title"`
	Heading   string  `json:"heading"`
	URL       string  `json:"url"`
	Score     float64 `json:"score"`
	Relevance float64 `json:"relevance"`
}

type traceItem struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	URL      string `json:"url"`
}

type tracePage struct {
	Title        string `json:"title"`
	SupersededBy string `json:"superseded_by,omitempty"`
}

type traceResponse struct {
	Links            int    `json:"links"`
	InvalidLinks     int    `json:"invalid_links"`
	ToolCalls        int    `json:"tool_calls"`
	MemoryWrites     int    `json:"memory_writes"`
	Refused          bool   `json:"refused"`
	RefusalReason    string `json:"refusal_reason,omitempty"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
}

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

// serveTrace replies with the stored trace for an answer. Only when no record
// exists does it rebuild the retrieval, and it says so in the footer.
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

	if stored, ok, err := b.storedTrace(ctx, r.MessageID); err == nil && ok {
		b.sendTraceEmbed(s, r, traceEmbed(stored, true))
		log.Info("answer traced",
			"guild", r.GuildID,
			"channel", r.ChannelID,
			"message", r.MessageID,
			"user", r.UserID,
			"stage", string(stored.Verdict.Stage),
			"source", "stored",
		)
		return
	}

	if b.modelRetrieval() {
		b.sendTraceText(s, r, "No stored trace for that answer. Model-mode searches cannot be replayed; ask again and react to the new answer.")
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

	subjects := b.replaySubjects(ctx, trace, result)
	answer := normalizeChatLinks(message.Content)
	verdict := classifyResult(answer, agent.IsRefusal(message.Content), result, subjects)
	record := buildTraceRecord(prompt, query, factType, result, trace, nil, subjects, verdict, false)
	b.sendTraceEmbed(s, r, traceEmbed(record, false))
	log.Info("answer traced",
		"guild", r.GuildID,
		"channel", r.ChannelID,
		"message", r.MessageID,
		"user", r.UserID,
		"stage", string(verdict.Stage),
		"source", "replay",
		"facts", len(result.Facts),
		"guidance", len(result.Guidance),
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

// saveTrace stores the trace for an answer message. It runs after the reply and
// never blocks it.
func (b *Bot) saveTrace(guildID, channelID, question, query, factType string, result retrieve.Result, trace *retrieve.Trace, response *agent.Response, message *discordgo.Message) {
	if b.Store == nil || message == nil || message.ID == "" || trace == nil {
		return
	}
	answer := strings.TrimSpace(response.Text)
	subjects := subjectsFromRetrieval(trace, result)
	verdict := diagnose.Verdict{}
	if b.modelRetrieval() {
		facts, guidance, urls := modelToolCounts(response)
		markRetrieved(subjects, response)
		verdict = classifyCounts(answer, response.Refused, facts, guidance, len(result.Items), urls, subjects)
	} else {
		verdict = classifyResult(answer, response.Refused, result, subjects)
	}
	record := buildTraceRecord(question, query, factType, result, trace, response, subjects, verdict, b.modelRetrieval())
	payload, err := json.Marshal(record)
	if err != nil {
		log.Warn("cannot encode debug trace", "err", err, "guild", guildID, "message", message.ID)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		err := b.Store.SaveDebugTrace(ctx, kb.DebugTrace{
			MessageID:  message.ID,
			GuildID:    guildID,
			ChannelID:  channelID,
			Question:   question,
			Answer:     answer,
			Stage:      string(verdict.Stage),
			Payload:    string(payload),
			CapturedAt: record.CapturedAt,
		})
		if err != nil {
			log.Warn("cannot save debug trace", "err", err, "guild", guildID, "message", message.ID)
		}
	}()
}

func (b *Bot) storedTrace(ctx context.Context, messageID string) (traceRecord, bool, error) {
	if b.Store == nil {
		return traceRecord{}, false, nil
	}
	stored, ok, err := b.Store.DebugTraceFor(ctx, messageID)
	if err != nil || !ok || strings.TrimSpace(stored.Payload) == "" {
		return traceRecord{}, false, err
	}
	var record traceRecord
	if err := json.Unmarshal([]byte(stored.Payload), &record); err != nil {
		return traceRecord{}, false, err
	}
	return record, true, nil
}

func buildTraceRecord(question, query, factType string, result retrieve.Result, trace *retrieve.Trace, response *agent.Response, subjects []diagnose.Subject, verdict diagnose.Verdict, model bool) traceRecord {
	record := traceRecord{
		Question:   question,
		Query:      query,
		FactType:   factType,
		CapturedAt: time.Now().UTC(),
		Verdict:    verdict,
		Subjects:   subjects,
		Trace:      trace,
		Weak:       result.Weak,
		Myth:       result.Myth,
		Model:      model,
		Warnings:   append([]string(nil), result.Warnings...),
	}
	for _, fact := range result.Facts {
		record.Facts = append(record.Facts, traceFact{
			Title:     fact.Title,
			Heading:   fact.Heading,
			URL:       fact.URL,
			Score:     fact.Score,
			Relevance: fact.Relevance,
		})
	}
	for _, item := range result.Items {
		record.Items = append(record.Items, traceItem{Name: item.Name, Category: item.Category, URL: item.WikiURL})
	}
	for _, page := range result.Deprecated {
		record.Deprecated = append(record.Deprecated, tracePage{Title: page.Title, SupersededBy: page.SupersededBy})
	}
	if response != nil {
		for _, event := range response.ToolEvents {
			tool := traceTool{
				Name:       event.Name,
				Round:      event.Round,
				DurationMS: event.Duration.Milliseconds(),
				Query:      event.Query,
				Lane:       event.Lane,
				Facts:      event.Facts,
				Guidance:   event.Guidance,
				Error:      event.Error,
			}
			for _, source := range event.Sources {
				tool.Sources = append(tool.Sources, source.Title)
			}
			record.Tools = append(record.Tools, tool)
		}
		record.Response = traceResponse{
			Links:            response.Links,
			InvalidLinks:     response.InvalidLinks,
			ToolCalls:        response.ToolCalls,
			MemoryWrites:     response.MemoryWrites,
			Refused:          response.Refused,
			RefusalReason:    response.RefusalReason,
			PromptTokens:     response.Usage.PromptTokens,
			CompletionTokens: response.Usage.CompletionTokens,
			TotalTokens:      response.Usage.TotalTokens,
		}
	}
	return record
}

func classifyResult(answer string, refused bool, result retrieve.Result, subjects []diagnose.Subject) diagnose.Verdict {
	sourceURLs := make([]string, 0, len(result.Facts))
	for _, fact := range result.Facts {
		if fact.URL != "" {
			sourceURLs = append(sourceURLs, fact.URL)
		}
	}
	return classifyCounts(answer, refused, len(result.Facts), len(result.Guidance), len(result.Items), sourceURLs, subjects)
}

// classifyCounts is classifyResult with counts supplied by the caller. Model
// mode has no pre-retrieved result, so its counts come from the tool events.
func classifyCounts(answer string, refused bool, facts, guidance, items int, sourceURLs []string, subjects []diagnose.Subject) diagnose.Verdict {
	return diagnose.Classify(diagnose.Input{
		Answer:     answer,
		Refused:    refused,
		Facts:      facts,
		Guidance:   guidance,
		Items:      items,
		SourceURLs: sourceURLs,
		Subjects:   subjects,
	})
}

// modelToolCounts sums what the agent's searches returned, so a model-mode
// trace classifies from the same evidence an auto trace uses.
func modelToolCounts(response *agent.Response) (int, int, []string) {
	if response == nil {
		return 0, 0, nil
	}
	facts, guidance := 0, 0
	var urls []string
	for _, event := range response.ToolEvents {
		for _, source := range event.Sources {
			if source.Lane == "guidance" {
				guidance++
			} else {
				facts++
			}
			if source.URL != "" {
				urls = append(urls, source.URL)
			}
		}
	}
	return facts, guidance, urls
}

// markRetrieved flags subjects the agent actually searched. In model mode the
// pre-model result is identity-only, so retrieval lives in the tool events.
func markRetrieved(subjects []diagnose.Subject, response *agent.Response) {
	if response == nil {
		return
	}
	retrieved := make(map[string]bool)
	for _, event := range response.ToolEvents {
		for _, source := range event.Sources {
			retrieved[strings.ToLower(strings.TrimSpace(source.Title))] = true
		}
	}
	for i := range subjects {
		if retrieved[strings.ToLower(strings.TrimSpace(subjects[i].Name))] {
			subjects[i].Retrieved = true
		}
	}
}

// subjectsFromRetrieval builds the classifier input at answer time. It does no
// database probes: a title from the retriever is already corpus-backed, and an
// item is backed by WFCD.
func subjectsFromRetrieval(trace *retrieve.Trace, result retrieve.Result) []diagnose.Subject {
	if trace == nil {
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
		heading, url, excerpt, inFacts := factDetails(result.Facts, title)
		retrieved := inFacts || hasGuideTitle(result.Guidance, title)
		add(diagnose.Subject{
			Name:      title,
			InCorpus:  true,
			Retrieved: retrieved,
			URL:       url,
			Heading:   heading,
			Excerpt:   excerpt,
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
		_, url, excerpt, _ := guideDetails(result.Guidance, guide.Title)
		add(diagnose.Subject{
			Name:      guide.Title,
			InCorpus:  true,
			Retrieved: true,
			Guide:     true,
			URL:       url,
			Excerpt:   excerpt,
		})
	}
	return subjects
}

// replaySubjects builds the classifier input from a fresh retrieval. Unlike
// the answer-time path it probes coverage, because the recorded subjects are
// not available.
func (b *Bot) replaySubjects(ctx context.Context, trace *retrieve.Trace, result retrieve.Result) []diagnose.Subject {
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
		heading, url, excerpt, inFacts := factDetails(result.Facts, title)
		add(diagnose.Subject{
			Name:      title,
			InCorpus:  covered,
			Retrieved: inFacts || hasGuideTitle(result.Guidance, title),
			URL:       url,
			Heading:   heading,
			Excerpt:   excerpt,
		})
	}
	for _, name := range trace.Items {
		url, retrieved := itemURL(result.Items, name)
		add(diagnose.Subject{Name: name, InCorpus: true, Retrieved: retrieved, URL: url})
	}
	for _, guide := range result.Guidance {
		_, url, excerpt, _ := guideDetails(result.Guidance, guide.Title)
		add(diagnose.Subject{
			Name:      guide.Title,
			InCorpus:  true,
			Retrieved: true,
			Guide:     true,
			URL:       url,
			Excerpt:   excerpt,
		})
	}
	return subjects
}

func factDetails(facts []kb.Chunk, title string) (heading, url, excerpt string, found bool) {
	for _, fact := range facts {
		if strings.EqualFold(fact.Title, title) {
			return fact.Heading, fact.URL, excerptText(fact.Text), true
		}
	}
	return "", "", "", false
}

func guideDetails(guidance []kb.Guidance, title string) (heading, url, excerpt string, found bool) {
	for _, guide := range guidance {
		if strings.EqualFold(guide.Title, title) {
			return "", guide.URL, excerptText(guide.Text), true
		}
	}
	return "", "", "", false
}

func excerptText(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= traceExcerptChars {
		return text
	}
	return string(runes[:traceExcerptChars]) + "..."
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

// traceEmbed renders one trace. It shows titles, scores, and a source excerpt,
// never full chunk text. Low-priority fields are dropped if the embed would
// exceed Discord's total size.
func traceEmbed(record traceRecord, captured bool) *discordgo.MessageEmbed {
	verdict := record.Verdict
	embed := &discordgo.MessageEmbed{
		Title:       traceTitle,
		Description: verdict.Sentence,
		Color:       traceColor,
	}
	if field := traceQueryField(record); field != nil {
		embed.Fields = append(embed.Fields, field)
	}
	embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
		Name:  "Run",
		Value: embedList([]string{traceRunLine(record)}),
	})
	if field := traceToolField(record); field != nil {
		embed.Fields = append(embed.Fields, field)
	}
	if field := traceSourceField(verdict.Source); field != nil {
		embed.Fields = append(embed.Fields, field)
	}
	if strings.TrimSpace(verdict.Next) != "" {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:  "Next",
			Value: embedList([]string{verdict.Next}),
		})
	}
	if field := traceFactField(record); field != nil {
		embed.Fields = append(embed.Fields, field)
	}
	if field := traceGuideField(record); field != nil {
		embed.Fields = append(embed.Fields, field)
	}
	if field := traceSubjectField(record); field != nil {
		embed.Fields = append(embed.Fields, field)
	}
	if field := traceLinkField(record); field != nil {
		embed.Fields = append(embed.Fields, field)
	}
	if field := traceWarningField(record); field != nil {
		embed.Fields = append(embed.Fields, field)
	}
	if field := traceItemField(record); field != nil {
		embed.Fields = append(embed.Fields, field)
	}

	footer := "Debugging aid for beta testing. Replay against the current corpus."
	if captured {
		footer = "Debugging aid for beta testing. Captured at answer time."
	}
	embed.Footer = &discordgo.MessageEmbedFooter{Text: footer}
	return fitEmbed(embed)
}

func traceQueryField(record traceRecord) *discordgo.MessageEmbedField {
	question := strings.TrimSpace(record.Question)
	query := strings.TrimSpace(record.Query)
	var b strings.Builder
	b.WriteString("Question: ")
	b.WriteString(truncateText(question, 300))
	if query != "" && !strings.EqualFold(query, question) {
		b.WriteString("\nExpanded: ")
		b.WriteString(truncateText(query, 400))
	}
	return &discordgo.MessageEmbedField{Name: "Query", Value: embedList([]string{b.String()})}
}

func traceRunLine(record traceRecord) string {
	mode := "auto"
	if record.Model {
		mode = "model"
	}
	parts := []string{"mode=" + mode, "fact_type=" + record.FactType}
	parts = append(parts, "guidance="+onOff(record.Trace != nil && record.Trace.UseGuidance))
	parts = append(parts, "vector="+onOff(record.Trace != nil && record.Trace.Embedded))
	parts = append(parts, "weak="+onOff(record.Weak))
	parts = append(parts, "refused="+onOff(record.Response.Refused))
	if record.Response.RefusalReason != "" {
		parts = append(parts, "reason="+record.Response.RefusalReason)
	}
	if record.Response.ToolCalls > 0 {
		parts = append(parts, fmt.Sprintf("tools=%d", record.Response.ToolCalls))
	}
	if record.Response.TotalTokens > 0 {
		parts = append(parts, fmt.Sprintf("tokens=%d", record.Response.TotalTokens))
	}
	return strings.Join(parts, "  ")
}

// traceToolField lists the agent's tool calls. In model mode this is the only
// place the searches show up, because no retrieval ran before the model.
func traceToolField(record traceRecord) *discordgo.MessageEmbedField {
	if len(record.Tools) == 0 {
		return nil
	}
	rows := make([]string, 0, len(record.Tools))
	for _, tool := range record.Tools {
		line := fmt.Sprintf("r%d  %s", tool.Round+1, tool.Name)
		if tool.Lane != "" {
			line += "  " + tool.Lane
		}
		if tool.Facts > 0 || tool.Guidance > 0 {
			line += fmt.Sprintf("  %df/%dg", tool.Facts, tool.Guidance)
		}
		if tool.DurationMS > 0 {
			line += fmt.Sprintf("  %dms", tool.DurationMS)
		}
		if tool.Error {
			line += "  error"
		}
		if tool.Query != "" {
			line += "\n  q: " + truncateText(tool.Query, 120)
		}
		if len(tool.Sources) > 0 {
			line += "\n  " + truncateText(strings.Join(tool.Sources, "; "), 200)
		}
		rows = append(rows, line)
	}
	if len(rows) > 6 {
		rows = rows[:6]
	}
	return &discordgo.MessageEmbedField{Name: "Tools", Value: codeBlock(rows)}
}

func traceGuideField(record traceRecord) *discordgo.MessageEmbedField {
	if record.Trace == nil {
		return nil
	}
	rows := make([]string, 0, len(record.Trace.Guidance)+len(record.Trace.Rejected))
	for _, hit := range record.Trace.Guidance {
		rows = append(rows, fmt.Sprintf("%.3f accepted  %s", hit.Relevance, hitLabel(hit)))
	}
	for _, hit := range record.Trace.Rejected {
		rows = append(rows, fmt.Sprintf("%.3f rejected  %s", hit.Relevance, hitLabel(hit)))
	}
	if len(rows) == 0 {
		return nil
	}
	return &discordgo.MessageEmbedField{Name: "Guides", Value: codeBlock(rows)}
}

func traceFactField(record traceRecord) *discordgo.MessageEmbedField {
	rows := make([]string, 0, len(record.Facts))
	if record.Trace != nil {
		for _, hit := range record.Trace.Facts {
			rows = append(rows, fmt.Sprintf("%.3f  %s", hit.Score, hitLabel(hit)))
		}
	} else {
		for _, fact := range record.Facts {
			rows = append(rows, fmt.Sprintf("%.3f  %s", fact.Score, factLabel(fact.Title, fact.Heading)))
		}
	}
	if len(rows) == 0 {
		return nil
	}
	if len(rows) > 8 {
		rows = rows[:8]
	}
	return &discordgo.MessageEmbedField{Name: "Facts", Value: codeBlock(rows)}
}

func traceSubjectField(record traceRecord) *discordgo.MessageEmbedField {
	if len(record.Subjects) == 0 {
		return nil
	}
	rows := make([]string, 0, len(record.Subjects))
	for _, subject := range record.Subjects {
		rows = append(rows, fmt.Sprintf("%s  corpus:%s  retrieved:%s",
			truncateText(subject.Name, 40),
			yesNo(subject.InCorpus),
			yesNo(subject.Retrieved),
		))
	}
	if len(rows) > 10 {
		rows = rows[:10]
	}
	return &discordgo.MessageEmbedField{Name: "Subjects", Value: codeBlock(rows)}
}

func traceSourceField(source *diagnose.Source) *discordgo.MessageEmbedField {
	if source == nil {
		return nil
	}
	var b strings.Builder
	switch {
	case source.URL != "":
		fmt.Fprintf(&b, "[%s](%s)", source.Title, source.URL)
	case source.Guide:
		fmt.Fprintf(&b, "guide: %s", source.Title)
	default:
		b.WriteString(source.Title)
	}
	if source.Heading != "" {
		b.WriteString(" > ")
		b.WriteString(source.Heading)
	}
	if source.Excerpt != "" {
		b.WriteString("\n")
		b.WriteString(source.Excerpt)
	}
	if !source.Used {
		b.WriteString("\n(the answer did not use this)")
	}
	return &discordgo.MessageEmbedField{Name: "Source", Value: embedList([]string{b.String()})}
}

func traceItemField(record traceRecord) *discordgo.MessageEmbedField {
	if len(record.Items) == 0 {
		return nil
	}
	names := make([]string, 0, len(record.Items))
	for _, item := range record.Items {
		names = append(names, item.Name)
	}
	return &discordgo.MessageEmbedField{Name: "Items", Value: embedList([]string{strings.Join(names, ", ")})}
}

func traceWarningField(record traceRecord) *discordgo.MessageEmbedField {
	if len(record.Warnings) == 0 {
		return nil
	}
	warnings := record.Warnings
	if len(warnings) > 3 {
		warnings = warnings[:3]
	}
	return &discordgo.MessageEmbedField{Name: "Warnings", Value: embedList([]string{strings.Join(warnings, "\n")})}
}

func traceLinkField(record traceRecord) *discordgo.MessageEmbedField {
	response := record.Response
	if response.Links == 0 && response.InvalidLinks == 0 && response.ToolCalls == 0 {
		return nil
	}
	value := fmt.Sprintf("links=%d  invalid=%d  tools=%d", response.Links, response.InvalidLinks, response.ToolCalls)
	return &discordgo.MessageEmbedField{Name: "Answer", Value: embedList([]string{value})}
}

func hitLabel(hit retrieve.TraceHit) string {
	return factLabel(hit.Title, hit.Heading)
}

func factLabel(title, heading string) string {
	label := strings.TrimSpace(title)
	heading = strings.TrimSpace(heading)
	if heading != "" && !strings.EqualFold(heading, title) {
		label += " > " + heading
	}
	return truncateText(label, 70)
}

func codeBlock(rows []string) string {
	return "```\n" + strings.Join(rows, "\n") + "\n```"
}

func truncateText(text string, max int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "..."
}

func onOff(value bool) string {
	if value {
		return "on"
	}
	return "no"
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

// fitEmbed drops the least important fields until the embed is under Discord's
// total character budget. Query, Run, Source, and Next are kept.
func fitEmbed(embed *discordgo.MessageEmbed) *discordgo.MessageEmbed {
	for _, name := range []string{"Items", "Warnings", "Answer", "Subjects", "Guides", "Facts"} {
		if embedSize(embed) <= 5900 {
			return embed
		}
		embed.Fields = removeField(embed, name)
	}
	for i := range embed.Fields {
		if embedSize(embed) <= 5900 {
			break
		}
		embed.Fields[i].Value = truncateText(embed.Fields[i].Value, 500)
	}
	return embed
}

func removeField(embed *discordgo.MessageEmbed, name string) []*discordgo.MessageEmbedField {
	out := embed.Fields[:0]
	for _, field := range embed.Fields {
		if field.Name == name {
			continue
		}
		out = append(out, field)
	}
	return out
}

func embedSize(embed *discordgo.MessageEmbed) int {
	size := len([]rune(embed.Title)) + len([]rune(embed.Description))
	if embed.Footer != nil {
		size += len([]rune(embed.Footer.Text))
	}
	for _, field := range embed.Fields {
		size += len([]rune(field.Name)) + len([]rune(field.Value))
	}
	return size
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

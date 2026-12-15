package discord

import (
	"context"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/agent"
	"github.com/metruzanca/sherpa/internal/llm"
	"github.com/metruzanca/sherpa/internal/retrieve"
)

// answerRequest is one question going through identity pre-work and the agent.
// Messages and slash commands share this path so both get the same retrieval,
// memory, and grounding behavior.
type answerRequest struct {
	GuildID       string
	ChannelID     string
	UserID        string
	Username      string
	Prompt        string
	QueryText     string
	Images        []llm.Image
	HistoryCh     chan []agent.Turn
	ReplyToAuthor string
	ReplyToText   string
	SourceID      string
	Link          string
	Start         time.Time
}

// answerResult is everything the caller needs to reply, log, and store a trace.
type answerResult struct {
	Response       agent.Response
	ResolvedPrompt string
	Query          string
	FactType       string
	Retrieval      retrieve.Result
	Trace          *retrieve.Trace
	MemoryFacts    int
	RetrievalTime  time.Duration
	AgentTime      time.Duration
	Stage          string
	Err            error
}

// answer runs the shared question path. It expects ctx to carry the guild's
// OpenRouter key.
func (b *Bot) answer(ctx context.Context, req answerRequest) answerResult {
	start := req.Start
	if start.IsZero() {
		start = time.Now()
	}

	query := req.QueryText
	if strings.TrimSpace(query) == "" {
		query = req.Prompt
	}
	if b.Profile != nil {
		query = b.Profile.ExpandAbbreviations(query)
	}
	factType := "mechanics"
	if b.Profile != nil {
		factType = b.Profile.DetectFactType(query)
	}
	resolvedPrompt := req.Prompt
	resolvedReply := req.ReplyToText
	if b.Profile != nil {
		resolvedPrompt = b.Profile.ExpandAbbreviations(resolvedPrompt)
		resolvedReply = b.Profile.ExpandAbbreviations(resolvedReply)
	}

	var memoryStored userContext
	var memoryLoaded bool
	if b.Config.MemoryEnabled && b.Memory != nil {
		// The stored turns feed the retrieval query, so this load cannot race
		// the lookup. It is a local read, so the wait is negligible.
		loadCtx, cancelLoad := context.WithTimeout(context.Background(), 2*time.Second)
		memoryStored = b.loadUserContext(loadCtx, req.UserID, req.HistoryCh == nil)
		cancelLoad()
		memoryLoaded = true
	}

	trace := &retrieve.Trace{}
	// The agent asks for what it needs through the search tools. Only identity
	// is resolved here, so the item, myth, and retired-page handling still runs
	// before the model.
	result, err := b.Retriever.Identify(ctx, query, factType, trace)
	if err != nil {
		log.Error("retrieval failed",
			"err", err,
			"guild", req.GuildID,
			"user", req.UserID,
			"channel", req.ChannelID,
			"message", req.SourceID,
			"link", req.Link,
		)
		return answerResult{
			ResolvedPrompt: resolvedPrompt,
			Query:          query,
			FactType:       factType,
			Trace:          trace,
			Stage:          "retrieval",
			Err:            err,
		}
	}
	for _, warning := range result.Warnings {
		log.Warn("retrieval warning",
			"warning", warning,
			"guild", req.GuildID,
			"channel", req.ChannelID,
			"message", req.SourceID,
			"link", req.Link,
		)
	}
	log.Debug("retrieval",
		"guild", req.GuildID,
		"channel", req.ChannelID,
		"message", req.SourceID,
		"link", req.Link,
		"fact_type", factType,
		"facts", len(result.Facts),
		"items", len(result.Items),
		"guidance", len(result.Guidance),
	)
	retrievalDone := time.Now()

	var history []agent.Turn
	if req.HistoryCh != nil {
		history = <-req.HistoryCh
	}
	var memory []string
	if memoryLoaded {
		memory = memoryStored.Facts
		if history == nil && len(memoryStored.Turns) > 0 {
			history = memoryTurns(memoryStored.Turns, req.Username)
		}
	}

	agentStart := time.Now()
	response, err := b.Agent.Ask(ctx, agent.Request{
		Prompt:            resolvedPrompt,
		Author:            req.Username,
		UserID:            req.UserID,
		Images:            req.Images,
		History:           history,
		Memory:            memory,
		Deprecated:        result.Deprecated,
		Items:             result.Items,
		Myth:              result.Myth,
		GuidanceSuggested: result.GuidanceSuggested,
		FactType:          factType,
		AllowPrice:        factType == "prices",
		ReplyToAuthor:     req.ReplyToAuthor,
		ReplyToText:       resolvedReply,
		Now:               time.Now(),
	})
	agentDone := time.Now()
	answered := answerResult{
		Response:       response,
		ResolvedPrompt: resolvedPrompt,
		Query:          query,
		FactType:       factType,
		Retrieval:      result,
		Trace:          trace,
		MemoryFacts:    len(memory),
		RetrievalTime:  retrievalDone.Sub(start),
		AgentTime:      agentDone.Sub(agentStart),
	}
	if err != nil {
		log.Error("answer failed",
			"err", err,
			"guild", req.GuildID,
			"name", guildName(b.Session, req.GuildID),
			"user", req.UserID,
			"channel", req.ChannelID,
			"message", req.SourceID,
			"link", req.Link,
			"retrieval", retrievalDone.Sub(start),
			"agent", agentDone.Sub(agentStart),
		)
		answered.Stage = "agent"
		answered.Err = err
	}
	return answered
}

// Package discord wires the bot to Discord mentions and replies.
package discord

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/agent"
	"github.com/metruzanca/sherpa/internal/config"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
	"github.com/metruzanca/sherpa/internal/retrieve"
)

// answerMarkdownLink matches masked links whose destination is a URL. The
// URL may contain one level of balanced parentheses, which wiki page names do.
var answerMarkdownLink = regexp.MustCompile(`\[([^\]]+)\]\((https?://(?:[^()\s]|\([^()\s]*\))+)\)`)

// suppressedMarkdownLink matches links whose destination is wrapped in angle
// brackets, the form used to stop Discord from unfurling a preview.
var suppressedMarkdownLink = regexp.MustCompile(`\]\(<(https?://[^<>\s]+)>\)`)

// Config controls Discord behavior.
type Config struct {
	ContextMessages int // maximum replies followed up a reply chain
	RetrievalMode   string
	MaxConcurrent   int
	RateLimit       time.Duration
	QueueWait       time.Duration
	Timeout         time.Duration
	HealthAddr      string
	StartupMessage  bool
	CommandGuildID  string
	AccessContact   string
	DenialCooldown  time.Duration
	BetaMode        bool
	BetaDisclaimer  string
	VisionEnabled   bool
	VisionMaxImages int
	VisionMaxMB     int
	VisionDetail    string

	RatingsEnabled bool

	MemoryEnabled          bool
	MemoryMaxFacts         int
	MemoryMaxFactChars     int
	MemoryMaxChars         int
	MemoryTurnMessages     int
	MemoryTurnChars        int
	MemoryTurnMessageChars int
}

// modelRetrieval reports whether the agent owns retrieval for this bot.
func (b *Bot) modelRetrieval() bool {
	return strings.EqualFold(strings.TrimSpace(b.Config.RetrievalMode), "model")
}

// GuildAuthorizer resolves the access data for an authorized guild.
type GuildAuthorizer interface {
	GuildAccess(ctx context.Context, guildID string) (kb.GuildAccess, bool, error)
}

// UserTracker records a use and the one-time beta notice.
type UserTracker interface {
	TrackUser(ctx context.Context, user kb.User) error
	ClaimDisclaimer(ctx context.Context, userID string) (bool, error)
}

// UserMemory stores per-user facts and recent conversation turns.
type UserMemory interface {
	UserFacts(ctx context.Context, userID string, maxFacts, maxChars int) ([]string, error)
	RecentTurns(ctx context.Context, userID string, maxTurns, maxChars int) ([]kb.UserTurn, error)
	AppendTurn(ctx context.Context, userID string, turn kb.UserTurn, limits kb.TurnLimits) error
	ClearMemory(ctx context.Context, userID string) error
}

// GuildErrorRecorder stores the last answer failure for a guild.
type GuildErrorRecorder interface {
	RecordGuildError(ctx context.Context, guildID, kind string) error
	ClearGuildError(ctx context.Context, guildID string) error
}

// ResponseRatings records answer messages and the votes they receive.
type ResponseRatings interface {
	RecordAnswer(ctx context.Context, messageID, guildID, channelID, link, question, text string) error
	SetResponseRating(ctx context.Context, messageID, vote, voterID string) (bool, error)
	ResponseRatingFor(ctx context.Context, messageID string) (kb.ResponseRating, bool, error)
}

// Stats is a point-in-time snapshot of the bot counters.
type Stats struct {
	Answered   uint64
	Errors     uint64
	Denied     uint64
	QueueDrops uint64
}

// Bot owns the Discord session and the answer path.
type Bot struct {
	Session   *discordgo.Session
	Store     *kb.Store
	Retriever *retrieve.Engine
	Agent     *agent.Agent
	Profile   *config.Profile
	Config    Config
	Access    GuildAuthorizer
	Users     UserTracker
	Errors    GuildErrorRecorder
	Memory    UserMemory
	Ratings   ResponseRatings
	Admin     http.Handler
	Dashboard http.Handler

	limiter      *rateLimiter
	denial       *rateLimiter
	busy         *rateLimiter
	command      *rateLimiter
	autocomplete *rateLimiter
	explain      *rateLimiter
	traceMessage *rateLimiter
	sem          chan struct{}
	health       *http.Server
	commandMu    sync.Mutex
	commandsOK   bool

	ready      atomic.Bool
	answered   atomic.Uint64
	errors     atomic.Uint64
	denied     atomic.Uint64
	queueDrops atomic.Uint64
}

// New creates a bot.
func New(token string, store *kb.Store, retriever *retrieve.Engine, ai *agent.Agent, profile *config.Profile, cfg Config) (*Bot, error) {
	session, err := discordgo.New("Bot " + token)
	if err != nil {
		return nil, fmt.Errorf("cannot create Discord session: %w", err)
	}
	session.Identify.Intents = discordgo.IntentsGuilds |
		discordgo.IntentsGuildMessages |
		discordgo.IntentsGuildMessageReactions |
		discordgo.IntentMessageContent

	if cfg.ContextMessages <= 0 {
		cfg.ContextMessages = 6
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 4
	}
	if cfg.RateLimit <= 0 {
		cfg.RateLimit = 10 * time.Second
	}
	if cfg.QueueWait <= 0 {
		cfg.QueueWait = 15 * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	if strings.TrimSpace(cfg.AccessContact) == "" {
		cfg.AccessContact = "metruzanca"
	}
	if cfg.DenialCooldown <= 0 {
		cfg.DenialCooldown = 60 * time.Second
	}
	if cfg.MemoryMaxFacts <= 0 {
		cfg.MemoryMaxFacts = 8
	}
	if cfg.MemoryMaxFactChars <= 0 {
		cfg.MemoryMaxFactChars = 200
	}
	if cfg.MemoryMaxChars <= 0 {
		cfg.MemoryMaxChars = 1000
	}
	if cfg.MemoryTurnMessages <= 0 {
		cfg.MemoryTurnMessages = 6
	}
	if cfg.MemoryTurnChars <= 0 {
		cfg.MemoryTurnChars = 1500
	}
	if cfg.MemoryTurnMessageChars <= 0 {
		cfg.MemoryTurnMessageChars = 800
	}

	var access GuildAuthorizer
	var users UserTracker
	var recorder GuildErrorRecorder
	var memory UserMemory
	var ratings ResponseRatings
	if store != nil {
		access = store
		users = store
		recorder = store
		memory = store
		ratings = store
	}

	return &Bot{
		Session:      session,
		Store:        store,
		Retriever:    retriever,
		Agent:        ai,
		Profile:      profile,
		Config:       cfg,
		Access:       access,
		Users:        users,
		Errors:       recorder,
		Memory:       memory,
		Ratings:      ratings,
		limiter:      newRateLimiter(cfg.RateLimit),
		denial:       newRateLimiter(cfg.DenialCooldown),
		busy:         newRateLimiter(30 * time.Second),
		command:      newRateLimiter(2 * time.Second),
		autocomplete: newRateLimiter(250 * time.Millisecond),
		explain:      newRateLimiter(10 * time.Second),
		traceMessage: newRateLimiter(5 * time.Minute),
		sem:          make(chan struct{}, cfg.MaxConcurrent),
	}, nil
}

// guard recovers a panic in an event handler so one bad event cannot take the
// whole bot down for every server.
func guard[E any](name string, handle func(*discordgo.Session, E)) func(*discordgo.Session, E) {
	return func(s *discordgo.Session, event E) {
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Error("discord handler panicked",
					"handler", name,
					"panic", recovered,
					"stack", string(debug.Stack()),
				)
			}
		}()
		handle(s, event)
	}
}

// allow checks a limiter, treating a missing limiter as unlimited.
func allow(limiter *rateLimiter, key string) bool {
	if limiter == nil {
		return true
	}
	return limiter.Allow(key)
}

// Start opens the session and registers handlers.
func (b *Bot) Start() error {
	b.Session.AddHandler(guard("ready", b.onReady))
	b.Session.AddHandler(guard("disconnect", b.onDisconnect))
	b.Session.AddHandler(guard("guild_create", b.onGuildCreate))
	b.Session.AddHandler(guard("message", b.onMessage))
	b.Session.AddHandler(guard("interaction", b.onInteraction))
	b.Session.AddHandler(guard("reaction_add", b.onReactionAdd))
	if err := b.Session.Open(); err != nil {
		return fmt.Errorf("cannot open Discord session: %w", err)
	}
	b.startHealth()
	return nil
}

// Stop closes the session and health server.
func (b *Bot) Stop() {
	b.ready.Store(false)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if b.health != nil {
		_ = b.health.Shutdown(ctx)
	}
	if err := b.Session.Close(); err != nil {
		log.Error("cannot close Discord session", "err", err)
	}
}

// Connected reports whether the Discord gateway is currently ready.
func (b *Bot) Connected() bool {
	return b != nil && b.ready.Load()
}

// InviteLink returns the bot's OAuth2 invite URL, or an empty string before
// the gateway has reported the bot's user ID.
func (b *Bot) InviteLink() string {
	if b == nil || b.Session == nil || b.Session.State == nil || b.Session.State.User == nil {
		return ""
	}
	return inviteLink(b.Session.State.User.ID)
}

// Stats returns the in-memory counters shown in the admin UI.
func (b *Bot) Stats() Stats {
	if b == nil {
		return Stats{}
	}
	return Stats{
		Answered:   b.answered.Load(),
		Errors:     b.errors.Load(),
		Denied:     b.denied.Load(),
		QueueDrops: b.queueDrops.Load(),
	}
}

func (b *Bot) onDisconnect(*discordgo.Session, *discordgo.Disconnect) {
	b.ready.Store(false)
	log.Warn("discord gateway disconnected")
}

func (b *Bot) onReady(s *discordgo.Session, _ *discordgo.Ready) {
	b.ready.Store(true)
	log.Info("logged in", "username", s.State.User.Username, "bot_id", s.State.User.ID)
	b.registerCommands(s)
	if b.Config.StartupMessage {
		fmt.Println("Invite Sherpa: ", inviteLink(s.State.User.ID))
	}
}

func (b *Bot) onGuildCreate(s *discordgo.Session, g *discordgo.GuildCreate) {
	if g.Guild == nil || g.Guild.ID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, ok, err := b.guildAccess(ctx, g.Guild.ID)
	if err != nil {
		log.Error("cannot check joined guild access", "err", err, "guild", g.Guild.ID)
		return
	}
	if ok {
		log.Debug("guild ready", "guild", g.Guild.ID, "name", g.Guild.Name)
		return
	}
	log.Warn("unauthorized guild", "guild", g.Guild.ID, "name", g.Guild.Name)
}

const roleDenialMessage = "You don't have a role that can use Sherpa in this server. Ask a server admin to add one of your roles."

// guildAccess returns the guild's access data when the guild is authorized and
// the key is present.
func (b *Bot) guildAccess(ctx context.Context, guildID string) (kb.GuildAccess, bool, error) {
	if b.Access == nil || strings.TrimSpace(guildID) == "" {
		return kb.GuildAccess{}, false, nil
	}
	access, ok, err := b.Access.GuildAccess(ctx, guildID)
	if err != nil {
		return kb.GuildAccess{}, false, err
	}
	access.APIKey = strings.TrimSpace(access.APIKey)
	if !ok || access.APIKey == "" {
		return kb.GuildAccess{}, false, nil
	}
	return access, true, nil
}

// memberAllowed checks the guild's role allowlist. The guild owner and members
// with the Administrator permission always pass.
func (b *Bot) memberAllowed(guildID, userID string, member *discordgo.Member, allowed []string) (bool, error) {
	// The owner check comes first so it needs no member lookup.
	guild, guildErr := b.lookupGuild(guildID)
	if guildErr == nil && guild.OwnerID == userID {
		return true, nil
	}
	roles, err := b.memberRoles(guildID, userID, member)
	if err != nil {
		return false, err
	}
	if hasAnyRole(allowed, roles) {
		return true, nil
	}
	if guildErr != nil {
		return false, guildErr
	}
	return hasAdministrator(guild, roles), nil
}

func (b *Bot) memberRoles(guildID, userID string, member *discordgo.Member) ([]string, error) {
	if member != nil {
		return member.Roles, nil
	}
	if b.Session == nil {
		return nil, fmt.Errorf("discord session is not configured")
	}
	if b.Session.State != nil {
		if cached, err := b.Session.State.Member(guildID, userID); err == nil && cached != nil {
			return cached.Roles, nil
		}
	}
	fetched, err := b.Session.GuildMember(guildID, userID)
	if err != nil {
		return nil, err
	}
	return fetched.Roles, nil
}

func (b *Bot) lookupGuild(guildID string) (*discordgo.Guild, error) {
	if b.Session == nil {
		return nil, fmt.Errorf("discord session is not configured")
	}
	if b.Session.State != nil {
		if guild, err := b.Session.State.Guild(guildID); err == nil && guild != nil {
			return guild, nil
		}
	}
	return b.Session.Guild(guildID)
}

func hasAnyRole(allowed, roles []string) bool {
	if len(allowed) == 0 || len(roles) == 0 {
		return false
	}
	held := make(map[string]bool, len(roles))
	for _, role := range roles {
		held[role] = true
	}
	for _, role := range allowed {
		if held[role] {
			return true
		}
	}
	return false
}

func hasAdministrator(guild *discordgo.Guild, roles []string) bool {
	if guild == nil {
		return false
	}
	held := make(map[string]bool, len(roles)+1)
	held[guild.ID] = true
	for _, role := range roles {
		held[role] = true
	}
	for _, role := range guild.Roles {
		if held[role.ID] && role.Permissions&discordgo.PermissionAdministrator != 0 {
			return true
		}
	}
	return false
}

// recordGuildError stores an answer failure for the admin status page. It runs
// in the background so a database write never delays the reply.
func (b *Bot) recordGuildError(guildID string, err error) {
	if b.Errors == nil || strings.TrimSpace(guildID) == "" {
		return
	}
	kind := "other"
	if llm.IsKeyError(err) {
		kind = "key"
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if recordErr := b.Errors.RecordGuildError(ctx, guildID, kind); recordErr != nil {
			log.Error("cannot record guild error", "err", recordErr, "guild", guildID)
		}
	}()
}

// clearGuildError removes a stored failure after a successful answer.
func (b *Bot) clearGuildError(guildID string) {
	if b.Errors == nil || strings.TrimSpace(guildID) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := b.Errors.ClearGuildError(ctx, guildID); err != nil {
		log.Error("cannot clear guild error", "err", err, "guild", guildID)
	}
}

func (b *Bot) denyGuild(s *discordgo.Session, m *discordgo.MessageCreate, kind string) {
	b.denied.Add(1)
	if !b.denial.Allow(m.GuildID) {
		log.Debug("denial reply throttled", "guild", m.GuildID)
		return
	}
	log.Info("denied unauthorized guild",
		"guild", m.GuildID,
		"name", guildName(s, m.GuildID),
		"user", m.Author.ID,
		"channel", m.ChannelID,
		"message", m.ID,
		"link", messageLink(m.GuildID, m.ChannelID, m.ID),
		"kind", kind,
	)
	b.reply(s, m, b.denialMessage())
}

func (b *Bot) denialMessage() string {
	return fmt.Sprintf(
		"This server isn't authorized to use %s. DM %s on Discord to get this server whitelisted.",
		config.BotName(), b.Config.AccessContact,
	)
}

func (b *Bot) keyErrorMessage() string {
	return fmt.Sprintf(
		"%s's key for this server isn't working. Ask the server owner to contact %s.",
		config.BotName(), b.Config.AccessContact,
	)
}

const sourceURL = "https://github.com/metruzanca/sherpa"

// betaDisclaimer returns the notice shown on a user's first authorized use.
func (b *Bot) betaDisclaimer() string {
	if text := strings.TrimSpace(b.Config.BetaDisclaimer); text != "" {
		return text
	}
	return fmt.Sprintf(
		"Heads up, %s is in beta. I answer from a curated knowledge base, plus the wiki and live market data for current details. I can still be wrong.\n\n"+
			"Know a better answer? Guides and fixes are welcome at %s. Getting me to say the right thing takes real effort, so if something looks off, DM %s. Use /about for the full picture.",
		config.BotName(), sourceURL, b.Config.AccessContact,
	)
}

// trackUse records a use and reports whether this use should send the beta
// notice. Storage failures are logged and never block the caller.
func (b *Bot) trackUse(ctx context.Context, guildID, userID, username, displayName string) bool {
	if b.Users == nil || strings.TrimSpace(userID) == "" {
		return false
	}
	if err := b.Users.TrackUser(ctx, kb.User{
		ID:          userID,
		Username:    username,
		DisplayName: displayName,
		GuildID:     guildID,
	}); err != nil {
		log.Error("cannot track user", "err", err, "guild", guildID, "user", userID)
		return false
	}
	if !b.Config.BetaMode {
		return false
	}
	claimed, err := b.Users.ClaimDisclaimer(ctx, userID)
	if err != nil {
		log.Error("cannot claim beta notice", "err", err, "guild", guildID, "user", userID)
		return false
	}
	return claimed
}

// sendBetaNoticeDM sends the notice to a user who used a mention or reply.
func (b *Bot) sendBetaNoticeDM(s *discordgo.Session, userID string) {
	channel, err := s.UserChannelCreate(userID)
	if err != nil {
		log.Debug("cannot open beta notice DM", "err", err, "user", userID)
		return
	}
	if _, err := s.ChannelMessageSend(channel.ID, b.betaDisclaimer()); err != nil {
		log.Debug("cannot send beta notice DM", "err", err, "user", userID)
	}
}

// sendBetaNoticeEphemeral sends the notice as a follow-up to a slash command.
func (b *Bot) sendBetaNoticeEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if _, err := s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
		Content: b.betaDisclaimer(),
		Flags:   discordgo.MessageFlagsEphemeral,
	}); err != nil {
		log.Debug("cannot send beta notice", "err", err, "channel", i.ChannelID)
	}
}

// typingRefresh is how often keepTyping repeats the indicator. Discord drops
// the indicator a few seconds after the last typing event, so this has to be
// shorter than the agent takes to answer.
const typingRefresh = 3 * time.Second

// keepTyping shows the typing indicator now and refreshes it until stop,
// because Discord drops the indicator after a few seconds.
func keepTyping(send func() error, interval time.Duration) (stop func()) {
	done := make(chan struct{})
	var once sync.Once
	stop = func() { once.Do(func() { close(done) }) }
	go func() {
		_ = send()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				_ = send()
			}
		}
	}()
	return stop
}

// messageLink is a Discord jump link, so a log line opens the source message.
func messageLink(guildID, channelID, messageID string) string {
	if guildID == "" || channelID == "" || messageID == "" {
		return ""
	}
	return "https://discord.com/channels/" + guildID + "/" + channelID + "/" + messageID
}

func guildName(s *discordgo.Session, guildID string) string {
	if s == nil || s.State == nil {
		return ""
	}
	guild, err := s.State.Guild(guildID)
	if err != nil || guild == nil {
		return ""
	}
	return guild.Name
}

func (b *Bot) onMessage(s *discordgo.Session, m *discordgo.MessageCreate) {
	start := time.Now()
	if m.Author == nil || m.Author.Bot || m.GuildID == "" || m.Message == nil {
		return
	}
	botID := s.State.User.ID
	if botID == "" {
		return
	}

	referenced := fetchReferenced(s, m)
	if referenced != nil && referenced.Author != nil && referenced.Author.ID == botID && isTraceMessage(referenced) {
		// A reply to a debug embed is not a question. Answering it would bury
		// the trace under another answer.
		log.Debug("ignored reply to trace",
			"guild", m.GuildID,
			"channel", m.ChannelID,
			"message", m.ID,
			"user", m.Author.ID,
		)
		return
	}
	mentioned := mentionsBot(m.Content, botID)
	replyToBot := referenced != nil && referenced.Author != nil && referenced.Author.ID == botID
	if !mentioned && !replyToBot {
		return
	}
	// A mention answers from that message alone, but an image on the message it
	// replies to still belongs to the question.
	textSource, imageSource := replyContext(mentioned, referenced)
	referenced = textSource

	kind := "mention"
	if !mentioned {
		kind = "reply"
	}
	link := messageLink(m.GuildID, m.ChannelID, m.ID)
	referencedID := ""
	if referenced != nil {
		referencedID = referenced.ID
	}
	log.Debug("request",
		"guild", m.GuildID,
		"name", guildName(s, m.GuildID),
		"channel", m.ChannelID,
		"user", m.Author.ID,
		"message", m.ID,
		"link", link,
		"kind", kind,
		"referenced", referencedID,
	)

	accessCtx, cancelAccess := context.WithTimeout(context.Background(), 2*time.Second)
	access, ok, err := b.guildAccess(accessCtx, m.GuildID)
	cancelAccess()
	if err != nil {
		log.Error("cannot check guild access", "err", err, "guild", m.GuildID, "channel", m.ChannelID)
	}
	if !ok {
		b.denyGuild(s, m, "mention")
		return
	}

	images := b.visionImages(m, imageSource)
	prompt := normalizeChatLinks(cleanPrompt(m.Content, botID))
	if strings.TrimSpace(prompt) == "" && len(images) == 0 {
		log.Debug("empty prompt", "guild", m.GuildID, "channel", m.ChannelID, "user", m.Author.ID, "message", m.ID, "link", link)
		return
	}
	if strings.TrimSpace(prompt) == "" {
		prompt = "Take a look at the screenshot and tell me what you think."
		log.Debug("screenshot only prompt", "guild", m.GuildID, "channel", m.ChannelID, "user", m.Author.ID, "message", m.ID, "link", link, "images", len(images))
	}
	if !allow(b.limiter, m.Author.ID) {
		log.Debug("rate limited", "guild", m.GuildID, "user", m.Author.ID, "channel", m.ChannelID, "message", m.ID, "link", link)
		return
	}

	allowed, err := b.memberAllowed(m.GuildID, m.Author.ID, m.Member, access.AllowedRoles)
	if err != nil {
		log.Error("cannot check member roles", "err", err, "guild", m.GuildID, "user", m.Author.ID, "channel", m.ChannelID, "message", m.ID, "link", link)
		b.reply(s, m, roleDenialMessage)
		return
	}
	if !allowed {
		b.denied.Add(1)
		log.Info("denied member role", "guild", m.GuildID, "user", m.Author.ID, "channel", m.ChannelID, "message", m.ID, "link", link)
		b.reply(s, m, roleDenialMessage)
		return
	}

	useCtx, cancelUse := context.WithTimeout(context.Background(), 2*time.Second)
	displayName := m.Author.GlobalName
	if displayName == "" {
		displayName = m.Author.Username
	}
	notice := b.trackUse(useCtx, m.GuildID, m.Author.ID, m.Author.Username, displayName)
	cancelUse()
	if notice {
		go b.sendBetaNoticeDM(s, m.Author.ID)
	}

	// Start the indicator before the queue wait so a queued question still
	// looks alive, and keep it refreshed while the agent works.
	stopTyping := keepTyping(func() error { return s.ChannelTyping(m.ChannelID) }, typingRefresh)
	defer stopTyping()

	select {
	case b.sem <- struct{}{}:
		defer func() { <-b.sem }()
	case <-time.After(b.Config.QueueWait):
		b.queueDrops.Add(1)
		log.Warn("answer queue full",
			"guild", m.GuildID,
			"user", m.Author.ID,
			"channel", m.ChannelID,
			"message", m.ID,
			"link", link,
			"wait", b.Config.QueueWait,
		)
		stopTyping()
		if allow(b.busy, m.ChannelID) {
			b.reply(s, m, "I'm handling a lot of questions right now. Give me a moment and try again.")
		}
		return
	}

	query := retrievalQuery(prompt, referenced)
	if b.Profile != nil {
		query = b.Profile.ExpandAbbreviations(query)
	}
	factType := "mechanics"
	if b.Profile != nil {
		factType = b.Profile.DetectFactType(query)
	}
	resolvedPrompt := prompt
	resolvedReply := replyText(referenced)
	if b.Profile != nil {
		resolvedPrompt = b.Profile.ExpandAbbreviations(resolvedPrompt)
		resolvedReply = b.Profile.ExpandAbbreviations(resolvedReply)
	}

	ctx, cancel := context.WithTimeout(context.Background(), b.Config.Timeout)
	defer cancel()
	ctx = llm.WithAPIKey(ctx, access.APIKey)

	var historyCh chan []agent.Turn
	if replyToBot && !mentioned {
		// Only a reply to the bot gets conversation context, and only along
		// the reply chain.
		historyCh = make(chan []agent.Turn, 1)
		go func() { historyCh <- b.replyHistory(s, m, referenced, botID) }()
	}

	var memoryStored userContext
	var memoryLoaded bool
	if b.Config.MemoryEnabled && b.Memory != nil {
		// The stored turns feed the retrieval query, so this load cannot race
		// the lookup. It is a local read, so the wait is negligible.
		loadCtx, cancelLoad := context.WithTimeout(context.Background(), 2*time.Second)
		memoryStored = b.loadUserContext(loadCtx, m.Author.ID, !replyToBot)
		cancelLoad()
		memoryLoaded = true
	}

	var retrievalContext []string
	if memoryLoaded && !replyToBot && isFollowUp(prompt) {
		retrievalContext = conversationContext(memoryStored.Turns)
	}

	trace := &retrieve.Trace{}
	retrievalOptions := retrieve.Options{Query: query, FactType: factType, Context: retrievalContext, Trace: trace}
	if b.modelRetrieval() {
		// The agent asks for what it needs through the search tools. Only
		// identity is resolved here, so the item, myth, and retired-page
		// handling still runs before the model.
		retrievalOptions.IdentifyOnly = true
	}
	result, err := b.Retriever.Retrieve(ctx, retrievalOptions)
	if err != nil {
		b.errors.Add(1)
		b.recordGuildError(m.GuildID, err)
		log.Error("retrieval failed", "err", err, "guild", m.GuildID, "user", m.Author.ID, "channel", m.ChannelID, "message", m.ID, "link", link)
		stopTyping()
		b.reply(s, m, "I hit a problem looking that up. Try again in a moment.")
		return
	}
	for _, warning := range result.Warnings {
		log.Warn("retrieval warning", "warning", warning, "guild", m.GuildID, "channel", m.ChannelID, "message", m.ID, "link", link)
	}
	log.Debug("retrieval",
		"guild", m.GuildID,
		"channel", m.ChannelID,
		"message", m.ID,
		"link", link,
		"fact_type", factType,
		"facts", len(result.Facts),
		"items", len(result.Items),
		"guidance", len(result.Guidance),
		"weak", result.Weak,
	)
	retrievalDone := time.Now()
	var history []agent.Turn
	if historyCh != nil {
		history = <-historyCh
	}
	var memory []string
	if memoryLoaded {
		memory = memoryStored.Facts
		if history == nil && len(memoryStored.Turns) > 0 {
			history = memoryTurns(memoryStored.Turns, m.Author.Username)
		}
	}

	agentStart := time.Now()
	response, err := b.Agent.Ask(ctx, agent.Request{
		Prompt:            resolvedPrompt,
		Author:            m.Author.Username,
		UserID:            m.Author.ID,
		Images:            images,
		History:           history,
		Memory:            memory,
		Guidance:          result.Guidance,
		Facts:             result.Facts,
		Deprecated:        result.Deprecated,
		Items:             result.Items,
		Weak:              result.Weak,
		Myth:              result.Myth,
		ModelRetrieval:    b.modelRetrieval(),
		GuidanceSuggested: result.GuidanceSuggested,
		FactType:          factType,
		AllowPrice:        factType == "prices",
		ReplyToAuthor:     replyAuthor(referenced),
		ReplyToText:       resolvedReply,
		Now:               time.Now(),
	})
	agentDone := time.Now()
	if err != nil {
		b.errors.Add(1)
		b.recordGuildError(m.GuildID, err)
		log.Error("answer failed",
			"err", err,
			"guild", m.GuildID,
			"name", guildName(s, m.GuildID),
			"user", m.Author.ID,
			"channel", m.ChannelID,
			"message", m.ID,
			"link", link,
			"retrieval", retrievalDone.Sub(start),
			"agent", agentDone.Sub(agentStart),
		)
		stopTyping()
		if llm.IsKeyError(err) {
			b.reply(s, m, b.keyErrorMessage())
		} else {
			b.reply(s, m, "I couldn't put an answer together just now. Try again in a moment.")
		}
		return
	}

	if strings.TrimSpace(response.Text) == "" {
		b.errors.Add(1)
		log.Warn("empty answer",
			"guild", m.GuildID,
			"user", m.Author.ID,
			"channel", m.ChannelID,
			"message", m.ID,
			"link", link,
			"retrieval", retrievalDone.Sub(start),
			"agent", agentDone.Sub(agentStart),
			"tool_calls", response.ToolCalls,
		)
		stopTyping()
		b.reply(s, m, "I couldn't put an answer together just now. Try again in a moment.")
		return
	}
	stopTyping()
	last := b.reply(s, m, response.Text)
	b.registerAnswer(s, m.GuildID, m.ChannelID, prompt, last)
	b.saveTrace(m.GuildID, m.ChannelID, prompt, query, factType, result, trace, &response, last)
	b.answered.Add(1)
	b.clearGuildError(m.GuildID)
	b.saveTurns(m, resolvedPrompt, response.Text)

	log.Info("answered",
		"guild", m.GuildID,
		"name", guildName(s, m.GuildID),
		"channel", m.ChannelID,
		"user", m.Author.ID,
		"message", m.ID,
		"link", link,
		"kind", kind,
		"fact_type", factType,
		"guidance_docs", response.GuidanceDocs,
		"facts", response.Facts,
		"items", len(result.Items),
		"weak", result.Weak,
		"tool_calls", response.ToolCalls,
		"memory_facts", len(memory),
		"memory_writes", response.MemoryWrites,
		"images", len(images),
		"links", response.Links,
		"invalid_links", response.InvalidLinks,
		"refused", response.Refused,
		"refusal_reason", response.RefusalReason,
		"prompt_tokens", response.Usage.PromptTokens,
		"completion_tokens", response.Usage.CompletionTokens,
		"retrieval", retrievalDone.Sub(start),
		"agent", agentDone.Sub(agentStart),
		"latency", time.Since(start),
	)
}

// replyHistory follows reply references up from the bot message being
// answered. It never reads the surrounding channel, so the model sees only
// the reply chain: the current reply, the bot message, and the messages above
// it that were also replies.
func (b *Bot) replyHistory(s *discordgo.Session, current *discordgo.MessageCreate, referenced *discordgo.Message, botID string) []agent.Turn {
	if referenced == nil {
		return nil
	}
	limit := b.Config.ContextMessages
	if limit <= 0 {
		limit = 6
	}
	messages := replyChain(referenced, current.ID, limit, func(channelID, messageID string) (*discordgo.Message, error) {
		return s.ChannelMessage(channelID, messageID)
	})
	return replyTurns(messages, botID)
}

// replyChain returns the messages above start, oldest first, by following
// reply references only. It stops at the limit, a missing reference, a fetch
// error, or a reference that loops back on itself.
func replyChain(start *discordgo.Message, stopID string, limit int, fetch func(channelID, messageID string) (*discordgo.Message, error)) []*discordgo.Message {
	if start == nil || limit <= 0 {
		return nil
	}
	seen := map[string]bool{start.ID: true}
	if stopID != "" {
		seen[stopID] = true
	}
	out := make([]*discordgo.Message, 0, limit)
	parent := replyParent(start)
	if parent == nil && start.MessageReference == nil && start.ChannelID != "" && start.ID != "" {
		// Gateway reply targets are sometimes partial. Fetch the full message
		// so its own reference is available.
		if full, err := fetch(start.ChannelID, start.ID); err == nil {
			parent = replyParent(full)
		}
	}
	for parent != nil && len(out) < limit {
		if seen[parent.MessageID] {
			break
		}
		seen[parent.MessageID] = true
		channelID := parent.ChannelID
		if channelID == "" {
			channelID = start.ChannelID
		}
		message, err := fetch(channelID, parent.MessageID)
		if err != nil || message == nil {
			break
		}
		out = append(out, message)
		parent = replyParent(message)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func replyParent(message *discordgo.Message) *discordgo.MessageReference {
	if message == nil || message.MessageReference == nil {
		return nil
	}
	reference := message.MessageReference
	if reference.MessageID == "" || reference.MessageID == message.ID {
		return nil
	}
	return reference
}

func replyTurns(messages []*discordgo.Message, botID string) []agent.Turn {
	turns := make([]agent.Turn, 0, len(messages))
	for _, message := range messages {
		if message.Author == nil || strings.TrimSpace(message.Content) == "" {
			continue
		}
		role := "user"
		if message.Author.ID == botID {
			role = "assistant"
		}
		turns = append(turns, agent.Turn{
			Role:    role,
			Author:  message.Author.Username,
			Content: normalizeChatLinks(message.Content),
		})
	}
	return turns
}

// userContext is the stored memory loaded for one answer.
type userContext struct {
	Facts []string
	Turns []kb.UserTurn
}

// loadUserContext reads a user's saved facts and, when asked, recent turns.
// Failures are logged and treated as empty so memory never blocks an answer.
func (b *Bot) loadUserContext(ctx context.Context, userID string, withTurns bool) userContext {
	var out userContext
	if b.Memory == nil || strings.TrimSpace(userID) == "" {
		return out
	}
	facts, err := b.Memory.UserFacts(ctx, userID, b.Config.MemoryMaxFacts, b.Config.MemoryMaxChars)
	if err != nil {
		log.Error("cannot load user memory", "err", err, "user", userID)
	} else {
		out.Facts = facts
	}
	if !withTurns {
		return out
	}
	turns, err := b.Memory.RecentTurns(ctx, userID, b.Config.MemoryTurnMessages, b.Config.MemoryTurnChars)
	if err != nil {
		log.Error("cannot load recent turns", "err", err, "user", userID)
	} else {
		out.Turns = turns
	}
	return out
}

// memoryTurns converts stored turns into chat history. User turns carry the
// current username so the model can tell speakers apart.
func memoryTurns(turns []kb.UserTurn, username string) []agent.Turn {
	out := make([]agent.Turn, 0, len(turns))
	for _, turn := range turns {
		if strings.TrimSpace(turn.Content) == "" {
			continue
		}
		role := "user"
		author := username
		if turn.Role == "assistant" {
			role = "assistant"
			author = ""
		}
		out = append(out, agent.Turn{Role: role, Author: author, Content: turn.Content})
	}
	return out
}

// conversationContext returns the newest stored turns as retrieval context,
// oldest first. The retriever pulls subject titles from it so a follow-up
// keeps the topic of the earlier turns without repeating the whole message.
func conversationContext(turns []kb.UserTurn) []string {
	const maxTurns = 3
	const maxTurnChars = 300
	out := make([]string, 0, maxTurns)
	for i := len(turns) - 1; i >= 0 && len(out) < maxTurns; i-- {
		text := strings.TrimSpace(turns[i].Content)
		if text == "" {
			continue
		}
		out = append(out, truncateRunes(text, maxTurnChars))
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// isFollowUp reports whether a message leans on the earlier turns for its
// subject. Self-contained questions keep the current single-turn lookup.
func isFollowUp(prompt string) bool {
	lower := strings.ToLower(strings.TrimSpace(prompt))
	markers := []string{
		"what if", "how much longer", "how much more", "how much extra",
		"how long would", "how long does that", "what about", "and if",
		"what else", "longer", "shorter", "instead", "same build", "that build",
		"this build",
	}
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// saveTurns stores the exchange in the background. Storage failures never
// delay or fail the reply.
func (b *Bot) saveTurns(m *discordgo.MessageCreate, prompt, answer string) {
	if !b.Config.MemoryEnabled || b.Memory == nil || m == nil || m.Author == nil {
		return
	}
	limits := kb.TurnLimits{
		MaxTurns:     b.Config.MemoryTurnMessages,
		MaxChars:     b.Config.MemoryTurnChars,
		MaxTurnChars: b.Config.MemoryTurnMessageChars,
	}
	user := kb.UserTurn{
		Role:            "user",
		Content:         prompt,
		SourceMessageID: m.ID,
		GuildID:         m.GuildID,
		ChannelID:       m.ChannelID,
	}
	assistant := kb.UserTurn{
		Role:            "assistant",
		Content:         answer,
		SourceMessageID: m.ID,
		GuildID:         m.GuildID,
		ChannelID:       m.ChannelID,
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := b.storeTurns(ctx, m.Author.ID, user, assistant, limits); err != nil {
			log.Error("cannot store conversation turns", "err", err, "user", m.Author.ID, "guild", m.GuildID)
		}
	}()
}

func (b *Bot) storeTurns(ctx context.Context, userID string, user, assistant kb.UserTurn, limits kb.TurnLimits) error {
	if b.Memory == nil {
		return nil
	}
	if err := b.Memory.AppendTurn(ctx, userID, user, limits); err != nil {
		return err
	}
	return b.Memory.AppendTurn(ctx, userID, assistant, limits)
}

func (b *Bot) reply(s *discordgo.Session, m *discordgo.MessageCreate, text string) *discordgo.Message {
	chunks := chunkText(suppressLinkPreviews(text), 1990)
	var last *discordgo.Message
	for index, chunk := range chunks {
		data := &discordgo.MessageSend{
			Content: chunk,
			AllowedMentions: &discordgo.MessageAllowedMentions{
				Parse:       []discordgo.AllowedMentionType{discordgo.AllowedMentionTypeUsers},
				RepliedUser: false,
			},
		}
		if index == 0 {
			data.Reference = &discordgo.MessageReference{
				MessageID: m.ID,
				ChannelID: m.ChannelID,
				GuildID:   m.GuildID,
			}
		}
		sent, err := s.ChannelMessageSendComplex(m.ChannelID, data)
		if err != nil {
			log.Error("cannot send reply", "err", err, "guild", m.GuildID, "channel", m.ChannelID, "message", m.ID, "link", messageLink(m.GuildID, m.ChannelID, m.ID))
			return last
		}
		last = sent
	}
	return last
}

const (
	thumbsUp   = "👍"
	thumbsDown = "👎"
	traceEmoji = "❓"
)

// registerAnswer seeds the reaction menu and, when ratings are enabled, stores
// the answer so votes can be recorded. The trace reaction works without
// ratings, so the seed and the rating record are separate steps.
func (b *Bot) registerAnswer(s *discordgo.Session, guildID, channelID, question string, message *discordgo.Message) {
	if message == nil || message.ID == "" {
		return
	}
	emojis := []string{traceEmoji}
	if b.Config.RatingsEnabled && b.Ratings != nil {
		link := messageLink(guildID, channelID, message.ID)
		if link != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			err := b.Ratings.RecordAnswer(ctx, message.ID, guildID, channelID, link, question, normalizeChatLinks(message.Content))
			cancel()
			if err != nil {
				log.Error("cannot record answer for rating", "err", err, "guild", guildID, "channel", channelID, "message", message.ID, "link", link)
			} else {
				emojis = append(emojis, thumbsUp, thumbsDown)
			}
		}
	}
	go func() {
		for _, emoji := range emojis {
			if err := s.MessageReactionAdd(channelID, message.ID, emoji); err != nil {
				log.Debug("cannot add answer reaction", "err", err, "emoji", emoji, "guild", guildID, "channel", channelID, "message", message.ID)
			}
		}
	}()
}

// onReactionAdd stores a vote on a registered answer, and serves the trace when
// a player reacts with the question mark. The bot ignores its own seed
// reactions.
func (b *Bot) onReactionAdd(s *discordgo.Session, r *discordgo.MessageReactionAdd) {
	if r == nil || r.MessageReaction == nil {
		return
	}
	if r.UserID == "" || (s.State != nil && s.State.User != nil && r.UserID == s.State.User.ID) {
		return
	}
	if isTraceReaction(&r.Emoji) {
		b.onTraceReaction(s, r)
		return
	}
	if !b.Config.RatingsEnabled || b.Ratings == nil {
		return
	}
	vote := ratingVote(r.Emoji.Name)
	if vote == "" {
		return
	}
	messageID := r.MessageID
	userID := r.UserID
	guildID := r.GuildID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		recorded, err := b.Ratings.SetResponseRating(ctx, messageID, vote, userID)
		if err != nil {
			log.Error("cannot store response rating", "err", err, "message", messageID, "vote", vote, "guild", guildID)
			return
		}
		if recorded {
			log.Info("answer rated", "message", messageID, "vote", vote, "guild", guildID, "user", userID)
		}
	}()
}

func ratingVote(name string) string {
	switch strings.TrimSpace(name) {
	case thumbsUp:
		return "up"
	case thumbsDown:
		return "down"
	default:
		return ""
	}
}

// suppressLinkPreviews wraps each masked-link destination in angle brackets.
// Discord still renders the masked link, but does not unfurl a preview card.
func suppressLinkPreviews(text string) string {
	return answerMarkdownLink.ReplaceAllString(text, `[$1](<$2>)`)
}

// normalizeChatLinks removes Discord's preview-suppression brackets before
// text is used as model context, so the model sees the plain link form.
func normalizeChatLinks(text string) string {
	return suppressedMarkdownLink.ReplaceAllString(text, `]($1)`)
}

func (b *Bot) startHealth() {
	if strings.TrimSpace(b.Config.HealthAddr) == "" {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if b.Store == nil || b.Store.Ping(ctx) != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("database unavailable"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if b.Store == nil || b.Store.Ping(ctx) != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("database unavailable"))
			return
		}
		if !b.Connected() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("discord gateway not ready"))
			return
		}
		info, err := b.Store.ItemSnapshot(ctx)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("item data unavailable"))
			return
		}
		if info.Version == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("item data not synced"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	if b.Admin != nil {
		mux.Handle("/admin/", b.Admin)
		mux.HandleFunc("/admin", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/admin/", http.StatusFound)
		})
	}
	if b.Dashboard != nil {
		mux.Handle("/", b.Dashboard)
	}
	b.health = &http.Server{Addr: b.Config.HealthAddr, Handler: mux}
	go func() {
		if err := b.health.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("health server failed", "err", err)
		}
	}()
	log.Info("health server listening", "addr", b.Config.HealthAddr)
}

func fetchReferenced(s *discordgo.Session, m *discordgo.MessageCreate) *discordgo.Message {
	if m.ReferencedMessage != nil {
		return m.ReferencedMessage
	}
	if m.MessageReference == nil || m.MessageReference.MessageID == "" || m.MessageReference.MessageID == m.ID {
		return nil
	}
	message, err := s.ChannelMessage(m.ChannelID, m.MessageReference.MessageID)
	if err != nil {
		return nil
	}
	return message
}

func mentionsBot(content, botID string) bool {
	return strings.Contains(content, "<@"+botID+">") || strings.Contains(content, "<@!"+botID+">")
}

func cleanPrompt(content, botID string) string {
	content = strings.ReplaceAll(content, "<@"+botID+">", "")
	content = strings.ReplaceAll(content, "<@!"+botID+">", "")
	return strings.TrimSpace(content)
}

func retrievalQuery(prompt string, referenced *discordgo.Message) string {
	// The current prompt goes first so a long reply target cannot push the
	// actual question past the query cap.
	parts := make([]string, 0, 2)
	parts = append(parts, prompt)
	if referenced != nil && strings.TrimSpace(referenced.Content) != "" {
		parts = append(parts, normalizeChatLinks(referenced.Content))
	}
	query := strings.Join(parts, "\n")
	const maxQuery = 1000
	if len([]rune(query)) > maxQuery {
		runes := []rune(query)
		query = string(runes[:maxQuery])
	}
	return query
}

func replyAuthor(message *discordgo.Message) string {
	if message == nil || message.Author == nil {
		return ""
	}
	return message.Author.Username
}

func replyText(message *discordgo.Message) string {
	if message == nil {
		return ""
	}
	return normalizeChatLinks(message.Content)
}

func chunkText(text string, max int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return []string{" "}
	}
	var out []string
	for len([]rune(text)) > max {
		runes := []rune(text)
		cut := max
		for i := max; i > max/2; i-- {
			if runes[i-1] == '\n' {
				cut = i
				break
			}
		}
		out = append(out, strings.TrimSpace(string(runes[:cut])))
		text = strings.TrimSpace(string(runes[cut:]))
	}
	if text != "" {
		out = append(out, text)
	}
	return out
}

// invitePermissions covers reading and answering in channels plus the Add
// Reactions permission used to seed rating votes.
const invitePermissions = discordgo.PermissionViewChannel |
	discordgo.PermissionSendMessages |
	discordgo.PermissionEmbedLinks |
	discordgo.PermissionReadMessageHistory |
	discordgo.PermissionSendMessagesInThreads |
	discordgo.PermissionAddReactions

func inviteLink(botID string) string {
	return "https://discord.com/oauth2/authorize?client_id=" + botID +
		"&scope=bot%20applications.commands&permissions=" + fmt.Sprint(invitePermissions)
}

type rateLimiter struct {
	mu       sync.Mutex
	last     map[string]time.Time
	interval time.Duration
}

func newRateLimiter(interval time.Duration) *rateLimiter {
	return &rateLimiter{last: make(map[string]time.Time), interval: interval}
}

func (r *rateLimiter) Allow(userID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if last, ok := r.last[userID]; ok && now.Sub(last) < r.interval {
		return false
	}
	r.last[userID] = now
	return true
}

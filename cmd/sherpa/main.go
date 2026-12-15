package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/admin"
	"github.com/metruzanca/sherpa/internal/agent"
	"github.com/metruzanca/sherpa/internal/backup"
	"github.com/metruzanca/sherpa/internal/config"
	"github.com/metruzanca/sherpa/internal/dashboard"
	"github.com/metruzanca/sherpa/internal/discord"
	"github.com/metruzanca/sherpa/internal/eval"
	"github.com/metruzanca/sherpa/internal/exemplar"
	"github.com/metruzanca/sherpa/internal/ingest"
	"github.com/metruzanca/sherpa/internal/items"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
	"github.com/metruzanca/sherpa/internal/price"
	"github.com/metruzanca/sherpa/internal/retrieve"
	"github.com/metruzanca/sherpa/internal/riven"
	"github.com/metruzanca/sherpa/internal/settings"
	"github.com/metruzanca/sherpa/internal/source"
	"github.com/metruzanca/sherpa/internal/sources/curated"
	"github.com/metruzanca/sherpa/internal/sources/mediawiki"
	"github.com/metruzanca/sherpa/internal/worldstate"
)

// These can be set at build time with
// -ldflags "-X main.version=... -X main.commit=... -X main.buildTime=...".
var (
	version   = "dev"
	commit    = ""
	buildTime = ""
)

func main() {
	config.Load()
	config.ConfigureLogging()

	if len(os.Args) < 2 {
		runBot()
		return
	}

	switch os.Args[1] {
	case "ingest":
		runIngest(os.Args[2:])
	case "eval":
		runEval(os.Args[2:])
	case "ask":
		runAsk(os.Args[2:])
	case "sync-items":
		runSyncItems(os.Args[2:])
	case "item":
		runItem(os.Args[2:])
	case "guild":
		runGuild(os.Args[2:])
	case "trace":
		runTrace(os.Args[2:])
	case "ratings":
		runRatings(os.Args[2:])
	case "credits":
		runCredits(os.Args[2:])
	case "backup":
		runBackup(os.Args[2:])
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func runBot() {
	token := config.String("TOKEN")
	if token == "" {
		log.Fatal("TOKEN is required")
	}

	profile := mustProfile(config.String("GAME_PROFILE"))
	store := openStore(profile, config.String("DB_PATH"))
	defer store.Close()

	backupCtx, stopBackups := context.WithCancel(context.Background())
	defer stopBackups()
	startBackups(backupCtx, store)

	// Discord uses each guild's own key, supplied per request through the
	// context. Do not fall back to a global key here.
	ai := newAgent(profile, "", true)
	ai.Items = store
	ai.Newswire = store
	retriever := newRetriever(store, "")
	ai.Searcher = &knowledgeSearcher{engine: retriever, store: store}
	if config.Bool("MEMORY_ENABLED") {
		ai.Memory = store
		ai.MemoryLimits = kb.MemoryLimits{
			MaxFacts:      config.Int("MEMORY_MAX_FACTS"),
			MaxFactChars:  config.Int("MEMORY_MAX_FACT_CHARS"),
			MaxFactsChars: config.Int("MEMORY_MAX_CHARS"),
		}
	}
	if market, ok := ai.Prices.(*price.WarframeMarket); ok {
		go market.Warm(context.Background())
	}
	if service, ok := ai.Vendors.(*worldstate.Service); ok && service.Catalog != nil {
		go func() {
			if err := service.Catalog.Warm(context.Background()); err != nil {
				log.Warn("vendor catalog warm failed", "err", err)
			}
		}()
	}

	bot, err := discord.New(token, store, retriever, ai, profile, discord.Config{
		ContextMessages: config.Int("CHAT_CONTEXT_MESSAGES"),
		MaxConcurrent:   config.Int("CHAT_MAX_CONCURRENT"),
		RateLimit:       time.Duration(config.Int("CHAT_RATE_LIMIT_SECONDS")) * time.Second,
		QueueWait:       time.Duration(config.Int("CHAT_QUEUE_WAIT_SECONDS")) * time.Second,
		Timeout:         time.Duration(config.Int("CHAT_TIMEOUT_SECONDS")) * time.Second,
		HealthAddr:      config.String("HEALTH_ADDR"),
		StartupMessage:  config.Bool("STARTUP_MESSAGE"),
		CommandGuildID:  config.String("DISCORD_GUILD_ID"),
		AccessContact:   config.String("ACCESS_CONTACT"),
		DenialCooldown:  time.Duration(config.Int("ACCESS_DENIAL_COOLDOWN_SECONDS")) * time.Second,
		BetaMode:        config.Bool("BETA_MODE"),
		BetaDisclaimer:  config.String("BETA_DISCLAIMER"),
		VisionEnabled:   config.Bool("VISION_ENABLED"),
		VisionMaxImages: config.Int("VISION_MAX_IMAGES"),
		VisionMaxMB:     config.Int("VISION_MAX_IMAGE_MB"),
		VisionDetail:    config.String("VISION_DETAIL"),

		RatingsEnabled: config.Bool("RATINGS_ENABLED"),

		MemoryEnabled:          config.Bool("MEMORY_ENABLED"),
		MemoryMaxFacts:         config.Int("MEMORY_MAX_FACTS"),
		MemoryMaxFactChars:     config.Int("MEMORY_MAX_FACT_CHARS"),
		MemoryMaxChars:         config.Int("MEMORY_MAX_CHARS"),
		MemoryTurnMessages:     config.Int("MEMORY_TURN_MESSAGES"),
		MemoryTurnChars:        config.Int("MEMORY_TURN_CHARS"),
		MemoryTurnMessageChars: config.Int("MEMORY_TURN_MESSAGE_CHARS"),
	})
	if err != nil {
		log.Fatal("cannot create bot", "err", err)
	}

	ingestSettings := newIngestSettings(store)
	ingestStatus := settings.NewStatusStore()

	started := time.Now()
	buildVersion, buildCommit, builtAt := buildInfo()
	adminServer := admin.New(admin.Config{
		Store:             store,
		Username:          config.String("ADMIN_USERNAME"),
		Password:          config.String("ADMIN_PASSWORD"),
		SessionTTL:        time.Duration(config.Int("ADMIN_SESSION_HOURS")) * time.Hour,
		BackupDir:         config.String("BACKUP_DIR"),
		BackupKeep:        config.Int("BACKUP_KEEP"),
		OpenRouterBaseURL: config.String("OPENROUTER_BASE_URL"),
		Settings:          ingestSettings,
		Ingest:            ingestStatus,
		Runtime: &admin.Runtime{
			Version:        buildVersion,
			Commit:         buildCommit,
			BuildTime:      builtAt,
			StartedAt:      started,
			Discord:        bot.Connected,
			InviteURL:      bot.InviteLink,
			UserInstallURL: bot.UserInstallLink,
			Stats: func() admin.Stats {
				stats := bot.Stats()
				return admin.Stats{
					Answered:   stats.Answered,
					Errors:     stats.Errors,
					Denied:     stats.Denied,
					QueueDrops: stats.QueueDrops,
				}
			},
		},
		Environment: admin.Environment{
			BetaMode:       config.Bool("BETA_MODE"),
			VectorSearch:   config.Bool("RETRIEVAL_VECTOR"),
			ItemsSync:      config.Bool("ITEMS_SYNC_ENABLED"),
			Model:          config.String("OPENROUTER_MODEL"),
			EmbeddingModel: config.String("EMBEDDING_MODEL"),
		},
	})
	if adminServer.Enabled() {
		bot.Admin = adminServer.Handler()
		log.Info("admin UI enabled", "path", "/admin/")
	} else {
		log.Info("admin UI disabled", "reason", "ADMIN_USERNAME and ADMIN_PASSWORD are not set")
	}
	bot.Dashboard = dashboard.New(store).Handler()
	log.Info("public dashboard enabled", "path", "/")
	logStartupWarnings(store)

	log.Info("starting Sherpa",
		"version", buildVersion,
		"commit", buildCommit,
		"game", profile.Game.Name,
		"model", config.String("OPENROUTER_MODEL"),
		"embedding_model", config.String("EMBEDDING_MODEL"),
		"ingest_on_start", config.Bool("INGEST_ON_START"),
	)
	if err := bot.Start(); err != nil {
		log.Fatal("cannot start bot", "err", err)
	}
	if config.Bool("INGEST_ON_START") {
		go runStartupIngest(profile, store, ingestSettings, ingestStatus)
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
	<-signals
	log.Info("shutting down")
	bot.Stop()
}

// newIngestSettings builds the runtime settings store from environment
// defaults and applies any admin overrides stored in the database.
func newIngestSettings(store *kb.Store) *settings.Store {
	values := settings.Ingest{
		Enabled:      config.Bool("INGEST_CHANGES_ENABLED"),
		BusyMinutes:  config.Int("INGEST_CHANGES_BUSY_MINUTES"),
		QuietMinutes: config.Int("INGEST_CHANGES_QUIET_MINUTES"),
		BusyPages:    config.Int("INGEST_CHANGES_BUSY_PAGES"),
		QuietCycles:  config.Int("INGEST_CHANGES_QUIET_CYCLES"),
		RefreshHours: config.Int("INGEST_REFRESH_HOURS"),
		MaxPerCycle:  config.Int("INGEST_CHANGES_MAX"),
		MinBytes:     config.Int("INGEST_CHANGES_MIN_BYTES"),
		LookbackDays: config.Int("INGEST_CHANGES_LOOKBACK_DAYS"),
	}
	if err := values.Validate(); err != nil {
		log.Warn("invalid ingest environment settings; using defaults", "err", err)
		values = settings.DefaultIngest()
	}
	cfg := settings.New(values, store)
	if err := cfg.Load(context.Background()); err != nil {
		log.Warn("cannot load ingest settings; using environment defaults", "err", err)
	}
	return cfg
}

type cycleMode int

const (
	cycleFull cycleMode = iota
	cycleChanges
)

func (m cycleMode) String() string {
	if m == cycleChanges {
		return "changes"
	}
	return "full"
}

// runStartupIngest refreshes the corpus after the health server is up, so a
// deploy does not fail its healthcheck while wiki pages are being fetched. It
// then runs a full sweep and a RecentChanges cycle on their configured
// cadences. Settings saved in the admin UI take effect without a restart.
func runStartupIngest(profile *config.Profile, db *kb.Store, cfg *settings.Store, status *settings.StatusStore) {
	ctx := context.Background()
	dbPath := config.String("DB_PATH")
	runIngestCycle(ctx, profile, db, cfg, status, "startup", dbPath, "", 0, cycleFull)
	lastFull := time.Now()

	values := cfg.Current()
	cadence := settings.LoadCadence(ctx, db, values)
	nextChange := nextChangeTime(values, cadence)
	if values.Enabled {
		// Seed the change cursor immediately. The first run is the bounded
		// new-page backfill, so it does not wait a whole cadence after a
		// deploy.
		cadence, nextChange = runScheduledChange(ctx, profile, db, cfg, status, "startup", dbPath, cadence, values)
	}
	publishSchedule(status, cadence, nextChange, lastFull.Add(refreshDuration(values.RefreshHours)))

	for {
		// Take the notification channel before reading the values: a save
		// between the two closes the channel we are about to wait on.
		changed := cfg.Changed()
		values = cfg.Current()
		nextFull := lastFull.Add(refreshDuration(values.RefreshHours))
		next := nextDeadline(nextChange, nextFull)
		wait := time.Until(next)
		if wait < 0 {
			wait = 0
		}
		timer := time.NewTimer(wait)

		select {
		case <-changed:
			timer.Stop()
			old := values
			values = cfg.Current()
			if cadenceInputsChanged(old, values) {
				cadence = settings.NewCadence(values)
				settings.SaveCadence(ctx, db, cadence)
				nextChange = nextChangeTime(values, cadence)
			}
			publishSchedule(status, cadence, nextChange, lastFull.Add(refreshDuration(values.RefreshHours)))

		case <-status.ChangeTrigger():
			timer.Stop()
			values = cfg.Current()
			cadence, nextChange = runScheduledChange(ctx, profile, db, cfg, status, "manual", dbPath, cadence, values)
			publishSchedule(status, cadence, nextChange, lastFull.Add(refreshDuration(values.RefreshHours)))

		case <-status.FullTrigger():
			timer.Stop()
			runIngestCycle(ctx, profile, db, cfg, status, "manual", dbPath, "", 0, cycleFull)
			lastFull = time.Now()
			publishSchedule(status, cadence, nextChange, lastFull.Add(refreshDuration(values.RefreshHours)))

		case <-timer.C:
			now := time.Now()
			if !nextFull.After(now) {
				runIngestCycle(ctx, profile, db, cfg, status, "scheduled", dbPath, "", 0, cycleFull)
				lastFull = time.Now()
			}
			if values.Enabled && !nextChange.After(now) {
				cadence, nextChange = runScheduledChange(ctx, profile, db, cfg, status, "scheduled", dbPath, cadence, values)
			}
			publishSchedule(status, cadence, nextChange, lastFull.Add(refreshDuration(values.RefreshHours)))
		}
	}
}

// runScheduledChange runs one change cycle and advances the cadence. A skipped
// cycle (lock held, no key) does not count as quiet.
func runScheduledChange(ctx context.Context, profile *config.Profile, db *kb.Store, cfg *settings.Store, status *settings.StatusStore, label, dbPath string, cadence settings.Cadence, values settings.Ingest) (settings.Cadence, time.Time) {
	result, backlog, ran, err := runIngestCycle(ctx, profile, db, cfg, status, label, dbPath, "", 0, cycleChanges)
	if !ran {
		return cadence, time.Now().Add(5 * time.Minute)
	}
	if err != nil {
		log.Error(label+" change ingest failed", "err", err)
		return cadence, time.Now().Add(15 * time.Minute)
	}
	cadence = cadence.Next(values, result.Changed, backlog)
	settings.SaveCadence(ctx, db, cadence)
	status.Update(func(s *settings.Status) {
		s.LastChange = time.Now()
		s.LastChanged = result.Changed
		s.LastErrors = result.Errors
		s.Backlog = backlog
	})
	return cadence, nextChangeTime(values, cadence)
}

func nextChangeTime(values settings.Ingest, cadence settings.Cadence) time.Time {
	if !values.Enabled {
		return time.Now().Add(365 * 24 * time.Hour)
	}
	return time.Now().Add(cadence.Duration())
}

func nextDeadline(change, full time.Time) time.Time {
	if full.Before(change) {
		return full
	}
	return change
}

func refreshDuration(hours int) time.Duration {
	if hours <= 0 {
		return 24 * time.Hour
	}
	return time.Duration(hours) * time.Hour
}

func cadenceInputsChanged(old, next settings.Ingest) bool {
	return old.Enabled != next.Enabled ||
		old.BusyMinutes != next.BusyMinutes ||
		old.QuietMinutes != next.QuietMinutes ||
		old.BusyPages != next.BusyPages ||
		old.QuietCycles != next.QuietCycles
}

func publishSchedule(status *settings.StatusStore, cadence settings.Cadence, nextChange, nextFull time.Time) {
	status.Update(func(s *settings.Status) {
		s.CurrentInterval = cadence.Duration()
		s.NextChange = nextChange
		s.NextFull = nextFull
	})
}

// runIngestCycle runs one full ingest or one change cycle. It reports whether
// the cycle ran so the scheduler does not treat a skipped cycle as quiet.
func runIngestCycle(ctx context.Context, profile *config.Profile, db *kb.Store, cfg *settings.Store, status *settings.StatusStore, label, dbPath, sourceID string, limit int, mode cycleMode) (ingestResult, int, bool, error) {
	key := config.String("OPENROUTER_API_KEY")
	if key == "" {
		log.Warn(label+" ingest skipped", "reason", "OPENROUTER_API_KEY is not set")
		return ingestResult{}, 0, false, nil
	}
	embedder := newEmbedder(key)
	if provider, err := llm.CheckProvider(ctx, key, config.String("OPENROUTER_BASE_URL"), embedder); err != nil {
		log.Warn(label+" ingest skipped", "err", err)
		return ingestResult{}, 0, false, err
	} else if provider.CheckedCredits {
		log.Info(label+" ingest provider", "remaining_credits", provider.Remaining)
	}

	lock, err := ingest.AcquireLock(dbPath)
	if err != nil {
		log.Warn(label+" ingest skipped", "err", err)
		return ingestResult{}, 0, false, nil
	}
	defer lock.Release()

	// Use a separate connection so the bot's reads are not serialized behind
	// ingestion, matching the old manual ingest-over-SSH setup.
	store, err := kb.Open(dbPath, config.Int("EMBEDDING_DIMENSIONS"), profile)
	if err != nil {
		log.Error(label+" ingest cannot open database", "err", err)
		return ingestResult{}, 0, false, err
	}
	defer store.Close()

	status.Update(func(s *settings.Status) {
		s.Running = true
		s.Mode = mode.String()
	})
	defer status.Update(func(s *settings.Status) {
		s.Running = false
		s.Mode = ""
	})

	values := cfg.Current()
	if mode == cycleChanges {
		return runChangeCycle(ctx, profile, store, db, cfg, status, label, sourceID, values, embedder)
	}

	log.Info(label+" ingest starting", "mode", mode.String())
	result, err := ingestAll(ctx, profile, store, db, embedder, sourceID, limit, nil, false)
	if err != nil {
		log.Error(label+" ingest failed", "err", err)
		return result, 0, true, err
	}
	log.Info(label+" ingest finished",
		"sources", result.Ran,
		"seen", result.Seen,
		"skipped", result.Skipped,
		"changed", result.Changed,
		"chunks", result.Chunks,
		"errors", result.Errors,
	)
	return result, 0, true, nil
}

// runChangeCycle polls MediaWiki RecentChanges and ingests only the changed
// refs. The cursor advances after the attempt, so a crash re-reads the window
// rather than skipping it.
func runChangeCycle(ctx context.Context, profile *config.Profile, store, db *kb.Store, cfg *settings.Store, status *settings.StatusStore, label, sourceID string, values settings.Ingest, embedder llm.Embedder) (ingestResult, int, bool, error) {
	if !values.Enabled {
		return ingestResult{}, 0, false, nil
	}
	client, ok := wikiChangeClient(profile)
	if !ok {
		log.Warn(label + " change ingest skipped: no mediawiki source")
		return ingestResult{}, 0, false, nil
	}

	raw, haveCursor := settings.LoadChangeCursor(ctx, db)
	since, parsed := mediawiki.ParseChangeCursor(raw)
	firstRun := !haveCursor || !parsed
	if !parsed {
		since = mediawiki.ChangeCursor{
			Timestamp: time.Now().UTC().Add(-time.Duration(values.LookbackDays) * 24 * time.Hour),
		}
	}

	related := make(map[string][]string)
	if pages, err := collectRelatedPages(ctx, profile); err != nil {
		log.Warn("cannot collect guide related pages", "err", err)
	} else {
		for _, src := range profile.Sources {
			if src.SeedFromGuidance {
				related[src.ID] = pages
			}
		}
	}

	// The first run is a one-time lookback for new pages only. It is not
	// capped like a normal cycle, and the cursor then jumps to now so the
	// backlog of old edits does not take days to drain. The full sweep covers
	// any page the backfill misses.
	discoveryValues := values
	if firstRun {
		discoveryValues.MaxPerCycle = 500
	}
	result, err := discoverWikiChanges(ctx, profile, db, client, since, time.Now().UTC(), firstRun, discoveryValues, related)
	if err != nil {
		return ingestResult{}, 0, true, err
	}
	next := result.Next
	if firstRun {
		next = mediawiki.ChangeCursor{Timestamp: time.Now().UTC()}
		if result.Backlog > 0 {
			log.Warn(label + " change backfill capped; the full sweep will catch the rest")
		}
	}
	status.Update(func(s *settings.Status) { s.Cursor = next.String() })
	log.Info(label+" change discovery",
		"events", result.Events,
		"titles", result.Titles,
		"known", result.Known,
		"matched", result.Matched,
		"templates", result.TemplateMatched,
		"missing", result.SkippedMissing,
		"redirects", result.SkippedRedirect,
		"short", result.SkippedShort,
		"excluded", result.SkippedExcluded,
		"unmatched", result.SkippedUnmatched,
		"backlog", result.Backlog,
		"backfill", firstRun,
	)
	if len(result.Unmatched) > 0 {
		sample := result.Unmatched
		if len(sample) > 15 {
			sample = sample[:15]
		}
		log.Info(label+" change unmatched titles", "titles", strings.Join(sample, "; "))
	}
	for sourceID, titles := range result.DynamicRefs {
		existing := settings.LoadDynamicRefs(ctx, db, sourceID)
		merged := settings.MergeDynamicRefs(existing, titles, 500)
		settings.SaveDynamicRefs(ctx, db, sourceID, merged)
		log.Info(label+" change template seeds", "source", sourceID, "added", len(titles), "total", len(merged))
	}

	if len(result.Refs) == 0 {
		settings.SaveChangeCursor(ctx, db, next.String())
		return ingestResult{}, result.Backlog, true, nil
	}
	if sourceID != "" {
		for id := range result.Refs {
			if id != sourceID {
				delete(result.Refs, id)
			}
		}
	}

	ingested, err := ingestAll(ctx, profile, store, db, embedder, sourceID, 0, result.Refs, true)
	settings.SaveChangeCursor(ctx, db, next.String())
	status.Update(func(s *settings.Status) {
		s.Cursor = next.String()
		s.LastChange = time.Now()
		s.LastChanged = ingested.Changed
		s.LastErrors = ingested.Errors
		s.Backlog = result.Backlog
	})
	if err != nil {
		return ingested, result.Backlog, true, err
	}
	log.Info(label+" change ingest finished",
		"sources", ingested.Ran,
		"seen", ingested.Seen,
		"skipped", ingested.Skipped,
		"changed", ingested.Changed,
		"chunks", ingested.Chunks,
		"errors", ingested.Errors,
	)
	return ingested, result.Backlog, true, nil
}

func wikiChangeClient(profile *config.Profile) (*mediawiki.Client, bool) {
	for _, src := range profile.Sources {
		if src.Kind != "mediawiki" {
			continue
		}
		return mediawiki.New(src.BaseURL, src.UserAgent, nil), true
	}
	return nil, false
}

func runIngest(args []string) {
	fs := flag.NewFlagSet("ingest", flag.ExitOnError)
	profilePath := fs.String("profile", config.String("GAME_PROFILE"), "game profile path")
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	sourceID := fs.String("source", "", "only ingest this source id")
	limit := fs.Int("limit", config.Int("INGEST_LIMIT"), "maximum documents per source (0 for all)")
	changes := fs.Bool("changes", false, "only ingest recent wiki changes")
	_ = fs.Parse(args)

	profile := mustProfile(*profilePath)
	store := openStore(profile, *dbPath)
	defer store.Close()
	requireOpenRouterKey()

	cfg := newIngestSettings(store)
	status := settings.NewStatusStore()
	mode := cycleFull
	if *changes {
		mode = cycleChanges
	}
	result, _, _, err := runIngestCycle(context.Background(), profile, store, cfg, status, "manual", *dbPath, *sourceID, *limit, mode)
	if err != nil {
		log.Error("ingestion failed", "err", err)
	}
	if mode == cycleFull && result.Ran == 0 {
		log.Fatal("no ingestable sources found")
	}
	if result.Errors > 0 {
		log.Warn("ingestion finished with errors", "errors", result.Errors)
	}
}

type ingestResult struct {
	Ran      int
	Seen     int
	Skipped  int
	Changed  int
	Chunks   int
	Errors   int
	Archived int
}

// ingestAll runs every configured non-live source. Guide related pages are
// merged into wiki seeds so new guidance pulls in the pages it depends on. An
// incremental run takes explicit refs for each source instead of listing.
func ingestAll(ctx context.Context, profile *config.Profile, store, db *kb.Store, embedder llm.Embedder, sourceID string, limit int, refs map[string][]string, incremental bool) (ingestResult, error) {
	var result ingestResult
	var related []string
	if !incremental {
		var err error
		related, err = collectRelatedPages(ctx, profile)
		if err != nil {
			log.Warn("cannot collect guide related pages", "err", err)
		}
	}

	for _, src := range profile.Sources {
		if sourceID != "" && src.ID != sourceID {
			continue
		}
		if src.Live {
			log.Info("skipping live source", "source", src.ID, "kind", src.Kind)
			continue
		}
		var sourceRefs []string
		if incremental {
			sourceRefs = refs[src.ID]
			if len(sourceRefs) == 0 {
				continue
			}
		}
		var extraSeeds []string
		if src.SeedFromGuidance && !incremental {
			extraSeeds = append(extraSeeds, related...)
		}
		if !incremental && src.Kind == "mediawiki" {
			extraSeeds = append(extraSeeds, settings.LoadDynamicRefs(ctx, db, src.ID)...)
		}
		adapter, err := adapterFor(src, extraSeeds)
		if err != nil {
			log.Warn("skipping source", "source", src.ID, "err", err)
			continue
		}
		result.Ran++
		sourceLimit := limit
		if incremental {
			sourceLimit = 0
			log.Info("ingesting source", "source", src.ID, "kind", src.Kind, "refs", len(sourceRefs))
		} else {
			log.Info("ingesting source", "source", src.ID, "kind", src.Kind, "limit", limit)
		}
		ingester := &ingest.Ingester{
			Store:       store,
			Embedder:    embedder,
			Adapter:     adapter,
			SourceID:    src.ID,
			Source:      src,
			MaxChars:    config.Int("INGEST_MAX_CHARS"),
			Limit:       sourceLimit,
			FactType:    "mechanics",
			Refs:        sourceRefs,
			KeepMissing: incremental,
		}
		stats, err := ingester.Run(ctx)
		result.Seen += stats.Seen
		result.Skipped += stats.Skipped
		result.Changed += stats.Changed
		result.Chunks += stats.Chunks
		result.Errors += stats.Errors
		result.Archived += stats.Archived
		if err != nil {
			result.Errors++
			log.Error("ingestion failed", "source", src.ID, "err", err)
			continue
		}
		log.Info("ingestion finished",
			"source", src.ID,
			"seen", stats.Seen,
			"skipped", stats.Skipped,
			"changed", stats.Changed,
			"chunks", stats.Chunks,
			"archived", stats.Archived,
			"errors", stats.Errors,
		)
	}
	return result, nil
}

func collectRelatedPages(ctx context.Context, profile *config.Profile) ([]string, error) {
	seen := make(map[string]bool)
	var out []string
	for _, src := range profile.Sources {
		if src.Role != "guidance" {
			continue
		}
		adapter, err := adapterFor(src, nil)
		if err != nil {
			log.Warn("cannot read guidance related pages", "source", src.ID, "err", err)
			continue
		}
		provider, ok := adapter.(source.RelatedPageProvider)
		if !ok {
			continue
		}
		pages, err := provider.RelatedPages(ctx)
		if err != nil {
			return out, err
		}
		for _, page := range pages {
			key := pageKey(page)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, page)
		}
	}
	return out, nil
}

func mergeSeeds(seeds, extra []string) []string {
	out := make([]string, 0, len(seeds)+len(extra))
	seen := make(map[string]bool, len(seeds)+len(extra))
	for _, list := range [][]string{seeds, extra} {
		for _, page := range list {
			key := pageKey(page)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, strings.TrimSpace(page))
		}
	}
	return out
}

func pageKey(page string) string {
	page = strings.ToLower(strings.TrimSpace(page))
	page = strings.ReplaceAll(page, "_", " ")
	return strings.Join(strings.Fields(page), " ")
}

func runSyncItems(args []string) {
	fs := flag.NewFlagSet("sync-items", flag.ExitOnError)
	profilePath := fs.String("profile", config.String("GAME_PROFILE"), "game profile path")
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	version := fs.String("version", "", "WFCD item data version (default: latest)")
	force := fs.Bool("force", false, "refresh even when the version is unchanged")
	timeout := fs.Duration("timeout", time.Duration(config.Int("ITEMS_SYNC_TIMEOUT_SECONDS"))*time.Second, "sync timeout")
	_ = fs.Parse(args)

	profile := mustProfile(*profilePath)
	store := openStore(profile, *dbPath)
	defer store.Close()

	syncer := &items.Syncer{
		Store:       store,
		RegistryURL: config.String("ITEMS_REGISTRY_URL"),
		BaseURL:     config.String("ITEMS_BASE_URL"),
		Version:     *version,
		Force:       *force,
		Timeout:     *timeout,
	}
	stats, err := syncer.Sync(context.Background())
	if err != nil {
		log.Fatal("item sync failed", "err", err)
	}
	if stats.Skipped {
		log.Info("item data is current", "version", stats.Version)
		return
	}
	log.Info("item sync complete",
		"version", stats.Version,
		"files", stats.Files,
		"items", stats.Items,
		"stats", stats.Stats,
		"duration", stats.Duration,
	)
}

var itemFilterPattern = regexp.MustCompile(`^\s*([A-Za-z0-9_]+)\s*(>=|<=|>|<|=)\s*(-?[0-9]+(?:\.[0-9]+)?)\s*$`)

type itemFilterFlags []kb.ItemFilter

func (f *itemFilterFlags) String() string {
	parts := make([]string, 0, len(*f))
	for _, filter := range *f {
		parts = append(parts, fmt.Sprintf("%s%s%g", filter.Stat, filter.Op, filter.Value))
	}
	return strings.Join(parts, ",")
}

func (f *itemFilterFlags) Set(value string) error {
	filter, err := parseItemFilter(value)
	if err != nil {
		return err
	}
	*f = append(*f, filter)
	return nil
}

func parseItemFilter(value string) (kb.ItemFilter, error) {
	match := itemFilterPattern.FindStringSubmatch(value)
	if match == nil {
		return kb.ItemFilter{}, fmt.Errorf("invalid filter %q, want stat>=value", value)
	}
	amount, err := strconv.ParseFloat(match[3], 64)
	if err != nil {
		return kb.ItemFilter{}, fmt.Errorf("invalid filter value %q: %w", match[3], err)
	}
	return kb.ItemFilter{Stat: match[1], Op: match[2], Value: amount}, nil
}

// runItem prints exactly what query_item_stats returns, without a model call.
// The -raw flag adds every stored form and raw value for debugging ingest.
func runItem(args []string) {
	fs := flag.NewFlagSet("item", flag.ExitOnError)
	profilePath := fs.String("profile", config.String("GAME_PROFILE"), "game profile path")
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	name := fs.String("name", "", "item name, exact or partial")
	category := fs.String("category", "", "category filter")
	itemType := fs.String("type", "", "item type filter")
	form := fs.String("form", "", "attack form, for example Beam")
	sortBy := fs.String("sort", "", "stat key to sort by")
	order := fs.String("order", "", "sort order: asc or desc")
	limit := fs.Int("limit", 25, "maximum items to return (max 25)")
	raw := fs.Bool("raw", false, "print every stored stat row for each matched item")
	var filters itemFilterFlags
	fs.Var(&filters, "filter", "stat filter such as crit_chance>=10 (repeatable)")
	_ = fs.Parse(args)

	profile := mustProfile(*profilePath)
	store := openStore(profile, *dbPath)
	defer store.Close()
	ctx := context.Background()

	query := kb.ItemQuery{
		Name:      *name,
		Category:  *category,
		ItemType:  *itemType,
		Form:      *form,
		SortBy:    *sortBy,
		Order:     *order,
		Limit:     *limit,
		Filters:   filters,
		WithForms: *name != "",
	}
	items, err := store.QueryItems(ctx, query)
	if err != nil {
		log.Fatal("item query failed", "err", err)
	}
	total, err := store.CountItems(ctx, query)
	if err != nil {
		log.Fatal("item count failed", "err", err)
	}

	if *raw {
		out := make([]map[string]any, 0, len(items))
		for _, item := range items {
			stats, err := store.ItemStats(ctx, item.ID)
			if err != nil {
				log.Fatal("item stats failed", "item", item.Name, "err", err)
			}
			rows := make([]map[string]any, 0, len(stats))
			for _, stat := range stats {
				rows = append(rows, map[string]any{
					"form":  stat.Form,
					"key":   stat.Key,
					"value": stat.Value,
					"raw":   stat.Raw,
					"unit":  stat.Unit,
				})
			}
			out = append(out, map[string]any{
				"id":           item.ID,
				"name":         item.Name,
				"category":     item.Category,
				"type":         item.ItemType,
				"mastery_rank": item.MasteryRank,
				"rarity":       item.Rarity,
				"tradable":     item.Tradable,
				"url":          item.WikiURL,
				"image_url":    item.ImageURL,
				"unreleased":   item.Unreleased,
				"effects":      item.Effects,
				"stats":        rows,
			})
		}
		printItemJSON(map[string]any{"count": len(items), "total": total, "items": out})
		return
	}

	printItemJSON(map[string]any{
		"count": len(items),
		"total": total,
		"items": agent.FormatItems(items, query),
	})
}

func printItemJSON(value any) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		log.Fatal("cannot encode item result", "err", err)
	}
	fmt.Println(string(data))
}

func runGuild(args []string) {
	if len(args) == 0 {
		guildUsage()
		os.Exit(2)
	}
	switch args[0] {
	case "add":
		runGuildAdd(args[1:])
	case "remove":
		runGuildRemove(args[1:])
	case "list":
		runGuildList(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown guild command %q\n\n", args[0])
		guildUsage()
		os.Exit(2)
	}
}

func runGuildAdd(args []string) {
	fs := flag.NewFlagSet("guild add", flag.ExitOnError)
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	guildID := fs.String("guild", "", "Discord guild id")
	name := fs.String("name", "", "guild name")
	key := fs.String("key", "", "OpenRouter key (prefer SHERPA_GUILD_KEY)")
	roles := fs.String("roles", "", "comma or space separated Discord role ids")
	_ = fs.Parse(args)

	id := strings.TrimSpace(*guildID)
	if id == "" {
		log.Fatal("-guild is required")
	}
	apiKey := strings.TrimSpace(*key)
	if apiKey == "" {
		apiKey = config.String("SHERPA_GUILD_KEY")
	}
	if apiKey == "" {
		log.Fatal("an OpenRouter key is required: use -key or SHERPA_GUILD_KEY")
	}

	store := openGuildStore(*dbPath)
	defer store.Close()
	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:           id,
		Name:         *name,
		APIKey:       apiKey,
		AllowedRoles: splitList(*roles),
	}); err != nil {
		log.Fatal("cannot authorize guild", "err", err)
	}
	log.Info("guild authorized", "guild", id, "name", strings.TrimSpace(*name), "key", kb.MaskKey(apiKey), "roles", splitList(*roles))
}

func runGuildRemove(args []string) {
	fs := flag.NewFlagSet("guild remove", flag.ExitOnError)
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	guildID := fs.String("guild", "", "Discord guild id")
	_ = fs.Parse(args)

	id := strings.TrimSpace(*guildID)
	if id == "" {
		log.Fatal("-guild is required")
	}
	store := openGuildStore(*dbPath)
	defer store.Close()
	removed, err := store.RemoveGuild(context.Background(), id)
	if err != nil {
		log.Fatal("cannot remove guild", "err", err)
	}
	if !removed {
		log.Info("guild was not authorized", "guild", id)
		return
	}
	log.Info("guild authorization removed", "guild", id)
}

func runGuildList(args []string) {
	fs := flag.NewFlagSet("guild list", flag.ExitOnError)
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	_ = fs.Parse(args)

	store := openGuildStore(*dbPath)
	defer store.Close()
	guilds, err := store.ListGuilds(context.Background())
	if err != nil {
		log.Fatal("cannot list guilds", "err", err)
	}
	if len(guilds) == 0 {
		fmt.Println("no authorized guilds")
		return
	}
	fmt.Printf("%-22s %-30s %-24s %-24s %s\n", "GUILD", "NAME", "KEY", "ROLES", "UPDATED")
	for _, guild := range guilds {
		updated := ""
		if !guild.UpdatedAt.IsZero() {
			updated = guild.UpdatedAt.UTC().Format(time.RFC3339)
		}
		roles := strings.Join(guild.AllowedRoles, ",")
		if roles == "" {
			roles = "-"
		}
		fmt.Printf("%-22s %-30s %-24s %-24s %s\n", guild.ID, guild.Name, kb.MaskKey(guild.APIKey), roles, updated)
	}
}

func openGuildStore(path string) *kb.Store {
	store, err := kb.Open(path, config.Int("EMBEDDING_DIMENSIONS"), nil)
	if err != nil {
		log.Fatal("cannot open database", "path", path, "err", err)
	}
	return store
}

func splitList(value string) []string {
	return strings.Fields(strings.ReplaceAll(value, ",", " "))
}

// splitTitles keeps commas as the only separator, because guide titles contain
// spaces.
func splitTitles(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func guildUsage() {
	fmt.Println(`sherpa guild commands

Usage:
  sherpa guild add -guild <id> [-name <name>] [-roles <ids>] [-key <key>]
  sherpa guild list
  sherpa guild remove -guild <id>

The key can be passed with -key or the SHERPA_GUILD_KEY environment variable.
-roles accepts comma or space separated role ids. The guild owner and admins
always pass. Re-running add rotates the key and preserves roles when -roles is
omitted. The full key is never printed.`)
}

// answeredEvalThreshold is where an answered run needs -full. A filtered or
// limited run stays cheap; a full one can spend real credits.
const answeredEvalThreshold = 25

// defaultEvalOutput keeps the corpus check and the answered run apart.
func defaultEvalOutput(answers bool) string {
	if answers {
		return "./eval/results-answers.json"
	}
	return "./eval/results.json"
}

// answeredQuestionCount applies -limit to the count the guard checks.
func answeredQuestionCount(total, limit int) int {
	if limit > 0 && limit < total {
		return limit
	}
	return total
}

// answeredEvalBlock reports whether an answered run needs confirmation. It
// returns the message to print when it does.
func answeredEvalBlock(questionCount int, full bool, rounds int) (string, bool) {
	if full || questionCount <= answeredEvalThreshold {
		return "", false
	}
	if rounds <= 0 {
		rounds = 4
	}
	return fmt.Sprintf("answered eval: %d questions, up to about %d model calls.\nnarrow with -id, -limit, or -changed, or pass -full to confirm",
		questionCount, questionCount*(rounds+2)), true
}

func runEval(args []string) {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	profilePath := fs.String("profile", config.String("GAME_PROFILE"), "game profile path")
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	goldenPath := fs.String("golden", "./eval/warframe.yaml", "golden question set")
	answers := fs.Bool("answers", false, "also generate answers and check them")
	full := fs.Bool("full", false, "confirm a full answered eval")
	allFlag := fs.Bool("all", false, "include corpus-only questions in an answered run")
	strict := fs.Bool("strict", false, "exit non-zero when a source expectation fails")
	limit := fs.Int("limit", 0, "maximum questions")
	concurrency := fs.Int("concurrency", 1, "questions to evaluate at once; keep at 1 when other eval runs may share the account")
	ids := fs.String("id", "", "comma separated question ids")
	factTypes := fs.String("fact-type", "", "comma separated fact types")
	guidance := fs.String("guidance", "", "comma separated guide titles")
	changed := fs.String("changed", "", "limit to questions affected by changes since this git ref")
	output := fs.String("output", "", "write a JSON report to this path (empty to skip)")
	_ = fs.Parse(args)
	outputSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "output" {
			outputSet = true
		}
	})
	if !outputSet {
		*output = defaultEvalOutput(*answers)
	}

	profile := mustProfile(*profilePath)
	all, err := eval.Load(*goldenPath)
	if err != nil {
		log.Fatal("cannot load eval set", "err", err)
	}

	filter := eval.Filter{
		IDs:       splitList(*ids),
		FactTypes: splitList(*factTypes),
		Guidance:  splitTitles(*guidance),
	}
	filtered := !filter.Empty()
	runAll := false
	if *changed != "" {
		filtered = true
		paths, err := changedPaths(*changed)
		if err != nil {
			log.Fatal("cannot list changed files", "ref", *changed, "err", err)
		}
		affected := eval.AffectedQuestions(paths, all, guideTitles(profile))
		for _, reason := range affected.Reasons {
			fmt.Printf("  %s\n", reason)
		}
		for _, warning := range affected.Warnings {
			log.Warn("eval selection", "warning", warning)
		}
		if affected.All {
			runAll = true
		} else {
			filter.IDs = append(filter.IDs, affected.Filter.IDs...)
			filter.FactTypes = append(filter.FactTypes, affected.Filter.FactTypes...)
			filter.Guidance = append(filter.Guidance, affected.Filter.Guidance...)
		}
	}

	set := all
	subset := filtered && !runAll
	switch {
	case runAll:
		fmt.Printf("selected every question (%d)\n", len(all.Questions))
	case subset:
		set = eval.Select(all, filter)
		fmt.Printf("selected %d of %d questions\n", len(set.Questions), len(all.Questions))
		if len(set.Questions) == 0 {
			fmt.Println("no questions affected; nothing to run")
			return
		}
	}

	if *answers && !*allFlag && len(filter.IDs) == 0 {
		core := eval.CoreQuestions(set.Questions)
		skipped := len(set.Questions) - len(core)
		if len(core) == 0 {
			fmt.Println("no core questions selected; pass -all to include corpus-only questions")
			os.Exit(1)
		}
		set = &eval.GoldenSet{Questions: core}
		if skipped > 0 {
			fmt.Printf("skipped %d corpus-only questions; pass -all to include them\n", skipped)
		}
	}

	if *answers {
		effective := answeredQuestionCount(len(set.Questions), *limit)
		if message, blocked := answeredEvalBlock(effective, *full, config.Int("CHAT_MAX_ROUNDS")); blocked {
			fmt.Println(message)
			os.Exit(1)
		}
	}

	store := openStore(profile, *dbPath)
	defer store.Close()
	key := requireOpenRouterKey()
	retriever := newRetriever(store, key)
	if status, err := llm.CheckProvider(context.Background(), key, config.String("OPENROUTER_BASE_URL"), retriever.Embedder); err != nil {
		log.Fatal("provider check failed", "err", err)
	} else if status.CheckedCredits {
		log.Info("eval provider", "remaining_credits", status.Remaining)
	}

	var ai *agent.Agent
	if *answers {
		ai = newAgent(profile, key, false)
		ai.Items = store
		ai.Newswire = store
		ai.Searcher = &knowledgeSearcher{engine: retriever, store: store}
	}
	summary, err := eval.Run(context.Background(), retriever, profile, set, eval.RunOptions{
		Limit:       *limit,
		Concurrency: *concurrency,
	}, ai)
	if err != nil {
		log.Fatal("eval failed", "err", err)
	}
	summary.Print()
	if *output != "" && (outputSet || !subset) {
		if err := eval.WriteReport(*output, summary); err != nil {
			log.Fatal("cannot write eval report", "err", err)
		}
		reportPath := *output
		if abs, err := filepath.Abs(*output); err == nil {
			reportPath = abs
		}
		fmt.Printf("report: %s\n", reportPath)
	} else if subset {
		fmt.Println("filtered run; report skipped (pass -output to write one)")
	}
	if *strict {
		failures := summary.Questions - summary.SourceHits
		failures += summary.GuidanceQuestions - summary.GuidanceHits
		failures += summary.ForbiddenSources
		if failures > 0 {
			os.Exit(1)
		}
	}
}

// changedPaths lists the working tree changes since ref, including untracked
// files so a new guide still selects its questions.
func changedPaths(ref string) ([]string, error) {
	tracked, err := gitLines("diff", "--name-only", ref)
	if err != nil {
		return nil, err
	}
	untracked, err := gitLines("ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	return append(tracked, untracked...), nil
}

func gitLines(args ...string) ([]string, error) {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, err
	}
	var lines []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// guideTitles resolves a changed curated file to the title retrieval matches on.
func guideTitles(profile *config.Profile) func(string) (string, bool) {
	return func(file string) (string, bool) {
		for _, src := range profile.Sources {
			if src.Kind != "curated_markdown" || src.Path == "" {
				continue
			}
			rel, err := filepath.Rel(filepath.Clean(src.Path), filepath.Clean(file))
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			doc, err := curated.New(src.Path).Fetch(context.Background(), filepath.ToSlash(rel))
			if err != nil {
				return "", false
			}
			return doc.Title, strings.TrimSpace(doc.Title) != ""
		}
		return "", false
	}
}

func runAsk(args []string) {
	fs := flag.NewFlagSet("ask", flag.ExitOnError)
	profilePath := fs.String("profile", config.String("GAME_PROFILE"), "game profile path")
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	question := fs.String("question", "", "question to ask")
	_ = fs.Parse(args)

	if strings.TrimSpace(*question) == "" {
		log.Fatal("-question is required")
	}
	profile := mustProfile(*profilePath)
	store := openStore(profile, *dbPath)
	defer store.Close()

	key := requireOpenRouterKey()
	query := profile.ExpandAbbreviations(*question)
	factType := profile.DetectFactType(query)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.Int("CHAT_TIMEOUT_SECONDS"))*time.Second)
	defer cancel()

	start := time.Now()
	retriever := newRetriever(store, key)
	// The agent owns retrieval, so only resolve identity here.
	retrieval, err := retriever.Identify(ctx, query, factType, nil)
	if err != nil {
		log.Fatal("retrieval failed", "err", err)
	}
	retrievalDone := time.Now()

	agentStart := time.Now()
	ai := newAgent(profile, key, true)
	ai.Items = store
	ai.Newswire = store
	ai.Searcher = &knowledgeSearcher{engine: retriever, store: store}
	answer, err := ai.Ask(ctx, agent.Request{
		Prompt:            query,
		Author:            "cli",
		Deprecated:        retrieval.Deprecated,
		Items:             retrieval.Items,
		Myth:              retrieval.Myth,
		GuidanceSuggested: retrieval.GuidanceSuggested,
		FactType:          factType,
		AllowPrice:        factType == "prices",
		Now:               time.Now(),
	})
	agentDone := time.Now()
	if err != nil {
		log.Fatal("answer failed", "err", err)
	}
	fmt.Fprintf(os.Stderr, "retrieval=%s agent=%s total=%s\n",
		retrievalDone.Sub(start).Round(time.Millisecond),
		agentDone.Sub(agentStart).Round(time.Millisecond),
		time.Since(start).Round(time.Millisecond),
	)
	fmt.Println(answer.Text)
}

func runTrace(args []string) {
	fs := flag.NewFlagSet("trace", flag.ExitOnError)
	profilePath := fs.String("profile", config.String("GAME_PROFILE"), "game profile path")
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	id := fs.String("id", "", "answer message id to print")
	clear := fs.Bool("clear", false, "delete every stored trace")
	recent := fs.Int("recent", 0, "list recent traces (default 10 when no id is given)")
	_ = fs.Parse(args)

	profile := mustProfile(*profilePath)
	store := openStore(profile, *dbPath)
	defer store.Close()
	ctx := context.Background()

	if *clear {
		removed, err := store.ClearDebugTraces(ctx)
		if err != nil {
			log.Fatal("cannot clear traces", "err", err)
		}
		fmt.Printf("cleared %d traces\n", removed)
		return
	}
	if strings.TrimSpace(*id) != "" {
		trace, ok, err := store.DebugTraceFor(ctx, *id)
		if err != nil {
			log.Fatal("cannot read trace", "err", err)
		}
		if !ok {
			fmt.Println("no trace stored for that message")
			return
		}
		fmt.Printf("message: %s\nstage: %s\ncaptured: %s\n\n%s\n",
			trace.MessageID,
			trace.Stage,
			trace.CapturedAt.UTC().Format(time.RFC3339),
			trace.Payload,
		)
		return
	}

	traces, err := store.RecentDebugTraces(ctx, *recent)
	if err != nil {
		log.Fatal("cannot list traces", "err", err)
	}
	if len(traces) == 0 {
		fmt.Println("no stored traces")
		return
	}
	for _, trace := range traces {
		fmt.Printf("%s  %-12s  %s  %s\n",
			trace.MessageID,
			trace.Stage,
			trace.CapturedAt.UTC().Format("2006-01-02 15:04"),
			tracePreview(trace.Question),
		)
	}
}

func tracePreview(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= 60 {
		return string(runes)
	}
	return string(runes[:60]) + "..."
}

func runCredits(args []string) {
	fs := flag.NewFlagSet("credits", flag.ExitOnError)
	_ = fs.Parse(args)
	key := requireOpenRouterKey()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	credits, err := llm.FetchCredits(ctx, key, config.String("OPENROUTER_BASE_URL"))
	if err != nil {
		log.Fatal("cannot read credits", "err", err)
	}
	fmt.Printf("total: %.2f\nusage: %.2f\nremaining: %.2f\n",
		credits.TotalCredits, credits.TotalUsage, credits.TotalCredits-credits.TotalUsage)
}

func runRatings(args []string) {
	fs := flag.NewFlagSet("ratings", flag.ExitOnError)
	profilePath := fs.String("profile", config.String("GAME_PROFILE"), "game profile path")
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	vote := fs.String("vote", "", "only up or down")
	limit := fs.Int("limit", 50, "maximum ratings")
	asJSON := fs.Bool("json", false, "print JSON")
	_ = fs.Parse(args)

	voteFilter := strings.ToLower(strings.TrimSpace(*vote))
	if voteFilter != "" && voteFilter != "up" && voteFilter != "down" {
		log.Fatal("-vote must be up or down")
	}
	if *limit <= 0 {
		*limit = 50
	}
	profile := mustProfile(*profilePath)
	store := openStore(profile, *dbPath)
	defer store.Close()

	// A vote filter needs more rows than the requested page, because the
	// store returns the newest first regardless of vote.
	fetch := *limit
	if voteFilter != "" {
		fetch = 200
	}
	ratings, err := store.ResponseRatings(context.Background(), fetch)
	if err != nil {
		log.Fatal("cannot read ratings", "err", err)
	}
	ratings = filterRatings(ratings, voteFilter)
	if len(ratings) > *limit {
		ratings = ratings[:*limit]
	}
	if *asJSON {
		if ratings == nil {
			ratings = []kb.ResponseRating{}
		}
		data, err := json.MarshalIndent(ratings, "", "  ")
		if err != nil {
			log.Fatal("cannot encode ratings", "err", err)
		}
		fmt.Println(string(data))
		return
	}
	if len(ratings) == 0 {
		fmt.Println("no rated answers")
		return
	}
	ids := make([]string, 0, len(ratings))
	for _, rating := range ratings {
		ids = append(ids, rating.MessageID)
	}
	suggestions, err := store.SuggestionsFor(context.Background(), ids)
	if err != nil {
		log.Warn("cannot read suggestions", "err", err)
	}
	for _, rating := range ratings {
		fmt.Printf("[%s] %s\n", rating.Vote, rating.RatedAt.UTC().Format(time.RFC3339))
		if rating.Link != "" {
			fmt.Printf("link: %s\n", rating.Link)
		}
		fmt.Printf("Q: %s\nA: %s\n", strings.TrimSpace(rating.Question), strings.TrimSpace(rating.Text))
		for _, suggestion := range suggestions[rating.MessageID] {
			author := suggestion.UserName
			if author == "" {
				author = "unknown"
			}
			fmt.Printf("Suggestion (%s): %s\n", author, suggestion.Suggestion)
		}
		fmt.Println()
	}
}

// filterRatings keeps the requested vote. An empty vote keeps every row.
func filterRatings(ratings []kb.ResponseRating, vote string) []kb.ResponseRating {
	vote = strings.ToLower(strings.TrimSpace(vote))
	if vote == "" {
		return ratings
	}
	out := make([]kb.ResponseRating, 0, len(ratings))
	for _, rating := range ratings {
		if strings.EqualFold(rating.Vote, vote) {
			out = append(out, rating)
		}
	}
	return out
}

func runBackup(args []string) {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	dbPath := fs.String("db", config.String("DB_PATH"), "database path")
	dir := fs.String("dir", config.String("BACKUP_DIR"), "backup directory")
	_ = fs.Parse(args)

	store, err := kb.Open(*dbPath, config.Int("EMBEDDING_DIMENSIONS"), nil)
	if err != nil {
		log.Fatal("cannot open database", "err", err)
	}
	defer store.Close()

	info, err := backup.Create(context.Background(), store, *dir)
	if err != nil {
		log.Fatal("backup failed", "err", err)
	}
	log.Info("backup written", "path", info.Path)
	if err := backup.Prune(*dir, config.Int("BACKUP_KEEP")); err != nil {
		log.Warn("cannot prune backups", "err", err)
	}
}

func startBackups(ctx context.Context, store *kb.Store) {
	dir := config.String("BACKUP_DIR")
	if dir == "" {
		return
	}
	keep := config.Int("BACKUP_KEEP")
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				info, err := backup.Create(ctx, store, dir)
				if err != nil {
					log.Error("scheduled backup failed", "err", err)
					continue
				}
				log.Info("scheduled backup written", "path", info.Path)
				if err := backup.Prune(dir, keep); err != nil {
					log.Warn("cannot prune backups", "err", err)
				}
			}
		}
	}()
}

// buildInfo resolves the deployed version from ldflags, Railway, and the Go
// build metadata, in that order.
func buildInfo() (string, string, string) {
	v := strings.TrimSpace(version)
	if v == "" {
		v = "dev"
	}
	c := strings.TrimSpace(commit)
	t := strings.TrimSpace(buildTime)

	if sha := strings.TrimSpace(os.Getenv("RAILWAY_GIT_COMMIT_SHA")); sha != "" {
		c = sha
	}
	if t == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				switch setting.Key {
				case "vcs.revision":
					if c == "" {
						c = setting.Value
					}
				case "vcs.time":
					if t == "" {
						t = setting.Value
					}
				}
			}
		}
	}
	if len(c) > 12 {
		c = c[:12]
	}
	return v, c, t
}

func logStartupWarnings(store *kb.Store) {
	if config.String("BACKUP_DIR") == "" {
		log.Warn("backups are disabled", "reason", "BACKUP_DIR is empty")
	}
	if config.Bool("BETA_MODE") {
		log.Info("beta mode is on", "note", "new users get the one-time notice")
	}
	guilds, err := store.ListGuilds(context.Background())
	if err != nil {
		log.Warn("cannot list guilds at startup", "err", err)
		return
	}
	if len(guilds) == 0 {
		log.Warn("no guilds are authorized", "note", "use /admin/ or sherpa guild add")
		return
	}
	var noRoles int
	for _, guild := range guilds {
		if len(guild.AllowedRoles) == 0 {
			noRoles++
		}
	}
	if noRoles > 0 {
		log.Warn("guilds without roles", "count", noRoles, "note", "only owners and admins can use the bot")
	}
	if snapshot, err := store.ItemSnapshot(context.Background()); err == nil {
		switch {
		case snapshot.Version == "":
			log.Warn("item data is not synced", "note", "/lookup will fail until sherpa sync-items runs")
		case snapshot.DataVersion < items.ItemDataVersion:
			log.Warn("item data is stale",
				"data_version", snapshot.DataVersion,
				"want", items.ItemDataVersion,
				"note", "run sherpa sync-items",
			)
		}
	}
}

func adapterFor(src config.SourceConfig, extraSeeds []string) (source.Adapter, error) {
	switch src.Kind {
	case "mediawiki":
		seeds := mergeSeeds(src.SeedPages, extraSeeds)
		if len(seeds) == 0 && len(src.Categories) == 0 {
			return nil, fmt.Errorf("mediawiki source has no seed pages or categories")
		}
		client := mediawiki.New(src.BaseURL, src.UserAgent, seeds)
		client.Categories = src.Categories
		client.RecursiveCategories = src.RecursiveCategories
		client.MaxPages = src.MaxPages
		client.ExcludePatterns = src.ExcludePatterns
		client.TablePages = src.TablePages
		client.TabTables = src.TabTables
		client.FactTypes = src.FactTypes
		client.DefaultFactType = src.DefaultFactType
		return client, nil
	case "curated_markdown":
		client := curated.New(src.Path)
		if src.DefaultFactType != "" {
			client.FactType = src.DefaultFactType
		}
		return client, nil
	default:
		return nil, fmt.Errorf("unsupported source kind %q", src.Kind)
	}
}

func mustProfile(path string) *config.Profile {
	profile, err := config.LoadProfile(path)
	if err != nil {
		log.Fatal("cannot load game profile", "path", path, "err", err)
	}
	return profile
}

func openStore(profile *config.Profile, path string) *kb.Store {
	store, err := kb.Open(path, config.Int("EMBEDDING_DIMENSIONS"), profile)
	if err != nil {
		log.Fatal("cannot open knowledge base", "path", path, "err", err)
	}
	return store
}

func requireOpenRouterKey() string {
	key := config.String("OPENROUTER_API_KEY")
	if key == "" {
		log.Fatal("OPENROUTER_API_KEY is required for this command")
	}
	return key
}

func newEmbedder(key string) llm.Embedder {
	return &llm.EmbeddingClient{
		APIKey:    key,
		AppName:   config.BotName(),
		AppURL:    config.AppURL(),
		ModelName: config.String("EMBEDDING_MODEL"),
		BaseURL:   config.String("OPENROUTER_BASE_URL"),
		Dimension: config.Int("EMBEDDING_DIMENSIONS"),
	}
}

func newAgent(profile *config.Profile, key string, live bool) *agent.Agent {
	ai := &agent.Agent{
		Client: &llm.ChatClient{
			APIKey:          key,
			AppName:         config.BotName(),
			AppURL:          config.AppURL(),
			Model:           config.String("OPENROUTER_MODEL"),
			BaseURL:         config.String("OPENROUTER_BASE_URL"),
			MaxTokens:       config.Int("CHAT_MAX_TOKENS"),
			ReasoningEffort: config.String("OPENROUTER_REASONING_EFFORT"),
		},
		Profile:        profile,
		MaxChars:       config.Int("CHAT_MAX_CONTEXT_CHARS"),
		MaxTokens:      config.Int("CHAT_MAX_TOKENS"),
		BuildMaxTokens: config.Int("CHAT_BUILD_MAX_TOKENS"),
		MaxRounds:      config.Int("CHAT_MAX_ROUNDS"),
		MaxToolChars:   config.Int("CHAT_MAX_TOOL_CHARS"),
	}
	if examples, err := exemplar.Load(config.String("EXEMPLAR_DIR")); err != nil {
		// Exemplars are style only. A broken file degrades the voice, it does not
		// make the answer wrong, so the bot keeps running without them.
		log.Error("cannot load exemplars", "err", err)
	} else {
		ai.Exemplars = examples
	}
	if config.Bool("PRICE_ENABLED") {
		baseURL := "https://api.warframe.market"
		userAgent := ""
		for _, src := range profile.Sources {
			if src.Kind == "warframe_market" {
				if src.BaseURL != "" {
					baseURL = src.BaseURL
				}
				userAgent = src.UserAgent
				break
			}
		}
		ai.Prices = price.NewWarframeMarket(
			baseURL,
			"https://warframe.market",
			userAgent,
			time.Duration(config.Int("PRICE_CACHE_SECONDS"))*time.Second,
		)
		if market, ok := ai.Prices.(*price.WarframeMarket); ok {
			market.ProxyURL = config.String("PRICE_PROXY_URL")
			market.ForceIPv6 = config.Bool("PRICE_FORCE_IPV6")
		}
	}
	rivenService, err := riven.NewService(riven.Config{})
	if err != nil {
		log.Warn("riven service unavailable", "err", err)
	} else {
		ai.Rivens = rivenService
		if live {
			rivenService.Start(context.Background())
		}
	}
	if live {
		wireLiveTools(profile, ai)
	}
	return ai
}

// wireLiveTools adds the vendor catalog and world-state clients.
func wireLiveTools(profile *config.Profile, ai *agent.Agent) {
	wikiBaseURL := "https://wiki.warframe.com"
	wikiUserAgent := ""
	for _, src := range profile.Sources {
		if src.Kind == "mediawiki" {
			if src.BaseURL != "" {
				wikiBaseURL = src.BaseURL
			}
			wikiUserAgent = src.UserAgent
			break
		}
	}

	var state *worldstate.StateClient
	if config.Bool("WORLDSTATE_ENABLED") {
		state = worldstate.NewStateClient(
			config.String("WORLDSTATE_BASE_URL"),
			config.String("WORLDSTATE_USER_AGENT"),
			time.Duration(config.Int("WORLDSTATE_CACHE_SECONDS"))*time.Second,
		)
	}
	var catalog *worldstate.CatalogClient
	if config.Bool("VENDOR_ENABLED") {
		wiki := mediawiki.New(wikiBaseURL, wikiUserAgent, nil)
		catalog = worldstate.NewCatalogClient(
			wiki.PageSource,
			time.Duration(config.Int("VENDOR_CACHE_HOURS"))*time.Hour,
		)
	}
	if state == nil && catalog == nil {
		return
	}
	service := worldstate.NewService(wikiBaseURL, catalog, state)
	if catalog != nil {
		ai.Vendors = service
	}
	if state != nil {
		ai.Worldstate = service
	}
}

// knowledgeSearcher adapts the retrieval engine and store to agent.Searcher.
type knowledgeSearcher struct {
	engine *retrieve.Engine
	store  *kb.Store
}

func (s *knowledgeSearcher) SearchFacts(ctx context.Context, query, factType string, limit int) (agent.SearchResult, error) {
	result, err := s.engine.SearchFacts(ctx, query, factType, limit)
	return searchResult(result, err)
}

func (s *knowledgeSearcher) SearchGuidance(ctx context.Context, query, factType string, limit int) (agent.SearchResult, error) {
	result, err := s.engine.SearchGuidance(ctx, query, factType, limit)
	return searchResult(result, err)
}

func searchResult(result retrieve.Result, err error) (agent.SearchResult, error) {
	if err != nil {
		return agent.SearchResult{}, err
	}
	return agent.SearchResult{
		Facts:      result.Facts,
		Guidance:   result.Guidance,
		Deprecated: result.Deprecated,
	}, nil
}

func (s *knowledgeSearcher) Page(ctx context.Context, title, role string) ([]kb.Chunk, error) {
	if role != "facts" && role != "guidance" {
		role = ""
	}
	chunks, err := s.store.DocumentChunksByTitle(ctx, title, role)
	if err != nil {
		return nil, err
	}
	if role == "" {
		// News is reachable only through search_newswire, never by reading a
		// page by title.
		kept := chunks[:0]
		for _, chunk := range chunks {
			if chunk.Role != "news" {
				kept = append(kept, chunk)
			}
		}
		chunks = kept
	}
	return chunks, nil
}

func newRetriever(store *kb.Store, key string) *retrieve.Engine {
	return retrieve.New(store, newEmbedder(key), retrieve.Config{
		GuidanceLimit:    config.Int("GUIDANCE_LIMIT"),
		FactLimit:        config.Int("FACT_LIMIT"),
		Candidates:       config.Int("RETRIEVAL_CANDIDATES"),
		PerDocument:      config.Int("RETRIEVAL_PER_DOCUMENT"),
		GuidanceMinScore: config.Float64("GUIDANCE_MIN_SCORE"),
		GuidanceMaxChars: config.Int("GUIDANCE_MAX_CHARS"),
		EmbeddingTimeout: time.Duration(config.Int("EMBEDDING_TIMEOUT_SECONDS")) * time.Second,
		DisableVector:    !config.Bool("RETRIEVAL_VECTOR"),
	})
}

func usage() {
	fmt.Println(`Sherpa

Usage:
  sherpa                 run the Discord bot
  sherpa ingest [flags]      ingest sources into the knowledge base
  sherpa sync-items [flags]  sync structured item stats from WFCD
  sherpa item [flags]        print query_item_stats output without a model
  sherpa eval [flags]        run the golden question set
  sherpa ask [flags]         ask one question from the CLI
  sherpa guild <cmd> [flags] authorize guilds and manage their OpenRouter keys
  sherpa trace [flags]       inspect or clear stored answer traces
  sherpa ratings [flags]     list rated answers
  sherpa credits             show the OpenRouter balance
  sherpa backup [flags]      copy the SQLite database

Common flags:
  -profile path          game profile (default GAME_PROFILE)
  -db path               database path (default DB_PATH)

Ingest flags:
  -source id             ingest only one source
  -limit n               maximum documents per source

Sync items flags:
  -version v             WFCD item data version (default: latest)
  -force                 refresh even when the version is unchanged
  -timeout duration      sync timeout (default ITEMS_SYNC_TIMEOUT_SECONDS)

Item flags:
  -name value            item name, exact or partial
  -category value        category filter
  -type value            item type filter
  -form value            attack form, for example Beam
  -filter stat>=value    stat filter, repeatable
  -sort stat             stat key to sort by
  -order asc|desc        sort order
  -limit n               maximum items to return (max 25)
  -raw                   print every stored stat row for each match

Eval flags:
  -golden path           golden set (default ./eval/warframe.yaml)
  -answers               generate answers too
  -full                  confirm a full answered eval
  -all                   include corpus-only questions in an answered run
  -output path           JSON report (default eval/results.json, or eval/results-answers.json with -answers; empty to skip)
  -strict                fail when a source or guidance expectation fails
  -changed ref           only questions affected by changes since this git ref
  -id a,b                only these question ids
  -fact-type a,b         only these fact types
  -guidance a,b          only questions expecting these guide titles
  -concurrency n         questions evaluated at once (default 1)

Ratings flags:
  -vote up|down          only ratings with this vote
  -limit n               maximum ratings (default 50)
  -json                  print JSON instead of text

Ask flags:
  -question text         question to ask through the same retrieval and agent path

Guild flags:
  -guild id              Discord guild id
  -name name             guild name (optional)
  -roles ids             comma or space separated Discord role ids
  -key key               OpenRouter key (prefer SHERPA_GUILD_KEY)

Trace flags:
  -id message_id         print the stored trace payload for one answer
  -recent n              list the newest traces (default 10)
  -clear                 delete every stored trace

Backup flags:
  -dir path              backup directory`)
}

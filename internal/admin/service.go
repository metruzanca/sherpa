package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/gothic"
	"github.com/metruzanca/sherpa/internal/backup"
	"github.com/metruzanca/sherpa/internal/kb"
)

// GuildView is one guild as the admin pages render it. Keys are masked.
type GuildView struct {
	ID            string
	Name          string
	MaskedKey     string
	Roles         []string
	Updated       string
	NoRoles       bool
	Users         int
	Uses          int64
	LastSeen      string
	LastErrorAt   string
	LastErrorKind string
	HasError      bool
}

// GuildsData is everything the guild list needs.
type GuildsData struct {
	Guilds         []GuildView
	InviteURL      string
	UserInstallURL string
}

// GuildUsageView is one guild row on the usage page.
type GuildUsageView struct {
	ID       string
	Name     string
	Users    int
	Uses     int64
	LastSeen string
}

// UsageSummaryView is the user roster at a glance.
type UsageSummaryView struct {
	TotalUsers int
	TotalUses  int64
	Active24h  int
	Active7d   int
	Active30d  int
	New7d      int
}

// UserView is one tracked user row.
type UserView struct {
	ID          string
	Username    string
	DisplayName string
	GuildID     string
	GuildName   string
	Uses        int
	FirstSeen   string
	LastSeen    string
	Disclaimer  string
}

// UsageData is everything the usage page needs.
type UsageData struct {
	Summary UsageSummaryView
	Guilds  []GuildUsageView
	Users   []UserView
	Query   string
}

// RatingView is one voted answer row.
type RatingView struct {
	MessageID   string
	Link        string
	Question    string
	Text        string
	GuildID     string
	GuildName   string
	VoterID     string
	Vote        string
	Rated       string
	Suggestions []SuggestionView
}

// SuggestionView is one user's proposed correction on a rated answer.
type SuggestionView struct {
	UserName   string
	Suggestion string
	Created    string
}

// RatingsData is everything the ratings page needs.
type RatingsData struct {
	Ratings []RatingView
}

// MemoryFactView is one stored fact row.
type MemoryFactView struct {
	Fact    string
	Updated string
}

// MemoryUserView is one user with stored facts.
type MemoryUserView struct {
	ID          string
	Username    string
	DisplayName string
	GuildID     string
	GuildName   string
	Facts       []MemoryFactView
}

// MemoryData is everything the memory page needs.
type MemoryData struct {
	Users []MemoryUserView
}

// ItemView is the loaded WFCD item snapshot.
type ItemView struct {
	Version     string
	DataVersion int
	Fetched     string
	Items       int
}

// RunView is one ingestion run row.
type RunView struct {
	SourceID string
	Started  string
	Status   string
	Seen     int
	Changed  int
	Chunks   int
	Errors   int
}

// SourceView is one source freshness row.
type SourceView struct {
	SourceID  string
	Documents int
	Fetched   string
}

// BackupView is one backup file row.
type BackupView struct {
	Name    string
	Size    string
	Written string
}

// StatusData is everything the status page needs.
type StatusData struct {
	Version       string
	Commit        string
	BuildTime     string
	Uptime        string
	DiscordOK     bool
	Stats         Stats
	DatabaseOK    bool
	DatabaseError string
	Documents     int
	Chunks        int
	Items         ItemView
	Runs          []RunView
	Sources       []SourceView
	Backups       []BackupView
	LastBackup    string
	HasBackup     bool
	Warnings      []string
	Notices       []string
	Environment   Environment
	BackupDir     string
	BackupKeep    int

	lastBackupAt time.Time
}

// GuildEditData is everything the guild form needs.
type GuildEditData struct {
	ID            string
	Name          string
	MaskedKey     string
	RolesText     string
	Users         int
	Uses          int64
	LastSeen      string
	LastErrorAt   string
	LastErrorKind string
	HasError      bool
	IsNew         bool
	NotFound      bool
}

func (s *Server) inviteURL() string {
	if s.runtime == nil || s.runtime.InviteURL == nil {
		return ""
	}
	return s.runtime.InviteURL()
}

func (s *Server) userInstallURL() string {
	if s.runtime == nil || s.runtime.UserInstallURL == nil {
		return ""
	}
	return s.runtime.UserInstallURL()
}

func (s *Server) loadGuilds(ctx context.Context) (GuildsData, error) {
	guilds, err := s.store.ListGuilds(ctx)
	if err != nil {
		log.Error("admin list guilds failed", "err", err)
		return GuildsData{}, fmt.Errorf("cannot list guilds")
	}
	usage, err := s.store.GuildUsageByGuild(ctx)
	if err != nil {
		log.Error("admin guild usage failed", "err", err)
	}
	views := make([]GuildView, 0, len(guilds))
	for _, guild := range guilds {
		views = append(views, guildViewFrom(guild).withUsage(usage[guild.ID]))
	}
	return GuildsData{Guilds: views, InviteURL: s.inviteURL(), UserInstallURL: s.userInstallURL()}, nil
}

func guildViewFrom(guild kb.Guild) GuildView {
	updated := ""
	if !guild.UpdatedAt.IsZero() {
		updated = guild.UpdatedAt.UTC().Format("2006-01-02 15:04")
	}
	view := GuildView{
		ID:        guild.ID,
		Name:      guild.Name,
		MaskedKey: kb.MaskKey(guild.APIKey),
		Roles:     guild.AllowedRoles,
		Updated:   updated,
		NoRoles:   len(guild.AllowedRoles) == 0,
	}
	if !guild.LastErrorAt.IsZero() {
		view.HasError = true
		view.LastErrorAt = guild.LastErrorAt.UTC().Format("2006-01-02 15:04")
		view.LastErrorKind = errorKindLabel(guild.LastErrorKind)
	}
	return view
}

func (v GuildView) withUsage(usage kb.GuildUsage) GuildView {
	v.Users = usage.Users
	v.Uses = usage.Uses
	if !usage.LastSeen.IsZero() {
		v.LastSeen = usage.LastSeen.UTC().Format("2006-01-02 15:04")
	}
	return v
}

func (s *Server) loadGuildEdit(ctx context.Context, id string) (GuildEditData, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return GuildEditData{IsNew: true}, nil
	}
	guild, ok, err := s.store.Guild(ctx, id)
	if err != nil {
		log.Error("admin read guild failed", "err", err, "guild", id)
		return GuildEditData{}, fmt.Errorf("cannot read guild")
	}
	if !ok {
		return GuildEditData{NotFound: true}, nil
	}
	usage, err := s.store.GuildUsageFor(ctx, guild.ID)
	if err != nil {
		log.Error("admin guild usage failed", "err", err, "guild", guild.ID)
	}
	view := guildViewFrom(guild).withUsage(usage)
	return GuildEditData{
		ID:            view.ID,
		Name:          view.Name,
		MaskedKey:     view.MaskedKey,
		RolesText:     strings.Join(guild.AllowedRoles, ", "),
		Users:         view.Users,
		Uses:          view.Uses,
		LastSeen:      view.LastSeen,
		LastErrorAt:   view.LastErrorAt,
		LastErrorKind: view.LastErrorKind,
		HasError:      view.HasError,
	}, nil
}

func (s *Server) loadGuildDelete(ctx context.Context, id string) (GuildView, bool, error) {
	guild, ok, err := s.store.Guild(ctx, strings.TrimSpace(id))
	if err != nil {
		log.Error("admin read guild failed", "err", err, "guild", id)
		return GuildView{}, false, fmt.Errorf("cannot read guild")
	}
	if !ok {
		return GuildView{}, false, nil
	}
	return guildViewFrom(guild), true, nil
}

func (s *Server) saveGuild(ctx context.Context, input GuildInput) (GuildSaveResult, error) {
	id := strings.TrimSpace(input.ID)
	name := strings.TrimSpace(input.Name)
	key := strings.TrimSpace(input.Key)
	if !validGuildID(id) {
		return GuildSaveResult{}, gothic.BadRequest("Guild ID must be 15 to 22 digits.")
	}
	roles, err := parseRolesText(input.RolesText)
	if err != nil {
		return GuildSaveResult{}, gothic.BadRequest(err.Error())
	}
	if input.IsNew {
		if key == "" {
			return GuildSaveResult{}, gothic.BadRequest("OpenRouter key is required.")
		}
		if err := s.store.UpsertGuild(ctx, kb.Guild{
			ID:           id,
			Name:         name,
			APIKey:       key,
			AllowedRoles: roles,
		}); err != nil {
			return GuildSaveResult{}, gothic.Internal("Cannot save guild.", err)
		}
		log.Info("admin guild added", "guild", id)
	} else {
		if err := s.store.UpdateGuild(ctx, id, name, roles); err != nil {
			if errors.Is(err, kb.ErrGuildNotFound) {
				return GuildSaveResult{}, gothic.NotFound("Guild not found.")
			}
			return GuildSaveResult{}, gothic.Internal("Cannot save guild.", err)
		}
		if key != "" {
			if err := s.store.RotateGuildKey(ctx, id, key); err != nil {
				if errors.Is(err, kb.ErrGuildNotFound) {
					return GuildSaveResult{}, gothic.NotFound("Guild not found.")
				}
				return GuildSaveResult{}, gothic.Internal("Cannot rotate key.", err)
			}
		}
		log.Info("admin guild updated", "guild", id, "key_rotated", key != "")
	}

	guild, ok, err := s.store.Guild(ctx, id)
	if err != nil {
		return GuildSaveResult{}, gothic.Internal("Cannot read saved guild.", err)
	}
	if !ok {
		return GuildSaveResult{}, gothic.NotFound("Guild not found.")
	}
	message := "Saved."
	if input.IsNew {
		message = "Guild added."
	} else if key != "" {
		message = "Saved and the key was rotated."
	}
	return GuildSaveResult{
		GuildID:   guild.ID,
		Name:      guild.Name,
		MaskedKey: kb.MaskKey(guild.APIKey),
		RolesText: strings.Join(guild.AllowedRoles, ", "),
		Message:   message,
		Created:   input.IsNew,
		Rotated:   !input.IsNew && key != "",
	}, nil
}

func (s *Server) deleteGuild(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return gothic.BadRequest("Guild ID is required.")
	}
	removed, err := s.store.RemoveGuild(ctx, id)
	if err != nil {
		return gothic.Internal("Cannot remove guild.", err)
	}
	if removed {
		log.Info("admin guild removed", "guild", id)
	}
	return nil
}

func (s *Server) forgetUser(ctx context.Context, id, query string) (UsageData, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return UsageData{}, gothic.BadRequest("User ID is required.")
	}
	removed, err := s.store.DeleteUser(ctx, id)
	if err != nil {
		return UsageData{}, gothic.Internal("Cannot delete user.", err)
	}
	if removed {
		log.Info("admin user forgotten", "user", id)
	}
	return s.loadUsage(ctx, query)
}

func (s *Server) backupNow(ctx context.Context) (StatusData, error) {
	if s.backupDir == "" {
		return StatusData{}, gothic.BadRequest("Backups are disabled: BACKUP_DIR is empty.")
	}
	info, err := backup.Create(ctx, s.store, s.backupDir)
	if err != nil {
		log.Error("admin backup failed", "err", err)
		return StatusData{}, gothic.Internal("Backup failed. Check the logs.", err)
	}
	if s.backupKeep > 0 {
		if err := backup.Prune(s.backupDir, s.backupKeep); err != nil {
			log.Warn("admin backup prune failed", "err", err)
		}
	}
	log.Info("admin backup written", "path", info.Path, "size", info.Size)
	return s.loadStatus(ctx)
}

func (s *Server) testGuildKey(ctx context.Context, id string) (KeyTestResult, error) {
	id = strings.TrimSpace(id)
	guild, ok, err := s.store.Guild(ctx, id)
	if err != nil {
		log.Error("admin key test read guild failed", "err", err, "guild", id)
		return KeyTestResult{}, gothic.Internal("Cannot read guild.", err)
	}
	if !ok {
		return KeyTestResult{}, gothic.NotFound("Guild not found.")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	status, err := probeOpenRouterKey(probeCtx, s.openRouterURL, guild.APIKey)
	switch {
	case err != nil:
		log.Warn("admin key test unreachable", "guild", id, "err", err)
		return KeyTestResult{Kind: "unreachable", Message: "Could not reach OpenRouter to test the key."}, nil
	case status == http.StatusOK:
		log.Info("admin key test passed", "guild", id)
		return KeyTestResult{Kind: "ok", Message: "OpenRouter accepted the stored key."}, nil
	default:
		log.Warn("admin key test rejected", "guild", id, "status", status)
		return KeyTestResult{Kind: "bad", Message: "OpenRouter rejected the stored key. Rotate it."}, nil
	}
}

func (s *Server) loadUsage(ctx context.Context, query string) (UsageData, error) {
	data := UsageData{Query: strings.TrimSpace(query)}

	summary, err := s.store.UsageSummary(ctx)
	if err != nil {
		log.Error("admin usage summary failed", "err", err)
		return UsageData{}, fmt.Errorf("cannot read usage")
	}
	data.Summary = UsageSummaryView{
		TotalUsers: summary.TotalUsers,
		TotalUses:  summary.TotalUses,
		Active24h:  summary.Active24h,
		Active7d:   summary.Active7d,
		Active30d:  summary.Active30d,
		New7d:      summary.New7d,
	}

	guilds, err := s.store.ListGuilds(ctx)
	if err != nil {
		log.Error("admin usage guilds failed", "err", err)
	}
	names := make(map[string]string, len(guilds))
	usage, err := s.store.GuildUsageByGuild(ctx)
	if err != nil {
		log.Error("admin usage by guild failed", "err", err)
	}
	for _, guild := range guilds {
		names[guild.ID] = guild.Name
		entry := usage[guild.ID]
		data.Guilds = append(data.Guilds, GuildUsageView{
			ID:       guild.ID,
			Name:     guild.Name,
			Users:    entry.Users,
			Uses:     entry.Uses,
			LastSeen: usageWhen(entry.LastSeen),
		})
	}

	users, err := s.store.ListUsers(ctx)
	if err != nil {
		log.Error("admin usage users failed", "err", err)
		return UsageData{}, fmt.Errorf("cannot read users")
	}
	lowered := strings.ToLower(data.Query)
	for _, user := range users {
		guildName := names[user.GuildID]
		if lowered != "" && !matchesUser(user, guildName, lowered) {
			continue
		}
		data.Users = append(data.Users, UserView{
			ID:          user.ID,
			Username:    user.Username,
			DisplayName: user.DisplayName,
			GuildID:     user.GuildID,
			GuildName:   guildName,
			Uses:        user.Uses,
			FirstSeen:   usageWhen(user.FirstSeen),
			LastSeen:    usageWhen(user.LastSeen),
			Disclaimer:  usageWhen(user.DisclaimerSentAt),
		})
	}
	return data, nil
}

func (s *Server) loadRatings(ctx context.Context) (RatingsData, error) {
	ratings, err := s.store.ResponseRatings(ctx, 200)
	if err != nil {
		log.Error("admin ratings failed", "err", err)
		return RatingsData{}, fmt.Errorf("cannot read ratings")
	}
	names := make(map[string]string)
	guilds, err := s.store.ListGuilds(ctx)
	if err != nil {
		log.Error("admin ratings guilds failed", "err", err)
	} else {
		for _, guild := range guilds {
			names[guild.ID] = guild.Name
		}
	}
	ids := make([]string, 0, len(ratings))
	for _, rating := range ratings {
		ids = append(ids, rating.MessageID)
	}
	suggestions, err := s.store.SuggestionsFor(ctx, ids)
	if err != nil {
		log.Error("admin suggestions failed", "err", err)
		suggestions = nil
	}
	return RatingsData{Ratings: ratingViews(ratings, names, suggestions)}, nil
}

func (s *Server) dismissRating(ctx context.Context, messageID string) (RatingsData, error) {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return RatingsData{}, gothic.BadRequest("Message ID is required.")
	}
	resolved, err := s.store.ResolveResponseRating(ctx, messageID)
	if err != nil {
		log.Error("admin dismiss rating failed", "err", err, "message", messageID)
		return RatingsData{}, gothic.Internal("Cannot dismiss rating.", err)
	}
	if resolved {
		log.Info("admin rating dismissed", "message", messageID)
	}
	return s.loadRatings(ctx)
}

func ratingViews(ratings []kb.ResponseRating, names map[string]string, suggestions map[string][]kb.AnswerSuggestion) []RatingView {
	views := make([]RatingView, 0, len(ratings))
	for _, rating := range ratings {
		view := RatingView{
			MessageID: rating.MessageID,
			Link:      rating.Link,
			Question:  rating.Question,
			Text:      rating.Text,
			GuildID:   rating.GuildID,
			GuildName: names[rating.GuildID],
			VoterID:   rating.VoterID,
			Vote:      rating.Vote,
		}
		for _, suggestion := range suggestions[rating.MessageID] {
			name := suggestion.UserName
			if name == "" {
				name = "unknown"
			}
			at := suggestion.UpdatedAt
			if at.IsZero() {
				at = suggestion.CreatedAt
			}
			created := ""
			if !at.IsZero() {
				created = at.UTC().Format("2006-01-02 15:04")
			}
			view.Suggestions = append(view.Suggestions, SuggestionView{
				UserName:   name,
				Suggestion: suggestion.Suggestion,
				Created:    created,
			})
		}
		if !rating.RatedAt.IsZero() {
			view.Rated = rating.RatedAt.UTC().Format("2006-01-02 15:04")
		}
		views = append(views, view)
	}
	return views
}

func (s *Server) loadMemory(ctx context.Context) (MemoryData, error) {
	users, err := s.store.MemoryUsers(ctx)
	if err != nil {
		log.Error("admin memory failed", "err", err)
		return MemoryData{}, fmt.Errorf("cannot read memory")
	}
	tracked, err := s.store.ListUsers(ctx)
	if err != nil {
		log.Error("admin memory users failed", "err", err)
	}
	trackedByID := make(map[string]kb.User, len(tracked))
	for _, user := range tracked {
		trackedByID[user.ID] = user
	}
	guilds, err := s.store.ListGuilds(ctx)
	if err != nil {
		log.Error("admin memory guilds failed", "err", err)
	}
	guildNames := make(map[string]string, len(guilds))
	for _, guild := range guilds {
		guildNames[guild.ID] = guild.Name
	}

	data := MemoryData{Users: make([]MemoryUserView, 0, len(users))}
	for _, user := range users {
		view := MemoryUserView{ID: user.UserID}
		if tracked, ok := trackedByID[user.UserID]; ok {
			view.Username = tracked.Username
			view.DisplayName = tracked.DisplayName
			view.GuildID = tracked.GuildID
			view.GuildName = guildNames[tracked.GuildID]
		}
		for _, fact := range user.Facts {
			view.Facts = append(view.Facts, MemoryFactView{
				Fact:    fact.Fact,
				Updated: usageWhen(fact.UpdatedAt),
			})
		}
		data.Users = append(data.Users, view)
	}
	return data, nil
}

func (s *Server) forgetMemoryFact(ctx context.Context, userID, fact string) (MemoryData, error) {
	if _, err := s.store.ForgetFact(ctx, userID, fact); err != nil {
		log.Error("admin memory forget failed", "err", err, "user", userID)
		return MemoryData{}, fmt.Errorf("cannot forget memory")
	}
	return s.loadMemory(ctx)
}

func matchesUser(user kb.User, guildName, query string) bool {
	fields := []string{user.ID, user.Username, user.DisplayName, user.GuildID, guildName}
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), query) {
			return true
		}
	}
	return false
}

func validGuildID(id string) bool {
	if len(id) < 15 || len(id) > 22 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func parseRolesText(value string) ([]string, error) {
	return kb.NormalizeRoleIDs(splitRoleTokens(value))
}

func splitRoleTokens(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t'
	})
	return fields
}

func statusModel(data StatusData) StatusModel {
	return StatusModel{
		Version:         data.Version,
		Commit:          data.Commit,
		BuildTime:       data.BuildTime,
		Uptime:          data.Uptime,
		DiscordOK:       data.DiscordOK,
		Answered:        data.Stats.Answered,
		Errors:          data.Stats.Errors,
		Denied:          data.Stats.Denied,
		QueueDrops:      data.Stats.QueueDrops,
		DatabaseOK:      data.DatabaseOK,
		DatabaseError:   data.DatabaseError,
		Documents:       data.Documents,
		Chunks:          data.Chunks,
		ItemVersion:     data.Items.Version,
		ItemDataVersion: data.Items.DataVersion,
		ItemFetched:     data.Items.Fetched,
		ItemItems:       data.Items.Items,
		Runs:            data.Runs,
		Sources:         data.Sources,
		Backups:         data.Backups,
		LastBackup:      data.LastBackup,
		HasBackup:       data.HasBackup,
		Warnings:        data.Warnings,
		Notices:         data.Notices,
		BetaMode:        data.Environment.BetaMode,
		VectorSearch:    data.Environment.VectorSearch,
		ItemsSync:       data.Environment.ItemsSync,
		ChatModel:       data.Environment.Model,
		EmbeddingModel:  data.Environment.EmbeddingModel,
		BackupDir:       data.BackupDir,
		BackupKeep:      data.BackupKeep,
	}
}

func usageModel(data UsageData) UsageModel {
	return UsageModel{
		TotalUsers: data.Summary.TotalUsers,
		TotalUses:  data.Summary.TotalUses,
		Active24h:  data.Summary.Active24h,
		Active7d:   data.Summary.Active7d,
		Active30d:  data.Summary.Active30d,
		New7d:      data.Summary.New7d,
		Guilds:     data.Guilds,
		Users:      data.Users,
		Query:      data.Query,
		Draft:      data.Query,
	}
}

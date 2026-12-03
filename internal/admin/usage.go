package admin

import (
	"context"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/kb"
)

type usageData struct {
	baseData
	Summary kb.UsageSummary
	Guilds  []guildUsageView
	Users   []userView
	Query   string
}

type guildUsageView struct {
	ID       string
	Name     string
	Users    int
	Uses     int64
	LastSeen string
}

type userView struct {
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

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request, sess session) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	data := usageData{
		baseData: baseData{CSRF: sess.CSRF, Flash: flashFor(r)},
		Query:    strings.TrimSpace(r.URL.Query().Get("q")),
	}
	summary, err := s.store.UsageSummary(ctx)
	if err != nil {
		log.Error("admin usage summary failed", "err", err)
		http.Error(w, "cannot read usage", http.StatusInternalServerError)
		return
	}
	data.Summary = summary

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
		data.Guilds = append(data.Guilds, guildUsageView{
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
		http.Error(w, "cannot read users", http.StatusInternalServerError)
		return
	}
	query := strings.ToLower(data.Query)
	for _, user := range users {
		guildName := names[user.GuildID]
		if query != "" && !matchesUser(user, guildName, query) {
			continue
		}
		data.Users = append(data.Users, userView{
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
	s.render(w, "usage.html", data, http.StatusOK)
}

func (s *Server) handleUsageCSV(w http.ResponseWriter, r *http.Request, _ session) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		log.Error("admin usage csv failed", "err", err)
		http.Error(w, "cannot read users", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="sherpa-users.csv"`)
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"user_id", "username", "display_name", "guild_id", "uses", "first_seen", "last_seen", "disclaimer_sent_at"})
	for _, user := range users {
		_ = writer.Write([]string{
			user.ID,
			user.Username,
			user.DisplayName,
			user.GuildID,
			strconv.Itoa(user.Uses),
			formatCSVTime(user.FirstSeen),
			formatCSVTime(user.LastSeen),
			formatCSVTime(user.DisclaimerSentAt),
		})
	}
	writer.Flush()
}

func (s *Server) handleForgetUser(w http.ResponseWriter, r *http.Request, _ session) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		http.NotFound(w, r)
		return
	}
	removed, err := s.store.DeleteUser(r.Context(), id)
	if err != nil {
		log.Error("admin delete user failed", "err", err, "user", id)
		http.Error(w, "cannot delete user", http.StatusInternalServerError)
		return
	}
	if removed {
		log.Info("admin user forgotten", "user", id)
	}
	http.Redirect(w, r, "/admin/usage?msg=forgotten", http.StatusSeeOther)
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

func usageWhen(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format("2006-01-02 15:04")
}

func formatCSVTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

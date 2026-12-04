package admin

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"time"

	"github.com/charmbracelet/log"
)

func (s *Server) handleUsageCSV(w http.ResponseWriter, r *http.Request) {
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

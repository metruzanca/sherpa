package admin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/charmbracelet/log"
)

func (s *Server) handleTestKey(w http.ResponseWriter, r *http.Request, _ session) {
	id := strings.TrimSpace(r.PathValue("id"))
	guild, ok, err := s.store.Guild(r.Context(), id)
	if err != nil {
		log.Error("admin key test read guild failed", "err", err, "guild", id)
		http.Error(w, "cannot read guild", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	status, err := probeOpenRouterKey(ctx, s.openRouterURL, guild.APIKey)
	switch {
	case err != nil:
		log.Warn("admin key test unreachable", "guild", id, "err", err)
		http.Redirect(w, r, "/admin/guilds/"+id+"?msg=keyunreachable", http.StatusSeeOther)
	case status == http.StatusOK:
		log.Info("admin key test passed", "guild", id)
		http.Redirect(w, r, "/admin/guilds/"+id+"?msg=keyok", http.StatusSeeOther)
	default:
		log.Warn("admin key test rejected", "guild", id, "status", status)
		http.Redirect(w, r, "/admin/guilds/"+id+"?msg=keybad", http.StatusSeeOther)
	}
}

func probeOpenRouterKey(ctx context.Context, baseURL, apiKey string) (int, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return 0, fmt.Errorf("empty key")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/key", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("User-Agent", "sherpa-admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, nil
}

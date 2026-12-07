package admin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const sessionCookieName = "sherpa_admin"

type session struct {
	Username string
	Expires  time.Time
	CSRF     string
}

type sessionPayload struct {
	Username string `json:"u"`
	Expires  int64  `json:"e"`
	CSRF     string `json:"n"`
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request) error {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return fmt.Errorf("cannot create session nonce: %w", err)
	}
	expires := time.Now().Add(s.ttl)
	payload, err := json.Marshal(sessionPayload{
		Username: s.username,
		Expires:  expires.Unix(),
		CSRF:     base64.RawURLEncoding.EncodeToString(nonce),
	})
	if err != nil {
		return fmt.Errorf("cannot encode session: %w", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	value := encoded + "." + s.sign(encoded)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     "/admin",
		MaxAge:   int(s.ttl.Seconds()),
		Expires:  expires,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   isHTTPS(r),
	})
	return nil
}

func (s *Server) sessionFromRequest(r *http.Request) (session, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return session{}, false
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 2 {
		return session{}, false
	}
	if !s.verify(parts[0], parts[1]) {
		return session{}, false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return session{}, false
	}
	var payload sessionPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return session{}, false
	}
	expires := time.Unix(payload.Expires, 0)
	if expires.Before(time.Now()) || payload.Username != s.username || payload.CSRF == "" {
		return session{}, false
	}
	return session{Username: payload.Username, Expires: expires, CSRF: payload.CSRF}, true
}

func (s *Server) clearSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/admin",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   isHTTPS(r),
	})
}

func (s *Server) sign(payload string) string {
	mac := hmac.New(sha256.New, s.signingKey())
	_, _ = mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) verify(payload, signature string) bool {
	expected, err := base64.RawURLEncoding.DecodeString(s.sign(payload))
	if err != nil {
		return false
	}
	actual, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil {
		return false
	}
	return hmac.Equal(expected, actual)
}

func (s *Server) signingKey() []byte {
	sum := sha256.Sum256([]byte("sherpa-admin-session-v1|" + s.password))
	return sum[:]
}

func constantTimeEqual(a, b string) bool {
	sumA := sha256.Sum256([]byte(a))
	sumB := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(sumA[:], sumB[:]) == 1
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

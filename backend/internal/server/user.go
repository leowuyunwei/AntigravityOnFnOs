package server

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

// RequestUser represents the authenticated fnOS NAS user forwarded by the unified gateway.
type RequestUser struct {
	ID          string `json:"id"`
	UID         string `json:"uid,omitempty"`
	Username    string `json:"username,omitempty"`
	IsAdmin     bool   `json:"is_admin"`
	FromGateway bool   `json:"from_gateway"`
}

// SetTrustGatewayHeaders controls whether X-Trim-* identity headers are trusted.
// Only enable this when traffic arrives exclusively through the fnOS unified gateway Unix socket.
func (s *Server) SetTrustGatewayHeaders(trust bool) {
	s.trustGatewayHeaders = trust
}

func (s *Server) currentUser(r *http.Request) RequestUser {
	if !s.trustGatewayHeaders {
		return RequestUser{IsAdmin: true, FromGateway: false}
	}

	uid := firstHeaderValue(r.Header, "X-Trim-Userid", "X-Trim-Uid", "X-Trim-User-Id")
	username := decodeHeaderUsername(firstHeaderValue(r.Header, "X-Trim-Username", "X-Trim-User"))
	rawAdmin := firstHeaderValue(r.Header, "X-Trim-Isadmin", "X-Trim-Is-Admin")
	isAdmin := strings.EqualFold(rawAdmin, "true") || rawAdmin == "1"

	if uid == "" && username == "" {
		return RequestUser{IsAdmin: true, FromGateway: false}
	}

	id := uid
	if id == "" {
		id = "name:" + username
	}
	return RequestUser{
		ID:          id,
		UID:         uid,
		Username:    username,
		IsAdmin:     isAdmin,
		FromGateway: true,
	}
}

// canAccessSession enforces strict per-NAS-user isolation when running behind the fnOS gateway:
// owned sessions are visible strictly to their owner (even admins cannot view others' sessions),
// while unowned legacy/bot sessions are visible only to admins.
func canAccessSession(user RequestUser, sess *session.Session) bool {
	if sess == nil {
		return false
	}
	if !user.FromGateway {
		return true
	}
	if sess.OwnerID != "" {
		return sess.OwnerID == user.ID
	}
	return user.IsAdmin
}

func (s *Server) getAccessibleSession(r *http.Request, id string) (*session.Session, RequestUser, error) {
	user := s.currentUser(r)
	sess, err := s.sessStore.Get(id)
	if err != nil {
		return nil, user, err
	}
	if !canAccessSession(user, sess) {
		// Return NotFound so callers cannot enumerate other users' session IDs.
		return nil, user, session.ErrNotFound
	}
	return sess, user, nil
}

func firstHeaderValue(h http.Header, names ...string) string {
	for _, name := range names {
		if v := strings.TrimSpace(h.Get(name)); v != "" {
			return v
		}
	}
	return ""
}

func decodeHeaderUsername(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.ContainsRune(raw, '%') {
		return raw
	}
	if unescaped, err := url.PathUnescape(raw); err == nil && utf8.ValidString(unescaped) {
		return strings.TrimSpace(unescaped)
	}
	return raw
}

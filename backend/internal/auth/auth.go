// Package auth tells who is calling the API. Accounts live in Auth Manager
// (https://tiny-auth-manager.vercel.app), the Better Auth server shared by all
// the apps: the frontend signs in there, keeps the bearer token it gets back
// and sends it with every request. A Verifier turns that token into a Session.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Config is what the frontend needs to sign the admin in. It is published by
// /api/health so the UI needs no build-time settings.
type Config struct {
	URL   string `json:"url"`
	AppID string `json:"appId"`
}

// Session is who a bearer token belongs to.
type Session struct {
	UserID    string
	Role      string    // role in this app, "" when the user is not a member yet
	ExpiresAt time.Time // when the session ends, zero when not said
}

// RoleAdmin is the role in this app that may save files to the bucket and is
// not held to the limits of anonymous callers.
const RoleAdmin = "admin"

// IsAdmin reports whether the session belongs to an admin of this app. A nil
// session is an anonymous caller.
func (s *Session) IsAdmin() bool {
	return s != nil && s.Role == RoleAdmin
}

// ErrUnauthorized means the token is missing, unknown or expired.
var ErrUnauthorized = errors.New("not signed in")

// Verifier is the strategy that checks tokens: Manager asks Auth Manager,
// Open has no sign-in at all, so every caller is anonymous.
type Verifier interface {
	// Config is nil when no sign-in is needed.
	Config() *Config
	Verify(ctx context.Context, token string) (*Session, error)
	// VerifyFresh is Verify without trusting an earlier good answer, for
	// operations that must see a revoked or demoted account at once.
	VerifyFresh(ctx context.Context, token string) (*Session, error)
	// Revoke ends the token's session. A nil error means it is confirmed to be
	// over. userID is a best effort, for the audit log.
	Revoke(ctx context.Context, token string) (userID string, err error)
}

// Open is the server without an Auth Manager.
type Open struct{}

// Config reports that there is no sign-in.
func (Open) Config() *Config { return nil }

// Verify knows no tokens.
func (Open) Verify(context.Context, string) (*Session, error) { return nil, ErrUnauthorized }

// VerifyFresh knows no tokens either.
func (Open) VerifyFresh(context.Context, string) (*Session, error) { return nil, ErrUnauthorized }

// Revoke has no session to end.
func (Open) Revoke(context.Context, string) (string, error) { return "", ErrUnauthorized }

// Manager checks tokens against Auth Manager's get-session endpoint and
// remembers the answers for a short while, so a batch of uploads doesn't call it
// once per file.
type Manager struct {
	cfg    Config
	client *http.Client
	now    func() time.Time

	mu    sync.Mutex
	cache map[[sha256.Size]byte]entry
}

type entry struct {
	session *Session
	err     error
	until   time.Time
}

const (
	cacheOK  = time.Minute      // how long a live session is trusted without asking again
	cacheBad = 10 * time.Second // how long a rejected token stays rejected
	maxCache = 1000             // entries kept before the cache is emptied
)

// NewManager points at Auth Manager (no trailing slash) and this app's slug
// there, which goes out as the x-app-id header. A nil client gets a timeout.
func NewManager(url, appID string, client *http.Client) *Manager {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	// A redirect could carry the token somewhere else, or down to plain http.
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Manager{
		cfg:    Config{URL: strings.TrimRight(url, "/"), AppID: appID},
		client: &noRedirect,
		now:    time.Now,
		cache:  map[[sha256.Size]byte]entry{},
	}
}

// Config is what the frontend needs to sign in against this Auth Manager.
func (m *Manager) Config() *Config {
	cfg := m.cfg
	return &cfg
}

// Verify asks Auth Manager who the token belongs to, or remembers the answer.
func (m *Manager) Verify(ctx context.Context, token string) (*Session, error) {
	key := sha256.Sum256([]byte(token))
	if s, err, ok := m.cached(key); ok {
		return s, err
	}
	return m.refresh(ctx, key, token)
}

// VerifyFresh asks Auth Manager again. Only a rejection is taken from the
// cache, since a dead session never comes back.
func (m *Manager) VerifyFresh(ctx context.Context, token string) (*Session, error) {
	key := sha256.Sum256([]byte(token))
	if _, err, ok := m.cached(key); ok && err != nil {
		return nil, err
	}
	return m.refresh(ctx, key, token)
}

// refresh looks the token up and updates the cache.
func (m *Manager) refresh(ctx context.Context, key [sha256.Size]byte, token string) (*Session, error) {
	s, err := m.lookup(ctx, token)
	if err == nil && !s.ExpiresAt.IsZero() && !s.ExpiresAt.After(m.now()) {
		s, err = nil, ErrUnauthorized
	}
	// Only definite answers are remembered: an outage shouldn't lock anyone out.
	switch {
	case err == nil:
		ttl := cacheOK
		if !s.ExpiresAt.IsZero() {
			ttl = min(ttl, s.ExpiresAt.Sub(m.now()))
		}
		m.remember(key, s, nil, ttl)
	case errors.Is(err, ErrUnauthorized):
		m.remember(key, nil, err, cacheBad)
	}
	return s, err
}

// Revoke signs the token out at Auth Manager. Its 200 proves nothing, since it
// answers that even when deleting the session fails, so the session is looked up
// again.
func (m *Manager) Revoke(ctx context.Context, token string) (string, error) {
	key := sha256.Sum256([]byte(token))
	userID := m.forget(key)

	// Built from scratch: with a Cookie, Auth Manager would demand an Origin.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.cfg.URL+"/api/auth/sign-out", strings.NewReader("{}"))
	if err != nil {
		return userID, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-App-Id", m.cfg.AppID)
	req.Header.Set("Content-Type", "application/json")
	res, err := m.client.Do(req)
	if err != nil {
		return userID, fmt.Errorf("auth manager: %w", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return userID, fmt.Errorf("auth manager: sign-out: %s", res.Status)
	}

	switch _, err := m.lookup(ctx, token); {
	case errors.Is(err, ErrUnauthorized):
		m.remember(key, nil, ErrUnauthorized, cacheBad)
		return userID, nil
	case err == nil:
		return userID, errors.New("auth manager: the session is still alive after sign-out")
	default:
		return userID, err
	}
}

// forget drops the cached answer and says whose session it was, if it was known.
func (m *Manager) forget(key [sha256.Size]byte) (userID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.cache[key]; ok && e.session != nil {
		userID = e.session.UserID
	}
	delete(m.cache, key)
	return userID
}

func (m *Manager) lookup(ctx context.Context, token string) (*Session, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.cfg.URL+"/api/auth/get-session", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-App-Id", m.cfg.AppID)
	req.Header.Set("Accept", "application/json")
	res, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth manager: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, ErrUnauthorized
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("auth manager: %s", res.Status)
	}

	// A signed-out token answers with a JSON null, which decodes to an empty body.
	var body struct {
		User *struct {
			ID string `json:"id"`
		} `json:"user"`
		Session *struct {
			ExpiresAt string `json:"expiresAt"`
		} `json:"session"`
		App *struct {
			Role string `json:"role"`
		} `json:"app"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("auth manager: %w", err)
	}
	if body.User == nil || body.User.ID == "" {
		return nil, ErrUnauthorized
	}
	s := &Session{UserID: body.User.ID}
	if body.App != nil {
		s.Role = body.App.Role
	}
	if body.Session != nil {
		// Unreadable leaves it zero, and the cache keeps its usual lifetime.
		if t, err := time.Parse(time.RFC3339, body.Session.ExpiresAt); err == nil {
			s.ExpiresAt = t
		}
	}
	return s, nil
}

func (m *Manager) cached(key [sha256.Size]byte) (*Session, error, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.cache[key]
	if !ok || !m.now().Before(e.until) {
		delete(m.cache, key)
		return nil, nil, false
	}
	return e.session, e.err, true
}

func (m *Manager) remember(key [sha256.Size]byte, s *Session, err error, ttl time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.cache) >= maxCache {
		m.cache = map[[sha256.Size]byte]entry{}
	}
	m.cache[key] = entry{session: s, err: err, until: m.now().Add(ttl)}
}

// Authenticate reads the bearer token of r and checks it. Signing in is
// optional: without a token, or without an Auth Manager, the session is nil and
// the caller is anonymous. A token that is sent must be good, otherwise it
// returns the HTTP status and message to answer with. The error is why Auth
// Manager could not be asked: log it, never send it.
func Authenticate(v Verifier, r *http.Request) (*Session, int, string, error) {
	return authenticate(v, r, v.Verify)
}

// AuthenticateFresh is Authenticate through VerifyFresh.
func AuthenticateFresh(v Verifier, r *http.Request) (*Session, int, string, error) {
	return authenticate(v, r, v.VerifyFresh)
}

func authenticate(v Verifier, r *http.Request, verify func(context.Context, string) (*Session, error)) (*Session, int, string, error) {
	token := BearerToken(r)
	if token == "" || v.Config() == nil {
		return nil, 0, "", nil
	}
	s, err := verify(r.Context(), token)
	switch {
	case err == nil:
		return s, 0, "", nil
	case errors.Is(err, ErrUnauthorized):
		return nil, http.StatusUnauthorized, "your session has ended, sign in again", nil
	default:
		return nil, http.StatusBadGateway, "could not check your sign-in, try again in a moment", err
	}
}

// BearerToken takes the token from the Authorization header.
func BearerToken(r *http.Request) string {
	if h := r.Header.Get("Authorization"); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

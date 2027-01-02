package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeManager stands in for Auth Manager: one live token, everything else rejected.
func fakeManager(t *testing.T, calls *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		if r.URL.Path != "/api/auth/get-session" || r.Header.Get("X-App-Id") != "compress-it" {
			t.Errorf("unexpected request %s %s with x-app-id %q", r.Method, r.URL.Path, r.Header.Get("X-App-Id"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Header.Get("Authorization") {
		case "Bearer live":
			w.Write([]byte(`{"user":{"id":"u1","email":"ada@example.com","name":"Ada"},"session":{"id":"s1"},"app":{"role":"member","permissions":["files:write"]}}`))
		case "Bearer stranger":
			w.Write([]byte(`null`))
		case "Bearer broken":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"code":"UNAUTHORIZED"}`))
		}
	}))
}

func TestManagerVerify(t *testing.T) {
	var calls int32
	srv := fakeManager(t, &calls)
	defer srv.Close()
	m := NewManager(srv.URL+"/", "compress-it", srv.Client())

	s, err := m.Verify(context.Background(), "live")
	if err != nil {
		t.Fatal(err)
	}
	if s.UserID != "u1" || s.Email != "ada@example.com" || s.Name != "Ada" || s.Role != "member" || len(s.Permissions) != 1 {
		t.Fatalf("session = %+v", s)
	}
	if cfg := m.Config(); cfg.URL != srv.URL || cfg.AppID != "compress-it" {
		t.Fatalf("config = %+v", cfg)
	}

	for _, token := range []string{"stranger", "expired"} {
		if _, err := m.Verify(context.Background(), token); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("Verify(%q) = %v, want ErrUnauthorized", token, err)
		}
	}
	if _, err := m.Verify(context.Background(), "broken"); err == nil || errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Verify(broken) = %v, want an upstream error", err)
	}
}

func TestManagerCachesAnswers(t *testing.T) {
	var calls int32
	srv := fakeManager(t, &calls)
	defer srv.Close()
	now := time.Now()
	m := NewManager(srv.URL, "compress-it", srv.Client())
	m.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		if _, err := m.Verify(context.Background(), "live"); err != nil {
			t.Fatal(err)
		}
		m.Verify(context.Background(), "expired")
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("Auth Manager was asked %d times, want 2 (one per token)", got)
	}

	// Outages are not remembered, so the next request tries again.
	m.Verify(context.Background(), "broken")
	m.Verify(context.Background(), "broken")
	if got := atomic.LoadInt32(&calls); got != 4 {
		t.Fatalf("Auth Manager was asked %d times, want 4", got)
	}

	// After the live answer expires it is checked again.
	now = now.Add(cacheOK + time.Second)
	m.Verify(context.Background(), "live")
	if got := atomic.LoadInt32(&calls); got != 5 {
		t.Fatalf("Auth Manager was asked %d times, want 5", got)
	}
}

func TestAuthenticate(t *testing.T) {
	var calls int32
	srv := fakeManager(t, &calls)
	defer srv.Close()
	m := NewManager(srv.URL, "compress-it", srv.Client())

	req := func(method, target, authorization string) *http.Request {
		r := httptest.NewRequest(method, target, nil)
		if authorization != "" {
			r.Header.Set("Authorization", authorization)
		}
		return r
	}

	if s, status, _, _ := Authenticate(Open{}, req(http.MethodGet, "/api/compress", "Bearer live")); status != 0 || s != nil {
		t.Fatalf("Open: status %d, session %v, want an anonymous caller", status, s)
	}
	if s, status, _, _ := Authenticate(m, req(http.MethodGet, "/api/compress", "")); status != 0 || s != nil {
		t.Fatalf("no token: status %d, session %v, want an anonymous caller", status, s)
	}
	if s, status, _, _ := Authenticate(m, req(http.MethodGet, "/api/compress", "Bearer live")); status != 0 || s.Name != "Ada" {
		t.Fatalf("header token: status %d, session %+v", status, s)
	}
	if _, status, _, _ := Authenticate(m, req(http.MethodGet, "/api/compress", "Bearer expired")); status != http.StatusUnauthorized {
		t.Fatalf("expired token: status %d", status)
	}
	if _, status, _, _ := Authenticate(m, req(http.MethodGet, "/api/compress", "Bearer broken")); status != http.StatusBadGateway {
		t.Fatalf("auth manager down: status %d", status)
	}
	// A token in the URL never signs anyone in.
	if s, status, _, _ := Authenticate(m, req(http.MethodPost, "/api/compress?token=live", "")); status != 0 || s != nil {
		t.Fatalf("query token: status %d, session %v, want an anonymous caller", status, s)
	}
}

func TestCacheStopsAtSessionExpiry(t *testing.T) {
	now := time.Now()
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&calls, 1)
		expires := now.Add(20 * time.Second).UTC().Format(time.RFC3339Nano)
		w.Write([]byte(`{"user":{"id":"u1"},"session":{"expiresAt":"` + expires + `"}}`))
	}))
	defer srv.Close()
	m := NewManager(srv.URL, "compress-it", srv.Client())
	clock := now
	m.now = func() time.Time { return clock }

	if _, err := m.Verify(context.Background(), "live"); err != nil {
		t.Fatal(err)
	}
	// Past the session's own expiry, well inside the cache's lifetime.
	clock = now.Add(21 * time.Second)
	if _, err := m.Verify(context.Background(), "live"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Verify after expiry = %v, want ErrUnauthorized", err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("Auth Manager was asked %d times, want 2", got)
	}
}

func TestOutageHidesTheUpstream(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	m := NewManager(srv.URL, "compress-it", srv.Client())
	srv.Close()
	r := httptest.NewRequest(http.MethodGet, "/api/compress", nil)
	r.Header.Set("Authorization", "Bearer live")

	_, status, msg, cause := Authenticate(m, r)
	if status != http.StatusBadGateway || strings.Contains(msg, srv.URL) || strings.Contains(msg, "auth manager") {
		t.Fatalf("%d %q, want a 502 without upstream details", status, msg)
	}
	if cause == nil {
		t.Fatal("no cause to log")
	}
}

// Go keeps Authorization on a redirect to the same host, even down to http.
func TestRedirectsAreNotFollowed(t *testing.T) {
	var followed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			followed.Store(true)
			w.Write([]byte(`{"user":{"id":"u1"}}`))
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	client := srv.Client()
	m := NewManager(srv.URL, "compress-it", client)

	if _, err := m.Verify(context.Background(), "live"); err == nil || errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Verify = %v, want an upstream error", err)
	}
	if followed.Load() {
		t.Fatal("the redirect was followed")
	}
	if client.CheckRedirect != nil {
		t.Fatal("the caller's client was changed")
	}
}

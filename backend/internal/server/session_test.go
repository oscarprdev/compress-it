package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/oscarprdev/compress-it/backend/internal/auth"
	"github.com/oscarprdev/compress-it/backend/internal/compress"
	"github.com/oscarprdev/compress-it/backend/internal/storage"
)

// signOutManager is an Auth Manager with one admin session that can be ended.
type signOutManager struct {
	mu      sync.Mutex
	status  int  // what sign-out answers
	revokes bool // whether sign-out really ends the session
	ended   bool
	lookups int
	signOut *http.Request // the last one received
	body    string
}

func (f *signOutManager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/api/auth/sign-out" {
		data, _ := io.ReadAll(r.Body)
		f.signOut, f.body = r.Clone(r.Context()), string(data)
		f.ended = f.ended || (f.status == http.StatusOK && f.revokes)
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, `{"success":true}`)
		return
	}
	f.lookups++
	if f.ended {
		_, _ = io.WriteString(w, `null`)
		return
	}
	_, _ = io.WriteString(w, adminAnswer)
}

func withSignOut(t *testing.T, f *signOutManager, limits Limits) *httptest.Server {
	t.Helper()
	manager := httptest.NewServer(f)
	t.Cleanup(manager.Close)
	m := auth.NewManager(manager.URL, "compress-it", manager.Client())
	return start(t, newHandler(m, limits, nil))
}

func signOut(t *testing.T, srv *httptest.Server, token string, headers ...string) reply {
	t.Helper()
	return send(t, http.MethodDelete, srv.URL+"/api/session", token, nil, headers...)
}

func TestSignOutNeedsATokenAndASignIn(t *testing.T) {
	f := &signOutManager{status: http.StatusOK, revokes: true}
	srv := withSignOut(t, f, Limits{})

	if res := signOut(t, srv, ""); res.status != http.StatusUnauthorized {
		t.Fatalf("no token: %d, want 401", res.status)
	}
	res := send(t, http.MethodPost, srv.URL+"/api/session", "t", nil)
	if res.status != http.StatusMethodNotAllowed || res.header.Get("Allow") != http.MethodDelete {
		t.Fatalf("POST: %d, Allow %q", res.status, res.header.Get("Allow"))
	}
	if f.signOut != nil {
		t.Fatal("Auth Manager was asked to sign out")
	}
	open := start(t, newHandler(nil, Limits{}, nil))
	if res := signOut(t, open, "t"); res.status != http.StatusUnauthorized {
		t.Fatalf("no sign-in: %d, want 401", res.status)
	}
}

// Whatever goes wrong, the caller hears about it and the cache forgets.
func TestUnconfirmedSignOutFails(t *testing.T) {
	cases := map[string]*signOutManager{
		"upstream error":            {status: http.StatusInternalServerError},
		"200 but the session lives": {status: http.StatusOK},
	}
	for name, f := range cases {
		srv := withSignOut(t, f, Limits{})
		post(t, srv, "t", "hi") // warm the cache
		if res := signOut(t, srv, "t"); res.status != http.StatusBadGateway {
			t.Fatalf("%s: %d %s, want 502", name, res.status, res.body)
		}
		before := f.lookups
		post(t, srv, "t", "hi")
		if f.lookups != before+1 {
			t.Fatalf("%s: the session was still cached", name)
		}
	}
}

func TestSignOutRevokesTheSession(t *testing.T) {
	f := &signOutManager{status: http.StatusOK, revokes: true}
	srv := withSignOut(t, f, Limits{})
	post(t, srv, "t", "hi") // warm the cache

	if res := signOut(t, srv, "t", "Cookie", "a=b", "Origin", "https://evil.example.com"); res.status != http.StatusNoContent {
		t.Fatalf("sign-out: %d %s, want 204", res.status, res.body)
	}
	if res := post(t, srv, "t", "hi"); res.status != http.StatusUnauthorized {
		t.Fatalf("after sign-out: %d, want 401", res.status)
	}
	h := f.signOut.Header
	if f.signOut.Method != http.MethodPost || h.Get("Authorization") != "Bearer t" || h.Get("X-App-Id") != "compress-it" ||
		h.Get("Content-Type") != "application/json" || f.body != "{}" {
		t.Fatalf("upstream: %s %v %q", f.signOut.Method, h, f.body)
	}
	if h.Get("Cookie") != "" || h.Get("Origin") != "" {
		t.Fatalf("incoming headers were forwarded: %v", h)
	}
}

// A junk token also ends in 204, so no attempt is ever given back.
func TestSignOutIsLimited(t *testing.T) {
	f := &signOutManager{status: http.StatusOK, revokes: true}
	srv := withSignOut(t, f, Limits{PerMinute: 2})

	for i := 0; i < 2; i++ {
		if res := signOut(t, srv, "t"); res.status != http.StatusNoContent {
			t.Fatalf("attempt %d: %d", i+1, res.status)
		}
	}
	if res := signOut(t, srv, "t"); res.status != http.StatusTooManyRequests || res.header.Get("Retry-After") == "" {
		t.Fatalf("third: %d, want 429", res.status)
	}
}

func TestSignOutIsAudited(t *testing.T) {
	for _, c := range []struct {
		manager *signOutManager
		want    []string
	}{
		{&signOutManager{status: http.StatusOK, revokes: true}, []string{"event=session.revoked", "outcome=ok", "userId=u1"}},
		{&signOutManager{status: http.StatusOK}, []string{"event=auth.unavailable", "outcome=error"}},
	} {
		manager := httptest.NewServer(c.manager)
		defer manager.Close()
		log := new(bytes.Buffer)
		m := auth.NewManager(manager.URL, "compress-it", manager.Client())
		h := New(compress.NewService(fakeCompressor{}), testMaxBytes, "", slog.New(slog.NewTextHandler(log, nil)), m).
			WithStore(storage.None{})
		for _, r := range []*http.Request{
			httptest.NewRequest(http.MethodPost, "/api/compress", strings.NewReader("x")),
			httptest.NewRequest(http.MethodDelete, "/api/session", nil),
		} {
			r.Header.Set("Authorization", "Bearer s3cret-token")
			h.ServeHTTP(httptest.NewRecorder(), r)
		}
		wantLogged(t, log, c.want...)
		wantAbsent(t, log, "s3cret-token")
	}
}

// Leaving the page must not keep the session alive.
func TestSignOutFinishesWhenTheCallerLeaves(t *testing.T) {
	f := &signOutManager{status: http.StatusOK, revokes: true}
	manager := httptest.NewServer(f)
	defer manager.Close()
	h := newHandler(auth.NewManager(manager.URL, "compress-it", manager.Client()), Limits{}, nil)

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodDelete, "/api/session", nil).WithContext(gone)
	req.Header.Set("Authorization", "Bearer t")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)

	if res.Code != http.StatusNoContent || !f.ended {
		t.Fatalf("sign-out: %d, ended %v, want 204 and ended", res.Code, f.ended)
	}
}

func TestFailedSignOutDoesNotSpendSignInBudget(t *testing.T) {
	srv := withSignOut(t, &signOutManager{status: http.StatusInternalServerError}, Limits{PerMinute: 2})

	for i := 0; i < 4; i++ {
		if res := signOut(t, srv, "t"); res.status != http.StatusBadGateway {
			t.Fatalf("attempt %d: %d, want 502", i+1, res.status)
		}
	}
}

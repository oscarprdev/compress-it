package main

import (
	"io"
	"log/slog"
	"testing"
)

func TestSignInNeedsHTTPS(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := []struct {
		url  string
		want bool
	}{
		{"http://auth.example.com", false},
		{"http://10.0.0.5:3000", false},
		{"http://localhost.example.com", false},
		{"auth.example.com", false},
		{"ftp://localhost", false},
		{"https://", false},
		{"://nope", false},
		{"https://auth.example.com", true},
		{"http://localhost:3000", true},
		{"http://127.0.0.1:3000", true},
		{"http://[::1]:3000", true},
	}
	for _, c := range cases {
		t.Setenv("AUTH_URL", c.url)
		if got := newAuth(log).Config() != nil; got != c.want {
			t.Errorf("AUTH_URL %q: sign-in %v, want %v", c.url, got, c.want)
		}
	}
}

func TestEmptyAppIDIsTheDefault(t *testing.T) {
	t.Setenv("AUTH_URL", "https://auth.example.com")
	t.Setenv("AUTH_APP_ID", "")
	cfg := newAuth(slog.New(slog.NewTextHandler(io.Discard, nil))).Config()
	if cfg == nil || cfg.AppID != "compress-it" {
		t.Fatalf("config = %+v, want app compress-it", cfg)
	}
}

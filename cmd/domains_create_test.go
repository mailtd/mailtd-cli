package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/mailtd/mailtd-cli/internal/config"
)

func TestFormatAccountPlanLabel(t *testing.T) {
	cases := []struct {
		status     string
		downgraded bool
		want       string
	}{
		{"active", false, "pro"},
		{"active", true, "free (downgraded)"},
		{"pending", false, "free"},
		{"pending", true, "free (downgraded)"},
		{"suspended", false, "suspended"},
		{"suspended", true, "suspended"},
		{"", false, "free"},
	}
	for _, tc := range cases {
		if got := formatAccountPlanLabel(tc.status, tc.downgraded); got != tc.want {
			t.Errorf("formatAccountPlanLabel(%q, %v) = %q, want %q", tc.status, tc.downgraded, got, tc.want)
		}
	}
}

func TestResolveCreateAddress(t *testing.T) {
	var domainCalls int
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/domains" {
			domainCalls++
			gotAuth = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"domains": []map[string]any{
					{"domain": "dbker.com", "pro_only": true, "default": false},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := client.New(srv.URL+"/api", "td_testtoken")

	// 1. Bare username auto-draws system/Pro domain with auth header
	addr, err := resolveCreateAddress(t.Context(), c, "alice")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if addr != "alice@dbker.com" {
		t.Fatalf("got %q, want alice@dbker.com", addr)
	}
	if domainCalls != 1 {
		t.Fatalf("expected 1 /api/domains call, got %d", domainCalls)
	}
	if gotAuth != "Bearer td_testtoken" {
		t.Fatalf("expected Bearer td_testtoken, got %q", gotAuth)
	}

	// 2. Full address skips /api/domains
	addr, err = resolveCreateAddress(t.Context(), c, "carol@custom.org")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if addr != "carol@custom.org" {
		t.Fatalf("got %q, want carol@custom.org", addr)
	}
	if domainCalls != 1 {
		t.Fatalf("expected no extra /api/domains call, got %d", domainCalls)
	}

	// 3. Invalid inputs must fail before any extra /api/domains call
	badCases := []string{"   ", "@domain.com", "alice@", "a@b@c.com", "alice bob", "alice\tbob"}
	for _, target := range badCases {
		if _, err := resolveCreateAddress(t.Context(), c, target); err == nil {
			t.Errorf("resolveCreateAddress(%q) expected error, got nil", target)
		}
	}
	if domainCalls != 1 {
		t.Fatalf("invalid inputs should not call /api/domains; got %d calls", domainCalls)
	}
}

func TestMCPClientHelpersRaceSafe(t *testing.T) {
	origCfg := cfg
	cfg = &config.Config{API: "https://api.mail.td", ProToken: "td_racetest"}
	defer func() { cfg = origCfg }()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			_ = mcpOptionalClient()
		}()
		go func() {
			defer wg.Done()
			_, _ = mcpCreateClient()
		}()
		go func() {
			defer wg.Done()
			cfgMu.Lock()
			snap := cfg.Snapshot()
			cfg.Restore(snap)
			cfgMu.Unlock()
		}()
	}
	wg.Wait()
}

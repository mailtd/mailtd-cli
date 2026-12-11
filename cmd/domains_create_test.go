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

	c := client.New(srv.URL, "td_testtoken")

	// 1. Bare username auto-draws system/Pro domain with auth header
	addr, err := resolveCreateAddress(c, "alice")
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
	addr, err = resolveCreateAddress(c, "carol@custom.org")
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
		if _, err := resolveCreateAddress(c, target); err == nil {
			t.Errorf("resolveCreateAddress(%q) expected error, got nil", target)
		}
	}
	if domainCalls != 1 {
		t.Fatalf("invalid inputs should not call /api/domains; got %d calls", domainCalls)
	}
}

func TestFetchAvailableDomains(t *testing.T) {
	var meCalls, userDomainCalls int
	var sysAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/api/domains":
			sysAuth = auth
			if auth == "Bearer td_pro_active" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"domains": []map[string]any{
						{"id": "sys-1", "domain": "dbker.com", "pro_only": true},
					},
				})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"domains": []map[string]any{
						{"id": "sys-2", "domain": "qabq.com", "default": true},
					},
				})
			}
		case "/api/user/me":
			meCalls++
			switch auth {
			case "Bearer td_pro_active":
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "active", "downgraded": false})
			case "Bearer td_pro_downgraded":
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "active", "downgraded": true})
			case "Bearer td_free_pending":
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "pending", "downgraded": false})
			default:
				http.Error(w, `{"error":"registration_required"}`, http.StatusForbidden)
			}
		case "/api/user/domains":
			userDomainCalls++
			if auth == "Bearer td_pro_active" || auth == "Bearer td_pro_downgraded" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"domains": []map[string]any{
						{"id": "c-1", "domain": "myco.com", "verify_status": "verified"},
						{"id": "c-2", "domain": "pending.com", "verify_status": "pending"},
						{"id": "c-3", "domain": "dbker.com", "verify_status": "verified"}, // duplicate
					},
				})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"domains": []any{}})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. Unauthenticated: only system domain, 0 /api/user/* calls
	doms, err := fetchAvailableDomains(client.New(srv.URL, ""))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(doms) != 1 || doms[0].Domain != "qabq.com" || meCalls != 0 || userDomainCalls != 0 {
		t.Fatalf("unexpected unauth domains=%+v meCalls=%d userDomainCalls=%d", doms, meCalls, userDomainCalls)
	}

	// 2. Mailbox JWT (non-td_): 0 /api/user/* calls
	doms, err = fetchAvailableDomains(client.New(srv.URL, "eyJhbGciOiJIUzI1NiJ9.payload.sig"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(doms) != 1 || meCalls != 0 || userDomainCalls != 0 {
		t.Fatalf("mailbox JWT should not call /api/user/*; meCalls=%d userDomainCalls=%d", meCalls, userDomainCalls)
	}

	// 3. Active Pro token: sends auth to /api/domains AND merges verified custom domains (deduped)
	doms, err = fetchAvailableDomains(client.New(srv.URL, "td_pro_active"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sysAuth != "Bearer td_pro_active" {
		t.Fatalf("expected Bearer td_pro_active, got %q", sysAuth)
	}
	if len(doms) != 2 || doms[0].Domain != "dbker.com" || !doms[0].ProOnly || doms[1].Domain != "myco.com" || !doms[1].Custom {
		t.Fatalf("unexpected pro domains=%+v", doms)
	}
	if userDomainCalls != 1 {
		t.Fatalf("expected 1 /api/user/domains call for active Pro, got %d", userDomainCalls)
	}

	// 4. Downgraded former-Pro token: must NOT advertise unusable legacy custom domains
	doms, err = fetchAvailableDomains(client.New(srv.URL, "td_pro_downgraded"))
	if err != nil {
		t.Fatalf("unexpected error for downgraded user: %v", err)
	}
	if len(doms) != 1 || doms[0].Domain != "qabq.com" {
		t.Fatalf("downgraded user should only see system domain, got %+v", doms)
	}
	if userDomainCalls != 1 {
		t.Fatalf("downgraded user should not call /api/user/domains, got %d", userDomainCalls)
	}

	// 5. Free user token (status=pending): only system domain, no /api/user/domains call
	doms, err = fetchAvailableDomains(client.New(srv.URL, "td_free_pending"))
	if err != nil {
		t.Fatalf("unexpected error for free user: %v", err)
	}
	if len(doms) != 1 || doms[0].Domain != "qabq.com" || userDomainCalls != 1 {
		t.Fatalf("unexpected free domains=%+v userDomainCalls=%d", doms, userDomainCalls)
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

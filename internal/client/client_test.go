package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestRetryBoundaries(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		status       int
		delay        string
		attempts     int
	}{
		{"GET", "/domains", 429, "0", 4},
		{"GET", "/domains", 503, "0", 4},
		{"GET", "/domains", 429, "90", 1},
		{"GET", "/domains", 403, "0", 1},
		{"GET", "/domains/private/messages/id?delete=0s", 503, "0", 1},
		{"POST", "/accounts", 429, "0", 1},
		{"PUT", "/webhooks/id", 503, "0", 1},
		{"DELETE", "/accounts/id", 429, "0", 1},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			old := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = old })
			calls := 0
			http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				h := make(http.Header)
				h.Set("Retry-After", tc.delay)
				h.Set("X-Request-ID", "trace-1")
				return &http.Response{StatusCode: tc.status, Header: h, Body: io.NopCloser(strings.NewReader(`{"error":"bad_request","details":{"scope":"read"}}`))}, nil
			})
			_, err := New("https://api.invalid", "").JSON(t.Context(), tc.method, tc.path, nil)
			var api *APIError
			if calls != tc.attempts || !errors.As(err, &api) || api.Status != tc.status || api.RequestID != "trace-1" || string(api.Details) != `{"scope":"read"}` {
				t.Fatalf("calls=%d error=%+v", calls, err)
			}
		})
	}
}

func TestCancelDuringBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old := http.DefaultTransport
		defer func() { http.DefaultTransport = old }()
		calls := 0
		http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: 429, Header: http.Header{"Ratelimit-Reset": {"5"}}, Body: http.NoBody}, nil
		})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		time.AfterFunc(2*time.Second, cancel)
		_, err := New("https://api.invalid", "").JSON(ctx, "GET", "/domains", nil)
		if !errors.Is(err, context.Canceled) || calls != 1 {
			t.Fatalf("calls=%d error=%v", calls, err)
		}
	})
}

func TestAvailableDomains(t *testing.T) {
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		token := r.Header.Get("Authorization")
		if r.Header.Get("X-Tenant-Id") != "" {
			t.Error("personal request carried a team header")
		}
		var body string
		switch r.URL.Path {
		case "/system-domains":
			body = `{"domains":[{"domain":"test.mail","default":true}]}`
		case "/user/me":
			switch token {
			case "Bearer td_pro":
				body = `{"status":"active","downgraded":false}`
			case "Bearer td_free":
				body = `{"status":"active","downgraded":true}`
			default:
				t.Fatalf("unexpected user profile request for %q", token)
			}
		case "/user/domains":
			if token != "Bearer td_pro" {
				t.Fatal("unexpected custom domain request")
			}
			body = `{"domains":[{"domain":"TEST.mail","verify_status":"verified"},{"domain":"owned.test","verify_status":"verified","verify_token":"hidden"},{"domain":"pending.test","verify_status":"pending"}]}`
		default:
			t.Fatalf("unexpected URL %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, token := range []string{"", "td_free", "td_pro"} {
		domains, err := New("https://api.invalid", token).ListAvailableDomains(t.Context())
		if err != nil || len(domains) == 0 || domains[0].Domain != "test.mail" {
			t.Fatalf("domains=%+v err=%v", domains, err)
		}
		if token == "td_pro" {
			if len(domains) != 2 || domains[1].Domain != "owned.test" || !domains[1].Custom {
				t.Fatalf("wrong personal domains: %+v", domains)
			}
		} else if len(domains) != 1 {
			t.Fatalf("unexpected custom domains: %+v", domains)
		}
		data, err := json.Marshal(domains)
		if err != nil || strings.Contains(string(data), "hidden") {
			t.Fatalf("invalid domain output: %s, %v", data, err)
		}
	}
}

package client

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestAnonymousCreateStepUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		original := http.DefaultTransport
		defer func() { http.DefaultTransport = original }()
		var first time.Time
		http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method != "POST" || r.URL.Path != "/api/accounts" || r.Header.Get("Authorization") != "" {
				t.Fatalf("unexpected request %v", r)
			}
			var req struct {
				Address string
				Key     string `json:"auth_key"`
				Proof   struct {
					T        int64
					N, Token string
					D        int
				} `json:"pow"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Key != "key" || req.Address != "Test@Example.org" {
				t.Fatalf("invalid request: %+v %v", req, err)
			}
			proof := req.Proof
			hash := sha256.Sum256([]byte(fmt.Sprintf("test@example.org%d%s", proof.T, proof.N)))
			if proof.T != time.Now().Unix() || proof.N == "" || hash[0] != 0 || hash[1]>>(16-proof.D) != 0 {
				t.Fatalf("invalid proof: %+v", proof)
			}
			status, data := 201, `{"address":"test@example.org","id":"a","token":"mailbox"}`
			if first.IsZero() {
				if proof.D != 15 || proof.Token != "" {
					t.Fatalf("unexpected initial proof: %+v", proof)
				}
				first = time.Now()
				status, data = 200, `{"status":"retry","required_difficulty":16,"token":"challenge"}`
			} else if time.Since(first) < time.Second || proof.Token != "challenge" || proof.D != 16 {
				t.Fatalf("invalid step-up after %v: %+v", time.Since(first), proof)
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(data))}, nil
		})
		account, err := New("https://test.invalid/api", "").CreateSavedAccount(t.Context(), "Test@Example.org", "key")
		if err != nil || account.Token != "mailbox" {
			t.Fatalf("unexpected result %+v: %v", account, err)
		}
	})
}

func TestCreateDoesNotReplayOrChangeIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, token string
		status      int
		body        string
	}{
		{"expired", "td_expired", 400, `{"error":"proof of work required"}`},
		{"denied", "td_denied", 403, `{"error":"forbidden"}`},
		{"unexpected challenge", "td_user", 200, `{"status":"retry","required_difficulty":18,"token":"x"}`},
		{"out of range", "", 200, `{"status":"retry","required_difficulty":24,"token":"x"}`},
		{"not higher", "", 200, `{"status":"retry","required_difficulty":15,"token":"x"}`},
		{"missing token", "", 200, `{"status":"retry","required_difficulty":20}`},
		{"rate limited", "", 429, `{"error":"rate_limit_exceeded"}`},
		{"network failure", "", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := http.DefaultTransport
			defer func() { http.DefaultTransport = original }()
			calls := 0
			http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				data, _ := io.ReadAll(r.Body)
				if tc.token != "" && (r.Header.Get("Authorization") != "Bearer "+tc.token || strings.Contains(string(data), `"pow"`)) {
					t.Fatal("authenticated request changed identity")
				}
				if tc.status == 0 {
					return nil, io.ErrUnexpectedEOF
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			_, err := New("https://test.invalid/api", tc.token).CreateSavedAccount(t.Context(), "test@example.org", "key")
			if calls != 1 || err == nil {
				t.Fatalf("got %d attempts, err %v", calls, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := (&inlineProof{Difficulty: 23}).solve(ctx, "user@example.org"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/spf13/cobra"
)

type managementTransport struct {
	requests []*http.Request
	body     string
	status   int
	response string
}

func (tr *managementTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	tr.requests = append(tr.requests, req)
	if req.Body != nil {
		defer req.Body.Close()
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		tr.body = string(body)
	}
	return &http.Response{StatusCode: tr.status, Body: io.NopCloser(strings.NewReader(tr.response))}, nil
}

func managementFixture(t *testing.T) *managementTransport {
	t.Helper()
	oldTransport, token, tenant, domain, base := http.DefaultTransport, flagToken, flagTenantID, flagDomain, flagBaseURL
	t.Cleanup(func() {
		http.DefaultTransport, flagToken, flagTenantID, flagDomain, flagBaseURL = oldTransport, token, tenant, domain, base
	})
	t.Setenv("MAILTD_CATCHALL_TOKEN", "td_team")
	t.Setenv("MAILTD_EXACT_BASE_URL", "")
	flagToken, flagTenantID, flagDomain, flagBaseURL = "td_me", "42", "qa.test.", "https://example.invalid"
	tr := &managementTransport{status: 200, response: "{}"}
	http.DefaultTransport = tr
	return tr
}

func runManagement(args string) (string, error) {
	root := &cobra.Command{Use: "mailtd", SilenceUsage: true, SilenceErrors: true}
	ca := &cobra.Command{Use: "ca"}
	root.AddCommand(ca)
	registerManagement(root, ca)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs(normalizeBools(strings.Fields(args)))
	err := root.Execute()
	return out.String(), err
}

func checkManagementJSON(t *testing.T, got, want string) {
	t.Helper()
	var actual, expected any
	if json.Unmarshal([]byte(got), &actual) != nil || json.Unmarshal([]byte(want), &expected) != nil || !reflect.DeepEqual(actual, expected) {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestManagementRequests(t *testing.T) {
	const actions = `[{"action":"TAG","action_data":["ci","qa"]},{"action":"TAG","action_data":"build"},{"action":"DROP","action_data":{}}]`
	for _, tc := range []struct {
		args, route, body string
		personal          bool
	}{
		{"ca domains switch-mode qa.test. mailbox", "POST /domains/qa.test/switch-mode", `{"target_mode":"mailbox"}`, true},
		{"ca domains create new.test.", "POST /domains", `{"domain":"new.test"}`, false},
		{"ca domains verify", "POST /domains/qa.test/verify", "", false},
		{"ca teams", "GET /teams", "", true},
		{"ca billing", "GET /billing/plan", "", false},
		{"ca members invite a@b.test --role member", "POST /team/members", `{"email":"a@b.test","role":"member"}`, false},
		{"ca members update m --role viewer", "PATCH /team/members/m", `{"role":"viewer"}`, false},
		{"ca inbound create --domain-id 10", "POST /inbound-endpoints", `{"domain_id":10,"hmac_provider":"generic"}`, false},
		{"ca inbound rotate ep", "POST /inbound-endpoints/ep/rotate", "", false},
		{"ca inbound rotate ep --signing-secret custom", "POST /inbound-endpoints/ep/rotate", `{"signing_secret":"custom"}`, false},
		{"ca stats", "GET /team/stats", "", false},
		{"ca stats --days 7", "GET /team/stats?days=7", "", false},
		{"ca load-test start", "POST /domains/qa.test/load-test/start", `{"duration_minutes":15}`, false},
		{"ca load-test start --duration 010", "POST /domains/qa.test/load-test/start", `{"duration_minutes":10}`, false},
		{"ca load-test stop --session-id abc&x=1", "POST /domains/qa.test/load-test/stop?session_id=abc%26x%3D1", "", false},
		{"tokens get t?x", "GET /tokens/t%3Fx", "", true},
		{"tokens create --name CI", "POST /tokens", `{"name":"CI"}`, true},
		{"ca tokens create --name CI --access-mode catchall_scoped --scope read", "POST /tokens", `{"name":"CI","access_mode":"catchall_scoped","scope":"read"}`, false},
		{"webhooks create --url https://example.test --subscribe-all false", "POST /webhooks", `{"scope":"catchall","url":"https://example.test","subscribe_all":false}`, true},
		{"ca webhooks update w --enabled false --subscribe-all=false", "PUT /webhooks/w", `{"enabled":false,"subscribe_all":false}`, false},
		{"webhooks update w --domain-id 2", "PUT /webhooks/w", `{"domain_id":2}`, true},
		{"webhooks test w#1", "POST /webhooks/w%231/test", "", true},
		{"ca rules enable r?x", "POST /domains/qa.test/rules/r%3Fx/enable", "", false},
		{`ca rules create --name CI --actions [{"action":"DROP"}] --conditions [{"field":"to","operation":"PREFIX","value":"abc"}]`, "POST /domains/qa.test/rules", `{"name":"CI","match_type":"ALL","actions":[{"action":"DROP"}],"conditions":[{"field":"to","operation":"PREFIX","value":"abc"}]}`, false},
		{"ca rules update r --enabled false --priority 0 --conditions []", "PUT /domains/qa.test/rules/r", `{"enabled":false,"priority":0,"conditions":[]}`, false},
		{"ca rules update r --actions " + actions, "PUT /domains/qa.test/rules/r", `{"actions":` + actions + `}`, false},
	} {
		t.Run(tc.args, func(t *testing.T) {
			tr := managementFixture(t)
			if _, err := runManagement(tc.args); err != nil {
				t.Fatal(err)
			}
			if len(tr.requests) != 1 {
				t.Fatalf("got %d requests", len(tr.requests))
			}
			r := tr.requests[0]
			token, tenant := "Bearer td_team", "42"
			if tc.personal {
				token, tenant = "Bearer td_me", ""
			}
			if r.Header.Get("Authorization") != token || r.Header.Get("X-Tenant-Id") != tenant {
				t.Error("wrong workspace")
			}
			if got := r.Method + " " + strings.TrimPrefix(r.URL.RequestURI(), "/api/v2"); got != tc.route {
				t.Errorf("got %s, want %s", got, tc.route)
			}
			if tc.body != "" || tr.body != "" {
				checkManagementJSON(t, tr.body, tc.body)
			}
		})
	}
}

func TestManagementEnvelopes(t *testing.T) {
	for args, expected := range map[string]string{
		"ca domains":               `{"domains":[],"next_cursor":"more"}`,
		"ca domains delete":        `{"domain":"qa.test","deleted_messages":2,"async_reap_scheduled":true}`,
		"ca rules":                 `{"rules":[{"id":"r","last_error":null}],"count":1}`,
		"ca rules deliveries r":    `{"deliveries":[]}`,
		"tokens list":              `{"tokens":[],"remaining":3}`,
		"webhooks":                 `{"webhooks":[],"mailboxes_allowed":false,"remaining":1}`,
		"ca webhooks deliveries w": `{"deliveries":[]}`,
		"ca inbound":               `{"endpoints":[],"count":0}`,
		"ca members":               `{"members":[]}`,
	} {
		t.Run(args, func(t *testing.T) {
			tr := managementFixture(t)
			tr.response = expected
			out, err := runManagement(args)
			if err != nil {
				t.Fatal(err)
			}
			checkManagementJSON(t, out, expected)
		})
	}
}

func TestManagementEmptyDeleteResponse(t *testing.T) {
	for args, expected := range map[string]string{
		"ca members remove m":  `{"removed":true,"id":"m"}`,
		"ca rules delete r":    `{"deleted":true,"id":"r"}`,
		"ca inbound delete ep": `{"deleted":true,"id":"ep"}`,
		"tokens delete t":      `{"deleted":true,"id":"t"}`,
		"ca webhooks delete w": `{"deleted":true,"id":"w"}`,
	} {
		t.Run(args, func(t *testing.T) {
			tr := managementFixture(t)
			tr.status, tr.response = http.StatusNoContent, ""
			out, err := runManagement(args)
			if err != nil || len(tr.requests) != 1 || tr.requests[0].Method != http.MethodDelete {
				t.Fatalf("delete: err=%v, requests=%v", err, tr.requests)
			}
			checkManagementJSON(t, out, expected)
		})
	}
}

func TestManagementDenied(t *testing.T) {
	tr := managementFixture(t)
	tr.status, tr.response = 403, `{"error":"insufficient_scope"}`
	out, err := runManagement("ca webhooks delete wh")
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || out != "" || len(tr.requests) != 1 {
		t.Fatalf("denied delete: err=%v, output=%q, requests=%d", err, out, len(tr.requests))
	}
}

func TestManagementOffline(t *testing.T) {
	tr := managementFixture(t)
	for _, args := range []string{
		"ca domains switch-mode qa.test invalid", "ca domains delete Private.",
		"ca members invite a@b.test --role owner", "ca members remove m --role admin",
		"ca inbound create --domain-id 0", "ca inbound create --domain-id 1 --hmac-provider none --signing-secret x",
		"ca load-test stop --duration 10", "ca load-test start --session-id abc", "ca load-test start --duration -1",
		"ca stats --days 1.5", "ca rules update r --priority 2147483648",
		"ca rules create --name CI --actions null", "ca rules update r --conditions {}", "ca rules update r --match invalid",
		"tokens create --name x --access-mode personal_full --scope admin",
		"ca tokens create --name x --scope invalid", "tokens delete x --name y",
		"webhooks create --enabled false --url https://example.test", "ca webhooks update w --kind slack",
	} {
		if _, err := runManagement(args); err == nil {
			t.Errorf("accepted %s", args)
		}
	}
	flagDomain = "Private."
	for _, args := range []string{"ca domains verify", "ca load-test status", "ca rules disable r"} {
		if _, err := runManagement(args); err == nil {
			t.Errorf("accepted %s with private alias", args)
		}
	}
	for args, page := range map[string]string{"ca teams browser": "catchall/team", "ca billing browser": "billing"} {
		out, err := runManagement(args)
		if err != nil {
			t.Fatal(err)
		}
		checkManagementJSON(t, out, `{"url":"https://mail.td/pro/`+page+`"}`)
	}
	if len(tr.requests) != 0 {
		t.Errorf("unexpected requests: %d", len(tr.requests))
	}
}

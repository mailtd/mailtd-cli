package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mailtd/mailtd-cli/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpTransport func(*http.Request) (*http.Response, error)

func (f mcpTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mcpSession(t *testing.T, transport mcpTransport) *mcp.ClientSession {
	t.Helper()
	previous, base, domain, token, tenant, account, rt := cfg, flagBaseURL, flagDomain, flagToken, flagTenantID, flagAccount, http.DefaultTransport
	t.Cleanup(func() {
		cfg, flagBaseURL, flagDomain, flagToken, flagTenantID, flagAccount, http.DefaultTransport = previous, base, domain, token, tenant, account, rt
	})
	cfg = &config.Config{API: "https://legacy.test"}
	cfg.SetMailbox("saved@example.test", "mailbox", "local")
	flagBaseURL, flagDomain, flagToken, flagTenantID, flagAccount = "https://api.test", "private", "td_owner", "42", ""
	t.Setenv("MAILTD_CATCHALL_TOKEN", "td_team")
	t.Setenv("MAILTD_EXACT_BASE_URL", "")
	http.DefaultTransport = transport
	impl := &mcp.Implementation{Name: "test", Version: "1"}
	server := mcp.NewServer(impl, nil)
	registerTools(server)
	ct, st := mcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(impl, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func mcpCall(t *testing.T, cs *mcp.ClientSession, name, args string, wantError bool) string {
	t.Helper()
	result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	if err != nil {
		t.Fatalf("%s %s: %v", name, args, err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("%s: unexpected result: %+v", name, result)
	}
	text := result.Content[0].(*mcp.TextContent).Text
	if result.IsError != wantError {
		t.Fatalf("%s %s: unexpected result: %s", name, args, text)
	}
	return text
}

func TestMCPRejectsUnsafeCalls(t *testing.T) {
	cs := mcpSession(t, func(r *http.Request) (*http.Response, error) {
		t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		return nil, io.ErrUnexpectedEOF
	})
	for name, cases := range map[string][]string{
		"catchall_clear":                   {`{}`, `{"inbox":null}`, `{"inbox":42}`, `{"inbox":" . "}`, `{"inbox":" "}`, `{"inbox":"*"}`, `{"inbox":" * ","domain":"PRIVATE."}`, `{"inbox":"qa","domian":"qa.test"}`, `{"inbox":"qa","domain":false}`},
		"catchall_inbox":                   {`{"cursor":"abc","skip":0}`, `{"full":null}`, `{"sort":"bad"}`},
		"catchall_inject_email":            {`{"inbox":"x","raw_rfc822":"secret"}`, `{"domain":"qa.test","inbox":"x","raw_rfc822":"msg","headers":{}}`},
		"catchall_delete_rule":             {`{"rule_id":"r"}`, `{"domain":"qa.test","rule_id":".."}`},
		"catchall_update_rule":             {`{"domain":"qa.test","rule_id":"r","rule":{}}`, `{"domain":"qa.test","rule_id":"r","rule":{"enabled":null}}`},
		"catchall_create_inbound_endpoint": {`{"domain_id":0}`, `{"domain_id":1,"hmac_provider":"bad"}`},
		"catchall_stats":                   {`{"workspace":"wrong"}`, `{"days":31}`},
		"delete_message":                   {`{}`, `{"id":" "}`, `{"id":".."}`, `{"message_id":"m"}`, `{"account_id":"a","id":"m"}`, `{"account_id":"a","message_id":"m","id":"m"}`},
		"read_message":                     {`{"account_id":"a"}`},
		"wait_for_email":                   {`{"subject":"new"}`, `{"timeout_seconds":0}`, `{"account_id":"a","timeout_seconds":0}`},
		"delete_mailbox":                   {`{"account_id":".."}`, `{"account_id":"a","workspace":"catchall"}`},
		"list_mailboxes":                   {`{"q":"demo","cursor":"abc"}`},
		"create_mailbox":                   {`{"address":"user@example.test"}`},
	} {
		for _, args := range cases {
			if !strings.Contains(mcpCall(t, cs, name, args, true), `"tool_error"`) {
				t.Errorf("%s %s: missing tool_error", name, args)
			}
		}
	}
	if _, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "catchall_clear", Arguments: []string{}}); err == nil {
		t.Error("non-object arguments accepted")
	}
}

func TestMCPDispatch(t *testing.T) {
	type request struct{ route, auth, tenant, body string }
	requests := make(chan request, 2)
	nextRequest := func(t *testing.T) request {
		t.Helper()
		select {
		case r := <-requests:
			return r
		default:
			t.Fatal("no request received")
			return request{}
		}
	}
	cs := mcpSession(t, func(r *http.Request) (*http.Response, error) {
		var body []byte
		if r.Body != nil {
			defer r.Body.Close()
			var err error
			body, err = io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
		}
		select {
		case requests <- request{r.Method + " " + r.URL.RequestURI(), r.Header.Get("Authorization"), r.Header.Get("X-Tenant-Id"), string(body)}:
		default:
			t.Errorf("unexpected extra request: %s %s", r.Method, r.URL)
			return nil, io.ErrUnexpectedEOF
		}
		h := make(http.Header)
		status := 200
		data := `{"id":"m","messages":[{"id":"m","sender":"a@b","subject":"Sign In"}],"rules":[],"deliveries":[],"endpoints":[],"count":4}`
		switch r.URL.Path {
		case "/api/v2/user/accounts":
			data = `{"accounts":[]}`
		case "/api/v2/webhooks":
			data = `{"webhooks":[]}`
		case "/api/v2/domains":
			data = `{"domains":[]}`
		case "/api/v2/domains/private/inboxes/*", "/api/v2/domains/private/inboxes/qa":
			if r.Method == "GET" {
				data = `{"msgs":[]}`
			}
		case "/api/v2/inbound-endpoints", "/api/v2/inbound-endpoints/ep/rotate":
			if r.Method == "POST" {
				data = `{"endpoint":{"id":"ep"}}`
			}
		case "/api/v2/domains/private/messages/m/attachments":
			data = `{"attachments":[]}`
		case "/api/v2/team/stats":
			data = `{"days":7}`
		case "/api/v2/user/me":
			data = `{"id":"m","status":"pending","downgraded":false}`
		case "/api/v2/system-domains":
			data = `{"domains":[{"domain":"test.mail"}]}`
		case "/api/v2/domains/private/messages/m/attachments/a":
			h.Set("Content-Type", "application/octet-stream")
			h.Set("Content-Disposition", `attachment; filename="sample.bin"`)
			data = "\xff\x00"
		case "/api/v2/domains/private/messages/m/attachments/unnamed":
			data = "data"
		case "/api/v2/domains/private/messages/missing":
			status = 403
			data = `{"error":"insufficient_scope","message":"no write","request_id":"req1","details":{"scope":"read"}}`
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, tool := range tools.Tools {
		listed[tool.Name] = true
	}
	for _, name := range []string{"switch_account", "quick_account", "list_available_domains"} {
		if !listed[name] {
			t.Errorf("missing legacy tool %q", name)
		}
	}
	const rule = `{"domain":"qa.test","rule_id":"r"}`
	const message = `{"account_id":"a","message_id":"m"}`
	for _, tc := range []struct{ name, args, route, contains string }{
		{"list_domains", `{}`, "GET /system-domains", `"test.mail"`},
		{"create_mailbox", `{"address":"qa@test.mail","password":"secret"}`, "POST /accounts", `"id": "m"`},
		{"list_mailboxes", `{}`, "GET /user/accounts", `"accounts"`},
		{"list_mailboxes", `{"q":"test+1@example.org"}`, "GET /user/accounts?q=test%2B1%40example.org", `"accounts"`},
		{"list_mailboxes", `{"cursor":"2026-01-01T00:00:00+08:00|abc"}`, "GET /user/accounts?cursor=2026-01-01T00%3A00%3A00%2B08%3A00%7Cabc", `"accounts"`},
		{"list_messages", `{"account_id":"a","page":2}`, "GET /accounts/a/messages?page=2", `"messages"`},
		{"read_message", message, "GET /accounts/a/messages/m", `"id": "m"`},
		{"wait_for_email", `{"account_id":"a","timeout_seconds":1,"from":"A@B","subject":"SIGN"}`, "GET /accounts/a/messages?page=1", `"found": true`},
		{"delete_message", message, "DELETE /accounts/a/messages/m", `"message_id": "m"`},
		{"delete_mailbox", `{"account_id":"a"}`, "DELETE /accounts/a", `"deleted": true`},
		{"list_attachments", message, "GET /accounts/a/messages/m", `"attachments": []`},
		{"account_status", `{}`, "GET /user/me", `"id": "m"`},
		{"list_webhooks", `{}`, "GET /webhooks", `"webhooks"`},
		{"list_webhooks", `{"workspace":"catchall"}`, "GET /webhooks", `"webhooks"`},
		{"catchall_list_domains", `{}`, "GET /domains", `"domains"`},
		{"catchall_inbox", `{"skip":0,"full":false,"decode_subject":true}`, "GET /domains/private/inboxes/*?decode_subject=true&full=false&skip=0", `"msgs"`},
		{"catchall_wait_for_email", `{"inbox":"qa"}`, "GET /domains/private/inboxes/qa?wait=30s", `"msgs"`},
		{"catchall_read_message", `{"message_id":"m","delete":"5m"}`, "GET /domains/private/messages/m?delete=5m", `"id": "m"`},
		{"catchall_clear", `{"inbox":"qa"}`, "DELETE /domains/private/inboxes/qa", `"count": 4`},
		{"catchall_clear", `{"inbox":"*","domain":"qa.test."}`, "DELETE /domains/qa.test/inboxes", `"count": 4`},
		{"catchall_inject_email", `{"domain":"qa.test","inbox":"qa","raw_rfc822":"test\r\n"}`, "POST /domains/qa.test/inboxes/qa", `"id": "m"`},
		{"catchall_list_rules", `{"domain":"qa.test"}`, "GET /domains/qa.test/rules", `"rules": []`},
		{"catchall_get_rule", rule, "GET /domains/qa.test/rules/r", `"id": "m"`},
		{"catchall_list_rule_deliveries", rule, "GET /domains/qa.test/rules/r/deliveries", `"deliveries": []`},
		{"catchall_create_rule", `{"domain":"qa.test","rule":{"name":"drop","match_type":"ALWAYS_MATCH","actions":[{"action":"DROP"}]}}`, "POST /domains/qa.test/rules", `"id": "m"`},
		{"catchall_update_rule", `{"domain":"qa.test","rule_id":"r","rule":{"enabled":false,"conditions":[],"actions":[{"action":"DROP"}]}}`, "PUT /domains/qa.test/rules/r", `"id": "m"`},
		{"catchall_enable_rule", rule, "POST /domains/qa.test/rules/r/enable", `"id": "m"`},
		{"catchall_disable_rule", rule, "POST /domains/qa.test/rules/r/disable", `"id": "m"`},
		{"catchall_delete_rule", rule, "DELETE /domains/qa.test/rules/r", `"id": "r"`},
		{"catchall_list_inbound_endpoints", `{}`, "GET /inbound-endpoints", `"endpoints": []`},
		{"catchall_get_inbound_endpoint", `{"endpoint_id":"ep"}`, "GET /inbound-endpoints/ep", `"id": "m"`},
		{"catchall_create_inbound_endpoint", `{"domain_id":9}`, "POST /inbound-endpoints", `"endpoint"`},
		{"catchall_rotate_inbound_endpoint", `{"endpoint_id":"ep"}`, "POST /inbound-endpoints/ep/rotate", `"endpoint"`},
		{"catchall_delete_inbound_endpoint", `{"endpoint_id":"ep"}`, "DELETE /inbound-endpoints/ep", `"id": "ep"`},
		{"catchall_list_attachments", `{"message_id":"m"}`, "GET /domains/private/messages/m/attachments", `"attachments"`},
		{"catchall_download_attachment", `{"message_id":"m","att_id":"a"}`, "GET /domains/private/messages/m/attachments/a", `"base64": "/wA="`},
		{"catchall_delete_message", `{"message_id":"m","inbox":"qa"}`, "DELETE /domains/private/inboxes/qa/messages/m", `"count": 4`},
		{"catchall_stats", `{"workspace":"personal","days":7}`, "GET /team/stats?days=7", `"days"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !listed[tc.name] {
				t.Fatalf("tool not listed")
			}
			got := mcpCall(t, cs, tc.name, tc.args, false)
			if !strings.Contains(got, tc.contains) {
				t.Errorf("unexpected result: %s", got)
			}
			req := nextRequest(t)
			auth, tenant := "Bearer td_owner", ""
			useTeam := strings.HasPrefix(tc.name, "catchall_") && !strings.Contains(tc.args, `"workspace":"personal"`)
			if useTeam || strings.Contains(tc.args, `"workspace":"catchall"`) {
				auth, tenant = "Bearer td_team", "42"
			}
			if req.route != strings.Replace(tc.route, " /", " /api/v2/", 1) || req.auth != auth || req.tenant != tenant {
				t.Errorf("unexpected request: %+v", req)
			}
			switch tc.name {
			case "list_domains":
				if profile := nextRequest(t); profile.route != "GET /api/v2/user/me" || profile.auth != auth || profile.tenant != "" {
					t.Errorf("wrong personal profile request: %+v", profile)
				}
			case "catchall_download_attachment":
				if !strings.Contains(got, "sample.bin") || !strings.Contains(got, "application/octet-stream") {
					t.Errorf("missing metadata: %s", got)
				}
			case "catchall_update_rule":
				if req.body != `{"enabled":false,"conditions":[],"actions":[{"action":"DROP"}]}` {
					t.Errorf("lost update fields: %s", req.body)
				}
			case "catchall_create_inbound_endpoint":
				if req.body != `{"domain_id":9,"hmac_provider":"generic"}` {
					t.Errorf("unexpected endpoint body: %s", req.body)
				}
			case "catchall_inject_email":
				if req.body != "test\r\n" {
					t.Errorf("changed RFC822: %q", req.body)
				}
			}
		})
	}
	if got := mcpCall(t, cs, "catchall_download_attachment", `{"message_id":"m","att_id":"unnamed"}`, false); !strings.Contains(got, `"filename": null`) {
		t.Errorf("missing filename should be null: %s", got)
	}
	nextRequest(t)
	got := mcpCall(t, cs, "catchall_delete_message", `{"message_id":"missing"}`, true)
	for _, value := range []string{"insufficient_scope", "req1", "403", "no write", "details", "read"} {
		if !strings.Contains(got, value) {
			t.Errorf("lost API error detail %s: %s", value, got)
		}
	}
	if req := nextRequest(t); req.auth != "Bearer td_team" || len(requests) != 0 {
		t.Error("retried with another credential")
	}
	mcpCall(t, cs, "delete_message", `{"id":"m"}`, false)
	if req := nextRequest(t); req.route != "DELETE /api/accounts/local/messages/m" {
		t.Errorf("legacy id misrouted: %+v", req)
	}
}

func TestMCPPublicDomainsAndSavedMailboxes(t *testing.T) {
	// Isolate the legacy config file on macOS, Linux and Windows.
	dir := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, dir)
	}
	cs := mcpSession(t, func(r *http.Request) (*http.Response, error) {
		data := ""
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v2/system-domains":
			if r.Header.Get("Authorization") != "" {
				t.Error("unexpected credentials on anonymous request")
			}
			data = `{"domains":[{"domain":"test.mail","default":true}]}`
		case "GET /api/domains":
			data = `{"domains":[{"domain":"test.mail"}]}`
		case "POST /api/accounts":
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("Authorization") != "Bearer td_owner" || strings.Contains(string(body), `"pow"`) {
				t.Error("saved personal token must skip proof of work")
			}
			data = `{"address":"new@test.mail","id":"new","token":"new_token"}`
		case "GET /api/accounts/local/messages/m":
			if r.Header.Get("Authorization") != "Bearer mailbox" {
				t.Error("wrong saved mailbox credential")
			}
			data = `{"id":"m"}`
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			return nil, io.ErrUnexpectedEOF
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	flagToken = ""
	if got := mcpCall(t, cs, "list_domains", `{}`, false); !strings.Contains(got, `"domain": "test.mail"`) {
		t.Errorf("lost system domain: %s", got)
	}
	cfg.ProToken = "td_owner"
	if got := mcpCall(t, cs, "quick_account", `{}`, false); !strings.Contains(got, `"password"`) || cfg.ActiveMailbox != "new@test.mail" {
		t.Errorf("quick_account failed: %s", got)
	}
	mcpCall(t, cs, "switch_account", `{"address":"saved@example.test"}`, false)
	mcpCall(t, cs, "switch_account", `{"address":"missing"}`, true)
	mcpCall(t, cs, "read_message", `{"id":"m"}`, false)
	if saved := config.Load(); saved.ActiveMailbox != "saved@example.test" || saved.Mailboxes["new@test.mail"] == nil {
		t.Error("saved mailbox state mismatch")
	}
}

func TestMCPSavedMailboxWithoutPersonalToken(t *testing.T) {
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, t.TempDir())
	}
	cs := mcpSession(t, func(r *http.Request) (*http.Response, error) {
		var data string
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(r.URL.Path, "/api/accounts/guest/") && auth != "Bearer guest-session" {
			t.Error("did not use saved mailbox credential")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/domains":
			if auth != "" {
				t.Error("unexpected token on anonymous request")
			}
			data = `{"domains":[{"domain":"example.org","default":true}]}`
		case "POST /api/accounts":
			var body struct {
				Address string
				Key     string          `json:"auth_key"`
				Proof   json.RawMessage `json:"pow"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || auth != "" || len(body.Proof) == 0 || !strings.HasSuffix(body.Address, "@example.org") || len(body.Key) != 64 {
				t.Error("invalid guest creation")
			}
			data = `{"id":"guest","token":"guest-session","address":"` + body.Address + `"}`
		case "GET /api/accounts/guest/messages":
			data = `{"messages":[{"id":"m","created_at":"2026-04-01T00:00:00Z"}]}`
		case "GET /api/accounts/guest/messages/m":
			data = `{"id":"m","subject":"Welcome"}`
		default:
			t.Errorf("unexpected request %s", r.URL)
			return nil, io.ErrUnexpectedEOF
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	flagToken = ""
	var result createdMailbox
	if err := json.Unmarshal([]byte(mcpCall(t, cs, "quick_account", "{}", false)), &result); err != nil || result.Password == "" || result.SaveError != "" || config.Load().ActiveToken() != "guest-session" {
		t.Fatalf("guest mailbox not saved: %v", err)
	}
	for _, pattern := range []string{`^[a-zA-Z0-9]{6}$`, `[A-Z]`, `[a-z]`, `[0-9]`} {
		if !regexp.MustCompile(pattern).MatchString(result.Password) {
			t.Fatalf("quick password does not match %s", pattern)
		}
	}
	if !strings.Contains(mcpCall(t, cs, "inbox", "{}", false), `"id": "m"`) ||
		!strings.Contains(mcpCall(t, cs, "read_message", `{"id":"m"}`, false), "Welcome") {
		t.Error("could not read saved mailbox")
	}
	if !strings.Contains(mcpCall(t, cs, "wait_for_email", `{"timeout_seconds":0.03}`, false), `"found": false`) {
		t.Error("existing message was reported as new")
	}
	mcpCall(t, cs, "create_mailbox", `{"address":"a@example.org","password":"a"}`, true)
	mcpCall(t, cs, "list_mailboxes", "{}", true)
	// Force a filesystem failure after successful creation without changing file permissions.
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "mailtd"), filepath.Join(dir, "backup")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mailtd"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	var unsaved createdMailbox
	if err := json.Unmarshal([]byte(mcpCall(t, cs, "create_account", `{"address":"other"}`, false)), &unsaved); err != nil ||
		unsaved.Address != "other@example.org" || unsaved.Password == "" || unsaved.SaveError == "" || cfg.ActiveMailbox != result.Address {
		t.Error("failed save must return recovery credentials without switching mailboxes")
	}
}

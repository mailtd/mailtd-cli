package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// Each invocation gets fresh Cobra flags. Intercept the personal and saved-mailbox
// clients in memory, including any unexpected requests on usage errors.
type personalTransport struct{}

func (personalTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	want := os.Getenv("WANT_REQUEST")
	if want == "GET /api/v2/system-domains" && req.URL.Path == "/api/v2/user/me" && req.Header.Get("Authorization") == "Bearer td_personal" && req.URL.Host == "test.invalid" {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"status":"pending","downgraded":false}`))}, nil
	}
	got := req.Method + " " + req.URL.RequestURI()
	if req.URL.Host != "test.invalid" || got != want {
		return nil, fmt.Errorf("unexpected %s (want %s)", req.URL, want)
	}
	token := "td_personal"
	if strings.HasPrefix(req.URL.Path, "/api/accounts/") {
		token = "saved"
	}
	if req.Header.Get("Authorization") != "Bearer "+token {
		return nil, fmt.Errorf("wrong credential for %s", got)
	}
	if req.Method == http.MethodPost {
		body, err := io.ReadAll(req.Body)
		if err != nil || string(body) != `{"address":"a@example.org","password":"secret"}` {
			return nil, fmt.Errorf("unexpected account creation body")
		}
	}
	return &http.Response{
		StatusCode: http.StatusOK, Header: make(http.Header),
		Body: io.NopCloser(strings.NewReader(os.Getenv("RESPONSE"))),
	}, nil
}

func TestPersonalCLI(t *testing.T) {
	if os.Getenv("MAILTD_PERSONAL_TEST") == "1" {
		http.DefaultTransport = personalTransport{}
		rootCmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
			if err := configure(cmd, args); err != nil {
				return err
			}
			cfg.SetMailbox("saved@example.org", "saved", "local")
			return nil
		}
		os.Args = append([]string{"mailtd", "--json"}, os.Args[3:]...)
		os.Exit(ExitCode(Execute()))
	}

	const messages = `{"messages":[{"id":"old","subject":"Other","sender":"team","created_at":"2026-04-01T10:05:02Z"},{"id":"m","subject":"Code","sender":"Team","created_at":"2026-04-01T10:05:01Z"}],"page":2}`
	for _, tc := range []struct {
		args, request, response, contains string
	}{
		{"accounts list --page-size 5 --cursor abc --q xyz", "GET /api/v2/history/mailboxes?cursor=abc&page_size=5&q=xyz", `{"mailboxes":[]}`, `"mailboxes":[]`},
		{"accounts create a@example.org --password secret", "POST /api/v2/accounts", `{"id":"a","token":"jwt"}`, `"token":"jwt"`},
		{"accounts create --address a@example.org --password secret", "POST /api/v2/accounts", `{"id":"a"}`, `"id":"a"`},
		{"accounts get a", "GET /api/v2/accounts/a", `{"id":"a","quota":10,"used":0}`, `"quota":10,"used":0`},
		{"inbox a --page 2", "GET /api/v2/accounts/a/messages?page=2", messages, `"page":2`},
		{"read a m", "GET /api/v2/accounts/a/messages/m", `{"text_body":"hello"}`, `"text_body":"hello"`},
		{"wait a --subject code --from TEAM --timeout 0.5", "GET /api/v2/accounts/a/messages?page=1", messages, `"id":"m"`},
		{"wait a --from missing --timeout 0.01", "GET /api/v2/accounts/a/messages?page=1", messages, `"found":false,"message":null`},
		{"delete a m", "DELETE /api/v2/accounts/a/messages/m", "", `"account_id":"a","deleted":true,"message_id":"m"`},
		{"accounts delete a", "DELETE /api/v2/accounts/a", "", `"account_id":"a","deleted":true`},

		{"domains", "GET /api/v2/system-domains", `{"domains":[{"domain":"mail.td","default":true}]}`, `"default":true`},
		{"read m", "GET /api/accounts/local/messages/m", `{"text_body":"hello"}`, `"text_body":"hello"`},
		{"inbox", "GET /api/accounts/local/messages?page=1", messages, `"page":2`},
		{"wait --timeout 0.05", "GET /api/accounts/local/messages?page=1", messages, `"found":false`},
	} {
		t.Run(tc.args, func(t *testing.T) {
			out, code := runPersonalCLI(t, tc.request, tc.response, strings.Fields(tc.args)...)
			if code != 0 || !json.Valid(out) || !strings.Contains(string(out), tc.contains) {
				t.Fatalf("exit %d: %s", code, out)
			}
		})
	}

	for _, args := range [][]string{
		{"delete", "a"}, {"delete", "a", ""}, {"delete", "a", ".."}, {"delete", "a", "m", "extra"},
		{"delete", "a", "m", "--account", "b"}, {"accounts", "delete"}, {"accounts", "delete", "a", "m"},
		{"delete-account", "a", "-y"}, {"delete-msg", "a", "m"}, {"delete-msg", "../..", "--api", "https://test.invalid"},
		{"delete-account", "-y", "--base-url", "https://other.invalid"},
		{"accounts", "create", "a@example.org"}, {"accounts", "create", "--password", "secret"},
		{"inbox", "a", "--limit", "1"}, {"wait", "a", "--timeout", "0"}, {"wait", "a", "--timeout", "NaN"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, code := runPersonalCLI(t, "", "", args...)
			if code != 2 || !strings.Contains(string(out), `"usage_error"`) {
				t.Fatalf("exit %d: %s", code, out)
			}
		})
	}

	t.Run("legacy message deletion", func(t *testing.T) {
		out, code := runPersonalCLI(t, "DELETE /api/accounts/local/messages/m", "", "delete-msg", "m")
		if code != 0 || string(out) != "Message deleted.\n" {
			t.Fatalf("exit %d: %s", code, out)
		}
	})
	t.Run("legacy override keeps active mailbox", func(t *testing.T) {
		out, code := runPersonalCLI(t, "DELETE /api/accounts/other", "", "delete-account", "--account", "other", "-y")
		if code != 0 || string(out) != "Account deleted.\n" {
			t.Fatalf("exit %d: %s", code, out)
		}
	})
}

func TestGettingStartedHelp(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{"", tokenPage},
		{"--help", "mailtd quick"},
		{"help quick", "mailtd inbox"},
		{"auth login -h", tokenPage},
		{"watch --help", "mailtd inbox"},
		{"ca --help", "mailtd ca domains list"},
		{"ca inject --help", "mailtd ca inbox"},
	} {
		out, code := runPersonalCLI(t, "", "", strings.Fields(tc.args)...)
		if code != 0 || !strings.Contains(string(out), tc.want) {
			t.Errorf("mailtd %s: exit %d, expected %q in help\n%s", tc.args, code, tc.want, out)
		}
	}
}

func runPersonalCLI(t *testing.T, request, response string, args ...string) ([]byte, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestPersonalCLI$", "--"}, args...)...)
	home := t.TempDir()
	cmd.Env = []string{
		"HOME=" + home, "XDG_CONFIG_HOME=" + home, "MAILTD_PERSONAL_TEST=1",
		"WANT_REQUEST=" + request, "RESPONSE=" + response, "MAILTD_CATCHALL_TOKEN=td_catchall",
		"DO_NOT_TRACK=1", "CI=1", "GORACE=atexit_sleep_ms=0",
	}
	if strings.Contains(request, "/api/accounts/") {
		cmd.Env = append(cmd.Env, "MAILTD_API=https://test.invalid")
	} else {
		cmd.Env = append(cmd.Env, "MAILTD_BASE_URL=https://test.invalid", "MAILTD_TOKEN=td_personal")
	}
	out, err := cmd.CombinedOutput()
	if err != nil && cmd.ProcessState == nil {
		t.Fatal(err)
	}
	return out, cmd.ProcessState.ExitCode()
}

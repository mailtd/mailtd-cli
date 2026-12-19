package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// Exercise Cobra parsing with a new command tree on each call.
func runPrivate(args string) (string, error) {
	root := &cobra.Command{Use: "ca", SilenceErrors: true, SilenceUsage: true}
	root.PersistentFlags().BoolVar(&flagJSON, "json", false, "Output JSON")
	registerPrivate(root)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs(normalizeBools(strings.Fields(args)))
	err := root.Execute()
	return out.String(), err
}

func TestPrivateRequests(t *testing.T) {
	prev := flagJSON
	t.Cleanup(func() { flagJSON = prev })
	for _, tc := range []struct{ args, request string }{
		{"inbox qa --full false --skip 0", "GET /inboxes/qa?full=false&skip=0"},
		{"inbox qa --cursor a+b= --tag a&b --sort ascending --limit 10", "GET /inboxes/qa?cursor=a%2Bb%3D&limit=10&sort=ascending&tag=a%26b"},
		{"wait --wait 5s", "GET /inboxes/*?wait=5s"},
		{"wait qa --decode-subject=false --full", "GET /inboxes/qa?decode_subject=false&full=true&wait=30s"},
		{"read m --delete 0s", "GET /messages/m?delete=0s"},
		{"read m --inbox qa --headers", "GET /inboxes/qa/messages/m/headers"},
		{"read m?x --inbox qa#1 --linksfull", "GET /inboxes/qa%231/messages/m%3Fx/linksfull"},
		{"read m --textplain", "GET /messages/m/textplain"},
		{"read m --texthtml --json", "GET /messages/m/texthtml"},
		{"read m --raw", "GET /messages/m/raw"},
		{"read m --raw --json", "GET /messages/m/raw"},
		{"inject qa --from a@b.test --subject demo --text test", "POST /inboxes/qa"},
		{"inject qa --raw message", "POST /inboxes/qa"},
		{"delete m", "DELETE /messages/m"},
		{"delete m --inbox qa", "DELETE /inboxes/qa/messages/m"},
		{"clear qa", "DELETE /inboxes/qa"},
		{"clear --all", "DELETE /inboxes"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			tr := managementFixture(t)
			flagDomain = "qa.test"
			tr.response = `{"extra":{"future":true},"value":null,"count":0}`
			if strings.HasPrefix(tc.args, "read m --raw") {
				tr.response = "\xff\x00"
			} else if strings.HasPrefix(tc.args, "read m --text") {
				tr.response = "<p>hello</p>\r\n"
			}
			out, err := runPrivate(tc.args)
			if err != nil || len(tr.requests) != 1 {
				t.Fatalf("calls=%d err=%v", len(tr.requests), err)
			}
			req := tr.requests[0]
			got := req.Method + " " + req.URL.RequestURI()
			if got != strings.Replace(tc.request, " /", " /api/v2/domains/qa.test/", 1) || req.Header.Get("Authorization") != "Bearer td_team" || req.Header.Get("X-Tenant-Id") != "42" {
				t.Error(got)
			}
			if req.Method == "POST" {
				if tc.args == "inject qa --raw message" {
					if tr.body != "message" || req.Header.Get("Content-Type") != "message/rfc822" {
						t.Errorf("invalid raw injection: %q %q", tr.body, req.Header.Get("Content-Type"))
					}
				} else {
					checkManagementJSON(t, tr.body, `{"from":"a@b.test","subject":"demo","text":"test"}`)
				}
			}
			switch tc.args {
			case "read m --raw", "read m --textplain":
				if out != tr.response {
					t.Fatalf("raw bytes changed: %x", out)
				}
			case "read m --raw --json":
				checkManagementJSON(t, out, `{"base64":"/wA="}`)
			case "read m --texthtml --json":
				checkManagementJSON(t, out, `"<p>hello</p>\r\n"`)
			default:
				checkManagementJSON(t, out, tr.response)
			}
		})
	}
}

func TestPrivateRejectsAmbiguousTargets(t *testing.T) {
	prev := flagJSON
	t.Cleanup(func() { flagJSON = prev })
	tr := managementFixture(t)
	for _, args := range []string{
		"clear", "clear --all=false", "clear qa --all", "clear *", "clear qa other",
		"read m --raw --delete 1m", "read m --links --headers", "inbox --cursor token --skip 0",
		"inject qa --raw mail --text text", "inject * --raw mail", "inbox --sort desc",
	} {
		if _, err := runPrivate(args); err == nil {
			t.Errorf("expected usage error for %s: %v", args, err)
		}
	}
	for _, flagDomainValue := range []string{"private", "Private.", "*", "."} {
		flagDomain = flagDomainValue
		if _, err := runPrivate("clear --all"); err == nil {
			t.Errorf("accepted %q", flagDomain)
		}
	}
	if len(tr.requests) != 0 {
		t.Fatal("unexpected request")
	}
}

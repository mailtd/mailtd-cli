package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/mailtd/mailtd-cli/internal/config"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"
)

var Version = "2.0.0-dev"

const tokenPage = "https://mail.td/pro/tokens"

var (
	flagAPI, flagBaseURL, flagToken, flagAccount, flagDomain, flagTenantID string
	flagJSON, exactBaseURL                                                 bool
	cfg                                                                    *config.Config
)

var rootCmd = &cobra.Command{
	Use:   "mailtd",
	Short: "Mail.td — personal mailboxes and email testing",
	Long: `Mail.td receives email for personal mailboxes and private testing.

Get started with a personal mailbox
  1. Create a personal API token at ` + tokenPage + `.
  2. Set MAILTD_TOKEN in your shell or see 'mailtd auth login --help'.
  3. Run 'mailtd quick' and save the generated password.
  4. Send a message to the address from another email account.
  5. Run 'mailtd inbox' to open it.

For private testing on a hosted domain, see 'mailtd ca --help'.`,
	Version:           Version,
	SilenceUsage:      true,
	SilenceErrors:     true,
	PersistentPreRunE: configure,
}

var caCmd = &cobra.Command{
	Use:   "ca",
	Short: "Manage private email testing inboxes and workspaces",
	Long: `Receive test messages at any address on an active private domain.
Run 'mailtd ca domains list' and choose a domain. Send mail to the local part
'qa' on that domain, then run 'mailtd ca inbox qa'. No mailbox setup is needed.

Use MAILTD_CATCHALL_TOKEN for a scoped workspace token. Otherwise the CLI
uses your personal token. Pass --domain to select one domain.`,
	Example: `  mailtd ca domains list
  mailtd ca inbox qa --limit 5
  mailtd ca wait qa --wait 30s
  mailtd ca inject --help`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return usageError("choose a ca subcommand such as inbox, domains or webhooks (see mailtd ca --help)")
	},
}

func init() {
	f := rootCmd.PersistentFlags()
	f.StringVar(&flagAPI, "api", "", "API origin for saved-mailbox commands and API v2")
	f.StringVar(&flagBaseURL, "base-url", "", "Override the API v2 base URL (MAILTD_BASE_URL)")
	f.StringVar(&flagToken, "token", "", "Override the workspace token")
	f.StringVar(&flagAccount, "account", "", "Account ID or email for saved-mailbox commands")
	f.StringVar(&flagDomain, "domain", "", "Private domain (MAILTD_CATCHALL_DOMAIN, default private)")
	f.StringVar(&flagTenantID, "tenant-id", "", "Tenant ID header; tokens stay bound to their workspace")
	f.BoolVar(&flagJSON, "json", false, "Output JSON")
	rootCmd.Example = `  mailtd domains
  mailtd quick
  mailtd inbox
  mailtd watch
  mailtd ca --help
  mailtd doctor`
	rootCmd.AddCommand(caCmd)
}

type usageFailure struct{ error }

func usageError(format string, args ...any) error {
	return usageFailure{fmt.Errorf(format, args...)}
}

func configure(cmd *cobra.Command, args []string) error {
	for _, arg := range args {
		switch strings.TrimSpace(arg) {
		case "", ".", "..":
			return usageError("missing or invalid command argument")
		}
	}
	var invalid string
	cmd.Flags().Visit(func(f *pflag.Flag) {
		value := strings.TrimSpace(f.Value.String())
		if f.Value.Type() == "string" && (value == "" || (f.Name == "inbox" || f.Name == "account") && (value == "." || value == "..")) {
			invalid = f.Name
		}
	})
	if invalid != "" {
		return usageError("missing or invalid value for --%s", invalid)
	}
	if cmd.Flags().Changed("api") && cmd.Flags().Changed("base-url") {
		return usageError("choose either --api or --base-url")
	}
	cfg = config.Load()
	if flagAPI == "" {
		flagAPI = strings.TrimSpace(os.Getenv("MAILTD_API"))
	}
	if flagAPI != "" {
		cfg.API = strings.TrimRight(flagAPI, "/")
	}
	if flagBaseURL == "" && !cmd.Flags().Changed("api") {
		flagBaseURL = strings.TrimSpace(os.Getenv("MAILTD_BASE_URL"))
	}
	exactBaseURL = flagBaseURL != "" && os.Getenv("MAILTD_EXACT_BASE_URL") == "1"
	if flagBaseURL == "" {
		flagBaseURL = cfg.API
	}
	for _, address := range []string{cfg.API, flagBaseURL} {
		u, err := url.Parse(address)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || u.RawQuery != "" || u.Fragment != "" {
			return usageError("invalid API URL; check --api, --base-url or MAILTD_BASE_URL")
		}
	}
	if flagToken == "" {
		flagToken = strings.TrimSpace(os.Getenv("MAILTD_TOKEN"))
	}
	if flagDomain == "" {
		flagDomain = strings.TrimSpace(os.Getenv("MAILTD_CATCHALL_DOMAIN"))
	}
	if flagDomain == "" {
		flagDomain = "private"
	}
	flagDomain = strings.TrimSpace(flagDomain)
	if flagDomain == "." || flagDomain == ".." {
		return usageError("invalid domain")
	}
	if flagTenantID == "" {
		flagTenantID = strings.TrimSpace(os.Getenv("MAILTD_TENANT_ID"))
	}
	if !cmd.Flags().Changed("json") && !term.IsTerminal(int(os.Stdout.Fd())) {
		flagJSON = true
	}
	return nil
}

func exactDomain(value string) (string, error) {
	value = strings.TrimRight(strings.TrimSpace(value), ".")
	if value == "" || strings.EqualFold(value, "private") || strings.ContainsAny(value, "*/ \r\n\t") {
		return "", usageError("an exact private domain is required; use --domain or MAILTD_CATCHALL_DOMAIN")
	}
	return value, nil
}

// Resolve one credential per operation. Never retry a denied request as another user.
func apiClient(workspace string) (*client.Client, error) {
	token := optionalAPIToken()
	var tenantID int64
	switch workspace {
	case "catchall":
		if scoped := strings.TrimSpace(os.Getenv("MAILTD_CATCHALL_TOKEN")); scoped != "" && !rootCmd.PersistentFlags().Changed("token") {
			token = scoped
		}
		if token == "" {
			return nil, fmt.Errorf("set MAILTD_CATCHALL_TOKEN or MAILTD_TOKEN")
		}
		if flagTenantID != "" {
			id, err := strconv.ParseInt(flagTenantID, 10, 64)
			if err != nil || id < 1 {
				return nil, usageError("tenant ID must be a positive integer")
			}
			tenantID = id
		}
	case "personal":
		if token == "" {
			return nil, fmt.Errorf("personal workspace requires MAILTD_TOKEN")
		}
	default:
		return nil, usageError("invalid workspace")
	}
	c := newAPIClient(token)
	c.TenantID = tenantID
	return c, nil
}

// A positional account always selects the personal API, never the saved mailbox.
func personalAccountClient(accountID string) (*client.Client, error) {
	if flagAccount != "" && flagAccount != accountID {
		return nil, usageError("--account conflicts with the positional account ID")
	}
	return apiClient("personal")
}

func newAPIClient(token string) *client.Client {
	base := strings.TrimRight(flagBaseURL, "/")
	if !exactBaseURL && !strings.HasSuffix(base, "/api/v2") {
		base = strings.TrimSuffix(base, "/api") + "/api/v2"
	}
	return client.New(base, token)
}

func writeResult(cmd *cobra.Command, data any, err error) error {
	if err != nil {
		return err
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	if !flagJSON {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(data)
}

// pflag expects --flag=false. Also accept the previous CLI's --flag false.
func normalizeBools(args []string) []string {
	var result []string
	for i := 0; i < len(args); i++ {
		name := args[i]
		if name == "--" {
			return append(result, args[i:]...)
		}
		switch name {
		case "--full", "--decode-subject", "--enabled", "--subscribe-all", "--all", "--json", "--headers", "--links", "--linksfull", "--smtplog", "--textplain", "--texthtml", "--attachments", "--raw", "--text":
			if i+1 < len(args) && (args[i+1] == "false" || args[i+1] == "true") {
				i++
				name += "=" + args[i]
			}
		}
		result = append(result, name)
	}
	return result
}

func Execute() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	args := normalizeBools(os.Args[1:])
	rootCmd.SetArgs(args)
	jsonRequested := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" || arg == "--json=true" {
			jsonRequested = true
		}
	}
	if jsonRequested {
		rootCmd.SetVersionTemplate(`{"version":"{{.Version}}"}
`)
	}
	_, err := rootCmd.ExecuteContextC(ctx)
	if err == nil {
		return nil
	}
	// Cobra rejects invalid flags, command names and positional arguments before pre-run.
	if cfg == nil {
		err = usageError("%s", err)
	}
	if !jsonRequested && !flagJSON {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return err
	}
	var apiErr *client.APIError

	var usage usageFailure
	enc := json.NewEncoder(os.Stderr)
	switch {
	case errors.As(err, &apiErr):
		_ = enc.Encode(apiErr)
	case errors.As(err, &usage):
		_ = enc.Encode(map[string]string{"error": "usage_error", "message": err.Error()})
	default:
		_ = enc.Encode(map[string]string{"error": "cli_error", "message": err.Error()})
	}
	return err
}

func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var usage usageFailure
	if errors.As(err, &usage) || errors.Is(err, context.DeadlineExceeded) {
		return 2
	}
	return 1
}

// Saved mailbox and Pro commands use the original /api routes.
func mailboxClient(token string) *client.Client {
	return client.New(cfg.API+"/api", token)
}

func activeMailboxClient() *client.Client {
	if flagToken != "" {
		return mailboxClient(flagToken)
	}
	return mailboxClient(cfg.ActiveToken())
}

// optionalAPIToken returns the configured account API token (Free or Pro) if
// available, without failing when unauthenticated.
// Priority: --token/MAILTD_TOKEN > cfg.ProToken.
func optionalAPIToken() string {
	if flagToken != "" {
		return flagToken
	}
	return cfg.ProToken
}

// resolveCreateAuth determines which token to use for account creation.
// Priority: --token/MAILTD_TOKEN > cfg.ProToken.
// Returns (token, error).
func resolveCreateAuth() (string, error) {
	if tok := optionalAPIToken(); tok != "" {
		return tok, nil
	}
	return "", fmt.Errorf("no API token configured — create one at %s and set MAILTD_TOKEN or see 'mailtd auth login --help'", tokenPage)
}

func newProClient() *client.Client {
	return mailboxClient(optionalAPIToken())
}

// accountPath returns the account-scoped API prefix, e.g. "/accounts/uuid".
// Resolution priority:
//  1. --account flag (explicit override, accepts UUID or email address)
//  2. Local config (cfg.ActiveAccountID or cfg.ActiveMailbox)
func accountPath() (string, error) {
	// 1. Explicit --account flag
	if flagAccount != "" {
		return "/accounts/" + url.PathEscape(flagAccount), nil
	}

	// 2. Local config — prefer account ID, fall back to email address
	id := cfg.ActiveAccountID()
	if id != "" {
		return "/accounts/" + url.PathEscape(id), nil
	}
	if cfg.ActiveMailbox != "" {
		return "/accounts/" + url.PathEscape(cfg.ActiveMailbox), nil
	}
	return "", fmt.Errorf("no active mailbox — run 'mailtd create' or 'mailtd quick' first")
}

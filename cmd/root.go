package cmd

import (
	"fmt"
	"os"
	"runtime"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/mailtd/mailtd-cli/internal/config"
	"github.com/mailtd/mailtd-cli/internal/telemetry"
	"github.com/mailtd/mailtd-cli/internal/update"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var (
	Version    = "dev"
	flagAPI    string
	flagToken  string
	flagJSON   bool
	flagAccount string
	cfg        *config.Config
)

// updateResult receives the background update check result.
var updateCh = make(chan *update.Info, 1)

var rootCmd = &cobra.Command{
	Use:     "mailtd",
	Short:   "Mail.td — Developer Email Testing Platform",
	Version: Version,
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		cfg = config.Load()
		// Env var overrides
		if v := os.Getenv("MAILTD_API"); v != "" && flagAPI == "" {
			flagAPI = v
		}
		if v := os.Getenv("MAILTD_TOKEN"); v != "" && flagToken == "" {
			flagToken = v
		}
		if flagAPI != "" {
			cfg.API = flagAPI
		}
		// Auto JSON in non-TTY (AI agents, scripts, pipes)
		if !flagJSON && !term.IsTerminal(int(os.Stdout.Fd())) {
			flagJSON = true
		}

		// Background update check
		if shouldCheckUpdate(cmd) {
			go func() { updateCh <- update.Check(Version) }()
		} else {
			updateCh <- nil
		}

		// First-run telemetry notice
		if term.IsTerminal(int(os.Stderr.Fd())) {
			telemetry.ShowFirstRunNotice()
		}
	},
}

func init() {
	rootCmd.PersistentFlags().StringVar(&flagAPI, "api", "", "API base URL (default https://api.mail.td)")
	rootCmd.PersistentFlags().StringVar(&flagToken, "token", "", "Bearer token")
	rootCmd.PersistentFlags().StringVar(&flagAccount, "account", "", "Account ID (overrides active mailbox)")
	rootCmd.PersistentFlags().BoolVar(&flagJSON, "json", false, "Output raw JSON")
}

func Execute() error {
	err := rootCmd.Execute()

	// Print update notice (non-blocking read)
	select {
	case info := <-updateCh:
		if info != nil && term.IsTerminal(int(os.Stderr.Fd())) {
			fmt.Fprintln(os.Stderr)
			fmt.Fprintln(os.Stderr, color.Yellow(update.Notice(info)))
		}
	default:
	}

	// Fire telemetry (sync with short timeout so it completes before exit)
	if cmdName := getExecutedCommand(); cmdName != "" {
		method, _ := update.DetectInstallMethod()
		telemetry.TrackSync(telemetry.Event{
			Command:       cmdName,
			Version:       Version,
			OS:            runtime.GOOS,
			Arch:          runtime.GOARCH,
			InstallMethod: method,
		})
	}

	return err
}

func newClient() *client.Client {
	token := cfg.ActiveToken()
	if flagToken != "" {
		token = flagToken
	}
	return client.New(cfg.API, token)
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
	return "", fmt.Errorf("no API token configured — get a free or Pro token at https://mail.td/pro/tokens and run 'mailtd auth login <token>'")
}

// newCreateClient returns a client for the account-creation endpoint using
// the token resolved by resolveCreateAuth.
func newCreateClientWith(token string) *client.Client {
	return client.New(cfg.API, token)
}

func newProClient() *client.Client {
	token := cfg.ProToken
	if flagToken != "" {
		token = flagToken
	}
	return client.New(cfg.API, token)
}

func newProClientWith(token string) *client.Client {
	return client.New(cfg.API, token)
}

// accountPath returns the account-scoped API prefix, e.g. "/api/accounts/uuid".
// Resolution priority:
//  1. --account flag (explicit override, accepts UUID or email address)
//  2. Local config (cfg.ActiveAccountID or cfg.ActiveMailbox)
func accountPath() (string, error) {
	// 1. Explicit --account flag
	if flagAccount != "" {
		return "/api/accounts/" + flagAccount, nil
	}

	// 2. Local config — prefer account ID, fall back to email address
	id := cfg.ActiveAccountID()
	if id != "" {
		return "/api/accounts/" + id, nil
	}
	if cfg.ActiveMailbox != "" {
		return "/api/accounts/" + cfg.ActiveMailbox, nil
	}
	return "", fmt.Errorf("no active mailbox — run 'mailtd create' or 'mailtd quick' first")
}

// shouldCheckUpdate returns false for commands where update checks are unnecessary.
func shouldCheckUpdate(cmd *cobra.Command) bool {
	if !term.IsTerminal(int(os.Stderr.Fd())) {
		return false
	}
	if os.Getenv("CI") != "" || os.Getenv("GITHUB_ACTIONS") != "" {
		return false
	}
	// Use full command path (e.g. "mailtd mcp") to avoid false matches on subcommands.
	path := cmd.CommandPath()
	return path != "mailtd mcp" && path != "mailtd completion"
}

// getExecutedCommand walks the cobra command tree to find what ran.
func getExecutedCommand() string {
	cmd, _, _ := rootCmd.Find(os.Args[1:])
	if cmd == nil || cmd == rootCmd {
		return ""
	}
	return cmd.Name()
}

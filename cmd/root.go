package cmd

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"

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

// resolveCreateAuth determines which token to use for account creation and
// whether PoW can be skipped. Priority: --token/MAILTD_TOKEN > cfg.ProToken > anonymous.
// Only a confirmed Pro token (tm_pro_ prefix) skips PoW.
// Returns (token, skipPoW, error).
func resolveCreateAuth() (string, bool, error) {
	if flagToken != "" {
		if strings.HasPrefix(flagToken, "tm_pro_") {
			return flagToken, true, nil
		}
		return "", false, fmt.Errorf("account creation requires a Pro token (tm_pro_...) or no --token flag (free with PoW).\nA mailbox JWT cannot be used to create new accounts.")
	}
	if cfg.ProToken != "" {
		return cfg.ProToken, true, nil
	}
	return "", false, nil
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
//  1. --account flag (explicit override)
//  2. --token / MAILTD_TOKEN → decode JWT to extract account ID from "sub" claim
//  3. Local config (cfg.ActiveAccountID)
func accountPath() (string, error) {
	// 1. Explicit --account flag
	if flagAccount != "" {
		return "/api/accounts/" + flagAccount, nil
	}

	// 2. Token override → decode JWT payload to get account ID
	if flagToken != "" {
		if id, err := accountIDFromJWT(flagToken); err == nil && id != "" {
			return "/api/accounts/" + id, nil
		}
		// Not a JWT (e.g. Pro API token) — fall through to config
	}

	// 3. Local config
	id := cfg.ActiveAccountID()
	if id == "" {
		if cfg.ActiveMailbox == "" {
			return "", fmt.Errorf("no active mailbox — run 'mailtd login' or 'mailtd create' first")
		}
		return "", fmt.Errorf("account ID missing — run 'mailtd login %s' to refresh", cfg.ActiveMailbox)
	}
	return "/api/accounts/" + id, nil
}

// accountIDFromJWT decodes a JWT payload (without signature verification) and
// extracts the "sub" claim which contains the account ID.
func accountIDFromJWT(token string) (string, error) {
	parts := strings.SplitN(token, ".", 3)
	if len(parts) != 3 {
		return "", fmt.Errorf("not a JWT")
	}
	// Base64url decode the payload (second segment)
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	var claims struct {
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return "", err
	}
	return claims.Sub, nil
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

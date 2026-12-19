package cmd

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/spf13/cobra"
)

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Manage API token authentication",
}

func init() {
	rootCmd.AddCommand(authCmd)

	authCmd.AddCommand(&cobra.Command{
		Use:   "login <api-token>",
		Short: "Authenticate with an API token (Free or Pro)",
		Long: `Save a personal API token from ` + tokenPage + ` for future sessions.
The CLI verifies the token and stores it in your local config in plain text.
Run 'mailtd auth logout' to remove the saved token. For one session, set
MAILTD_TOKEN in the environment and skip login.`,
		Example: `  mailtd auth login "$MAILTD_TOKEN"
  mailtd doctor`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token := strings.TrimSpace(args[0])
			if !strings.HasPrefix(token, "td_") {
				return fmt.Errorf("invalid token format: must start with td_")
			}
			c := mailboxClient(token)
			data, err := c.Request(cmd.Context(), "GET", "/user/me", nil)
			if err != nil {
				return fmt.Errorf("token verification failed: %w", err)
			}
			cfg.ProToken = token
			if err := cfg.Save(); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				Email      string `json:"email"`
				Status     string `json:"status"`
				Downgraded bool   `json:"downgraded"`
			}
			if err := json.Unmarshal(data, &resp); err == nil && resp.Email != "" {
				fmt.Printf("Logged in as %s (%s). Token saved.\n", color.Green(resp.Email), formatAccountPlanLabel(resp.Status, resp.Downgraded))
			} else {
				fmt.Println("Token saved.")
			}
			return nil
		},
	})

	authCmd.AddCommand(&cobra.Command{
		Use:   "logout",
		Short: "Remove saved API token",
		RunE: func(cmd *cobra.Command, args []string) error {
			if cfg.ProToken == "" {
				fmt.Println("No API token saved.")
				return nil
			}
			cfg.ProToken = ""
			if err := cfg.Save(); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}
			fmt.Println("API token removed.")
			return nil
		},
	})

	// Keep pro me under pro subcommand
	proCmd.AddCommand(&cobra.Command{
		Use:   "me",
		Short: "Show Pro account info",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			data, err := c.Request(cmd.Context(), "GET", "/user/me", nil)
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				ID     string `json:"id"`
				Email  string `json:"email"`
				Status string `json:"status"`
				Role   string `json:"role"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			fmt.Printf("Email:  %s\n", resp.Email)
			fmt.Printf("Status: %s\n", resp.Status)
			fmt.Printf("Role:   %s\n", resp.Role)
			return nil
		},
	})
}

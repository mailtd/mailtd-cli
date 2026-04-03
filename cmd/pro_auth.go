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
	Short: "Manage Pro API token authentication",
}

func init() {
	rootCmd.AddCommand(authCmd)

	authCmd.AddCommand(&cobra.Command{
		Use:   "login <api-token>",
		Short: "Authenticate with a Pro API token",
		Long: `Save a Pro API token for CLI usage.
Create a token at https://mail.td/pro/tokens, then run:
  mailtd auth login tm_pro_xxxxxxxx...`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			token := strings.TrimSpace(args[0])
			if !strings.HasPrefix(token, "tm_pro_") {
				return fmt.Errorf("invalid token format: must start with tm_pro_")
			}
			c := newProClientWith(token)
			data, err := c.Get("/api/user/me")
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
				Email  string `json:"email"`
				Status string `json:"status"`
			}
			if err := json.Unmarshal(data, &resp); err == nil && resp.Email != "" {
				fmt.Printf("Logged in as %s (%s). Token saved.\n", color.Green(resp.Email), resp.Status)
			} else {
				fmt.Println("Token saved.")
			}
			return nil
		},
	})

	authCmd.AddCommand(&cobra.Command{
		Use:   "logout",
		Short: "Remove saved Pro API token",
		RunE: func(cmd *cobra.Command, args []string) error {
			if cfg.ProToken == "" {
				fmt.Println("No Pro token saved.")
				return nil
			}
			cfg.ProToken = ""
			if err := cfg.Save(); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}
			fmt.Println("Pro token removed.")
			return nil
		},
	})

	// Keep pro me under pro subcommand
	proCmd.AddCommand(&cobra.Command{
		Use:   "me",
		Short: "Show Pro account info",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			data, err := c.Get("/api/user/me")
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

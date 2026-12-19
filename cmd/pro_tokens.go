package cmd

import (
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/spf13/cobra"
)

var proTokensCmd = &cobra.Command{
	Use:   "tokens",
	Short: "Manage API tokens",
}

func init() {
	proCmd.AddCommand(proTokensCmd)

	// list
	proTokensCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List API tokens",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			data, err := c.Request(cmd.Context(), "GET", "/user/tokens", nil)
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				Tokens []struct {
					ID         string  `json:"id"`
					Name       string  `json:"name"`
					LastUsedAt *string `json:"last_used_at"`
					CreatedAt  string  `json:"created_at"`
					RevokedAt  *string `json:"revoked_at"`
				} `json:"tokens"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			if len(resp.Tokens) == 0 {
				fmt.Println("No tokens.")
				return nil
			}
			for _, t := range resp.Tokens {
				status := "active"
				if t.RevokedAt != nil {
					status = "revoked"
				}
				fmt.Printf("  %s  %s  [%s]  created:%s\n", shortID(t.ID, 8), t.Name, status, t.CreatedAt)
			}
			return nil
		},
	})

	// create
	proTokensCmd.AddCommand(&cobra.Command{
		Use:   "create <name>",
		Short: "Create an API token",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			body := map[string]string{"name": args[0]}
			data, err := c.Request(cmd.Context(), "POST", "/user/tokens", body)
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				ID    string `json:"id"`
				Name  string `json:"name"`
				Token string `json:"token"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			fmt.Printf("Token created: %s\n", resp.Name)
			fmt.Printf("Secret: %s\n", resp.Token)
			fmt.Println("(Save this — it won't be shown again)")
			return nil
		},
	})

	// delete
	proTokensCmd.AddCommand(&cobra.Command{
		Use:   "delete <id>",
		Short: "Revoke an API token",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			if _, err := c.Request(cmd.Context(), "DELETE", "/user/tokens/"+url.PathEscape(args[0]), nil); err != nil {
				return err
			}
			fmt.Println("Token revoked.")
			return nil
		},
	})
}

package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/spf13/cobra"
)

func init() {
	var pwStdin bool
	cmd := &cobra.Command{
		Use:   "create <username-or-address> [password]",
		Short: "Create a new email address (omitting @domain auto-assigns one)",
		Long: `Create a new email address.

Omit @domain to automatically assign a system/Pro domain, or pass a full
address (e.g. alice@custom.com) for a Pro custom domain.

Examples:
  mailtd create alice               # custom username, auto-assigned domain
  mailtd create alice mypass        # custom username & password, auto-assigned domain
  mailtd create alice@custom.com pw # explicit Pro custom domain`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var positional string
			hasPositional := len(args) >= 2
			if hasPositional {
				positional = args[1]
			}
			password, generatedPw, err := readOptionalCreatePassword(hasPositional, positional, pwStdin)
			if err != nil {
				return err
			}

			token, err := resolveCreateAuth()
			if err != nil {
				return err
			}
			c := newCreateClientWith(token)

			address, err := resolveCreateAddress(c, args[0])
			if err != nil {
				return err
			}

			authKey := deriveAuthKey(address, password)
			body := map[string]any{"address": address, "auth_key": authKey}

			data, err := c.Post("/api/accounts", body)
			if err != nil {
				return err
			}

			var resp struct {
				ID      string `json:"id"`
				Address string `json:"address"`
				Token   string `json:"token"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}

			cfg.SetMailbox(resp.Address, resp.Token, resp.ID)
			if err := cfg.Save(); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}

			if flagJSON {
				if generatedPw {
					result := map[string]any{"password": password}
					if err := json.Unmarshal(data, &result); err == nil {
						if out, err := json.Marshal(result); err == nil {
							fmt.Println(string(out))
							return nil
						}
					}
				}
				fmt.Println(string(data))
				return nil
			}
			fmt.Printf("%s %s\n", color.Green("Created:"), resp.Address)
			if generatedPw {
				fmt.Printf("%s %s\n", color.Bold("Password:"), password)
			}
			fmt.Printf("ID:       %s\n", color.Dim(resp.ID))
			fmt.Println("Switched to this mailbox.")
			return nil
		},
	}
	cmd.Flags().BoolVar(&pwStdin, "password-stdin", false, "Read password from stdin")
	rootCmd.AddCommand(cmd)
}

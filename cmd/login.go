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
		Use:   "login <address> [password]",
		Short: "Sign in to an existing mailbox",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var positional string
			if len(args) >= 2 {
				positional = args[1]
			}
			password, err := readPassword(positional, pwStdin, "Password")
			if err != nil {
				return err
			}
			c := newClient()
			authKey := deriveAuthKey(args[0], password)
			body := map[string]string{"address": args[0], "auth_key": authKey}
			data, err := c.Post("/api/token", body)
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
				fmt.Println(string(data))
				return nil
			}
			fmt.Printf("%s %s\n", color.Green("Logged in:"), resp.Address)
			fmt.Println("Switched to this mailbox.")
			return nil
		},
	}
	cmd.Flags().BoolVar(&pwStdin, "password-stdin", false, "Read password from stdin")
	rootCmd.AddCommand(cmd)
}

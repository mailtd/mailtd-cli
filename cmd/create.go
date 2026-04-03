package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/mailtd/mailtd-cli/internal/pow"
	"github.com/spf13/cobra"
)

func init() {
	var pwStdin bool
	cmd := &cobra.Command{
		Use:   "create <address> [password]",
		Short: "Create a new email address",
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

			token, skipPoW, err := resolveCreateAuth()
			if err != nil {
				return err
			}
			c := newCreateClientWith(token)
			authKey := deriveAuthKey(args[0], password)
			body := map[string]any{"address": args[0], "auth_key": authKey}

			if !skipPoW {
				sol, err := solveChallenge(c)
				if err != nil {
					return err
				}
				body["pow"] = sol
			}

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
				fmt.Println(string(data))
				return nil
			}
			fmt.Printf("%s %s\n", color.Green("Created:"), resp.Address)
			fmt.Printf("ID:      %s\n", color.Dim(resp.ID))
			fmt.Println("Switched to this mailbox.")
			return nil
		},
	}
	cmd.Flags().BoolVar(&pwStdin, "password-stdin", false, "Read password from stdin")
	rootCmd.AddCommand(cmd)
}

// solveChallenge fetches a PoW challenge and solves it.
func solveChallenge(c interface{ Get(string) ([]byte, error) }) (*pow.Solution, error) {
	data, err := c.Get("/api/challenge")
	if err != nil {
		return nil, fmt.Errorf("getting PoW challenge: %w", err)
	}
	var ch pow.Challenge
	if err := json.Unmarshal(data, &ch); err != nil {
		return nil, fmt.Errorf("parsing challenge: %w", err)
	}
	fmt.Fprintf(os.Stderr, "Solving proof-of-work (difficulty %d)...", ch.Difficulty)
	nonce := pow.Solve(ch.Salt, ch.Difficulty)
	fmt.Fprintln(os.Stderr, " done.")
	return &pow.Solution{ID: ch.ID, Nonce: nonce}, nil
}

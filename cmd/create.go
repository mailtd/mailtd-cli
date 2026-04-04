package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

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

			// Normalize address for PoW — server verifies against lowercased form.
			powAddress := strings.ToLower(strings.TrimSpace(args[0]))

			if !skipPoW {
				sol := solveInlinePoW(powAddress, cachedDifficulty())
				body["pow"] = sol
			}

			data, err := c.Post("/api/accounts", body)
			if err != nil {
				return err
			}

			// Handle step-up retry.
			if !skipPoW {
				data, err = handleStepUp(c, body, data, powAddress)
				if err != nil {
					return err
				}
			}

			var resp struct {
				ID                      string `json:"id"`
				Address                 string `json:"address"`
				Token                   string `json:"token"`
				SuggestedNextDifficulty int    `json:"suggested_next_difficulty"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}

			cfg.SetMailbox(resp.Address, resp.Token, resp.ID)
			if resp.SuggestedNextDifficulty > 0 {
				cfg.PoWDifficulty = resp.SuggestedNextDifficulty
			}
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

// cachedDifficulty returns the PoW difficulty from config, falling back to BaseDifficulty.
func cachedDifficulty() int {
	if cfg.PoWDifficulty >= pow.BaseDifficulty {
		return cfg.PoWDifficulty
	}
	return pow.BaseDifficulty
}

// solveInlinePoW solves a stateless inline PoW for the given address.
func solveInlinePoW(address string, difficulty int) *pow.InlineSolution {
	fmt.Fprintf(os.Stderr, "Solving proof-of-work (difficulty %d)...", difficulty)
	sol := pow.SolveInline(address, difficulty)
	fmt.Fprintln(os.Stderr, " done.")
	return sol
}

// handleStepUp checks if the server responded with a step-up challenge and retries once.
func handleStepUp(c interface {
	Post(string, any) ([]byte, error)
}, body map[string]any, data []byte, address string) ([]byte, error) {
	var stepUp pow.StepUpChallenge
	if err := json.Unmarshal(data, &stepUp); err == nil && stepUp.Status == "retry" {
		sol := solveInlinePoW(address, stepUp.RequiredDifficulty)
		sol.Token = stepUp.Token
		body["pow"] = sol
		return c.Post("/api/accounts", body)
	}
	return data, nil
}

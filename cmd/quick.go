package cmd

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"

	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "quick",
		Short: "Create a random email address instantly",
		RunE: func(cmd *cobra.Command, args []string) error {
			token, skipPoW, err := resolveCreateAuth()
			if err != nil {
				return err
			}
			c := newCreateClientWith(token)

			// Get domains
			data, err := c.Get("/api/domains")
			if err != nil {
				return err
			}
			var domResp struct {
				Domains []struct {
					Domain  string `json:"domain"`
					Default bool   `json:"default"`
				} `json:"domains"`
			}
			if err := json.Unmarshal(data, &domResp); err != nil {
				return fmt.Errorf("parsing domains: %w", err)
			}
			if len(domResp.Domains) == 0 {
				return fmt.Errorf("no domains available")
			}

			// Pick default domain or first
			domain := domResp.Domains[0].Domain
			for _, d := range domResp.Domains {
				if d.Default {
					domain = d.Domain
					break
				}
			}

			// Generate random local part and password
			local, err := randomString(10)
			if err != nil {
				return fmt.Errorf("generating address: %w", err)
			}
			password, err := randomString(8)
			if err != nil {
				return fmt.Errorf("generating password: %w", err)
			}
			address := local + "@" + domain

			authKey := deriveAuthKey(address, password)
			body := map[string]any{"address": address, "auth_key": authKey}

			if !skipPoW {
				sol := solveInlinePoW(address, cachedDifficulty())
				body["pow"] = sol
			}

			data, err = c.Post("/api/accounts", body)
			if err != nil {
				return err
			}

			// Handle step-up retry.
			if !skipPoW {
				data, err = handleStepUp(c, body, data, address)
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
			fmt.Printf("%s  %s\n", color.Bold("Address:"), color.Green(resp.Address))
			fmt.Printf("%s %s\n", color.Bold("Password:"), password)
			fmt.Println("Switched to this mailbox.")
			return nil
		},
	})
}

func randomString(n int) (string, error) {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var sb strings.Builder
	for i := 0; i < n; i++ {
		idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		if err != nil {
			return "", err
		}
		sb.WriteByte(chars[idx.Int64()])
	}
	return sb.String(), nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

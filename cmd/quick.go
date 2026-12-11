package cmd

import (
	"crypto/rand"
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
			token, err := resolveCreateAuth()
			if err != nil {
				return err
			}
			c := newCreateClientWith(token)

			domain, err := drawSystemDomain(c)
			if err != nil {
				return err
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
				result := map[string]any{"password": password}
				if err := json.Unmarshal(data, &result); err == nil {
					if out, err := json.Marshal(result); err == nil {
						fmt.Println(string(out))
						return nil
					}
				}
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

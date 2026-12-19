package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "doctor",
		Short: "Check CLI health: API connectivity, token validity, config",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Println(color.Bold("Mail.td CLI Doctor"))
			fmt.Println()

			// 1. Config
			configDir, _ := os.UserConfigDir()
			configFile := filepath.Join(configDir, "mailtd", "config.json")
			if _, err := os.Stat(configFile); err == nil {
				fmt.Printf("  Config:     %s\n", configFile)
			} else {
				fmt.Printf("  Config:     %s\n", color.Yellow("not found (will be created on first login)"))
			}

			// 2. API connectivity
			fmt.Printf("  API:        %s\n", cfg.API)
			httpClient := &http.Client{Timeout: 10 * time.Second}
			resp, err := httpClient.Get(cfg.API + "/api/domains")
			if err != nil {
				fmt.Printf("  Connection: %s\n", color.Red(fmt.Sprintf("FAIL (%s)", err)))
			} else {
				resp.Body.Close()
				if resp.StatusCode == 200 {
					fmt.Printf("  Connection: %s\n", color.Green("OK"))
				} else {
					fmt.Printf("  Connection: %s\n", color.Red(fmt.Sprintf("FAIL (status %d)", resp.StatusCode)))
				}
			}

			// 3. Mailboxes
			fmt.Printf("  Mailboxes:  %d saved\n", len(cfg.Mailboxes))
			if cfg.ActiveMailbox != "" {
				fmt.Printf("  Active:     %s\n", color.Cyan(cfg.ActiveMailbox))
				ap, apErr := accountPath()
				if apErr != nil {
					fmt.Printf("  Status:     %s\n", color.Yellow(apErr.Error()))
				} else if data, err := activeMailboxClient().Request(cmd.Context(), "GET", ap, nil); err != nil {
					fmt.Printf("  Status:     %s\n", color.Red(fmt.Sprintf("INVALID (%s)", err)))
				} else {
					var me struct {
						Address string `json:"address"`
					}
					if err := json.Unmarshal(data, &me); err != nil {
						fmt.Printf("  Status:     %s\n", color.Red(fmt.Sprintf("bad response: %s", err)))
					} else {
						fmt.Printf("  Status:     %s\n", color.Green("OK"))
					}
				}
			} else {
				fmt.Printf("  Active:     %s\n", color.Yellow("none"))
			}

			// 4. API token
			if cfg.ProToken == "" {
				fmt.Printf("  API Token:  %s\n", color.Dim("not set"))
			} else {
				masked := cfg.ProToken
				if len(masked) > 14 {
					masked = masked[:10] + "..." + masked[len(masked)-4:]
				} else {
					masked = "***"
				}
				fmt.Printf("  API Token:  %s\n", masked)
				c := newProClient()
				data, err := c.Request(cmd.Context(), "GET", "/user/me", nil)
				if err != nil {
					fmt.Printf("  Account:    %s\n", color.Red(fmt.Sprintf("INVALID (%s)", err)))
				} else {
					var me struct {
						Email      string `json:"email"`
						Status     string `json:"status"`
						Downgraded bool   `json:"downgraded"`
					}
					if err := json.Unmarshal(data, &me); err != nil {
						fmt.Printf("  Account:    %s\n", color.Red(fmt.Sprintf("bad response: %s", err)))
					} else {
						label := formatAccountPlanLabel(me.Status, me.Downgraded)
						fmt.Printf("  Account:    %s %s\n", color.Green(me.Email), color.Dim("("+label+")"))
					}
				}
			}

			// 5. AI agents detection
			fmt.Println()
			fmt.Println(color.Bold("AI Agents:"))
			home, _ := os.UserHomeDir()
			agents := []struct {
				name string
				path string
			}{
				{"Claude Desktop", filepath.Join(home, "Library", "Application Support", "Claude")},
				{"Claude Code", filepath.Join(home, ".claude")},
				{"Cursor", filepath.Join(home, ".cursor")},
				{"VS Code MCP", filepath.Join(".", ".vscode", "mcp.json")},
			}
			found := false
			for _, a := range agents {
				if _, err := os.Stat(a.path); err == nil {
					fmt.Printf("  %s: %s\n", a.name, color.Green("detected"))
					found = true
				}
			}
			if !found {
				fmt.Printf("  %s\n", color.Dim("None detected"))
			}

			return nil
		},
	})
}

package cmd

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/spf13/cobra"
)

type domainEntry struct {
	ID      string `json:"id,omitempty"`
	Domain  string `json:"domain"`
	Default bool   `json:"default,omitempty"`
	ProOnly bool   `json:"pro_only,omitempty"`
	Custom  bool   `json:"custom,omitempty"`
}

// isAccountAPIToken reports whether tok looks like an account-level API token
// (td_... or legacy tm_pro_...) rather than a single-mailbox JWT.
func isAccountAPIToken(tok string) bool {
	return strings.HasPrefix(tok, "td_") || strings.HasPrefix(tok, "tm_pro_")
}

// formatAccountPlanLabel derives the effective human-readable plan label from
// /api/user/me fields. Note: backend users.plan defaults to "pro" for all
// accounts; effective Pro status is status == "active" && !downgraded.
func formatAccountPlanLabel(status string, downgraded bool) string {
	switch {
	case status == "active" && !downgraded:
		return "pro"
	case status == "suspended":
		return "suspended"
	case downgraded:
		return "free (downgraded)"
	default:
		return "free"
	}
}

// drawSystemDomain fetches a single assigned system/Pro domain from /api/domains.
// The caller should pass a client authenticated with the user's API token so Pro
// users receive their configured Pro-domain probability.
func drawSystemDomain(c *client.Client) (string, error) {
	data, err := c.Get("/api/domains")
	if err != nil {
		return "", err
	}
	var domResp struct {
		Domains []domainEntry `json:"domains"`
	}
	if err := json.Unmarshal(data, &domResp); err != nil {
		return "", fmt.Errorf("parsing domains: %w", err)
	}
	if len(domResp.Domains) == 0 {
		return "", fmt.Errorf("no domains available")
	}
	domain := domResp.Domains[0].Domain
	for _, d := range domResp.Domains {
		if d.Default {
			domain = d.Domain
			break
		}
	}
	return domain, nil
}

// resolveCreateAddress builds a full email address from either:
//   - a valid full address containing a single '@', or
//   - a bare local part (username), combined with a freshly drawn system/Pro
//     domain from /api/domains.
func resolveCreateAddress(c *client.Client, target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", fmt.Errorf("username or email address is required")
	}
	if strings.ContainsAny(target, " \t\r\n") {
		return "", fmt.Errorf("invalid username or address %q: whitespace not allowed", target)
	}

	if strings.Contains(target, "@") {
		if strings.Count(target, "@") != 1 {
			return "", fmt.Errorf("invalid email address %q", target)
		}
		local, dom, _ := strings.Cut(target, "@")
		if local == "" || dom == "" {
			return "", fmt.Errorf("invalid email address %q", target)
		}
		return target, nil
	}

	domain, err := drawSystemDomain(c)
	if err != nil {
		return "", err
	}
	return target + "@" + domain, nil
}

// fetchAvailableDomains returns the randomly drawn system/Pro domain plus any
// verified custom domains usable by an active (non-downgraded) Pro account.
// Accepts a pre-constructed *client.Client so MCP callers never read cfg.API
// outside cfgMu.
func fetchAvailableDomains(c *client.Client) ([]domainEntry, error) {
	data, err := c.Get("/api/domains")
	if err != nil {
		return nil, err
	}
	var sysResp struct {
		Domains []domainEntry `json:"domains"`
	}
	if err := json.Unmarshal(data, &sysResp); err != nil {
		return nil, fmt.Errorf("parsing domains: %w", err)
	}

	seen := make(map[string]bool, len(sysResp.Domains))
	out := make([]domainEntry, 0, len(sysResp.Domains))
	for _, d := range sysResp.Domains {
		key := strings.ToLower(d.Domain)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, d)
	}

	// Only active (non-downgraded) Pro accounts can create mailboxes on custom
	// domains. Check /api/user/me (ops-exempt) before /api/user/domains so Free
	// and downgraded former-Pro accounts do not see unusable custom domains,
	// and non-account tokens (mailbox JWTs) make zero extra requests.
	if isAccountAPIToken(c.Token) {
		if meData, meErr := c.Get("/api/user/me"); meErr == nil {
			var me struct {
				Status     string `json:"status"`
				Downgraded bool   `json:"downgraded"`
			}
			if json.Unmarshal(meData, &me) == nil && me.Status == "active" && !me.Downgraded {
				if uData, uErr := c.Get("/api/user/domains"); uErr == nil {
					var customResp struct {
						Domains []struct {
							ID           string `json:"id"`
							Domain       string `json:"domain"`
							VerifyStatus string `json:"verify_status"`
						} `json:"domains"`
					}
					if json.Unmarshal(uData, &customResp) == nil {
						for _, cd := range customResp.Domains {
							if cd.VerifyStatus != "verified" {
								continue
							}
							key := strings.ToLower(cd.Domain)
							if key == "" || seen[key] {
								continue
							}
							seen[key] = true
							out = append(out, domainEntry{
								ID:     cd.ID,
								Domain: cd.Domain,
								Custom: true,
							})
						}
					}
				}
			}
		}
	}

	return out, nil
}

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "domains",
		Short: "Show assigned system/Pro domain and verified custom domains",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.New(cfg.API, optionalAPIToken())
			domains, err := fetchAvailableDomains(c)
			if err != nil {
				return err
			}
			if flagJSON {
				out, err := json.Marshal(map[string]any{"domains": domains})
				if err != nil {
					return err
				}
				fmt.Println(string(out))
				return nil
			}
			if len(domains) == 0 {
				fmt.Println("No domains available.")
				return nil
			}
			for _, d := range domains {
				var tags []string
				if d.Custom {
					tags = append(tags, "custom")
				} else if d.ProOnly {
					tags = append(tags, "pro")
				}
				if d.Default {
					tags = append(tags, "default")
				}
				mark := ""
				if len(tags) > 0 {
					mark = " (" + strings.Join(tags, ", ") + ")"
				}
				fmt.Printf("  %s%s\n", d.Domain, mark)
			}
			return nil
		},
	})
}

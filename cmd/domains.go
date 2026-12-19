package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/spf13/cobra"
)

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

// drawSystemDomain selects the default system domain from /api/domains.
// The server filters the list by the caller's permissions.
func drawSystemDomain(ctx context.Context, c *client.Client) (string, error) {
	data, err := c.Request(ctx, "GET", "/domains", nil)
	if err != nil {
		return "", err
	}
	var domResp client.SystemDomainsResponse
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
	if domain == "" {
		return "", fmt.Errorf("missing system domain name")
	}
	return domain, nil
}

// resolveCreateAddress builds a full email address from either:
//   - a valid full address containing a single '@', or
//   - a bare local part (username), combined with a freshly drawn system/Pro
//     domain from /api/domains.
func resolveCreateAddress(ctx context.Context, c *client.Client, target string) (string, error) {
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

	domain, err := drawSystemDomain(ctx, c)
	if err != nil {
		return "", err
	}
	return target + "@" + domain, nil
}

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "domains",
		Short: "List all available system domains and your verified custom domains",
		Long: `List domains for personal mailboxes. With a personal API token, the list
includes the system domains your plan allows and your verified Pro domains.
Use 'mailtd ca domains list' for private testing domains.`,
		Example: `  mailtd domains
  mailtd domains --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			domains, err := newAPIClient(optionalAPIToken()).ListAvailableDomains(cmd.Context())
			if err != nil {
				return err
			}
			if flagJSON {
				return writeResult(cmd, client.SystemDomainsResponse{Domains: domains}, nil)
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

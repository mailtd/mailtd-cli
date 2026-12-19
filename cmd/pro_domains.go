package cmd

import (
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/spf13/cobra"
)

var proDomainsCmd = &cobra.Command{
	Use:   "domains",
	Short: "Manage custom domains",
}

func init() {
	proCmd.AddCommand(proDomainsCmd)

	// list
	proDomainsCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List custom domains",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			data, err := c.Request(cmd.Context(), "GET", "/user/domains", nil)
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				Domains []struct {
					ID           string `json:"id"`
					Domain       string `json:"domain"`
					VerifyStatus string `json:"verify_status"`
					MXConfigured bool   `json:"mx_configured"`
					CreatedAt    string `json:"created_at"`
				} `json:"domains"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			if len(resp.Domains) == 0 {
				fmt.Println("No custom domains.")
				return nil
			}
			for _, d := range resp.Domains {
				mx := ""
				if d.MXConfigured {
					mx = " MX:ok"
				}
				fmt.Printf("  %s  %s  [%s%s]\n", shortID(d.ID, 8), d.Domain, d.VerifyStatus, mx)
			}
			return nil
		},
	})

	// add
	proDomainsCmd.AddCommand(&cobra.Command{
		Use:   "add <domain>",
		Short: "Add a custom domain",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			body := map[string]string{"domain": args[0]}
			data, err := c.Request(cmd.Context(), "POST", "/user/domains", body)
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				ID          string `json:"id"`
				Domain      string `json:"domain"`
				VerifyToken string `json:"verify_token"`
				DNSRecords  []struct {
					Type     string `json:"type"`
					Host     string `json:"host"`
					Value    string `json:"value"`
					Priority *int   `json:"priority"`
				} `json:"dns_records"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			fmt.Printf("Domain added: %s\n\n", resp.Domain)
			fmt.Println("Configure these DNS records:")
			for _, r := range resp.DNSRecords {
				if r.Priority != nil {
					fmt.Printf("  %s  %s  %s  (priority: %d)\n", r.Type, r.Host, r.Value, *r.Priority)
				} else {
					fmt.Printf("  %s  %s  %s\n", r.Type, r.Host, r.Value)
				}
			}
			fmt.Printf("\nThen run: mailtd pro domains verify %s\n", resp.ID)
			return nil
		},
	})

	// verify
	proDomainsCmd.AddCommand(&cobra.Command{
		Use:   "verify <id>",
		Short: "Verify domain DNS configuration",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			data, err := c.Request(cmd.Context(), "POST", "/user/domains/"+url.PathEscape(args[0])+"/verify", nil)
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				VerifyStatus string `json:"verify_status"`
				TXTRecord    bool   `json:"txt_record"`
				MXRecord     bool   `json:"mx_record"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			fmt.Printf("Status: %s\n", resp.VerifyStatus)
			fmt.Printf("TXT:    %v\n", resp.TXTRecord)
			fmt.Printf("MX:     %v\n", resp.MXRecord)
			return nil
		},
	})

	// delete
	proDomainsCmd.AddCommand(&cobra.Command{
		Use:   "delete <id>",
		Short: "Delete a custom domain",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			if _, err := c.Request(cmd.Context(), "DELETE", "/user/domains/"+url.PathEscape(args[0]), nil); err != nil {
				return err
			}
			fmt.Println("Domain deleted.")
			return nil
		},
	})
}

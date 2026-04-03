package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "domains",
		Short: "List available domains",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newClient()
			data, err := c.Get("/api/domains")
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				Domains []struct {
					Domain  string `json:"domain"`
					Default bool   `json:"default"`
				} `json:"domains"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			for _, d := range resp.Domains {
				mark := ""
				if d.Default {
					mark = " (default)"
				}
				fmt.Printf("  %s%s\n", d.Domain, mark)
			}
			return nil
		},
	})
}

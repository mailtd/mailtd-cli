package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "wait",
		Short: "Wait for the next email to arrive",
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, err := dialWS(cfg.API, activeToken())
			if err != nil {
				return err
			}
			defer conn.Close()

			if !flagJSON {
				fmt.Println("Waiting for new email...")
			}

			_, msg, err := conn.ReadMessage()
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(msg))
				return nil
			}
			var email struct {
				ID      string `json:"id"`
				From    string `json:"from"`
				Subject string `json:"subject"`
				Address string `json:"address"`
			}
			if err := json.Unmarshal(msg, &email); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			fmt.Printf("New email received!\n")
			fmt.Printf("ID:      %s\n", email.ID)
			fmt.Printf("From:    %s\n", email.From)
			fmt.Printf("Subject: %s\n", email.Subject)
			fmt.Printf("\nUse 'mailtd read %s' to read the full message.\n", email.ID)
			return nil
		},
	})
}

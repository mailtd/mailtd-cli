package cmd

import (
	"encoding/json"
	"fmt"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "wait",
		Short: "Wait for the next email to arrive",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer cancel()

			target, err := pollerTargetFromConfig()
			if err != nil {
				return err
			}

			if !flagJSON {
				fmt.Println("Waiting for new email...")
			}

			msgCh, errCh := startPoller(ctx, target)

			select {
			case msg := <-msgCh:
				if flagJSON {
					data, _ := json.Marshal(msg)
					fmt.Println(string(data))
					return nil
				}
				fmt.Printf("New email received!\n")
				fmt.Printf("ID:      %s\n", msg.ID)
				fmt.Printf("From:    %s\n", msg.From)
				fmt.Printf("Subject: %s\n", msg.Subject)
				fmt.Printf("\nUse 'mailtd read %s' to read the full message.\n", msg.ID)
				return nil
			case err := <-errCh:
				return err
			case <-ctx.Done():
				return nil
			}
		},
	})
}

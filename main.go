package main

import (
	"errors"
	"os"

	"github.com/mailtd/mailtd-cli/cmd"
	"github.com/mailtd/mailtd-cli/internal/client"
)

func main() {
	if err := cmd.Execute(); err != nil {
		if errors.Is(err, client.ErrTimeout) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

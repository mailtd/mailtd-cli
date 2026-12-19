package main

import (
	"os"

	"github.com/mailtd/mailtd-cli/cmd"
)

func main() {
	os.Exit(cmd.ExitCode(cmd.Execute()))
}

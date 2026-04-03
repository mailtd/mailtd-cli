package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

func readPassword(positional string, fromStdin bool, prompt string) (string, error) {
	if positional != "" {
		return positional, nil
	}
	if fromStdin {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("reading password from stdin: %w", err)
		}
		pw := strings.TrimRight(string(b), "\n\r")
		if pw == "" {
			return "", fmt.Errorf("empty password from stdin")
		}
		return pw, nil
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		if prompt == "" {
			prompt = "Password"
		}
		fmt.Fprintf(os.Stderr, "%s: ", prompt)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", fmt.Errorf("reading password: %w", err)
		}
		if len(b) == 0 {
			return "", fmt.Errorf("empty password")
		}
		return string(b), nil
	}
	return "", fmt.Errorf("no password provided (use --password-stdin or run interactively)")
}

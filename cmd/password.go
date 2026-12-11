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

// readOptionalCreatePassword reads a password for mailbox creation while
// preserving interactive TTY prompts for existing users:
//   - explicit positional arg -> use it (rejects explicit empty "")
//   - --password-stdin -> read from stdin
//   - interactive TTY -> prompt "Password (leave empty for random): "; empty Enter auto-generates
//   - non-TTY without stdin flag -> auto-generate random password
func readOptionalCreatePassword(hasPositional bool, positional string, fromStdin bool) (string, bool, error) {
	if hasPositional {
		if positional == "" {
			return "", false, fmt.Errorf("password cannot be empty (omit the password argument to auto-generate one)")
		}
		return positional, false, nil
	}
	if fromStdin {
		pw, err := readPassword("", true, "Password")
		return pw, false, err
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, "Password (leave empty for random): ")
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", false, fmt.Errorf("reading password: %w", err)
		}
		if len(b) > 0 {
			return string(b), false, nil
		}
	}
	pw, err := randomString(8)
	if err != nil {
		return "", false, fmt.Errorf("generating password: %w", err)
	}
	return pw, true, nil
}

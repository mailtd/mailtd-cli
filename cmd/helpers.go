package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/term"
)

// deriveAuthKey computes Argon2id(password, salt=SHA256(address)).
// Parameters match the Web frontend: time=3, memory=16384 KiB, threads=1, keyLen=32.
func deriveAuthKey(address, password string) string {
	saltHash := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(address))))
	key := argon2.IDKey([]byte(password), saltHash[:], 3, 16384, 1, 32)
	return hex.EncodeToString(key)
}

func shortID(id string, n int) string {
	if len(id) <= n {
		return id
	}
	return id[:n]
}

func confirmAction(prompt string, yes bool) bool {
	if yes {
		return true
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return false
	}
	fmt.Fprintf(os.Stderr, "%s [y/N]: ", prompt)
	var answer string
	fmt.Fscanln(os.Stdin, &answer)
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
}

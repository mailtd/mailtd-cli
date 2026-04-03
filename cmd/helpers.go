package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/gorilla/websocket"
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

func activeToken() string {
	if flagToken != "" {
		return flagToken
	}
	return cfg.ActiveToken()
}

func dialWS(apiURL, token string) (*websocket.Conn, error) {
	u, err := url.Parse(apiURL)
	if err != nil {
		return nil, fmt.Errorf("invalid API URL: %w", err)
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "":
		u.Scheme = "ws"
	}
	u.Path = path.Join(u.Path, "api/ws")

	conn, _, err := websocket.DefaultDialer.Dial(u.String(), http.Header{})
	if err != nil {
		return nil, fmt.Errorf("websocket connect failed: %w", err)
	}

	// Authenticate
	auth := map[string]string{"type": "auth", "token": token}
	if err := conn.WriteJSON(auth); err != nil {
		conn.Close()
		return nil, err
	}

	// Read auth response
	var authResp map[string]string
	if err := conn.ReadJSON(&authResp); err != nil {
		conn.Close()
		return nil, err
	}
	if authResp["error"] != "" {
		conn.Close()
		return nil, fmt.Errorf("auth failed: %s", authResp["error"])
	}
	if authResp["type"] != "auth_ok" {
		conn.Close()
		return nil, fmt.Errorf("unexpected auth response: %v", authResp)
	}

	return conn, nil
}

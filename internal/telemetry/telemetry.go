package telemetry

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	posthogEndpoint = "https://us.i.posthog.com/capture/"
	posthogAPIKey   = "phc_xsAdhDUmDEryYk5kvV2mDvxoCyjQ66LKyNCEEjPoWpzj"
)

// Enabled returns true if telemetry is not disabled by environment variables.
func Enabled() bool {
	if os.Getenv("DO_NOT_TRACK") == "1" {
		return false
	}
	if os.Getenv("MAILTD_TELEMETRY_DISABLED") == "1" {
		return false
	}
	return true
}

func configDir() string {
	dir, _ := os.UserConfigDir()
	return filepath.Join(dir, "mailtd")
}

// ShowFirstRunNotice prints a one-time telemetry notice to stderr.
func ShowFirstRunNotice() {
	if !Enabled() {
		return
	}
	marker := filepath.Join(configDir(), "telemetry-notice-shown")
	if _, err := os.Stat(marker); err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "mailtd collects anonymous usage data to improve the CLI.")
	fmt.Fprintln(os.Stderr, "No personal data is collected. Disable with: export DO_NOT_TRACK=1")
	fmt.Fprintln(os.Stderr, "")
	os.MkdirAll(configDir(), 0700)
	os.WriteFile(marker, []byte("1"), 0600)
}

// anonymousID returns a persistent random UUID, creating one if needed.
func anonymousID() string {
	p := filepath.Join(configDir(), "telemetry-id")
	data, err := os.ReadFile(p)
	if err == nil && len(data) > 0 {
		return string(data)
	}
	id := generateUUID()
	os.MkdirAll(configDir(), 0700)
	os.WriteFile(p, []byte(id), 0600)
	return id
}

func generateUUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Event holds telemetry data for a single command invocation.
type Event struct {
	Command       string `json:"command"`
	Version       string `json:"version"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	InstallMethod string `json:"install_method"`
}

func buildPayload(e Event) ([]byte, error) {
	payload := map[string]any{
		"api_key":    posthogAPIKey,
		"event":      "cli.used",
		"distinct_id": anonymousID(),
		"properties": map[string]any{
			"command":        e.Command,
			"version":        e.Version,
			"$os":            e.OS,
			"arch":           e.Arch,
			"install_method": e.InstallMethod,
		},
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	}
	return json.Marshal(payload)
}

func send(body []byte) {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Post(posthogEndpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return
	}
	resp.Body.Close()
}

// Track sends an event in a fire-and-forget goroutine.
func Track(e Event) {
	if !Enabled() {
		return
	}
	body, err := buildPayload(e)
	if err != nil {
		return
	}
	go send(body)
}

// TrackSync is like Track but blocks until the request completes or times out.
// Used at program exit to ensure the event is sent before the process dies.
func TrackSync(e Event) {
	if !Enabled() {
		return
	}
	body, err := buildPayload(e)
	if err != nil {
		return
	}
	send(body)
}

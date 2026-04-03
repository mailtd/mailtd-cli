package update

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	checkInterval = 1 * time.Hour
	ghReleasesURL = "https://api.github.com/repos/mailtd/mailtd-cli/releases/latest"
)

type state struct {
	CheckedAt     time.Time `json:"checked_at"`
	LatestVersion string    `json:"latest_version"`
}

// Info holds version update information.
type Info struct {
	Current string
	Latest  string
}

func statePath() string {
	dir, _ := os.UserConfigDir()
	return filepath.Join(dir, "mailtd", "update-state.json")
}

// Check compares current version against the latest GitHub release.
// Returns non-nil Info only if a newer version is available.
// Caches the result for 1 hour. Returns nil on any error (never blocks the user).
func Check(currentVersion string) *Info {
	if currentVersion == "dev" {
		return nil
	}

	p := statePath()
	cached, err := readState(p)
	if err == nil && time.Since(cached.CheckedAt) < checkInterval {
		if isNewer(cached.LatestVersion, currentVersion) {
			return &Info{Current: currentVersion, Latest: cached.LatestVersion}
		}
		return nil
	}

	latest := fetchLatest()
	if latest == "" {
		return nil
	}

	writeState(p, &state{CheckedAt: time.Now(), LatestVersion: latest})

	if isNewer(latest, currentVersion) {
		return &Info{Current: currentVersion, Latest: latest}
	}
	return nil
}

// Notice returns the formatted update notice string.
func Notice(info *Info) string {
	_, upgradeCmd := DetectInstallMethod()
	return fmt.Sprintf(
		"A new version of mailtd is available: %s → %s\nUpdate with: %s",
		info.Current, info.Latest, upgradeCmd,
	)
}

func fetchLatest() string {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(ghReleasesURL)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ""
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if json.Unmarshal(body, &release) != nil {
		return ""
	}
	return strings.TrimPrefix(release.TagName, "v")
}

func readState(path string) (*state, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s state
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func writeState(path string, s *state) {
	os.MkdirAll(filepath.Dir(path), 0700)
	data, err := json.Marshal(s)
	if err != nil {
		return
	}
	os.WriteFile(path, data, 0600)
}

// isNewer returns true if latest > current using semver comparison.
func isNewer(latest, current string) bool {
	lp := parseSemver(latest)
	cp := parseSemver(current)
	if lp == nil || cp == nil {
		return false
	}
	for i := 0; i < 3; i++ {
		if lp[i] > cp[i] {
			return true
		}
		if lp[i] < cp[i] {
			return false
		}
	}
	return false
}

func parseSemver(v string) []int {
	v = strings.TrimPrefix(v, "v")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return nil
	}
	nums := make([]int, 3)
	for i, p := range parts {
		// Strip pre-release suffix (e.g., "1-beta")
		p = strings.SplitN(p, "-", 2)[0]
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		nums[i] = n
	}
	return nums
}

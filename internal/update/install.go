package update

import (
	"os"
	"path/filepath"
	"strings"
)

// DetectInstallMethod returns the install method name and the appropriate upgrade command.
func DetectInstallMethod() (method, upgradeCmd string) {
	exe, err := os.Executable()
	if err != nil {
		return "manual", "https://github.com/mailtd/mailtd-cli/releases/latest"
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		resolved = exe
	}

	// Homebrew
	if strings.Contains(resolved, "/Cellar/") ||
		strings.Contains(resolved, "/homebrew/") ||
		strings.Contains(resolved, "/linuxbrew/") {
		return "brew", "brew upgrade mailtd"
	}

	// go install
	gopath := os.Getenv("GOPATH")
	if gopath == "" {
		home, _ := os.UserHomeDir()
		gopath = filepath.Join(home, "go")
	}
	if strings.HasPrefix(resolved, filepath.Join(gopath, "bin")) {
		return "go", "go install github.com/mailtd/mailtd-cli@latest"
	}

	return "manual", "https://github.com/mailtd/mailtd-cli/releases/latest"
}

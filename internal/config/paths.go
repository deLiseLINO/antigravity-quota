package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func agqConfigDir() (string, error) {
	base := strings.TrimSpace(os.Getenv("AGQ_CONFIG_HOME"))
	if base == "" {
		base = strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	}

	if base == "" {
		userConfigDir, err := os.UserConfigDir()
		if err == nil && strings.TrimSpace(userConfigDir) != "" {
			base = userConfigDir
		}
	}

	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("failed to locate user config dir")
		}
		base = filepath.Join(home, ".config")
	}

	dir := filepath.Join(base, "antigravity-quota")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("failed to create config directory %s: %w", dir, err)
	}

	return dir, nil
}

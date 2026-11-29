package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const updateCheckInterval = 24 * time.Hour

// cachedUpdateCheckCmd asks GitHub for the latest release at most once a
// day. The answer is cached next to the config file, so most launches make
// no network call for it.
func cachedUpdateCheckCmd(currentVersion string) tea.Cmd {
	path := filepath.Join(filepath.Dir(ConfigPath()), "latest-release")
	if data, err := os.ReadFile(path); err == nil {
		checkedAt, latest, ok := strings.Cut(strings.TrimSpace(string(data)), " ")
		if seconds, err := strconv.ParseInt(checkedAt, 10, 64); ok && err == nil && time.Since(time.Unix(seconds, 0)) < updateCheckInterval {
			return func() tea.Msg {
				if newerReleaseAvailable(currentVersion, latest) {
					return releaseCheckMsg{Latest: latest}
				}
				return releaseCheckMsg{}
			}
		}
	}
	check := checkForUpdateCmd(currentVersion)
	return func() tea.Msg {
		msg := check()
		if release, ok := msg.(releaseCheckMsg); ok && release.Err == nil {
			latest := release.Latest
			if latest == "" {
				latest = normalizeReleaseVersion(currentVersion)
			}
			_ = os.MkdirAll(filepath.Dir(path), 0o700)
			_ = os.WriteFile(path, []byte(strconv.FormatInt(time.Now().Unix(), 10)+" "+latest+"\n"), 0o600)
		}
		return msg
	}
}

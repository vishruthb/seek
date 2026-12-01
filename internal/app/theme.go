package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
)

const fallbackResolvedTheme = "dark"

func resolveThemePreference(theme string) string {
	return resolveThemePreferenceWithDetector(theme, cachedPreferredTheme)
}

var (
	detectedThemeOnce sync.Once
	detectedTheme     string
	// Swapped in tests.
	themeDetector      = detectPreferredTheme
	quietThemeDetector = detectPreferredThemeQuietly
)

// primeThemeDetection runs the full detection, which asks the terminal for
// its background color and reads the reply from stdin. That blocks once
// Bubble Tea owns the terminal, so it must run before the program starts,
// and it only runs when the configured theme needs it.
func primeThemeDetection(theme string) {
	switch strings.TrimSpace(strings.ToLower(theme)) {
	case "", "auto":
		detectedThemeOnce.Do(func() { detectedTheme = themeDetector() })
	}
}

// cachedPreferredTheme is the detected theme, found once per process. If
// the terminal was not asked at startup it is never asked later: detection
// then uses only COLORFGBG and the system appearance.
func cachedPreferredTheme() string {
	detectedThemeOnce.Do(func() { detectedTheme = quietThemeDetector() })
	return detectedTheme
}

func resolveThemePreferenceWithDetector(theme string, detector func() string) string {
	normalized := strings.TrimSpace(strings.ToLower(theme))
	switch normalized {
	case "", "auto":
		if detector != nil {
			if detected := normalizeResolvedTheme(detector()); detected != "" {
				return detected
			}
		}
		return fallbackResolvedTheme
	default:
		if resolved := normalizeResolvedTheme(normalized); resolved != "" {
			return resolved
		}
		return fallbackResolvedTheme
	}
}

func normalizeResolvedTheme(theme string) string {
	switch strings.TrimSpace(strings.ToLower(theme)) {
	// pastel, dracula and tokyo-night are older names for the dark theme.
	case "dark", "pastel", "dracula", "tokyo-night":
		return "dark"
	case "light":
		return "light"
	default:
		return ""
	}
}

// detectPreferredTheme checks COLORFGBG, which costs nothing, then the
// terminal's background color, then (on macOS) the system appearance.
//
// It does not ask the terminal itself. Bubble Tea asks once, when the
// program loads, and Lip Gloss keeps the answer, so reading it here is
// free. Asking a second time cost a round trip on every start, and on a
// terminal that never replies it added a wait of five seconds.
func detectPreferredTheme() string {
	if theme := detectThemeFromColorFGBG(os.Getenv("COLORFGBG")); theme != "" {
		return theme
	}
	if stdoutIsTerminal() {
		if lipgloss.HasDarkBackground() {
			return fallbackResolvedTheme
		}
		return "light"
	}
	return detectPreferredThemeQuietly()
}

func stdoutIsTerminal() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// detectPreferredThemeQuietly never talks to the terminal, so it is safe
// while Bubble Tea is running.
func detectPreferredThemeQuietly() string {
	if theme := detectThemeFromColorFGBG(os.Getenv("COLORFGBG")); theme != "" {
		return theme
	}
	if runtime.GOOS == "darwin" {
		if theme := detectThemeFromMacOS(); theme != "" {
			return theme
		}
	}
	return ""
}

func detectThemeFromColorFGBG(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	fields := strings.FieldsFunc(value, func(r rune) bool {
		switch r {
		case ';', ',', ':', ' ', '\t':
			return true
		default:
			return false
		}
	})

	for i := len(fields) - 1; i >= 0; i-- {
		n, err := strconv.Atoi(fields[i])
		if err != nil {
			continue
		}
		if ansiColorLooksLight(n) {
			return "light"
		}
		return fallbackResolvedTheme
	}

	return ""
}

func ansiColorLooksLight(n int) bool {
	if n < 0 {
		return false
	}
	if n <= 6 || n == 8 {
		return false
	}
	return true
}

func detectThemeFromMacOS() string {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	out, err := exec.CommandContext(ctx, "defaults", "read", "-g", "AppleInterfaceStyle").Output()
	if err != nil {
		if ctx.Err() != nil {
			return ""
		}
		if errors.Is(err, exec.ErrNotFound) {
			return ""
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && strings.TrimSpace(string(exitErr.Stderr)) == "" {
			return "light"
		}
		return ""
	}

	if strings.EqualFold(strings.TrimSpace(string(out)), "dark") {
		return fallbackResolvedTheme
	}
	return "light"
}

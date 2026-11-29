package main

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
)

func CopyToClipboard(text string) error {
	cmd, err := clipboardCommand()
	if err != nil {
		return err
	}

	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		return err
	}

	if _, err := io.WriteString(in, text); err != nil {
		_ = in.Close()
		_ = cmd.Process.Kill()
		return err
	}

	if err := in.Close(); err != nil {
		return err
	}

	return cmd.Wait()
}

func clipboardCommand() (*exec.Cmd, error) {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("pbcopy"), nil
	case "linux":
		if path, err := exec.LookPath("wl-copy"); err == nil {
			return exec.Command(path), nil
		}
		if path, err := exec.LookPath("xclip"); err == nil {
			return exec.Command(path, "-selection", "clipboard"), nil
		}
		if path, err := exec.LookPath("xsel"); err == nil {
			return exec.Command(path, "--clipboard", "--input"), nil
		}
		return nil, errors.New("no clipboard tool found; install wl-copy, xclip, or xsel")
	case "windows":
		return exec.Command("clip"), nil
	default:
		return nil, fmt.Errorf("clipboard is not supported on %s", runtime.GOOS)
	}
}

func OpenBrowser(targetURL string, browser string) error {
	safeURL, err := validateExternalURL(targetURL)
	if err != nil {
		return err
	}

	if strings.TrimSpace(browser) != "" {
		parts, err := splitCommandLine(browser)
		if err != nil {
			return err
		}
		if len(parts) == 0 {
			return errors.New("browser command is empty")
		}
		args := append(parts[1:], safeURL)
		return exec.Command(parts[0], args...).Start()
	}

	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", safeURL).Start()
	case "linux":
		return exec.Command("xdg-open", safeURL).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", safeURL).Start()
	default:
		return fmt.Errorf("opening a browser is not supported on %s", runtime.GOOS)
	}
}

// splitCommandLine splits a browser command the way a POSIX shell would:
// single quotes keep everything literal, and inside double quotes a
// backslash only escapes " and \, so Windows paths survive.
func splitCommandLine(command string) ([]string, error) {
	var (
		args    []string
		current strings.Builder
		started bool
		quote   rune
		escaped bool
	)
	flush := func() {
		if started {
			args = append(args, current.String())
			current.Reset()
			started = false
		}
	}
	for _, r := range command {
		switch {
		case escaped:
			if quote == '"' && r != '"' && r != '\\' {
				current.WriteRune('\\')
			}
			current.WriteRune(r)
			escaped = false
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '\\':
			escaped, started = true, true
		case quote == '"':
			if r == '"' {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, started = r, true
		case r == ' ' || r == '\t' || r == '\n':
			flush()
		default:
			current.WriteRune(r)
			started = true
		}
	}
	if escaped {
		current.WriteRune('\\')
	}
	if quote != 0 {
		return nil, fmt.Errorf("browser command has an unterminated quote")
	}
	flush()
	return args, nil
}

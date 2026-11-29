// Regression tests for counterexamples found while checking invariants (see
// docs/INVARIANTS.md). Each failed before its fix.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// config.go / setup.go: renderConfigTOML omits history_enabled and
// history_db_path, so writeConfigFile + loadConfigFile turns history back on.
func TestCounterexampleConfigRoundTripHistoryFields(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := DefaultConfig()
	cfg.HistoryEnabled = false
	cfg.HistoryDBPath = "/custom/history.db"
	if err := writeConfigFile(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := loadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.HistoryEnabled != false || got.HistoryDBPath != "/custom/history.db" {
		t.Errorf("round trip: history_enabled=%v history_db_path=%q, want false %q", got.HistoryEnabled, got.HistoryDBPath, "/custom/history.db")
	}
}

// setup.go: renderConfigTOML quotes values with Go's %q, whose \x.., \a and \v
// escapes are not valid TOML, so the next loadConfigFile (and LoadConfig at
// startup) fails.
func TestCounterexampleConfigRoundTripControlCharacters(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, value := range []string{"\x01", "\x7f", "\a", "\v", "\x1b", "\xff"} {
		cfg := DefaultConfig()
		cfg.Browser = value
		if err := writeConfigFile(path, cfg); err != nil {
			continue // rejecting the value at write time is also acceptable
		}
		got, err := loadConfigFile(path)
		if err != nil || got.Browser != value {
			t.Errorf("browser %q: write succeeded but load returned %q, %v", value, got.Browser, err)
		}
	}
}

func clearSeekEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"TAVILY_API_KEY", "SEEK_OLLAMA_MODEL", "OLLAMA_HOST", "OPENAI_API_KEY", "OPENAI_BASE_URL",
		"SEEK_OPENAI_MODEL", "SEEK_FORMAT", "SEEK_THEME", "SEEK_HISTORY_DB_PATH", "SEEK_HISTORY_ENABLED",
	} {
		t.Setenv(name, "")
	}
}

func modelWithEnvSecrets(t *testing.T) (*model, []string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	clearSeekEnv(t)
	if err := writeConfigFile(ConfigPath(), DefaultConfig()); err != nil {
		t.Fatal(err)
	}
	secrets := []string{"tvly-FAKE-ENV-ONLY-0000", "sk-FAKE-ENV-ONLY-0000"}
	t.Setenv("TAVILY_API_KEY", secrets[0])
	t.Setenv("OPENAI_API_KEY", secrets[1])
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	m := NewModelWithOptions(cfg, "", &fakeSearchProvider{}, &fakeLLMProvider{name: "fake/model"}, ModelOptions{WorkingDir: t.TempDir()})
	m.width, m.height = 120, 40
	return m, secrets
}

func assertNoSecretsOnDisk(t *testing.T, secrets []string) {
	t.Helper()
	data, err := os.ReadFile(ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range secrets {
		if strings.Contains(string(data), secret) {
			t.Errorf("config file now contains the env-only secret %q", secret)
		}
	}
}

// /toggle used to save m.config, which has env overrides merged in.
func TestCounterexampleToggleThemePersistsEnvSecrets(t *testing.T) {
	m, secrets := modelWithEnvSecrets(t)
	_ = m.runSlashCommand("/toggle")
	assertNoSecretsOnDisk(t, secrets)
}

// /mode used to save m.config the same way.
func TestCounterexampleModeCommandPersistsEnvSecrets(t *testing.T) {
	m, secrets := modelWithEnvSecrets(t)
	_ = m.runSlashCommand("/mode learning")
	if m.config.OutputFormat != "learning" {
		t.Fatalf("/mode did not apply: %q", m.config.OutputFormat)
	}
	assertNoSecretsOnDisk(t, secrets)
}

// parseSlashInput agrees with the strings.Fields split that runSlashCommand
// uses.
func TestCounterexampleParseSlashInputMatchesFields(t *testing.T) {
	alphabet := []string{"/", "m", "M", " ", "\t", "\u00a0", "x"}
	var first string
	count := 0
	visited := enumerateStrings(alphabet, 5, func(raw string) bool {
		command, arg, slot := parseSlashInput(raw)
		if !slot {
			return true
		}
		fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(raw), "/"))
		ok := len(fields) > 0 && command == strings.ToLower(fields[0]) &&
			((arg == "" && len(fields) == 1) || (arg != "" && len(fields) == 2 && arg == fields[1]))
		if !ok {
			count++
			if first == "" {
				first = fmt.Sprintf("raw=%q -> command=%q arg=%q, but strings.Fields gives %q", raw, command, arg, fields)
			}
		}
		return true
	})
	if count > 0 {
		t.Errorf("parseSlashInput disagrees with strings.Fields on %d of %d inputs; first: %s", count, visited, first)
	}
	for raw, want := range map[string][2]string{
		"/ mode":     {"mode", ""},
		"/mode a\tb": {"mode", "a b"},
	} {
		command, arg, slot := parseSlashInput(raw)
		if want[1] == "a b" {
			if slot {
				t.Errorf("parseSlashInput(%q) = %q, %q, %v; want no argument slot", raw, command, arg, slot)
			}
			continue
		}
		if command != want[0] || arg != want[1] {
			t.Errorf("parseSlashInput(%q) = %q, %q, %v; want %q, %q", raw, command, arg, slot, want[0], want[1])
		}
	}
}

// A file name containing "]" cannot be written as @[path], so it is not
// offered as a suggestion.
func TestCounterexampleAttachmentSuggestionWithBracket(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a]b.txt", "ab.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := listLocalFiles(dir)
	if err != nil || !reflect.DeepEqual(files, []string{"ab.txt"}) {
		t.Fatalf("listLocalFiles = %q, %v", files, err)
	}
}

// Backslashes were escapes even inside quotes, which mangled Windows paths.
func TestCounterexampleSplitCommandLineBackslashInQuotes(t *testing.T) {
	cases := map[string][]string{
		`'a\b'`: {`a\b`},
		`"C:\Program Files\Chrome\chrome.exe" --new-window`: {`C:\Program Files\Chrome\chrome.exe`, "--new-window"},
	}
	for input, want := range cases {
		got, err := splitCommandLine(input)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("splitCommandLine(%s) = %q, %v; want %q", input, got, err, want)
		}
	}
}

// An empty quoted argument used to be dropped.
func TestCounterexampleSplitCommandLineEmptyQuotedArg(t *testing.T) {
	got, err := splitCommandLine(`prog ""`)
	if want := []string{"prog", ""}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("splitCommandLine(`prog \"\"`) = %q, %v; want %q", got, err, want)
	}
}

// --last-error runs the command stored in a temp file, so a file someone
// else could have written must be refused.
func TestLastErrorRefusesUntrustedCommandFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cmd.txt")
	if err := os.WriteFile(path, []byte("echo hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkPrivateFile(path); err != nil {
		t.Fatalf("own private file refused: %v", err)
	}
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := checkPrivateFile(path); err == nil {
		t.Fatalf("world-writable file accepted")
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(path, link); err == nil {
		if err := checkPrivateFile(link); err == nil {
			t.Fatalf("symlink accepted")
		}
	}
}

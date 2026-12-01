package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	projectctx "seek/internal/context"
	historypkg "seek/internal/history"
)

func TestRunWithArgsHistoryFlagOutputsTable(t *testing.T) {
	prepareHistoryConfig(t)
	store := mustCLIHistoryStore(t)
	if _, err := store.Save(&historypkg.SearchRecord{
		Query:        "tcp handshake",
		Response:     "SYN, SYN-ACK, ACK",
		ProjectDir:   "/workspace/project",
		ProjectStack: "go/chi",
		LLMBackend:   "fake/model",
		OutputFormat: "concise",
		TotalMs:      250,
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close store: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := runWithArgs([]string{"--history", "tcp"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d stderr=%q", code, stderr.String())
	}
	output := stdout.String()
	for _, want := range []string{"ID", "When", "Stack", "Query", "tcp handshake"} {
		if !strings.Contains(output, want) {
			t.Fatalf("expected output to contain %q, got %q", want, output)
		}
	}
}

func TestRunWithArgsRecentFlagOutputsMostRecentRows(t *testing.T) {
	prepareHistoryConfig(t)
	store := mustCLIHistoryStore(t)
	if _, err := store.Save(&historypkg.SearchRecord{Query: "older", Response: "older", ProjectDir: "/workspace/project", TotalMs: 100}); err != nil {
		t.Fatalf("Save older: %v", err)
	}
	if _, err := store.Save(&historypkg.SearchRecord{Query: "newer", Response: "newer", ProjectDir: "/workspace/project", TotalMs: 120}); err != nil {
		t.Fatalf("Save newer: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close store: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := runWithArgs([]string{"--recent", "1"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d stderr=%q", code, stderr.String())
	}
	output := stdout.String()
	if !strings.Contains(output, "newer") || strings.Contains(output, "older") {
		t.Fatalf("expected only the most recent row, got %q", output)
	}
}

func TestRunWithArgsStatsFlagOutputsAggregates(t *testing.T) {
	prepareHistoryConfig(t)
	store := mustCLIHistoryStore(t)
	for _, totalMs := range []int64{100, 200, 300} {
		if _, err := store.Save(&historypkg.SearchRecord{
			Query:      "stats",
			Response:   "stats",
			ProjectDir: "/workspace/project",
			TotalMs:    totalMs,
		}); err != nil {
			t.Fatalf("Save stats record: %v", err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close store: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := runWithArgs([]string{"--stats"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d stderr=%q", code, stderr.String())
	}
	output := stdout.String()
	for _, want := range []string{"Total searches: 3", "Unique projects: 1", "Avg latency: 200ms"} {
		if !strings.Contains(output, want) {
			t.Fatalf("expected stats output to contain %q, got %q", want, output)
		}
	}
}

func TestRunWithArgsClearHistoryDeletesSavedEntries(t *testing.T) {
	prepareHistoryConfig(t)
	store := mustCLIHistoryStore(t)
	if _, err := store.Save(&historypkg.SearchRecord{
		Query:      "wipe me",
		Response:   "response",
		ProjectDir: "/workspace/project",
		TotalMs:    100,
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close store: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := runWithArgs([]string{"--clear-history"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Cleared 1 history entry.") {
		t.Fatalf("expected clear-history output, got %q", stdout.String())
	}

	store = mustCLIHistoryStore(t)
	defer store.Close()
	records, err := store.Recent(10, "")
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("expected empty history after clear, got %#v", records)
	}
}

func TestRunWithArgsRejectsUnknownBackendOverride(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runWithArgs([]string{"--backend", "fake", "test"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("expected exit code 2, got %d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), `unknown backend "fake"`) {
		t.Fatalf("expected backend validation error, got %q", stderr.String())
	}
}

func TestRunWithArgsUpdateInvokesUpdater(t *testing.T) {
	origLookup := latestReleaseLookup
	origExecutor := selfUpdateExecutor
	t.Cleanup(func() {
		latestReleaseLookup = origLookup
		selfUpdateExecutor = origExecutor
	})

	current := normalizeReleaseVersion(version)
	if current == "" {
		t.Fatalf("expected current version to normalize, got %q", version)
	}
	latest := nextPatchTag(t, current)

	latestReleaseLookup = func(ctx context.Context) (string, error) {
		return latest, nil
	}
	var called bool
	selfUpdateExecutor = func(ctx context.Context, targetVersion string, stdout, stderr io.Writer) error {
		called = true
		if targetVersion != latest {
			t.Fatalf("expected update target %s, got %q", latest, targetVersion)
		}
		_, _ = stdout.Write([]byte("updated\n"))
		return nil
	}

	var stdout, stderr bytes.Buffer
	code := runWithArgs([]string{"--update"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !called {
		t.Fatalf("expected self update executor to be called")
	}
	if !strings.Contains(stdout.String(), "Updating seek "+current+" -> "+latest) {
		t.Fatalf("expected update message, got %q", stdout.String())
	}
}

func nextPatchTag(t *testing.T, current string) string {
	t.Helper()
	parsed, ok := parseSemanticVersion(current)
	if !ok {
		t.Fatalf("expected semantic version, got %q", current)
	}
	return "v" + strconv.Itoa(parsed.Major) + "." + strconv.Itoa(parsed.Minor) + "." + strconv.Itoa(parsed.Patch+1)
}

func TestRunWithArgsRejectsMixedUpdateFlags(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runWithArgs([]string{"--update", "--version"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("expected exit code 2, got %d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "--update cannot be combined") {
		t.Fatalf("expected mixed update flag error, got %q", stderr.String())
	}
}

func TestResolveSessionProjectContextUsesSavedProjectDir(t *testing.T) {
	cwd := t.TempDir()
	projectDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projectDir, "go.mod"), []byte("module example.com/test\nrequire github.com/go-chi/chi/v5 v5.0.0\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}

	workingDir, ctx := resolveSessionProjectContext(cwd, &historypkg.SearchRecord{
		ProjectDir:   projectDir,
		ProjectStack: "go/chi",
	})
	if workingDir != filepath.Clean(projectDir) {
		t.Fatalf("expected working dir %q, got %q", projectDir, workingDir)
	}
	if ctx == nil || ctx.Language != "go" || ctx.Framework != "chi" {
		t.Fatalf("expected detected context from saved project dir, got %#v", ctx)
	}
}

func TestResolveSessionProjectContextFallsBackToSavedStack(t *testing.T) {
	cwd := t.TempDir()
	projectDir := filepath.Join(t.TempDir(), "missing-project")

	workingDir, ctx := resolveSessionProjectContext(cwd, &historypkg.SearchRecord{
		ProjectDir:   projectDir,
		ProjectStack: "rust/axum",
	})
	if workingDir != filepath.Clean(projectDir) {
		t.Fatalf("expected working dir %q, got %q", projectDir, workingDir)
	}
	if ctx == nil || ctx.Language != "rust" || ctx.Framework != "axum" || ctx.RootDir != filepath.Clean(projectDir) {
		t.Fatalf("expected fallback context from saved stack, got %#v", ctx)
	}
}

func TestResolveSessionProjectContextDefaultsToCurrentDir(t *testing.T) {
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "go.mod"), []byte("module example.com/local\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}

	workingDir, ctx := resolveSessionProjectContext(cwd, nil)
	if workingDir != filepath.Clean(cwd) {
		t.Fatalf("expected cwd %q, got %q", cwd, workingDir)
	}
	if ctx == nil || ctx.Language != projectctx.DetectContext(cwd).Language {
		t.Fatalf("expected cwd-derived context, got %#v", ctx)
	}
}

func TestParseResumeArgs(t *testing.T) {
	id, remaining, err := parseResumeArgs(nil)
	if err != nil || id != 0 || len(remaining) != 0 {
		t.Fatalf("expected empty resume args, got id=%d remaining=%v err=%v", id, remaining, err)
	}

	id, remaining, err = parseResumeArgs([]string{"42"})
	if err != nil || id != 42 || len(remaining) != 0 {
		t.Fatalf("expected id 42, got id=%d remaining=%v err=%v", id, remaining, err)
	}

	if _, _, err := parseResumeArgs([]string{"not-an-id"}); err == nil {
		t.Fatalf("expected invalid resume id error")
	}
}

func TestLoadResumeRecordsUsesSpecificThreadAndCandidatesListLeaves(t *testing.T) {
	store, err := historypkg.NewHistoryStore(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatalf("NewHistoryStore: %v", err)
	}
	defer store.Close()

	rootID, err := store.Save(&historypkg.SearchRecord{
		Query:      "root",
		Response:   "root response",
		ProjectDir: "/workspace/project",
	})
	if err != nil {
		t.Fatalf("Save root: %v", err)
	}
	childID, err := store.Save(&historypkg.SearchRecord{
		Query:      "child",
		Response:   "child response",
		ProjectDir: "/workspace/project",
		IsFollowUp: true,
		ParentID:   &rootID,
	})
	if err != nil {
		t.Fatalf("Save child: %v", err)
	}

	records, err := loadResumeRecords(store, childID)
	if err != nil {
		t.Fatalf("loadResumeRecords specific: %v", err)
	}
	if len(records) != 2 || records[0].ID != rootID || records[1].ID != childID {
		t.Fatalf("expected specific thread, got %#v", records)
	}

	records, err = loadResumeCandidates(store, "/workspace/project")
	if err != nil {
		t.Fatalf("loadResumeCandidates: %v", err)
	}
	if len(records) != 1 || records[0].ID != childID {
		t.Fatalf("expected leaf candidate, got %#v", records)
	}
}

func prepareHistoryConfig(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	configDir := filepath.Join(home, ".config", "seek")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.toml"), []byte("history_enabled = true\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func mustCLIHistoryStore(t *testing.T) *historypkg.HistoryStore {
	t.Helper()
	store, err := historypkg.NewHistoryStore(DefaultHistoryDBPath())
	if err != nil {
		t.Fatalf("NewHistoryStore: %v", err)
	}
	return store
}

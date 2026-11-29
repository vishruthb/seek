package landing

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
)

var sampleSentenceRE = regexp.MustCompile(`\{ text: "((?:[^"\\]|\\.)*)"`)

// The landing page shows a sample answer whose excerpts claim to be verbatim
// from this project's README. Keep that claim true.
func TestSampleExcerptsAreVerbatimFromREADME(t *testing.T) {
	sample, err := FS.ReadFile("sample.js")
	if err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	matches := sampleSentenceRE.FindAllStringSubmatch(string(sample), -1)
	if len(matches) < 3 {
		t.Fatalf("expected the sample to quote several sentences, found %d", len(matches))
	}
	for _, match := range matches {
		if !strings.Contains(string(readme), match[1]) {
			t.Errorf("sample excerpt is not in README.md verbatim: %q", match[1])
		}
	}
}

func TestSiteFilesAreEmbedded(t *testing.T) {
	for _, name := range []string{"index.html", "styles.css", "app.js", "sample.js", "favicon.svg", "install.sh", "fonts/nunito.woff2", "fonts/OFL.txt"} {
		info, err := fs.Stat(FS, name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if info.Size() == 0 {
			t.Errorf("%s is empty", name)
		}
	}
}

// The page must work from a sub-path (GitHub Pages) and offline, so it may
// not reference absolute paths or load anything from another host.
func TestIndexUsesOnlyRelativeLocalAssets(t *testing.T) {
	index, err := FS.ReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	assetRE := regexp.MustCompile(`(?:src|href)="([^"]+)"`)
	for _, match := range assetRE.FindAllStringSubmatch(string(index), -1) {
		ref := match[1]
		isLink := strings.HasPrefix(ref, "https://github.com/") || strings.HasPrefix(ref, "http://127.0.0.1:7335") || strings.HasPrefix(ref, "#")
		if isLink {
			continue
		}
		if strings.Contains(ref, "://") || strings.HasPrefix(ref, "/") {
			t.Errorf("index.html references a non-relative asset: %s", ref)
		}
	}
}

// install.sh is served from the site and also lives at the repository root.
func TestInstallScriptMatchesRepositoryRoot(t *testing.T) {
	served, err := FS.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.ReadFile("../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	if string(served) != string(root) {
		t.Fatal("landing/install.sh differs from install.sh; copy the root script over it")
	}
}

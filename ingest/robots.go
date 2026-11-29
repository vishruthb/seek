package ingest

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"
)

const robotsTTL = time.Hour

type robotsCache struct {
	mu      sync.Mutex
	entries map[string]*robotsEntry
}

type robotsEntry struct {
	rules   []robotsRule
	denyAll bool
	fetched time.Time
}

type robotsRule struct {
	allow   bool
	pattern string
}

func (f *Fetcher) robotsAllow(ctx context.Context, u *url.URL) bool {
	key := u.Scheme + "://" + u.Host

	f.robots.mu.Lock()
	if f.robots.entries == nil {
		f.robots.entries = map[string]*robotsEntry{}
	}
	entry := f.robots.entries[key]
	f.robots.mu.Unlock()

	if entry == nil || time.Since(entry.fetched) > robotsTTL {
		entry = f.fetchRobots(ctx, key)
		f.robots.mu.Lock()
		f.robots.entries[key] = entry
		f.robots.mu.Unlock()
	}
	if entry.denyAll {
		return false
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	return robotsPathAllowed(entry.rules, path)
}

func (f *Fetcher) fetchRobots(ctx context.Context, base string) *robotsEntry {
	entry := &robotsEntry{fetched: time.Now()}
	u, err := url.Parse(base + "/robots.txt")
	if err != nil {
		return entry
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	page, err := f.get(ctx, u, "text/plain,*/*;q=0.5", 512<<10)
	if err != nil {
		// Missing robots.txt means no restrictions; a failing server means
		// we should stay away until it recovers.
		var status *StatusError
		if errors.As(err, &status) && status.Code >= 500 {
			entry.denyAll = true
		}
		return entry
	}
	entry.rules = parseRobots(page.Body, f.UserAgent)
	return entry
}

// parseRobots returns the rules of the group that best matches the agent,
// falling back to the wildcard group.
func parseRobots(body []byte, userAgent string) []robotsRule {
	product := strings.ToLower(userAgent)
	if idx := strings.IndexAny(product, "/ "); idx >= 0 {
		product = product[:idx]
	}

	var (
		specific, wildcard []robotsRule
		agents             []string
		inRules            bool
	)
	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)

		switch key {
		case "user-agent":
			if inRules {
				agents = nil
				inRules = false
			}
			agents = append(agents, strings.ToLower(value))
		case "allow", "disallow":
			inRules = true
			if value == "" {
				continue
			}
			rule := robotsRule{allow: key == "allow", pattern: value}
			for _, agent := range agents {
				switch {
				case agent == "*":
					wildcard = append(wildcard, rule)
				case agent != "" && strings.Contains(product, agent):
					specific = append(specific, rule)
				}
			}
		}
	}
	if len(specific) > 0 {
		return specific
	}
	return wildcard
}

func robotsPathAllowed(rules []robotsRule, path string) bool {
	best := -1
	allowed := true
	for _, rule := range rules {
		if !robotsMatch(rule.pattern, path) {
			continue
		}
		length := len(rule.pattern)
		if length > best || (length == best && rule.allow) {
			best = length
			allowed = rule.allow
		}
	}
	return allowed
}

// robotsMatch implements the two robots.txt wildcards: '*' for any run of
// characters and a trailing '$' for end of path.
func robotsMatch(pattern, path string) bool {
	anchored := strings.HasSuffix(pattern, "$")
	if anchored {
		pattern = strings.TrimSuffix(pattern, "$")
	}
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(path, parts[0]) {
		return false
	}
	rest := path[len(parts[0]):]
	for idx, part := range parts[1:] {
		last := idx == len(parts)-2
		if part == "" {
			if last {
				return true
			}
			continue
		}
		if last && anchored {
			return strings.HasSuffix(rest, part)
		}
		pos := strings.Index(rest, part)
		if pos < 0 {
			return false
		}
		rest = rest[pos+len(part):]
	}
	if anchored {
		return rest == ""
	}
	return true
}

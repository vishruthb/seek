package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	llmpkg "seek/internal/llm"
)

// sessionUsage adds up what the providers reported during this session.
type sessionUsage struct {
	Answers      int
	InputTokens  int64
	OutputTokens int64
	Cost         float64
	HasTokens    bool
	HasCost      bool
	// Limits are from the most recent response, including a failed one.
	Limits []llmpkg.RateLimit
}

type usageLoadedMsg struct {
	Facts []llmpkg.Fact
	Err   error
}

// recordUsage reads the active provider's report after a request ends.
// answered is false when the request failed, which still updates the limits.
func (m *model) recordUsage(answered bool) {
	reporter, ok := m.llmProvider.(llmpkg.UsageReporter)
	if !ok {
		if answered {
			m.spend.Answers++
		}
		return
	}
	report := reporter.LastUsage()
	m.spend.Limits = report.Limits
	if !answered {
		return
	}
	m.spend.Answers++
	if report.HasUsage {
		m.spend.HasTokens = true
		m.spend.InputTokens += report.Usage.InputTokens
		m.spend.OutputTokens += report.Usage.OutputTokens
		if report.Usage.HasCost {
			m.spend.HasCost = true
			m.spend.Cost += report.Usage.Cost
		}
	}
}

// cmdUsage shows what the active provider reports: tokens and cost for this
// session, rate limits, and the account's quota where there is an endpoint
// for it.
func (m *model) cmdUsage(args []string) tea.Cmd {
	reporter, ok := m.llmProvider.(llmpkg.AccountReporter)
	if !ok {
		return m.showOverlay(m.usageMarkdown(nil, nil))
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		facts, err := reporter.Account(ctx)
		return usageLoadedMsg{Facts: facts, Err: err}
	}
}

func (m *model) usageMarkdown(facts []llmpkg.Fact, accountErr error) string {
	settings := m.config.resolveModel()
	label := fallbackString(settings.Label, fallbackString(settings.Provider, "This provider"))
	var b strings.Builder
	b.WriteString("## Usage\n\n")
	fmt.Fprintf(&b, "%s, %s\n\n", label, fallbackString(settings.Model, "no model set"))

	b.WriteString("### This session\n\n")
	usage := m.spend
	switch {
	case usage.Answers == 0:
		b.WriteString("No answers yet.\n")
	default:
		fmt.Fprintf(&b, "- Answers: %d\n", usage.Answers)
		if usage.HasTokens {
			fmt.Fprintf(&b, "- Tokens: %s in, %s out\n", groupDigits(usage.InputTokens), groupDigits(usage.OutputTokens))
		} else {
			fmt.Fprintf(&b, "- Tokens: %s did not report them\n", label)
		}
		if usage.HasCost {
			fmt.Fprintf(&b, "- Cost: %s\n", formatCost(usage.Cost))
		}
	}

	if len(usage.Limits) > 0 {
		b.WriteString("\n### Rate limits\n\n")
		for _, limit := range usage.Limits {
			fmt.Fprintf(&b, "- %s\n", rateLimitLine(limit))
		}
	}

	switch {
	case accountErr != nil:
		fmt.Fprintf(&b, "\n### Account\n\nCould not load it. %s\n", friendlyError(accountErr, m.config))
	case len(facts) > 0:
		b.WriteString("\n### Account\n\n")
		for _, fact := range facts {
			fmt.Fprintf(&b, "- %s: %s\n", fact.Label, fact.Value)
		}
	case settings.Local:
		b.WriteString("\nLocal models have no quota or account.\n")
	case len(usage.Limits) == 0:
		fmt.Fprintf(&b, "\n%s has reported no rate limits or account details.\n", label)
	}
	return b.String()
}

func rateLimitLine(limit llmpkg.RateLimit) string {
	name := strings.ToUpper(limit.Name[:1]) + limit.Name[1:]
	var text string
	switch {
	case limit.HasRemaining && limit.HasLimit:
		text = fmt.Sprintf("%s: %s of %s left", name, groupDigits(limit.Remaining), groupDigits(limit.Limit))
	case limit.HasRemaining:
		text = fmt.Sprintf("%s: %s left", name, groupDigits(limit.Remaining))
	default:
		text = fmt.Sprintf("%s: limit %s", name, groupDigits(limit.Limit))
	}
	if limit.Reset > 0 {
		text += ", resets in " + roundWait(limit.Reset).String()
	}
	return text
}

func roundWait(wait time.Duration) time.Duration {
	if wait >= time.Minute {
		return wait.Round(time.Minute)
	}
	return wait.Round(time.Second)
}

// formatCost shows small amounts with enough digits to be non-zero.
func formatCost(cost float64) string {
	switch {
	case cost == 0:
		return "$0"
	case cost < 0.01:
		return "$" + strconv.FormatFloat(cost, 'f', 4, 64)
	default:
		return "$" + strconv.FormatFloat(cost, 'f', 2, 64)
	}
}

func groupDigits(n int64) string {
	digits := strconv.FormatInt(n, 10)
	sign := ""
	if n < 0 {
		sign, digits = "-", digits[1:]
	}
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return sign + digits
}

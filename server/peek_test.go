package server

import (
	"net/http"
	"strings"
	"testing"
)

// fast=1 is the as-you-type lookup the page calls on every keystroke.
func TestSearchFastLookup(t *testing.T) {
	f := newFixture(t)
	resp := f.do(t, "GET", "/api/search?fast=1&q="+strings.ReplaceAll(question, " ", "+"), "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body := decode(t, resp)
	passages, _ := body["passages"].([]any)
	if len(passages) == 0 || len(passages) > 4 || body["answer"] != nil {
		t.Fatalf("fast search result = %v", body)
	}

	empty := decode(t, f.do(t, "GET", "/api/search?fast=1&q=sourdough+hydration", "", nil))
	if list, ok := empty["passages"].([]any); !ok || len(list) != 0 {
		t.Errorf("no matches should be an empty list, got %v", empty["passages"])
	}
	expectError(t, f.do(t, "GET", "/api/search?fast=1", "", nil), http.StatusBadRequest, "missing q")
}

// The ask stream delivers the evidence on the compose stage, ahead of the
// answer, so the page has something to show while the model works.
func TestAskStreamCarriesPassagesBeforeResult(t *testing.T) {
	f := newFixture(t)
	resp := f.do(t, "POST", "/api/ask", `{"question":"`+question+`","web":"never"}`, map[string]string{"Content-Type": "application/json"})
	events := lines(t, resp)
	sawPassages := -1
	sawResult := -1
	for idx, event := range events {
		if list, ok := event["passages"].([]any); ok && len(list) > 0 && event["type"] == "stage" {
			sawPassages = idx
		}
		if event["type"] == "result" {
			sawResult = idx
		}
	}
	if sawPassages < 0 || sawResult < 0 || sawPassages > sawResult {
		t.Fatalf("passages at %d, result at %d in %d events", sawPassages, sawResult, len(events))
	}
}

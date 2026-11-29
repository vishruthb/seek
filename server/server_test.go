package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"seek/corpus"
	"seek/engine"
	"seek/ingest"
	"seek/llm"
)

// fakeLLM plays the editor and the verifier.
type fakeLLM struct {
	editorErr error
}

func (f *fakeLLM) Name() string { return "fake/model" }

func (f *fakeLLM) StreamChat(_ context.Context, messages []llm.Message, _ llm.StreamCallback) (string, error) {
	system := messages[0].Content
	switch {
	case strings.Contains(system, "fact-checking editor"):
		return `{"blocks":[],"answers_question":"yes","gap":""}`, nil
	case strings.Contains(system, "You are an editor"):
		if f.editorErr != nil {
			return "", f.editorErr
		}
		return `{"blocks":[{"type":"quote","sentences":["P1.S1"]},{"type":"quote","sentences":["P2.S1"]}],"gap":""}`, nil
	}
	return "", errors.New("unexpected prompt")
}

type fixture struct {
	srv    *Server
	http   *httptest.Server
	store  *corpus.Store
	model  *fakeLLM
	origin string // the server's own origin
}

const question = "What breaks when a small team adopts microservices?"

func newFixture(t *testing.T, allowedOrigins ...string) *fixture {
	t.Helper()
	store, err := corpus.Open(filepath.Join(t.TempDir(), "corpus.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	sourceID, err := store.EnsureSource(corpus.SourcePage, "https://example.com/leaving", "Leaving microservices")
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range []corpus.NewDocument{
		{URL: "https://example.com/leaving", Title: "Leaving microservices", Author: "Ada", Passages: []corpus.NewPassage{
			{Text: "We adopted microservices with a small team of five engineers, mostly because the conference talks made it sound like the obvious way to build software.", ParentOrdinal: -1},
			{Text: "What breaks first is the deploy: every release needed coordination across twelve repositories, and the small team could not keep up with the work.", ParentOrdinal: -1},
		}},
		{URL: "https://example.org/thread", Kind: corpus.DocThread, Title: "Microservices for small teams?", Passages: []corpus.NewPassage{
			{Text: "For a small team microservices mostly add operational overhead, in my experience, because nobody has the time to run the platform they depend on.", Kind: corpus.KindComment, Group: 1, ParentOrdinal: -1, Author: "alice"},
		}},
	} {
		if _, err := store.UpsertDocument(sourceID, doc); err != nil {
			t.Fatal(err)
		}
	}

	model := &fakeLLM{}
	local := ingest.NewFetcher("seek/test")
	local.AllowPrivate = true
	local.RespectRobots = false
	public := ingest.NewFetcher("seek/test")
	public.RespectRobots = false

	srv := New(Options{
		Engine:         &engine.Engine{Store: store, LLM: model, Config: engine.Config{Web: engine.WebNever, Verify: true}},
		Pull:           &ingest.Ingester{Store: store, Fetcher: local},
		PullPublic:     &ingest.Ingester{Store: store, Fetcher: public},
		Version:        "v9.9.9-test",
		AllowedOrigins: allowedOrigins,
		Static: fstest.MapFS{
			"index.html":  {Data: []byte("<!doctype html><title>seek</title>")},
			"app.js":      {Data: []byte("console.log('seek')")},
			"site.go":     {Data: []byte("package landing")},
			"vercel.json": {Data: []byte("{}")},
		},
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &fixture{srv: srv, http: ts, store: store, model: model, origin: ts.URL}
}

func (f *fixture) do(t *testing.T, method, path, body string, headers map[string]string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, f.http.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := f.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func decode(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("response is not JSON: %v", err)
	}
	return out
}

// lines reads a newline-delimited JSON stream to its end.
func lines(t *testing.T, resp *http.Response) []map[string]any {
	t.Helper()
	var out []map[string]any
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			t.Fatalf("stream line is not JSON: %q", scanner.Text())
		}
		out = append(out, event)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func expectError(t *testing.T, resp *http.Response, status int, fragment string) {
	t.Helper()
	if resp.StatusCode != status {
		t.Errorf("status = %d, want %d", resp.StatusCode, status)
	}
	body := decode(t, resp)
	message, _ := body["error"].(string)
	if !strings.Contains(message, fragment) {
		t.Errorf("error = %q, want it to mention %q", message, fragment)
	}
}

func TestStatus(t *testing.T) {
	f := newFixture(t)
	resp := f.do(t, "GET", "/api/status", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("status %d, content type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("API responses must not be cached: %q", resp.Header.Get("Cache-Control"))
	}
	body := decode(t, resp)
	if body["version"] != "v9.9.9-test" || body["model"] != "fake/model" || body["embedding"] != "" || body["web"] != "never" || body["verify"] != true {
		t.Errorf("status = %v", body)
	}
	providers, _ := body["providers"].([]any)
	if len(providers) == 0 || providers[0] != "Hacker News" {
		t.Errorf("providers = %v", providers)
	}
	stats, _ := body["corpus"].(map[string]any)
	if stats["documents"] != float64(2) || stats["passages"] != float64(3) || stats["sources"] != float64(1) {
		t.Errorf("corpus stats = %v", stats)
	}
}

func TestSearch(t *testing.T) {
	f := newFixture(t)
	resp := f.do(t, "GET", "/api/search?q="+strings.ReplaceAll(question, " ", "+"), "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body := decode(t, resp)
	passages, _ := body["passages"].([]any)
	if len(passages) == 0 || body["answer"] != nil || body["question"] != question {
		t.Fatalf("search result = %v", body)
	}
	first, _ := passages[0].(map[string]any)
	for _, key := range []string{"id", "label", "text", "title", "url", "permalink", "domain"} {
		if first[key] == nil || first[key] == "" {
			t.Errorf("passage is missing %q: %v", key, first)
		}
	}

	expectError(t, f.do(t, "GET", "/api/search", "", nil), http.StatusBadRequest, "missing q")
	expectError(t, f.do(t, "GET", "/api/search?q=+++", "", nil), http.StatusBadRequest, "missing q")

	empty := decode(t, f.do(t, "GET", "/api/search?q=sourdough+hydration", "", nil))
	if list, ok := empty["passages"].([]any); !ok || len(list) != 0 {
		t.Errorf("no matches should be an empty list, got %v", empty["passages"])
	}
}

func TestAskStreamsStagesThenResult(t *testing.T) {
	f := newFixture(t)
	resp := f.do(t, "POST", "/api/ask", `{"question":"  `+question+`  ","web":"never"}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/x-ndjson") {
		t.Errorf("content type = %q", got)
	}
	events := lines(t, resp)
	if len(events) < 3 {
		t.Fatalf("events = %v", events)
	}
	var seen []string
	for _, event := range events[:len(events)-1] {
		if event["type"] != "stage" || event["message"] == "" {
			t.Errorf("every line before the last should be a stage: %v", event)
		}
		seen = append(seen, fmt.Sprint(event["stage"]))
	}
	if got := strings.Join(seen, ","); got != "local,compose,verify,done" {
		t.Errorf("stages = %s", got)
	}

	last := events[len(events)-1]
	if last["type"] != "result" {
		t.Fatalf("the stream should end with the result: %v", last)
	}
	result, _ := last["result"].(map[string]any)
	if result["question"] != question || result["model"] != "fake/model" {
		t.Errorf("result = %v", result)
	}
	answer, _ := result["answer"].(map[string]any)
	blocks, _ := answer["blocks"].([]any)
	if len(blocks) != 2 {
		t.Fatalf("answer blocks = %v", answer)
	}
	block, _ := blocks[0].(map[string]any)
	sentences, _ := block["sentences"].([]any)
	if block["type"] != "quote" || len(sentences) != 1 || block["passage_id"] == nil {
		t.Errorf("block = %v", block)
	}
	check, _ := answer["check"].(map[string]any)
	if check["verified"] != true {
		t.Errorf("check = %v", check)
	}
	if sources, _ := answer["sources"].([]any); len(sources) == 0 {
		t.Errorf("sources = %v", answer["sources"])
	}
	if passages, _ := result["passages"].([]any); len(passages) == 0 {
		t.Error("the result should carry the passages it was built from")
	}
}

func TestAskHonoursVerifyFlag(t *testing.T) {
	f := newFixture(t)
	events := lines(t, f.do(t, "POST", "/api/ask", `{"question":"`+question+`","verify":false}`, nil))
	for _, event := range events {
		if event["stage"] == "verify" {
			t.Errorf("verify:false still verified: %v", events)
		}
	}
	result, _ := events[len(events)-1]["result"].(map[string]any)
	answer, _ := result["answer"].(map[string]any)
	check, _ := answer["check"].(map[string]any)
	if check["verified"] != false {
		t.Errorf("check = %v", check)
	}
}

func TestAskModelFailureStillSendsPassages(t *testing.T) {
	f := newFixture(t)
	f.model.editorErr = errors.New("model unavailable")
	events := lines(t, f.do(t, "POST", "/api/ask", `{"question":"`+question+`"}`, nil))
	last := events[len(events)-1]
	if last["type"] != "error" || last["message"] != "model unavailable" {
		t.Fatalf("last event = %v", last)
	}
	result, _ := last["result"].(map[string]any)
	if passages, _ := result["passages"].([]any); len(passages) == 0 {
		t.Errorf("an error event should still carry the passages found: %v", result)
	}
}

func TestAskValidation(t *testing.T) {
	f := newFixture(t)
	expectError(t, f.do(t, "POST", "/api/ask", `{"question":"   "}`, nil), http.StatusBadRequest, "question is empty")
	expectError(t, f.do(t, "POST", "/api/ask", `{"question":"`+strings.Repeat("x", 2001)+`"}`, nil), http.StatusBadRequest, "too long")
	expectError(t, f.do(t, "POST", "/api/ask", `{"question":"q","web":"sometimes"}`, nil), http.StatusBadRequest, "web must be")
	expectError(t, f.do(t, "POST", "/api/ask", `{"question": nope`, nil), http.StatusBadRequest, "not valid JSON")
	expectError(t, f.do(t, "POST", "/api/ask", `{"question":"`+strings.Repeat("x", maxBodyBytes)+`"}`, nil), http.StatusRequestEntityTooLarge, "too large")

	// Cross-site form posts arrive without a preflight; requiring JSON
	// keeps them out.
	for _, contentType := range []string{"text/plain", "application/x-www-form-urlencoded", "multipart/form-data"} {
		resp := f.do(t, "POST", "/api/ask", `{"question":"q"}`, map[string]string{"Content-Type": contentType})
		expectError(t, resp, http.StatusUnsupportedMediaType, "application/json")
	}
	withCharset := f.do(t, "POST", "/api/ask", `{"question":"`+question+`"}`, map[string]string{"Content-Type": "Application/JSON; charset=utf-8"})
	if withCharset.StatusCode != http.StatusOK {
		t.Errorf("a JSON content type with parameters should be accepted, got %d", withCharset.StatusCode)
	}
}

func TestAskBusy(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < maxConcurrent; i++ {
		f.srv.slots <- struct{}{}
	}
	expectError(t, f.do(t, "POST", "/api/ask", `{"question":"q"}`, nil), http.StatusTooManyRequests, "busy")
	<-f.srv.slots
	if resp := f.do(t, "POST", "/api/ask", `{"question":"`+question+`"}`, nil); resp.StatusCode != http.StatusOK {
		t.Errorf("a freed slot should be usable, got %d", resp.StatusCode)
	}
}

func TestOriginPolicy(t *testing.T) {
	f := newFixture(t, "https://seek.example/", " HTTPS://Other.Example ")

	denied := []string{"https://evil.example", "http://localhost.evil.example", "http://127.0.0.1.evil.example:8080", "null", "file://", "https://seek.example.evil.com"}
	for _, origin := range denied {
		for _, req := range [][2]string{{"GET", "/api/status"}, {"GET", "/api/sources"}, {"OPTIONS", "/api/ask"}, {"DELETE", "/api/sources/1"}} {
			resp := f.do(t, req[0], req[1], "", map[string]string{"Origin": origin})
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s %s from %q = %d, want 403", req[0], req[1], origin, resp.StatusCode)
			}
			if resp.Header.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("a denied origin must not get CORS headers (%q)", origin)
			}
		}
		resp := f.do(t, "POST", "/api/ask", `{"question":"`+question+`"}`, map[string]string{"Origin": origin})
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("POST /api/ask from %q = %d, want 403", origin, resp.StatusCode)
		}
	}
	if stats, _ := f.store.Stats(); stats.Sources != 1 {
		t.Errorf("a denied DELETE changed the corpus: %+v", stats)
	}

	allowed := []string{f.origin, "http://localhost:3000", "http://127.0.0.1:5173", "http://[::1]:8080", "https://seek.example", "https://other.example"}
	for _, origin := range allowed {
		resp := f.do(t, "GET", "/api/status", "", map[string]string{"Origin": origin})
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET from %q = %d, want 200", origin, resp.StatusCode)
			continue
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != origin {
			t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, origin)
		}
		if !strings.Contains(resp.Header.Get("Vary"), "Origin") {
			t.Errorf("responses that depend on Origin must say so: Vary = %q", resp.Header.Get("Vary"))
		}
	}

	plain := f.do(t, "GET", "/api/status", "", nil)
	if plain.StatusCode != http.StatusOK || plain.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("a request without Origin: status %d, ACAO %q", plain.StatusCode, plain.Header.Get("Access-Control-Allow-Origin"))
	}
}

func TestPreflight(t *testing.T) {
	f := newFixture(t, "https://seek.example")
	resp := f.do(t, "OPTIONS", "/api/ask", "", map[string]string{
		"Origin":                         "https://seek.example",
		"Access-Control-Request-Method":  "POST",
		"Access-Control-Request-Headers": "content-type",
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://seek.example" {
		t.Errorf("allow origin = %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Methods"); !strings.Contains(got, "POST") || !strings.Contains(got, "DELETE") {
		t.Errorf("allow methods = %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Headers"); !strings.EqualFold(got, "Content-Type") {
		t.Errorf("allow headers = %q", got)
	}
	if resp.Header.Get("Access-Control-Allow-Private-Network") != "true" {
		t.Error("a public page calling a loopback server needs the private network grant")
	}
}

func TestHostHeaderCheckOnLoopback(t *testing.T) {
	f := newFixture(t)
	f.srv.loopbackOnly = true
	handler := f.srv.Handler()

	for host, want := range map[string]int{
		"127.0.0.1:7335":       http.StatusOK,
		"localhost:7335":       http.StatusOK,
		"[::1]:7335":           http.StatusOK,
		"localhost":            http.StatusOK,
		"rebind.attacker.test": http.StatusForbidden,
		"attacker.test:7335":   http.StatusForbidden,
		"192.168.1.20:7335":    http.StatusForbidden,
	} {
		for _, path := range []string{"/api/status", "/"} {
			req := httptest.NewRequest("GET", path, nil)
			req.Host = host
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != want {
				t.Errorf("Host %q, path %s = %d, want %d", host, path, rec.Code, want)
			}
		}
	}
}

func TestSourcesAndRemove(t *testing.T) {
	f := newFixture(t)
	body := decode(t, f.do(t, "GET", "/api/sources", "", nil))
	sources, _ := body["sources"].([]any)
	if len(sources) != 1 {
		t.Fatalf("sources = %v", body)
	}
	source, _ := sources[0].(map[string]any)
	if source["url"] != "https://example.com/leaving" || source["documents"] != float64(2) || source["passages"] != float64(3) || source["kind"] != "page" {
		t.Errorf("source = %v", source)
	}
	stats, _ := body["stats"].(map[string]any)
	if stats["passages"] != float64(3) {
		t.Errorf("stats = %v", stats)
	}
	id := fmt.Sprint(int64(source["id"].(float64)))

	expectError(t, f.do(t, "DELETE", "/api/sources/abc", "", nil), http.StatusBadRequest, "must be a number")
	expectError(t, f.do(t, "DELETE", "/api/sources/9999", "", nil), http.StatusNotFound, "no source")

	resp := f.do(t, "DELETE", "/api/sources/"+id, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
	removed, _ := decode(t, resp)["removed"].(map[string]any)
	if removed["url"] != "https://example.com/leaving" || removed["documents"] != float64(2) {
		t.Errorf("removed = %v", removed)
	}

	after := decode(t, f.do(t, "GET", "/api/sources", "", nil))
	if list, ok := after["sources"].([]any); !ok || len(list) != 0 {
		t.Errorf("an empty corpus should list an empty array, got %v", after["sources"])
	}
	if hits, _ := f.store.SearchLexical(`"microservices"`, 5); len(hits) != 0 {
		t.Errorf("removed passages are still searchable: %v", hits)
	}
}

func TestUnknownRoutes(t *testing.T) {
	f := newFixture(t)
	expectError(t, f.do(t, "GET", "/api/nope", "", nil), http.StatusNotFound, "unknown API route")
	expectError(t, f.do(t, "GET", "/api/ask", "", nil), http.StatusNotFound, "unknown API route")
	expectError(t, f.do(t, "PUT", "/api/sources", `{}`, nil), http.StatusNotFound, "unknown API route")
	expectError(t, f.do(t, "GET", "/api/", "", nil), http.StatusNotFound, "unknown API route")
}

func TestStaticSite(t *testing.T) {
	f := newFixture(t)

	index := f.do(t, "GET", "/", "", nil)
	body, _ := io.ReadAll(index.Body)
	if index.StatusCode != http.StatusOK || !strings.Contains(string(body), "<title>seek</title>") {
		t.Fatalf("index: %d %q", index.StatusCode, body)
	}
	if index.Header.Get("X-Content-Type-Options") != "nosniff" || index.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("static headers = %v", index.Header)
	}
	if script := f.do(t, "GET", "/app.js", "", nil); script.StatusCode != http.StatusOK || !strings.Contains(script.Header.Get("Content-Type"), "javascript") {
		t.Errorf("app.js: %d %q", script.StatusCode, script.Header.Get("Content-Type"))
	}

	for _, hidden := range []string{"/site.go", "/vercel.json", "/missing.html"} {
		if resp := f.do(t, "GET", hidden, "", nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", hidden, resp.StatusCode)
		}
	}
	if resp := f.do(t, "POST", "/", `{}`, nil); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST / = %d, want 405", resp.StatusCode)
	}
	if head := f.do(t, "HEAD", "/", "", nil); head.StatusCode != http.StatusOK {
		t.Errorf("HEAD / = %d", head.StatusCode)
	}
}

func TestNoStaticSiteConfigured(t *testing.T) {
	f := newFixture(t)
	bare := New(Options{Engine: f.srv.opts.Engine})
	rec := httptest.NewRecorder()
	bare.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("without a site the root is 404, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	bare.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("the API works without a site, got %d", rec.Code)
	}
}

func contentServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/post", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><head><title>Kubernetes for two</title></head><body><article>
<p>Running Kubernetes with two engineers taught us that the control plane is the easy part and upgrades are the hard part.</p>
<p>We would not do it again unless the cluster was managed for us, because the upgrade treadmill never stops.</p>
</article></body></html>`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestPullStreamsProgress(t *testing.T) {
	f := newFixture(t)
	content := contentServer(t)

	resp := f.do(t, "POST", "/api/pull", `{"url":"`+content.URL+`/post"}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	events := lines(t, resp)
	if len(events) != 2 {
		t.Fatalf("events = %v", events)
	}
	doc, summary := events[0], events[1]
	if doc["type"] != "doc" || doc["title"] != "Kubernetes for two" || doc["new"] != true || doc["passages"] != float64(2) || doc["error"] != nil {
		t.Errorf("doc event = %v", doc)
	}
	if summary["type"] != "result" || summary["kind"] != "page" || summary["added"] != float64(1) || summary["failed"] != float64(0) || summary["passages"] != float64(2) {
		t.Errorf("summary = %v", summary)
	}

	if hits, _ := f.store.SearchLexical(`"treadmill"`, 5); len(hits) != 1 {
		t.Errorf("pulled page is not searchable: %v", hits)
	}
	listed := decode(t, f.do(t, "GET", "/api/sources", "", nil))
	if sources, _ := listed["sources"].([]any); len(sources) != 2 {
		t.Errorf("sources after pull = %v", listed["sources"])
	}
}

func TestPullValidationAndFailure(t *testing.T) {
	f := newFixture(t)
	expectError(t, f.do(t, "POST", "/api/pull", `{"url":"  "}`, nil), http.StatusBadRequest, "url is empty")
	expectError(t, f.do(t, "POST", "/api/pull", `{"url":"example.com","limit":-1}`, nil), http.StatusBadRequest, "limit")
	expectError(t, f.do(t, "POST", "/api/pull", `{"url":"example.com","limit":501}`, nil), http.StatusBadRequest, "limit")

	events := lines(t, f.do(t, "POST", "/api/pull", `{"url":"ftp://example.com/file"}`, nil))
	if len(events) != 1 || events[0]["type"] != "error" || !strings.Contains(fmt.Sprint(events[0]["message"]), "unsupported URL scheme") {
		t.Errorf("events = %v", events)
	}

	noPull := New(Options{Engine: f.srv.opts.Engine})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/pull", strings.NewReader(`{"url":"example.com"}`))
	req.Header.Set("Content-Type", "application/json")
	noPull.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("without an ingester pull is unavailable, got %d", rec.Code)
	}
}

func TestPullFromOtherOriginCannotReachPrivateAddresses(t *testing.T) {
	f := newFixture(t, "https://seek.example")
	content := contentServer(t) // listens on loopback: a "private" target

	events := lines(t, f.do(t, "POST", "/api/pull", `{"url":"`+content.URL+`/post"}`, map[string]string{"Origin": "https://seek.example"}))
	if len(events) != 1 || events[0]["type"] != "error" || !strings.Contains(fmt.Sprint(events[0]["message"]), "blocked private network address") {
		t.Fatalf("a page on another origin must not make seek read the local network: %v", events)
	}
	if stats, _ := f.store.Stats(); stats.Sources != 1 || stats.Documents != 2 {
		t.Errorf("nothing should have been stored: %+v", stats)
	}

	// The same request from this machine (no Origin, or a loopback origin)
	// is allowed.
	local := lines(t, f.do(t, "POST", "/api/pull", `{"url":"`+content.URL+`/post"}`, map[string]string{"Origin": "http://localhost:7335"}))
	if last := local[len(local)-1]; last["type"] != "result" || last["added"] != float64(1) {
		t.Errorf("a local pull of a local page should work: %v", local)
	}
}

func TestListenAndServeShutsDownOnCancel(t *testing.T) {
	f := newFixture(t)
	if err := f.srv.ListenAndServe(context.Background(), "not-an-address"); err == nil {
		t.Error("an invalid address should be rejected")
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.srv.ListenAndServe(ctx, "127.0.0.1:0") }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("a cancelled server should stop cleanly, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
	if !f.srv.loopbackOnly {
		t.Error("listening on loopback should enable the Host header check")
	}
}

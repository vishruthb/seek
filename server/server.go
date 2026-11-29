// Package server exposes the engine over HTTP on the local machine and
// serves the web UI. It is the "seek serve" daemon.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"seek/corpus"
	"seek/engine"
	"seek/ingest"
	"seek/retrieve"
)

const (
	maxBodyBytes  = 64 << 10
	maxConcurrent = 4
)

type Options struct {
	Engine *engine.Engine
	// Pull serves requests from this machine and may reach private
	// addresses; PullPublic serves requests from other allowed origins.
	Pull       *ingest.Ingester
	PullPublic *ingest.Ingester
	Static     fs.FS
	Version    string
	// AllowedOrigins lists extra web origins that may call the API, in
	// addition to the server's own origin and loopback origins.
	AllowedOrigins []string
}

type Server struct {
	opts    Options
	origins map[string]bool
	slots   chan struct{}

	loopbackOnly bool

	backfillMu      sync.Mutex
	backfillRunning bool
	backfillAgain   bool
}

func New(opts Options) *Server {
	s := &Server{opts: opts, origins: map[string]bool{}, slots: make(chan struct{}, maxConcurrent)}
	for _, origin := range opts.AllowedOrigins {
		if origin = strings.TrimRight(strings.TrimSpace(origin), "/"); origin != "" {
			s.origins[strings.ToLower(origin)] = true
		}
	}
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.HandleFunc("POST /api/ask", s.handleAsk)
	mux.HandleFunc("GET /api/sources", s.handleSources)
	mux.HandleFunc("POST /api/pull", s.handlePull)
	mux.HandleFunc("DELETE /api/sources/{id}", s.handleRemove)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "unknown API route")
	})
	if s.opts.Static != nil {
		mux.Handle("/", s.staticHandler())
	}
	return s.guard(mux)
}

// ListenAndServe runs until ctx is cancelled, then shuts down gracefully.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	s.loopbackOnly = isLoopbackHost(host)

	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	// Finish embedding whatever earlier runs left without vectors.
	s.kickBackfill()

	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return nil
	}
}

// ---- access control ----

type originKind int

const (
	originNone originKind = iota
	originLocal
	originAllowed
	originDenied
)

// guard keeps the API reachable only from pages the user trusts. A web page
// on some other site must not be able to drive a daemon on localhost, either
// directly (cross-origin requests) or through DNS rebinding (a foreign name
// that resolves to 127.0.0.1).
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.loopbackOnly && !isLoopbackHost(hostnameOf(r.Host)) {
			writeError(w, http.StatusForbidden, "unexpected Host header")
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}

		origin := r.Header.Get("Origin")
		kind := s.classifyOrigin(origin, r.Host)
		if kind == originDenied {
			writeError(w, http.StatusForbidden, "origin not allowed; add it to allowed_origins or SEEK_ORIGINS")
			return
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Access-Control-Allow-Private-Network", "true")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// Requiring JSON rules out cross-site form posts, which browsers
		// send without a preflight.
		if r.Method == http.MethodPost && !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
			writeError(w, http.StatusUnsupportedMediaType, "send JSON with Content-Type: application/json")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), originKey{}, kind)))
	})
}

type originKey struct{}

func (s *Server) classifyOrigin(origin, host string) originKind {
	if origin == "" {
		return originNone
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return originDenied
	}
	if strings.EqualFold(parsed.Host, host) || isLoopbackHost(parsed.Hostname()) {
		return originLocal
	}
	if s.origins[strings.ToLower(strings.TrimRight(origin, "/"))] || s.origins["*"] {
		return originAllowed
	}
	return originDenied
}

func hostnameOf(hostport string) string {
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return host
	}
	return strings.Trim(hostport, "[]")
}

func isLoopbackHost(host string) bool {
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ---- handlers ----

type statusReply struct {
	Version   string       `json:"version"`
	Model     string       `json:"model"`
	Embedding string       `json:"embedding"`
	Web       string       `json:"web"`
	Providers []string     `json:"providers"`
	Verify    bool         `json:"verify"`
	Corpus    corpus.Stats `json:"corpus"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	eng := s.opts.Engine
	reply := statusReply{
		Version:   s.opts.Version,
		Web:       firstNonEmpty(eng.Config.Web, engine.WebAuto),
		Verify:    eng.Config.Verify,
		Providers: []string{"Hacker News", "Stack Exchange"},
	}
	if eng.LLM != nil {
		reply.Model = eng.LLM.Name()
	}
	if eng.Embedder != nil {
		reply.Embedding = eng.Embedder.Name()
	}
	if eng.WebSearch != nil {
		reply.Providers = append(reply.Providers, "Tavily")
	}
	stats, err := eng.Store.Stats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply.Corpus = stats
	writeJSON(w, http.StatusOK, reply)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	question := strings.TrimSpace(r.URL.Query().Get("q"))
	if question == "" {
		writeError(w, http.StatusBadRequest, "missing q")
		return
	}
	// fast=1 is the as-you-type lookup: lexical only, nothing leaves the
	// machine.
	search := s.opts.Engine.Search
	if r.URL.Query().Get("fast") == "1" {
		search = s.opts.Engine.Peek
	}
	result, err := search(r.Context(), question)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type askRequest struct {
	Question string            `json:"question"`
	History  []engine.Exchange `json:"history"`
	Web      string            `json:"web"`
	Verify   *bool             `json:"verify"`
}

// handleAsk streams newline-delimited JSON: stage events while the pipeline
// runs, then a single result (or error) line.
func (s *Server) handleAsk(w http.ResponseWriter, r *http.Request) {
	var req askRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.Question = strings.TrimSpace(req.Question)
	if req.Question == "" {
		writeError(w, http.StatusBadRequest, "question is empty")
		return
	}
	if len(req.Question) > 2000 {
		writeError(w, http.StatusBadRequest, "question is too long")
		return
	}
	switch strings.ToLower(req.Web) {
	case "", engine.WebAuto, engine.WebAlways, engine.WebNever:
	default:
		writeError(w, http.StatusBadRequest, "web must be auto, always or never")
		return
	}
	if len(req.History) > 12 {
		req.History = req.History[len(req.History)-12:]
	}

	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-r.Context().Done():
		return
	default:
		writeError(w, http.StatusTooManyRequests, "seek is busy answering other questions")
		return
	}

	stream := newStream(w)
	result, err := s.opts.Engine.Ask(r.Context(), engine.Request{
		Question: req.Question,
		History:  req.History,
		Web:      strings.ToLower(req.Web),
		NoVerify: req.Verify != nil && !*req.Verify,
	}, func(event engine.Event) {
		line := map[string]any{"type": "stage", "stage": event.Stage, "message": event.Message}
		if len(event.Passages) > 0 {
			line["passages"] = event.Passages
		}
		stream.send(line)
	})
	if result != nil && result.Web.Used {
		s.kickBackfill()
	}
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		stream.send(map[string]any{"type": "error", "message": err.Error(), "result": result})
		return
	}
	stream.send(map[string]any{"type": "result", "result": result})
}

func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	store := s.opts.Engine.Store
	sources, err := store.Sources()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stats, err := store.Stats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sources == nil {
		sources = []corpus.Source{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources, "stats": stats})
}

type pullRequest struct {
	URL   string `json:"url"`
	Limit int    `json:"limit"`
}

func (s *Server) handlePull(w http.ResponseWriter, r *http.Request) {
	var req pullRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	if req.URL == "" {
		writeError(w, http.StatusBadRequest, "url is empty")
		return
	}
	if req.Limit < 0 || req.Limit > 500 {
		writeError(w, http.StatusBadRequest, "limit must be between 0 and 500")
		return
	}

	// Only requests made from this machine may pull private addresses.
	ingester := s.opts.Pull
	if kind, _ := r.Context().Value(originKey{}).(originKind); kind == originAllowed {
		ingester = s.opts.PullPublic
	}
	if ingester == nil {
		writeError(w, http.StatusServiceUnavailable, "pulling is not available")
		return
	}

	stream := newStream(w)
	result, err := ingester.Pull(r.Context(), req.URL, ingest.PullOptions{
		Limit: req.Limit,
		Progress: func(doc ingest.DocResult) {
			event := map[string]any{"type": "doc", "url": doc.URL, "title": doc.Title, "passages": doc.Passages, "new": doc.Created}
			if doc.Err != nil {
				event["error"] = doc.Err.Error()
			}
			stream.send(event)
		},
	})
	if err != nil && len(result.Docs) == 0 {
		stream.send(map[string]any{"type": "error", "message": err.Error()})
		return
	}
	added, updated, unchanged, failed, passages := result.Counts()
	stream.send(map[string]any{
		"type": "result", "kind": result.Kind, "title": result.Title, "url": result.URL,
		"added": added, "updated": updated, "unchanged": unchanged, "failed": failed, "passages": passages,
		"feed_hint": result.FeedHint,
	})
	s.kickBackfill()
}

func (s *Server) handleRemove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		writeError(w, http.StatusBadRequest, "source id must be a number")
		return
	}
	removed, err := s.opts.Engine.Store.RemoveSource(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

// kickBackfill embeds newly stored passages in the background. Overlapping
// requests collapse into one extra run.
func (s *Server) kickBackfill() {
	embedder := s.opts.Engine.Embedder
	if embedder == nil {
		return
	}
	s.backfillMu.Lock()
	if s.backfillRunning {
		s.backfillAgain = true
		s.backfillMu.Unlock()
		return
	}
	s.backfillRunning = true
	s.backfillMu.Unlock()

	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			_, _ = retrieve.Backfill(ctx, s.opts.Engine.Store, embedder, nil)
			cancel()

			s.backfillMu.Lock()
			if !s.backfillAgain {
				s.backfillRunning = false
				s.backfillMu.Unlock()
				return
			}
			s.backfillAgain = false
			s.backfillMu.Unlock()
		}
	}()
}

// ---- static site ----

func (s *Server) staticHandler() http.Handler {
	// Not every system's MIME table knows web fonts.
	_ = mime.AddExtensionType(".woff2", "font/woff2")
	files := http.FileServer(http.FS(s.opts.Static))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		// The directory also holds build metadata that is not part of the site.
		if strings.HasSuffix(r.URL.Path, ".go") || strings.HasSuffix(r.URL.Path, ".json") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		files.ServeHTTP(w, r)
	})
}

// ---- plumbing ----

type stream struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	flusher http.Flusher
	encoder *json.Encoder
}

func newStream(w http.ResponseWriter) *stream {
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	st := &stream{w: w, encoder: json.NewEncoder(w)}
	st.flusher, _ = w.(http.Flusher)
	if st.flusher != nil {
		st.flusher.Flush()
	}
	return st
}

func (st *stream) send(event any) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := st.encoder.Encode(event); err != nil {
		return
	}
	if st.flusher != nil {
		st.flusher.Flush()
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, out any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
		} else {
			writeError(w, http.StatusBadRequest, "could not read request body")
		}
		return false
	}
	if err := json.Unmarshal(body, out); err != nil {
		writeError(w, http.StatusBadRequest, "request body is not valid JSON")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

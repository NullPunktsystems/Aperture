package mcp

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// StdioTransport runs newline-delimited JSON-RPC 2.0 over any io.Reader/io.Writer
// (os.Stdin/os.Stdout in production, io.Pipe() in pkg/vv compliance tests).
type StdioTransport struct {
	r   io.Reader
	w   io.Writer
	wMu sync.Mutex
}

// NewStdioTransport constructs an in-process testable stdio transport.
func NewStdioTransport(r io.Reader, w io.Writer) *StdioTransport {
	return &StdioTransport{r: r, w: w}
}

// Serve reads newline-delimited JSON-RPC frames until EOF or ctx cancellation.
func (t *StdioTransport) Serve(ctx context.Context, srv *Server) error {
	srv.SetNotifier(func(n Notification) {
		_ = t.writeJSON(n)
	})
	defer srv.Shutdown()

	scanner := bufio.NewScanner(t.r)
	// Allow up to 16 MiB frames (for base64 PNG renders & large geometry payloads).
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		resp, err := srv.HandleRaw(ctx, []byte(line))
		if err != nil {
			return err
		}
		if resp != nil {
			if err := t.writeJSON(resp); err != nil {
				return err
			}
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return ctx.Err()
}

func (t *StdioTransport) writeJSON(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	t.wMu.Lock()
	defer t.wMu.Unlock()
	_, err = t.w.Write(raw)
	return err
}

// HTTPTransportOptions configures the MCP 2025-03-26 Streamable HTTP/SSE endpoint.
type HTTPTransportOptions struct {
	AuthToken      string        // Optional Bearer token (required for non-loopback binds)
	AllowedOrigins []string      // Optional Origin allowlist; empty allows localhost/127.0.0.1/::1
	MaxEvents      int           // Per-session SSE Last-Event-ID ring buffer size (default 1024)
	MaxSessions    int           // Maximum concurrent active HTTP sessions (default 256)
	SessionTTL     time.Duration // Idle session expiration duration (default 30m)
}

type sseEvent struct {
	ID   uint64
	Data []byte
}

type httpSession struct {
	id       string
	mu       sync.Mutex
	events   []sseEvent
	subs     map[chan sseEvent]struct{}
	done     chan struct{}
	lastUsed time.Time
	closed   bool
}

func (s *httpSession) closeLocked() {
	if !s.closed {
		s.closed = true
		close(s.done)
	}
}

// HTTPHandler implements MCP 2025-03-26 Streamable HTTP (POST/GET/DELETE /mcp).
type HTTPHandler struct {
	srv      *Server
	opts     HTTPTransportOptions
	mu       sync.RWMutex
	sessions map[string]*httpSession
	eventSeq atomic.Uint64
}

// NewHTTPHandler constructs an http.Handler suitable for http.ListenAndServe or httptest.NewServer.
func NewHTTPHandler(srv *Server, opts HTTPTransportOptions) http.Handler {
	if opts.MaxEvents <= 0 {
		opts.MaxEvents = 1024
	}
	if opts.MaxSessions <= 0 {
		opts.MaxSessions = 256
	}
	if opts.SessionTTL <= 0 {
		opts.SessionTTL = 30 * time.Minute
	}
	h := &HTTPHandler{
		srv:      srv,
		opts:     opts,
		sessions: make(map[string]*httpSession),
	}
	srv.SetNotifier(func(n Notification) {
		raw, err := json.Marshal(n)
		if err != nil {
			return
		}
		ev := sseEvent{ID: h.eventSeq.Add(1), Data: raw}
		h.broadcast(ev)
	})
	return h
}

func (h *HTTPHandler) broadcast(ev sseEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, sess := range h.sessions {
		sess.mu.Lock()
		if !sess.closed {
			if len(sess.events) >= h.opts.MaxEvents {
				sess.events = sess.events[1:]
			}
			sess.events = append(sess.events, ev)
			for ch := range sess.subs {
				select {
				case ch <- ev:
				default:
				}
			}
		}
		sess.mu.Unlock()
	}
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.checkAuth(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !h.checkOrigin(r) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}

	switch r.Method {
	case http.MethodPost:
		h.handlePost(w, r)
	case http.MethodGet:
		h.handleGetSSE(w, r)
	case http.MethodDelete:
		h.handleDelete(w, r)
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *HTTPHandler) checkAuth(r *http.Request) bool {
	if h.opts.AuthToken == "" {
		return true
	}
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(auth, prefix) {
		return false
	}
	tok := auth[len(prefix):]
	return subtle.ConstantTimeCompare([]byte(tok), []byte(h.opts.AuthToken)) == 1
}

func (h *HTTPHandler) checkOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if len(h.opts.AllowedOrigins) > 0 {
		for _, a := range h.opts.AllowedOrigins {
			if origin == a {
				return true
			}
		}
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (h *HTTPHandler) pruneExpiredLocked(now time.Time) {
	for id, sess := range h.sessions {
		sess.mu.Lock()
		expired := len(sess.subs) == 0 && now.Sub(sess.lastUsed) > h.opts.SessionTTL
		if expired {
			sess.closeLocked()
		}
		sess.mu.Unlock()
		if expired {
			delete(h.sessions, id)
		}
	}
}

func (h *HTTPHandler) handlePost(w http.ResponseWriter, r *http.Request) {
	const maxHTTPBodyBytes = 16 * 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(r.Body, maxHTTPBodyBytes+1))
	if err != nil {
		http.Error(w, "read body failed", http.StatusBadRequest)
		return
	}
	if len(body) > maxHTTPBodyBytes {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return
	}
	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(&Response{
			JSONRPC: "2.0",
			Error:   &RPCError{Code: CodeParseError, Message: err.Error()},
		})
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(&Response{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &RPCError{Code: CodeInvalidRequest, Message: "invalid JSON-RPC 2.0 request"},
		})
		return
	}

	sessID := r.Header.Get("Mcp-Session-Id")
	now := time.Now()
	if req.Method == "initialize" {
		sessID = newSessionID()
		h.mu.Lock()
		h.pruneExpiredLocked(now)
		if len(h.sessions) >= h.opts.MaxSessions {
			h.mu.Unlock()
			http.Error(w, "too many active MCP sessions", http.StatusTooManyRequests)
			return
		}
		h.sessions[sessID] = &httpSession{
			id:       sessID,
			subs:     make(map[chan sseEvent]struct{}),
			done:     make(chan struct{}),
			lastUsed: now,
		}
		h.mu.Unlock()
		w.Header().Set("Mcp-Session-Id", sessID)
	} else if sessID != "" {
		h.mu.RLock()
		sess, ok := h.sessions[sessID]
		h.mu.RUnlock()
		if !ok {
			http.Error(w, "unknown Mcp-Session-Id", http.StatusNotFound)
			return
		}
		sess.mu.Lock()
		closed := sess.closed
		if !closed {
			sess.lastUsed = now
		}
		sess.mu.Unlock()
		if closed {
			http.Error(w, "unknown Mcp-Session-Id", http.StatusNotFound)
			return
		}
	}

	resp := h.srv.HandleRequest(withSessionID(r.Context(), sessID), &req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *HTTPHandler) handleGetSSE(w http.ResponseWriter, r *http.Request) {
	sessID := r.Header.Get("Mcp-Session-Id")
	h.mu.RLock()
	sess, ok := h.sessions[sessID]
	h.mu.RUnlock()
	if !ok {
		http.Error(w, "missing or unknown Mcp-Session-Id", http.StatusNotFound)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	var lastID uint64
	if rawLast := r.Header.Get("Last-Event-ID"); rawLast != "" {
		lastID, _ = strconv.ParseUint(rawLast, 10, 64)
	}

	ch := make(chan sseEvent, 64)
	sess.mu.Lock()
	if sess.closed {
		sess.mu.Unlock()
		http.Error(w, "session closed", http.StatusNotFound)
		return
	}
	sess.lastUsed = time.Now()
	var backlog []sseEvent
	for _, ev := range sess.events {
		if ev.ID > lastID {
			backlog = append(backlog, ev)
		}
	}
	sess.subs[ch] = struct{}{}
	sess.mu.Unlock()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	defer func() {
		sess.mu.Lock()
		delete(sess.subs, ch)
		sess.lastUsed = time.Now()
		sess.mu.Unlock()
	}()

	for _, ev := range backlog {
		_, _ = fmt.Fprintf(w, "id: %d\ndata: %s\n\n", ev.ID, ev.Data)
	}
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-sess.done:
			return
		case ev := <-ch:
			_, _ = fmt.Fprintf(w, "id: %d\ndata: %s\n\n", ev.ID, ev.Data)
			flusher.Flush()
		}
	}
}

func (h *HTTPHandler) handleDelete(w http.ResponseWriter, r *http.Request) {
	sessID := r.Header.Get("Mcp-Session-Id")
	h.mu.Lock()
	sess, ok := h.sessions[sessID]
	if ok {
		delete(h.sessions, sessID)
		sess.mu.Lock()
		sess.closeLocked()
		sess.mu.Unlock()
	}
	h.mu.Unlock()
	if !ok {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func newSessionID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Package ipc implements AeroSym's bidirectional Live IDE Attached Mode
// Unix-domain socket server using newline-delimited JSON-RPC 2.0 (NDJSON)
// so cmd/aerosym-mcp streams live AI edits, ghost overlays, and viewport
// renders directly with the open native Gio IDE.
package ipc

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/pkg/math3d"
	"github.com/cinderflaer/aerosym/pkg/model"
	"github.com/cinderflaer/aerosym/pkg/render"
	"github.com/cinderflaer/aerosym/pkg/render/swrast"
)

// RPCRequest is a JSON-RPC 2.0 request frame.
type RPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// RPCResponse is a JSON-RPC 2.0 response frame.
type RPCResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *RPCError `json:"error,omitempty"`
}

// RPCError follows JSON-RPC 2.0 error object conventions.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Server listens on a Unix domain socket and dispatches MCP IDE RPCs.
type Server struct {
	ctrl       *app.Controller
	socketPath string
	ln         net.Listener
	wg         sync.WaitGroup
	ctx        context.Context
	cancel     context.CancelFunc
}

// DefaultSocketPath returns $XDG_RUNTIME_DIR/aerosym/ide-<pid>.sock (or /tmp fallback).
func DefaultSocketPath() string {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "aerosym", fmt.Sprintf("ide-%d.sock", os.Getpid()))
}

// Start binds the Unix socket and begins serving NDJSON JSON-RPC 2.0 requests.
func Start(ctrl *app.Controller, socketPath string) (*Server, error) {
	if socketPath == "" {
		socketPath = DefaultSocketPath()
	}
	if err := os.MkdirAll(filepath.Dir(socketPath), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(socketPath)
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(socketPath, 0o600)

	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		ctrl:       ctrl,
		socketPath: socketPath,
		ln:         ln,
		ctx:        ctx,
		cancel:     cancel,
	}
	s.wg.Add(1)
	go s.acceptLoop()
	return s, nil
}

// SocketPath returns the active Unix domain socket path.
func (s *Server) SocketPath() string { return s.socketPath }

// Close shuts down the listener and removes the socket file.
func (s *Server) Close() error {
	s.cancel()
	err := s.ln.Close()
	s.wg.Wait()
	_ = os.Remove(s.socketPath)
	return err
}

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			select {
			case <-s.ctx.Done():
				return
			default:
				return
			}
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer conn.Close()
			s.serveConn(conn)
		}()
	}
}

func (s *Server) serveConn(conn net.Conn) {
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	enc := json.NewEncoder(conn)
	for sc.Scan() {
		var req RPCRequest
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = enc.Encode(RPCResponse{JSONRPC: "2.0", Error: &RPCError{Code: -32700, Message: err.Error()}})
			continue
		}
		resp := s.handle(req)
		_ = enc.Encode(resp)
	}
}

func (s *Server) handle(req RPCRequest) RPCResponse {
	resp := RPCResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "ide.ping":
		resp.Result = map[string]any{
			"status":      "ok",
			"revision_id": s.ctrl.Store.Snapshot().Revision,
			"mode":        s.ctrl.Mode.Key(),
		}
	case "ide.get_state":
		cur := s.ctrl.Store.Snapshot()
		resp.Result = map[string]any{
			"revision_id": cur.Revision,
			"aircraft_id": cur.Meta.ID,
			"mode":        s.ctrl.Mode.Key(),
			"quad_view":   s.ctrl.QuadView,
		}
	case "ide.propose_diff":
		var p struct {
			ProposalID string  `json:"proposal_id"`
			Rationale  string  `json:"rationale"`
			DeltaNote  string  `json:"delta_note"`
			WingSpanM  float64 `json:"wing_span_m,omitempty"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &RPCError{Code: -32602, Message: err.Error()}
			return resp
		}
		if p.ProposalID == "" {
			p.ProposalID = "mcp-prop-1"
		}
		oldSpan := s.ctrl.Store.Snapshot().Ref.BRef
		newSpan := p.WingSpanM
		if newSpan <= 0 {
			newSpan = oldSpan + 0.5
		}
		cmd := &model.FuncCommand{
			CmdID: p.ProposalID,
			Desc:  p.Rationale,
			Paths: []string{"ref.b_ref"},
			DoFn: func(m *model.AircraftModel) error {
				m.Ref.BRef = newSpan
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				m.Ref.BRef = oldSpan
				return nil
			},
		}
		prop, err := s.ctrl.ProposeDiff(p.ProposalID, p.Rationale, p.DeltaNote, cmd)
		if err != nil {
			resp.Error = &RPCError{Code: -32000, Message: err.Error()}
			return resp
		}
		resp.Result = map[string]any{
			"proposal_id": prop.ID,
			"status":      prop.Status,
			"base_rev":    prop.BaseRev,
		}
	case "ide.render_viewport":
		var p struct {
			Width  int    `json:"width"`
			Height int    `json:"height"`
			Preset string `json:"preset"`
		}
		_ = json.Unmarshal(req.Params, &p)
		res, err := render.RenderViewport(s.ctx, render.RenderRequest{
			Backend:      render.BackendSoftware,
			Width:        p.Width,
			Height:       p.Height,
			Scene:        s.ctrl.Scene(),
			Preset:       render.ViewPreset(p.Preset),
			Shading:      swrast.ShadingMatte,
			ShowMarkers:  true,
			Theme:        "dark",
		})
		if err != nil {
			resp.Error = &RPCError{Code: -32001, Message: err.Error()}
			return resp
		}
		resp.Result = map[string]any{
			"width":      res.Width,
			"height":     res.Height,
			"png_base64": base64.StdEncoding.EncodeToString(res.PNG),
		}
	case "ide.focus_entity":
		var p struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
			Z float64 `json:"z"`
		}
		_ = json.Unmarshal(req.Params, &p)
		s.ctrl.FocusPoint(math3d.Vec3{X: p.X, Y: p.Y, Z: p.Z})
		resp.Result = map[string]any{"focused": true}
	default:
		resp.Error = &RPCError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return resp
}

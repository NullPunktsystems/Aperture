package mcp

import (
	"context"
	"io"
	"net/http"

	"github.com/NullPunktsystems/Gongjang-core/pkg/mcpcore"
)

// StdioTransport runs newline-delimited JSON-RPC 2.0 over any io.Reader/io.Writer
// backed by Gongjang-core/pkg/mcpcore.StdioTransport.
type StdioTransport struct {
	core *mcpcore.StdioTransport
}

// NewStdioTransport constructs an in-process testable stdio transport with
// deterministic sequential frame execution.
func NewStdioTransport(r io.Reader, w io.Writer) *StdioTransport {
	tr := mcpcore.NewStdioTransport(r, w)
	tr.MaxConcurrent = 1
	return &StdioTransport{core: tr}
}

// Serve reads newline-delimited JSON-RPC frames until EOF or ctx cancellation.
func (t *StdioTransport) Serve(ctx context.Context, srv *Server) error {
	return t.core.Serve(ctx, srv.core)
}

// HTTPTransportOptions configures the MCP 2025-03-26 Streamable HTTP/SSE endpoint.
type HTTPTransportOptions = mcpcore.HTTPTransportOptions

// HTTPHandler implements MCP 2025-03-26 Streamable HTTP (POST/GET/DELETE /mcp).
type HTTPHandler = mcpcore.HTTPHandler

// NewHTTPHandler constructs an http.Handler suitable for http.ListenAndServe or httptest.NewServer.
func NewHTTPHandler(srv *Server, opts HTTPTransportOptions) http.Handler {
	return mcpcore.NewHTTPHandler(srv.core, opts)
}

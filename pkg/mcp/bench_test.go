package mcp

import (
	"context"
	"encoding/json"
	"testing"
)

func BenchmarkMCPToolsList(b *testing.B) {
	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	ctx := context.Background()
	req := &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Method:  "tools/list",
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp := srv.HandleRequest(ctx, req)
		if resp == nil || resp.Error != nil {
			b.Fatalf("tools/list failed: %+v", resp)
		}
	}
}

func BenchmarkMCPToolDispatch(b *testing.B) {
	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	ctx := context.Background()
	req := &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage("2"),
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"job_status","arguments":{"job_id":"bench-miss"}}`),
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp := srv.HandleRequest(ctx, req)
		if resp == nil || resp.Error != nil {
			b.Fatalf("tools/call dispatch failed: %+v", resp)
		}
	}
}

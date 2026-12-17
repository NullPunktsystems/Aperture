package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func TestW7_MCP_ResourcesReadAndPromptsGetLicenseGate(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	srv := NewServer(ServerConfig{Backend: NewHeadlessBackend()})
	defer srv.Shutdown()

	ctx := context.Background()
	evalgate.EnforceInTests(true)

	// 1. Free Evaluation Mode blocks static resources/read (including aperture://project/*).
	for _, res := range StaticResources() {
		req := &Request{
			JSONRPC: "2.0",
			ID:      json.RawMessage(`10`),
			Method:  "resources/read",
			Params:  mustJSON(t, map[string]any{"uri": res.URI}),
		}
		resp := srv.HandleRequest(ctx, req)
		if resp.Error == nil {
			t.Fatalf("resources/read(%q): expected license error in Free Eval, got result: %+v", res.URI, resp.Result)
		}
		if resp.Error.Code != CodeLicenseRequired {
			t.Fatalf("resources/read(%q): expected code %d, got %d (%s)", res.URI, CodeLicenseRequired, resp.Error.Code, resp.Error.Message)
		}
		if !strings.Contains(resp.Error.Message, string(license.CodeNoLicense)) {
			t.Fatalf("resources/read(%q): expected %s in message, got %q", res.URI, license.CodeNoLicense, resp.Error.Message)
		}
	}

	// 2. Free Evaluation Mode blocks templated resources/read.
	for _, uri := range []string{"aperture://project/revisions/rev-1", "aperture://runs/run-1/summary"} {
		tmplReq := &Request{
			JSONRPC: "2.0",
			ID:      json.RawMessage(`11`),
			Method:  "resources/read",
			Params:  mustJSON(t, map[string]any{"uri": uri}),
		}
		if resp := srv.HandleRequest(ctx, tmplReq); resp.Error == nil || resp.Error.Code != CodeLicenseRequired {
			t.Fatalf("templated resources/read(%q) expected CodeLicenseRequired, got %+v", uri, resp)
		}
	}

	// 3. Free Evaluation Mode blocks all prompts/get calls.
	for _, pr := range BuiltinPrompts() {
		args := map[string]string{}
		for _, a := range pr.Arguments {
			args[a.Name] = "0.8"
		}
		req := &Request{
			JSONRPC: "2.0",
			ID:      json.RawMessage(`12`),
			Method:  "prompts/get",
			Params:  mustJSON(t, map[string]any{"name": pr.Name, "arguments": args}),
		}
		resp := srv.HandleRequest(ctx, req)
		if resp.Error == nil {
			t.Fatalf("prompts/get(%q): expected license error in Free Eval, got result: %+v", pr.Name, resp.Result)
		}
		if resp.Error.Code != CodeLicenseRequired {
			t.Fatalf("prompts/get(%q): expected code %d, got %d (%s)", pr.Name, CodeLicenseRequired, resp.Error.Code, resp.Error.Message)
		}
	}

	// 4. Local CLI dispatch bypass remains allowed in Free Eval.
	cliSrv := NewServer(ServerConfig{Backend: NewHeadlessBackend(), AllowLocalCLIDispatch: true})
	defer cliSrv.Shutdown()
	cliResResp := cliSrv.HandleRequest(ctx, &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`13`),
		Method:  "resources/read",
		Params:  mustJSON(t, map[string]any{"uri": "aperture://project/model"}),
	})
	if cliResResp.Error != nil {
		t.Fatalf("AllowLocalCLIDispatch resources/read failed: %+v", cliResResp.Error)
	}

	// 5. Pro license unlocks resources/read and prompts/get.
	evalgate.SetStatus(makeSignedProStatusForMCP(t))

	proResResp := srv.HandleRequest(ctx, &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`14`),
		Method:  "resources/read",
		Params:  mustJSON(t, map[string]any{"uri": "aperture://project/model"}),
	})
	if proResResp.Error != nil {
		t.Fatalf("Pro resources/read(aperture://project/model) failed: %+v", proResResp.Error)
	}

	prompts := BuiltinPrompts()
	if len(prompts) == 0 {
		t.Fatal("expected at least one builtin prompt")
	}
	proArgs := map[string]string{}
	for _, a := range prompts[0].Arguments {
		proArgs[a.Name] = "0.8"
	}
	proPromptResp := srv.HandleRequest(ctx, &Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`15`),
		Method:  "prompts/get",
		Params:  mustJSON(t, map[string]any{"name": prompts[0].Name, "arguments": proArgs}),
	})
	if proPromptResp.Error != nil {
		t.Fatalf("Pro prompts/get(%q) failed: %+v", prompts[0].Name, proPromptResp.Error)
	}
}

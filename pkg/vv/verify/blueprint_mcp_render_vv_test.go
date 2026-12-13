package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/mdao"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Aperture/pkg/vv/visual"
)

func TestVV_HeadlessRenderAndPlotDeterminism(t *testing.T) {
	ctx := context.Background()

	// 1. Pure-Go swrast 3D viewport bit-exact determinism & SSIM == 1.0
	f16, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	sc := &scene.Scene{
		Primary: scene.BuildAircraftPreviewMesh(f16),
	}
	req := render.RenderRequest{
		Backend:      render.BackendSoftware,
		Width:        320,
		Height:       180,
		Scene:        sc,
		Preset:       render.ViewIso34,
		Shading:      swrast.ShadingColormap,
		Colormap:     "viridis",
		ShowColorbar: true,
		ShowMarkers:  true,
		Theme:        "dark",
	}
	r1, err := render.RenderViewport(ctx, req)
	if err != nil {
		t.Fatalf("RenderViewport run 1: %v", err)
	}
	r2, err := render.RenderViewport(ctx, req)
	if err != nil {
		t.Fatalf("RenderViewport run 2: %v", err)
	}
	diff, err := visual.ComparePNGBytes(r1.PNG, r2.PNG, visual.DefaultDiffOptions())
	if err != nil || !diff.ExactSHA256Match || diff.SSIM != 1.0 {
		t.Fatalf("swrast non-deterministic: %+v err=%v", diff, err)
	}

	// 2. Pure-Go pkg/plot PNG & SVG deterministic export
	ps := plot.PlotSpec{
		Kind:   plot.KindLine,
		Title:  "NACA 0012 Drag Polar",
		Width:  400,
		Height: 260,
		Format: plot.FormatPNG,
		XAxis:  plot.AxisSpec{Label: "CD"},
		YAxis:  plot.AxisSpec{Label: "CL"},
		Series: []plot.SeriesData{
			{Name: "L1", X: []float64{0.0056, 0.0085, 0.014}, Y: []float64{0.0, 0.88, 1.35}},
		},
	}
	p1, err := plot.Export(ctx, ps)
	if err != nil {
		t.Fatalf("plot.Export PNG 1: %v", err)
	}
	p2, err := plot.Export(ctx, ps)
	if err != nil {
		t.Fatalf("plot.Export PNG 2: %v", err)
	}
	pDiff, err := visual.ComparePNGBytes(p1, p2, visual.DefaultDiffOptions())
	if err != nil || !pDiff.ExactSHA256Match || pDiff.SSIM != 1.0 {
		t.Fatalf("pkg/plot PNG non-deterministic: %+v err=%v", pDiff, err)
	}
	ps.Format = plot.FormatSVG
	svgBytes, err := plot.Export(ctx, ps)
	if err != nil || !strings.Contains(string(svgBytes), "<svg") {
		t.Fatalf("pkg/plot SVG invalid: err=%v len=%d", err, len(svgBytes))
	}
}

func TestVV_BlueprintTDPAndDFMGates(t *testing.T) {
	ctx := context.Background()

	// 1. 24-Rule DFM Release Gate: clean must PASS, injected defects must HARD_BLOCK
	clean := dfm.DefaultCleanAuditInput("AS-REF1-RIB01", "AMS-4037")
	cleanRep := dfm.Validate(clean, false)
	if cleanRep.HardBlocks != 0 {
		t.Fatalf("expected clean DFM audit to have 0 hard blocks, got %d", cleanRep.HardBlocks)
	}
	faulty := clean
	faulty.MinStructuralMoS = -0.15
	faulty.StaticClashMM = 2.5
	faulty.FastenerEdgeDistMM = 1.2 * faulty.FastenerDiaMM
	faulty.PlyDropOffRatio = 0.25
	faultyRep := dfm.Validate(faulty, false)
	if faultyRep.HardBlocks < 4 {
		t.Fatalf("expected >=4 DFM hard blocks on injected faults, got %d", faultyRep.HardBlocks)
	}

	// 2. End-to-end deterministic MIL-DTL-31000B TDP export on Ref-1 C172
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	tdp1, err := blueprint.ExportTDP(ctx, c172, blueprint.TDPConfig{})
	if err != nil {
		t.Fatalf("blueprint.ExportTDP run 1: %v", err)
	}
	tdp2, err := blueprint.ExportTDP(ctx, c172, blueprint.TDPConfig{})
	if err != nil {
		t.Fatalf("blueprint.ExportTDP run 2: %v", err)
	}
	if tdp1.Bundle.ArchiveSHA == "" || tdp1.Bundle.ArchiveSHA != tdp2.Bundle.ArchiveSHA {
		t.Fatalf("TDP archive SHA-256 non-deterministic: %s vs %s", tdp1.Bundle.ArchiveSHA, tdp2.Bundle.ArchiveSHA)
	}
	if len(tdp1.Bundle.ArchiveBytes) < 1024 {
		t.Fatalf("TDP ZIP unexpectedly small: %d bytes", len(tdp1.Bundle.ArchiveBytes))
	}
}

func TestVV_MCPComplianceAndMDAOSmoke(t *testing.T) {
	ctx := context.Background()

	// 1. MCP Schema Registry Audit (>= 52 baseline tools; 58 with radar/stealth)
	tools := mcp.ToolSchemaRegistry()
	if len(tools) < 52 {
		t.Fatalf("expected >= 52 registered MCP tools, got %d", len(tools))
	}
	seen := make(map[string]bool, len(tools))
	for _, td := range tools {
		if td.Name == "" || td.Description == "" || td.InputSchema == nil {
			t.Errorf("incomplete tool descriptor: %+v", td)
		}
		if seen[td.Name] {
			t.Errorf("duplicate MCP tool name %q", td.Name)
		}
		seen[td.Name] = true
	}

	// 2. In-process stdio JSON-RPC 2.0 initialize + tools/list
	srv := mcp.NewServer(mcp.ServerConfig{Backend: mcp.NewHeadlessBackend()})
	inBuf := strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"vv","version":"1.0"}}}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}` + "\n",
	)
	var outBuf bytes.Buffer
	tr := mcp.NewStdioTransport(inBuf, &outBuf)
	if err := tr.Serve(ctx, srv); err != nil {
		t.Fatalf("stdio tr.Serve: %v", err)
	}
	rawOut := outBuf.Bytes()
	if !strings.Contains(string(rawOut), `"protocolVersion":"2025-03-26"`) || !strings.Contains(string(rawOut), `"aero_vlm_run"`) {
		t.Fatalf("unexpected stdio MCP response: %s", string(rawOut))
	}

	// 3. Loopback Streamable HTTP transport with Bearer auth enforcement
	h := mcp.NewHTTPHandler(srv, mcp.HTTPTransportOptions{AuthToken: "vv-secret"})
	ts := httptest.NewServer(h)
	defer ts.Close()

	reqUnauth, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	reqUnauth.Header.Set("Content-Type", "application/json")
	respUnauth, err := http.DefaultClient.Do(reqUnauth)
	if err != nil {
		t.Fatalf("HTTP unauth request: %v", err)
	}
	_ = respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized without bearer token, got %d", respUnauth.StatusCode)
	}

	reqAuth, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	reqAuth.Header.Set("Content-Type", "application/json")
	reqAuth.Header.Set("Authorization", "Bearer vv-secret")
	respAuth, err := http.DefaultClient.Do(reqAuth)
	if err != nil {
		t.Fatalf("HTTP auth request: %v", err)
	}
	defer respAuth.Body.Close()
	if respAuth.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK with valid bearer token, got %d", respAuth.StatusCode)
	}
	var rpcResp map[string]any
	if err := json.NewDecoder(respAuth.Body).Decode(&rpcResp); err != nil {
		t.Fatalf("decode HTTP JSON-RPC response: %v", err)
	}
	if rpcResp["result"] == nil {
		t.Fatalf("missing result in HTTP MCP response: %+v", rpcResp)
	}

	// 4. Deterministic <10s MDAO smoke fixture (Ref1WingOptSmoke)
	start := time.Now()
	prob, _, err := mdao.Ref1WingOptSmoke(42)
	if err != nil {
		t.Fatalf("Ref1WingOptSmoke: %v", err)
	}
	optRes, err := mdao.OptimizeDE(ctx, prob, mdao.DEConfig{PopSize: 12, MaxEvals: 144, Seed: 42})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("OptimizeDE: %v", err)
	}
	if elapsed > 10*time.Second {
		t.Errorf("MDAO smoke test exceeded 10s budget: %v", elapsed)
	}
	if !optRes.Best.Feasible {
		t.Errorf("expected feasible optimal wing design, got %+v", optRes.Best)
	}
}

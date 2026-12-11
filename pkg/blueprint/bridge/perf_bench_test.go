package bridge_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"sync"
	"testing"

	"github.com/cinderflaer/aperture/pkg/blueprint/bridge"
	"github.com/cinderflaer/aperture/pkg/blueprint/composite"
	"github.com/cinderflaer/gongjang-core/pkg/blueprint/flatpattern"
	"github.com/cinderflaer/aperture/pkg/blueprint/sheets"
	"github.com/cinderflaer/gongjang-core/pkg/blueprint/standards"
	"github.com/cinderflaer/gongjang-core/pkg/blueprint/vector"
	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/storage"
)

func loadDaphne02(tb testing.TB) (*model.AircraftModel, *hardware.HardwareLayout) {
	tb.Helper()
	bundlePath := filepath.Join("..", "..", "..", "examples", "daphne-02", "daphne_02.aperture")
	bundle, err := storage.LoadProjectBundleFile(bundlePath)
	if err != nil {
		tb.Fatalf("LoadProjectBundleFile(%q): %v", bundlePath, err)
	}
	m := bundle.Aircraft
	hw := bundle.Hardware
	if hw == nil {
		hw = hardware.DefaultLayoutForModel(m)
	}
	return m, hw
}

func BenchmarkDaphne02_GeneratePartPlans(b *testing.B) {
	m, hw := loadDaphne02(b)
	cfg := sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		docs, err := sheets.GeneratePartPlans(m, hw, cfg)
		if err != nil {
			b.Fatalf("GeneratePartPlans: %v", err)
		}
		if len(docs) == 0 {
			b.Fatal("empty part plans")
		}
	}
}

func BenchmarkDaphne02_ExportSVG_Sheet1GA(b *testing.B) {
	m, hw := loadDaphne02(b)
	cfg := sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}
	master := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, composite.PlyBook{})
	if len(master) == 0 {
		b.Fatal("empty master sets")
	}
	ga := master[0]
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		svg, err := vector.ExportSVG(ga)
		if err != nil {
			b.Fatalf("ExportSVG: %v", err)
		}
		if len(svg) == 0 {
			b.Fatal("empty svg")
		}
	}
}

func BenchmarkDaphne02_ExportInteractiveBlueprintZip(b *testing.B) {
	m, hw := loadDaphne02(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		z, err := bridge.ExportInteractiveBlueprintZip(m, hw)
		if err != nil {
			b.Fatalf("ExportInteractiveBlueprintZip: %v", err)
		}
		if len(z) == 0 {
			b.Fatal("empty zip")
		}
	}
}

func TestDaphne02_DeterminismAndHashes(t *testing.T) {
	m, hw := loadDaphne02(t)
	cfg := sheets.SheetConfig{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		Projection:    standards.ProjectionThirdAngle,
		ReleaseStatus: standards.ReleaseProduction,
		Hardware:      hw,
	}

	master := sheets.GenerateAllSets(m, cfg, []flatpattern.FlatPattern{}, composite.PlyBook{})
	gaSVG1, err := vector.ExportSVG(master[0])
	if err != nil {
		t.Fatalf("ExportSVG GA: %v", err)
	}
	gaSVG2, err := vector.ExportSVG(master[0])
	if err != nil {
		t.Fatalf("ExportSVG GA repeat: %v", err)
	}
	if string(gaSVG1) != string(gaSVG2) {
		t.Fatal("ExportSVG GA not deterministic")
	}

	z1, err := bridge.ExportInteractiveBlueprintZip(m, hw)
	if err != nil {
		t.Fatalf("ExportInteractiveBlueprintZip: %v", err)
	}
	z2, err := bridge.ExportInteractiveBlueprintZip(m, hw)
	if err != nil {
		t.Fatalf("ExportInteractiveBlueprintZip repeat: %v", err)
	}
	if string(z1) != string(z2) {
		t.Fatal("ExportInteractiveBlueprintZip not deterministic")
	}

	gaSum := sha256.Sum256(gaSVG1)
	zSum := sha256.Sum256(z1)
	t.Logf("GA_SVG bytes=%d sha256=%s", len(gaSVG1), hex.EncodeToString(gaSum[:]))
	t.Logf("ZIP bytes=%d sha256=%s", len(z1), hex.EncodeToString(zSum[:]))

	// Verify concurrent callers produce byte-identical ZIPs with zero data races.
	const callers = 3
	results := make([][]byte, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	wg.Add(callers)
	for i := range callers {
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = bridge.ExportInteractiveBlueprintZip(m, hw)
		}(i)
	}
	wg.Wait()
	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("concurrent caller %d failed: %v", i, errs[i])
		}
		if !bytes.Equal(results[i], z1) {
			t.Fatalf("concurrent caller %d produced non-deterministic ZIP", i)
		}
	}
}

package cycles

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestEvaluateShowcaseFrameFull360AndMultiAxisMotion(t *testing.T) {
	const samples = 120
	var (
		minFlap, maxFlap   = math.Inf(1), math.Inf(-1)
		minAil, maxAil     = math.Inf(1), math.Inf(-1)
		minElev, maxElev   = math.Inf(1), math.Inf(-1)
		minRud, maxRud     = math.Inf(1), math.Inf(-1)
		minSlat, maxSlat   = math.Inf(1), math.Inf(-1)
		minPitch, maxPitch = math.Inf(1), math.Inf(-1)
	)

	first := EvaluateShowcaseFrame(0.0, ChoreographyShowcase360)
	for i := 0; i < samples; i++ {
		tNorm := float64(i) / float64(samples)
		st := EvaluateShowcaseFrame(tNorm, ChoreographyShowcase360)
		minFlap = math.Min(minFlap, st.Controls.FlapDeg)
		maxFlap = math.Max(maxFlap, st.Controls.FlapDeg)
		minSlat = math.Min(minSlat, st.Controls.SlatDeg)
		maxSlat = math.Max(maxSlat, st.Controls.SlatDeg)
		minAil = math.Min(minAil, st.Controls.AileronDeg)
		maxAil = math.Max(maxAil, st.Controls.AileronDeg)
		minElev = math.Min(minElev, st.Controls.ElevatorDeg)
		maxElev = math.Max(maxElev, st.Controls.ElevatorDeg)
		minRud = math.Min(minRud, st.Controls.RudderDeg)
		maxRud = math.Max(maxRud, st.Controls.RudderDeg)
		minPitch = math.Min(minPitch, st.PitchDeg)
		maxPitch = math.Max(maxPitch, st.PitchDeg)
	}

	// Verify full 360-degree seamless wrap at t=1.0.
	wrap := EvaluateShowcaseFrame(1.0, ChoreographyShowcase360)
	if math.Abs(wrap.YawDeg-first.YawDeg) > 1e-6 {
		t.Errorf("expected seamless yaw wrap at t=1.0: start=%.3f wrap=%.3f", first.YawDeg, wrap.YawDeg)
	}

	// Verify every control axis sweeps boldly in both directions (or full droop for slats).
	if maxFlap < 25 || minFlap > -5 {
		t.Errorf("expected flaps to sweep down & up, got [%.1f, %.1f]", minFlap, maxFlap)
	}
	if maxSlat < 18 {
		t.Errorf("expected slats to droop >= 18 deg, got max=%.1f", maxSlat)
	}
	if maxAil < 20 || minAil > -20 {
		t.Errorf("expected ailerons to roll both directions +-20 deg, got [%.1f, %.1f]", minAil, maxAil)
	}
	if maxElev < 18 || minElev > -18 {
		t.Errorf("expected elevators to pitch both directions +-18 deg, got [%.1f, %.1f]", minElev, maxElev)
	}
	if maxRud < 20 || minRud > -20 {
		t.Errorf("expected ruddervators to yaw both directions +-20 deg, got [%.1f, %.1f]", minRud, maxRud)
	}
	if maxPitch-minPitch < 20 {
		t.Errorf("expected dramatic camera elevation sweep >= 20 deg, got [%.1f, %.1f]", minPitch, maxPitch)
	}
}

func TestValidateVideoOptionsRejectsTraversalAndBadGPU(t *testing.T) {
	bad := DefaultVideoOptions()
	bad.ColabGPU = colab.GPU("RTX9999")
	if _, err := ValidateVideoOptions(bad); err == nil {
		t.Fatal("expected error for invalid Colab GPU")
	}

	trav := DefaultVideoOptions()
	trav.OutPath = "../../etc/passwd.mp4"
	if _, err := ValidateVideoOptions(trav); err == nil {
		t.Fatal("expected error for path traversal")
	}

	badExt := DefaultVideoOptions()
	badExt.OutPath = "/tmp/out.avi"
	if _, err := ValidateVideoOptions(badExt); err == nil {
		t.Fatal("expected error for non-mp4 output extension")
	}
}

func TestExportVideoBundleProducesCompleteArticulatedManifest(t *testing.T) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{Name: "Test-Diamond-X"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fuselage_main",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.1, Height: 0.1},
						{StationX: 5.0, Width: 1.6, Height: 1.2},
						{StationX: 14.0, Width: 1.4, Height: 1.0},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 5.5, Y: 0.6, Z: 0.1},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.2, SweepRad: 32 * math.Pi / 180},
						{SpanY: 5.2, Chord: 1.4, SweepRad: 32 * math.Pi / 180},
					},
				},
				{
					ID:        "hstab",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.2, Y: 0.5, Z: 0.2},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.2, SweepRad: 28 * math.Pi / 180},
						{SpanY: 2.6, Chord: 0.9, SweepRad: 28 * math.Pi / 180},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "flap_main", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.12, EtaOut: 0.52, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: true},
				{ID: "aileron_main", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.58, EtaOut: 0.92, HingeFracIn: 0.74, HingeFracOut: 0.74, Symmetric: true, AntiSym: true},
				{ID: "slat_main", ParentID: "main_wing", Type: "slat", Slot: model.SlotFlap, EtaIn: 0.12, EtaOut: 0.88, HingeFracIn: 0.16, HingeFracOut: 0.16, Symmetric: true},
				{ID: "elev_hstab", ParentID: "hstab", Type: "elevator", Slot: model.SlotElevator, EtaIn: 0.08, EtaOut: 0.92, HingeFracIn: 0.68, HingeFracOut: 0.68, Symmetric: true},
			},
		},
	}

	dir := t.TempDir()
	opts := DefaultVideoOptions()
	opts.Backend = VideoBackendBundle
	opts.DurationSec = 2.0
	opts.FPS = 12
	opts.OutPath = dir

	res, err := RenderVideo(context.Background(), m, nil, nil, opts)
	if err != nil {
		t.Fatalf("RenderVideo(bundle) failed: %v", err)
	}
	if res.FrameCount != 24 {
		t.Fatalf("expected 24 frames (2s @ 12fps), got %d", res.FrameCount)
	}
	if res.SurfaceCount != 8 {
		t.Fatalf("expected 8 articulated surfaces (2x flap/aileron/slat/elevator), got %d", res.SurfaceCount)
	}

	rawManifest, err := os.ReadFile(filepath.Join(dir, "video_manifest.json"))
	if err != nil {
		t.Fatalf("read video_manifest.json: %v", err)
	}
	var mf VideoManifest
	if err := json.Unmarshal(rawManifest, &mf); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if len(mf.Frames) != 24 || len(mf.Surfaces) != 8 {
		t.Fatalf("unexpected manifest counts: frames=%d surfaces=%d", len(mf.Frames), len(mf.Surfaces))
	}

	objBytes, err := os.ReadFile(filepath.Join(dir, mf.OBJFile))
	if err != nil {
		t.Fatalf("read %s: %v", mf.OBJFile, err)
	}
	objText := string(objBytes)
	for _, s := range mf.Surfaces {
		if !strings.Contains(objText, "o "+s.ObjectName+"\n") {
			t.Errorf("airframe.obj missing articulated surface object %q", s.ObjectName)
		}
	}
}

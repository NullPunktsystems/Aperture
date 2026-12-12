package cad

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func sampleAircraft() *model.AircraftModel {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "FX01", Name: "Aperture Test Fighter"},
		Ref:  model.ReferenceGeom{SRef: 28.0, BRef: 10.0, CRef: 3.0},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{{
				ID: "MAIN_WING", Name: "Main Wing", Role: "main_wing", Symmetric: true,
				OriginCAD: math3d.Vec3{X: 3.0, Y: 0, Z: 0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 3.6},
					{SpanY: 5.0, Chord: 1.2, SweepRad: 0.55},
				},
			}},
			Fuselages: []model.FuselageSpec{{
				ID: "FUS", Name: "Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0, Width: 0, Height: 0},
					{StationX: 5.0, Width: 1.4, Height: 1.5},
					{StationX: 12.0, Width: 1.0, Height: 1.1},
				},
			}},
		},
		Structure: model.StructureSpec{MaterialSpec: "AL 7075-T651 AMS 4078"},
	}
	_ = m.Finalize()
	return m
}

func TestSTEPAP242_IGES_WindTunnel3MF_VSP3(t *testing.T) {
	m := sampleAircraft()

	stp, err := ExportSTEPAP242(m, STEPPMIOptions{IncludePMI: true, IncludeInternalStructure: true, ProvenanceHash: "prov:test1234"})
	if err != nil {
		t.Fatalf("ExportSTEPAP242: %v", err)
	}
	s := string(stp)
	for _, tok := range []string{
		"ISO-10303-21;",
		"AP242_MANAGED_MODEL_BASED_3D_ENGINEERING_MIM_LF",
		"B_SPLINE_SURFACE_WITH_KNOTS",
		"MANIFOLD_SOLID_BREP",
		"NEXT_ASSEMBLY_USAGE_OCCURRENCE",
		"DATUM_SYSTEM",
		"SURFACE_PROFILE_TOLERANCE",
		"POSITION_TOLERANCE",
		"MATERIAL_DESIGNATION",
		"END-ISO-10303-21;",
	} {
		if !strings.Contains(s, tok) {
			t.Fatalf("STEP AP242 missing required entity %q", tok)
		}
	}

	iges, err := ExportIGES(m)
	if err != nil || !strings.Contains(string(iges), "128,") {
		t.Fatalf("ExportIGES failed or missing Entity 128: %v", err)
	}

	stl, err := ExportWindTunnelSTL(m, WindTunnelModelOptions{ScaleFactor: 0.05, StingDiameterMM: 12.0, StingDepthMM: 60.0})
	if err != nil || len(stl) < 84 {
		t.Fatalf("ExportWindTunnelSTL failed: %v", err)
	}
	triCount := binary.LittleEndian.Uint32(stl[80:84])
	if int(len(stl)) != 84+int(triCount)*50 || triCount < 32 {
		t.Fatalf("STL binary size mismatch: len=%d, tris=%d", len(stl), triCount)
	}

	tmf, err := ExportWindTunnel3MF(m, WindTunnelModelOptions{ScaleFactor: 0.05, StingDiameterMM: 12.0, StingDepthMM: 60.0})
	if err != nil {
		t.Fatalf("ExportWindTunnel3MF: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(tmf), int64(len(tmf)))
	if err != nil || len(zr.File) != 3 {
		t.Fatalf("3MF archive invalid: err=%v files=%d", err, len(zr.File))
	}

	vsp, err := ExportOpenVSP3(m)
	if err != nil || !strings.Contains(string(vsp), "<Vsp_Geometry>") {
		t.Fatalf("ExportOpenVSP3 failed: %v", err)
	}
}

func TestVerticalStabilizerAndOutboardVTailFiniteSTEPAndClash(t *testing.T) {
	m := sampleAircraft()
	m.Geometry.Wings = append(m.Geometry.Wings,
		model.WingSpec{
			ID: "VSTAB_90", Name: "Vertical Fin", Role: "vstab", Symmetric: false,
			OriginCAD: math3d.Vec3{X: 9.5, Y: 0.0, Z: 0.8},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 2.4, Dihedral: math.Pi * 0.5},
				{SpanY: 2.2, Chord: 1.0, SweepRad: 0.60, Dihedral: math.Pi * 0.5},
			},
		},
		model.WingSpec{
			ID: "VTAIL_TWIN", Name: "Twin Canted V-Tail", Role: "vtail", Symmetric: true,
			OriginCAD: math3d.Vec3{X: 9.2, Y: 1.35, Z: 0.4},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 2.0, Dihedral: 1.15},
				{SpanY: 1.9, Chord: 0.9, SweepRad: 0.52, Dihedral: 1.15},
			},
		},
	)
	// Centerline avionics bay at Y=0 between the twin outboard V-tails (Y=±1.35 m) must NOT clash with VTAIL_TWIN.
	m.MassItems = []model.MassItem{
		{ID: "AVIONICS_AFT", Name: "Aft Centerline Bay", MassKg: 120, CGCAD: math3d.Vec3{X: 9.8, Y: 0.0, Z: 0.9}},
	}

	stp, err := ExportSTEPAP242(m, STEPPMIOptions{IncludePMI: true, IncludeInternalStructure: true})
	if err != nil {
		t.Fatalf("ExportSTEPAP242 with 90-deg vstab: %v", err)
	}
	ptRe := regexp.MustCompile(`CARTESIAN_POINT\('[^']*',\(([^)]+)\)\)`)
	matches := ptRe.FindAllStringSubmatch(string(stp), -1)
	if len(matches) == 0 {
		t.Fatalf("expected CARTESIAN_POINT entities in STEP AP242 output")
	}
	var maxZMM float64
	for _, match := range matches {
		for idx, rawCoord := range strings.Split(match[1], ",") {
			val, err := strconv.ParseFloat(strings.TrimSpace(rawCoord), 64)
			if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
				t.Fatalf("non-finite STEP coordinate %q in %s", rawCoord, match[0])
			}
			if math.Abs(val) > 1e6 {
				t.Fatalf("exploded STEP coordinate %.6g mm (expected < 1e6 mm) in %s", val, match[0])
			}
			if idx == 2 && val > maxZMM {
				maxZMM = val
			}
		}
	}
	// Vertical fin rises from Z=800 mm by 2200 mm => tip Z ~ 3000 mm.
	if maxZMM < 2500.0 {
		t.Fatalf("expected 90-deg vertical fin tip Z >= 2500 mm in STEP output, got maxZ=%.1f mm", maxZMM)
	}

	clashRep, err := CheckAircraftAssemblyClash(m, 5.0)
	if err != nil {
		t.Fatalf("CheckAircraftAssemblyClash: %v", err)
	}
	for _, f := range clashRep.Findings {
		if math.IsNaN(f.GapM) || math.IsInf(f.GapM, 0) || math.Abs(f.GapM) > 1e6 ||
			math.IsNaN(f.PenetrationM) || math.IsInf(f.PenetrationM, 0) || math.Abs(f.PenetrationM) > 1e6 {
			t.Fatalf("non-finite or exploded clash metrics: %+v", f)
		}
		if (strings.HasPrefix(f.ItemA, "VTAIL_TWIN") && f.ItemB == "AVIONICS_AFT") ||
			(strings.HasPrefix(f.ItemB, "VTAIL_TWIN") && f.ItemA == "AVIONICS_AFT") {
			t.Fatalf("false centerline clash between outboard symmetric V-tail and centerline mass item: %+v", f)
		}
	}
}

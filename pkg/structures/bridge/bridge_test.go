package bridge

import (
	"context"
	"testing"

	fbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestSizeAircraftStructuresRef1Ref2Ref3(t *testing.T) {
	builders := []struct {
		name string
		fn   func() (*model.AircraftModel, error)
	}{
		{"Ref1C172", refdata.Ref1C172},
		{"Ref2B747", refdata.Ref2B747},
		{"Ref3F16", refdata.Ref3F16},
	}

	for _, b := range builders {
		t.Run(b.name, func(t *testing.T) {
			m, err := b.fn()
			if err != nil {
				if b.name == "Ref3F16" || b.name == "f16" {
					t.Skipf("%s unavailable in commercial build: %v", b.name, err)
				}
				t.Fatalf("%s: %v", b.name, err)
			}
			adb, err := fbridge.BuildAeroDBForModel(m)
			if err != nil {
				t.Fatalf("BuildAeroDBForModel: %v", err)
			}
			rep, err := SizeAircraftStructures(context.Background(), m, adb, SizingOptions{AutoSizeMoS: true})
			if err != nil {
				t.Fatalf("SizeAircraftStructures(%s): %v", b.name, err)
			}
			if len(rep.Vn.Corners) < 5 {
				t.Fatalf("expected >=5 V-n corners, got %d", len(rep.Vn.Corners))
			}
			if len(rep.Sizing.Spars) == 0 || len(rep.Sizing.Ribs) == 0 || len(rep.Sizing.FastenerJoints) == 0 {
				t.Fatalf("incomplete StructuralSizingResult for %s: %+v", b.name, rep.Sizing)
			}
			if rep.Sizing.MinOverallMoS < 0 {
				t.Fatalf("%s auto-sized wingbox still has negative MoS: %.3f", b.name, rep.Sizing.MinOverallMoS)
			}
			if len(rep.Sizing.FlutterTable) == 0 {
				t.Fatalf("%s missing flutter V-g-omega table", b.name)
			}
		})
	}
}

func TestFlutterMarginsAndAutoSizeStiffness(t *testing.T) {
	builders := []struct {
		name string
		fn   func() (*model.AircraftModel, error)
	}{
		{"b747", refdata.Ref2B747},
		{"f16", refdata.Ref3F16},
		{"5thgen", radarbridge.Build5thGenStealthFighter},
	}

	for _, b := range builders {
		t.Run(b.name, func(t *testing.T) {
			m, err := b.fn()
			if err != nil {
				if b.name == "Ref3F16" || b.name == "f16" {
					t.Skipf("%s unavailable in commercial build: %v", b.name, err)
				}
				t.Fatalf("%s: %v", b.name, err)
			}
			adb, err := fbridge.BuildAeroDBForModel(m)
			if err != nil {
				t.Fatalf("BuildAeroDBForModel: %v", err)
			}
			repBase, err := SizeAircraftStructures(context.Background(), m, adb, SizingOptions{AutoSizeMoS: false})
			if err != nil {
				t.Fatalf("SizeAircraftStructures(base): %v", err)
			}
			repAuto, err := SizeAircraftStructures(context.Background(), m, adb, SizingOptions{AutoSizeMoS: true})
			if err != nil {
				t.Fatalf("SizeAircraftStructures(auto): %v", err)
			}

			t.Logf("%s: VD=%.1f | base: MoS=%.2f VDiv=%.1f VRev=%.1f VFlut=%.1f (found=%v margin=%.1f%%) | auto: MoS=%.2f VDiv=%.1f VRev=%.1f VFlut=%.1f (found=%v margin=%.1f%%)",
				b.name, repAuto.Vn.VD,
				repBase.Sizing.MinOverallMoS, repBase.StaticAero.VDivergenceMS, repBase.StaticAero.VReversalMS,
				repBase.Flutter.FlutterSpeedMS, repBase.Flutter.FoundFlutter, repBase.Flutter.MarginPct,
				repAuto.Sizing.MinOverallMoS, repAuto.StaticAero.VDivergenceMS, repAuto.StaticAero.VReversalMS,
				repAuto.Flutter.FlutterSpeedMS, repAuto.Flutter.FoundFlutter, repAuto.Flutter.MarginPct,
			)

			if repAuto.Flutter.MarginPct <= 0 {
				t.Errorf("%s expected positive flutter margin, got %.1f%% (VFlut=%.1f, VD=%.1f)",
					b.name, repAuto.Flutter.MarginPct, repAuto.Flutter.FlutterSpeedMS, repAuto.Vn.VD)
			}
			if repAuto.Flutter.FoundFlutter && repAuto.Flutter.FlutterSpeedMS <= repAuto.Vn.VD {
				t.Errorf("%s VFlut=%.1f <= VD=%.1f", b.name, repAuto.Flutter.FlutterSpeedMS, repAuto.Vn.VD)
			}
			if repBase.Sizing.MinOverallMoS < 0 {
				if repAuto.StaticAero.VDivergenceMS <= repBase.StaticAero.VDivergenceMS {
					t.Errorf("%s AutoSizeMoS did not increase VDiv: base=%.1f auto=%.1f",
						b.name, repBase.StaticAero.VDivergenceMS, repAuto.StaticAero.VDivergenceMS)
				}
				if repAuto.StaticAero.VReversalMS <= repBase.StaticAero.VReversalMS {
					t.Errorf("%s AutoSizeMoS did not increase VRev: base=%.1f auto=%.1f",
						b.name, repBase.StaticAero.VReversalMS, repAuto.StaticAero.VReversalMS)
				}
				if repBase.Flutter.FoundFlutter && repAuto.Flutter.MarginPct <= repBase.Flutter.MarginPct {
					t.Errorf("%s AutoSizeMoS did not improve flutter margin: base=%.1f%% auto=%.1f%%",
						b.name, repBase.Flutter.MarginPct, repAuto.Flutter.MarginPct)
				}
			}
		})
	}
}

func TestSizeAircraftStructuresHonorsModelParams(t *testing.T) {
	m, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	adb, err := fbridge.BuildAeroDBForModel(m)
	if err != nil {
		t.Fatalf("BuildAeroDBForModel: %v", err)
	}

	m.Structure.NLimitPos = 6.0
	m.Structure.NLimitNeg = -3.0
	m.Structure.FrontSparFrac = 0.15
	m.Structure.RearSparFrac = 0.72
	m.Structure.SafetyFactor = 1.75

	rep, err := SizeAircraftStructures(context.Background(), m, adb, SizingOptions{AutoSizeMoS: true})
	if err != nil {
		t.Fatalf("SizeAircraftStructures: %v", err)
	}
	if rep.Vn.NMax < 5.9 || rep.Vn.NMax > 6.1 {
		t.Fatalf("expected Vn.NMax ~6.0 from m.Structure.NLimitPos, got %.2f", rep.Vn.NMax)
	}
	if rep.Vn.UltimateFS != 1.75 {
		t.Fatalf("expected Vn.UltimateFS=1.75 from m.Structure.SafetyFactor, got %.2f", rep.Vn.UltimateFS)
	}
	if rep.Sizing.MinOverallMoS < 0 {
		t.Fatalf("expected non-negative AutoSizeMoS, got %.3f", rep.Sizing.MinOverallMoS)
	}
}

//go:build internal_research

package lidar_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/radar/lidar"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestComputeAircraftLiDARStealthCoatings(t *testing.T) {
	t.Parallel()

	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}

	cfg := lidar.DetectionConfig{
		Sensor:         lidar.PresetTactical1064(),
		Atmosphere:     lidar.AtmospherePreset(lidar.WeatherClear),
		AzimuthStepDeg: 30.0,
	}

	bare, err := lidar.ComputeAircraftLiDARStealth(f16, "bare_aluminum", cfg)
	if err != nil {
		t.Fatalf("bare_aluminum: %v", err)
	}
	lo, err := lidar.ComputeAircraftLiDARStealth(f16, "lo_dark_matte", cfg)
	if err != nil {
		t.Fatalf("lo_dark_matte: %v", err)
	}
	cnt, err := lidar.ComputeAircraftLiDARStealth(f16, "cnt_vantablack_absorber", cfg)
	if err != nil {
		t.Fatalf("cnt_vantablack_absorber: %v", err)
	}

	for name, s := range map[string]*lidar.StealthSummary{
		"bare_aluminum":           bare,
		"lo_dark_matte":           lo,
		"cnt_vantablack_absorber": cnt,
	} {
		if len(s.PolarEnvelope) == 0 {
			t.Fatalf("%s: empty polar envelope", name)
		}
		if math.IsNaN(s.MeanLCS_M2) || s.MeanLCS_M2 <= 0 {
			t.Fatalf("%s: invalid MeanLCS_M2=%v", name, s.MeanLCS_M2)
		}
		if len(s.PeakViewHotspots) == 0 {
			t.Fatalf("%s: expected non-empty peak hotspots", name)
		}
	}

	if !(bare.MeanLCS_M2 > lo.MeanLCS_M2 && lo.MeanLCS_M2 > cnt.MeanLCS_M2) {
		t.Fatalf("expected bare > lo > cnt MeanLCS_M2, got bare=%.4f lo=%.4f cnt=%.4f",
			bare.MeanLCS_M2, lo.MeanLCS_M2, cnt.MeanLCS_M2)
	}
	if !(bare.MaxRange90M >= lo.MaxRange90M && lo.MaxRange90M >= cnt.MaxRange90M) {
		t.Fatalf("expected bare >= lo >= cnt MaxRange90M, got bare=%.1f lo=%.1f cnt=%.1f",
			bare.MaxRange90M, lo.MaxRange90M, cnt.MaxRange90M)
	}
}

package atmo

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

type isaCheckpointFile struct {
	Checkpoints []struct {
		Name             string  `json:"name"`
		GeopotentialAltM float64 `json:"geopotential_alt_m"`
		GeometricAltM    float64 `json:"geometric_alt_m"`
		TemperatureK     float64 `json:"temperature_k"`
		PressurePa       float64 `json:"pressure_pa"`
		DensityKgM3      float64 `json:"density_kg_m3"`
		SpeedOfSoundMS   float64 `json:"speed_of_sound_m_s"`
		DynamicViscosity float64 `json:"dynamic_viscosity_pa_s"`
	} `json:"checkpoints"`
}

func TestISA1976Checkpoints(t *testing.T) {
	raw, err := os.ReadFile("../refdata/data/isa1976_checkpoints.json")
	if err != nil {
		t.Fatalf("read isa1976_checkpoints.json: %v", err)
	}
	var data isaCheckpointFile
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	isa := DefaultISA()
	for _, cp := range data.Checkpoints {
		st := isa.Sample(cp.GeometricAltM)
		checkRel := func(field string, got, want, tol float64) {
			rel := math.Abs(got-want) / math.Abs(want)
			if rel > tol {
				t.Errorf("%s @ %.1fm %s: got %.8g, want %.8g (rel=%.2e > %.2e)",
					cp.Name, cp.GeometricAltM, field, got, want, rel, tol)
			}
		}
		checkRel("T", st.T, cp.TemperatureK, 1e-6)
		checkRel("P", st.P, cp.PressurePa, 1e-5)
		checkRel("Rho", st.Rho, cp.DensityKgM3, 1e-5)
		checkRel("a", st.SpeedOfSound, cp.SpeedOfSoundMS, 1e-6)
		checkRel("mu", st.Mu, cp.DynamicViscosity, 1e-5)
	}
}

func TestMIL310AndHumidityAndDensityAlt(t *testing.T) {
	hot := NewMIL310(MIL310Hot1Pct)
	cold := NewMIL310(MIL310Cold1Pct)
	sHot := hot.Sample(0)
	sCold := cold.Sample(0)
	if sHot.T <= T0+20 || sCold.T >= T0-20 {
		t.Fatalf("unexpected MIL-310 sea-level temps: hot=%.2f cold=%.2f", sHot.T, sCold.T)
	}
	if sHot.AltDensity <= 500.0 {
		t.Fatalf("expected high density altitude on hot day, got %.1f m", sHot.AltDensity)
	}

	isa := DefaultISA()
	dry := isa.SampleMoist(0, 0)
	wet := isa.SampleMoist(0, 1.0)
	if !(wet.Rho < dry.Rho && wet.AltDensity > dry.AltDensity) {
		t.Fatalf("moist air must be less dense than dry air: dry=%.5f wet=%.5f", dry.Rho, wet.Rho)
	}
	// Verify density altitude inversion accuracy
	s5km := isa.Sample(5000.0)
	hD := DensityAltitude(s5km.Rho)
	if math.Abs(hD-s5km.AltGeopot) > 0.05 {
		t.Fatalf("DensityAltitude mismatch: got %.3f want %.3f", hD, s5km.AltGeopot)
	}
}

func TestAirspeedConversions(t *testing.T) {
	isa := DefaultISA()
	s0 := isa.Sample(0)
	// At sea level ISA, TAS == EAS == CAS (subsonic)
	tas := 200.0
	if math.Abs(EASFromTAS(tas, s0)-tas) > 1e-6 {
		t.Fatalf("SL EAS mismatch")
	}
	if math.Abs(CASFromTAS(tas, s0)-tas) > 1e-4 {
		t.Fatalf("SL subsonic CAS mismatch: got %.4f want %.4f", CASFromTAS(tas, s0), tas)
	}
	// Supersonic CAS at sea level M=1.5 should also equal TAS
	tasSup := 1.5 * s0.SpeedOfSound
	casSup := CASFromTAS(tasSup, s0)
	if math.Abs(casSup-tasSup) > 1e-2 {
		t.Fatalf("SL supersonic CAS mismatch: got %.4f want %.4f", casSup, tasSup)
	}
}

func TestMicroburstContinuity(t *testing.T) {
	mb := Microburst{CenterN: 0, CenterE: 0, RadiusM: 800, ZStar: 200, Epsilon: 30, Lambda: 0.12}
	// Check numerical divergence div(V) = dVx/dx + dVy/dy + dVz/dz == 0
	n, e, z := 350.0, 200.0, 120.0
	h := 1e-3
	vNp := mb.Sample(n+h, e, z)
	vNm := mb.Sample(n-h, e, z)
	vEp := mb.Sample(n, e+h, z)
	vEm := mb.Sample(n, e-h, z)
	vZp := mb.Sample(n, e, z+h)
	vZm := mb.Sample(n, e, z-h)
	// Note WindNED[2] is -w_z (NED +Down), so d(w_z)/dz = -(vZp[2]-vZm[2])/(2h)
	div := (vNp[0]-vNm[0])/(2*h) + (vEp[1]-vEm[1])/(2*h) - (vZp[2]-vZm[2])/(2*h)
	if math.Abs(div) > 1e-4 {
		t.Fatalf("microburst divergence non-zero: %.3e", div)
	}
}

func TestTurbulenceDeterminismAndVariance(t *testing.T) {
	for _, model := range []TurbulenceModel{TurbDryden, TurbVonKarman} {
		cfg := TurbulenceConfig{Model: model, Severity: 1, Seed: 42}
		t1 := NewTurbulence(cfg)
		t2 := NewTurbulence(cfg)

		var sumU2, sumV2, sumW2 float64
		const steps = 40000
		const dt = 0.02
		const tas = 100.0
		const alt = 1000.0
		const span = 12.0

		for i := 0; i < steps; i++ {
			s1 := t1.Step(dt, tas, alt, span)
			s2 := t2.Step(dt, tas, alt, span)
			if s1 != s2 {
				t.Fatalf("model %d non-deterministic at step %d: %+v vs %+v", model, i, s1, s2)
			}
			sumU2 += s1.WindNED[0] * s1.WindNED[0]
			sumV2 += s1.WindNED[1] * s1.WindNED[1]
			sumW2 += s1.WindNED[2] * s1.WindNED[2]
		}
		_, _, _, sigU, sigV, sigW := t1.ScaleParams(alt)
		rmsU := math.Sqrt(sumU2 / steps)
		rmsV := math.Sqrt(sumV2 / steps)
		rmsW := math.Sqrt(sumW2 / steps)
		// Allow statistical finite-sample band (+/-25% over 800s realization)
		if math.Abs(rmsU-sigU)/sigU > 0.25 || math.Abs(rmsV-sigV)/sigV > 0.25 || math.Abs(rmsW-sigW)/sigW > 0.25 {
			t.Errorf("model %d RMS out of band: got (%.2f, %.2f, %.2f) want ~(%.2f, %.2f, %.2f)",
				model, rmsU, rmsV, rmsW, sigU, sigV, sigW)
		}
	}
}

func TestZeroAllocHotPath(t *testing.T) {
	isa := DefaultISA()
	allocsISA := testing.AllocsPerRun(1000, func() {
		_ = isa.Sample(5000.0)
	})
	if allocsISA != 0 {
		t.Fatalf("ISA.Sample allocated %.1f times/op, want 0", allocsISA)
	}
	turb := NewTurbulence(TurbulenceConfig{Model: TurbDryden, Severity: 1, Seed: 7})
	allocsTurb := testing.AllocsPerRun(1000, func() {
		_ = turb.Step(0.01, 120.0, 500.0, 11.0)
	})
	if allocsTurb != 0 {
		t.Fatalf("Turbulence.Step allocated %.1f times/op, want 0", allocsTurb)
	}
}

package cpacs_test

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/io/cpacs"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestCPACSRoundTripInvarianceRef1ThroughRef5(t *testing.T) {
	t.Parallel()

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatal(err)
	}
	b747, err := refdata.Ref2B747()
	if err != nil {
		t.Fatal(err)
	}
	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatal(err)
	}
	hale, err := refdata.Ref4HALE()
	if err != nil {
		t.Fatal(err)
	}
	stealth, err := bridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatal(err)
	}

	models := []*model.AircraftModel{c172, b747, f16, hale, stealth}
	for _, orig := range models {
		orig := orig
		t.Run(orig.Meta.ID, func(t *testing.T) {
			t.Parallel()
			xmlBytes, err := cpacs.ExportXML(orig)
			if err != nil {
				t.Fatalf("ExportXML: %v", err)
			}
			if !strings.Contains(string(xmlBytes), `<cpacs version="3.5">`) {
				t.Fatalf("missing CPACS 3.5 root element")
			}

			got, err := cpacs.ImportXML(xmlBytes)
			if err != nil {
				t.Fatalf("ImportXML: %v", err)
			}
			// Roadmap AERO-904 gate: <1e-6 invariance on SRef, BRef, CRef, wings, sweep.
			if math.Abs(got.Ref.SRef-orig.Ref.SRef) > 1e-6 {
				t.Errorf("SRef drift: got %.9f want %.9f", got.Ref.SRef, orig.Ref.SRef)
			}
			if math.Abs(got.Ref.BRef-orig.Ref.BRef) > 1e-6 {
				t.Errorf("BRef drift: got %.9f want %.9f", got.Ref.BRef, orig.Ref.BRef)
			}
			if math.Abs(got.Ref.CRef-orig.Ref.CRef) > 1e-6 {
				t.Errorf("CRef drift: got %.9f want %.9f", got.Ref.CRef, orig.Ref.CRef)
			}
			if len(got.Geometry.Wings) != len(orig.Geometry.Wings) {
				t.Fatalf("wing count mismatch: got %d want %d", len(got.Geometry.Wings), len(orig.Geometry.Wings))
			}
			for wi := range orig.Geometry.Wings {
				w0, w1 := orig.Geometry.Wings[wi], got.Geometry.Wings[wi]
				if w0.ID != w1.ID || w0.Symmetric != w1.Symmetric || len(w0.Sections) != len(w1.Sections) {
					t.Errorf("wing %q metadata/section mismatch", w0.ID)
					continue
				}
				for si := range w0.Sections {
					if math.Abs(w0.Sections[si].SweepRad-w1.Sections[si].SweepRad) > 1e-6 ||
						math.Abs(w0.Sections[si].Dihedral-w1.Sections[si].Dihedral) > 1e-6 ||
						math.Abs(w0.Sections[si].Chord-w1.Sections[si].Chord) > 1e-6 {
						t.Errorf("wing %q sec %d geometry drift", w0.ID, si)
					}
				}
			}
		})
	}
}

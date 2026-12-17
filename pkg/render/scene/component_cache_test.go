package scene

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

func TestRecalcSmoothNormalsFast_BitIdenticalToCore(t *testing.T) {
	models := []struct {
		name string
		load func() (*model.AircraftModel, error)
	}{
		{name: "b747", load: refdata.Ref2B747},
		{name: "c172", load: refdata.Ref1C172},
		{name: "hale", load: refdata.Ref4HALE},
	}

	for _, tc := range models {
		t.Run(tc.name, func(t *testing.T) {
			m := mustLoadRef(t, tc.load)
			ResetPreviewComponentCache()
			got := BuildAircraftPreviewMesh(m)
			ResetPreviewComponentCache()
			want := BuildAircraftPreviewMesh(m)

			gjscene.RecalcSmoothNormals(want, 0)
			recalcSmoothNormalsFast(got, 0)
			assertMeshBuffersBitIdentical(t, tc.name+"_default", got, want)

			gjscene.RecalcSmoothNormals(want, 42.0)
			recalcSmoothNormalsFast(got, 42.0)
			assertMeshBuffersBitIdentical(t, tc.name+"_42deg", got, want)
		})
	}
}

func TestPreviewComponentCache_ExactInvalidation(t *testing.T) {
	base := mustLoadRef(t, refdata.Ref2B747)
	defl := ControlDeflections{FlapDeg: 10, AileronDeg: 5, ElevatorDeg: -3, RudderDeg: 4}

	cases := []struct {
		name string
		edit func(m *model.AircraftModel, d *ControlDeflections)
	}{
		{"wing_chord", func(m *model.AircraftModel, _ *ControlDeflections) {
			m.Geometry.Wings[0].Sections[1].Chord += 0.35
		}},
		{"wing_twist", func(m *model.AircraftModel, _ *ControlDeflections) {
			m.Geometry.Wings[0].Sections[1].TwistRad += 0.05
		}},
		{"wing_origin", func(m *model.AircraftModel, _ *ControlDeflections) {
			m.Geometry.Wings[0].OriginCAD.X += 0.5
		}},
		{"wing_airfoil_code", func(m *model.AircraftModel, _ *ControlDeflections) {
			m.Geometry.Wings[0].Sections[0].Airfoil.Type = "naca4"
			m.Geometry.Wings[0].Sections[0].Airfoil.Code = "2415"
		}},
		{"fuselage_width", func(m *model.AircraftModel, _ *ControlDeflections) {
			mid := len(m.Geometry.Fuselages[0].Sections) / 2
			m.Geometry.Fuselages[0].Sections[mid].Width += 0.4
		}},
		{"fuselage_origin", func(m *model.AircraftModel, _ *ControlDeflections) {
			m.Geometry.Fuselages[0].OriginCAD.Z += 0.25
		}},
		{"nacelle_max_dia", func(m *model.AircraftModel, _ *ControlDeflections) {
			if len(m.Geometry.Nacelles) > 0 {
				m.Geometry.Nacelles[0].MaxDia += 0.2
			}
		}},
		{"control_flap_deg", func(_ *model.AircraftModel, d *ControlDeflections) {
			d.FlapDeg += 12.0
		}},
		{"control_selected_id", func(m *model.AircraftModel, d *ControlDeflections) {
			if len(m.Geometry.Controls) > 0 {
				d.SelectedControlID = m.Geometry.Controls[0].ID
			}
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Populate cache with unmodified base first.
			_ = BuildAircraftPreviewMeshWithControls(cloneAircraftForBench(t, base), defl)

			cp := cloneAircraftForBench(t, base)
			d := defl
			tc.edit(cp, &d)
			got := BuildAircraftPreviewMeshWithControls(cp, d)

			ResetPreviewComponentCache()
			want := BuildAircraftPreviewMeshWithControls(cp, d)
			assertMeshBuffersBitIdentical(t, tc.name, got, want)
		})
	}
}

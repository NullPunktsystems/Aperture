// Package iwb implements Aperture's Internal Weapons Bay (IWB) & Military Stores
// Packaging engine:
//   - Canonical military ordnance library (AIM-120D, AIM-260, AIM-9X, Meteor, GBU-39 SDB, GBU-31 JDAM, AGM-158 JASSM)
//   - 3D bay volumetric clearance & ejection-rail fit validation against fuselage mold line
//   - CG shift on ordnance release
//   - External pylon vs internal bay aerodynamic drag (Delta CD0) & X-band RCS trade comparison.
package iwb

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// OrdnanceSpec defines the physical, inertial, aerodynamic, and RCS properties of a military store.
type OrdnanceSpec struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Category      string  `json:"category"`        // "bvr_aam", "wvr_aam", "sdb", "jdam", "cruise_missile"
	LengthM       float64 `json:"length_m"`        // Overall length [m]
	BodyDiaM      float64 `json:"body_dia_m"`      // Fuselage diameter [m]
	FinSpanM      float64 `json:"fin_span_m"`      // Clipped/folded bay-clearance fin span [m]
	MassKg        float64 `json:"mass_kg"`         // Launch mass [kg]
	ExternalCD0A  float64 `json:"external_cd0_a"`  // External carriage parasite drag area f = CD0*S [m^2] incl. pylon
	ExternalRCSM2 float64 `json:"external_rcs_m2"` // External carriage frontal X-band RCS contribution [m^2] incl. pylon/fins
}

//go:embed data/stores.json
var storesJSON []byte

var (
	storesOnce   sync.Once
	cachedStores map[string]OrdnanceSpec
)

// OrdnanceLibrary returns Aperture's canonical military ordnance catalog (data/stores.json).
func OrdnanceLibrary() map[string]OrdnanceSpec {
	storesOnce.Do(func() {
		if err := json.Unmarshal(storesJSON, &cachedStores); err != nil {
			panic(fmt.Sprintf("iwb: invalid data/stores.json: %v", err))
		}
	})
	lib := make(map[string]OrdnanceSpec, len(cachedStores))
	for k, v := range cachedStores {
		lib[k] = v
	}
	return lib
}

// BaySpec defines a 3D Internal Weapons Bay cavity in CAD coordinates (+X aft, +Y right, +Z up).
type BaySpec struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	OriginCAD    math3d.Vec3 `json:"origin_cad"`  // Forward-center-bottom of bay [m]
	LengthM      float64     `json:"length_m"`    // Axial length (+X) [m]
	WidthM       float64     `json:"width_m"`     // Lateral width [m]
	DepthM       float64     `json:"depth_m"`     // Vertical depth (+Z) [m]
	ClearanceM   float64     `json:"clearance_m"` // Required structural & ejection-rail clearance [m] (default 0.05)
	MaxPayloadKg float64     `json:"max_payload_kg"`
}

// LoadoutEntry specifies a quantity of one ordnance type inside a bay.
type LoadoutEntry struct {
	Ordnance OrdnanceSpec `json:"ordnance"`
	Count    int          `json:"count"`
}

// FitReport summarizes 3D volumetric fit, fuselage mold-line containment, CG shift,
// and external-pylon vs internal-bay drag & RCS trade.
type FitReport struct {
	BayID                string      `json:"bay_id"`
	FitsInBay            bool        `json:"fits_in_bay"`
	FitsInFuselage       bool        `json:"fits_in_fuselage"`
	TotalOrdnanceMassKg  float64     `json:"total_ordnance_mass_kg"`
	BayVolumeM3          float64     `json:"bay_volume_m3"`
	PackingFillFraction  float64     `json:"packing_fill_fraction"`
	ReleaseCGShiftCAD    math3d.Vec3 `json:"release_cg_shift_cad_m"`  // CG shift of aircraft when bay empties
	ExternalDeltaCD0     float64     `json:"external_delta_cd0"`      // Drag penalty saved by internal carriage
	ExternalDeltaRCSM2   float64     `json:"external_delta_rcs_m2"`   // Frontal RCS saved by internal carriage [m^2]
	ExternalRCSPenaltyDB float64     `json:"external_rcs_penalty_db"` // dB increase if carried externally over cleanRCSM2
	Issues               []string    `json:"issues,omitempty"`
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec3(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

func sanitizeNonNeg(v float64) float64 {
	if !isFinite(v) || v < 0 {
		return 0
	}
	return v
}

// ValidateLoadout checks 3D ordnance fit inside bay, verifies bay containment inside
// AircraftModel's fuselage mold line, computes CG shift on release, and compares
// internal vs external carriage drag & X-band RCS.
func ValidateLoadout(m *model.AircraftModel, bay BaySpec, loadout []LoadoutEntry, cleanFrontalRCSM2 float64) FitReport {
	clr := bay.ClearanceM
	if !isFinite(clr) || clr <= 0 {
		clr = 0.05
	}
	bayL := sanitizeNonNeg(bay.LengthM)
	bayW := sanitizeNonNeg(bay.WidthM)
	bayD := sanitizeNonNeg(bay.DepthM)
	rep := FitReport{
		BayID:          bay.ID,
		FitsInBay:      true,
		FitsInFuselage: true,
		BayVolumeM3:    bayL * bayW * bayD,
	}

	usableL := bayL - 2*clr
	usableW := bayW - 2*clr
	usableD := bayD - 2*clr

	var totalMass, totalWidthNeeded, totalStoreVol, totalExtCD0A, totalExtRCS float64
	for _, entry := range loadout {
		if entry.Count <= 0 {
			continue
		}
		o := entry.Ordnance
		oMass := sanitizeNonNeg(o.MassKg)
		oExtCD0A := sanitizeNonNeg(o.ExternalCD0A)
		oExtRCS := sanitizeNonNeg(o.ExternalRCSM2)
		oLen := sanitizeNonNeg(o.LengthM)
		oFinSpan := sanitizeNonNeg(o.FinSpanM)

		totalMass += oMass * float64(entry.Count)
		totalExtCD0A += oExtCD0A * float64(entry.Count)
		totalExtRCS += oExtRCS * float64(entry.Count)
		// Store bounding volume
		totalStoreVol += oLen * oFinSpan * oFinSpan * float64(entry.Count)

		if oLen > usableL {
			rep.FitsInBay = false
			rep.Issues = append(rep.Issues, fmt.Sprintf("%s length %.2fm exceeds usable bay length %.2fm", o.ID, oLen, usableL))
		}
		if oFinSpan > usableD {
			rep.FitsInBay = false
			rep.Issues = append(rep.Issues, fmt.Sprintf("%s fin span %.2fm exceeds usable bay depth %.2fm", o.ID, oFinSpan, usableD))
		}
		// Side-by-side rail width check (for compact SDBs, 2-deep tandem allowed if 2*L <= usableL)
		lanes := entry.Count
		if 2.0*oLen+clr <= usableL && entry.Count >= 2 {
			lanes = (entry.Count + 1) / 2
		}
		totalWidthNeeded += float64(lanes) * (oFinSpan + 0.04)
	}

	if totalWidthNeeded > usableW {
		rep.FitsInBay = false
		rep.Issues = append(rep.Issues, fmt.Sprintf("loadout lateral width %.2fm exceeds usable bay width %.2fm", totalWidthNeeded, usableW))
	}
	if isFinite(bay.MaxPayloadKg) && bay.MaxPayloadKg > 0 && totalMass > bay.MaxPayloadKg {
		rep.FitsInBay = false
		rep.Issues = append(rep.Issues, fmt.Sprintf("loadout mass %.0f kg exceeds bay structural limit %.0f kg", totalMass, bay.MaxPayloadKg))
	}
	rep.TotalOrdnanceMassKg = totalMass
	if rep.BayVolumeM3 > 0 && isFinite(totalStoreVol) {
		rep.PackingFillFraction = totalStoreVol / rep.BayVolumeM3
	}

	// Fuselage mold-line containment check at bay forward & aft X stations
	if m != nil && len(m.Geometry.Fuselages) > 0 && isFinite(bay.OriginCAD.X) {
		fus := m.Geometry.Fuselages[0]
		for _, xCheck := range []float64{bay.OriginCAD.X, bay.OriginCAD.X + 0.5*bayL, bay.OriginCAD.X + bayL} {
			fw, fh := interpFuselageWH(fus, xCheck)
			if bayW > fw*0.92 {
				rep.FitsInFuselage = false
				rep.Issues = append(rep.Issues, fmt.Sprintf("bay width %.2fm exceeds fuselage mold width %.2fm at X=%.2fm", bayW, fw, xCheck))
			}
			if bayD > fh*0.85 {
				rep.FitsInFuselage = false
				rep.Issues = append(rep.Issues, fmt.Sprintf("bay depth %.2fm exceeds fuselage mold height %.2fm at X=%.2fm", bayD, fh, xCheck))
			}
		}
	}

	// Compute aircraft CG shift when bay ordnance is released
	if m != nil && totalMass > 0 && isFiniteVec3(bay.OriginCAD) {
		var acMass float64
		var acCG math3d.Vec3
		for _, mi := range m.MassItems {
			if !isFinite(mi.MassKg) || mi.MassKg <= 0 || !isFiniteVec3(mi.CGCAD) {
				continue
			}
			acMass += mi.MassKg
			acCG = acCG.Add(mi.CGCAD.Scale(mi.MassKg))
		}
		if acMass > totalMass+1e-6 {
			acCG = acCG.Scale(1.0 / acMass)
			bayCG := math3d.Vec3{
				X: bay.OriginCAD.X + 0.5*bayL,
				Y: bay.OriginCAD.Y,
				Z: bay.OriginCAD.Z + 0.5*bayD,
			}
			// After release: newCG = (acMass*acCG - totalMass*bayCG) / (acMass - totalMass)
			newCG := acCG.Scale(acMass).Sub(bayCG.Scale(totalMass)).Scale(1.0 / (acMass - totalMass))
			shift := newCG.Sub(acCG)
			if isFiniteVec3(shift) {
				rep.ReleaseCGShiftCAD = shift
			}
		}
	}

	// External-pylon vs Internal-bay drag & RCS trade
	sRef := 40.0
	if m != nil && isFinite(m.Ref.SRef) && m.Ref.SRef > 0 {
		sRef = m.Ref.SRef
	}
	rep.ExternalDeltaCD0 = totalExtCD0A / sRef
	rep.ExternalDeltaRCSM2 = totalExtRCS
	if !isFinite(cleanFrontalRCSM2) || cleanFrontalRCSM2 < 1e-6 {
		cleanFrontalRCSM2 = 1e-4
	}
	rep.ExternalRCSPenaltyDB = 10.0 * math.Log10((cleanFrontalRCSM2+totalExtRCS)/cleanFrontalRCSM2)

	return rep
}

func interpFuselageWH(fus model.FuselageSpec, x float64) (w, h float64) {
	secs := fus.Sections
	if len(secs) == 0 || !isFinite(x) {
		return 0, 0
	}
	if isFinite(fus.OriginCAD.X) {
		x -= fus.OriginCAD.X
	}
	if x <= secs[0].StationX {
		return sanitizeNonNeg(secs[0].Width), sanitizeNonNeg(secs[0].Height)
	}
	if x >= secs[len(secs)-1].StationX {
		last := secs[len(secs)-1]
		return sanitizeNonNeg(last.Width), sanitizeNonNeg(last.Height)
	}
	for i := 1; i < len(secs); i++ {
		if x <= secs[i].StationX {
			dx := secs[i].StationX - secs[i-1].StationX
			t := 0.0
			if isFinite(dx) && dx > 1e-9 {
				t = (x - secs[i-1].StationX) / dx
			}
			if !isFinite(t) || t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
			w = secs[i-1].Width + t*(secs[i].Width-secs[i-1].Width)
			h = secs[i-1].Height + t*(secs[i].Height-secs[i-1].Height)
			return sanitizeNonNeg(w), sanitizeNonNeg(h)
		}
	}
	return 0, 0
}

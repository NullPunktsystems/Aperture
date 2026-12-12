package bom

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	cadbom "github.com/NullPunktsystems/Gongjang-core/pkg/cad/bom"
)

// BuildAircraftCoreBOM converts an AircraftModel's structural, propulsion,
// systems, landing gear, and external store assemblies into Gongjang-core's
// shared deterministic BOM & mass-weighted CG rollup report.
func BuildAircraftCoreBOM(m *model.AircraftModel) (*cadbom.BOMReport, error) {
	if m == nil {
		return nil, errors.New("bom: nil AircraftModel")
	}

	prefix := strings.TrimSpace(m.Manufacturing.PartNumberPrefix)
	if prefix == "" {
		id := strings.ToUpper(strings.TrimSpace(m.Meta.ID))
		if id == "" {
			id = "AIRCRAFT"
		}
		prefix = "AS-" + id
	}
	matl := strings.TrimSpace(m.Structure.MaterialSpec)
	if matl == "" {
		matl = "AL 7075-T651 AMS 4078"
	}

	entries := make([]cadbom.PartEntry, 0,
		len(m.Geometry.Fuselages)+len(m.Geometry.Wings)+
			len(m.Geometry.Nacelles)+len(m.Propulsion)+
			len(m.Geometry.Stores)+len(m.MassItems))

	for i, f := range m.Geometry.Fuselages {
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = fmt.Sprintf("Fuselage %d", i+1)
		}
		cgX := f.OriginCAD.X
		length := 4.0
		maxW, maxH := 1.0, 1.0
		if len(f.Sections) > 0 {
			minX, maxX := f.Sections[0].StationX, f.Sections[0].StationX
			for _, s := range f.Sections {
				if finiteVal(s.StationX) {
					if s.StationX < minX {
						minX = s.StationX
					}
					if s.StationX > maxX {
						maxX = s.StationX
					}
				}
				if finiteVal(s.Width) && math.Abs(s.Width) > maxW {
					maxW = math.Abs(s.Width)
				}
				if finiteVal(s.Height) && math.Abs(s.Height) > maxH {
					maxH = math.Abs(s.Height)
				}
			}
			cgX = f.OriginCAD.X + 0.5*(minX+maxX)
			if maxX-minX > 0.2 {
				length = maxX - minX
			}
		}
		estMass := math.Max(25.0, length*(maxW+maxH)*18.0)
		if f.IsCanopy() {
			estMass = math.Max(15.0, length*maxW*12.0)
		}
		entries = append(entries, cadbom.PartEntry{
			RefDes:        fmt.Sprintf("FUS-%02d", i+1),
			PartNumber:    fmt.Sprintf("%s-53-%03d", prefix, (i+1)*10),
			Manufacturer:  "Aperture Airframe Works",
			Category:      "Airframe",
			Description:   fmt.Sprintf("Fuselage Assembly - %s (%s)", name, matl),
			Quantity:      1,
			UnitMassKG:    estMass,
			UnitCostEUR:   estMass * 420.0,
			CenterOfMassM: safeVec3(cgX, f.OriginCAD.Y, f.OriginCAD.Z),
			Compliance:    []string{"AS9100", "MIL-STD-1530D"},
		})
	}

	for i, w := range m.Geometry.Wings {
		name := strings.TrimSpace(w.Name)
		if name == "" {
			name = fmt.Sprintf("Wing %d", i+1)
		}
		cat := "Wing"
		ata := 57
		switch strings.ToLower(strings.TrimSpace(w.Role)) {
		case "hstab", "vstab", "vtail", "canard":
			cat = "Empennage"
			ata = 55
		}
		qty := 1
		if w.Symmetric {
			qty = 2
		}
		halfArea := 2.0
		cgX, cgY, cgZ := w.OriginCAD.X, w.OriginCAD.Y, w.OriginCAD.Z
		if len(w.Sections) >= 2 {
			s0, s1 := w.Sections[0], w.Sections[len(w.Sections)-1]
			span := math.Abs(s1.SpanY - s0.SpanY)
			avgC := 0.5 * (math.Abs(s0.Chord) + math.Abs(s1.Chord))
			if finiteVal(span) && finiteVal(avgC) && span*avgC > 0.1 {
				halfArea = span * avgC
			}
			cgX = w.OriginCAD.X + 0.40*math.Abs(s0.Chord)
			if !w.Symmetric {
				cgY = w.OriginCAD.Y + 0.5*(s0.SpanY+s1.SpanY)
			} else {
				cgY = 0
			}
		}
		unitMass := math.Max(18.0, halfArea*28.0)
		entries = append(entries, cadbom.PartEntry{
			RefDes:        fmt.Sprintf("WNG-%02d", i+1),
			PartNumber:    fmt.Sprintf("%s-%d-%03d", prefix, ata, (i+1)*10),
			Manufacturer:  "Aperture Airframe Works",
			Category:      cat,
			Description:   fmt.Sprintf("Lifting Surface - %s (%s)", name, matl),
			Quantity:      qty,
			UnitMassKG:    unitMass,
			UnitCostEUR:   unitMass * 550.0,
			CenterOfMassM: safeVec3(cgX, cgY, cgZ),
			Compliance:    []string{"AS9100", "MIL-STD-1530D"},
		})
	}

	for i, n := range m.Geometry.Nacelles {
		name := strings.TrimSpace(n.Name)
		if name == "" {
			name = fmt.Sprintf("Nacelle %d", i+1)
		}
		qty := 1
		cgY := n.OriginCAD.Y
		if n.Symmetric {
			qty = 2
			cgY = 0
		}
		l := math.Max(0.5, safePos(n.Length))
		d := math.Max(0.2, safePos(n.MaxDia))
		unitMass := math.Max(15.0, l*d*35.0)
		entries = append(entries, cadbom.PartEntry{
			RefDes:        fmt.Sprintf("NAC-%02d", i+1),
			PartNumber:    fmt.Sprintf("%s-54-%03d", prefix, (i+1)*10),
			Manufacturer:  "Aperture Airframe Works",
			Category:      "Propulsion",
			Description:   "Engine Nacelle - " + name,
			Quantity:      qty,
			UnitMassKG:    unitMass,
			UnitCostEUR:   unitMass * 480.0,
			CenterOfMassM: safeVec3(n.OriginCAD.X+0.5*l, cgY, n.OriginCAD.Z),
			Compliance:    []string{"AS9100"},
		})
	}

	for i, p := range m.Propulsion {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = fmt.Sprintf("Engine %d", i+1)
		}
		qty := p.Count
		if qty <= 0 {
			qty = 1
		}
		unitMass := 220.0
		if finiteVal(p.MaxThrustN) && p.MaxThrustN > 0 {
			unitMass = math.Max(45.0, p.MaxThrustN/75.0)
		}
		entries = append(entries, cadbom.PartEntry{
			RefDes:        fmt.Sprintf("ENG-%02d", i+1),
			PartNumber:    fmt.Sprintf("%s-71-%03d", prefix, (i+1)*10),
			Manufacturer:  "OEM Propulsion",
			Category:      "Propulsion",
			Description:   fmt.Sprintf("Powerplant - %s (%s)", name, p.Type),
			Quantity:      qty,
			UnitMassKG:    unitMass,
			UnitCostEUR:   unitMass * 2200.0,
			CenterOfMassM: safeVec3(p.ThrustPointCAD.X, p.ThrustPointCAD.Y, p.ThrustPointCAD.Z),
			Compliance:    []string{"AS9100", "MIL-E-5007D"},
		})
	}

	for i, st := range m.Geometry.Stores {
		name := strings.TrimSpace(st.Name)
		if name == "" {
			name = fmt.Sprintf("Store %d", i+1)
		}
		qty := 1
		cgY := st.MountCAD.Y
		if st.Symmetric {
			qty = 2
			cgY = 0
		}
		unitMass := safePos(st.MassKg)
		if unitMass <= 0 {
			unitMass = 25.0
		}
		entries = append(entries, cadbom.PartEntry{
			RefDes:        fmt.Sprintf("STR-%02d", i+1),
			PartNumber:    fmt.Sprintf("%s-94-%03d", prefix, (i+1)*10),
			Manufacturer:  "OEM Mission Systems",
			Category:      "Payload",
			Description:   "External Store - " + name,
			Quantity:      qty,
			UnitMassKG:    unitMass,
			UnitCostEUR:   unitMass * 900.0,
			CenterOfMassM: safeVec3(st.MountCAD.X, cgY, st.MountCAD.Z),
			Compliance:    []string{"AS9100", "MIL-STD-1760"},
		})
	}

	for i, mi := range m.MassItems {
		massKg := safePos(mi.MassKg)
		if massKg <= 0 {
			continue
		}
		name := strings.TrimSpace(mi.Name)
		if name == "" {
			name = strings.TrimSpace(mi.ID)
		}
		if name == "" {
			name = fmt.Sprintf("Subsystem %d", i+1)
		}
		cat := normalizeMassCategory(mi.Category)
		entries = append(entries, cadbom.PartEntry{
			RefDes:        fmt.Sprintf("SYS-%02d", i+1),
			PartNumber:    fmt.Sprintf("%s-20-%03d", prefix, (i+1)*10),
			Manufacturer:  "Aperture Systems",
			Category:      cat,
			Description:   name,
			Quantity:      1,
			UnitMassKG:    massKg,
			UnitCostEUR:   massKg * 350.0,
			CenterOfMassM: safeVec3(mi.CGCAD.X, mi.CGCAD.Y, mi.CGCAD.Z),
			Compliance:    []string{"AS9100"},
		})
	}

	return cadbom.BuildBOM(entries)
}

func normalizeMassCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "systems", "avionics":
		return "Avionics & Systems"
	case "gear", "landing_gear":
		return "Landing Gear"
	case "fuel":
		return "Fuel System"
	case "propulsion":
		return "Propulsion"
	case "payload":
		return "Payload"
	case "structure":
		return "Airframe"
	default:
		return "Systems"
	}
}

func finiteVal(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func safePos(v float64) float64 {
	if !finiteVal(v) || v < 0 {
		return 0
	}
	return v
}

func safeVec3(x, y, z float64) [3]float64 {
	var out [3]float64
	if finiteVal(x) {
		out[0] = x
	}
	if finiteVal(y) {
		out[1] = y
	}
	if finiteVal(z) {
		out[2] = z
	}
	return out
}

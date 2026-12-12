// Package bom generates indented multi-level aerospace Bills of Materials (BOM)
// with buy-to-fly ratios and process routing, plus load-driven AN/MS/NAS/Hi-Lok/
// CherryMAX fastener & grip-length schedules.
package bom

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// BOMItem represents one line in an indented multi-level production Assembly BOM.
type BOMItem struct {
	Level           int      `json:"level"`
	ItemNumber      string   `json:"item_number"`
	PartNumber      string   `json:"part_number"`
	Revision        string   `json:"revision"`
	Description     string   `json:"description"`
	QuantityPerAssy int      `json:"qty_per_assy"`
	TotalQuantity   int      `json:"total_qty"`
	MakeOrBuy       string   `json:"make_or_buy"` // "MAKE" | "BUY" | "COTS"
	MaterialSpec    string   `json:"material_spec"`
	RawStockForm    string   `json:"raw_stock_form"`
	FinishedMassKg  float64  `json:"finished_mass_kg"`
	RawStockMassKg  float64  `json:"raw_stock_mass_kg"`
	BuyToFlyRatio   float64  `json:"buy_to_fly_ratio"`
	FinishSpec      string   `json:"finish_spec"`
	ProcessRouting  []string `json:"process_routing"`
	DrawingRef      string   `json:"drawing_ref"`
	StructuralMoS   *float64 `json:"structural_mos,omitempty"`
}

// FastenerJointInput represents a structural joint load from pkg/mass.
type FastenerJointInput struct {
	JointID        string  `json:"joint_id"`
	Location       string  `json:"location"`
	ShearLoadN     float64 `json:"shear_load_n"`
	TensionLoadN   float64 `json:"tension_load_n"`
	StackupThickM  float64 `json:"stackup_thick_m"`
	MinSheetThickM float64 `json:"min_sheet_thick_m"`
	SheetMaterial  string  `json:"sheet_material"`
	BlindAccess    bool    `json:"blind_access"`
	FlushRequired  bool    `json:"flush_required"`
	FuelWetZone    bool    `json:"fuel_wet_zone"`
	Quantity       int     `json:"quantity"`
}

// FastenerEntry is one sized hardware line item in the production Fastener Schedule.
type FastenerEntry struct {
	JointID        string  `json:"joint_id"`
	Location       string  `json:"location"`
	SpecCallout    string  `json:"spec_callout"` // e.g. "HL18PB-6-4 + HL70-6"
	Family         string  `json:"family"`       // "HI-LOK" | "NAS_BOLT" | "SOLID_RIVET" | "CHERRYMAX"
	DiameterMM     float64 `json:"diameter_mm"`
	GripDash16th   int     `json:"grip_dash_16th"`
	HoleTolMM      string  `json:"hole_tol_mm"`
	MinEdgeDistMM  float64 `json:"min_edge_dist_mm"`
	MinPitchMM     float64 `json:"min_pitch_mm"`
	TorqueNm       float64 `json:"torque_nm"`
	WetSealant     bool    `json:"wet_sealant"`
	Quantity       int     `json:"quantity"`
	InteractionRat float64 `json:"interaction_ratio"`
}

// ProductionBOM holds the full indented BOM and fastener schedule.
type ProductionBOM struct {
	AircraftID     string          `json:"aircraft_id"`
	RevisionID     string          `json:"revision_id"`
	Items          []BOMItem       `json:"items"`
	Fasteners      []FastenerEntry `json:"fasteners"`
	TotalMassKg    float64         `json:"total_mass_kg"`
	AvgBuyToFly    float64         `json:"avg_buy_to_fly"`
	TotalFasteners int             `json:"total_fasteners"`
}

// SizeFastener selects an aerospace-qualified fastener, diameter, grip dash
// number (1/16" increments), hole tolerance, and installation torque from loads.
func SizeFastener(j FastenerJointInput) FastenerEntry {
	alloy := standards.LookupAlloy(j.SheetMaterial)
	tMin := math.Max(j.MinSheetThickM, 0.001)
	stackMM := math.Max(j.StackupThickM*1000.0, 2.0)

	// Standard aerospace diameters in mm (1/8", 5/32", 3/16", 1/4", 5/16", 3/8").
	diasMM := []float64{3.175, 3.969, 4.7625, 6.350, 7.9375, 9.525}
	dashCodes := []int{4, 5, 6, 8, 10, 12}

	family := "HI-LOK"
	prefix := "HL18PB"
	if j.BlindAccess {
		family = "CHERRYMAX"
		prefix = "CR3213"
		if j.FlushRequired {
			prefix = "CR3212"
		}
	} else if j.TensionLoadN > 0.35*math.Max(j.ShearLoadN, 1.0) {
		family = "NAS_BOLT"
		prefix = "NAS6604"
	} else if j.ShearLoadN < 2500.0 && stackMM < 6.0 {
		family = "SOLID_RIVET"
		prefix = "MS20470AD"
		if j.FlushRequired {
			prefix = "MS20426AD"
		}
	} else if j.FlushRequired {
		prefix = "HL19PB"
	}

	// Pick smallest diameter with shear-bearing-tension interaction <= 1.0.
	selIdx := len(diasMM) - 1
	bestIR := 1.0
	for i, dMM := range diasMM {
		areaMM2 := 0.25 * math.Pi * dMM * dMM
		pShear := areaMM2 * 655.0 // Ti-6Al-4V / A286 shear allowable ~655 MPa
		pBear := dMM * (tMin * 1000.0) * alloy.FbruMPa
		pShAllow := math.Min(pShear, pBear)
		pTenAllow := areaMM2 * 950.0
		rs := j.ShearLoadN / math.Max(pShAllow, 1.0)
		rt := j.TensionLoadN / math.Max(pTenAllow, 1.0)
		ir := rs*rs + rt*rt
		if ir <= 1.0 {
			selIdx = i
			bestIR = ir
			break
		}
		bestIR = ir
	}

	dMM := diasMM[selIdx]
	diaDash := dashCodes[selIdx]
	gripDash := int(math.Ceil(stackMM / 1.5875))
	if gripDash < 1 {
		gripDash = 1
	}

	callout := fmt.Sprintf("%s-%d-%d", prefix, diaDash, gripDash)
	torqueNm := 0.0
	switch family {
	case "HI-LOK":
		callout += fmt.Sprintf(" + HL70-%d", diaDash)
		torqueNm = 0.45 * dMM * dMM * 0.25
	case "NAS_BOLT":
		callout = fmt.Sprintf("NAS66%02d-%d + MS21042-%d", diaDash, gripDash, diaDash)
		torqueNm = 0.65 * dMM * dMM * 0.28
	}

	qty := j.Quantity
	if qty < 1 {
		qty = 1
	}
	return FastenerEntry{
		JointID:        j.JointID,
		Location:       j.Location,
		SpecCallout:    callout,
		Family:         family,
		DiameterMM:     dMM,
		GripDash16th:   gripDash,
		HoleTolMM:      fmt.Sprintf("%.3f +0.025/-0.000", dMM),
		MinEdgeDistMM:  2.0 * dMM,
		MinPitchMM:     4.0 * dMM,
		TorqueNm:       torqueNm,
		WetSealant:     j.FuelWetZone,
		Quantity:       qty,
		InteractionRat: bestIR,
	}
}

// Generate builds a complete indented multi-level BOM & fastener schedule from an AircraftModel.
func Generate(m *model.AircraftModel, joints []FastenerJointInput) ProductionBOM {
	if m == nil {
		return ProductionBOM{}
	}
	prefix := m.Manufacturing.PartNumberPrefix
	if prefix == "" {
		prefix = "AS-" + strings.ToUpper(m.Meta.ID)
	}
	matl := m.Structure.MaterialSpec
	if matl == "" {
		matl = "AL 7075-T651 AMS 4078"
	}

	mos := 0.25
	items := []BOMItem{
		{
			Level: 0, ItemNumber: "1", PartNumber: prefix + "-00-000", Revision: "A",
			Description: "TOP AIRCRAFT ASSEMBLY - " + strings.ToUpper(m.Meta.Name),
			QuantityPerAssy: 1, TotalQuantity: 1, MakeOrBuy: "MAKE",
			MaterialSpec: "ASSY", RawStockForm: "N/A", FinishSpec: "MIL-PRF-85285 TOPCOAT",
			ProcessRouting: []string{"FINAL ASSY", "RIGGING", "CMM LASER TRACKER", "QA RELEASE"},
			DrawingRef:     prefix + "-00-01-001",
		},
	}

	idx := 1
	totalMass, totalRaw := 0.0, 0.0
	for _, w := range m.Geometry.Wings {
		mass := 35.0
		raw := 140.0
		if w.Role == "main_wing" {
			mass = 120.0
			raw = 540.0
		}
		qty := 1
		if w.Symmetric {
			qty = 2
		}
		items = append(items, BOMItem{
			Level: 1, ItemNumber: fmt.Sprintf("1.%d", idx), PartNumber: fmt.Sprintf("%s-57-%03d", prefix, idx*10),
			Revision: "A", Description: "WINGBOX ASSY - " + strings.ToUpper(w.Name),
			QuantityPerAssy: qty, TotalQuantity: qty, MakeOrBuy: "MAKE",
			MaterialSpec: matl, RawStockForm: "PLATE + SHEET + EXTRUSION",
			FinishedMassKg: mass, RawStockMassKg: raw, BuyToFlyRatio: raw / mass,
			FinishSpec:     "MIL-A-8625 TYPE II + MIL-PRF-23377",
			ProcessRouting: []string{"5-AXIS CNC", "HYDROFORM", "DEBURR", "ANODIZE", "JIG ASSY"},
			DrawingRef:     prefix + "-57-03-001",
			StructuralMoS:  &mos,
		})
		totalMass += mass * float64(qty)
		totalRaw += raw * float64(qty)
		idx++
	}
	for _, f := range m.Geometry.Fuselages {
		mass, raw := 180.0, 620.0
		items = append(items, BOMItem{
			Level: 1, ItemNumber: fmt.Sprintf("1.%d", idx), PartNumber: fmt.Sprintf("%s-53-%03d", prefix, idx*10),
			Revision: "A", Description: "FUSELAGE STRUCTURE - " + strings.ToUpper(f.Name),
			QuantityPerAssy: 1, TotalQuantity: 1, MakeOrBuy: "MAKE",
			MaterialSpec: matl, RawStockForm: "BULKHEAD PLATE + AL 2024-T3 SKIN",
			FinishedMassKg: mass, RawStockMassKg: raw, BuyToFlyRatio: raw / mass,
			FinishSpec:     "MIL-DTL-5541 + MIL-PRF-23377",
			ProcessRouting: []string{"5-AXIS CNC", "STRETCH FORM", "AUTOCLAVE", "CMM", "JIG ASSY"},
			DrawingRef:     prefix + "-53-03-001",
			StructuralMoS:  &mos,
		})
		totalMass += mass
		totalRaw += raw
		idx++
	}

	if isMilitaryFighter(m) {
		radomeMass, radomeRaw := 28.0, 42.0
		ramMass, ramRaw := 95.0, 114.0
		bhMass, bhRaw := 34.0, 136.0
		items = append(items,
			BOMItem{
				Level: 1, ItemNumber: fmt.Sprintf("1.%d", idx), PartNumber: fmt.Sprintf("%s-53-801", prefix),
				Revision: "A", Description: "RADOME ASSY - X-BAND EM TRANSPARENT QUARTZ-CERAMIC",
				QuantityPerAssy: 1, TotalQuantity: 1, MakeOrBuy: "MAKE",
				MaterialSpec:   "QUARTZ/CYANATE-ESTER A-SANDWICH (EPS_R=3.8, TAN_D=0.004)",
				RawStockForm:   "PREPREG + QUARTZ HONEYCOMB CORE",
				FinishedMassKg: radomeMass, RawStockMassKg: radomeRaw, BuyToFlyRatio: radomeRaw / radomeMass,
				FinishSpec:     "MIL-C-83231 ANTI-STATIC FLUOROELASTOMER RAIN EROSION COAT",
				ProcessRouting: []string{"AUTOCLAVE", "CNC TRIM", "RF RANGE TEST (>=92% X-BAND)", "RAIN COAT"},
				DrawingRef:     prefix + "-57-05-001",
				StructuralMoS:  &mos,
			},
			BOMItem{
				Level: 1, ItemNumber: fmt.Sprintf("1.%d", idx+1), PartNumber: fmt.Sprintf("%s-51-802", prefix),
				Revision: "A", Description: "RAM COATING SYSTEM - MAGNETIC FERRITE LO ZONES (LE/CHINE/INLET)",
				QuantityPerAssy: 1, TotalQuantity: 1, MakeOrBuy: "BUY",
				MaterialSpec:   "CARBONYL-IRON / FERRITE ELASTOMERIC RAM (1.8MM, 3.6 KG/M2)",
				RawStockForm:   "TWO-PART SPRAY RAM + CONDUCTIVE SEAM FILLER",
				FinishedMassKg: ramMass, RawStockMassKg: ramRaw, BuyToFlyRatio: ramRaw / ramMass,
				FinishSpec:     "LO TOPCOAT AMS-STD-595 36118 (X-BAND ATTEN >= 15 DB)",
				ProcessRouting: []string{"SURFACE PREP", "ROBOTIC RAM SPRAY", "SAWTOOTH GAP FILL", "RF REFLECTIVITY QA"},
				DrawingRef:     prefix + "-57-05-001",
			},
			BOMItem{
				Level: 1, ItemNumber: fmt.Sprintf("1.%d", idx+2), PartNumber: fmt.Sprintf("%s-53-803", prefix),
				Revision: "A", Description: "AESA RADAR BULKHEAD & LIQUID-COOLED MOUNT (18 DEG LO CANT)",
				QuantityPerAssy: 1, TotalQuantity: 1, MakeOrBuy: "MAKE",
				MaterialSpec:   matl + " + PAO COOLANT MANIFOLD",
				RawStockForm:   "PLATE 50.8 X 950 X 950 MM",
				FinishedMassKg: bhMass, RawStockMassKg: bhRaw, BuyToFlyRatio: bhRaw / bhMass,
				FinishSpec:     "MIL-DTL-5541 CL 3 (BONDING <= 2.5 MOHM) + MIL-DTL-83528 EMI GASKET",
				ProcessRouting: []string{"5-AXIS CNC", "CMM FLATNESS 0.10MM", "CHEM FILM", "PRESSURE TEST"},
				DrawingRef:     prefix + "-27-06-001",
				StructuralMoS:  &mos,
			},
		)
		totalMass += radomeMass + ramMass + bhMass
		totalRaw += radomeRaw + ramRaw + bhRaw
		idx += 3
	}

	if len(joints) == 0 {
		joints = []FastenerJointInput{
			{JointID: "FJ-WING-ROOT", Location: "WING ROOT SPAR CAP", ShearLoadN: 18000, TensionLoadN: 2000, StackupThickM: 0.012, MinSheetThickM: 0.004, SheetMaterial: matl, FuelWetZone: true, Quantity: 48},
			{JointID: "FJ-RIB-SKIN", Location: "WING RIB TO UPPER SKIN", ShearLoadN: 1800, TensionLoadN: 0, StackupThickM: 0.004, MinSheetThickM: 0.0016, SheetMaterial: "AL 2024-T3", FlushRequired: true, FuelWetZone: true, Quantity: 240},
			{JointID: "FJ-ACCESS-BLIND", Location: "INBOARD ACCESS PANEL", ShearLoadN: 3200, TensionLoadN: 400, StackupThickM: 0.005, MinSheetThickM: 0.002, SheetMaterial: matl, BlindAccess: true, FlushRequired: true, Quantity: 36},
		}
	}

	fasteners := make([]FastenerEntry, 0, len(joints))
	totFast := 0
	for _, j := range joints {
		fe := SizeFastener(j)
		fasteners = append(fasteners, fe)
		totFast += fe.Quantity
	}

	btf := 1.0
	if totalMass > 0 {
		btf = totalRaw / totalMass
	}
	return ProductionBOM{
		AircraftID:     m.Meta.ID,
		RevisionID:     string(m.Revision),
		Items:          items,
		Fasteners:      fasteners,
		TotalMassKg:    totalMass,
		AvgBuyToFly:    btf,
		TotalFasteners: totFast,
	}
}

// ExportCSV serializes the indented BOM to deterministic CSV.
func (b ProductionBOM) ExportCSV() ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Level", "ItemNo", "PartNumber", "Rev", "Description", "QtyPerAssy", "TotalQty", "MakeBuy", "MaterialSpec", "RawStock", "FinishedKg", "RawKg", "BuyToFly", "Finish", "Routing", "DrawingRef"})
	for _, it := range b.Items {
		_ = w.Write([]string{
			fmt.Sprintf("%d", it.Level), it.ItemNumber, it.PartNumber, it.Revision, it.Description,
			fmt.Sprintf("%d", it.QuantityPerAssy), fmt.Sprintf("%d", it.TotalQuantity), it.MakeOrBuy,
			it.MaterialSpec, it.RawStockForm, fmt.Sprintf("%.3f", it.FinishedMassKg),
			fmt.Sprintf("%.3f", it.RawStockMassKg), fmt.Sprintf("%.2f", it.BuyToFlyRatio),
			it.FinishSpec, strings.Join(it.ProcessRouting, " -> "), it.DrawingRef,
		})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// ExportFastenersCSV serializes the Fastener Schedule to deterministic CSV.
func (b ProductionBOM) ExportFastenersCSV() ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"JointID", "Location", "SpecCallout", "Family", "DiaMM", "GripDash16th", "HoleTolMM", "MinEdgeMM", "MinPitchMM", "TorqueNm", "WetSealant", "Qty", "InteractionRatio"})
	for _, f := range b.Fasteners {
		_ = w.Write([]string{
			f.JointID, f.Location, f.SpecCallout, f.Family,
			fmt.Sprintf("%.3f", f.DiameterMM), fmt.Sprintf("%d", f.GripDash16th), f.HoleTolMM,
			fmt.Sprintf("%.2f", f.MinEdgeDistMM), fmt.Sprintf("%.2f", f.MinPitchMM),
			fmt.Sprintf("%.2f", f.TorqueNm), fmt.Sprintf("%t", f.WetSealant),
			fmt.Sprintf("%d", f.Quantity), fmt.Sprintf("%.4f", f.InteractionRat),
		})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// ExportJSON serializes the complete ProductionBOM to indented deterministic JSON.
func (b ProductionBOM) ExportJSON() ([]byte, error) {
	return json.MarshalIndent(b, "", "  ")
}

func isMilitaryFighter(m *model.AircraftModel) bool {
	if m == nil {
		return false
	}
	if strings.EqualFold(m.Meta.Classification, "fighter") {
		return true
	}
	for _, tag := range m.Meta.Tags {
		if strings.EqualFold(tag, "stealth") || strings.EqualFold(tag, "fighter") || strings.EqualFold(tag, "military") {
			return true
		}
	}
	return false
}

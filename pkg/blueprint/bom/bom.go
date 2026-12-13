// Package bom adapts AircraftModel assemblies to Gongjang-core/pkg/blueprint/bom
// for indented multi-level Bills of Materials and load-driven fastener schedules.
package bom

import (
	"fmt"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	corebom "github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/bom"
)

type (
	BOMItem            = corebom.BOMItem
	RevisionEntry      = corebom.RevisionEntry
	FastenerJointInput = corebom.FastenerJointInput
	FastenerEntry      = corebom.FastenerEntry
	AssemblySpec       = corebom.AssemblySpec
	VendorRollup       = corebom.VendorRollup
	ProductionBOM      = corebom.ProductionBOM
)

var SizeFastener = corebom.SizeFastener

// Generate builds a complete indented multi-level BOM & fastener schedule from an AircraftModel.
func Generate(m *model.AircraftModel, joints []FastenerJointInput) ProductionBOM {
	if m == nil {
		return ProductionBOM{}
	}
	prefix := m.Manufacturing.PartNumberPrefix
	if prefix == "" {
		id := strings.ToUpper(strings.TrimSpace(m.Meta.ID))
		if id == "" {
			id = "AIRCRAFT"
		}
		prefix = "AS-" + id
	}
	matl := m.Structure.MaterialSpec
	if matl == "" {
		matl = "AL 7075-T651 AMS 4078"
	}

	mos := 0.25
	var children []BOMItem
	idx := 1
	for _, w := range m.Geometry.Wings {
		mass, raw := 35.0, 140.0
		if w.Role == "main_wing" {
			mass, raw = 120.0, 540.0
		}
		qty := 1
		if w.Symmetric {
			qty = 2
		}
		children = append(children, BOMItem{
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
		idx++
	}
	for _, f := range m.Geometry.Fuselages {
		mass, raw := 180.0, 620.0
		children = append(children, BOMItem{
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
		idx++
	}

	if isMilitaryFighter(m) {
		children = append(children, militaryFighterBOMItems(prefix, matl, idx, mos)...)
	}

	if len(joints) == 0 {
		joints = []FastenerJointInput{
			{JointID: "FJ-WING-ROOT", Location: "WING ROOT SPAR CAP", ShearLoadN: 18000, TensionLoadN: 2000, StackupThickM: 0.012, MinSheetThickM: 0.004, SheetMaterial: matl, FuelWetZone: true, Quantity: 48},
			{JointID: "FJ-RIB-SKIN", Location: "WING RIB TO UPPER SKIN", ShearLoadN: 1800, TensionLoadN: 0, StackupThickM: 0.004, MinSheetThickM: 0.0016, SheetMaterial: "AL 2024-T3", FlushRequired: true, FuelWetZone: true, Quantity: 240},
			{JointID: "FJ-ACCESS-BLIND", Location: "INBOARD ACCESS PANEL", ShearLoadN: 3200, TensionLoadN: 400, StackupThickM: 0.005, MinSheetThickM: 0.002, SheetMaterial: matl, BlindAccess: true, FlushRequired: true, Quantity: 36},
		}
	}

	rev := string(m.Revision)
	if rev == "" {
		rev = "A"
	}
	return corebom.Generate(corebom.AssemblySpec{
		AssemblyID:       m.Meta.ID,
		Name:             m.Meta.Name,
		PartNumberPrefix: prefix,
		Revision:         rev,
		DefaultMaterial:  matl,
		TopFinishSpec:    "MIL-PRF-85285 TOPCOAT",
		TopDrawingRef:    prefix + "-00-01-001",
		TopRouting:       []string{"FINAL ASSY", "RIGGING", "CMM LASER TRACKER", "QA RELEASE"},
		Children:         children,
	}, joints)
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

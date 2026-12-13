//go:build internal_research

package bom

import "fmt"

func militaryFighterBOMItems(prefix, matl string, idx int, mos float64) []BOMItem {
	return []BOMItem{
		{
			Level: 1, ItemNumber: fmt.Sprintf("1.%d", idx), PartNumber: fmt.Sprintf("%s-53-801", prefix),
			Revision: "A", Description: "LOW-OBSERVABLE QUARTZ-EPOXY RADOME ASSEMBLY (X-BAND TRANSPARENT)",
			QuantityPerAssy: 1, TotalQuantity: 1, MakeOrBuy: "MAKE",
			MaterialSpec:   "QUARTZ/CYANATE-ESTER SANDWICH + HONEYCOMB CORE",
			RawStockForm:   "AUTOCLAVE PREPREG LAYUP",
			FinishedMassKg: 42.0, RawStockMassKg: 54.6, BuyToFlyRatio: 54.6 / 42.0,
			FinishSpec:     "RAIN-EROSION FLUOROELASTOMER + LIGHTNING DIVERTER STRIPS",
			ProcessRouting: []string{"AFP LAYUP", "AUTOCLAVE CURE", "RF BORESIGHT TEST", "CMM QA"},
			DrawingRef:     prefix + "-57-05-001",
			StructuralMoS:  &mos,
		},
		{
			Level: 1, ItemNumber: fmt.Sprintf("1.%d", idx+1), PartNumber: fmt.Sprintf("%s-51-802", prefix),
			Revision: "A", Description: "RAM COATING SYSTEM - MAGNETIC FERRITE LO ZONES (LE/CHINE/INLET)",
			QuantityPerAssy: 1, TotalQuantity: 1, MakeOrBuy: "BUY",
			MaterialSpec:   "CARBONYL-IRON / FERRITE ELASTOMERIC RAM (1.8MM, 3.6 KG/M2)",
			RawStockForm:   "TWO-PART SPRAY RAM + CONDUCTIVE SEAM FILLER",
			FinishedMassKg: 95.0, RawStockMassKg: 114.0, BuyToFlyRatio: 114.0 / 95.0,
			FinishSpec:     "LO TOPCOAT AMS-STD-595 36118 (X-BAND ATTEN >= 15 DB)",
			ProcessRouting: []string{"SURFACE PREP", "ROBOTIC RAM SPRAY", "SAWTOOTH GAP FILL", "RF REFLECTIVITY QA"},
			DrawingRef:     prefix + "-57-05-001",
		},
		{
			Level: 1, ItemNumber: fmt.Sprintf("1.%d", idx+2), PartNumber: fmt.Sprintf("%s-53-803", prefix),
			Revision: "A", Description: "AESA RADAR BULKHEAD & LIQUID-COOLED MOUNT (18 DEG LO CANT)",
			QuantityPerAssy: 1, TotalQuantity: 1, MakeOrBuy: "MAKE",
			MaterialSpec:   matl + " + PAO COOLANT MANIFOLD",
			RawStockForm:   "PLATE 50.8 X 950 X 950 MM",
			FinishedMassKg: 34.0, RawStockMassKg: 136.0, BuyToFlyRatio: 136.0 / 34.0,
			FinishSpec:     "MIL-DTL-5541 CL 3 (BONDING <= 2.5 MOHM) + MIL-DTL-83528 EMI GASKET",
			ProcessRouting: []string{"5-AXIS CNC", "CMM FLATNESS 0.10MM", "CHEM FILM", "PRESSURE TEST"},
			DrawingRef:     prefix + "-27-06-001",
			StructuralMoS:  &mos,
		},
	}
}

// Package bridge wires Aperture's real geometry kernel (pkg/geom), structural
// wingbox sizing engine (pkg/structures), and mass/inertia engine (pkg/mass)
// directly into pkg/blueprint to produce fully coupled MIL-DTL-31000B TDPs.
package bridge

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bom"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/tdp"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/geom/nurbs"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

// ExportOptions configures coupled geometry + structures + mass -> TDP export.
type ExportOptions struct {
	SheetFormat          standards.SheetFormat
	Units                standards.UnitDisplayMode
	Projection           standards.ProjectionAngle
	AllowPrototypeWaiver bool
	WindTunnelScale      float64
	SigningKey           ed25519.PrivateKey
	AirfoilPoints        int                      // Default 61
	FuselageCircPoints   int                      // Default 32
	Hardware             *hardware.HardwareLayout // Optional internal hardware layout for systems/plumbing sheets
	VehiclePlant         *vehiclesim.VehiclePlant // Optional live vehicle systems plant (defaults to steady Jet plant)
}

// ModelTDPResult bundles the finalized MIL-DTL-31000B TDP alongside the live
// evaluated geometry, watertight meshes, clash diagnostics, mass/inertia, and
// structural sizing results that drove the drawings and DFM gate.
type ModelTDPResult struct {
	Package        *blueprint.TDPPackage
	Bundle         *tdp.BundleResult
	PartPlanSheets []*vector.SheetDocument
	Wings          []*component.EvaluatedWing
	Fuselages      []*component.EvaluatedFuselage
	WingMeshes     []*mesh.PanelMesh
	Clashes        []nurbs.ClashResult
	Inertia        mass.InertiaState
	Sizing         structures.StructuralSizingResult
}

// ExportModelTDP executes the full coupled aerospace engineering-to-manufacturing
// pipeline: pkg/geom -> pkg/mass -> pkg/structures -> pkg/blueprint -> MIL-DTL-31000B TDP.
func ExportModelTDP(ctx context.Context, m *model.AircraftModel, opts ExportOptions) (*ModelTDPResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("blueprint/bridge: nil AircraftModel")
	}
	if m.Revision == "" {
		if err := m.Finalize(); err != nil {
			return nil, err
		}
	}
	nAirfoil := opts.AirfoilPoints
	if nAirfoil < 21 {
		nAirfoil = 61
	}
	nCirc := opts.FuselageCircPoints
	if nCirc < 12 {
		nCirc = 32
	}

	// 1. Evaluate exact NURBS B-Rep wings, watertight PanelMeshes, and wingbox sections.
	var evalWings []*component.EvaluatedWing
	var wingMeshes []*mesh.PanelMesh
	var brepSolids []nurbs.BRepSolid
	var mainWingbox []component.WingboxSection

	frontSpar := m.Structure.FrontSparFrac
	rearSpar := m.Structure.RearSparFrac
	if frontSpar <= 0 || frontSpar >= 0.5 {
		frontSpar = 0.18
	}
	if rearSpar <= frontSpar || rearSpar >= 0.9 {
		rearSpar = 0.65
	}

	for i, wSpec := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(wSpec, nAirfoil)
		if err != nil {
			return nil, fmt.Errorf("blueprint/bridge: evaluate wing %s: %w", wSpec.ID, err)
		}
		evalWings = append(evalWings, ew)
		brepSolids = append(brepSolids, ew.BRep)
		for _, wm := range mesh.BuildFullWingMeshes(ew, uint32(i+1), uint32(i+1)) {
			if wm != nil {
				wingMeshes = append(wingMeshes, wm)
			}
		}
		if wSpec.Role == "main_wing" || len(mainWingbox) == 0 {
			wb, err := ew.ExtractWingbox(frontSpar, rearSpar)
			if err == nil && len(wb) >= 2 {
				mainWingbox = wb
			}
		}
	}

	// 2. Evaluate exact NURBS B-Rep fuselages.
	var evalFuselages []*component.EvaluatedFuselage
	for _, fSpec := range m.Geometry.Fuselages {
		ef, err := component.EvaluateFuselage(fSpec, nCirc)
		if err != nil {
			return nil, fmt.Errorf("blueprint/bridge: evaluate fuselage %s: %w", fSpec.ID, err)
		}
		evalFuselages = append(evalFuselages, ef)
		brepSolids = append(brepSolids, ef.BRep)
	}

	// 3. Run real 3D B-Rep interference detection across independent solids.
	clashes := mesh.DetectClashes(brepSolids)

	// 4. Compute real mass & 3x3 inertia tensor from AircraftModel mass items.
	mm := &mass.MassModel{
		MAC:       math.Max(m.Ref.CRef, 0.1),
		LEMACXCAD: m.Ref.MRCCAD.X - 0.25*math.Max(m.Ref.CRef, 0.1),
	}
	for _, it := range m.MassItems {
		locI := it.InertiaKgM2
		if locI[0] == 0 && locI[4] == 0 && locI[8] == 0 && it.MassKg > 0 {
			// Fallback radius-of-gyration diagonal inertia when a lumped MassItem omits LocalI.
			rg := math.Max(0.25, 0.15*math.Max(m.Ref.BRef, 2.0))
			iDiag := it.MassKg * rg * rg
			locI[0], locI[4], locI[8] = iDiag, iDiag, iDiag
		}
		mm.Items = append(mm.Items, mass.MassItem{
			ID:       it.ID,
			Category: it.Category,
			MassKg:   it.MassKg,
			PosCAD:   it.CGCAD,
			LocalI:   locI,
			Active:   true,
		})
	}
	var inertia mass.InertiaState
	if len(mm.Items) > 0 {
		st, err := mm.Compute()
		if err != nil {
			return nil, fmt.Errorf("blueprint/bridge: mass compute: %w", err)
		}
		inertia = st
	}
	massKg := inertia.MassKg
	if math.IsNaN(massKg) || math.IsInf(massKg, 0) || massKg < 1000.0 {
		massKg = 1000.0
	}
	totalWeightN := massKg * 9.80665

	// 5. Evaluate real wingbox structural sizing via pkg/structures.
	nLimit := m.Structure.NLimitPos
	if math.IsNaN(nLimit) || math.IsInf(nLimit, 0) || nLimit <= 0 {
		nLimit = 3.8
	}
	sf := m.Structure.SafetyFactor
	if math.IsNaN(sf) || math.IsInf(sf, 0) || sf <= 0 {
		sf = 1.5
	}
	structMat := resolveStructMaterial(m.Structure.MaterialSpec)

	var sizing structures.StructuralSizingResult
	if len(mainWingbox) >= 2 {
		semiSpan := mainWingbox[len(mainWingbox)-1].SpanY
		if math.IsNaN(semiSpan) || math.IsInf(semiSpan, 0) || semiSpan < 1.0 {
			semiSpan = 1.0
		}
		// Scale structural gauges realistically with aircraft gross weight & limit load.
		loadScale := math.Sqrt(math.Max(1.0, (totalWeightN*nLimit)/45000.0))
		boxes := make([]structures.WingboxStationSpec, len(mainWingbox))
		spanLoads := make([]structures.SpanStationLoad, len(mainWingbox))
		for i, wb := range mainWingbox {
			eta := wb.SpanY / semiSpan
			taper := math.Max(0.45, 1.0-0.55*eta)
			hBox := math.Max(0.5*(wb.FrontSparH+wb.RearSparH), 0.08)
			wBox := math.Max(wb.BoxWidth, 0.25)
			boxes[i] = structures.WingboxStationSpec{
				Y:             wb.SpanY,
				BoxWidthM:     wBox,
				BoxHeightM:    hBox,
				SkinUpperM:    0.0025 * loadScale * taper,
				SkinLowerM:    0.0022 * loadScale * taper,
				SparWebFrontM: 0.0025 * loadScale * taper,
				SparWebRearM:  0.0020 * loadScale * taper,
				StringerArea:  0.00045 * loadScale * taper,
				StringerPitch: 0.14,
				RibSpacingM:   0.45,
				Material:      structMat,
			}
			// Elliptic half-wing lift distribution: integral_0^b/2 dL/dy dy = W/2.
			ellip := math.Sqrt(math.Max(0.0, 1.0-eta*eta))
			liftPerM := (2.0 * totalWeightN / (math.Pi * semiSpan)) * ellip
			spanLoads[i] = structures.SpanStationLoad{
				Y:         wb.SpanY,
				Chord:     math.Max(wb.Chord, 0.2),
				LiftPerM:  liftPerM,
				DragPerM:  0.05 * liftPerM,
				MomC4PerM: -0.04 * liftPerM * math.Max(wb.Chord, 0.2),
				MassPerM:  0.08 * (totalWeightN / 9.80665) / semiSpan * taper,
				XeaFrac:   0.38,
				XcgFrac:   0.42,
			}
		}
		diag := structures.IntegrateSpanLoads("MAIN_WING", spanLoads, nil, nLimit, 0.08, 0)
		sizing = structures.EvaluateWingbox(m.Revision, boxes, diag, sf)
	}

	// 6. Map real structural fastener joints & MoS into pkg/blueprint/bom and pkg/blueprint/dfm.
	var fastenerInputs []bom.FastenerJointInput
	for _, fj := range sizing.FastenerJoints {
		shear := fj.ShearLoadN
		if math.IsNaN(shear) || math.IsInf(shear, 0) || shear < 0 {
			shear = 0
		}
		stackup := fj.StackupGripM
		if math.IsNaN(stackup) || math.IsInf(stackup, 0) || stackup < 0.004 {
			stackup = 0.004
		}
		fastenerInputs = append(fastenerInputs, bom.FastenerJointInput{
			JointID:        fj.JointID,
			Location:       "WINGBOX " + fj.JointID,
			ShearLoadN:     math.Max(shear, 1000.0),
			TensionLoadN:   0.1 * shear,
			StackupThickM:  stackup,
			MinSheetThickM: 0.0025,
			SheetMaterial:  structMat.Name,
			FuelWetZone:    true,
			Quantity:       24,
		})
	}

	auditIn := dfm.DefaultCleanAuditInput(fmt.Sprintf("AS-%s-00-000", m.Meta.ID), m.Structure.MaterialSpec)
	if len(sizing.Spars) > 0 {
		auditIn.MinStructuralMoS = sizing.MinOverallMoS
	}
	if len(sizing.FastenerJoints) > 0 {
		minEdge := math.Inf(1)
		for _, fj := range sizing.FastenerJoints {
			if fj.EdgeDistanceM > 0 && fj.EdgeDistanceM*1000.0 < minEdge {
				minEdge = fj.EdgeDistanceM * 1000.0
				auditIn.FastenerDiaMM = fj.DiameterM * 1000.0
				auditIn.FastenerEdgeDistMM = fj.EdgeDistanceM * 1000.0
				auditIn.FastenerPitchMM = fj.PitchM * 1000.0
			}
		}
	}

	pkg, err := blueprint.ExportTDP(ctx, m, blueprint.TDPConfig{
		SheetFormat:          opts.SheetFormat,
		Units:                opts.Units,
		Projection:           opts.Projection,
		AllowPrototypeWaiver: opts.AllowPrototypeWaiver,
		DFMOverride:          &auditIn,
		FastenerJoints:       fastenerInputs,
		WindTunnelScale:      opts.WindTunnelScale,
		SigningKey:           opts.SigningKey,
		VehiclePlant:         opts.VehiclePlant,
	})
	if err != nil {
		return nil, err
	}

	// 7. Generate dedicated shop-floor per-part manufacturing plans and append
	// them to both the IDE Blueprints sheet list and the MIL-DTL-31000B TDP archive.
	partPlans, err := sheets.GeneratePartPlans(m, opts.Hardware, sheets.SheetConfig{
		Format:         opts.SheetFormat,
		Units:          opts.Units,
		Projection:     opts.Projection,
		ReleaseStatus:  pkg.DFMReport.ReleaseStatus,
		ProvenanceHash: string(pkg.ProvenanceHash),
		DFMSummary:     pkg.DFMReport.SummaryLine(),
	})
	if err != nil {
		return nil, fmt.Errorf("blueprint/bridge: generate part plans: %w", err)
	}
	if len(partPlans) > 0 {
		pkg.Sheets = append(pkg.Sheets, partPlans...)
		renumberSheets(pkg.Sheets)

		extraPayload := make(map[string][]byte, len(partPlans)*3)
		for _, doc := range partPlans {
			pdfBytes, err := vector.ExportPDFA(doc)
			if err != nil {
				return nil, fmt.Errorf("blueprint/bridge: export part plan pdf %s: %w", doc.SheetID, err)
			}
			dxfBytes, err := vector.ExportDXF(doc)
			if err != nil {
				return nil, fmt.Errorf("blueprint/bridge: export part plan dxf %s: %w", doc.SheetID, err)
			}
			svgBytes, err := vector.ExportSVG(doc)
			if err != nil {
				return nil, fmt.Errorf("blueprint/bridge: export part plan svg %s: %w", doc.SheetID, err)
			}
			extraPayload[fmt.Sprintf("01_DRAWINGS_PDF/%s.pdf", doc.SheetID)] = pdfBytes
			extraPayload[fmt.Sprintf("02_DRAWINGS_DXF/%s.dxf", doc.SheetID)] = dxfBytes
			extraPayload[fmt.Sprintf("02_DRAWINGS_DXF/%s.svg", doc.SheetID)] = svgBytes
		}
		updatedBundle, err := tdp.AppendToDeterministicZIP(pkg.Bundle, extraPayload, opts.SigningKey)
		if err != nil {
			return nil, fmt.Errorf("blueprint/bridge: append part plans to TDP: %w", err)
		}
		pkg.Bundle = updatedBundle
	}

	return &ModelTDPResult{
		Package:        pkg,
		Bundle:         pkg.Bundle,
		PartPlanSheets: partPlans,
		Wings:          evalWings,
		Fuselages:      evalFuselages,
		WingMeshes:     wingMeshes,
		Clashes:        clashes,
		Inertia:        inertia,
		Sizing:         sizing,
	}, nil
}

func resolveStructMaterial(spec string) structures.MaterialSpec {
	switch {
	case spec == "":
		return structures.MatAl7075T6
	case len(spec) >= 4 && (spec[0] == 'T' || spec[0] == 't'):
		return structures.MatTi6Al4V
	default:
		return structures.MatAl7075T6
	}
}

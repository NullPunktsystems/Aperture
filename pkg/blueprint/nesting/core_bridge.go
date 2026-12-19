// Package nesting delegates 2D sheet nesting, kerf/tab-slot contours, 3MF/STL
// shell export, and watertight section triangulation to
// Gongjang-core/pkg/blueprint/nesting, retaining Aperture's aircraft kit
// extraction, airfoil shell lofting, and 2D DXF/SVG/hot-wire exporters.
package nesting

import (
	corenest "github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/nesting"
)

var (
	ErrInvalidPart      = corenest.ErrInvalidPart
	ErrInvalidStock     = corenest.ErrInvalidStock
	ErrPartExceedsStock = corenest.ErrPartExceedsStock
	ErrOverlapDetected  = corenest.ErrOverlapDetected
	ErrInvalidHotWire   = corenest.ErrInvalidHotWire
	ErrInvalidShellSpec = corenest.ErrInvalidShellSpec
	ErrNonManifoldMesh  = corenest.ErrNonManifoldMesh

	StandardStockBalsa1000x100  = corenest.StandardStockBalsa1000x100
	StandardStockBirchPly600x300 = corenest.StandardStockBirchPly600x300
	NestKitParts                = corenest.NestKitParts
	VerifyNestPlan              = corenest.VerifyNestPlan
	PolygonsOverlapOrTooClose   = corenest.PolygonsOverlapOrTooClose
	PointInPolygon2D            = corenest.PointInPolygon2D

	PreparePartContours = corenest.PreparePartContours
	ApplyTabSlots       = corenest.ApplyTabSlots
	OffsetPolygonCCW    = corenest.OffsetPolygonCCW
	SignedPolygonArea2D = corenest.SignedPolygonArea2D

	ExportShellBinarySTL = corenest.ExportShellBinarySTL
	ExportShellASCIISTL  = corenest.ExportShellASCIISTL
	ExportShell3MF       = corenest.ExportShell3MF
	WriteShellBinarySTL  = corenest.WriteShellBinarySTL
	WriteShell3MF        = corenest.WriteShell3MF

	TriangulateWatertightSection = corenest.TriangulateWatertightSection
	ValidateWatertightMesh       = corenest.ValidateWatertightMesh

	triangulateWatertightSection = corenest.TriangulateWatertightSection
)

type (
	PartKind               = corenest.PartKind
	GrainLock              = corenest.GrainLock
	TabSlotKind            = corenest.TabSlotKind
	TabSlotSpec            = corenest.TabSlotSpec
	KitPart2D              = corenest.KitPart2D
	BaffleMode             = corenest.BaffleMode
	TriangleMM             = corenest.TriangleMM
	AlignmentFeatureReport = corenest.AlignmentFeatureReport
	MeshValidationReport   = corenest.MeshValidationReport
	ShellSectionMesh       = corenest.ShellSectionMesh
	StockSheet             = corenest.StockSheet
	PlacedPart2D           = corenest.PlacedPart2D
	NestedSheet            = corenest.NestedSheet
	NestPlan               = corenest.NestPlan

	webBand   = corenest.WebBand
	layerGrid = corenest.LayerGrid
)

const (
	PartRib          = corenest.PartRib
	PartBulkhead     = corenest.PartBulkhead
	PartFin          = corenest.PartFin
	PartFormer       = corenest.PartFormer
	PartFoamTemplate = corenest.PartFoamTemplate

	GrainFree       = corenest.GrainFree
	GrainLock0      = corenest.GrainLock0
	GrainLock0Or180 = corenest.GrainLock0Or180

	SlotNotch      = corenest.SlotNotch
	TabProjection  = corenest.TabProjection
	InteriorCutout = corenest.InteriorCutout

	BaffleDiagonalLattice = corenest.BaffleDiagonalLattice
	BaffleSparShearWebs   = corenest.BaffleSparShearWebs
	BaffleVaseSingleWall  = corenest.BaffleVaseSingleWall

	shellGridS = corenest.ShellGridS
)

package mcp

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/composite"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// UsabilityAuditCheck mirrors the PASS/FAIL check schema returned by ide.human_usability_audit.
type UsabilityAuditCheck struct {
	Name       string         `json:"name"`
	Status     string         `json:"status"` // "PASS" or "FAIL"
	Summary    string         `json:"summary"`
	Measured   map[string]any `json:"measured"`
	Thresholds map[string]any `json:"thresholds"`
}

var svgNonFiniteRe = regexp.MustCompile(`(?i)(?:^|[\s,"'=(])(?:nan|[+-]?inf)(?:$|[\s,"')\]/;])`)

// RunHumanAuditKernelChecks executes the 4 automated kernel/CAD QA gates appended
// to ide_human_usability_audit:
//  1. blank_empty_check
//  2. delete_all_zero_ghost_check
//  3. catalog_spawn_all_categories_check
//  4. blueprint_lossless_svg_check
func RunHumanAuditKernelChecks(ctx context.Context) []UsabilityAuditCheck {
	if ctx != nil && ctx.Err() != nil {
		return []UsabilityAuditCheck{
			{
				Name:    "kernel_audit_cancelled",
				Status:  "FAIL",
				Summary: fmt.Sprintf("audit cancelled: %v", ctx.Err()),
			},
		}
	}
	return []UsabilityAuditCheck{
		runBlankEmptyCheck(),
		runDeleteAllZeroGhostCheck(),
		runCatalogSpawnAllCategoriesCheck(),
		runBlueprintLosslessSVGCheck(),
	}
}

func runBlankEmptyCheck() UsabilityAuditCheck {
	blank := kinematics.NewBlankAircraft("Audit Blank", "custom")
	fusCount := len(blank.Geometry.Fuselages)
	wingCount := len(blank.Geometry.Wings)
	hwLayout := hardware.DefaultLayoutForModel(blank)
	hwCount := 0
	if hwLayout != nil {
		hwCount = len(hwLayout.Items)
	}
	rig := kinematics.DefaultRigForModel(blank)
	rigParts := 0
	if rig != nil {
		rigParts = len(rig.Parts)
	}

	passed := fusCount == 0 && wingCount == 0 && hwCount == 0 && rigParts == 0
	status := "PASS"
	if !passed {
		status = "FAIL"
	}
	return UsabilityAuditCheck{
		Name:   "blank_empty_check",
		Status: status,
		Summary: fmt.Sprintf(
			"fuselages=%d wings=%d hardware=%d rig_parts=%d",
			fusCount,
			wingCount,
			hwCount,
			rigParts,
		),
		Measured: map[string]any{
			"fuselage_count": fusCount,
			"wing_count":     wingCount,
			"hardware_count": hwCount,
			"rig_part_count": rigParts,
		},
		Thresholds: map[string]any{
			"fuselage_count": 0,
			"wing_count":     0,
			"hardware_count": 0,
			"rig_part_count": 0,
		},
	}
}

func runDeleteAllZeroGhostCheck() UsabilityAuditCheck {
	ref, err := refdata.Ref3F16()
	if err != nil {
		return UsabilityAuditCheck{
			Name:    "delete_all_zero_ghost_check",
			Status:  "FAIL",
			Summary: fmt.Sprintf("load reference F-16 failed: %v", err),
		}
	}
	m, err := ref.Clone()
	if err != nil {
		return UsabilityAuditCheck{
			Name:    "delete_all_zero_ghost_check",
			Status:  "FAIL",
			Summary: fmt.Sprintf("clone reference F-16 failed: %v", err),
		}
	}

	initialMesh := scene.BuildAircraftPreviewMesh(m)
	initialTris := initialMesh.TriangleCount()

	// Delete all fuselages, wings, and controls.
	m.Geometry.Fuselages = nil
	m.Geometry.Wings = nil
	m.Geometry.Controls = nil
	_ = m.Finalize()

	remainingMesh := scene.BuildAircraftPreviewMesh(m)
	remainingTris := remainingMesh.TriangleCount()
	rig := kinematics.DefaultRigForModel(m)
	rigParts := 0
	if rig != nil {
		rigParts = len(rig.Parts)
	}
	artMeshes := kinematics.BuildArticulatedMeshes(m, rig)
	ghostCanopyMeshes := 0
	ghostTris := 0
	for _, am := range artMeshes {
		if am.Kind == kinematics.KindCanopy {
			ghostCanopyMeshes++
		}
		if am.Mesh != nil {
			ghostTris += len(am.Mesh.Faces)
		}
	}

	passed := initialTris > 0 && remainingTris == 0 && rigParts == 0 && len(artMeshes) == 0 && ghostCanopyMeshes == 0
	status := "PASS"
	if !passed {
		status = "FAIL"
	}
	return UsabilityAuditCheck{
		Name:   "delete_all_zero_ghost_check",
		Status: status,
		Summary: fmt.Sprintf(
			"initial_tris=%d remaining_tris=%d rig_parts=%d articulated_meshes=%d ghost_canopy=%d",
			initialTris,
			remainingTris,
			rigParts,
			len(artMeshes),
			ghostCanopyMeshes,
		),
		Measured: map[string]any{
			"initial_triangles":   initialTris,
			"remaining_triangles": remainingTris,
			"rig_part_count":      rigParts,
			"articulated_meshes":  len(artMeshes),
			"ghost_canopy_meshes": ghostCanopyMeshes,
			"ghost_triangles":     ghostTris,
		},
		Thresholds: map[string]any{
			"initial_triangles_min": 1,
			"remaining_triangles":   0,
			"rig_part_count":        0,
			"articulated_meshes":    0,
			"ghost_canopy_meshes":   0,
		},
	}
}

func runCatalogSpawnAllCategoriesCheck() UsabilityAuditCheck {
	requiredCategories := []hardware.Category{
		hardware.CategoryEngine,
		hardware.CategoryInletNozzle,
		hardware.CategoryFuel,
		hardware.CategoryAvionics,
		hardware.CategoryCockpit,
		hardware.CategoryWeapons,
		hardware.CategoryGear,
	}

	entries := hardware.Catalog()
	catCounts := make(map[string]int, len(requiredCategories))
	failures := []string{}
	spawnedOK := 0
	engineChecked := 0
	totalHWTris := 0
	totalEngineTris := 0

	spawnPos := math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.0}
	for _, e := range entries {
		catCounts[string(e.Category)]++
		layout := &hardware.HardwareLayout{FuelFraction: 1.0}
		it, err := layout.AddFromCatalog(e.ID, "", spawnPos, false)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: add failed: %v", e.ID, err))
			continue
		}
		if !isFinitePositive(it.LengthM) || !isFinitePositive(it.WidthM) || !isFinitePositive(it.HeightM) {
			failures = append(failures, fmt.Sprintf("%s: invalid dims (%.3f,%.3f,%.3f)", e.ID, it.LengthM, it.WidthM, it.HeightM))
			continue
		}

		bboxes := it.InstanceBBoxes()
		if len(bboxes) == 0 || !isValidFiniteBBox(bboxes[0]) {
			failures = append(failures, fmt.Sprintf("%s: invalid item bbox", e.ID))
			continue
		}

		mb := scene.BuildHardwareMesh(*it, it.PositionCAD, 1000)
		if mb == nil || mb.TriangleCount() == 0 || !isValidFiniteBBox(mb.BBox) {
			failures = append(failures, fmt.Sprintf("%s: BuildHardwareMesh empty or non-finite", e.ID))
			continue
		}
		totalHWTris += mb.TriangleCount()

		if e.Category == hardware.CategoryEngine {
			engineChecked++
			engParts := scene.BuildEngineParts(*it, e, 1000)
			if len(engParts) == 0 {
				failures = append(failures, fmt.Sprintf("%s: BuildEngineParts returned 0 parts", e.ID))
				continue
			}
			partTris := 0
			badPart := false
			for _, ep := range engParts {
				if ep.Mesh == nil || ep.Mesh.TriangleCount() == 0 || !isValidFiniteBBox(ep.Mesh.BBox) {
					badPart = true
					break
				}
				partTris += ep.Mesh.TriangleCount()
			}
			if badPart || partTris == 0 {
				failures = append(failures, fmt.Sprintf("%s: BuildEngineParts produced empty/non-finite mesh", e.ID))
				continue
			}
			totalEngineTris += partTris
		}

		spawnedOK++
	}

	missingCats := []string{}
	for _, cat := range requiredCategories {
		if catCounts[string(cat)] == 0 {
			missingCats = append(missingCats, string(cat))
		}
	}
	sort.Strings(missingCats)

	passed := len(entries) > 0 && len(missingCats) == 0 && len(failures) == 0 && spawnedOK == len(entries)
	status := "PASS"
	if !passed {
		status = "FAIL"
	}

	sampleFailures := failures
	if len(sampleFailures) > 10 {
		sampleFailures = sampleFailures[:10]
	}

	return UsabilityAuditCheck{
		Name:   "catalog_spawn_all_categories_check",
		Status: status,
		Summary: fmt.Sprintf(
			"spawned=%d/%d categories=%d/%d engines=%d hw_tris=%d engine_tris=%d failures=%d",
			spawnedOK,
			len(entries),
			len(requiredCategories)-len(missingCats),
			len(requiredCategories),
			engineChecked,
			totalHWTris,
			totalEngineTris,
			len(failures),
		),
		Measured: map[string]any{
			"catalog_entries":        len(entries),
			"spawned_ok":             spawnedOK,
			"categories_covered":     len(requiredCategories) - len(missingCats),
			"category_counts":        catCounts,
			"missing_categories":     missingCats,
			"engine_entries_checked": engineChecked,
			"total_hw_triangles":     totalHWTris,
			"total_engine_triangles": totalEngineTris,
			"failure_count":          len(failures),
			"sample_failures":        sampleFailures,
		},
		Thresholds: map[string]any{
			"required_categories": len(requiredCategories),
			"failure_count":       0,
		},
	}
}

func runBlueprintLosslessSVGCheck() UsabilityAuditCheck {
	ref, err := refdata.Ref3F16()
	if err != nil {
		return UsabilityAuditCheck{
			Name:    "blueprint_lossless_svg_check",
			Status:  "FAIL",
			Summary: fmt.Sprintf("load reference F-16 failed: %v", err),
		}
	}
	docs := sheets.GenerateAllSets(
		ref,
		sheets.Config{
			Format:     standards.SheetFormat("ISO_A1"),
			Units:      standards.UnitsMM,
			Projection: standards.ProjectionThirdAngle,
		},
		nil,
		composite.PlyBook{},
	)
	if len(docs) == 0 {
		return UsabilityAuditCheck{
			Name:    "blueprint_lossless_svg_check",
			Status:  "FAIL",
			Summary: "sheets.GenerateAllSets returned 0 sheets",
		}
	}

	svgBytes, err := vector.ExportSVG(docs[0])
	if err != nil {
		return UsabilityAuditCheck{
			Name:    "blueprint_lossless_svg_check",
			Status:  "FAIL",
			Summary: fmt.Sprintf("vector.ExportSVG failed: %v", err),
		}
	}
	svgStr := string(svgBytes)

	hasSVGOpen := strings.Contains(svgStr, "<svg")
	hasSVGClose := strings.Contains(svgStr, "</svg>")
	requiredGroups := []string{
		`<g id="outline">`,
		`<g id="stations">`,
		`<g id="dimensions">`,
		`<g id="titleblock">`,
	}
	missingGroups := []string{}
	for _, grp := range requiredGroups {
		if !strings.Contains(svgStr, grp) {
			missingGroups = append(missingGroups, grp)
		}
	}
	nonFiniteMatches := svgNonFiniteRe.FindAllString(svgStr, 10)
	nanOrInfCount := len(nonFiniteMatches)

	passed := hasSVGOpen && hasSVGClose && len(missingGroups) == 0 && nanOrInfCount == 0
	status := "PASS"
	if !passed {
		status = "FAIL"
	}
	return UsabilityAuditCheck{
		Name:   "blueprint_lossless_svg_check",
		Status: status,
		Summary: fmt.Sprintf(
			"svg_bytes=%d groups=%d/%d non_finite=%d",
			len(svgBytes),
			len(requiredGroups)-len(missingGroups),
			len(requiredGroups),
			nanOrInfCount,
		),
		Measured: map[string]any{
			"svg_bytes":       len(svgBytes),
			"has_svg_root":    hasSVGOpen && hasSVGClose,
			"groups_present":  len(requiredGroups) - len(missingGroups),
			"missing_groups":  missingGroups,
			"non_finite_hits": nanOrInfCount,
		},
		Thresholds: map[string]any{
			"has_svg_root":    true,
			"groups_present":  len(requiredGroups),
			"non_finite_hits": 0,
		},
	}
}

func mergeKernelAuditChecks(out map[string]any, kernelChecks []UsabilityAuditCheck) {
	if out == nil || len(kernelChecks) == 0 {
		return
	}

	existingChecks := []any{}
	if raw, ok := out["checks"].([]any); ok {
		existingChecks = append(existingChecks, raw...)
	}

	kernelPassed := 0
	for _, kc := range kernelChecks {
		if kc.Status == "PASS" {
			kernelPassed++
		}
		existingChecks = append(existingChecks, kc)
	}
	out["checks"] = existingChecks

	basePassed := mapIntValue(out["passed_checks"])
	baseTotal := mapIntValue(out["total_checks"])
	out["passed_checks"] = basePassed + kernelPassed
	out["total_checks"] = baseTotal + len(kernelChecks)

	ipcPass := true
	if v, ok := out["overall_pass"].(bool); ok {
		ipcPass = v
	}
	out["overall_pass"] = ipcPass && kernelPassed == len(kernelChecks)
}

func mapIntValue(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	default:
		return 0
	}
}

func isFinitePositive(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}

func isValidFiniteBBox(bb math3d.BBox3) bool {
	if bb.IsEmpty() {
		return false
	}
	vals := [6]float64{bb.Min.X, bb.Min.Y, bb.Min.Z, bb.Max.X, bb.Max.Y, bb.Max.Z}
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return bb.Max.X > bb.Min.X && bb.Max.Y > bb.Min.Y && bb.Max.Z > bb.Min.Z
}

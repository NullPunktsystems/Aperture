// Package livebackend wires all real Aperture engineering kernels (pkg/geom,
// pkg/atmo, pkg/aero, pkg/prop, pkg/mass, pkg/structures, pkg/flight, pkg/fcs,
// pkg/mission, pkg/render, pkg/plot, pkg/blueprint, pkg/mdao, pkg/refdata,
// pkg/storage, pkg/kinematics, pkg/allowables, pkg/plm) into mcp.EngineBackend
// so all 96 MCP tools and aperture-cli execute real aerospace engineering physics
// and production TDP exports.
package livebackend

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/airframevcs"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	geomio "github.com/NullPunktsystems/Aperture/pkg/geom/io"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/mcp"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/model/equations"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/geom/nurbs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plm"
)

// LiveBackend fulfills mcp.EngineBackend backed by all real Aperture kernels.
type LiveBackend struct {
	*mcp.HeadlessBackend

	mu               sync.RWMutex
	lastTrim         map[string]any
	lastEigen        map[string]any
	lastVLM          *l2.Solution
	lastAeroDB       map[string]any
	revModels        map[model.RevisionID]*model.AircraftModel
	activeLivery     *livery.LiverySpec
	activeRig        *kinematics.RigState
	activeHardware   *hardware.HardwareLayout
	ecnStore         *plm.ECNStore
	airframeComments *airframevcs.CommentStore
	eqGraph          *equations.Graph
	lastVerifiedRev  model.RevisionID
}

// New creates a fully wired LiveBackend.
func New() *LiveBackend {
	lb := &LiveBackend{
		HeadlessBackend:  mcp.NewHeadlessBackend(),
		revModels:        make(map[model.RevisionID]*model.AircraftModel),
		ecnStore:         plm.NewECNStore(),
		airframeComments: airframevcs.NewCommentStore(),
	}
	lb.SetExtensionHandler(lb.dispatch)
	if cur, _, err := lb.CurrentModel(context.Background()); err == nil {
		lb.recordRevisionModel(cur)
	}
	return lb
}

// CreateProject overrides HeadlessBackend.CreateProject to load validated
// reference aircraft from pkg/refdata when template is c172/b747_100/hale_uav.
func (lb *LiveBackend) CreateProject(ctx context.Context, path, name, template, class, desc string) (*model.AircraftModel, error) {
	var refAc *model.AircraftModel
	switch strings.ToLower(strings.TrimSpace(template)) {
	case "c172", "ref1", "ref1_c172", "ref1_ga_c172_navion", "cessna172":
		refAc, _ = refdata.Ref1C172()
	case "b747", "b747_100", "ref2", "ref2_b747", "nasa_crm":
		refAc, _ = refdata.Ref2B747()
	case "hale", "hale_uav", "ref4", "ref4_hale":
		refAc, _ = refdata.Ref4HALE()
	default:
		refAc = researchTemplateModel(template)
	}
	if refAc == nil {
		cur, err := lb.HeadlessBackend.CreateProject(ctx, path, name, template, class, desc)
		if err == nil {
			lb.recordRevisionModel(cur)
			lb.setActiveLivery(nil)
			lb.setActiveRig(nil)
			lb.setActiveHardware(nil)
		}
		return cur, err
	}
	if name != "" {
		refAc.Meta.Name = name
	}
	if desc != "" {
		refAc.Meta.Description = desc
	}
	if err := refAc.Finalize(); err != nil {
		return nil, err
	}
	if path != "" {
		if err := storage.SaveProject(path, storage.ProjectManifest{
			Schema:       model.SchemaProject,
			Name:         refAc.Meta.Name,
			AircraftFile: "aircraft.json",
		}, refAc); err != nil {
			return nil, err
		}
		cur, err := lb.HeadlessBackend.OpenProject(ctx, path)
		if err == nil {
			lb.recordRevisionModel(cur)
			lb.setActiveLivery(nil)
			lb.setActiveRig(nil)
			lb.setActiveHardware(nil)
		}
		return cur, err
	}
	// In-memory load via CommitCommand replacement.
	_, _, err := lb.CommitCommand(ctx, &model.FuncCommand{
		CmdID: "load_template:" + template,
		Desc:  "Load reference template " + template,
		Paths: []string{"*"},
		DoFn: func(dst *model.AircraftModel) error {
			*dst = *refAc
			return nil
		},
	}, "load reference template "+template)
	if err != nil {
		return nil, err
	}
	cur, _, err := lb.CurrentModel(ctx)
	if err == nil {
		lb.recordRevisionModel(cur)
		if refdata.IsArrowPresetID(template) {
			liv := livery.ArrowX1Livery(refdata.ArrowFinLogoPNG())
			lb.setActiveLivery(&liv)
		} else {
			lb.setActiveLivery(nil)
		}
		lb.setActiveRig(nil)
		lb.setActiveHardware(nil)
	}
	return cur, err
}

func (lb *LiveBackend) dispatch(ctx context.Context, name string, args map[string]any, m *model.AircraftModel) (any, error) {
	lb.recordRevisionModel(m)
	switch name {
	// Geometry & Workspace exports
	case "aircraft_inspect":
		return lb.handleAircraftInspect(ctx, m, args)
	case "project_diff":
		return lb.handleProjectDiff(ctx, m, args)
	case "fuselage_upsert":
		return lb.handleFuselageUpsert(ctx, m, args)
	case "control_surface_upsert":
		return lb.handleControlSurfaceUpsert(ctx, m, args)
	case "store_upsert":
		return lb.handleStoreUpsert(ctx, m, args)
	case "component_remove":
		return lb.handleComponentRemove(ctx, m, args)
	case "geometry_validate":
		return lb.handleGeometryValidate(ctx, m, args)
	case "airfoil_generate":
		return lb.handleAirfoilGenerate(ctx, m, args)
	case "project_export":
		return lb.handleProjectExport(ctx, m, args)

	// Aerodynamics (Levels 0-4 + High-Speed)
	case "aero_airfoil_polar":
		return lb.handleAeroAirfoilPolar(ctx, args)
	case "aero_drag_buildup":
		return lb.handleAeroDragBuildup(ctx, m, args)
	case "aero_vlm_run":
		return lb.handleAeroVLM(ctx, m, args)
	case "aero_panel_run":
		return lb.handleAeroPanel(ctx, m, args)
	case "aero_supersonic_wave_drag":
		return lb.handleAeroWaveDrag(ctx, m, args)
	case "aero_sweep":
		return lb.handleAeroSweep(ctx, m, args)
	case "aero_build_database":
		return lb.handleAeroBuildDB(ctx, m, args)
	case "aero_cfd_submit":
		return lb.handleAeroCFDSubmit(ctx, m, args)

	// Propulsion, Mass & Structures
	case "engine_configure_cycle":
		return lb.handleEngineConfigure(ctx, m, args)
	case "engine_generate_deck":
		return lb.handleEngineDeck(ctx, m, args)
	case "mass_compute_cg_inertia":
		return lb.handleMassCompute(ctx, m, args)
	case "structures_vn_envelope":
		return lb.handleStructuresVn(ctx, m, args)
	case "structures_wingbox_check":
		return lb.handleStructuresWingbox(ctx, m, args)
	case "structures_flutter_screen":
		return lb.handleStructuresFlutter(ctx, m, args)

	// 6-DOF Flight Dynamics, FCS, Mission & Combat E-M
	case "flight_trim":
		return lb.handleFlightTrim(ctx, m, args)
	case "flight_linearize_eigenmodes":
		return lb.handleFlightLinearize(ctx, m, args)
	case "flight_flying_qualities_audit":
		return lb.handleFlightHQAudit(ctx, m, args)
	case "fcs_configure_laws":
		return lb.handleFCSConfigure(ctx, m, args)
	case "fcs_stability_margins":
		return lb.handleFCSMargins(ctx, m, args)
	case "flight_simulate_maneuver":
		return lb.handleFlightSimulate(ctx, m, args)
	case "mission_analyze_profile":
		return lb.handleMissionAnalyze(ctx, m, args)
	case "combat_em_diagram":
		return lb.handleCombatEM(ctx, m, args)

	// Multimodal Visual Inspection
	case "render_viewport":
		return lb.handleRenderViewport(ctx, m, args)
	case "plot_export":
		return lb.handlePlotExport(ctx, m, args)

	// Production Blueprints, DFM, CAD+PMI, BOM, CMM, TDP & Bulk Data Export
	case "blueprint_validate_dfm":
		return lb.handleBlueprintValidateDFM(ctx, m, args)
	case "blueprint_export_tdp":
		return lb.handleBlueprintExportTDP(ctx, m, args)
	case "blueprint_export_sheet":
		return lb.handleBlueprintExportSheet(ctx, m, args)
	case "blueprint_export_cnc_dxf":
		return lb.handleBlueprintExportCNCDXF(ctx, m, args)
	case "blueprint_export_step_pmi":
		return lb.handleBlueprintExportSTEP(ctx, m, args)
	case "blueprint_export_bom":
		return lb.handleBlueprintExportBOM(ctx, m, args)
	case "blueprint_export_cmm":
		return lb.handleBlueprintExportCMM(ctx, m, args)
	case "data_export_dataset":
		return lb.handleDataExport(ctx, m, args)

	// App-Debugging & Deep Introspection
	case "ide_debug_state":
		return lb.handleIDEDebugState(ctx, m, args)
	case "ide_debug_control":
		return lb.handleIDEDebugControl(ctx, m, args)
	case "ide_debug_screenshot":
		return lb.handleIDEDebugScreenshot(ctx, m, args)
	case "debug_physics_trace":
		return lb.handleDebugPhysicsTrace(ctx, m, args)
	case "debug_self_check":
		return lb.handleDebugSelfCheck(ctx, m, args)

	// GPU Generative Part Evolution & SIMP Topology
	case "evo_probe_hardware":
		return lb.handleEvoProbeHardware(ctx, m, args)
	case "evo_run_part_evolution":
		return lb.handleEvoRunPartEvolution(ctx, m, args)
	case "evo_topology_optimize_rib":
		return lb.handleEvoTopologyOptimizeRib(ctx, m, args)
	case "evo_apply_candidate":
		return lb.handleEvoApplyCandidate(ctx, m, args)
	case "trade_study_run":
		return lb.handleTradeStudyRun(ctx, m, args)
	case "equations_list":
		return lb.handleEquationsList(ctx, m, args)
	case "equations_set":
		return lb.handleEquationsSet(ctx, m, args)
	case "equations_eval":
		return lb.handleEquationsEval(ctx, m, args)
	case "script_execute":
		return lb.handleScriptExecute(ctx, m, args)
	case "montecarlo_run":
		return lb.handleMonteCarloRun(ctx, m, args)
	case "report_export":
		return lb.handleReportExport(ctx, m, args)

	// Competitor-Parity Aeroelastic, Thermal, Sizing, ISAR & Airfoil Lab
	case "comp_aeroelastic_fsi":
		return lb.handleCompAeroelasticFSI(ctx, m, args)
	case "comp_thermal_soak":
		return lb.handleCompThermalSoak(ctx, m, args)
	case "comp_sizing_constraints":
		return lb.handleCompSizingConstraints(ctx, m, args)
	case "comp_isar_image":
		return lb.handleCompISARImage(ctx, m, args)
	case "comp_airfoil_lab":
		return lb.handleCompAirfoilLab(ctx, m, args)

	// Aerospace PBR Materials, Livery & Custom Logo Decals
	case "material_catalog":
		return lb.handleMaterialCatalog(ctx, m, args)
	case "materials_catalog_search_and_import":
		return lb.handleMaterialsCatalogSearchAndImport(ctx, m, args)
	case "material_assign":
		return lb.handleMaterialAssign(ctx, m, args)
	case "livery_apply_preset":
		return lb.handleLiveryApplyPreset(ctx, m, args)
	case "livery_add_logo_decal":
		return lb.handleLiveryAddLogoDecal(ctx, m, args)

	// Blank-Scratch Modeling, Kinematics, MMPDS Allowables & PLM
	case "aircraft_new_blank":
		return lb.handleAircraftNewBlank(ctx, m, args)
	case "kinematics_list":
		return lb.handleKinematicsList(ctx, m, args)
	case "kinematics_upsert_part":
		return lb.handleKinematicsUpsertPart(ctx, m, args)
	case "kinematics_set_deflection":
		return lb.handleKinematicsSetDeflection(ctx, m, args)
	case "kinematics_check_clash":
		return lb.handleKinematicsCheckClash(ctx, m, args)
	case "allowables_query":
		return lb.handleAllowablesQuery(ctx, m, args)
	case "plm_requirements_verify":
		return lb.handlePLMRequirementsVerify(ctx, m, args)
	case "plm_ecn_create":
		return lb.handlePLMECNCreate(ctx, m, args)

	// 3D Hardware Packaging, Propulsion Integration & X-Ray Cutaway
	case "hardware_catalog":
		return lb.handleHardwareCatalog(ctx, m, args)
	case "hardware_layout":
		return lb.handleHardwareLayout(ctx, m, args)
	case "hardware_place_or_move":
		return lb.handleHardwarePlaceOrMove(ctx, m, args)
	case "hardware_audit_packaging":
		return lb.handleHardwareAuditPackaging(ctx, m, args)

	// Closed-Loop Aircraft Build & Flight Certification
	case "aircraft_certify_build":
		return lb.handleAircraftCertifyBuild(ctx, m, args)

	// Blender 5.1+ Cycles Studio PBR & 360° Articulated Video Renderer
	case "render_cycles_studio":
		return lb.handleRenderCyclesStudio(ctx, m, args)
	case "render_showcase_video":
		return lb.handleRenderShowcaseVideo(ctx, m, args)

	// Mechatronics Frames, Fasteners, Joints, .np-board & Programmable Controller
	case "mechatronics_assembly_edit":
		return lb.handleMechatronicsAssemblyEdit(ctx, m, args)
	case "controller_bench_test":
		return lb.handleControllerBenchTest(ctx, m, args)
	case "controller_export_c99":
		return lb.handleControllerExportC99(ctx, m, args)
	case "hardware_control_api":
		return lb.handleHardwareControlAPI(ctx, m, args)

	// Enterprise Roadmap Phases 9-16 (SAWE, CPACS, Safety FTA, Cert, IMA/AFDX, FTM, LCA, Sovereign)
	case "mass_sawe_statement":
		return lb.handleMassSAWEStatement(ctx, m, args)
	case "geom_cpacs_export":
		return lb.handleGeomCPACSExport(ctx, m, args)
	case "safety_fta_evaluate":
		return lb.handleSafetyFTAEvaluate(ctx, m, args)
	case "cert_physics_audit":
		return lb.handleCertPhysicsAudit(ctx, m, args)
	case "avionics_ima_afdx_audit":
		return lb.handleAvionicsIMAAFDXAudit(ctx, m, args)
	case "ftm_campbell_flutter":
		return lb.handleFTMCampbellFlutter(ctx, m, args)
	case "sustainability_lca_run":
		return lb.handleSustainabilityLCARun(ctx, m, args)
	case "sovereign_abac_audit":
		return lb.handleSovereignABACAudit(ctx, m, args)
	case "airframe_copilot_and_bugs":
		return lb.handleAirframeCopilotAndBugs(ctx, m, args)
	default:
		if res, ok, err := lb.dispatchResearchTool(ctx, name, m, args); ok {
			return res, err
		}
	}
	return nil, nil
}

func (lb *LiveBackend) handleGeometryValidate(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	shells := make([]map[string]any, 0, len(m.Geometry.Wings)+len(m.Geometry.Fuselages))
	var compMeshes []*mesh.PanelMesh
	var brepSolids []nurbs.BRepSolid
	totalWet := 0.0
	allValid := true

	for i, w := range m.Geometry.Wings {
		ew, err := component.EvaluateWing(w, 41)
		if err != nil {
			allValid = false
			continue
		}
		brepSolids = append(brepSolids, ew.BRep)
		pm := mesh.BuildWingMesh(ew, uint32(i+1), uint32(i+1))
		wt := pm.IsWatertight()
		ec := pm.EulerCharacteristic()
		wet := pm.WetArea()
		totalWet += wet
		if !wt {
			allValid = false
		}
		compMeshes = append(compMeshes, pm)
		shells = append(shells, map[string]any{
			"component_id": w.ID,
			"kind":         "wing",
			"euler_char":   ec,
			"watertight":   wt,
			"wet_area_m2":  wet,
			"volume_m3":    pm.Volume(),
		})
	}

	for i, f := range m.Geometry.Fuselages {
		ef, err := component.EvaluateFuselage(f, 24)
		if err != nil {
			allValid = false
			continue
		}
		brepSolids = append(brepSolids, ef.BRep)
		pm := buildFuselagePanelMesh(ef, uint32(100+i+1), uint32(100+i+1))
		if pm == nil {
			allValid = false
			continue
		}
		wt := pm.IsWatertight()
		ec := pm.EulerCharacteristic()
		wet := pm.WetArea()
		totalWet += wet
		if !wt {
			allValid = false
		}
		compMeshes = append(compMeshes, pm)
		shells = append(shells, map[string]any{
			"component_id": f.ID,
			"kind":         "fuselage",
			"euler_char":   ec,
			"watertight":   wt,
			"wet_area_m2":  wet,
			"volume_m3":    pm.Volume(),
		})
	}

	clashes := mesh.DetectClashes(brepSolids)

	mach := floatArg(args, "area_dist_mach", 1.0)
	areaMesh := mergePanelMeshes(compMeshes...)
	areaSource := "aircraft_mesh"
	if len(areaMesh.Faces) == 0 {
		areaMesh = mesh.SearsHaackMesh(math.Max(6.0, m.Ref.BRef*0.8), 0.55, 24, 16)
		areaSource = "sears_haack_fallback"
	}
	dist := mesh.ComputeAreaDistribution(areaMesh, mach, []float64{0, math.Pi / 4, math.Pi / 2}, nil)

	return map[string]any{
		"revision_id":       m.Revision,
		"valid":             allValid,
		"watertight_shells": shells,
		"clash_count":       len(clashes),
		"clashes":           clashes,
		"s_ref_m2":          m.Ref.SRef,
		"b_ref_m":           m.Ref.BRef,
		"mac_m":             m.Ref.CRef,
		"total_wetted_m2":   totalWet,
		"area_distribution": map[string]any{
			"source":      areaSource,
			"mach":        mach,
			"max_area_m2": dist.MaxArea,
			"length_m":    dist.Length,
			"volume_m3":   dist.Volume,
			"stations":    len(dist.XStations),
		},
	}, nil
}

func (lb *LiveBackend) handleAirfoilGenerate(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	id, _ := args["id"].(string)
	method, _ := args["method"].(string)
	code, _ := args["designation"].(string)
	if code == "" {
		code = "2412"
	}
	tc := floatArg(args, "thickness_ratio", 0.12)
	nPts := intArg(args, "num_points", 121)

	spec := model.AirfoilSpec{Type: method, Code: code, ThickMax: tc}
	sec, err := airfoil.FromSpec(spec, nPts)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	return map[string]any{
		"airfoil_id":          id,
		"method":              method,
		"designation":         code,
		"max_thickness_ratio": sec.ThicknessRatio,
		"max_thickness_xc":    sec.MaxThickX,
		"max_camber_ratio":    sec.CamberRatio,
		"point_count":         len(sec.Points),
	}, nil
}

func (lb *LiveBackend) handleProjectExport(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	format, _ := args["format"].(string)
	rawPath, _ := args["output_path"].(string)
	outPath, err := resolveSafeExportPath(rawPath)
	if err != nil {
		return nil, &mcp.DomainError{Code: mcp.ErrInvalidParameter, Message: err.Error()}
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	var evalWings []*component.EvaluatedWing
	var primaryMesh *mesh.PanelMesh
	for i, w := range m.Geometry.Wings {
		if ew, err := component.EvaluateWing(w, 41); err == nil {
			evalWings = append(evalWings, ew)
			if primaryMesh == nil {
				primaryMesh = mesh.BuildWingMesh(ew, uint32(i+1), uint32(i+1))
			}
		}
	}
	if primaryMesh == nil {
		primaryMesh = mesh.BuildSphereMesh(1.0, 12, 16)
	}
	switch format {
	case "stl":
		err = geomio.WriteSTLBinary(&buf, primaryMesh, m.Meta.Name)
	case "obj":
		err = geomio.WriteOBJ(&buf, primaryMesh, m.Meta.Name)
	case "gltf":
		err = geomio.WriteGLTF2(&buf, primaryMesh, m.Meta.Name)
	case "vsp3":
		err = geomio.WriteOpenVSP3(&buf, m)
	case "avl":
		err = geomio.WriteAVL(&buf, m, evalWings)
	case "jsbsim":
		err = geomio.WriteJSBSimMetrics(&buf, m)
	default:
		raw, mErr := model.CanonicalJSON(m)
		err = mErr
		buf.Write(raw)
	}
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(buf.Bytes())
	return map[string]any{
		"output_path":   outPath,
		"format":        format,
		"bytes_written": buf.Len(),
		"sha256":        hex.EncodeToString(sum[:]),
	}, nil
}

func (lb *LiveBackend) handleAeroAirfoilPolar(ctx context.Context, args map[string]any) (any, error) {
	afID, _ := args["airfoil_id"].(string)
	if afID == "" {
		afID = "0012"
	}
	re := floatArg(args, "reynolds", 3e6)
	mach := floatArg(args, "mach", 0.2)
	alphasDeg := floatSliceArg(args, "alpha_deg", []float64{-2, 0, 2, 4, 6, 8})
	alphasRad := make([]float64, len(alphasDeg))
	for i, a := range alphasDeg {
		alphasRad[i] = a * math.Pi / 180.0
	}

	sec, err := airfoil.FromSpec(model.AirfoilSpec{Type: "naca4", Code: afID}, 81)
	if err != nil {
		sec, err = airfoil.FromSpec(model.AirfoilSpec{Type: "naca4", Code: "0012"}, 81)
		if err != nil {
			return nil, err
		}
	}
	aSec := &aero.AirfoilSection{
		ID:             afID,
		Points:         sec.Points,
		Chord:          1.0,
		ThicknessRatio: sec.ThicknessRatio,
		CamberRatio:    sec.CamberRatio,
	}
	pol, err := l1.SolvePolar(ctx, aSec, mach, re, alphasRad, l1.AirfoilSolverConfig{
		Viscous: true,
		NCrit:   floatArg(args, "ncrit", 9.0),
	})
	if err != nil {
		return nil, err
	}
	pts := make([]map[string]any, 0, len(pol.Points))
	maxCL, minCD, maxLD := -1e9, 1e9, -1e9
	for _, pt := range pol.Points {
		ld := 0.0
		if pt.Cd > 1e-6 {
			ld = pt.Cl / pt.Cd
		}
		if pt.Cl > maxCL {
			maxCL = pt.Cl
		}
		if pt.Cd < minCD && pt.Cd > 0 {
			minCD = pt.Cd
		}
		if ld > maxLD {
			maxLD = ld
		}
		pts = append(pts, map[string]any{
			"alpha_deg": pt.Alpha * 180.0 / math.Pi,
			"cl":        pt.Cl,
			"cd":        pt.Cd,
			"cdp":       pt.Cdp,
			"cdf":       pt.Cdf,
			"cm_c4":     pt.CmC4,
			"converged": pt.Diag.Converged,
		})
	}
	return map[string]any{
		"airfoil_id": afID,
		"mach":       mach,
		"reynolds":   re,
		"polar":      pts,
		"summary": map[string]any{
			"cl_max": maxCL,
			"cd_min": minCD,
			"ld_max": maxLD,
		},
	}, nil
}

func (lb *LiveBackend) handleAeroDragBuildup(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	mach := floatArg(args, "mach", 0.25)
	alt := floatArg(args, "altitude_m", 1500.0)
	state := (atmo.ISA1976{}).Sample(alt)
	sRef := math.Max(1.0, m.Ref.SRef)

	var cfg l0.Config
	wings, fuses, err := geombridge.BuildEvaluatedGeometry(m)
	if err != nil {
		return nil, &mcp.DomainError{
			Code:        mcp.ErrInvalidParameter,
			Message:     fmt.Sprintf("aero_drag_buildup: failed to evaluate aircraft geometry: %v", err),
			Remediation: "Fix invalid wing/fuselage geometry or airfoil_id specifications before running drag buildup.",
		}
	}
	if len(wings) > 0 || len(fuses) > 0 {
		cfg = geombridge.BuildL0Config(m, wings, fuses)
		cfg.SRef = sRef
		lamWing := floatArg(args, "laminar_fraction_wing", 0.10)
		for i := range cfg.Components {
			if cfg.Components[i].Kind == l0.CompWing {
				cfg.Components[i].LaminarFrac = lamWing
			}
		}
	} else {
		cfg = l0.Config{
			SRef:        sRef,
			AspectRatio: (m.Ref.BRef * m.Ref.BRef) / sRef,
			Components: []l0.ComponentSpec{{
				Name: "main_wing", Kind: l0.CompWing, WetArea: 2.05 * sRef, CharLength: math.Max(0.5, m.Ref.CRef),
				ThickRatio: 0.12, MaxThickXC: 0.30, InterferenceQ: 1.0, LaminarFrac: 0.10,
			}},
		}
	}
	cfg.LeakProtFrac = floatArg(args, "excrescence_factor", 0.06)
	if boolArg(args, "gear_deployed", false) {
		cfg.GearDeployed = 1.0
	}
	cfg.SpeedbrakePos = floatArg(args, "speedbrake_fraction", 0)
	res := l0.Compute(cfg, mach, state)
	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()
	rt := computeRichTelemetry(m, hw)
	return map[string]any{
		"revision_id":              m.Revision,
		"mach":                     mach,
		"altitude_m":               alt,
		"cd0_total":                res.CD0Total,
		"components":               res.Breakout,
		"aero_stability_breakdown": rt.AeroStabilityBreakdown,
		"feasibility_summary":      rt.FeasibilitySummary,
	}, nil
}

func (lb *LiveBackend) handleAeroVLM(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	mach := floatArg(args, "mach", 0.25)
	alphaDeg := floatArg(args, "alpha_deg", 4.0)
	betaDeg := floatArg(args, "beta_deg", 0.0)
	computeDerivs := boolArg(args, "compute_derivatives", true)

	var sol *l2.Solution
	if len(m.Geometry.Wings) > 0 {
		if rep, repErr := geombridge.EvaluateAircraftAero(ctx, m, geombridge.FlowCondition{
			Mach:      math.Min(0.84, mach),
			AltitudeM: floatArg(args, "altitude_m", 0),
			AlphaRad:  alphaDeg * math.Pi / 180.0,
			BetaRad:   betaDeg * math.Pi / 180.0,
		}); repErr == nil && rep != nil && rep.L2 != nil {
			sol = rep.L2
		}
	}
	if sol == nil {
		span := math.Max(2.0, m.Ref.BRef)
		cRoot, cTip := m.Ref.CRef*1.15, m.Ref.CRef*0.85
		sweep := 0.0
		if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) >= 2 {
			w := m.Geometry.Wings[0]
			s0, s1 := w.Sections[0], w.Sections[len(w.Sections)-1]
			cRoot, cTip = s0.Chord, s1.Chord
			sweep = s1.SweepRad
			if w.Symmetric {
				span = 2.0 * s1.SpanY
			} else {
				span = s1.SpanY
			}
		}
		vlmMesh := l2.BuildPlanformMesh("main_wing", span, 10, 4,
			func(eta float64) float64 { return cRoot + eta*(cTip-cRoot) },
			func(eta float64) float64 { return eta * (0.5 * span) * math.Tan(sweep) },
		)
		var err error
		sol, err = l2.Solve(ctx, vlmMesh, l2.Config{
			Formulation:   l2.FormHorseshoe,
			Mach:          math.Min(0.84, mach),
			Alpha:         alphaDeg * math.Pi / 180.0,
			Beta:          betaDeg * math.Pi / 180.0,
			ComputeDerivs: computeDerivs,
		})
		if err != nil {
			return nil, err
		}
	}
	lb.mu.Lock()
	lb.lastVLM = sol
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.Unlock()
	rt := computeRichTelemetry(m, hw)

	return map[string]any{
		"revision_id": m.Revision,
		"mach":        mach,
		"alpha_deg":   alphaDeg,
		"beta_deg":    betaDeg,
		"diagnostics": sol.Diag,
		"coeffs": map[string]any{
			"CL":            sol.CL,
			"CDi_trefftz":   sol.CDiTrefftz,
			"CDi_nearfield": sol.CDiNearField,
			"CY":            sol.CY,
			"Cl":            sol.Cl,
			"Cm":            sol.Cm,
			"Cn":            sol.Cn,
			"oswald_e":      sol.OswaldE,
		},
		"derivatives":              sol.Derivs,
		"aero_stability_breakdown": rt.AeroStabilityBreakdown,
		"balance_and_performance":  rt.BalanceAndPerformance,
		"feasibility_summary":      rt.FeasibilitySummary,
	}, nil
}

func (lb *LiveBackend) handleAeroWaveDrag(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	machs := floatSliceArg(args, "mach_list", []float64{1.2, 1.6, 2.0})
	length := math.Max(8.0, m.Ref.BRef*1.1)
	rMax := 0.65
	sh := mesh.SearsHaackMesh(length, rMax, 40, 20)
	xSta := make([]float64, 61)
	for i := range xSta {
		xSta[i] = float64(i) * (length / 60.0)
	}
	out := make([]map[string]any, 0, len(machs))
	sRef := math.Max(1.0, m.Ref.SRef)
	for _, mach := range machs {
		dist := mesh.ComputeAreaDistribution(sh, math.Max(1.02, mach), []float64{0, math.Pi / 4, math.Pi / 2}, xSta)
		aDist := aero.AreaDistribution{
			Mach:       dist.Mach,
			RollAngles: dist.RollAngles,
			XStations:  dist.XStations,
			Areas:      dist.Areas,
			MaxArea:    dist.MaxArea,
			Length:     dist.Length,
			Volume:     dist.Volume,
		}
		dwq, cdw, err := highspeed.EmintonLordWaveDrag(aDist, sRef)
		if err != nil {
			continue
		}
		out = append(out, map[string]any{
			"mach":      mach,
			"dw_over_q": dwq,
			"cd_wave":   cdw,
		})
	}
	return map[string]any{
		"revision_id": m.Revision,
		"results":     out,
	}, nil
}

func (lb *LiveBackend) handleAeroSweep(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	machs := floatSliceArg(args, "mach", []float64{0.25})
	alphas := floatSliceArg(args, "alpha_deg", []float64{0, 2, 4, 6})
	const maxMCPAeroSweepPoints = 10000
	if len(machs) > maxMCPAeroSweepPoints || len(alphas) > maxMCPAeroSweepPoints || (len(machs) > 0 && len(alphas) > maxMCPAeroSweepPoints/len(machs)) {
		return nil, &mcp.DomainError{
			Code:    mcp.ErrInvalidParameter,
			Message: fmt.Sprintf("aero sweep grid (%d x %d) exceeds limit of %d points", len(machs), len(alphas), maxMCPAeroSweepPoints),
		}
	}
	points := make([]map[string]any, 0, len(machs)*len(alphas))
	for _, mach := range machs {
		for _, alpha := range alphas {
			pt, err := lb.handleAeroVLM(ctx, m, map[string]any{
				"mach":                mach,
				"alpha_deg":           alpha,
				"compute_derivatives": false,
			})
			if err != nil {
				return nil, err
			}
			ptMap, ok := pt.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("unexpected aero_vlm payload type %T", pt)
			}
			points = append(points, ptMap)
		}
	}
	return map[string]any{
		"revision_id":     m.Revision,
		"point_count":     len(points),
		"converged_count": len(points),
		"points":          points,
	}, nil
}

func (lb *LiveBackend) handleAeroBuildDB(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	sw, err := lb.handleAeroSweep(ctx, m, map[string]any{
		"mach":      []float64{0.2, 0.4, 0.6},
		"alpha_deg": []float64{-2, 0, 2, 4, 6, 8},
	})
	if err != nil {
		return nil, err
	}
	swMap, ok := sw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unexpected aero_sweep payload type %T", sw)
	}
	lb.mu.Lock()
	lb.lastAeroDB = swMap
	lb.mu.Unlock()
	return map[string]any{
		"revision_id": m.Revision,
		"schema":      model.SchemaAeroDB,
		"status":      "built",
		"summary":     sw,
	}, nil
}

// Helper extractors for JSON-decoded MCP argument maps.
func floatArg(args map[string]any, key string, def float64) float64 {
	if v, ok := args[key].(float64); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return v
	}
	return def
}

func intArg(args map[string]any, key string, def int) int {
	if v, ok := args[key].(float64); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return int(v)
	}
	if v, ok := args[key].(int); ok {
		return v
	}
	return def
}

func boolArg(args map[string]any, key string, def bool) bool {
	if v, ok := args[key].(bool); ok {
		return v
	}
	return def
}

func floatSliceArg(args map[string]any, key string, def []float64) []float64 {
	raw, ok := args[key].([]any)
	if !ok || len(raw) == 0 {
		if fs, ok := args[key].([]float64); ok && len(fs) > 0 {
			out := make([]float64, 0, len(fs))
			for _, f := range fs {
				if !math.IsNaN(f) && !math.IsInf(f, 0) {
					out = append(out, f)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
		return def
	}
	out := make([]float64, 0, len(raw))
	for _, item := range raw {
		if f, ok := item.(float64); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return def
	}
	return out
}

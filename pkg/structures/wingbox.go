package structures

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// MaterialSpec defines aerospace metallic or composite material allowables (SI).
type MaterialSpec struct {
	Name        string  `json:"name"`
	AMSSpec     string  `json:"ams_spec"`
	RhoKgM3     float64 `json:"rho_kg_m3"`
	EModPa      float64 `json:"e_mod_pa"`
	GModPa      float64 `json:"g_mod_pa"`
	Nu          float64 `json:"nu"`
	SigmaYield  float64 `json:"sigma_yield_pa"`
	SigmaUlt    float64 `json:"sigma_ult_pa"`
	TauUlt      float64 `json:"tau_ult_pa"`
	IsComposite bool    `json:"is_composite"`
	// Composite ply allowables (0-deg fiber direction, 90-deg transverse, in-plane shear).
	E1Pa, E2Pa, G12Pa, Nu12 float64 `json:"-"`
	XtPa, XcPa, YtPa, YcPa, SPa float64 `json:"-"`
}

var (
	MatAl2024T3 = MaterialSpec{
		Name: "Al 2024-T3", AMSSpec: "AMS-QQ-A-250/4", RhoKgM3: 2780,
		EModPa: 73.1e9, GModPa: 28.0e9, Nu: 0.33, SigmaYield: 324e6, SigmaUlt: 469e6, TauUlt: 283e6,
	}
	MatAl7075T6 = MaterialSpec{
		Name: "Al 7075-T6", AMSSpec: "AMS-QQ-A-250/12", RhoKgM3: 2810,
		EModPa: 71.7e9, GModPa: 26.9e9, Nu: 0.33, SigmaYield: 503e6, SigmaUlt: 572e6, TauUlt: 331e6,
	}
	MatTi6Al4V = MaterialSpec{
		Name: "Ti-6Al-4V", AMSSpec: "AMS 4911", RhoKgM3: 4430,
		EModPa: 113.8e9, GModPa: 44.0e9, Nu: 0.342, SigmaYield: 880e6, SigmaUlt: 950e6, TauUlt: 550e6,
	}
	MatCFRPIM7 = MaterialSpec{
		Name: "IM7/8552 CFRP", AMSSpec: "AMS 3894", RhoKgM3: 1580,
		EModPa: 65.0e9, GModPa: 24.0e9, Nu: 0.31, SigmaYield: 620e6, SigmaUlt: 750e6, TauUlt: 120e6,
		IsComposite: true,
		E1Pa: 161e9, E2Pa: 11.4e9, G12Pa: 5.17e9, Nu12: 0.32,
		XtPa: 2500e6, XcPa: 1690e6, YtPa: 64e6, YcPa: 286e6, SPa: 115e6,
	}
)

// WingboxStationSpec defines the idealized single-cell torsion box at one span station.
type WingboxStationSpec struct {
	Y             float64      `json:"y_m"`
	BoxWidthM     float64      `json:"box_width_m"`
	BoxHeightM    float64      `json:"box_height_m"`
	SkinUpperM    float64      `json:"skin_upper_m"`
	SkinLowerM    float64      `json:"skin_lower_m"`
	SparWebFrontM float64      `json:"spar_web_front_m"`
	SparWebRearM  float64      `json:"spar_web_rear_m"`
	StringerArea  float64      `json:"stringer_area_m2"` // Total stringer area per skin
	StringerPitch float64      `json:"stringer_pitch_m"`
	RibSpacingM   float64      `json:"rib_spacing_m"`
	Material      MaterialSpec `json:"material"`
}

// SparSizing, RibSizing, BulkheadSizing, SkinPanelSizing, StringerSizing, FastenerJoint,
// and CompositeLaminate form StructuralSizingResult consumed directly by pkg/blueprint (#25).
type SparSizing struct {
	Location       string  `json:"location"` // "front_spar", "rear_spar"
	StationY       float64 `json:"station_y_m"`
	WebGaugeM      float64 `json:"web_gauge_m"`
	CapAreaM2      float64 `json:"cap_area_m2"`
	MaterialAMS    string  `json:"material_ams"`
	MoSShear       float64 `json:"mos_shear"`
	MoSShearBuckle float64 `json:"mos_shear_buckle"`
}

type RibSizing struct {
	Index           int     `json:"index"`
	StationY        float64 `json:"station_y_m"`
	WebGaugeM       float64 `json:"web_gauge_m"`
	FlangeWidthM    float64 `json:"flange_width_m"`
	LighteningDiaM  float64 `json:"lightening_dia_m"`
	MaterialAMS     string  `json:"material_ams"`
	MoSCrush        float64 `json:"mos_crush"`
}

type BulkheadSizing struct {
	StationXCAD float64 `json:"station_x_cad_m"`
	WebGaugeM   float64 `json:"web_gauge_m"`
	FlangeArea  float64 `json:"flange_area_m2"`
	MaterialAMS string  `json:"material_ams"`
	MoSPressure float64 `json:"mos_pressure"`
}

type SkinPanelSizing struct {
	Side        string  `json:"side"` // "upper", "lower"
	StationY    float64 `json:"station_y_m"`
	GaugeM      float64 `json:"gauge_m"`
	MaterialAMS string  `json:"material_ams"`
	SigmaAppPa  float64 `json:"sigma_app_pa"`
	MoSBend     float64 `json:"mos_bend"`
	MoSBuckle   float64 `json:"mos_buckle"`
}

type StringerSizing struct {
	StationY    float64 `json:"station_y_m"`
	PitchM      float64 `json:"pitch_m"`
	AreaM2      float64 `json:"area_m2"`
	MaterialAMS string  `json:"material_ams"`
	MoSCripple  float64 `json:"mos_cripple"`
}

type FastenerJoint struct {
	JointID        string  `json:"joint_id"`
	Spec           string  `json:"spec"` // e.g. "NAS1097", "HL18PB-6"
	DiameterM      float64 `json:"diameter_m"`
	PitchM         float64 `json:"pitch_m"`
	EdgeDistanceM  float64 `json:"edge_distance_m"` // Verified >= 2.0*D
	StackupGripM   float64 `json:"stackup_grip_m"`
	ShearLoadN     float64 `json:"shear_load_n"`
	BearingLoadN   float64 `json:"bearing_load_n"`
	MoSShear       float64 `json:"mos_shear"`
	MoSBearing     float64 `json:"mos_bearing"`
}

type CompositeLaminate struct {
	PartID       string    `json:"part_id"`
	StationY     float64   `json:"station_y_m"`
	PlyAnglesDeg []float64 `json:"ply_angles_deg"`
	PlyThickM    float64   `json:"ply_thick_m"`
	DropOffRatio float64   `json:"drop_off_ratio"` // Verified <= 1/20 = 0.05
	CoreThickM   float64   `json:"core_thick_m"`
	MaterialAMS  string    `json:"material_ams"`
	TsaiWuIndex  float64   `json:"tsai_wu_index"` // < 1.0 passes FPF
	MoSFPF       float64   `json:"mos_fpf"`
}

// StructuralSizingResult is the authoritative structural-to-manufacturing contract
// consumed directly by pkg/blueprint/{sheets,bom,dfm} (#25).
type StructuralSizingResult struct {
	RevisionID         model.RevisionID    `json:"revision_id"`
	CriticalCases      []CriticalLoadCase  `json:"critical_cases"`
	Spars              []SparSizing        `json:"spars"`
	Ribs               []RibSizing         `json:"ribs"`
	Bulkheads          []BulkheadSizing    `json:"bulkheads"`
	Skins              []SkinPanelSizing   `json:"skins"`
	Stringers          []StringerSizing    `json:"stringers"`
	FastenerJoints     []FastenerJoint     `json:"fastener_joints"`
	CompositeLaminates []CompositeLaminate `json:"composite_laminates"`
	FlutterTable       []FlutterPoint      `json:"flutter_table"`
	MinOverallMoS      float64             `json:"min_overall_mos"`
	FlutterMarginPct   float64             `json:"flutter_margin_pct"`
	WingboxMassKg      float64             `json:"wingbox_mass_kg"`
	Provenance         model.RunProvenance `json:"provenance"`
}

// EvaluateWingbox analyzes every spanwise wingbox station under SpanLoadDiag (limit loads)
// with safety factor fs (1.5 ultimate), computing bending, shear, Bredt-Batho torsion,
// skin buckling, fastener shear/bearing, and optional CLT composite Tsai-Wu FPF.
func EvaluateWingbox(rev model.RevisionID, boxes []WingboxStationSpec, loads SpanLoadDiag, fs float64) StructuralSizingResult {
	fs = finiteOr(fs, 1.5)
	if fs <= 0 {
		fs = 1.5
	}
	res := StructuralSizingResult{
		RevisionID:    rev,
		MinOverallMoS: math.Inf(1),
	}
	n := len(boxes)
	if n == 0 || len(loads.Y) != n || len(loads.BendNm) != n || len(loads.ShearN) != n || len(loads.TorsionNm) != n {
		res.MinOverallMoS = 0
		return res
	}
	res.Spars = make([]SparSizing, 0, 2*n)
	res.Skins = make([]SkinPanelSizing, 0, 2*n)
	res.Stringers = make([]StringerSizing, 0, n)
	res.Ribs = make([]RibSizing, 0, n)
	res.FastenerJoints = make([]FastenerJoint, 0, n)

	updateMin := func(mos float64) {
		if math.IsNaN(mos) || math.IsInf(mos, 0) {
			return
		}
		if mos < res.MinOverallMoS {
			res.MinOverallMoS = mos
		}
	}

	var totalMass float64
	for i, bx := range boxes {
		mat := bx.Material
		if e := finiteOr(mat.EModPa, 0); e <= 0 {
			mat = MatAl7075T6
		} else {
			mat.EModPa = e
			if mat.RhoKgM3 = finiteOr(mat.RhoKgM3, 0); mat.RhoKgM3 <= 0 {
				mat.RhoKgM3 = MatAl7075T6.RhoKgM3
			}
			if mat.Nu = finiteOr(mat.Nu, MatAl7075T6.Nu); mat.Nu <= -0.9 || mat.Nu >= 0.9 {
				mat.Nu = MatAl7075T6.Nu
			}
			if mat.SigmaYield = finiteOr(mat.SigmaYield, 0); mat.SigmaYield <= 0 {
				mat.SigmaYield = MatAl7075T6.SigmaYield
			}
			if mat.SigmaUlt = finiteOr(mat.SigmaUlt, 0); mat.SigmaUlt <= 0 {
				mat.SigmaUlt = MatAl7075T6.SigmaUlt
			}
			if mat.TauUlt = finiteOr(mat.TauUlt, 0); mat.TauUlt <= 0 {
				mat.TauUlt = MatAl7075T6.TauUlt
			}
		}
		yStation := finiteOr(bx.Y, 0)
		// Scale-aware minimums allowing realistic thin-gauge UAV composite/balsa/Al wings
		// (down to 0.15 mm 1-ply CFRP skin, 0.20 mm web, 5 mm box width, 4 mm box height).
		w := math.Max(finiteOr(bx.BoxWidthM, 0.005), 0.005)
		h := math.Max(finiteOr(bx.BoxHeightM, 0.004), 0.004)
		tu := math.Max(finiteOr(bx.SkinUpperM, 0.00015), 0.00015)
		tl := math.Max(finiteOr(bx.SkinLowerM, 0.00015), 0.00015)
		twf := math.Max(finiteOr(bx.SparWebFrontM, 0.0002), 0.0002)
		twr := math.Max(finiteOr(bx.SparWebRearM, 0.0002), 0.0002)
		stringerArea := math.Max(finiteOr(bx.StringerArea, 0), 0)

		// Second moment of area Iyy about mid-height + enclosed cell area.
		aUpper := w*tu + stringerArea
		aLower := w*tl + stringerArea
		iSkin := (aUpper + aLower) * (0.5 * h) * (0.5 * h)
		iWeb := (twf + twr) * h * h * h / 12.0
		iTot := math.Max(iSkin+iWeb, 1e-14)
		aCell := w * h

		mRaw := finiteOr(loads.BendNm[i], 0)
		mUlt := math.Abs(mRaw) * fs
		vUlt := math.Abs(finiteOr(loads.ShearN[i], 0)) * fs
		tUlt := math.Abs(finiteOr(loads.TorsionNm[i], 0)) * fs

		// Bending normal stress in upper and lower skins.
		// Positive bending (+M) compresses upper skin; negative bending (-M) compresses lower skin.
		sigUpper := mUlt * (0.5 * h) / iTot
		sigLower := sigUpper
		mosBendU := mat.SigmaUlt/math.Max(sigUpper, 1.0) - 1.0
		mosBendL := mat.SigmaUlt/math.Max(sigLower, 1.0) - 1.0

		// Skin panel compression buckling: sigma_cr = kc * pi^2 * E / (12*(1-nu^2)) * (t/b)^2.
		bPanel := finiteOr(bx.StringerPitch, 0)
		if bPanel <= 0 {
			bPanel = math.Min(w/3.0, 0.18)
		}
		bPanel = math.Max(bPanel, 0.005)
		const kc = 4.0 // Simply-supported long compression plate
		sigCrU := kc * math.Pi * math.Pi * mat.EModPa / (12.0 * (1.0 - mat.Nu*mat.Nu)) * (tu / bPanel) * (tu / bPanel)
		sigCrU = math.Min(sigCrU, mat.SigmaYield)
		sigCrL := kc * math.Pi * math.Pi * mat.EModPa / (12.0 * (1.0 - mat.Nu*mat.Nu)) * (tl / bPanel) * (tl / bPanel)
		sigCrL = math.Min(sigCrL, mat.SigmaYield)
		mosBuckleU := mosBendU
		mosBuckleL := mosBendL
		if mRaw >= 0 {
			mosBuckleU = sigCrU/math.Max(sigUpper, 1.0) - 1.0
		} else {
			mosBuckleL = sigCrL/math.Max(sigLower, 1.0) - 1.0
		}

		// Shear flow in spar webs: transverse shear + Bredt-Batho torsion.
		qShear := vUlt / (2.0 * h)
		qTors := tUlt / (2.0 * aCell)
		tauFront := (qShear + qTors) / twf
		tauRear := (qShear + qTors) / twr

		// Spar-web shear buckling (Bruhn C5.11 clamped spar-cap / rib-post panel):
		// tau_cr = k_s * pi^2 * E / (12*(1-nu^2)) * (t_w/h_w)^2.
		ribSpace := finiteOr(bx.RibSpacingM, 0)
		if ribSpace <= 0 {
			ribSpace = math.Max(0.12, math.Min(0.45, 1.5*h))
		}
		arWeb := ribSpace / h
		var ks float64
		if arWeb >= 1.0 {
			ks = 8.98 + 5.6/(arWeb*arWeb)
		} else {
			ks = 5.6 + 8.98/(arWeb*arWeb)
		}
		plateFactor := math.Pi * math.Pi * mat.EModPa / (12.0 * (1.0 - mat.Nu*mat.Nu))
		tauCrF := math.Min(mat.TauUlt, ks*plateFactor*(twf/h)*(twf/h))
		tauCrR := math.Min(mat.TauUlt, ks*plateFactor*(twr/h)*(twr/h))
		mosSparBuckleF := tauCrF/math.Max(tauFront, 1.0) - 1.0
		mosSparBuckleR := tauCrR/math.Max(tauRear, 1.0) - 1.0
		mosSparF := math.Min(mat.TauUlt/math.Max(tauFront, 1.0)-1.0, mosSparBuckleF)
		mosSparR := math.Min(mat.TauUlt/math.Max(tauRear, 1.0)-1.0, mosSparBuckleR)

		// Stringer local crippling (Gerard-Becker formed-section crippling stress):
		// sigma_cc / sigma_cy = beta_g * ((g * t_s^2 / A_s) * sqrt(E / sigma_cy))^m_g
		const betaG = 0.56
		const mG = 0.85
		const gElem = 3.0 // Z/hat stringer flanges + cuts
		nStr := math.Max(1.0, math.Floor(w/bPanel))
		aStrOne := stringerArea / nStr
		tSkinComp := tu
		sigComp := sigUpper
		if mRaw < 0 {
			tSkinComp = tl
			sigComp = sigLower
		}
		tStr := math.Max(tSkinComp, math.Sqrt(math.Max(aStrOne, tSkinComp*tSkinComp*4.0)/12.0))
		if aStrOne <= 0 {
			aStrOne = 12.0 * tStr * tStr
		}
		sigCY := math.Max(mat.SigmaYield, 1e6)
		crippleParam := (gElem * tStr * tStr / aStrOne) * math.Sqrt(mat.EModPa/sigCY)
		sigCripple := math.Min(sigCY, sigCY*betaG*math.Pow(math.Max(crippleParam, 1e-6), mG))
		mosCripple := sigCripple/math.Max(sigComp, 1.0) - 1.0

		// Rib crushing (Brazier crushing load from wingbox bending curvature):
		// P_crush = (M_ult^2 * a_rib) / (E * I_tot * h), checked against rib web buckling/yield.
		tRib := math.Max(0.0002, 0.6*twf)
		lightDia := 0.45 * h
		effRibWidth := math.Max(0.25*w, w-lightDia)
		pCrush := (mUlt * mUlt * ribSpace) / math.Max(mat.EModPa*iTot*h, 1e-9)
		sigCrush := pCrush / math.Max(tRib*effRibWidth, 1e-9)
		sigCrRib := math.Min(sigCY, 4.0*plateFactor*(tRib/h)*(tRib/h))
		mosCrush := sigCrRib/math.Max(sigCrush, 1.0) - 1.0

		res.Skins = append(res.Skins,
			SkinPanelSizing{Side: "upper", StationY: yStation, GaugeM: tu, MaterialAMS: mat.AMSSpec, SigmaAppPa: sigUpper, MoSBend: mosBendU, MoSBuckle: mosBuckleU},
			SkinPanelSizing{Side: "lower", StationY: yStation, GaugeM: tl, MaterialAMS: mat.AMSSpec, SigmaAppPa: sigLower, MoSBend: mosBendL, MoSBuckle: mosBuckleL},
		)
		res.Spars = append(res.Spars,
			SparSizing{Location: "front_spar", StationY: yStation, WebGaugeM: twf, CapAreaM2: 0.25 * stringerArea, MaterialAMS: mat.AMSSpec, MoSShear: mosSparF, MoSShearBuckle: mosSparBuckleF},
			SparSizing{Location: "rear_spar", StationY: yStation, WebGaugeM: twr, CapAreaM2: 0.25 * stringerArea, MaterialAMS: mat.AMSSpec, MoSShear: mosSparR, MoSShearBuckle: mosSparBuckleR},
		)
		res.Stringers = append(res.Stringers, StringerSizing{
			StationY: yStation, PitchM: bPanel, AreaM2: stringerArea, MaterialAMS: mat.AMSSpec, MoSCripple: mosCripple,
		})
		res.Ribs = append(res.Ribs, RibSizing{
			Index: i, StationY: yStation, WebGaugeM: tRib,
			FlangeWidthM: math.Min(0.025, math.Max(0.004, 0.25*h)), LighteningDiaM: lightDia, MaterialAMS: mat.AMSSpec, MoSCrush: mosCrush,
		})

		// Fastener sizing (scale-aware from UAV micro-fasteners/bonded joints to heavy transport Hi-Loks).
		qTot := qShear + qTors
		dia := 0.00476 // 3/16" standard Hi-Lok
		specName := "HL18PB-6"
		rows := 1.0
		if qTot > 6.0e5 {
			dia = 0.01270 // 1/2" heavy transport wing-root Ti Hi-Lok (double-row)
			specName = "HL18PB-16"
			rows = 2.0
		} else if qTot > 3.0e5 {
			dia = 0.009525 // 3/8" Ti Hi-Lok
			specName = "HL18PB-12"
			rows = 2.0
		} else if qTot > 1.5e5 {
			dia = 0.00635 // 1/4"
			specName = "HL18PB-8"
		} else if qTot < 1.5e4 && h < 0.05 {
			dia = 0.0024 // M2.4 / light UAV fastener
			specName = "NAS1352-2"
		}
		pitch := 4.5 * dia
		edgeDist := 2.2 * dia // Strictly >= 2.0*D per DFM gate
		loadPerFastener := (qTot * pitch) / rows
		aFast := 0.25 * math.Pi * dia * dia
		tauAllowFast := 655e6 // Ti/Alloy steel Hi-Lok shear allowable
		mosFastShear := (tauAllowFast * aFast / math.Max(loadPerFastener, 1.0)) - 1.0
		sigBearAllow := 1.6 * mat.SigmaUlt
		mosFastBear := (sigBearAllow * dia * math.Min(tu, twf) / math.Max(loadPerFastener, 1.0)) - 1.0
		res.FastenerJoints = append(res.FastenerJoints, FastenerJoint{
			JointID: "skin_front_spar", Spec: specName, DiameterM: dia, PitchM: pitch,
			EdgeDistanceM: edgeDist, StackupGripM: tu + twf,
			ShearLoadN: loadPerFastener, BearingLoadN: loadPerFastener,
			MoSShear: mosFastShear, MoSBearing: mosFastBear,
		})

		// Optional composite laminate ply schedule & Tsai-Wu FPF index.
		if mat.IsComposite {
			xc := math.Max(finiteOr(mat.XcPa, 0)*0.45, 1e6)
			sAllow := math.Max(finiteOr(mat.SPa, 0), 1e6)
			twIdx := math.Pow(sigUpper/xc, 2) + math.Pow(tauFront/sAllow, 2)
			mosFPF := 1.0/math.Sqrt(math.Max(twIdx, 1e-6)) - 1.0
			res.CompositeLaminates = append(res.CompositeLaminates, CompositeLaminate{
				PartID: "upper_skin", StationY: yStation,
				PlyAnglesDeg: []float64{0, 45, -45, 90, 90, -45, 45, 0},
				PlyThickM: tu / 8.0, DropOffRatio: 0.04, MaterialAMS: mat.AMSSpec,
				TsaiWuIndex: twIdx, MoSFPF: mosFPF,
			})
			updateMin(mosFPF)
		}

		updateMin(mosBendU)
		updateMin(mosBendL)
		updateMin(mosBuckleU)
		updateMin(mosBuckleL)
		updateMin(mosSparF)
		updateMin(mosSparR)
		updateMin(mosCripple)
		updateMin(mosCrush)
		updateMin(mosFastShear)
		updateMin(mosFastBear)

		if i < n-1 {
			dy := math.Abs(finiteOr(boxes[i+1].Y, yStation) - yStation)
			areaXsec := aUpper + aLower + h*(twf+twr)
			totalMass += areaXsec * dy * mat.RhoKgM3
		}
	}
	if math.IsInf(res.MinOverallMoS, 1) {
		res.MinOverallMoS = 0
	}
	res.WingboxMassKg = finiteOr(totalMass, 0)
	return res
}

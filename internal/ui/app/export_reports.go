package app

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
)

// ExportDatasetKind selects the tabular dataset or engineering report to export.
type ExportDatasetKind string

const (
	ExportDatasetPolars        ExportDatasetKind = "aero_polars"
	ExportDatasetStability     ExportDatasetKind = "stability"
	ExportDatasetMassSAWE      ExportDatasetKind = "mass_sawe"
	ExportDatasetTelemetry     ExportDatasetKind = "telemetry_6dof"
	ExportDatasetSummaryReport ExportDatasetKind = "summary_report"
)

// ExportDataFormat selects the file encoding for tabular and report exports.
type ExportDataFormat string

const (
	ExportFormatCSV      ExportDataFormat = "csv"
	ExportFormatJSON     ExportDataFormat = "json"
	ExportFormatMarkdown ExportDataFormat = "md"
	ExportFormatPDF      ExportDataFormat = "pdf"
)

// PolarSnapshot stores an immutable baseline aerodynamic polar for multi-polar
// overlay comparison (Baseline Polar A vs live Polar B).
type PolarSnapshot struct {
	Label           string    `json:"label"`
	ModelName       string    `json:"model_name"`
	CapturedAt      time.Time `json:"captured_at"`
	Mach            float64   `json:"mach"`
	AltM            float64   `json:"alt_m"`
	OswaldE         float64   `json:"oswald_e"`
	CD0Total        float64   `json:"cd0_total"`
	LDMax           float64   `json:"ld_max"`
	StaticMarginPct float64   `json:"static_margin_pct"`
	AlphaDeg        []float64 `json:"alpha_deg"`
	CL              []float64 `json:"cl"`
	CDTotal         []float64 `json:"cd_total"`
	CDi             []float64 `json:"cd_i"`
	SpanY           []float64 `json:"span_y"`
	SpanCl          []float64 `json:"span_cl"`
}

// Valid reports whether the snapshot contains at least two polar samples.
func (s PolarSnapshot) Valid() bool {
	return len(s.AlphaDeg) >= 2 && len(s.CL) >= 2
}

// PolarPointRow is one row of an aerodynamic polar table.
type PolarPointRow struct {
	AlphaDeg float64 `json:"alpha_deg"`
	CL       float64 `json:"cl"`
	CDTotal  float64 `json:"cd_total"`
	CDi      float64 `json:"cd_i"`
	Cm       float64 `json:"cm,omitempty"`
	LOverD   float64 `json:"l_over_d"`
}

// AeroPolarsExport is the structured JSON/CSV payload for aerodynamic polars.
type AeroPolarsExport struct {
	SchemaVersion string          `json:"schema_version"`
	ModelName     string          `json:"model_name"`
	RevisionID    string          `json:"revision_id"`
	Mach          float64         `json:"mach"`
	AltM          float64         `json:"alt_m"`
	VelocityMS    float64         `json:"velocity_ms"`
	Reynolds      float64         `json:"reynolds"`
	SRefM2        float64         `json:"sref_m2"`
	MAC           float64         `json:"mac_m"`
	OswaldE       float64         `json:"oswald_e"`
	CD0Total      float64         `json:"cd0_total"`
	CDWave        float64         `json:"cd_wave"`
	LDMax         float64         `json:"ld_max"`
	Points        []PolarPointRow `json:"points"`
	SpanY         []float64       `json:"span_y_m,omitempty"`
	SpanCl        []float64       `json:"span_cl,omitempty"`
}

// StabilityEigenModeRow summarizes one linearized 6-DOF eigenmode.
type StabilityEigenModeRow struct {
	Name      string  `json:"name"`
	FreqRadS  float64 `json:"freq_rad_s"`
	Damping   float64 `json:"damping_ratio"`
	PeriodSec float64 `json:"period_s"`
	Level     int     `json:"mil_level"`
}

// StabilityExport is the structured payload for stability derivatives, trim, and margins.
type StabilityExport struct {
	SchemaVersion            string                  `json:"schema_version"`
	ModelName                string                  `json:"model_name"`
	RevisionID               string                  `json:"revision_id"`
	Mach                     float64                 `json:"mach"`
	AltM                     float64                 `json:"alt_m"`
	VelocityMS               float64                 `json:"velocity_ms"`
	SRefM2                   float64                 `json:"sref_m2"`
	MAC                      float64                 `json:"mac_m"`
	Reynolds                 float64                 `json:"reynolds"`
	XCG                      float64                 `json:"x_cg_m"`
	XNP                      float64                 `json:"x_np_m"`
	StaticMarginPct          float64                 `json:"static_margin_pct"`
	CLAlpha                  float64                 `json:"cl_alpha_per_rad"`
	Cm0                      float64                 `json:"cm0"`
	CmAlpha                  float64                 `json:"cm_alpha_per_rad"`
	CnBeta                   float64                 `json:"cn_beta_per_rad"`
	ClBeta                   float64                 `json:"cl_beta_per_rad"`
	OswaldE                  float64                 `json:"oswald_e"`
	CD0Total                 float64                 `json:"cd0_total"`
	CDWave                   float64                 `json:"cd_wave"`
	LDMax                    float64                 `json:"ld_max"`
	Mdd                      float64                 `json:"m_dd"`
	TrimAlphaDeg             float64                 `json:"trim_alpha_deg"`
	TrimDeflDeg              float64                 `json:"trim_defl_deg"`
	TrimCL                   float64                 `json:"trim_cl"`
	TrimCD                   float64                 `json:"trim_cd"`
	TrimConverged            bool                    `json:"trim_converged"`
	TrimSlotName             string                  `json:"trim_slot_name"`
	RocketMode               bool                    `json:"rocket_mode"`
	RocketXCP                float64                 `json:"rocket_x_cp_m,omitempty"`
	RocketXCGWet             float64                 `json:"rocket_x_cg_wet_m,omitempty"`
	RocketXCGDry             float64                 `json:"rocket_x_cg_dry_m,omitempty"`
	RocketStaticMarginWetCal float64                 `json:"rocket_sm_wet_cal,omitempty"`
	RocketStaticMarginDryCal float64                 `json:"rocket_sm_dry_cal,omitempty"`
	RocketCNAlpha            float64                 `json:"rocket_cn_alpha,omitempty"`
	GainMarginDB             float64                 `json:"fbw_gain_margin_db"`
	PhaseMarginDeg           float64                 `json:"fbw_phase_margin_deg"`
	DelayMarginS             float64                 `json:"fbw_delay_margin_s"`
	MIL9490Pass              bool                    `json:"mil_9490_pass"`
	HQLevel                  int                     `json:"hq_level"`
	CooperHarper             int                     `json:"cooper_harper"`
	EigenModes               []StabilityEigenModeRow `json:"eigenmodes,omitempty"`
}

// SAWEMassRow represents one SAWE RP-8A weight, CG, and inertia contributor.
type SAWEMassRow struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Category string  `json:"category"`
	Source   string  `json:"source"`
	MassKg   float64 `json:"mass_kg"`
	PctMTOW  float64 `json:"pct_mtow"`
	Xm       float64 `json:"x_m"`
	Ym       float64 `json:"y_m"`
	Zm       float64 `json:"z_m"`
	Ixx      float64 `json:"ixx_kgm2"`
	Iyy      float64 `json:"iyy_kgm2"`
	Izz      float64 `json:"izz_kgm2"`
	Ixz      float64 `json:"ixz_kgm2"`
}

// SAWEMassExport is the SAWE RP-8A composite weight, CG, and inertia breakdown.
type SAWEMassExport struct {
	SchemaVersion string             `json:"schema_version"`
	ModelName     string             `json:"model_name"`
	RevisionID    string             `json:"revision_id"`
	TotalMassKg   float64            `json:"total_mass_kg"`
	FuelKg        float64            `json:"fuel_kg"`
	PayloadKg     float64            `json:"payload_kg"`
	CGCAD         [3]float64         `json:"cg_cad_m"`
	CGPctMAC      float64            `json:"cg_pct_mac"`
	Ixx           float64            `json:"ixx_kgm2"`
	Iyy           float64            `json:"iyy_kgm2"`
	Izz           float64            `json:"izz_kgm2"`
	Ixy           float64            `json:"ixy_kgm2"`
	Ixz           float64            `json:"ixz_kgm2"`
	Iyz           float64            `json:"iyz_kgm2"`
	ByGroupKg     map[string]float64 `json:"by_group_kg,omitempty"`
	Items         []SAWEMassRow      `json:"items"`
}

// TelemetryExportRow is one serialized 6-DOF flight telemetry sample.
type TelemetryExportRow struct {
	TimeSec  float64 `json:"time_s"`
	LatDeg   float64 `json:"lat_deg"`
	LonDeg   float64 `json:"lon_deg"`
	AltM     float64 `json:"alt_m"`
	VNMS     float64 `json:"vn_ms"`
	VEMS     float64 `json:"ve_ms"`
	VDMS     float64 `json:"vd_ms"`
	VtasMS   float64 `json:"vtas_ms"`
	VcasMS   float64 `json:"vcas_ms"`
	Mach     float64 `json:"mach"`
	AlphaDeg float64 `json:"alpha_deg"`
	BetaDeg  float64 `json:"beta_deg"`
	NzG      float64 `json:"nz_g"`
	NyG      float64 `json:"ny_g"`
	PRadS    float64 `json:"p_rad_s"`
	QRadS    float64 `json:"q_rad_s"`
	RRadS    float64 `json:"r_rad_s"`
	ThrustN  float64 `json:"thrust_n"`
	MassKg   float64 `json:"mass_kg"`
	CGXm     float64 `json:"cg_x_m"`
	CGYm     float64 `json:"cg_y_m"`
	CGZm     float64 `json:"cg_z_m"`
}

// TelemetryExport is the structured 6-DOF telemetry payload.
type TelemetryExport struct {
	SchemaVersion string               `json:"schema_version"`
	ModelName     string               `json:"model_name"`
	RevisionID    string               `json:"revision_id"`
	SampleCount   int                  `json:"sample_count"`
	Samples       []TelemetryExportRow `json:"samples"`
}

func cloneFiniteSlice(src []float64) []float64 {
	if len(src) == 0 {
		return nil
	}
	out := make([]float64, len(src))
	for i, v := range src {
		out[i] = finiteOrZero(v)
	}
	return out
}

// CapturePolarSnapshot copies the active LiveAero polar curves into an
// immutable baseline snapshot for multi-polar overlay comparison.
func (c *Controller) CapturePolarSnapshot(label string) PolarSnapshot {
	if c == nil {
		return PolarSnapshot{}
	}
	var mName string
	if c.Store != nil {
		if m := c.Store.Snapshot(); m != nil {
			mName = m.Meta.Name
		}
	}
	c.mu.RLock()
	a := c.LiveAero
	c.mu.RUnlock()
	if strings.TrimSpace(label) == "" {
		if mName != "" {
			label = fmt.Sprintf("Base A (%s M%.2f)", mName, finiteOrZero(a.Mach))
		} else {
			label = fmt.Sprintf("Base A (M%.2f)", finiteOrZero(a.Mach))
		}
	}
	return PolarSnapshot{
		Label:           label,
		ModelName:       mName,
		CapturedAt:      time.Now().UTC(),
		Mach:            finiteOrZero(a.Mach),
		AltM:            finiteOrZero(a.AltM),
		OswaldE:         finiteOrZero(a.OswaldE),
		CD0Total:        finiteOrZero(a.CD0Total),
		LDMax:           finiteOrZero(a.LDMax),
		StaticMarginPct: finiteOrZero(a.StaticMarginPct),
		AlphaDeg:        cloneFiniteSlice(a.AlphaDeg),
		CL:              cloneFiniteSlice(a.CL),
		CDTotal:         cloneFiniteSlice(a.CDTotal),
		CDi:             cloneFiniteSlice(a.CDi),
		SpanY:           cloneFiniteSlice(a.SpanY),
		SpanCl:          cloneFiniteSlice(a.SpanCl),
	}
}

// BuildAeroPolarsExport constructs a finite-guarded aerodynamic polar payload.
func (c *Controller) BuildAeroPolarsExport() AeroPolarsExport {
	var mName, revID string
	if c != nil && c.Store != nil {
		if m := c.Store.Snapshot(); m != nil {
			mName = m.Meta.Name
			revID = string(m.Revision)
		}
	}
	var a LiveAeroState
	if c != nil {
		c.mu.RLock()
		a = c.LiveAero
		c.mu.RUnlock()
	}
	n := len(a.AlphaDeg)
	if len(a.CL) < n {
		n = len(a.CL)
	}
	pts := make([]PolarPointRow, 0, n)
	for i := 0; i < n; i++ {
		cl := finiteOrZero(a.CL[i])
		var cdTot, cdi float64
		if i < len(a.CDTotal) {
			cdTot = finiteOrZero(a.CDTotal[i])
		}
		if i < len(a.CDi) {
			cdi = finiteOrZero(a.CDi[i])
		}
		ld := 0.0
		if math.Abs(cdTot) > 1e-9 {
			ld = finiteOrZero(cl / cdTot)
		}
		pts = append(pts, PolarPointRow{
			AlphaDeg: finiteOrZero(a.AlphaDeg[i]),
			CL:       cl,
			CDTotal:  cdTot,
			CDi:      cdi,
			LOverD:   ld,
		})
	}
	if sweep := c.LastAeroSweepSnapshot(); sweep != nil && len(sweep.Points) > 0 {
		if len(pts) == 0 {
			for _, sp := range sweep.Points {
				pts = append(pts, PolarPointRow{
					AlphaDeg: finiteOrZero(sp.AlphaDeg),
					CL:       finiteOrZero(sp.CL),
					CDTotal:  finiteOrZero(sp.CD),
					CDi:      finiteOrZero(sp.CDi),
					Cm:       finiteOrZero(sp.Cm),
					LOverD:   finiteOrZero(sp.LD),
				})
			}
		} else {
			for i := range pts {
				for _, sp := range sweep.Points {
					if math.Abs(sp.AlphaDeg-pts[i].AlphaDeg) < 0.05 {
						pts[i].Cm = finiteOrZero(sp.Cm)
						break
					}
				}
			}
		}
	}
	return AeroPolarsExport{
		SchemaVersion: "aperture.aero_polars.v1",
		ModelName:     mName,
		RevisionID:    revID,
		Mach:          finiteOrZero(a.Mach),
		AltM:          finiteOrZero(a.AltM),
		VelocityMS:    finiteOrZero(a.VelocityMS),
		Reynolds:      finiteOrZero(a.Reynolds),
		SRefM2:        finiteOrZero(a.SRefM2),
		MAC:           finiteOrZero(a.MAC),
		OswaldE:       finiteOrZero(a.OswaldE),
		CD0Total:      finiteOrZero(a.CD0Total),
		CDWave:        finiteOrZero(a.CDWave),
		LDMax:         finiteOrZero(a.LDMax),
		Points:        pts,
		SpanY:         cloneFiniteSlice(a.SpanY),
		SpanCl:        cloneFiniteSlice(a.SpanCl),
	}
}

// BuildStabilityExport constructs a finite-guarded stability derivatives and
// flying-qualities payload from LiveAero and LiveFlight.
func (c *Controller) BuildStabilityExport() StabilityExport {
	var mName, revID string
	if c != nil && c.Store != nil {
		if m := c.Store.Snapshot(); m != nil {
			mName = m.Meta.Name
			revID = string(m.Revision)
		}
	}
	var a LiveAeroState
	var fl LiveFlightState
	if c != nil {
		c.mu.RLock()
		a = c.LiveAero
		fl = c.LiveFlight
		c.mu.RUnlock()
	}
	out := StabilityExport{
		SchemaVersion:            "aperture.stability.v1",
		ModelName:                mName,
		RevisionID:               revID,
		Mach:                     finiteOrZero(a.Mach),
		AltM:                     finiteOrZero(a.AltM),
		VelocityMS:               finiteOrZero(a.VelocityMS),
		SRefM2:                   finiteOrZero(a.SRefM2),
		MAC:                      finiteOrZero(a.MAC),
		Reynolds:                 finiteOrZero(a.Reynolds),
		XCG:                      finiteOrZero(a.XCG),
		XNP:                      finiteOrZero(a.XNP),
		StaticMarginPct:          finiteOrZero(a.StaticMarginPct),
		CLAlpha:                  finiteOrZero(a.CLAlpha),
		Cm0:                      finiteOrZero(a.Cm0),
		CmAlpha:                  finiteOrZero(a.CmAlpha),
		CnBeta:                   finiteOrZero(a.CnBeta),
		ClBeta:                   finiteOrZero(a.ClBeta),
		OswaldE:                  finiteOrZero(a.OswaldE),
		CD0Total:                 finiteOrZero(a.CD0Total),
		CDWave:                   finiteOrZero(a.CDWave),
		LDMax:                    finiteOrZero(a.LDMax),
		Mdd:                      finiteOrZero(a.Mdd),
		TrimAlphaDeg:             finiteOrZero(a.TrimAlphaDeg),
		TrimDeflDeg:              finiteOrZero(a.TrimDeflDeg),
		TrimCL:                   finiteOrZero(a.TrimCL),
		TrimCD:                   finiteOrZero(a.TrimCD),
		TrimConverged:            a.TrimConverged,
		TrimSlotName:             a.TrimSlotName,
		RocketMode:               a.RocketMode,
		RocketXCP:                finiteOrZero(a.RocketXCP),
		RocketXCGWet:             finiteOrZero(a.RocketXCGWet),
		RocketXCGDry:             finiteOrZero(a.RocketXCGDry),
		RocketStaticMarginWetCal: finiteOrZero(a.RocketStaticMarginWetCal),
		RocketStaticMarginDryCal: finiteOrZero(a.RocketStaticMarginDryCal),
		RocketCNAlpha:            finiteOrZero(a.RocketCNAlpha),
		GainMarginDB:             finiteOrZero(fl.Margins.GainMarginDB),
		PhaseMarginDeg:           finiteOrZero(fl.Margins.PhaseMarginDeg),
		DelayMarginS:             finiteOrZero(fl.Margins.DelayMarginS),
		MIL9490Pass:              fl.Margins.MIL9490Pass,
	}
	if sweep := c.LastAeroSweepSnapshot(); sweep != nil {
		sm := sweep.Stability
		if out.CLAlpha == 0 && sm.CLAlpha != 0 {
			out.CLAlpha = finiteOrZero(sm.CLAlpha)
		}
		if out.CmAlpha == 0 && sm.CmAlpha != 0 {
			out.CmAlpha = finiteOrZero(sm.CmAlpha)
		}
		if out.CnBeta == 0 && sm.CnBeta != 0 {
			out.CnBeta = finiteOrZero(sm.CnBeta)
		}
		if out.ClBeta == 0 && sm.ClBeta != 0 {
			out.ClBeta = finiteOrZero(sm.ClBeta)
		}
		if out.XNP == 0 && sm.XNPM != 0 {
			out.XNP = finiteOrZero(sm.XNPM)
		}
		if out.StaticMarginPct == 0 && sm.StaticMarginPct != 0 {
			out.StaticMarginPct = finiteOrZero(sm.StaticMarginPct)
		}
	}
	if tr := c.LastCoupledTrimSnapshot(); tr != nil && tr.Converged {
		out.TrimAlphaDeg = finiteOrZero(tr.AlphaDeg)
		out.TrimDeflDeg = finiteOrZero(tr.ControlDeflDeg)
		out.TrimCL = finiteOrZero(tr.CLTrim)
		out.TrimCD = finiteOrZero(tr.CDTrim)
		out.TrimConverged = true
	}
	if fl.HQ != nil {
		out.HQLevel = fl.HQ.OverallLevel
		out.CooperHarper = fl.HQ.CooperHarperEst
		for _, md := range fl.HQ.Modes {
			out.EigenModes = append(out.EigenModes, StabilityEigenModeRow{
				Name:      md.Name,
				FreqRadS:  finiteOrZero(md.OmegaN),
				Damping:   finiteOrZero(md.Zeta),
				PeriodSec: finiteOrZero(md.PeriodS),
				Level:     md.Level,
			})
		}
	}
	return out
}

// BuildSAWEMassExport constructs a SAWE RP-8A weight, CG, and inertia table
// from LiveMass, discrete model.MassItems, and placed hardware items.
func (c *Controller) BuildSAWEMassExport() SAWEMassExport {
	var m *model.AircraftModel
	if c != nil && c.Store != nil {
		m = c.Store.Snapshot()
	}
	var lm = c.LiveMass
	var hw = c.LiveHardware
	if c != nil {
		c.mu.RLock()
		lm = c.LiveMass
		hw = c.LiveHardware
		c.mu.RUnlock()
	}
	var mName, revID string
	if m != nil {
		mName = m.Meta.Name
		revID = string(m.Revision)
	}
	if sawe := c.LiveSAWEBreakdown(); len(sawe.Rows) > 0 || sawe.TotalMassKg > 0 {
		rows := make([]SAWEMassRow, 0, len(sawe.Rows))
		for _, r := range sawe.Rows {
			rows = append(rows, SAWEMassRow{
				ID:       r.ID,
				Name:     r.Name,
				Category: r.Group,
				Source:   r.Source,
				MassKg:   finiteOrZero(r.MassKg),
				PctMTOW:  finiteOrZero(r.PctMTOW),
				Xm:       finiteOrZero(r.CGCAD.X),
				Ym:       finiteOrZero(r.CGCAD.Y),
				Zm:       finiteOrZero(r.CGCAD.Z),
				Ixx:      finiteOrZero(r.IxxKgM2),
				Iyy:      finiteOrZero(r.IyyKgM2),
				Izz:      finiteOrZero(r.IzzKgM2),
				Ixz:      finiteOrZero(r.IxzKgM2),
			})
		}
		byGroup := make(map[string]float64, len(sawe.Groups))
		for _, g := range sawe.Groups {
			byGroup[g.Group] = finiteOrZero(g.MassKg)
		}
		return SAWEMassExport{
			SchemaVersion: "aperture.sawe_mass.v1",
			ModelName:     mName,
			RevisionID:    revID,
			TotalMassKg:   finiteOrZero(sawe.TotalMassKg),
			FuelKg:        finiteOrZero(sawe.FuelMassKg),
			PayloadKg:     finiteOrZero(sawe.PayloadKg),
			CGCAD:         [3]float64{finiteOrZero(sawe.CGCAD.X), finiteOrZero(sawe.CGCAD.Y), finiteOrZero(sawe.CGCAD.Z)},
			CGPctMAC:      finiteOrZero(sawe.CGPctMAC),
			Ixx:           finiteOrZero(sawe.IxxKgM2),
			Iyy:           finiteOrZero(sawe.IyyKgM2),
			Izz:           finiteOrZero(sawe.IzzKgM2),
			Ixy:           finiteOrZero(lm.I.At(0, 1)),
			Ixz:           finiteOrZero(sawe.IxzKgM2),
			Iyz:           finiteOrZero(lm.I.At(1, 2)),
			ByGroupKg:     byGroup,
			Items:         rows,
		}
	}
	totalKg := finiteOrZero(lm.MassKg)
	var rows []SAWEMassRow
	if m != nil {
		for _, it := range m.MassItems {
			mk := finiteOrZero(it.MassKg + it.FuelMassKg)
			pct := 0.0
			if totalKg > 1e-9 {
				pct = finiteOrZero(100.0 * mk / totalKg)
			}
			rows = append(rows, SAWEMassRow{
				ID:       it.ID,
				Name:     it.Name,
				Category: it.Category,
				Source:   "mass_item",
				MassKg:   mk,
				PctMTOW:  pct,
				Xm:       finiteOrZero(it.CGCAD.X),
				Ym:       finiteOrZero(it.CGCAD.Y),
				Zm:       finiteOrZero(it.CGCAD.Z),
				Ixx:      finiteOrZero(it.InertiaKgM2.At(0, 0)),
				Iyy:      finiteOrZero(it.InertiaKgM2.At(1, 1)),
				Izz:      finiteOrZero(it.InertiaKgM2.At(2, 2)),
				Ixz:      finiteOrZero(it.InertiaKgM2.At(0, 2)),
			})
		}
	}
	if hw != nil {
		for _, it := range hw.Items {
			count := float64(it.InstanceCount())
			if count < 1 {
				count = 1
			}
			mk := finiteOrZero((it.DryMassKg + it.FuelCapacityKg*it.FuelFraction) * count)
			pct := 0.0
			if totalKg > 1e-9 {
				pct = finiteOrZero(100.0 * mk / totalKg)
			}
			rows = append(rows, SAWEMassRow{
				ID:       it.ID,
				Name:     it.Name,
				Category: string(it.Category),
				Source:   "hardware",
				MassKg:   mk,
				PctMTOW:  pct,
				Xm:       finiteOrZero(it.PositionCAD.X),
				Ym:       finiteOrZero(it.PositionCAD.Y),
				Zm:       finiteOrZero(it.PositionCAD.Z),
			})
		}
	}
	byGroup := make(map[string]float64, len(lm.ByGroupKg))
	for k, v := range lm.ByGroupKg {
		byGroup[k] = finiteOrZero(v)
	}
	return SAWEMassExport{
		SchemaVersion: "aperture.sawe_mass.v1",
		ModelName:     mName,
		RevisionID:    revID,
		TotalMassKg:   totalKg,
		FuelKg:        finiteOrZero(lm.FuelKg),
		PayloadKg:     finiteOrZero(lm.PayloadKg),
		CGCAD:         [3]float64{finiteOrZero(lm.CGCAD.X), finiteOrZero(lm.CGCAD.Y), finiteOrZero(lm.CGCAD.Z)},
		CGPctMAC:      finiteOrZero(lm.CGPctMAC),
		Ixx:           finiteOrZero(lm.I.At(0, 0)),
		Iyy:           finiteOrZero(lm.I.At(1, 1)),
		Izz:           finiteOrZero(lm.I.At(2, 2)),
		Ixy:           finiteOrZero(lm.I.At(0, 1)),
		Ixz:           finiteOrZero(lm.I.At(0, 2)),
		Iyz:           finiteOrZero(lm.I.At(1, 2)),
		ByGroupKg:     byGroup,
		Items:         rows,
	}
}

// BuildTelemetryExport constructs a 6-DOF flight telemetry export payload.
func (c *Controller) BuildTelemetryExport() TelemetryExport {
	var mName, revID string
	if c != nil && c.Store != nil {
		if m := c.Store.Snapshot(); m != nil {
			mName = m.Meta.Name
			revID = string(m.Revision)
		}
	}
	var frames []TelemetryFrame
	if c != nil {
		c.mu.RLock()
		if len(c.TelemHistory) > 0 {
			frames = make([]TelemetryFrame, len(c.TelemHistory))
			copy(frames, c.TelemHistory)
		} else {
			frames = []TelemetryFrame{c.LatestTelem}
		}
		c.mu.RUnlock()
	}
	samples := make([]TelemetryExportRow, 0, len(frames))
	for _, f := range frames {
		samples = append(samples, TelemetryExportRow{
			TimeSec:  finiteOrZero(f.TimeSec),
			LatDeg:   finiteOrZero(f.PosLLA[0]),
			LonDeg:   finiteOrZero(f.PosLLA[1]),
			AltM:     finiteOrZero(f.PosLLA[2]),
			VNMS:     finiteOrZero(f.VelNED[0]),
			VEMS:     finiteOrZero(f.VelNED[1]),
			VDMS:     finiteOrZero(f.VelNED[2]),
			VtasMS:   finiteOrZero(f.Vtas),
			VcasMS:   finiteOrZero(f.Vcas),
			Mach:     finiteOrZero(f.Mach),
			AlphaDeg: finiteOrZero(f.Alpha * 180.0 / math.Pi),
			BetaDeg:  finiteOrZero(f.Beta * 180.0 / math.Pi),
			NzG:      finiteOrZero(f.Nz),
			NyG:      finiteOrZero(f.Ny),
			PRadS:    finiteOrZero(f.P),
			QRadS:    finiteOrZero(f.Q),
			RRadS:    finiteOrZero(f.R),
			ThrustN:  finiteOrZero(f.Thrust),
			MassKg:   finiteOrZero(f.Mass),
			CGXm:     finiteOrZero(f.CG[0]),
			CGYm:     finiteOrZero(f.CG[1]),
			CGZm:     finiteOrZero(f.CG[2]),
		})
	}
	return TelemetryExport{
		SchemaVersion: "aperture.telemetry_6dof.v1",
		ModelName:     mName,
		RevisionID:    revID,
		SampleCount:   len(samples),
		Samples:       samples,
	}
}

// ExportDatasetBytes serializes the requested dataset or summary report while
// enforcing the Pro evalgate FeatureAeroReport license contract.
func (c *Controller) ExportDatasetBytes(kind ExportDatasetKind, format ExportDataFormat) ([]byte, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		return nil, err
	}
	switch kind {
	case ExportDatasetPolars:
		data := c.BuildAeroPolarsExport()
		switch format {
		case ExportFormatJSON:
			return json.MarshalIndent(data, "", "  ")
		case ExportFormatCSV:
			return encodeAeroPolarsCSV(data)
		default:
			return nil, fmt.Errorf("unsupported format %q for aero polars", format)
		}
	case ExportDatasetStability:
		data := c.BuildStabilityExport()
		switch format {
		case ExportFormatJSON:
			return json.MarshalIndent(data, "", "  ")
		case ExportFormatCSV:
			return encodeStabilityCSV(data)
		default:
			return nil, fmt.Errorf("unsupported format %q for stability", format)
		}
	case ExportDatasetMassSAWE:
		data := c.BuildSAWEMassExport()
		switch format {
		case ExportFormatJSON:
			return json.MarshalIndent(data, "", "  ")
		case ExportFormatCSV:
			return encodeSAWEMassCSV(data)
		default:
			return nil, fmt.Errorf("unsupported format %q for SAWE mass", format)
		}
	case ExportDatasetTelemetry:
		data := c.BuildTelemetryExport()
		switch format {
		case ExportFormatJSON:
			return json.MarshalIndent(data, "", "  ")
		case ExportFormatCSV:
			return encodeTelemetryCSV(data)
		default:
			return nil, fmt.Errorf("unsupported format %q for telemetry", format)
		}
	case ExportDatasetSummaryReport:
		switch format {
		case ExportFormatMarkdown:
			return c.BuildAeroStabilityReportMarkdown()
		case ExportFormatPDF:
			return c.BuildAeroStabilityReportPDF()
		default:
			return nil, fmt.Errorf("unsupported format %q for summary report", format)
		}
	default:
		return nil, fmt.Errorf("unsupported export dataset %q", kind)
	}
}

// ExportDatasetToPath checks Pro licensing, generates the requested export
// payload, writes it atomically to outPath, and logs user feedback.
func (c *Controller) ExportDatasetToPath(kind ExportDatasetKind, format ExportDataFormat, outPath string) error {
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		if c != nil {
			c.NotifyLicenseRequired("EXPORT", err.Error())
		}
		return err
	}
	outPath = strings.TrimSpace(outPath)
	if outPath == "" {
		return fmt.Errorf("export path is empty")
	}
	raw, err := c.ExportDatasetBytes(kind, format)
	if err != nil {
		return err
	}
	if err := writeExportFileAtomic(outPath, raw); err != nil {
		if c != nil {
			c.LogConsole("EXPORT", "Export %s (%s) failed: %v", kind, format, err)
			c.PushToast(appbase.ToastError, fmt.Sprintf("Export failed: %v", err), 5*time.Second)
		}
		return err
	}
	if c != nil {
		c.LogConsole("EXPORT", "Exported %s (%s) -> %s (%d bytes)", kind, format, outPath, len(raw))
		c.PushToast(appbase.ToastSuccess, fmt.Sprintf("Exported %s", filepath.Base(outPath)), 4*time.Second)
	}
	return nil
}

func writeExportFileAtomic(outPath string, data []byte) error {
	dir := filepath.Dir(outPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create export dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".aperture-export-*")
	if err != nil {
		return fmt.Errorf("create temp export file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write export file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close export file: %w", err)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("finalize export file: %w", err)
	}
	return nil
}

func fmtF(v float64, prec int) string {
	return strconv.FormatFloat(finiteOrZero(v), 'f', prec, 64)
}

func encodeAeroPolarsCSV(d AeroPolarsExport) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{"alpha_deg", "cl", "cd_total", "cd_i", "l_over_d"}); err != nil {
		return nil, err
	}
	for _, pt := range d.Points {
		if err := w.Write([]string{
			fmtF(pt.AlphaDeg, 4),
			fmtF(pt.CL, 6),
			fmtF(pt.CDTotal, 6),
			fmtF(pt.CDi, 6),
			fmtF(pt.LOverD, 4),
		}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func encodeStabilityCSV(d StabilityExport) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{"parameter", "value", "unit"}); err != nil {
		return nil, err
	}
	rows := [][3]string{
		{"model_name", d.ModelName, ""},
		{"mach", fmtF(d.Mach, 4), "-"},
		{"altitude", fmtF(d.AltM, 2), "m"},
		{"velocity_tas", fmtF(d.VelocityMS, 3), "m/s"},
		{"sref", fmtF(d.SRefM2, 4), "m2"},
		{"mac", fmtF(d.MAC, 4), "m"},
		{"reynolds", strconv.FormatFloat(finiteOrZero(d.Reynolds), 'e', 3, 64), "-"},
		{"x_cg", fmtF(d.XCG, 4), "m"},
		{"x_np", fmtF(d.XNP, 4), "m"},
		{"static_margin", fmtF(d.StaticMarginPct, 3), "%MAC"},
		{"cl_alpha", fmtF(d.CLAlpha, 5), "1/rad"},
		{"cm0", fmtF(d.Cm0, 5), "-"},
		{"cm_alpha", fmtF(d.CmAlpha, 5), "1/rad"},
		{"cn_beta", fmtF(d.CnBeta, 5), "1/rad"},
		{"cl_beta", fmtF(d.ClBeta, 5), "1/rad"},
		{"oswald_e", fmtF(d.OswaldE, 4), "-"},
		{"cd0_total", fmtF(d.CD0Total, 6), "-"},
		{"cd_wave", fmtF(d.CDWave, 6), "-"},
		{"ld_max", fmtF(d.LDMax, 3), "-"},
		{"m_dd", fmtF(d.Mdd, 4), "-"},
		{"trim_alpha", fmtF(d.TrimAlphaDeg, 3), "deg"},
		{"trim_deflection", fmtF(d.TrimDeflDeg, 3), "deg"},
		{"trim_cl", fmtF(d.TrimCL, 5), "-"},
		{"trim_cd", fmtF(d.TrimCD, 6), "-"},
		{"trim_converged", strconv.FormatBool(d.TrimConverged), "bool"},
		{"trim_slot", d.TrimSlotName, ""},
		{"fbw_gain_margin", fmtF(d.GainMarginDB, 3), "dB"},
		{"fbw_phase_margin", fmtF(d.PhaseMarginDeg, 3), "deg"},
		{"fbw_delay_margin", fmtF(d.DelayMarginS, 4), "s"},
		{"mil_9490_pass", strconv.FormatBool(d.MIL9490Pass), "bool"},
	}
	if d.RocketMode {
		rows = append(rows,
			[3]string{"rocket_x_cp", fmtF(d.RocketXCP, 4), "m"},
			[3]string{"rocket_x_cg_wet", fmtF(d.RocketXCGWet, 4), "m"},
			[3]string{"rocket_x_cg_dry", fmtF(d.RocketXCGDry, 4), "m"},
			[3]string{"rocket_sm_wet", fmtF(d.RocketStaticMarginWetCal, 3), "cal"},
			[3]string{"rocket_sm_dry", fmtF(d.RocketStaticMarginDryCal, 3), "cal"},
			[3]string{"rocket_cn_alpha", fmtF(d.RocketCNAlpha, 4), "1/rad"},
		)
	}
	for _, r := range rows {
		if err := w.Write([]string{r[0], r[1], r[2]}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func encodeSAWEMassCSV(d SAWEMassExport) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{
		"id", "name", "category", "source", "mass_kg", "pct_mtow",
		"x_m", "y_m", "z_m", "ixx_kgm2", "iyy_kgm2", "izz_kgm2", "ixz_kgm2",
	}); err != nil {
		return nil, err
	}
	for _, it := range d.Items {
		if err := w.Write([]string{
			it.ID, it.Name, it.Category, it.Source,
			fmtF(it.MassKg, 3), fmtF(it.PctMTOW, 2),
			fmtF(it.Xm, 4), fmtF(it.Ym, 4), fmtF(it.Zm, 4),
			fmtF(it.Ixx, 3), fmtF(it.Iyy, 3), fmtF(it.Izz, 3), fmtF(it.Ixz, 3),
		}); err != nil {
			return nil, err
		}
	}
	if err := w.Write([]string{
		"TOTAL", "Composite Aircraft", "total", "rollup",
		fmtF(d.TotalMassKg, 3), "100.00",
		fmtF(d.CGCAD[0], 4), fmtF(d.CGCAD[1], 4), fmtF(d.CGCAD[2], 4),
		fmtF(d.Ixx, 3), fmtF(d.Iyy, 3), fmtF(d.Izz, 3), fmtF(d.Ixz, 3),
	}); err != nil {
		return nil, err
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func encodeTelemetryCSV(d TelemetryExport) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{
		"time_s", "lat_deg", "lon_deg", "alt_m",
		"vn_ms", "ve_ms", "vd_ms", "vtas_ms", "vcas_ms", "mach",
		"alpha_deg", "beta_deg", "nz_g", "ny_g",
		"p_rad_s", "q_rad_s", "r_rad_s",
		"thrust_n", "mass_kg", "cg_x_m", "cg_y_m", "cg_z_m",
	}); err != nil {
		return nil, err
	}
	for _, s := range d.Samples {
		if err := w.Write([]string{
			fmtF(s.TimeSec, 4), fmtF(s.LatDeg, 6), fmtF(s.LonDeg, 6), fmtF(s.AltM, 2),
			fmtF(s.VNMS, 3), fmtF(s.VEMS, 3), fmtF(s.VDMS, 3),
			fmtF(s.VtasMS, 3), fmtF(s.VcasMS, 3), fmtF(s.Mach, 4),
			fmtF(s.AlphaDeg, 3), fmtF(s.BetaDeg, 3), fmtF(s.NzG, 3), fmtF(s.NyG, 3),
			fmtF(s.PRadS, 4), fmtF(s.QRadS, 4), fmtF(s.RRadS, 4),
			fmtF(s.ThrustN, 2), fmtF(s.MassKg, 3),
			fmtF(s.CGXm, 4), fmtF(s.CGYm, 4), fmtF(s.CGZm, 4),
		}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// ExportDatasetMenuOptions returns the human-readable dataset labels for UI selectors.
func ExportDatasetMenuOptions() []string {
	return []string{
		"Aero Polars",
		"Stability Derivatives",
		"SAWE Mass & Inertia",
		"6-DOF Telemetry",
		"Aero & Stability Report",
	}
}

// ExportDatasetFromLabel maps a UI label to its canonical ExportDatasetKind.
func ExportDatasetFromLabel(label string) ExportDatasetKind {
	switch label {
	case "Stability Derivatives":
		return ExportDatasetStability
	case "SAWE Mass & Inertia":
		return ExportDatasetMassSAWE
	case "6-DOF Telemetry":
		return ExportDatasetTelemetry
	case "Aero & Stability Report":
		return ExportDatasetSummaryReport
	default:
		return ExportDatasetPolars
	}
}

// ExportFormatsForDataset returns the valid file formats for a given dataset.
func ExportFormatsForDataset(kind ExportDatasetKind) []string {
	if kind == ExportDatasetSummaryReport {
		return []string{"PDF", "Markdown"}
	}
	return []string{"CSV", "JSON"}
}

// ExportFormatFromLabel maps a UI format label to its ExportDataFormat and save filter.
func ExportFormatFromLabel(label string) (format ExportDataFormat, ext, filterLabel, pattern string) {
	switch strings.ToUpper(strings.TrimSpace(label)) {
	case "JSON":
		return ExportFormatJSON, "json", "JSON Data (*.json)", "*.json"
	case "PDF":
		return ExportFormatPDF, "pdf", "PDF/A Report (*.pdf)", "*.pdf"
	case "MARKDOWN", "MD":
		return ExportFormatMarkdown, "md", "Markdown Report (*.md)", "*.md"
	default:
		return ExportFormatCSV, "csv", "CSV Table (*.csv)", "*.csv"
	}
}

// SortedSAWEGroupKeys returns deterministic SAWE group keys for display or export.
func SortedSAWEGroupKeys(m map[string]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

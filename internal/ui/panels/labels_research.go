//go:build internal_research

package panels

import (
	"fmt"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var materialCategoryOptions = []matCatOption{
	{label: "All", cat: ""},
	{label: "Aluminum", cat: materials.CategoryAluminum},
	{label: "Titanium", cat: materials.CategoryTitanium},
	{label: "Superalloy", cat: materials.CategorySuperalloy},
	{label: "Steel", cat: materials.CategorySteel},
	{label: "Composite", cat: materials.CategoryComposite},
	{label: "Core", cat: materials.CategoryCore},
	{label: "Ceramic/TPS", cat: materials.CategoryCeramicTPS},
	{label: "RAM/Stealth", cat: materials.CategoryRAMStealth},
	{label: "Polymer", cat: materials.CategoryPolymerElastomer},
	{label: "Copper/Refr", cat: materials.CategoryCopperRefractory},
	{label: "Fastener", cat: materials.CategoryFastenerBearing},
}

const materialSearchPlaceholder = "Search 300+ aerospace materials (name, AMS/CMH-17, Inconel, Ti, CFRP, RAM)..."

var evoPartOptions = [6]evoPartOption{
	{
		kind:     evo.PartFullAircraft,
		title:    "Full Aircraft",
		subtitle: "11-gene coupled wing, tail, fuselage, propulsion & CG",
	},
	{
		kind:     evo.PartWingPlanform,
		title:    "Wing Planform & LO",
		subtitle: "Sweep, taper & span for lift + low radar signature",
	},
	{
		kind:     evo.PartAirfoilCST,
		title:    "Airfoil CST Section",
		subtitle: "Cross-section camber & thickness for higher L/D",
	},
	{
		kind:     evo.PartWingboxRibTopology,
		title:    "SIMP Rib Topology",
		subtitle: "Lightweight internal wingbox structure under load",
	},
	{
		kind:     evo.PartStealthChineTail,
		title:    "Chine & Tail Alignment",
		subtitle: "V-tail cant angle & edge alignment for low RCS",
	},
	{
		kind:     evo.PartSDuctNozzle,
		title:    "S-Duct & Exhaust Nozzle",
		subtitle: "Intake shielding & 2D nozzle shaping for low IR/RCS",
	},
}

var evoObjectiveOptions = []evoObjectiveOption{
	{preset: evo.ObjectiveBalanced, label: "Balanced"},
	{preset: evo.ObjectiveMaxRange, label: "Max Range (L/D)"},
	{preset: evo.ObjectiveMinRCS, label: "Min Radar (RCS)"},
	{preset: evo.ObjectiveLightWeight, label: "Lightest Weight"},
}

var evoInverseConfigLabels = []string{"Conventional", "Stealth V-Tail", "Canard Delta", "Forward Swept"}

var evoCompactAxisLabels = []string{"L/D vs RCS", "Range vs Turn", "Mass vs SM"}

const (
	evoArchetypeSecondLabel = "Deep Stealth"
	evoHOFMetricHeader      = "RCS"
	evoStealthModelLabel    = "RCS"
)

func evoHOFMetricValue(c evo.Candidate) string {
	return fmt.Sprintf("%.1f", c.Metrics["frontal_rcs_dbsm"])
}

func evoParetoDefaultYAxis() (string, string, string) {
	return "Frontal RCS", "dBsm", "frontal_rcs_dbsm"
}

func appendCopilotObservablesRow(rows []copilotRow, lastCop neural.AirframeCopilotReport) []copilotRow {
	return append(rows, copilotRow{
		kind:  rowKindMetric,
		even:  true,
		label: "Stealth X-Band Advisor",
		value: fmt.Sprintf("Frontal %.1f dBsm | Broadside %.1f dBsm | Edge Delta %+.1f deg",
			lastCop.StealthAdvisor.FrontalXBandRCSDBSM,
			lastCop.StealthAdvisor.BroadsideXBandRCSDBSM,
			lastCop.StealthAdvisor.OptEdgeSweepDeltaDeg),
	})
}

func appendObservablesViewportToggle(rows []func(gtx layout.Context) layout.Dimensions, p *IDEStructurePanel, th *theme.Theme) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	return append(rows, func(gtx layout.Context) layout.Dimensions {
		isRCS := c.Shading == swrast.ShadingColormap && c.ShowRCSOverlay
		return components.PropRowToggle(gtx, th, "RCS Overlay", isRCS, false, &p.togRCS, func() {
			if isRCS {
				c.ShowRCSOverlay = false
				c.Shading = swrast.ShadingMatte
			} else {
				c.ShowRCSOverlay = true
				c.Colormap = "turbo"
				c.Shading = swrast.ShadingColormap
			}
			c.RebuildScene()
		})
	})
}

func kinematicsDeltaRow(gtx layout.Context, th *theme.Theme, c *app.Controller) layout.Dimensions {
	return components.PropRowText(gtx, th, "Delta CD0 / RCS", fmt.Sprintf("%+.4f / +%.1f dB", c.LiveKinDeltas.DeltaCD0, c.LiveKinDeltas.DeltaRCSdB), false)
}

func appendCadObservablesKPI(kpis []components.KPI, dRCS float64, rcsTone components.Tone) []components.KPI {
	return append(kpis, components.KPI{Label: "Delta RCS", Value: fmt.Sprintf("+%.1f dB", dRCS), Badge: "LIVE", Tone: rcsTone})
}

func appendPLMObservablesRow(rows []layout.Widget, th *theme.Theme, bvrDelta float64) []layout.Widget {
	return append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropRowText(gtx, th, "BVR Delta", fmt.Sprintf("%+.0f km (X-Band)", bvrDelta), false)
	})
}

func appendEvoNicheObservablesRow(rows [][]components.TableCell, c evo.Candidate) [][]components.TableCell {
	return append(rows, []components.TableCell{{Text: "Frontal RCS"}, {Text: fmt.Sprintf("%.1f dBsm", c.Metrics["frontal_rcs_dbsm"])}})
}

func appendEvoDiffObservablesRow(addDiffRow func(string, float64, float64, string, string, bool), b, a map[string]float64) {
	addDiffRow("Frontal RCS", b["frontal_rcs_dbsm"], a["frontal_rcs_dbsm"], "%.1f dBsm", "%+.1f dB", false)
}

func evoMaxRCSSliderWidget(p *EvoStudioPanel, th *theme.Theme, st app.LiveEvoSnapshot) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Frontal RCS", fmt.Sprintf("%+.1f dBsm", st.MaxRCSdBsm), &p.slMaxRCS, st.MaxRCSdBsm, -40.0, 20.0)
		if (ev.Changed || ev.DragEnd) && !st.Running {
			p.ctrl.SetEvoMaxRCSdBsm(ev.Value)
		}
		return d
	}
}

func inverseMaxRCSSliderWidget(p *EvoStudioPanel, th *theme.Theme, in *neural.InverseDesignerInput, minTW float64) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Max Frontal RCS", fmt.Sprintf("%+.1f dBsm", in.TargetFrontalRCSDBSM), &p.slInvMaxRCS, in.TargetFrontalRCSDBSM, -40, 15)
		if ev.Changed || ev.DragEnd {
			in.TargetFrontalRCSDBSM = ev.Value
			p.ctrl.SetInverseDesignerInput(*in, minTW)
		}
		return d
	}
}

func ideDockObservablesRows(rcsFront, bvrDelta, ramLabel string) []struct {
	cat   bool
	label string
	val   string
} {
	return []struct {
		cat   bool
		label string
		val   string
	}{
		{cat: true, label: "Observables (RF / Optical)"},
		{label: "Frontal Median RCS", val: rcsFront},
		{label: "Detection Range Delta", val: bvrDelta},
		{label: "Surface Coating", val: ramLabel},
	}
}

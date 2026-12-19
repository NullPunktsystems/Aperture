//go:build !internal_research

package panels

import (
	"fmt"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/evo/neural"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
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
	{label: "Polymer", cat: materials.CategoryPolymerElastomer},
	{label: "Copper/Refr", cat: materials.CategoryCopperRefractory},
	{label: "Fastener", cat: materials.CategoryFastenerBearing},
}

const materialSearchPlaceholder = "Search 300+ aerospace materials (name, AMS/CMH-17, Inconel, Ti, CFRP)..."

var evoPartOptions = [6]evoPartOption{
	{
		kind:     evo.PartFullAircraft,
		title:    "Full Aircraft",
		subtitle: "11-gene coupled wing, tail, fuselage, propulsion & CG",
	},
	{
		kind:     evo.PartWingPlanform,
		title:    "Wing Planform",
		subtitle: "Sweep, taper & span for high L/D & structural efficiency",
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
		subtitle: "V-tail cant angle & edge alignment for clean airflow",
	},
	{
		kind:     evo.PartSDuctNozzle,
		title:    "S-Duct & Exhaust Nozzle",
		subtitle: "Intake ducting & 2D nozzle shaping for pressure recovery",
	},
}

var evoObjectiveOptions = []evoObjectiveOption{
	{preset: evo.ObjectiveBalanced, label: "Balanced"},
	{preset: evo.ObjectiveMaxRange, label: "Max Range (L/D)"},
	{preset: evo.ObjectiveLightWeight, label: "Lightest Weight"},
}

var evoInverseConfigLabels = []string{"Conventional", "V-Tail", "Canard Delta", "Forward Swept"}

var evoCompactAxisLabels = []string{"L/D vs Mass", "Range vs Turn", "Mass vs SM"}

const (
	evoArchetypeSecondLabel = "High Endurance"
	evoHOFMetricHeader      = "Mass"
	evoStealthModelLabel    = "Aux"
)

func evoHOFMetricValue(c evo.Candidate) string {
	return fmt.Sprintf("%.0f kg", c.Metrics["wing_mass_kg"])
}

func evoParetoDefaultYAxis() (string, string, string) {
	return "Mass", "kg", "wing_mass_kg"
}

func appendCopilotObservablesRow(rows []copilotRow, _ neural.AirframeCopilotReport) []copilotRow {
	return rows
}

func appendObservablesViewportToggle(rows []func(gtx layout.Context) layout.Dimensions, _ *IDEStructurePanel, _ *theme.Theme) []func(gtx layout.Context) layout.Dimensions {
	return rows
}

func kinematicsDeltaRow(gtx layout.Context, th *theme.Theme, c *app.Controller) layout.Dimensions {
	return components.PropRowText(gtx, th, "Delta CD0", fmt.Sprintf("%+.4f", c.LiveKinDeltas.DeltaCD0), false)
}

func appendCadObservablesKPI(kpis []components.KPI, _ float64, _ components.Tone) []components.KPI {
	return kpis
}

func appendPLMObservablesRow(rows []layout.Widget, _ *theme.Theme, _ float64) []layout.Widget {
	return rows
}

func appendEvoNicheObservablesRow(rows [][]components.TableCell, c evo.Candidate) [][]components.TableCell {
	return append(rows, []components.TableCell{{Text: "Wing Mass"}, {Text: fmt.Sprintf("%.0f kg", c.Metrics["wing_mass_kg"])}})
}

func appendEvoDiffObservablesRow(addDiffRow func(string, float64, float64, string, string, bool), _ map[string]float64, _ map[string]float64) {
	_ = addDiffRow
}

func evoMaxRCSSliderWidget(_ *EvoStudioPanel, _ *theme.Theme, _ app.LiveEvoSnapshot) layout.Widget {
	return nil
}

func inverseMaxRCSSliderWidget(_ *EvoStudioPanel, _ *theme.Theme, _ *neural.InverseDesignerInput, _ float64) layout.Widget {
	return nil
}

func ideDockObservablesRows(_ string, _ string, _ string) []struct {
	cat   bool
	label string
	val   string
} {
	return nil
}

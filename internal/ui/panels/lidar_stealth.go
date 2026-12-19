//go:build internal_research

package panels

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/radar/lidar"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type lidarWavelengthOpt struct {
	label string
	nm    float64
}

type lidarWeatherOpt struct {
	label   string
	weather lidar.WeatherCondition
}

var (
	lidarWavelengthOpts = [3]lidarWavelengthOpt{
		{label: "905 nm", nm: 905},
		{label: "1064 nm", nm: 1064},
		{label: "1550 nm", nm: 1550},
	}
	lidarWeatherOpts = [4]lidarWeatherOpt{
		{label: "Clear", weather: lidar.WeatherClear},
		{label: "Haze", weather: lidar.WeatherHaze},
		{label: "Fog", weather: lidar.WeatherFog},
		{label: "Rain", weather: lidar.WeatherRain},
	}
)

// LiDARStealthPanel renders Aperture's interactive optical/LiDAR stealth
// analysis panel wired to pkg/radar/lidar and Gongjang-core/pkg/optics/lidar.
type LiDARStealthPanel struct {
	ctrl *app.Controller

	wlIdx      int
	weatherIdx int
	coatingIdx int
	coatings   []lidar.CoatingMaterial

	wlClicks      [3]widget.Clickable
	weatherClicks [4]widget.Clickable
	btnCoatPrev   widget.Clickable
	btnCoatNext   widget.Clickable
	btnRun        widget.Clickable
	list          widget.List

	summary *lidar.StealthSummary
	lastErr string
}

// NewLiDARStealthPanel creates a LiDARStealthPanel seeded with the embedded
// Gongjang-core optical coating catalog.
func NewLiDARStealthPanel(ctrl *app.Controller) *LiDARStealthPanel {
	p := &LiDARStealthPanel{
		ctrl:       ctrl,
		wlIdx:      1, // 1064 nm tactical default
		weatherIdx: 0, // Clear default
	}
	p.ensureCatalog()
	return p
}

func (p *LiDARStealthPanel) ID() dock.PanelID { return "lidar_stealth" }

func (p *LiDARStealthPanel) Title() string { return "LiDAR Stealth" }

func (p *LiDARStealthPanel) ensureCatalog() {
	if len(p.coatings) > 0 {
		return
	}
	if cat, err := lidar.DefaultCatalog(); err == nil && cat != nil {
		p.coatings = cat.List()
		for i, c := range p.coatings {
			if strings.EqualFold(c.ID, "lo_dark_matte") {
				p.coatingIdx = i
				break
			}
		}
	}
}

// SetWavelengthNM selects the closest supported LiDAR wavelength preset (905/1064/1550 nm).
func (p *LiDARStealthPanel) SetWavelengthNM(nm float64) {
	bestIdx := 1
	bestDiff := math.Inf(1)
	for i, opt := range lidarWavelengthOpts {
		if d := math.Abs(opt.nm - nm); d < bestDiff {
			bestDiff = d
			bestIdx = i
		}
	}
	p.wlIdx = bestIdx
}

// SetWeather selects the atmospheric visibility condition (Clear/Haze/Fog/Rain).
func (p *LiDARStealthPanel) SetWeather(w lidar.WeatherCondition) {
	for i, opt := range lidarWeatherOpts {
		if opt.weather == w {
			p.weatherIdx = i
			return
		}
	}
}

// SetCoatingID selects an optical coating from the Gongjang-core catalog by ID.
func (p *LiDARStealthPanel) SetCoatingID(id string) {
	p.ensureCatalog()
	for i, c := range p.coatings {
		if strings.EqualFold(c.ID, strings.TrimSpace(id)) {
			p.coatingIdx = i
			return
		}
	}
}

// Summary returns the latest computed LiDAR stealth summary, if any.
func (p *LiDARStealthPanel) Summary() *lidar.StealthSummary { return p.summary }

func (p *LiDARStealthPanel) selectedCoating() lidar.CoatingMaterial {
	p.ensureCatalog()
	if len(p.coatings) == 0 {
		return lidar.CoatingMaterial{ID: "lo_dark_matte", Name: "LO Dark Matte"}
	}
	p.coatingIdx = clampInt(p.coatingIdx, 0, len(p.coatings)-1)
	return p.coatings[p.coatingIdx]
}

func (p *LiDARStealthPanel) selectedSensor() lidar.SensorSpec {
	switch lidarWavelengthOpts[clampInt(p.wlIdx, 0, len(lidarWavelengthOpts)-1)].nm {
	case 905:
		return lidar.PresetAutomotive905()
	case 1550:
		return lidar.PresetEyeSafe1550()
	default:
		return lidar.PresetTactical1064()
	}
}

// RunAnalysis executes pkg/radar/lidar.ComputeAircraftLiDARStealth on the active
// aircraft model using the currently selected wavelength, weather, and coating.
func (p *LiDARStealthPanel) RunAnalysis() (*lidar.StealthSummary, error) {
	p.ensureCatalog()
	if p.ctrl == nil || p.ctrl.Store == nil {
		err := fmt.Errorf("lidar stealth: no active aircraft controller")
		p.lastErr = err.Error()
		return nil, err
	}
	m := p.ctrl.Store.Snapshot()
	coating := p.selectedCoating()
	weather := lidarWeatherOpts[clampInt(p.weatherIdx, 0, len(lidarWeatherOpts)-1)].weather
	cfg := lidar.DetectionConfig{
		Sensor:         p.selectedSensor(),
		Atmosphere:     lidar.AtmospherePreset(weather),
		AzimuthStepDeg: 15.0,
	}
	res, err := lidar.ComputeAircraftLiDARStealth(m, coating.ID, cfg)
	if err != nil {
		p.lastErr = err.Error()
		return nil, err
	}
	p.summary = res
	p.lastErr = ""
	p.ctrl.LogConsole("LIDAR", "LiDAR Stealth %.0fnm (%s, %s): Peak LCS %.4f m² @ %.0f° | R90 %.2f km",
		res.WavelengthNM, coating.ID, weather, res.PeakLCS_M2, res.PeakAzimuthDeg, res.MaxRange90M/1000.0)
	p.ctrl.MarkDirty(app.DirtyLayout)
	return res, nil
}

// Layout renders the full dockable LiDAR Stealth panel.
func (p *LiDARStealthPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.ensureCatalog()
	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "LiDAR Optical Stealth", nil)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return p.LayoutSection(gtx, th)
		}),
	)
}

// LayoutSection renders the interactive LiDAR Stealth controls and tabular
// results inside any parent container or Stealth/Radar panel.
func (p *LiDARStealthPanel) LayoutSection(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.ensureCatalog()
	p.list.Axis = layout.Vertical
	coating := p.selectedCoating()
	wlNM := lidarWavelengthOpts[clampInt(p.wlIdx, 0, len(lidarWavelengthOpts)-1)].nm
	refl := coating.ReflectanceAt(wlNM)
	coatLabel := fmt.Sprintf("%s (ρ=%.2f)", coating.Name, refl)

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "LiDAR Sensor & Atmosphere", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutButtonRow(gtx, th, "Wavelength", len(lidarWavelengthOpts), func(i int) (string, bool, *widget.Clickable, func()) {
				idx := i
				return lidarWavelengthOpts[idx].label, p.wlIdx == idx, &p.wlClicks[idx], func() {
					p.wlIdx = idx
				}
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutButtonRow(gtx, th, "Visibility", len(lidarWeatherOpts), func(i int) (string, bool, *widget.Clickable, func()) {
				idx := i
				return lidarWeatherOpts[idx].label, p.weatherIdx == idx, &p.weatherClicks[idx], func() {
					p.weatherIdx = idx
				}
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Optical Coating", coatLabel, false,
				&p.btnCoatPrev, &p.btnCoatNext,
				func() {
					if len(p.coatings) > 0 {
						p.coatingIdx = (p.coatingIdx - 1 + len(p.coatings)) % len(p.coatings)
					}
				},
				func() {
					if len(p.coatings) > 0 {
						p.coatingIdx = (p.coatingIdx + 1) % len(p.coatings)
					}
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.btnRun, "Run LiDAR Stealth", components.ButtonPrimary, components.ButtonCompact, false, func() {
					_, _ = p.RunAnalysis()
				})
			})
		},
	}

	if p.lastErr != "" {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, p.lastErr)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.StatusCritical
				return lbl.Layout(gtx)
			})
		})
	}

	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "LiDAR Stealth Signature & Range", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return p.layoutResultsTable(gtx, th)
		},
	)

	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *LiDARStealthPanel) layoutButtonRow(
	gtx layout.Context,
	th *theme.Theme,
	label string,
	count int,
	itemFn func(i int) (string, bool, *widget.Clickable, func()),
) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, 0, count+1)
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Dp(unit.Dp(84))
			lbl := panelLabel(th, label)
			lbl.TextSize = unit.Sp(12)
			lbl.Color = th.Pal.TextSecondary
			return lbl.Layout(gtx)
		}))
		for i := 0; i < count; i++ {
			txt, active, clk, onClick := itemFn(i)
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, clk, txt, active, onClick)
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

func (p *LiDARStealthPanel) layoutResultsTable(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.summary == nil {
		tableRows := [][]components.TableCell{
			{{Text: "Status"}, {Text: "Click Run LiDAR Stealth to evaluate 360° LCS & Rmax"}},
		}
		return components.DenseGridTable(gtx, th, []string{"Metric", "Value"}, []float32{0.42, 0.58}, tableRows)
	}
	s := p.summary
	hotspot := "None"
	if len(s.PeakViewHotspots) > 0 {
		h := s.PeakViewHotspots[0]
		hotspot = fmt.Sprintf("%s (%.4f m² · %.1f%%)", h.FacetID, h.LCS_M2, h.SharePct)
	}
	tableRows := [][]components.TableCell{
		{{Text: "Mean LCS"}, {Text: fmt.Sprintf("%.4f m² (%.1f dBsm)", s.MeanLCS_M2, s.MeanLCS_dBsm)}},
		{{Text: "Peak LCS"}, {Text: fmt.Sprintf("%.4f m² (%.1f dBsm)", s.PeakLCS_M2, s.PeakLCS_dBsm)}},
		{{Text: "Max Range (Pd=50%)"}, {Text: fmt.Sprintf("%.2f km (%.0f m)", s.MaxRange50M/1000.0, s.MaxRange50M)}},
		{{Text: "Max Range (Pd=90%)"}, {Text: fmt.Sprintf("%.2f km (%.0f m)", s.MaxRange90M/1000.0, s.MaxRange90M)}},
		{{Text: "Peak Azimuth"}, {Text: fmt.Sprintf("%.1f°", s.PeakAzimuthDeg)}},
		{{Text: "Top Hotspot"}, {Text: hotspot}},
	}
	return components.DenseGridTable(gtx, th, []string{"Metric", "Value"}, []float32{0.42, 0.58}, tableRows)
}

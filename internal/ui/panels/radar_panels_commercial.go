//go:build !internal_research

package panels

import (
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// RadarRCSPolarPanel is a neutral placeholder in commercial builds.
type RadarRCSPolarPanel struct {
	ctrl *app.Controller
}

func (p *RadarRCSPolarPanel) ID() dock.PanelID { return "radar_rcs_polar" }
func (p *RadarRCSPolarPanel) Title() string    { return "Analysis Module" }
func (p *RadarRCSPolarPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return textLinesPanel(gtx, th, []string{"Optional analysis module is not enabled in the commercial edition."})
}

// RadarBVRAuditPanel is a neutral placeholder in commercial builds.
type RadarBVRAuditPanel struct {
	ctrl *app.Controller
}

func (p *RadarBVRAuditPanel) ID() dock.PanelID { return "radar_bvr_audit" }
func (p *RadarBVRAuditPanel) Title() string    { return "Analysis Audit" }
func (p *RadarBVRAuditPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return textLinesPanel(gtx, th, []string{"Optional analysis module is not enabled in the commercial edition."})
}

// LiDARStealthPanel is a neutral placeholder in commercial builds.
type LiDARStealthPanel struct {
	ctrl *app.Controller
}

// NewLiDARStealthPanel constructs the commercial placeholder panel.
func NewLiDARStealthPanel(ctrl *app.Controller) *LiDARStealthPanel {
	return &LiDARStealthPanel{ctrl: ctrl}
}

func (p *LiDARStealthPanel) ID() dock.PanelID { return "optical_analysis" }
func (p *LiDARStealthPanel) Title() string    { return "Optical Analysis" }
func (p *LiDARStealthPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return textLinesPanel(gtx, th, []string{"Optional optical analysis module is not enabled in the commercial edition."})
}

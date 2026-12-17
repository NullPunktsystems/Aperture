package panels

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	structlayout "github.com/NullPunktsystems/Aperture/pkg/structures/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// PackagingCheckSnapshot holds the immutable asynchronous result of running
// internal structure layout, 1:1 DXF plan sync, bay clearance checks, and
// ground-handling geometry checks.
type PackagingCheckSnapshot struct {
	ModelRevision model.RevisionID
	Structure     *structlayout.InternalStructureLayout
	DXFPlan       *structlayout.DXFExportPlan
	Packaging     *structlayout.PackagingCheckReport
	Ground        *structlayout.GroundHandlingReport
	Computing     bool
	LastError     string
	UpdatedAt     time.Time
}

// PackagingCheckPanel provides the Liquid Glass V4 UI for Wave 4 Blob D6:
//   - Tab 0: Internal Bay Packaging & Clearance Checker (#127)
//   - Tab 1: Parametric Internal Structure & 1:1 DXF Sync (#128)
//   - Tab 2: Ground-Handling & Landing-Gear Geometry Checks (#135)
//
// All solver evaluations and DXF file exports execute off the Gio UI thread
// with cancellation so Layout never blocks.
type PackagingCheckPanel struct {
	ctrl   *app.Controller
	inited bool
	list   widget.List

	activeTab int // 0=Bay Clearance, 1=Internal Structure, 2=Ground Handling
	tabClicks [3]widget.Clickable

	// Action buttons
	refreshBtn   widget.Clickable
	exportDXFBtn widget.Clickable
	deriveBtn    widget.Clickable

	// Section toggles
	catParamClick  widget.Clickable
	catResultClick widget.Clickable
	paramOpen      bool
	resultOpen     bool

	// Tab 0: Packaging config controls
	packCfg         structlayout.PackagingCheckConfig
	slSkinClearMM   widget.Float
	slStructClearMM widget.Float
	slItemClearMM   widget.Float
	togRibsCheck    widget.Clickable
	togExtCheck     widget.Clickable

	// Tab 1: Structure layout config controls
	structCfg         structlayout.StructureLayoutConfig
	slFrontSparPct    widget.Float
	slRearSparPct     widget.Float
	slRibSpacingM     widget.Float
	slBulkheadPitchM  widget.Float
	togLighteningHole widget.Clickable

	// Tab 2: Ground-handling config controls
	gearCfg         structlayout.LandingGearConfig
	gearDerivedRev  model.RevisionID
	gearTypeEnum    components.PropEnumState
	slMainGearX     widget.Float
	slMainHalfTrack widget.Float
	slAuxGearX      widget.Float
	slGearDropZ     widget.Float
	slPropDiamM     widget.Float

	// Optional external Keep-In / Keep-Out reference envelopes (wired in Stage 2)
	mu            sync.RWMutex
	envelopes     []structlayout.ReferenceEnvelope
	snap          PackagingCheckSnapshot
	cancelActive  context.CancelFunc
	evalSeq       uint64
	exportingDXF  bool
	lastExportMsg string
}

// NewPackagingCheckPanel creates a PackagingCheckPanel bound to ctrl.
func NewPackagingCheckPanel(ctrl *app.Controller) *PackagingCheckPanel {
	p := &PackagingCheckPanel{
		ctrl:       ctrl,
		paramOpen:  true,
		resultOpen: true,
		packCfg:    structlayout.DefaultPackagingCheckConfig(),
		structCfg:  structlayout.DefaultStructureLayoutConfig(),
	}
	p.deriveGearFromModel()
	return p
}

// ID implements dock.Panel.
func (p *PackagingCheckPanel) ID() dock.PanelID { return "packaging_check" }

// Title implements dock.Panel.
func (p *PackagingCheckPanel) Title() string { return "Packaging & Structures" }

// SetReferenceEnvelopes replaces the active Keep-In / Keep-Out reference
// envelopes (e.g. imported STEP/STL PCB or payload envelopes) and schedules
// an asynchronous re-check.
func (p *PackagingCheckPanel) SetReferenceEnvelopes(envs []structlayout.ReferenceEnvelope) {
	p.mu.Lock()
	if len(envs) > 0 {
		p.envelopes = make([]structlayout.ReferenceEnvelope, len(envs))
		copy(p.envelopes, envs)
	} else {
		p.envelopes = nil
	}
	p.mu.Unlock()
	p.TriggerAsyncEval()
}

// Snapshot returns a thread-safe copy of the most recent asynchronous result.
func (p *PackagingCheckPanel) Snapshot() PackagingCheckSnapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.snap
}

// Cancel stops any in-flight asynchronous evaluation goroutine cleanly.
func (p *PackagingCheckPanel) Cancel() {
	p.mu.Lock()
	if p.cancelActive != nil {
		p.cancelActive()
		p.cancelActive = nil
	}
	p.snap.Computing = false
	p.mu.Unlock()
}

func (p *PackagingCheckPanel) ensureInit() {
	if p.inited {
		return
	}
	p.paramOpen = true
	p.resultOpen = true
	p.mu.Lock()
	p.packCfg = structlayout.DefaultPackagingCheckConfig()
	p.structCfg = structlayout.DefaultStructureLayoutConfig()
	p.mu.Unlock()
	p.inited = true
	p.deriveGearFromModel()
	p.TriggerAsyncEval()
}

func (p *PackagingCheckPanel) currentModel() *model.AircraftModel {
	if p.ctrl == nil || p.ctrl.Store == nil {
		return nil
	}
	return p.ctrl.Store.Snapshot()
}

func (p *PackagingCheckPanel) deriveGearFromModel() {
	cur := p.currentModel()
	if cur == nil {
		cfg := structlayout.DeriveLandingGearConfig(nil, nil, p.ctrlCG())
		p.mu.Lock()
		p.gearCfg = cfg
		p.mu.Unlock()
		return
	}
	hw := p.ctrl.ActiveHardwareSnapshot()
	cfg := structlayout.DeriveLandingGearConfig(cur, hw, p.ctrlCG())
	p.mu.Lock()
	p.gearCfg = cfg
	p.gearDerivedRev = cur.Revision
	p.mu.Unlock()
}

func (p *PackagingCheckPanel) ctrlCG() math3d.Vec3 {
	if p.ctrl == nil {
		return math3d.Vec3{}
	}
	_, massSnap := p.ctrl.LiveAeroMassSnapshot()
	if massSnap.MassKg > 0 {
		return massSnap.CGCAD
	}
	if cur := p.currentModel(); cur != nil {
		return cur.Ref.MRCCAD
	}
	return math3d.Vec3{}
}

// TriggerAsyncEval cancels any prior evaluation and computes internal structure,
// 1:1 DXF plan, bay packaging clearances, and ground-handling geometry off the
// Gio UI thread.
func (p *PackagingCheckPanel) TriggerAsyncEval() {
	cur := p.currentModel()
	if cur == nil {
		return
	}
	p.mu.RLock()
	needDerive := p.gearCfg.MainGearCAD.Y == 0 && p.gearCfg.AuxGearCAD.X == 0
	p.mu.RUnlock()
	if needDerive {
		p.deriveGearFromModel()
	}
	hw := p.ctrl.ActiveHardwareSnapshot()

	p.mu.Lock()
	packCfg := p.packCfg
	structCfg := p.structCfg
	gearCfg := p.gearCfg
	if p.cancelActive != nil {
		p.cancelActive()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelActive = cancel
	p.evalSeq++
	seq := p.evalSeq
	envs := make([]structlayout.ReferenceEnvelope, len(p.envelopes))
	copy(envs, p.envelopes)
	p.snap.Computing = true
	p.mu.Unlock()

	go func() {
		defer cancel()
		if ctx.Err() != nil {
			return
		}
		var errMsgs []string
		st, err := structlayout.GenerateInternalStructure(cur, structCfg)
		if err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
		if ctx.Err() != nil {
			return
		}
		var dxfPlan *structlayout.DXFExportPlan
		if st != nil {
			if plan, derr := structlayout.BuildDXFExportPlan(st); derr == nil {
				dxfPlan = plan
			} else {
				errMsgs = append(errMsgs, derr.Error())
			}
		}
		if ctx.Err() != nil {
			return
		}
		pkgRep, perr := structlayout.CheckInternalPackaging(cur, hw, st, envs, packCfg)
		if perr != nil {
			errMsgs = append(errMsgs, perr.Error())
		}
		if ctx.Err() != nil {
			return
		}
		gndRep, gerr := structlayout.EvaluateGroundHandling(gearCfg)
		if gerr != nil {
			errMsgs = append(errMsgs, gerr.Error())
		}
		if ctx.Err() != nil {
			return
		}

		p.mu.Lock()
		if seq == p.evalSeq {
			p.snap = PackagingCheckSnapshot{
				ModelRevision: cur.Revision,
				Structure:     st,
				DXFPlan:       dxfPlan,
				Packaging:     pkgRep,
				Ground:        gndRep,
				Computing:     false,
				LastError:     strings.Join(errMsgs, "; "),
				UpdatedAt:     time.Now(),
			}
		}
		p.mu.Unlock()
		if p.ctrl != nil {
			p.ctrl.MarkDirty(app.DirtyLayout)
		}
	}()
}

// Layout renders the Packaging, Internal Structure, and Ground-Handling panel
// using Liquid Glass V4 TonalCard and Gongjang-core/pkg/ui/components primitives.
func (p *PackagingCheckPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.ensureInit()

	cur := p.currentModel()
	snap := p.Snapshot()
	if cur != nil && cur.Revision != snap.ModelRevision && !snap.Computing {
		p.mu.RLock()
		derivedRev := p.gearDerivedRev
		p.mu.RUnlock()
		if derivedRev != cur.Revision {
			p.deriveGearFromModel()
		}
		p.TriggerAsyncEval()
	}

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return components.SegmentedControl(
				gtx, th,
				[]string{"Bay Clearance", "Structure & DXF", "Ground Handling"},
				p.activeTab,
				p.tabClicks[:],
				components.SegmentedOpts{FullWidth: true},
				func(idx int) {
					p.activeTab = idx
				},
			)
		})
	})

	switch p.activeTab {
	case 0:
		rows = append(rows, p.layoutPackagingRows(th, snap)...)
	case 1:
		rows = append(rows, p.layoutStructureRows(th, snap)...)
	case 2:
		rows = append(rows, p.layoutGroundRows(th, snap)...)
	}

	p.list.Axis = layout.Vertical
	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return rows[i](gtx)
	})
}

func (p *PackagingCheckPanel) layoutPackagingRows(th *theme.Theme, snap PackagingCheckSnapshot) []layout.Widget {
	p.mu.RLock()
	packCfg := p.packCfg
	p.mu.RUnlock()
	skinMM := packCfg.MinSkinClearanceM * 1000.0
	structMM := packCfg.MinStructureClearanceM * 1000.0
	itemMM := packCfg.MinItemClearanceM * 1000.0
	components.SetSliderNorm(&p.slSkinClearMM, skinMM, 0.0, 50.0)
	components.SetSliderNorm(&p.slStructClearMM, structMM, 0.0, 50.0)
	components.SetSliderNorm(&p.slItemClearMM, itemMM, 0.0, 50.0)

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return p.layoutSummaryCard(gtx, th, "Bay Packaging Audit", snap.Computing, packagingStatusBadge(snap.Packaging), p.packagingHeadline(snap.Packaging))
	})

	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catParamClick, "Clearance Rules", p.paramOpen, func() {
			p.paramOpen = !p.paramOpen
		})
	})
	if p.paramOpen {
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "OML Skin Margin", fmt.Sprintf("%.1f mm", skinMM), &p.slSkinClearMM, skinMM, 0.0, 50.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.packCfg.MinSkinClearanceM = ev.Value / 1000.0
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Spar/Bulkhead Margin", fmt.Sprintf("%.1f mm", structMM), &p.slStructClearMM, structMM, 0.0, 50.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.packCfg.MinStructureClearanceM = ev.Value / 1000.0
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Hardware Gap", fmt.Sprintf("%.1f mm", itemMM), &p.slItemClearMM, itemMM, 0.0, 50.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.packCfg.MinItemClearanceM = ev.Value / 1000.0
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowToggle(gtx, th, "Check Ribs & Stringers", packCfg.IncludeRibsAndStringers, false, &p.togRibsCheck, func() {
					p.mu.Lock()
					p.packCfg.IncludeRibsAndStringers = !p.packCfg.IncludeRibsAndStringers
					p.mu.Unlock()
					p.TriggerAsyncEval()
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowToggle(gtx, th, "Include External Items", packCfg.CheckExternalItems, true, &p.togExtCheck, func() {
					p.mu.Lock()
					p.packCfg.CheckExternalItems = !p.packCfg.CheckExternalItems
					p.mu.Unlock()
					p.TriggerAsyncEval()
				})
			},
		)
	}

	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catResultClick, "Clearance Findings", p.resultOpen, func() {
			p.resultOpen = !p.resultOpen
		})
	})
	if p.resultOpen {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutPackagingTable(gtx, th, snap.Packaging)
			})
		})
	}
	return rows
}

func (p *PackagingCheckPanel) layoutStructureRows(th *theme.Theme, snap PackagingCheckSnapshot) []layout.Widget {
	p.mu.RLock()
	structCfg := p.structCfg
	exportBusy := p.exportingDXF
	lastExport := p.lastExportMsg
	p.mu.RUnlock()
	frontPct := structCfg.FrontSparFrac * 100.0
	rearPct := structCfg.RearSparFrac * 100.0
	ribPitch := structCfg.RibSpacingM
	bhPitch := structCfg.BulkheadSpacingM
	components.SetSliderNorm(&p.slFrontSparPct, frontPct, 10.0, 42.0)
	components.SetSliderNorm(&p.slRearSparPct, rearPct, 48.0, 85.0)
	components.SetSliderNorm(&p.slRibSpacingM, ribPitch, 0.10, 1.20)
	components.SetSliderNorm(&p.slBulkheadPitchM, bhPitch, 0.15, 1.50)

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		badge := badgeSpec{label: "READY", tone: components.ToneNeutral}
		headline := "Parametric spars, ribs, bulkheads & 1:1 DXF"
		if snap.Structure != nil {
			s := snap.Structure.Summary
			headline = fmt.Sprintf("%d spars | %d ribs | %d bulkheads | %d holes | %.1f kg",
				s.SparCount, s.RibCount, s.BulkheadCount, s.LighteningHoleCount, s.EstimatedMassKg)
		}
		return p.layoutSummaryCard(gtx, th, "Parametric Internal Structure", snap.Computing, badge, headline)
	})

	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catParamClick, "Layout Parameters", p.paramOpen, func() {
			p.paramOpen = !p.paramOpen
		})
	})
	if p.paramOpen {
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Front Spar (%c)", fmt.Sprintf("%.0f%%", frontPct), &p.slFrontSparPct, frontPct, 10.0, 42.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.structCfg.FrontSparFrac = ev.Value / 100.0
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Rear Spar (%c)", fmt.Sprintf("%.0f%%", rearPct), &p.slRearSparPct, rearPct, 48.0, 85.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.structCfg.RearSparFrac = ev.Value / 100.0
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Rib Spacing", fmt.Sprintf("%.2f m", ribPitch), &p.slRibSpacingM, ribPitch, 0.10, 1.20)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.structCfg.RibSpacingM = ev.Value
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Bulkhead Pitch", fmt.Sprintf("%.2f m", bhPitch), &p.slBulkheadPitchM, bhPitch, 0.15, 1.50)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.structCfg.BulkheadSpacingM = ev.Value
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowToggle(gtx, th, "Lightening Holes", structCfg.LighteningHoles, false, &p.togLighteningHole, func() {
					p.mu.Lock()
					p.structCfg.LighteningHoles = !p.structCfg.LighteningHoles
					p.mu.Unlock()
					p.TriggerAsyncEval()
				})
			},
		)
	}

	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catResultClick, "1:1 DXF Sync Summary", p.resultOpen, func() {
			p.resultOpen = !p.resultOpen
		})
	})
	if p.resultOpen && snap.Structure != nil {
		s := snap.Structure.Summary
		dxfParts, dxfContours := 0, 0
		if snap.DXFPlan != nil {
			dxfParts = len(snap.DXFPlan.Parts)
			dxfContours = snap.DXFPlan.TotalContours
		}
		kv := [][2]string{
			{"Wingbox Depth", fmt.Sprintf("%.1f - %.1f mm", s.MinWingboxDepthMM, s.MaxWingboxDepthMM)},
			{"Spars / Ribs", fmt.Sprintf("%d spars, %d ribs", s.SparCount, s.RibCount)},
			{"Bulkheads / Stringers", fmt.Sprintf("%d bulkheads, %d stringers", s.BulkheadCount, s.StringerCount)},
			{"Lightening Holes", fmt.Sprintf("%d circular cutouts", s.LighteningHoleCount)},
			{"DXF 1:1 Sheets", fmt.Sprintf("%d parts (%d contours)", dxfParts, dxfContours)},
			{"Est. Structural Mass", fmt.Sprintf("%.2f kg", s.EstimatedMassKg)},
		}
		for i, pair := range kv {
			k, v, even := pair[0], pair[1], i%2 == 1
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, k, v, even)
			})
		}
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			lbl := "Export 1:1 Structure DXF..."
			if exportBusy {
				lbl = "Exporting DXF..."
			}
			return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.exportDXFBtn, lbl, components.ButtonPrimary, components.ButtonCompact, false, func() {
					if !exportBusy && snap.DXFPlan != nil {
						p.triggerDXFExport(snap.DXFPlan)
					}
				})
			})
		})
		if lastExport != "" {
			msg := lastExport
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Last DXF Export", msg, false)
			})
		}
	}
	return rows
}

func (p *PackagingCheckPanel) layoutGroundRows(th *theme.Theme, snap PackagingCheckSnapshot) []layout.Widget {
	p.mu.RLock()
	gearCfg := p.gearCfg
	p.mu.RUnlock()
	gearLabel := "Tricycle"
	if gearCfg.ConfigType == structlayout.GearTaildragger {
		gearLabel = "Taildragger"
	}
	cg := gearCfg.CGCAD
	dropZ := cg.Z - gearCfg.MainGearCAD.Z
	if dropZ < 0.1 {
		dropZ = 0.5
	}
	propDia := 2.0 * gearCfg.PropellerRadiusM
	components.SetSliderNorm(&p.slMainGearX, gearCfg.MainGearCAD.X, cg.X-3.0, cg.X+3.0)
	components.SetSliderNorm(&p.slMainHalfTrack, gearCfg.MainGearCAD.Y, 0.25, 5.0)
	components.SetSliderNorm(&p.slAuxGearX, gearCfg.AuxGearCAD.X, cg.X-6.0, cg.X+6.0)
	components.SetSliderNorm(&p.slGearDropZ, dropZ, 0.20, 3.50)
	components.SetSliderNorm(&p.slPropDiamM, propDia, 0.0, 4.0)

	var rows []layout.Widget
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return p.layoutSummaryCard(gtx, th, "Ground-Handling Geometry", snap.Computing, groundStatusBadge(snap.Ground), groundHeadline(snap.Ground))
	})

	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catParamClick, "Landing Gear Geometry", p.paramOpen, func() {
			p.paramOpen = !p.paramOpen
		})
	})
	if p.paramOpen {
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowEnum(gtx, th, &p.gearTypeEnum, "Configuration", gearLabel, []string{"Tricycle", "Taildragger"}, false, func(sel string) {
					p.mu.Lock()
					if sel == "Taildragger" {
						p.gearCfg.ConfigType = structlayout.GearTaildragger
						if p.gearCfg.AuxGearCAD.X <= p.gearCfg.MainGearCAD.X {
							p.gearCfg.MainGearCAD.X = cg.X - 0.35
							p.gearCfg.AuxGearCAD.X = cg.X + 2.80
						}
					} else {
						p.gearCfg.ConfigType = structlayout.GearTricycle
						if p.gearCfg.AuxGearCAD.X >= p.gearCfg.MainGearCAD.X {
							p.gearCfg.MainGearCAD.X = cg.X + 0.35
							p.gearCfg.AuxGearCAD.X = cg.X - 2.20
						}
					}
					p.mu.Unlock()
					p.TriggerAsyncEval()
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Main Gear X", fmt.Sprintf("%.2f m", gearCfg.MainGearCAD.X), &p.slMainGearX, gearCfg.MainGearCAD.X, cg.X-3.0, cg.X+3.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.gearCfg.MainGearCAD.X = ev.Value
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Half-Track Y", fmt.Sprintf("%.2f m", gearCfg.MainGearCAD.Y), &p.slMainHalfTrack, gearCfg.MainGearCAD.Y, 0.25, 5.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.gearCfg.MainGearCAD.Y = ev.Value
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Aux Gear X", fmt.Sprintf("%.2f m", gearCfg.AuxGearCAD.X), &p.slAuxGearX, gearCfg.AuxGearCAD.X, cg.X-6.0, cg.X+6.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.gearCfg.AuxGearCAD.X = ev.Value
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "CG Ground Height", fmt.Sprintf("%.2f m", dropZ), &p.slGearDropZ, dropZ, 0.20, 3.50)
				if ev.Changed || ev.DragEnd {
					gz := cg.Z - ev.Value
					p.mu.Lock()
					p.gearCfg.MainGearCAD.Z = gz
					p.gearCfg.AuxGearCAD.Z = gz
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Propeller Dia", fmt.Sprintf("%.2f m", propDia), &p.slPropDiamM, propDia, 0.0, 4.0)
				if ev.Changed || ev.DragEnd {
					p.mu.Lock()
					p.gearCfg.PropellerRadiusM = 0.5 * ev.Value
					p.mu.Unlock()
					p.TriggerAsyncEval()
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.deriveBtn, "Auto-Derive from Model", components.ButtonSecondary, components.ButtonCompact, false, func() {
						p.deriveGearFromModel()
						p.TriggerAsyncEval()
					})
				})
			},
		)
	}

	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, &p.catResultClick, "Airworthiness Checks", p.resultOpen, func() {
			p.resultOpen = !p.resultOpen
		})
	})
	if p.resultOpen {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutGroundTable(gtx, th, snap.Ground)
			})
		})
	}
	return rows
}

type badgeSpec struct {
	label string
	tone  components.Tone
}

func (p *PackagingCheckPanel) layoutSummaryCard(
	gtx layout.Context,
	th *theme.Theme,
	title string,
	computing bool,
	badge badgeSpec,
	headline string,
) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return components.TonalCard(gtx, th, layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							lbl := panelLabel(th, title)
							lbl.TextSize = unit.Sp(13)
							lbl.Color = th.Pal.TextPrimary
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							b := badge
							if computing {
								b = badgeSpec{label: "CHECKING...", tone: components.ToneNeutral}
							}
							return components.Badge(gtx, th, b.label, b.tone)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return components.Button(gtx, th, &p.refreshBtn, "Refresh", components.ButtonSecondary, components.ButtonCompact, false, func() {
									p.TriggerAsyncEval()
								})
							})
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, headline)
						lbl.TextSize = unit.Sp(12)
						lbl.Color = th.Pal.TextMuted
						return lbl.Layout(gtx)
					})
				}),
			)
		})
	})
}

func (p *PackagingCheckPanel) triggerDXFExport(plan *structlayout.DXFExportPlan) {
	var activeModel *model.AircraftModel
	if p.ctrl != nil {
		activeModel, _ = p.ctrl.ModelAndHardwareSnapshot()
	}
	if err := evalgate.CheckSTEPOrDXFExport(activeModel); err != nil {
		if p.ctrl != nil {
			p.ctrl.NotifyLicenseRequired("EXPORT", err.Error())
		}
		return
	}

	p.mu.Lock()
	if p.exportingDXF {
		p.mu.Unlock()
		return
	}
	p.exportingDXF = true
	p.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}

	go func() {
		defer func() {
			p.mu.Lock()
			p.exportingDXF = false
			p.mu.Unlock()
			if p.ctrl != nil {
				p.ctrl.MarkDirty(app.DirtyLayout)
			}
		}()
		raw, err := structlayout.RenderDXF1To1(plan)
		if err != nil {
			if p.ctrl != nil {
				p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("DXF render failed: %v", err), 4*time.Second)
			}
			return
		}
		raw = evalgate.WatermarkDXF(raw)
		defaultName := fmt.Sprintf("aperture_structure_1to1_%s.dxf", time.Now().Format("20060102_150405"))
		outPath, err := pickSaveFile("Export 1:1 Internal Structure DXF", defaultName, "DXF Drawing (*.dxf)", "*.dxf")
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			if p.ctrl != nil {
				p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("DXF export canceled: %v", err), 4*time.Second)
			}
			return
		}
		outPath = filedialog.EnforceSaveExtension(strings.TrimSpace(outPath), "*.dxf")
		if outPath == "" {
			return
		}
		if err := os.WriteFile(outPath, raw, 0o600); err != nil {
			if p.ctrl != nil {
				p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Write DXF failed: %v", err), 4*time.Second)
			}
			return
		}
		p.mu.Lock()
		p.lastExportMsg = fmt.Sprintf("%d parts (%.1f KB)", len(plan.Parts), float64(len(raw))/1024.0)
		p.mu.Unlock()
		if p.ctrl != nil {
			p.ctrl.PushToast(appbase.ToastInfo, fmt.Sprintf("Exported 1:1 DXF (%d parts)", len(plan.Parts)), 3*time.Second)
		}
	}()
}

func packagingStatusBadge(rep *structlayout.PackagingCheckReport) badgeSpec {
	if rep == nil {
		return badgeSpec{label: "PENDING", tone: components.ToneNeutral}
	}
	if rep.ErrorCount > 0 {
		return badgeSpec{label: fmt.Sprintf("%d CLASHES", rep.ErrorCount), tone: components.ToneCritical}
	}
	if rep.WarningCount > 0 {
		return badgeSpec{label: fmt.Sprintf("%d MARGIN WARN", rep.WarningCount), tone: components.ToneCaution}
	}
	return badgeSpec{label: "CLEAR", tone: components.ToneNeutral}
}

func (p *PackagingCheckPanel) packagingHeadline(rep *structlayout.PackagingCheckReport) string {
	if rep == nil {
		return "Run packaging audit to check OML skin, spars, bulkheads, and Keep-In/Keep-Out zones."
	}
	return fmt.Sprintf("%d items | %d structures | %d envelopes | min gap %.1f mm",
		rep.CheckedItems, rep.CheckedStructures, rep.CheckedEnvelopes, rep.MinClearanceM*1000.0)
}

func layoutPackagingTable(gtx layout.Context, th *theme.Theme, rep *structlayout.PackagingCheckReport) layout.Dimensions {
	if rep == nil || len(rep.Findings) == 0 {
		return textLinesPanel(gtx, th, []string{"All internal hardware items clear OML skin, primary structure, and reference envelopes."})
	}
	rows := make([][]components.TableCell, 0, len(rep.Findings))
	for _, f := range rep.Findings {
		tone := components.ToneCaution
		sev := "WARN"
		if f.Severity == structlayout.SeverityError {
			tone = components.ToneCritical
			sev = "CLASH"
		}
		rows = append(rows, []components.TableCell{
			{Text: sev, IsBadge: true, Tone: tone},
			{Text: f.ItemName},
			{Text: fmt.Sprintf("%+.1f mm", f.ClearanceM*1000.0)},
			{Text: f.Message},
		})
	}
	return components.DenseGridTable(gtx, th,
		[]string{"Sev", "Item", "Gap", "Detail"},
		[]float32{0.65, 1.15, 0.75, 2.45},
		rows,
	)
}

func groundStatusBadge(rep *structlayout.GroundHandlingReport) badgeSpec {
	if rep == nil {
		return badgeSpec{label: "PENDING", tone: components.ToneNeutral}
	}
	if rep.ErrorCount > 0 {
		return badgeSpec{label: fmt.Sprintf("%d FAIL", rep.ErrorCount), tone: components.ToneCritical}
	}
	if rep.WarningCount > 0 {
		return badgeSpec{label: fmt.Sprintf("%d WARN", rep.WarningCount), tone: components.ToneCaution}
	}
	return badgeSpec{label: "PASS", tone: components.ToneNeutral}
}

func groundHeadline(rep *structlayout.GroundHandlingReport) string {
	if rep == nil {
		return "Configure tricycle or taildragger gear to verify tipback, turnover, load, and prop clearance."
	}
	return fmt.Sprintf("Wheelbase %.2f m | Track %.2f m | CG H %.2f m | Aux %.1f%%",
		rep.WheelbaseM, rep.TrackWidthM, rep.CGHeightM, rep.AuxGearLoadPct)
}

func layoutGroundTable(gtx layout.Context, th *theme.Theme, rep *structlayout.GroundHandlingReport) layout.Dimensions {
	if rep == nil || len(rep.Checks) == 0 {
		return textLinesPanel(gtx, th, []string{"No ground-handling checks available yet."})
	}
	rows := make([][]components.TableCell, 0, len(rep.Checks))
	for _, c := range rep.Checks {
		tone := components.ToneNeutral
		sev := "PASS"
		switch c.Severity {
		case structlayout.SeverityError:
			tone = components.ToneCritical
			sev = "FAIL"
		case structlayout.SeverityWarning:
			tone = components.ToneCaution
			sev = "WARN"
		}
		rows = append(rows, []components.TableCell{
			{Text: sev, IsBadge: true, Tone: tone},
			{Text: c.Name},
			{Text: fmt.Sprintf("%.1f %s", c.Value, c.Unit)},
			{Text: c.Limit},
		})
	}
	return components.DenseGridTable(gtx, th,
		[]string{"Status", "Check", "Measured", "Limit"},
		[]float32{0.65, 1.60, 0.95, 1.10},
		rows,
	)
}

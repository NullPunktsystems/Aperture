package panels

import (
	"image"
	"math"

	"github.com/NullPunktsystems/santokki/op/paint"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// RefPlaneAxis identifies one of the three orthogonal 3-view reference planes (#89).
type RefPlaneAxis int

const (
	RefPlaneTop RefPlaneAxis = iota
	RefPlaneSide
	RefPlaneFront
)

func (a RefPlaneAxis) Label() string {
	switch a {
	case RefPlaneSide:
		return "Side"
	case RefPlaneFront:
		return "Front"
	default:
		return "Top"
	}
}

// RefPlaneCalibration stores image path, opacity, world origin, and 2-point scale
// calibration state for a single Top/Side/Front 3-view reference plane (#89).
type RefPlaneCalibration struct {
	Active         bool         `json:"active"`
	Path           string       `json:"path,omitempty"`
	Image          *image.NRGBA `json:"-"`
	Opacity        float32      `json:"opacity"`
	Origin         math3d.Vec3  `json:"origin"`
	MetersPerPixel float64      `json:"meters_per_pixel"`
	CalibPtA       [2]float64   `json:"calib_pt_a"`
	CalibPtB       [2]float64   `json:"calib_pt_b"`
	CalibKnownM    float64      `json:"calib_known_m"`
	Calibrated     bool         `json:"calibrated"`
}

// ThreeViewState aggregates the Top, Side, and Front calibrated reference planes
// plus the Cross-Section Editor (CSE) background underlay settings (#89).
// Exposed via GetThreeViewState / SetThreeViewState for Stage-2 persistence in ProjectBundle.
type ThreeViewState struct {
	Planes             [3]RefPlaneCalibration `json:"planes"`
	CSEUnderlayEnabled bool                   `json:"cse_underlay_enabled"`
	CSEUnderlayOpacity float32                `json:"cse_underlay_opacity"`
	CSEUnderlayAxis    RefPlaneAxis           `json:"cse_underlay_axis"`
}

type threeViewCachedOp struct {
	key    threeViewQuadKey
	hasKey bool
	op     paint.ImageOp
}

func defaultThreeViewState() ThreeViewState {
	var st ThreeViewState
	for i := range st.Planes {
		st.Planes[i].Opacity = 0.45
	}
	st.CSEUnderlayOpacity = 0.35
	st.CSEUnderlayAxis = RefPlaneFront
	return st
}

// CalibrateTwoPointScale computes exact meters-per-pixel scale from two image pixel
// coordinates and their known real-world separation in meters (#89).
func CalibrateTwoPointScale(ptA, ptB [2]float64, knownDistM float64) (float64, bool) {
	if math.IsNaN(knownDistM) || math.IsInf(knownDistM, 0) || knownDistM <= 0 {
		return 0, false
	}
	for _, v := range []float64{ptA[0], ptA[1], ptB[0], ptB[1]} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
	}
	pxDist := math.Hypot(ptB[0]-ptA[0], ptB[1]-ptA[1])
	if pxDist < 1e-6 || math.IsNaN(pxDist) || math.IsInf(pxDist, 0) {
		return 0, false
	}
	return knownDistM / pxDist, true
}

// ApplyTwoPointCalibration calibrates this reference plane from two image pixel points,
// a known real distance in meters, and a world-space origin anchor (#89).
func (c *RefPlaneCalibration) ApplyTwoPointCalibration(
	ptA, ptB [2]float64,
	knownDistM float64,
	worldOrigin math3d.Vec3,
) bool {
	if c == nil {
		return false
	}
	mpp, ok := CalibrateTwoPointScale(ptA, ptB, knownDistM)
	if !ok {
		return false
	}
	c.CalibPtA = ptA
	c.CalibPtB = ptB
	c.CalibKnownM = knownDistM
	c.MetersPerPixel = mpp
	c.Origin = worldOrigin
	c.Calibrated = true
	if c.Opacity <= 0 || c.Opacity > 1 {
		c.Opacity = 0.45
	}
	return true
}

// WorldDimensions returns the physical width and height (in meters) of the calibrated
// reference plane image.
func (c RefPlaneCalibration) WorldDimensions() (widthM, heightM float64, ok bool) {
	if c.Image == nil || c.MetersPerPixel <= 0 {
		return 0, 0, false
	}
	b := c.Image.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return 0, 0, false
	}
	return float64(b.Dx()) * c.MetersPerPixel, float64(b.Dy()) * c.MetersPerPixel, true
}

// WorldCorners returns the 4 world-space corners of the reference plane oriented
// on Top (XY), Side (XZ), or Front (YZ) (#89).
func (c RefPlaneCalibration) WorldCorners(axis RefPlaneAxis) ([4]math3d.Vec3, bool) {
	wM, hM, ok := c.WorldDimensions()
	if !ok {
		return [4]math3d.Vec3{}, false
	}
	hw := wM * 0.5
	hh := hM * 0.5
	o := c.Origin
	switch axis {
	case RefPlaneSide:
		// XZ vertical side-profile plane (Y = o.Y)
		return [4]math3d.Vec3{
			o.Add(math3d.Vec3{X: -hw, Y: 0, Z: +hh}),
			o.Add(math3d.Vec3{X: +hw, Y: 0, Z: +hh}),
			o.Add(math3d.Vec3{X: +hw, Y: 0, Z: -hh}),
			o.Add(math3d.Vec3{X: -hw, Y: 0, Z: -hh}),
		}, true
	case RefPlaneFront:
		// YZ vertical front/cross-section plane (X = o.X)
		return [4]math3d.Vec3{
			o.Add(math3d.Vec3{X: 0, Y: -hw, Z: +hh}),
			o.Add(math3d.Vec3{X: 0, Y: +hw, Z: +hh}),
			o.Add(math3d.Vec3{X: 0, Y: +hw, Z: -hh}),
			o.Add(math3d.Vec3{X: 0, Y: -hw, Z: -hh}),
		}, true
	default:
		// XY horizontal top-view planform plane (Z = o.Z)
		return [4]math3d.Vec3{
			o.Add(math3d.Vec3{X: -hw, Y: -hh, Z: 0}),
			o.Add(math3d.Vec3{X: +hw, Y: -hh, Z: 0}),
			o.Add(math3d.Vec3{X: +hw, Y: +hh, Z: 0}),
			o.Add(math3d.Vec3{X: -hw, Y: +hh, Z: 0}),
		}, true
	}
}

// GetThreeViewState returns a copy of the controller's 3-view calibration and CSE underlay state (#89).
func GetThreeViewState(c *app.Controller) ThreeViewState {
	st := getCtrlB2(c)
	ctrlB2Mu.Lock()
	defer ctrlB2Mu.Unlock()
	return st.threeView
}

// SetThreeViewState replaces the controller's 3-view calibration and CSE underlay state (#89).
func SetThreeViewState(c *app.Controller, tv ThreeViewState) {
	if c == nil {
		return
	}
	if tv.CSEUnderlayOpacity <= 0 || tv.CSEUnderlayOpacity > 1 {
		tv.CSEUnderlayOpacity = 0.35
	}
	for i := range tv.Planes {
		if tv.Planes[i].Opacity <= 0 || tv.Planes[i].Opacity > 1 {
			tv.Planes[i].Opacity = 0.45
		}
	}
	st := getCtrlB2(c)
	ctrlB2Mu.Lock()
	st.threeView = tv
	ctrlB2Mu.Unlock()
	c.MarkDirty(app.DirtyCamera | app.DirtyLayout)
}

// GetThreeViewPlane returns the calibration state for a single Top/Side/Front plane (#89).
func GetThreeViewPlane(c *app.Controller, axis RefPlaneAxis) RefPlaneCalibration {
	if axis < RefPlaneTop || axis > RefPlaneFront {
		axis = RefPlaneTop
	}
	return GetThreeViewState(c).Planes[axis]
}

// SetThreeViewPlane updates a single Top/Side/Front plane on the controller (#89).
func SetThreeViewPlane(c *app.Controller, axis RefPlaneAxis, plane RefPlaneCalibration) {
	if c == nil || axis < RefPlaneTop || axis > RefPlaneFront {
		return
	}
	if plane.Opacity <= 0 || plane.Opacity > 1 {
		plane.Opacity = 0.45
	}
	st := getCtrlB2(c)
	ctrlB2Mu.Lock()
	st.threeView.Planes[axis] = plane
	ctrlB2Mu.Unlock()
	c.MarkDirty(app.DirtyCamera | app.DirtyLayout)
}

// SetCSEUnderlayEnabled toggles the 3-view background underlay in LoopEditorPanel (#89).
func SetCSEUnderlayEnabled(c *app.Controller, enabled bool) {
	if c == nil {
		return
	}
	st := getCtrlB2(c)
	ctrlB2Mu.Lock()
	st.threeView.CSEUnderlayEnabled = enabled
	ctrlB2Mu.Unlock()
	c.MarkDirty(app.DirtyLayout)
}

// GetCSEUnderlayEnabled reports whether the CSE background underlay is enabled (#89).
func GetCSEUnderlayEnabled(c *app.Controller) bool {
	return GetThreeViewState(c).CSEUnderlayEnabled
}

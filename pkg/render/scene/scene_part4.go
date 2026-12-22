package scene

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
	"math"
	"strings"
)

func sortedUniqueFracs(vals []float64, minGap float64) []float64 {
	if len(vals) == 0 {
		return nil
	}
	// Insertion sort (tiny slice <= 64 elements).
	for i := 1; i < len(vals); i++ {
		v := vals[i]
		j := i - 1
		for j >= 0 && vals[j] > v {
			vals[j+1] = vals[j]
			j--
		}
		vals[j+1] = v
	}
	out := make([]float64, 0, len(vals))
	maxV := 0.0
	for _, v := range vals {
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		maxV = v
		if len(out) == 0 || v-out[len(out)-1] >= minGap {
			out = append(out, v)
		}
	}
	if len(out) > 0 && out[len(out)-1] < maxV {
		if maxV-out[len(out)-1] < minGap && len(out) > 1 {
			out[len(out)-1] = maxV
		} else {
			out = append(out, maxV)
		}
	}
	return out
}

type wingControlLayout struct {
	isMainWing bool
	isVTail    bool
	isVStab    bool
	isHTail    bool
	isCanard   bool
	isTail     bool
}

func resolveWingControlLayout(role string) wingControlLayout {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "main_wing":
		return wingControlLayout{isMainWing: true}
	case "vtail":
		return wingControlLayout{isVTail: true, isTail: true}
	case "vstab":
		return wingControlLayout{isVStab: true, isVTail: true, isTail: true}
	case "hstab", "htail":
		return wingControlLayout{isHTail: true, isTail: true}
	case "canard":
		return wingControlLayout{isCanard: true, isHTail: true, isTail: true}
	default:
		return wingControlLayout{}
	}
}

type controlSurfaceKind uint8

const (
	ctrlFlap controlSurfaceKind = iota
	ctrlAileron
	ctrlSlat
	ctrlRuddervator
	ctrlRudder
	ctrlElevator
	ctrlCanard
	ctrlElevon
)

type wingControlSurfaceSpec struct {
	id         string
	selected   bool
	side       int8 // 0 = both sides, -1 = port/left (sign < 0), +1 = starboard/right (sign > 0)
	kind       controlSurfaceKind
	sStart     float64
	sEnd       float64
	isLE       bool
	uHinge     float64
	deflectDeg float64 // +deg: TE down (-N) or LE droop down (-N)
	hingeFracs []float64
}

func controlSurfacePanelFlags(cs resolvedControlSurface) uint32 {
	var code uint32
	switch cs.kind {
	case ctrlFlap:
		code = 1
	case ctrlAileron:
		code = 2
	case ctrlElevon, ctrlElevator, ctrlRudder, ctrlRuddervator, ctrlCanard:
		code = 3
	case ctrlSlat:
		code = 4
	}
	flags := PanelFlagControlSurface | (code << gjscene.PanelSubSurfaceShift)
	if cs.selected {
		flags |= gjscene.PanelFlagSubSelected
	}
	return flags
}

type resolvedControlSurface struct {
	wingControlSurfaceSpec
	uCove      float64 // fixed wingbox termination chord fraction
	uMoveEdge  float64 // movable body facing edge (uFlapLE for TE, uSlatTE for LE)
	sMoveStart float64 // movable body inboard span fraction (inset by ~18mm air slot)
	sMoveEnd   float64 // movable body outboard span fraction (inset by ~18mm air slot)
}

func clampDeflectionDeg(deg float64) float64 {
	if math.IsNaN(deg) || math.IsInf(deg, 0) {
		return 0
	}
	return math.Max(-45.0, math.Min(45.0, deg))
}

// resolveSurfaceDeflectionDeg maps live ControlDeflections onto the local
// airfoil-plane deflection angle (+deg = TE in -N, or LE droop in -N for slats)
// honoring aerodynamic right-hand-rule signs on both starboard (+1) and port (-1).
func resolveSurfaceDeflectionDeg(kind controlSurfaceKind, defl ControlDeflections, sign float64) float64 {
	switch kind {
	case ctrlFlap:
		return clampDeflectionDeg(defl.FlapDeg)
	case ctrlSlat:
		return clampDeflectionDeg(defl.SlatDeg)
	case ctrlAileron:
		// Roll RIGHT (+AileronDeg): starboard (sign>0) TE UP (+Z => -deg), port (sign<0) TE DOWN (-Z => +deg).
		return clampDeflectionDeg(-sign * defl.AileronDeg)
	case ctrlElevator:
		// Pitch UP (+ElevatorDeg): aft hstab TE UP (+Z => -deg).
		return clampDeflectionDeg(-defl.ElevatorDeg)
	case ctrlCanard:
		// Pitch UP (+ElevatorDeg): forward canard TE DOWN (-Z => +deg).
		return clampDeflectionDeg(defl.ElevatorDeg)
	case ctrlRudder:
		// Yaw RIGHT (+RudderDeg): single vstab rudder TE RIGHT (+Y => +sign*deg since ny = -sign*sinD).
		return clampDeflectionDeg(sign * defl.RudderDeg)
	case ctrlRuddervator:
		// Twin V-tail ruddervators: Pitch UP lifts both TE (+Z => -ElevatorDeg);
		// Yaw RIGHT deflects BOTH port & starboard TE RIGHT (+Y => +sign*RudderDeg).
		return clampDeflectionDeg(sign*defl.RudderDeg - defl.ElevatorDeg)
	case ctrlElevon:
		// Elevons mix symmetric pitch (-ElevatorDeg) and differential roll (-sign*AileronDeg).
		return clampDeflectionDeg(-defl.ElevatorDeg - sign*defl.AileronDeg)
	default:
		return 0
	}
}

func controlMatchesWing(c model.ControlSurfaceSpec, w model.WingSpec) bool {
	pid := strings.TrimSpace(c.ParentID)
	if pid == "" {
		return false
	}
	if w.ID != "" && strings.EqualFold(pid, strings.TrimSpace(w.ID)) {
		return true
	}
	if w.ID == "" && w.Name != "" && strings.EqualFold(pid, strings.TrimSpace(w.Name)) {
		return true
	}
	if w.ID == "" && w.Role != "" && strings.EqualFold(pid, strings.TrimSpace(w.Role)) {
		return true
	}
	return false
}

func controlSpecKind(c model.ControlSurfaceSpec, w model.WingSpec) (controlSurfaceKind, bool, bool) {
	t := strings.ToLower(strings.TrimSpace(c.Type))
	role := strings.ToLower(strings.TrimSpace(w.Role))
	switch t {
	case "flap", "flaperon":
		return ctrlFlap, false, true
	case "aileron":
		return ctrlAileron, false, true
	case "slat", "lef", "leading_edge_flap":
		return ctrlSlat, true, true
	case "elevon":
		return ctrlElevon, false, true
	case "ruddervator":
		return ctrlRuddervator, false, true
	case "canard":
		return ctrlCanard, false, true
	case "elevator":
		if role == "canard" {
			return ctrlCanard, false, true
		}
		if role == "vtail" {
			return ctrlRuddervator, false, true
		}
		return ctrlElevator, false, true
	case "rudder":
		if role == "vtail" {
			return ctrlRuddervator, false, true
		}
		return ctrlRudder, false, true
	}
	switch c.Slot {
	case model.SlotFlap:
		return ctrlFlap, false, true
	case model.SlotAileron:
		return ctrlAileron, false, true
	case model.SlotSlat:
		return ctrlSlat, true, true
	case model.SlotLeftElevon, model.SlotRightElevon:
		return ctrlElevon, false, true
	case model.SlotCanard:
		return ctrlCanard, false, true
	case model.SlotElevator:
		if role == "vtail" {
			return ctrlRuddervator, false, true
		}
		return ctrlElevator, false, true
	case model.SlotRudder:
		if role == "vtail" {
			return ctrlRuddervator, false, true
		}
		return ctrlRudder, false, true
	}
	return ctrlFlap, false, false
}

// wingControlSurfaceSpecsFromModel maps ONLY real user/model ControlSurfaceSpec
// entries attached to wing w into physical 3D control-surface specs. Wings with
// no configured Geometry.Controls return nil (zero hardcoded decorative lines).
func wingControlSurfaceSpecsFromModel(w model.WingSpec, controls []model.ControlSurfaceSpec) []wingControlSurfaceSpec {
	if len(controls) == 0 {
		return nil
	}
	specs := make([]wingControlSurfaceSpec, 0, len(controls))
	for _, c := range controls {
		if !controlMatchesWing(c, w) {
			continue
		}
		kind, isLE, ok := controlSpecKind(c, w)
		if !ok {
			continue
		}
		s0 := c.EtaIn
		s1 := c.EtaOut
		if math.IsNaN(s0) || math.IsInf(s0, 0) {
			s0 = 0.15
		}
		if math.IsNaN(s1) || math.IsInf(s1, 0) {
			s1 = 0.85
		}
		if s1 < s0 {
			s0, s1 = s1, s0
		}
		s0 = math.Max(0.01, math.Min(0.96, s0))
		s1 = math.Max(s0+0.02, math.Min(0.995, s1))

		uHinge := 0.5 * (c.HingeFracIn + c.HingeFracOut)
		if math.IsNaN(uHinge) || math.IsInf(uHinge, 0) || uHinge <= 0.01 || uHinge >= 0.99 {
			if c.HingeFracIn > 0.01 && c.HingeFracIn < 0.99 {
				uHinge = c.HingeFracIn
			} else if isLE {
				uHinge = 0.15
			} else {
				uHinge = 0.72
			}
		}
		if isLE {
			uHinge = math.Max(0.08, math.Min(0.38, uHinge))
		} else {
			uHinge = math.Max(0.35, math.Min(0.93, uHinge))
		}

		var side int8
		if w.Symmetric {
			switch c.Slot {
			case model.SlotLeftElevon:
				side = -1
			case model.SlotRightElevon:
				side = 1
			default:
				if !c.Symmetric {
					lowerID := strings.ToLower(strings.TrimSpace(c.ID))
					switch {
					case strings.HasSuffix(lowerID, "-l") || strings.HasSuffix(lowerID, "_l") || strings.Contains(lowerID, "left"):
						side = -1
					case strings.HasSuffix(lowerID, "-r") || strings.HasSuffix(lowerID, "_r") || strings.Contains(lowerID, "right"):
						side = 1
					}
				}
			}
		}

		// Deduplicate overlapping identical span/edge entries on the same wing side
		// (e.g. V-tail ruddervator pitch+yaw dual-slot entries), while keeping
		// side-tagged L/R elevons distinct so each side renders and highlights cleanly.
		dup := false
		for i := range specs {
			if specs[i].side == side && specs[i].isLE == isLE && math.Abs(specs[i].sStart-s0) < 0.015 && math.Abs(specs[i].sEnd-s1) < 0.015 {
				if (specs[i].kind == ctrlElevator && kind == ctrlRudder) || (specs[i].kind == ctrlRudder && kind == ctrlElevator) {
					specs[i].kind = ctrlRuddervator
				}
				dup = true
				break
			}
		}
		if dup {
			continue
		}

		span := s1 - s0
		var hinges []float64
		if span >= 0.34 {
			hinges = []float64{s0 + 0.16*span, s0 + 0.50*span, s0 + 0.84*span}
		} else {
			hinges = []float64{s0 + 0.25*span, s0 + 0.75*span}
		}
		specs = append(specs, wingControlSurfaceSpec{
			id:         c.ID,
			side:       side,
			kind:       kind,
			sStart:     s0,
			sEnd:       s1,
			isLE:       isLE,
			uHinge:     uHinge,
			hingeFracs: hinges,
		})
	}
	return specs
}

type wingSectionAnchor struct {
	spanY   float64
	sFrac   float64
	x, y, z float64
	chord   float64
	twist   float64 // rad: WingSpec.Incidence + WingSection.TwistRad
	ny, nz  float64
	airfoil model.AirfoilSpec
}

type wingStationSample struct {
	xs, ys, zs float64
	chord      float64
	twist      float64
	ny, nz     float64
	bayIdx     int
	bayV       float64
}

func (st wingStationSample) localToCAD(xc, zc float64) math3d.Vec3 {
	xr := xc
	zr := zc
	if st.twist != 0 {
		sinTw, cosTw := math.Sincos(st.twist)
		xr = xc*cosTw + zc*sinTw
		zr = -xc*sinTw + zc*cosTw
	}
	return math3d.Vec3{
		X: st.xs + xr,
		Y: st.ys + st.ny*zr,
		Z: st.zs + st.nz*zr,
	}
}

func buildWingAnchors(w model.WingSpec, dihedrals []float64, sign float64) ([]wingSectionAnchor, float64) {
	nSec := len(w.Sections)
	anchors := make([]wingSectionAnchor, nSec)
	spanStart := w.Sections[0].SpanY
	totalSpan := w.Sections[nSec-1].SpanY - spanStart

	sinD0, cosD0 := math.Sincos(dihedrals[0])
	xLE := w.OriginCAD.X
	yLE := sign * (w.OriginCAD.Y + w.Sections[0].SpanY*cosD0)
	zLE := w.OriginCAD.Z + w.Sections[0].SpanY*sinD0

	for i := 0; i < nSec; i++ {
		sec := w.Sections[i]
		if i > 0 {
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			sweep := sec.SweepRad
			if nSec == 2 && math.Abs(sweep) < 1e-12 && math.Abs(prev.SweepRad) >= 1e-12 {
				sweep = prev.SweepRad
			}
			const maxSweepRad = 88.0 * math.Pi / 180.0
			sweep = math.Max(-maxSweepRad, math.Min(maxSweepRad, sweep))
			dx := ds*math.Tan(sweep) + sec.SweepFrac*(prev.Chord-sec.Chord)
			sinD, cosD := math.Sincos(dihedrals[i])
			xLE += dx
			yLE += sign * (ds * cosD)
			zLE += ds * sinD
		}
		sinN, cosN := math.Sincos(dihedrals[i])
		var sFrac float64
		if totalSpan > 1e-6 {
			sFrac = (sec.SpanY - spanStart) / totalSpan
		}
		twist := w.Incidence + sec.TwistRad
		if math.IsNaN(twist) || math.IsInf(twist, 0) {
			twist = 0
		}
		anchors[i] = wingSectionAnchor{
			spanY:   sec.SpanY,
			sFrac:   sFrac,
			x:       xLE + sec.OffsetCAD.X,
			y:       yLE + sign*sec.OffsetCAD.Y,
			z:       zLE + sec.OffsetCAD.Z,
			chord:   sec.Chord,
			twist:   twist,
			ny:      -sign * sinN,
			nz:      cosN,
			airfoil: sec.Airfoil,
		}
	}
	return anchors, totalSpan
}

func evalWingStationAtS(anchors []wingSectionAnchor, sFrac float64) wingStationSample {
	if sFrac < 0 {
		sFrac = 0
	} else if sFrac > 1 {
		sFrac = 1
	}
	bay := len(anchors) - 2
	for i := 0; i < len(anchors)-1; i++ {
		if sFrac <= anchors[i+1].sFrac+1e-9 || i == len(anchors)-2 {
			bay = i
			break
		}
	}
	a0, a1 := anchors[bay], anchors[bay+1]
	ds := a1.sFrac - a0.sFrac
	v := 0.0
	if ds > 1e-9 {
		v = (sFrac - a0.sFrac) / ds
		if v < 0 {
			v = 0
		} else if v > 1 {
			v = 1
		}
	}
	ny := a0.ny + v*(a1.ny-a0.ny)
	nz := a0.nz + v*(a1.nz-a0.nz)
	if nLen := math.Hypot(ny, nz); nLen > 1e-9 {
		ny /= nLen
		nz /= nLen
	}
	return wingStationSample{
		xs:     a0.x + v*(a1.x-a0.x),
		ys:     a0.y + v*(a1.y-a0.y),
		zs:     a0.z + v*(a1.z-a0.z),
		chord:  a0.chord + v*(a1.chord-a0.chord),
		twist:  a0.twist + v*(a1.twist-a0.twist),
		ny:     ny,
		nz:     nz,
		bayIdx: bay,
		bayV:   v,
	}
}

func evalStationAirfoil(anchors []wingSectionAnchor, st wingStationSample, us []float64) ([]float64, []float64) {
	n := len(us)
	zu := make([]float64, n)
	zl := make([]float64, n)
	if n == 0 {
		return zu, zl
	}
	a0, a1 := anchors[st.bayIdx], anchors[st.bayIdx+1]
	evalAirfoilProfileInto(a0.airfoil, a0.chord, us, zu, zl)
	if st.bayV <= 1e-9 {
		return zu, zl
	}
	var stackU, stackL [64]float64
	var zu1, zl1 []float64
	if n <= len(stackU) {
		zu1 = stackU[:n]
		zl1 = stackL[:n]
	} else {
		zu1 = make([]float64, n)
		zl1 = make([]float64, n)
	}
	evalAirfoilProfileInto(a1.airfoil, a1.chord, us, zu1, zl1)
	for j := range us {
		zu[j] += st.bayV * (zu1[j] - zu[j])
		zl[j] += st.bayV * (zl1[j] - zl[j])
	}
	return zu, zl
}

func evalStationPoints(anchors []wingSectionAnchor, st wingStationSample, us []float64) (uPts, lPts []math3d.Vec3) {
	zu, zl := evalStationAirfoil(anchors, st, us)
	uPts = make([]math3d.Vec3, len(us))
	lPts = make([]math3d.Vec3, len(us))
	for j, u := range us {
		xc := u * st.chord
		uPts[j] = st.localToCAD(xc, zu[j])
		lPts[j] = st.localToCAD(xc, zl[j])
	}
	return uPts, lPts
}

// appendAirfoilCap seals a spanwise airfoil section slice (upperPts[0..m-1], lowerPts[0..m-1])
// with strictly outward CCW normals facing outboard (faceOutboard=true) or inboard (false).
func appendAirfoilCap(
	mb *MeshBuffer,
	uPts, lPts []math3d.Vec3,
	faceOutboard bool,
	sign float64,
	compID uint32,
	panelID *uint32,
	flags uint32,
) {
	m := len(uPts)
	if m < 2 || len(lPts) != m {
		return
	}
	posOrder := (sign > 0) == faceOutboard
	pid := (*panelID & 0xFFFF) | flags
	for j := 0; j < m-1; j++ {
		d0 := uPts[j].Sub(lPts[j]).Norm()
		d1 := uPts[j+1].Sub(lPts[j+1]).Norm()
		switch {
		case d0 <= 1e-6 && d1 <= 1e-6:
			continue
		case d0 <= 1e-6:
			if posOrder {
				appendTri(mb, uPts[j], uPts[j+1], lPts[j+1], compID, pid)
			} else {
				appendTri(mb, uPts[j], lPts[j+1], uPts[j+1], compID, pid)
			}
		case d1 <= 1e-6:
			if posOrder {
				appendTri(mb, uPts[j], uPts[j+1], lPts[j], compID, pid)
			} else {
				appendTri(mb, lPts[j], uPts[j+1], uPts[j], compID, pid)
			}
		default:
			if posOrder {
				appendQuadTagged(mb, uPts[j], uPts[j+1], lPts[j+1], lPts[j], compID, panelID, flags)
			} else {
				appendQuadTagged(mb, lPts[j], lPts[j+1], uPts[j+1], uPts[j], compID, panelID, flags)
			}
		}
	}
	*panelID++
}

// appendOrientedBox emits a closed 6-face 3D box in an explicit right-handed frame
// (ex, ey, ez where ex x ey = ez) centered at center with half-extents (hx, hy, hz).
func appendOrientedBox(
	mb *MeshBuffer,
	center, ex, ey, ez math3d.Vec3,
	hx, hy, hz float64,
	compID uint32,
	panelID *uint32,
	flags uint32,
) {
	pt := func(sx, sy, sz float64) math3d.Vec3 {
		return center.Add(ex.Scale(sx * hx)).Add(ey.Scale(sy * hy)).Add(ez.Scale(sz * hz))
	}
	p000, p100 := pt(-1, -1, -1), pt(1, -1, -1)
	p010, p110 := pt(-1, 1, -1), pt(1, 1, -1)
	p001, p101 := pt(-1, -1, 1), pt(1, -1, 1)
	p011, p111 := pt(-1, 1, 1), pt(1, 1, 1)

	appendQuadTagged(mb, p100, p110, p111, p101, compID, panelID, flags) // +ex
	appendQuadTagged(mb, p010, p000, p001, p011, compID, panelID, flags) // -ex
	appendQuadTagged(mb, p010, p011, p111, p110, compID, panelID, flags) // +ey
	appendQuadTagged(mb, p000, p100, p101, p001, compID, panelID, flags) // -ey
	appendQuadTagged(mb, p001, p101, p111, p011, compID, panelID, flags) // +ez
	appendQuadTagged(mb, p000, p010, p110, p100, compID, panelID, flags) // -ez
}

// appendHingeClevisBracket emits a solid 3D metallic clevis hinge bracket physically
// bridging the open air slot between the fixed wingbox cove and the movable control surface.
func appendHingeClevisBracket(
	mb *MeshBuffer,
	anchors []wingSectionAnchor,
	cs resolvedControlSurface,
	sFrac, sign float64,
	compID uint32,
	panelID *uint32,
) {
	st := evalWingStationAtS(anchors, sFrac)
	if st.chord <= 1e-4 {
		return
	}
	uProbe := []float64{cs.uHinge}
	zu, zl := evalStationAirfoil(anchors, st, uProbe)
	zc := 0.5 * (zu[0] + zl[0])
	halfT := math.Max(0.008, 0.5*(zu[0]-zl[0]))

	var uMin, uMax float64
	if cs.isLE {
		uMin = math.Max(0.02, cs.uMoveEdge-0.018)
		uMax = math.Min(0.45, cs.uCove+0.018)
	} else {
		uMin = math.Max(0.45, cs.uCove-0.018)
		uMax = math.Min(0.96, cs.uMoveEdge+0.022)
	}
	xcMid := 0.5 * (uMin + uMax) * st.chord
	hx := 0.5 * (uMax - uMin) * st.chord
	hy := math.Max(0.009, math.Min(0.016, st.chord*0.0045))
	hz := math.Max(0.006, math.Min(0.024, halfT*0.46))

	ex := math3d.Vec3{X: 1, Y: 0, Z: 0}
	ez := math3d.Vec3{X: 0, Y: st.ny, Z: st.nz}.Normalized()
	if st.twist != 0 {
		sinTw, cosTw := math.Sincos(st.twist)
		exTw := ex.Scale(cosTw).Sub(ez.Scale(sinTw)).Normalized()
		ezTw := ex.Scale(sinTw).Add(ez.Scale(cosTw)).Normalized()
		ex, ez = exTw, ezTw
	}
	ey := ez.Cross(ex).Normalized() // ex x ey = ez (right-handed)
	center := st.localToCAD(xcMid, zc)
	appendOrientedBox(mb, center, ex, ey, ez, hx, hy, hz, compID, panelID, PanelFlagHingeGroove)
}

// appendControlSurfaceBody emits an independent, watertight, closed 3D movable control
// surface (TE flap/aileron/ruddervator/elevator with cylindrical rounded torque-tube nose,
// or LE slat with sealed aft cove wall), rotated about its hinge axis by cs.deflectDeg.
func appendControlSurfaceBody(
	mb *MeshBuffer,
	anchors []wingSectionAnchor,
	cs resolvedControlSurface,
	sign float64,
	compID uint32,
	panelID *uint32,
) {
	if cs.sMoveEnd <= cs.sMoveStart+1e-4 {
		return
	}
	const nCtrlSpan = 8
	sStops := make([]float64, 0, nCtrlSpan+len(anchors)+2)
	for k := 0; k <= nCtrlSpan; k++ {
		sStops = append(sStops, cs.sMoveStart+(cs.sMoveEnd-cs.sMoveStart)*float64(k)/float64(nCtrlSpan))
	}
	for _, a := range anchors {
		if a.sFrac > cs.sMoveStart+1e-4 && a.sFrac < cs.sMoveEnd-1e-4 {
			sStops = append(sStops, a.sFrac)
		}
	}
	sStops = sortedUniqueFracs(sStops, 0.001)
	if len(sStops) < 2 {
		return
	}

	// Rotation angle in local (X, N) airfoil plane:
	// TE surface: +deflectDeg drops TE in -N direction.
	// LE slat:    +deflectDeg droops LE (dx < 0) in -N direction => negate angle.
	theta := cs.deflectDeg * math.Pi / 180.0
	if cs.isLE {
		theta = -theta
	}
	sinT, cosT := math.Sincos(theta)

	const nNose = 5
	const nSkin = 8

	evalSection := func(sFrac float64) (uPts, lPts []math3d.Vec3) {
		st := evalWingStationAtS(anchors, sFrac)
		uHingeProbe := []float64{cs.uHinge}
		zuH, zlH := evalStationAirfoil(anchors, st, uHingeProbe)
		xHinge := st.xs + cs.uHinge*st.chord
		nHinge := 0.5 * (zuH[0] + zlH[0])

		rotPt := func(xLocal, nLocal float64) math3d.Vec3 {
			dx := xLocal - xHinge
			dn := nLocal - nHinge
			rx := dx*cosT + dn*sinT
			rn := -dx*sinT + dn*cosT
			return st.localToCAD((xHinge-st.xs)+rx, nHinge+rn)
		}

		if !cs.isLE {
			// Trailing-edge control surface: cylindrical rounded torque-tube nose facing into cove,
			// followed by clean upper/lower airfoil skins tapering to the trailing edge.
			uProbe := []float64{cs.uMoveEdge}
			zuLE, zlLE := evalStationAirfoil(anchors, st, uProbe)
			zcLE := 0.5 * (zuLE[0] + zlLE[0])
			halfThick := math.Max(0.0005, 0.5*(zuLE[0]-zlLE[0]))
			maxR := math.Max(0.0005, 0.25*(1.0-cs.uMoveEdge)*st.chord)
			rLE := math.Min(halfThick, maxR)
			xCenter := st.xs + cs.uMoveEdge*st.chord + rLE
			uSkinStart := cs.uMoveEdge + rLE/math.Max(st.chord, 1e-4)
			if uSkinStart > 0.96 {
				uSkinStart = 0.96
			}

			skinU := make([]float64, nSkin)
			for k := 0; k < nSkin; k++ {
				t := float64(k+1) / float64(nSkin)
				skinU[k] = uSkinStart + t*(1.0-uSkinStart)
			}
			zuSkin, zlSkin := evalStationAirfoil(anchors, st, skinU)

			totalPts := (nNose + 1) + nSkin
			uPts = make([]math3d.Vec3, 0, totalPts)
			lPts = make([]math3d.Vec3, 0, totalPts)
			// Rounded cylindrical torque-tube nose from apex (ang=0) to tangency (ang=pi/2).
			for k := 0; k <= nNose; k++ {
				ang := 0.5 * math.Pi * float64(k) / float64(nNose)
				xn := xCenter - rLE*math.Cos(ang)
				sn := rLE * math.Sin(ang)
				uPts = append(uPts, rotPt(xn, zcLE+sn))
				lPts = append(lPts, rotPt(xn, zcLE-sn))
			}
			for k, u := range skinU {
				x := st.xs + u*st.chord
				uPts = append(uPts, rotPt(x, zuSkin[k]))
				lPts = append(lPts, rotPt(x, zlSkin[k]))
			}
			return uPts, lPts
		}

		// Leading-edge maneuver slat: smooth airfoil LE from u=0 to closed aft wall at uMoveEdge.
		slatU := make([]float64, nSkin+1)
		for k := 0; k <= nSkin; k++ {
			thetaC := 0.5 * math.Pi * float64(k) / float64(nSkin)
			slatU[k] = cs.uMoveEdge * (1.0 - math.Cos(thetaC))
		}
		slatU[0] = 0.0
		slatU[nSkin] = cs.uMoveEdge
		zuS, zlS := evalStationAirfoil(anchors, st, slatU)
		uPts = make([]math3d.Vec3, len(slatU))
		lPts = make([]math3d.Vec3, len(slatU))
		for k, u := range slatU {
			x := st.xs + u*st.chord
			uPts[k] = rotPt(x, zuS[k])
			lPts[k] = rotPt(x, zlS[k])
		}
		return uPts, lPts
	}

	ctrlFlags := controlSurfacePanelFlags(cs)
	prevU, prevL := evalSection(sStops[0])
	// Close inboard end-cap (facing inboard).
	appendAirfoilCap(mb, prevU, prevL, false, sign, compID, panelID, ctrlFlags)

	for si := 1; si < len(sStops); si++ {
		curU, curL := evalSection(sStops[si])
		nPts := len(curU)
		for j := 0; j < nPts-1; j++ {
			if sign > 0 {
				appendQuadTagged(mb, prevU[j], prevU[j+1], curU[j+1], curU[j], compID, panelID, ctrlFlags)
				appendQuadTagged(mb, curL[j], curL[j+1], prevL[j+1], prevL[j], compID, panelID, ctrlFlags)
			} else {
				appendQuadTagged(mb, curU[j], curU[j+1], prevU[j+1], prevU[j], compID, panelID, ctrlFlags)
				appendQuadTagged(mb, prevL[j], prevL[j+1], curL[j+1], curL[j], compID, panelID, ctrlFlags)
			}
		}
		// For LE slat, close the aft cove wall facing +X into the open slat air gap.
		if cs.isLE {
			last := nPts - 1
			if sign > 0 {
				appendQuadTagged(mb, prevU[last], prevL[last], curL[last], curU[last], compID, panelID, ctrlFlags)
			} else {
				appendQuadTagged(mb, curU[last], curL[last], prevL[last], prevU[last], compID, panelID, ctrlFlags)
			}
		}
		prevU, prevL = curU, curL
	}
	// Close outboard end-cap (facing outboard).
	appendAirfoilCap(mb, prevU, prevL, true, sign, compID, panelID, ctrlFlags)
}

// appendFlapTrackFairing emits a sleek 3D teardrop actuator canoe fairing on the
// lower surface straddling the main-wing flap hinge line (strictly outward CCW normals).
func appendFlapTrackFairing(
	mb *MeshBuffer,
	xRoot, yRoot, zRoot, chord, ny, nz, sign float64,
	compID uint32,
	panelID *uint32,
	flags uint32,
) {
	fairLen := math.Max(0.28, math.Min(0.85, chord*0.26))
	halfW := math.Max(0.018, math.Min(0.055, chord*0.014))
	depth := math.Max(0.028, math.Min(0.085, chord*0.022))

	// Local frame: +X aft along chord, +L outward along lower-surface normal (-ny, -nz),
	// +S spanwise orthogonal to X and L.
	ly, lz := -ny, -nz
	sy, sz := nz, -ny
	if sign < 0 {
		sy, sz = -sy, -sz
	}

	xStart := xRoot + chord*0.62
	const nAx = 6
	const nCirc = 8
	rings := make([][]math3d.Vec3, nAx+1)
	for a := 0; a <= nAx; a++ {
		t := float64(a) / float64(nAx)
		// Teardrop profile: blunt nose, smooth taper to sharp aft point.
		prof := math.Sin(math.Pi*math.Pow(t, 0.72)) * (1.0 - 0.18*t)
		if a == 0 || a == nAx {
			prof = 0.12
		}
		rx := halfW * prof
		rd := depth * prof
		xa := xStart + t*fairLen
		ring := make([]math3d.Vec3, nCirc)
		for k := 0; k < nCirc; k++ {
			th := 2.0 * math.Pi * float64(k) / float64(nCirc)
			// Sit cleanly proud of the lower airfoil skin along the chordwise taper so canoe surfaces never graze coplanar.
			offS := rx * math.Cos(th)
			offL := 0.004 + 0.008*chord*(1.0-t) + rd*(0.60+0.40*math.Sin(th))
			ring[k] = math3d.Vec3{
				X: xa,
				Y: yRoot + sy*offS + ly*offL,
				Z: zRoot + sz*offS + lz*offL,
			}
		}
		rings[a] = ring
	}
	for a := 0; a < nAx; a++ {
		r0, r1 := rings[a], rings[a+1]
		for k := 0; k < nCirc; k++ {
			kn := (k + 1) % nCirc
			if sign > 0 {
				appendQuadTagged(mb, r0[k], r1[k], r1[kn], r0[kn], compID, panelID, flags)
			} else {
				appendQuadTagged(mb, r0[kn], r1[kn], r1[k], r0[k], compID, panelID, flags)
			}
		}
	}
}

// appendActuatorBlisterFairing emits a sleek low-drag 3D semi-elliptical dome
// hinge actuator blister straddling the control-surface hinge line (u=0.63..0.83)
// flush against the local airfoil skin with strictly outward CCW normals.
func appendActuatorBlisterFairing(
	mb *MeshBuffer,
	xRoot, yRoot, zRoot, chord, ny, nz, surfOffset, outSign, halfW, height float64,
	compID uint32,
	panelID *uint32,
	flags uint32,
) {
	// Unit outward surface normal uOut = outSign * (0, ny, nz).
	// Right-handed basis: uAx=(1,0,0), uSpan = uOut x uAx = (0, outZ, -outY), so uAx x uSpan = +uOut.
	outY, outZ := outSign*ny, outSign*nz
	spanY, spanZ := outZ, -outY

	xStart := xRoot + chord*0.63
	fairLen := math.Max(0.16, math.Min(0.62, chord*0.20))

	const nAx = 6
	const nDome = 6
	rings := make([][]math3d.Vec3, nAx+1)
	for a := 0; a <= nAx; a++ {
		t := float64(a) / float64(nAx)
		prof := math.Sin(math.Pi*math.Pow(t, 0.68)) * (1.0 - 0.14*t)
		if a == 0 || a == nAx {
			prof = 0.15
		}
		rx := halfW * prof
		rd := height * prof
		xa := xStart + t*fairLen
		// Follow local airfoil thickness taper from u=0.63 (thicker than hinge) through u=0.73 to u=0.83.
		baseOff := surfOffset*(1.28-0.56*t) + 0.002
		ring := make([]math3d.Vec3, nDome+1)
		for k := 0; k <= nDome; k++ {
			th := math.Pi * float64(k) / float64(nDome)
			offS := -rx * math.Cos(th)
			offOut := baseOff + rd*math.Sin(th)
			ring[k] = math3d.Vec3{
				X: xa,
				Y: yRoot + spanY*offS + outY*offOut,
				Z: zRoot + spanZ*offS + outZ*offOut,
			}
		}
		rings[a] = ring
	}
	for a := 0; a < nAx; a++ {
		r0, r1 := rings[a], rings[a+1]
		for k := 0; k < nDome; k++ {
			// (+uAx) x (+uSpan) = +uOut (always strictly outward CCW on both port and starboard).
			appendQuadTagged(mb, r0[k], r1[k], r1[k+1], r0[k+1], compID, panelID, flags)
		}
	}
}

func appendWing(mb *MeshBuffer, w model.WingSpec, compID uint32, panelID *uint32) {
	appendWingWithControls(mb, w, nil, compID, panelID, ControlDeflections{})
}

func appendWingWithControls(mb *MeshBuffer, w model.WingSpec, controls []model.ControlSurfaceSpec, compID uint32, panelID *uint32, defl ControlDeflections) {
	appendWingWithControlsCore(mb, w, controls, compID, panelID, defl, nil)
}

type controlSurfaceEmitFn func(
	w model.WingSpec,
	anchors []wingSectionAnchor,
	cs resolvedControlSurface,
	sign float64,
	compID uint32,
	panelID *uint32,
)

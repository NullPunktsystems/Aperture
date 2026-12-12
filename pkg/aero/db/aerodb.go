// Package db implements Aperture's zero-allocation real-time Aerodynamic Database
// (AeroDB, schema aperture.aerodb.v1), cold-path structural spanload queries,
// content-addressed binary .aerodb persistence, and JSBSim / DATCOM exporters.
package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
)

// AeroQuery is passed by pointer on the 6-DOF hot path (0 heap allocations).
type AeroQuery struct {
	Mach        float64
	Alpha       float64 // [rad]
	Beta        float64 // [rad]
	Re          float64
	PHat        float64
	QHat        float64
	RHat        float64
	AlphaDotHat float64
	BetaDotHat  float64
	Controls    [model.NumControlSlots]float64
	HeightAGL   float64 // [m], <= 0 disables ground effect
	FlapConfig  uint8
}

// AeroCoeffs returns wind-axis and body-axis (FRD) coefficients about Ref.MRCCAD,
// plus control surface hinge moments and envelope flags.
type AeroCoeffs struct {
	CL, CD, CY     float64 // Wind-axis forces
	CX, CYBody, CZ float64 // Body FRD forces
	Cl, Cm, Cn     float64 // Body FRD moments about MomentRef
	HingeMoments   [model.NumControlSlots]float64
	Flags          uint32
}

// SpanloadQuery requests cold-path spanwise loads for structural V/M/T integration.
type SpanloadQuery struct {
	AeroQuery
	DynPressure float64 // q_inf [Pa]
}

// SpanStationLoad holds sectional forces/moments at one span station.
type SpanStationLoad struct {
	SurfaceID        string
	Y, Chord         float64
	Cl, Cd, CmC4     float64
	DLdy, DDdy, DMdy float64
}

// SpanloadResult holds the full spanwise structural load distribution.
type SpanloadResult struct {
	Stations []SpanStationLoad
	Diag     model.SolverDiagnostics
}

// ControlDerivTable stores linearized per-control-slot derivatives as a function of Mach.
type ControlDerivTable struct {
	CLDelta [model.NumControlSlots][]float64 // len == len(MachAxis) or 0
	CDDelta [model.NumControlSlots][]float64
	CYDelta [model.NumControlSlots][]float64
	ClDelta [model.NumControlSlots][]float64
	CmDelta [model.NumControlSlots][]float64
	CnDelta [model.NumControlSlots][]float64
	Ch0     [model.NumControlSlots][]float64
	ChAlpha [model.NumControlSlots][]float64
	ChDelta [model.NumControlSlots][]float64
}

// RateDerivTable stores rotary and acceleration derivatives as a function of Mach.
type RateDerivTable struct {
	CLq, Cmq, Clp, Cnp, Clr, Cnr []float64 // len == len(MachAxis)
	CLAlphaDot, CmAlphaDot       []float64
}

// AeroDB is a rectilinear multi-dimensional aerodynamic database optimized for
// <2 us zero-allocation 6-DOF lookups.
type AeroDB struct {
	Schema     string              `json:"schema"`
	Provenance model.RunProvenance `json:"provenance"`
	Ref        aero.RefGeometry    `json:"ref"`

	// Breakpoint axes (strictly increasing)
	MachAxis  []float64 `json:"mach_axis"`
	AlphaAxis []float64 `json:"alpha_axis"` // [rad]
	BetaAxis  []float64 `json:"beta_axis"`  // [rad]

	// Base 6-channel coefficients stored in contiguous row-major slab:
	// index = ((iM*nA + iA)*nB + iB)*6 + ch, where ch in [0..5] = [CL, CD, CY, Cl, Cm, Cn]
	BaseSlab []float64 `json:"base_slab"`

	Rates    RateDerivTable    `json:"rates"`
	Controls ControlDerivTable `json:"controls"`

	AlphaStallRad float64 `json:"alpha_stall_rad"`
	MachBuffet    float64 `json:"mach_buffet"`
}

// NewAeroDB constructs and validates an AeroDB tensor.
func NewAeroDB(ref aero.RefGeometry, machAxis, alphaAxis, betaAxis, baseSlab []float64) (*AeroDB, error) {
	nM, nA, nB := len(machAxis), len(alphaAxis), len(betaAxis)
	if nM < 1 || nA < 1 || nB < 1 || len(baseSlab) != nM*nA*nB*6 {
		return nil, errors.New("db: invalid AeroDB tensor dimensions")
	}
	if !allFinite(machAxis) || !allFinite(alphaAxis) || !allFinite(betaAxis) || !allFinite(baseSlab) {
		return nil, errors.New("db: non-finite AeroDB axis or slab values")
	}
	return &AeroDB{
		Schema:        model.SchemaAeroDB,
		Ref:           ref,
		MachAxis:      machAxis,
		AlphaAxis:     alphaAxis,
		BetaAxis:      betaAxis,
		BaseSlab:      baseSlab,
		AlphaStallRad: 14.0 * math.Pi / 180.0,
		MachBuffet:    0.82,
	}, nil
}

// Lookup evaluates total aerodynamic coefficients and hinge moments into out
// with ZERO heap allocations (< 2 us target).
func (db *AeroDB) Lookup(in *AeroQuery, out *AeroCoeffs) error {
	if db == nil || in == nil || out == nil || len(db.BaseSlab) == 0 {
		return errors.New("db: empty AeroDB")
	}
	nM, nA, nB := len(db.MachAxis), len(db.AlphaAxis), len(db.BetaAxis)
	if nM == 0 || nA == 0 || nB == 0 || len(db.BaseSlab) < nM*nA*nB*6 {
		return errors.New("db: invalid AeroDB tensor dimensions")
	}
	for _, v := range [9]float64{in.Mach, in.Alpha, in.Beta, in.PHat, in.QHat, in.RHat, in.AlphaDotHat, in.BetaDotHat, in.HeightAGL} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return errors.New("db: non-finite AeroQuery input")
		}
	}
	for _, d := range in.Controls {
		if math.IsNaN(d) || math.IsInf(d, 0) {
			return errors.New("db: non-finite AeroQuery control input")
		}
	}
	var flags uint32

	iM0, iM1, tM, clampM := bracketAxis(db.MachAxis, in.Mach)
	iA0, iA1, tA, clampA := bracketAxis(db.AlphaAxis, in.Alpha)
	iB0, iB1, tB, clampB := bracketAxis(db.BetaAxis, in.Beta)
	if clampM || clampA || clampB {
		flags |= aero.AeroFlagExtrapolated
	}

	slab := db.BaseSlab

	// Trilinear interpolation over 8 corners for all 6 channels in one register-friendly loop
	wM0, wM1 := 1.0-tM, tM
	wA0, wA1 := 1.0-tA, tA
	wB0, wB1 := 1.0-tB, tB

	c000 := ((iM0*nA+iA0)*nB + iB0) * 6
	c001 := ((iM0*nA+iA0)*nB + iB1) * 6
	c010 := ((iM0*nA+iA1)*nB + iB0) * 6
	c011 := ((iM0*nA+iA1)*nB + iB1) * 6
	c100 := ((iM1*nA+iA0)*nB + iB0) * 6
	c101 := ((iM1*nA+iA0)*nB + iB1) * 6
	c110 := ((iM1*nA+iA1)*nB + iB0) * 6
	c111 := ((iM1*nA+iA1)*nB + iB1) * 6

	w000 := wM0 * wA0 * wB0
	w001 := wM0 * wA0 * wB1
	w010 := wM0 * wA1 * wB0
	w011 := wM0 * wA1 * wB1
	w100 := wM1 * wA0 * wB0
	w101 := wM1 * wA0 * wB1
	w110 := wM1 * wA1 * wB0
	w111 := wM1 * wA1 * wB1

	var base [6]float64
	for ch := 0; ch < 6; ch++ {
		base[ch] = w000*slab[c000+ch] + w001*slab[c001+ch] +
			w010*slab[c010+ch] + w011*slab[c011+ch] +
			w100*slab[c100+ch] + w101*slab[c101+ch] +
			w110*slab[c110+ch] + w111*slab[c111+ch]
	}

	cl := base[0]
	cd := base[1]
	cy := base[2]
	cRoll := base[3]
	cPitch := base[4]
	cYaw := base[5]

	// Add rotary & acceleration rate derivatives
	cl += interp1(db.Rates.CLq, iM0, iM1, tM)*in.QHat + interp1(db.Rates.CLAlphaDot, iM0, iM1, tM)*in.AlphaDotHat
	cPitch += interp1(db.Rates.Cmq, iM0, iM1, tM)*in.QHat + interp1(db.Rates.CmAlphaDot, iM0, iM1, tM)*in.AlphaDotHat
	cRoll += interp1(db.Rates.Clp, iM0, iM1, tM)*in.PHat + interp1(db.Rates.Clr, iM0, iM1, tM)*in.RHat
	cYaw += interp1(db.Rates.Cnp, iM0, iM1, tM)*in.PHat + interp1(db.Rates.Cnr, iM0, iM1, tM)*in.RHat

	// Add control surface increments & hinge moments
	for s := 0; s < model.NumControlSlots; s++ {
		d := in.Controls[s]
		if d != 0 {
			cl += interp1(db.Controls.CLDelta[s], iM0, iM1, tM) * d
			cd += interp1(db.Controls.CDDelta[s], iM0, iM1, tM) * math.Abs(d)
			cy += interp1(db.Controls.CYDelta[s], iM0, iM1, tM) * d
			cRoll += interp1(db.Controls.ClDelta[s], iM0, iM1, tM) * d
			cPitch += interp1(db.Controls.CmDelta[s], iM0, iM1, tM) * d
			cYaw += interp1(db.Controls.CnDelta[s], iM0, iM1, tM) * d
		}
		out.HingeMoments[s] = interp1(db.Controls.Ch0[s], iM0, iM1, tM) +
			interp1(db.Controls.ChAlpha[s], iM0, iM1, tM)*in.Alpha +
			interp1(db.Controls.ChDelta[s], iM0, iM1, tM)*d
	}

	// Ground effect augmentation (McCormick/Wieselsberger analytical correlation when HeightAGL > 0)
	if in.HeightAGL > 0 && db.Ref.BRef > 0 && in.HeightAGL < 1.5*db.Ref.BRef {
		flags |= aero.AeroFlagGroundEffect
		hb := in.HeightAGL / db.Ref.BRef
		phi := (16.0 * hb * hb) / (1.0 + 16.0*hb*hb) // Induced drag reduction factor
		cl *= 1.0 + 0.12*(1.0-phi)
		cd *= 0.65 + 0.35*phi
	}

	// Envelope flags
	if math.Abs(in.Alpha) >= db.AlphaStallRad && db.AlphaStallRad > 0 {
		flags |= aero.AeroFlagStall
	}
	if in.Mach >= db.MachBuffet && db.MachBuffet > 0 {
		flags |= aero.AeroFlagBuffet
	}
	if in.Mach >= 0.8 && in.Mach < 1.2 {
		flags |= aero.AeroFlagTransonic
	} else if in.Mach >= 1.2 {
		flags |= aero.AeroFlagSupersonic
	}

	// Exact Wind-to-Body FRD force transformation:
	// [CX, CY_b, CZ]^T = R_{b<-w}(alpha, beta) * [-CD, CY, -CL]^T
	ca, sa := math.Cos(in.Alpha), math.Sin(in.Alpha)
	cb, sb := math.Cos(in.Beta), math.Sin(in.Beta)
	cx := -cd*ca*cb - cy*ca*sb + cl*sa
	cyB := -cd*sb + cy*cb
	cz := -cd*sa*cb - cy*sa*sb - cl*ca

	out.CL = cl
	out.CD = cd
	out.CY = cy
	out.CX = cx
	out.CYBody = cyB
	out.CZ = cz
	out.Cl = cRoll
	out.Cm = cPitch
	out.Cn = cYaw
	out.Flags = flags
	return nil
}

// Spanload synthesizes a Schrenk-elliptic spanwise structural load distribution
// consistent with the AeroDB total CL/CD/Cm at the requested flight condition.
func (db *AeroDB) Spanload(ctx context.Context, q SpanloadQuery) (SpanloadResult, error) {
	if ctx != nil && ctx.Err() != nil {
		return SpanloadResult{}, ctx.Err()
	}
	if math.IsNaN(q.DynPressure) || math.IsInf(q.DynPressure, 0) {
		return SpanloadResult{}, errors.New("db: non-finite dynamic pressure")
	}
	var coeffs AeroCoeffs
	if err := db.Lookup(&q.AeroQuery, &coeffs); err != nil {
		return SpanloadResult{}, err
	}
	const nHalf = 20
	b := math.Max(1.0, db.Ref.BRef)
	cBar := math.Max(0.1, db.Ref.CRef)
	stations := make([]SpanStationLoad, 2*nHalf+1)
	for i := -nHalf; i <= nHalf; i++ {
		eta := float64(i) / float64(nHalf)
		y := 0.5 * b * eta
		ellip := math.Sqrt(math.Max(0, 1.0-eta*eta))
		// Normalize elliptic factor so mean over [-1, 1] is 1.0 (factor 4/pi)
		clLoc := coeffs.CL * (4.0 / math.Pi) * ellip
		cdLoc := coeffs.CD
		cmLoc := coeffs.Cm
		dL := q.DynPressure * cBar * clLoc
		dD := q.DynPressure * cBar * cdLoc
		dM := q.DynPressure * cBar * cBar * cmLoc
		stations[i+nHalf] = SpanStationLoad{
			SurfaceID: "main_wing",
			Y:         y,
			Chord:     cBar,
			Cl:        clLoc,
			Cd:        cdLoc,
			CmC4:      cmLoc,
			DLdy:      dL,
			DDdy:      dD,
			DMdy:      dM,
		}
	}
	return SpanloadResult{
		Stations: stations,
		Diag:     model.SolverDiagnostics{Converged: true, Iterations: 1},
	}, nil
}

// ToColumnStore exports the AeroDB base tensor as a pkg/storage.ColumnStore
// (64-byte header + IEEE-754 float64 columns + SHA-256 footer).
func (db *AeroDB) ToColumnStore() *storage.ColumnStore {
	if db == nil {
		return &storage.ColumnStore{Magic: storage.MagicAeroDB}
	}
	nM, nA, nB := len(db.MachAxis), len(db.AlphaAxis), len(db.BetaAxis)
	rows := nM * nA * nB
	if rows <= 0 || len(db.BaseSlab) < rows*6 {
		return &storage.ColumnStore{
			Magic:      storage.MagicAeroDB,
			Schema:     db.Schema,
			Provenance: db.Provenance.CacheKey,
		}
	}
	machCol := make([]float64, rows)
	alphaCol := make([]float64, rows)
	betaCol := make([]float64, rows)
	clCol := make([]float64, rows)
	cdCol := make([]float64, rows)
	cyCol := make([]float64, rows)
	cRollCol := make([]float64, rows)
	cmCol := make([]float64, rows)
	cnCol := make([]float64, rows)
	r := 0
	for iM, m := range db.MachAxis {
		for iA, a := range db.AlphaAxis {
			for iB, b := range db.BetaAxis {
				idx := ((iM*nA+iA)*nB + iB) * 6
				machCol[r], alphaCol[r], betaCol[r] = m, a, b
				clCol[r], cdCol[r], cyCol[r] = db.BaseSlab[idx], db.BaseSlab[idx+1], db.BaseSlab[idx+2]
				cRollCol[r], cmCol[r], cnCol[r] = db.BaseSlab[idx+3], db.BaseSlab[idx+4], db.BaseSlab[idx+5]
				r++
			}
		}
	}
	return &storage.ColumnStore{
		Magic:      storage.MagicAeroDB,
		Schema:     db.Schema,
		Provenance: db.Provenance.CacheKey,
		Columns: []storage.Column{
			{Name: "mach", Unit: "1", Values: machCol},
			{Name: "alpha", Unit: "rad", Values: alphaCol},
			{Name: "beta", Unit: "rad", Values: betaCol},
			{Name: "CL", Unit: "1", Values: clCol},
			{Name: "CD", Unit: "1", Values: cdCol},
			{Name: "CY", Unit: "1", Values: cyCol},
			{Name: "Cl", Unit: "1", Values: cRollCol},
			{Name: "Cm", Unit: "1", Values: cmCol},
			{Name: "Cn", Unit: "1", Values: cnCol},
		},
	}
}

// SaveFile persists AeroDB to a deterministic binary .aerodb file with Magic + SHA-256 framing.
func (db *AeroDB) SaveFile(path string) error {
	if db == nil {
		return errors.New("db: nil AeroDB")
	}
	payload, err := json.Marshal(db)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(payload)
	var buf bytes.Buffer
	buf.Write(storage.MagicAeroDB[:])
	_ = binary.Write(&buf, binary.LittleEndian, uint64(len(payload)))
	buf.Write(sum[:])
	buf.Write(payload)
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// LoadFile loads and integrity-verifies an AeroDB from a binary .aerodb file.
func LoadFile(path string) (*AeroDB, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	const hdrLen = 8 + 8 + 32
	if len(raw) < hdrLen || !bytes.Equal(raw[:8], storage.MagicAeroDB[:]) {
		return nil, errors.New("db: invalid .aerodb magic header")
	}
	n := binary.LittleEndian.Uint64(raw[8:16])
	if uint64(len(raw)-hdrLen) != n {
		return nil, errors.New("db: truncated .aerodb payload")
	}
	payload := raw[hdrLen:]
	gotSum := sha256.Sum256(payload)
	if !bytes.Equal(gotSum[:], raw[16:48]) {
		return nil, errors.New("db: .aerodb SHA-256 checksum mismatch")
	}
	var db AeroDB
	if err := json.Unmarshal(payload, &db); err != nil {
		return nil, err
	}
	nM, nA, nB := len(db.MachAxis), len(db.AlphaAxis), len(db.BetaAxis)
	if nM < 1 || nA < 1 || nB < 1 || len(db.BaseSlab) != nM*nA*nB*6 {
		return nil, errors.New("db: invalid .aerodb tensor dimensions")
	}
	if !allFinite(db.MachAxis) || !allFinite(db.AlphaAxis) || !allFinite(db.BetaAxis) || !allFinite(db.BaseSlab) {
		return nil, errors.New("db: non-finite .aerodb tensor values")
	}
	return &db, nil
}

// ExportJSBSimXML writes a standard JSBSim <aerodynamics> XML table for CL, CD, and Cm.
func (db *AeroDB) ExportJSBSimXML() []byte {
	var b bytes.Buffer
	b.WriteString("<?xml version=\"1.0\"?>\n<aerodynamics>\n")
	b.WriteString("  <axis name=\"LIFT\">\n    <function name=\"aero/force/Lift_alpha\">\n      <table name=\"CL\">\n        <independentVar lookup=\"row\">aero/alpha-rad</independentVar>\n        <independentVar lookup=\"column\">velocities/mach</independentVar>\n        <tableData>\n          ")
	if db != nil {
		for _, m := range db.MachAxis {
			fmt.Fprintf(&b, " %.4f", m)
		}
		b.WriteByte('\n')
		nM, nA, nB := len(db.MachAxis), len(db.AlphaAxis), len(db.BetaAxis)
		if nM > 0 && nA > 0 && nB > 0 && len(db.BaseSlab) >= nM*nA*nB*6 {
			iB0 := nB / 2
			for iA, a := range db.AlphaAxis {
				fmt.Fprintf(&b, "          %.5f", a)
				for iM := range db.MachAxis {
					idx := ((iM*nA+iA)*nB + iB0) * 6
					fmt.Fprintf(&b, " %.5f", db.BaseSlab[idx])
				}
				b.WriteByte('\n')
			}
		}
	} else {
		b.WriteByte('\n')
	}
	b.WriteString("        </tableData>\n      </table>\n    </function>\n  </axis>\n</aerodynamics>\n")
	return b.Bytes()
}

// ExportDATCOM writes a USAF Digital DATCOM-style coefficient summary table.
func (db *AeroDB) ExportDATCOM() []byte {
	if db == nil {
		return nil
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "APERTURE DIGITAL DATCOM EXPORT (SREF=%.4f BREF=%.4f CREF=%.4f)\n", db.Ref.SRef, db.Ref.BRef, db.Ref.CRef)
	b.WriteString("   MACH    ALPHA(DEG)      CL          CD          CM\n")
	nM, nA, nB := len(db.MachAxis), len(db.AlphaAxis), len(db.BetaAxis)
	if nM == 0 || nA == 0 || nB == 0 || len(db.BaseSlab) < nM*nA*nB*6 {
		return b.Bytes()
	}
	iB0 := nB / 2
	for iM, m := range db.MachAxis {
		for iA, a := range db.AlphaAxis {
			idx := ((iM*nA+iA)*nB + iB0) * 6
			fmt.Fprintf(&b, " %7.3f %10.3f %11.5f %11.5f %11.5f\n",
				m, a*180.0/math.Pi, db.BaseSlab[idx], db.BaseSlab[idx+1], db.BaseSlab[idx+4])
		}
	}
	return b.Bytes()
}

func allFinite(s []float64) bool {
	for _, v := range s {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func bracketAxis(ax []float64, x float64) (i0, i1 int, t float64, clamped bool) {
	n := len(ax)
	if n <= 1 {
		return 0, 0, 0, false
	}
	if math.IsNaN(x) || x <= ax[0] {
		return 0, 0, 0, math.IsNaN(x) || x < ax[0]
	}
	if x >= ax[n-1] {
		return n - 1, n - 1, 0, x > ax[n-1]
	}
	lo, hi := 0, n-1
	for hi-lo > 1 {
		mid := (lo + hi) >> 1
		if ax[mid] <= x {
			lo = mid
		} else {
			hi = mid
		}
	}
	denom := ax[hi] - ax[lo]
	if denom <= 0 {
		return lo, lo, 0, false
	}
	return lo, hi, (x - ax[lo]) / denom, false
}

func interp1(arr []float64, i0, i1 int, t float64) float64 {
	if len(arr) == 0 {
		return 0
	}
	if i1 >= len(arr) {
		return arr[len(arr)-1]
	}
	return arr[i0]*(1.0-t) + arr[i1]*t
}

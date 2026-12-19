package prop

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const maxPropPolarBytes = 8 * 1024 * 1024

// PropPolarSample holds one measured operating point along a constant-RPM curve.
type PropPolarSample struct {
	J        float64 `json:"j"`
	CT       float64 `json:"ct"`
	CP       float64 `json:"cp"`
	Eta      float64 `json:"eta"`
	VelMS    float64 `json:"vel_m_s,omitempty"`
	ThrustN  float64 `json:"thrust_n,omitempty"`
	PowerW   float64 `json:"power_w,omitempty"`
	TorqueNm float64 `json:"torque_nm,omitempty"`
}

// PropPolarRPMCurve stores all samples for one constant-RPM test sweep sorted by J.
type PropPolarRPMCurve struct {
	RPM     float64           `json:"rpm"`
	Samples []PropPolarSample `json:"samples"`
}

// MeasuredPropTable holds a parsed APC .dat or UIUC wind-tunnel propeller table
// with 2D interpolation of CT(J, RPM), CP(J, RPM), and Eta(J, RPM).
type MeasuredPropTable struct {
	Name      string              `json:"name"`
	Format    string              `json:"format"` // "apc" or "uiuc"
	DiameterM float64             `json:"diameter_m,omitempty"`
	PitchM    float64             `json:"pitch_m,omitempty"`
	Curves    []PropPolarRPMCurve `json:"curves"`
}

var (
	reAPCDim   = regexp.MustCompile(`(?i)\b(\d+(?:\.\d+)?)x(\d+(?:\.\d+)?)`)
	reAPCRPM   = regexp.MustCompile(`(?i)PROP\s+RPM\s*=\s*([0-9]+(?:\.[0-9]+)?)`)
	reUIUCRPM  = regexp.MustCompile(`(?i)(?:^|[#\s_,;-])RPM\s*[:=]?\s*([0-9]+(?:\.[0-9]+)?)`)
	reFileRPM  = regexp.MustCompile(`_(\d{3,5})(?:\.[^.]+)?$`)
)

// ParsePropPolarAuto detects APC .dat vs UIUC wind-tunnel format and parses data.
func ParsePropPolarAuto(filename string, data []byte) (*MeasuredPropTable, error) {
	if len(data) == 0 {
		return nil, errors.New("prop: empty propeller polar file")
	}
	if len(data) > maxPropPolarBytes {
		return nil, fmt.Errorf("prop: polar file exceeds %d bytes", maxPropPolarBytes)
	}
	if reAPCRPM.Match(data) {
		return ParseAPCPropDat(filename, data)
	}
	return ParseUIUCPropTable(filename, data, 0)
}

// ParseAPCPropDat parses an APC performance file (PER3_*.dat) containing one or
// more "PROP RPM = <rpm>" blocks with columns V, J, Pe, Ct, Cp, [PWR, Torque, Thrust].
func ParseAPCPropDat(name string, data []byte) (*MeasuredPropTable, error) {
	if len(data) == 0 {
		return nil, errors.New("prop: empty APC .dat data")
	}
	if len(data) > maxPropPolarBytes {
		return nil, fmt.Errorf("prop: APC .dat exceeds %d bytes", maxPropPolarBytes)
	}
	tbl := &MeasuredPropTable{
		Name:   strings.TrimSpace(name),
		Format: "apc",
	}
	if tbl.Name == "" {
		tbl.Name = "APC Propeller"
	}
	extractDiamPitch(tbl, name)

	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var cur *PropPolarRPMCurve
	var curves []PropPolarRPMCurve

	flush := func() {
		if cur != nil && len(cur.Samples) > 0 {
			sort.Slice(cur.Samples, func(i, j int) bool { return cur.Samples[i].J < cur.Samples[j].J })
			curves = append(curves, *cur)
		}
		cur = nil
	}

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if tbl.DiameterM == 0 {
			extractDiamPitch(tbl, line)
		}
		if m := reAPCRPM.FindStringSubmatch(line); len(m) == 2 {
			rpm, err := strconv.ParseFloat(m[1], 64)
			if err != nil || !isFiniteProp(rpm) || rpm <= 0 {
				continue
			}
			flush()
			cur = &PropPolarRPMCurve{RPM: rpm}
			continue
		}
		if cur == nil {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		// APC columns: V (mph), J, Pe (eta), Ct, Cp, [PWR (Hp), Torque (In-Lbf), Thrust (Lbf), ...]
		vVal, err0 := strconv.ParseFloat(fields[0], 64)
		jVal, err1 := strconv.ParseFloat(fields[1], 64)
		peVal, err2 := strconv.ParseFloat(fields[2], 64)
		ctVal, err3 := strconv.ParseFloat(fields[3], 64)
		cpVal, err4 := strconv.ParseFloat(fields[4], 64)
		if err0 != nil || err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			continue
		}
		if !allFiniteProp(vVal, jVal, peVal, ctVal, cpVal) || jVal < 0 {
			continue
		}
		smp := PropPolarSample{
			J:     jVal,
			CT:    ctVal,
			CP:    cpVal,
			Eta:   clampFloat(peVal, 0, 1.0),
			VelMS: vVal * 0.44704, // mph -> m/s
		}
		if len(fields) >= 8 {
			if pwr, e := strconv.ParseFloat(fields[5], 64); e == nil && isFiniteProp(pwr) {
				smp.PowerW = pwr * 745.699872 // Hp -> W
			}
			if trq, e := strconv.ParseFloat(fields[6], 64); e == nil && isFiniteProp(trq) {
				smp.TorqueNm = trq * 0.112984829 // in-lbf -> N*m
			}
			if thr, e := strconv.ParseFloat(fields[7], 64); e == nil && isFiniteProp(thr) {
				smp.ThrustN = thr * 4.448221615 // lbf -> N
			}
		}
		cur.Samples = append(cur.Samples, smp)
	}
	flush()
	if len(curves) == 0 {
		return nil, errors.New("prop: no valid APC RPM curves found")
	}
	sort.Slice(curves, func(i, j int) bool { return curves[i].RPM < curves[j].RPM })
	tbl.Curves = curves
	return tbl, nil
}

// ParseUIUCPropTable parses a UIUC wind-tunnel propeller data file or multi-RPM
// combined table containing columns J, CT, CP, eta.
func ParseUIUCPropTable(name string, data []byte, defaultRPM float64) (*MeasuredPropTable, error) {
	if len(data) == 0 {
		return nil, errors.New("prop: empty UIUC propeller table")
	}
	if len(data) > maxPropPolarBytes {
		return nil, fmt.Errorf("prop: UIUC table exceeds %d bytes", maxPropPolarBytes)
	}
	tbl := &MeasuredPropTable{
		Name:   strings.TrimSpace(name),
		Format: "uiuc",
	}
	if tbl.Name == "" {
		tbl.Name = "UIUC Propeller"
	}
	extractDiamPitch(tbl, name)

	if !isFiniteProp(defaultRPM) || defaultRPM <= 0 {
		if m := reFileRPM.FindStringSubmatch(name); len(m) == 2 {
			if r, err := strconv.ParseFloat(m[1], 64); err == nil && r > 0 {
				defaultRPM = r
			}
		}
	}
	if defaultRPM <= 0 {
		defaultRPM = 5000.0
	}

	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var cur *PropPolarRPMCurve
	var curves []PropPolarRPMCurve

	flush := func() {
		if cur != nil && len(cur.Samples) > 0 {
			sort.Slice(cur.Samples, func(i, j int) bool { return cur.Samples[i].J < cur.Samples[j].J })
			curves = append(curves, *cur)
		}
		cur = nil
	}

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if m := reUIUCRPM.FindStringSubmatch(line); len(m) == 2 {
			if rpm, err := strconv.ParseFloat(m[1], 64); err == nil && isFiniteProp(rpm) && rpm > 0 {
				flush()
				cur = &PropPolarRPMCurve{RPM: rpm}
				continue
			}
		}
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		jVal, err0 := strconv.ParseFloat(fields[0], 64)
		ctVal, err1 := strconv.ParseFloat(fields[1], 64)
		cpVal, err2 := strconv.ParseFloat(fields[2], 64)
		etaVal, err3 := strconv.ParseFloat(fields[3], 64)
		if err0 != nil || err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		if !allFiniteProp(jVal, ctVal, cpVal, etaVal) || jVal < 0 {
			continue
		}
		if cur == nil {
			cur = &PropPolarRPMCurve{RPM: defaultRPM}
		}
		cur.Samples = append(cur.Samples, PropPolarSample{
			J:   jVal,
			CT:  ctVal,
			CP:  cpVal,
			Eta: clampFloat(etaVal, 0, 1.0),
		})
	}
	flush()
	if len(curves) == 0 {
		return nil, errors.New("prop: no valid UIUC (J, CT, CP, eta) rows found")
	}
	sort.Slice(curves, func(i, j int) bool { return curves[i].RPM < curves[j].RPM })
	tbl.Curves = curves
	return tbl, nil
}

// Eval performs safe 2D bilinear interpolation of CT(J, RPM), CP(J, RPM), and
// Eta(J, RPM), clamping out-of-range J and RPM to the measured table boundaries.
func (t *MeasuredPropTable) Eval(j, rpm float64) (ct, cp, eta float64, ok bool) {
	if t == nil || len(t.Curves) == 0 || !isFiniteProp(j) || !isFiniteProp(rpm) {
		return 0, 0, 0, false
	}
	if j < 0 {
		j = 0
	}
	n := len(t.Curves)
	if n == 1 || rpm <= t.Curves[0].RPM {
		ct, cp, eta = evalCurve1D(t.Curves[0].Samples, j)
		return ct, math.Max(cp, 1e-6), clampFloat(eta, 0, 1.0), true
	}
	if rpm >= t.Curves[n-1].RPM {
		ct, cp, eta = evalCurve1D(t.Curves[n-1].Samples, j)
		return ct, math.Max(cp, 1e-6), clampFloat(eta, 0, 1.0), true
	}

	idx := sort.Search(n, func(i int) bool { return t.Curves[i].RPM >= rpm })
	if idx <= 0 {
		idx = 1
	}
	c0, c1 := t.Curves[idx-1], t.Curves[idx]
	w := (rpm - c0.RPM) / math.Max(c1.RPM-c0.RPM, 1e-9)
	w = clampFloat(w, 0, 1.0)
	ct0, cp0, eta0 := evalCurve1D(c0.Samples, j)
	ct1, cp1, eta1 := evalCurve1D(c1.Samples, j)
	ct = ct0 + w*(ct1-ct0)
	cp = math.Max(cp0+w*(cp1-cp0), 1e-6)
	eta = clampFloat(eta0+w*(eta1-eta0), 0, 1.0)
	return ct, cp, eta, true
}

// JRange returns the global [minJ, maxJ] covered across all RPM curves.
func (t *MeasuredPropTable) JRange() (minJ, maxJ float64) {
	if t == nil || len(t.Curves) == 0 {
		return 0, 0
	}
	minJ = math.Inf(1)
	maxJ = math.Inf(-1)
	for _, c := range t.Curves {
		for _, s := range c.Samples {
			if s.J < minJ {
				minJ = s.J
			}
			if s.J > maxJ {
				maxJ = s.J
			}
		}
	}
	if math.IsInf(minJ, 1) {
		return 0, 0
	}
	return minJ, maxJ
}

// RPMRange returns [minRPM, maxRPM] covered by the table.
func (t *MeasuredPropTable) RPMRange() (minRPM, maxRPM float64) {
	if t == nil || len(t.Curves) == 0 {
		return 0, 0
	}
	return t.Curves[0].RPM, t.Curves[len(t.Curves)-1].RPM
}

// SolveMeasuredProp evaluates dimensional propeller thrust, torque, power, and
// efficiency from a MeasuredPropTable at airspeed v0 [m/s], density rho [kg/m^3],
// and angular speed omega [rad/s].
func SolveMeasuredProp(tbl *MeasuredPropTable, diamM, v0, rho, omega float64) BEMTResult {
	if tbl == nil || !allFiniteProp(diamM, v0, rho, omega) || diamM <= 0 || rho <= 0 || omega <= 1e-3 {
		return BEMTResult{}
	}
	if v0 < 0 {
		v0 = 0
	}
	nRev := omega / (2.0 * math.Pi)
	rpm := nRev * 60.0
	j := v0 / math.Max(nRev*diamM, 1e-6)
	ct, cp, eta, ok := tbl.Eval(j, rpm)
	if !ok {
		return BEMTResult{}
	}
	d2 := diamM * diamM
	d4 := d2 * d2
	n2 := nRev * nRev
	thrust := ct * rho * n2 * d4
	power := cp * rho * n2 * nRev * d4 * diamM
	torque := power / omega
	if v0 <= 1e-6 {
		eta = 0
	} else if eta <= 0 && power > 1e-6 && thrust > 0 {
		eta = clampFloat(thrust*v0/power, 0, 1.0)
	}
	areaDisk := 0.25 * math.Pi * d2
	vSlip := 0.0
	if thrust > 0 && areaDisk > 0 {
		vSlip = math.Sqrt(v0*v0 + 2.0*thrust/(rho*areaDisk))
	}
	return BEMTResult{
		ThrustN:      thrust,
		TorqueNm:     torque,
		PowerW:       power,
		Efficiency:   eta,
		AdvanceRatio: j,
		CT:           ct,
		CP:           cp,
		VSlipMS:      vSlip,
	}
}

func evalCurve1D(samples []PropPolarSample, j float64) (ct, cp, eta float64) {
	n := len(samples)
	if n == 0 {
		return 0, 1e-6, 0
	}
	if n == 1 || j <= samples[0].J {
		return samples[0].CT, samples[0].CP, samples[0].Eta
	}
	if j >= samples[n-1].J {
		return samples[n-1].CT, samples[n-1].CP, samples[n-1].Eta
	}
	idx := sort.Search(n, func(i int) bool { return samples[i].J >= j })
	if idx <= 0 {
		idx = 1
	}
	s0, s1 := samples[idx-1], samples[idx]
	w := (j - s0.J) / math.Max(s1.J-s0.J, 1e-9)
	w = clampFloat(w, 0, 1.0)
	return s0.CT + w*(s1.CT-s0.CT),
		s0.CP + w*(s1.CP-s0.CP),
		s0.Eta + w*(s1.Eta-s0.Eta)
}

func extractDiamPitch(tbl *MeasuredPropTable, s string) {
	if tbl == nil || tbl.DiameterM > 0 {
		return
	}
	m := reAPCDim.FindStringSubmatch(s)
	if len(m) != 3 {
		return
	}
	dIn, e1 := strconv.ParseFloat(m[1], 64)
	pIn, e2 := strconv.ParseFloat(m[2], 64)
	if e1 == nil && e2 == nil && dIn >= 2 && dIn <= 48 && pIn >= 1 && pIn <= 40 {
		tbl.DiameterM = dIn * 0.0254
		tbl.PitchM = pIn * 0.0254
	}
}

func isFiniteProp(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func allFiniteProp(vals ...float64) bool {
	for _, v := range vals {
		if !isFiniteProp(v) {
			return false
		}
	}
	return true
}

// Thread-safe registry mapping PropulsionSpec ID/Name keys to loaded measured
// propeller tables so solvers use measured tables when loaded and cleanly fall
// back to BEMT when absent.
var (
	measuredPropMu  sync.RWMutex
	measuredPropReg = make(map[string]*MeasuredPropTable)
)

// RegisterMeasuredProp binds a parsed MeasuredPropTable to key (e.g. PropulsionSpec.ID).
func RegisterMeasuredProp(key string, tbl *MeasuredPropTable) {
	k := strings.TrimSpace(key)
	if k == "" {
		return
	}
	measuredPropMu.Lock()
	if tbl == nil {
		delete(measuredPropReg, k)
	} else {
		measuredPropReg[k] = tbl
	}
	measuredPropMu.Unlock()
}

// LookupMeasuredProp retrieves the MeasuredPropTable bound to key, or nil if absent.
func LookupMeasuredProp(key string) *MeasuredPropTable {
	k := strings.TrimSpace(key)
	if k == "" {
		return nil
	}
	measuredPropMu.RLock()
	tbl := measuredPropReg[k]
	measuredPropMu.RUnlock()
	return tbl
}

// UnregisterMeasuredProp removes any measured table bound to key (reverting to BEMT).
func UnregisterMeasuredProp(key string) {
	RegisterMeasuredProp(key, nil)
}

// ListMeasuredProps returns sorted keys of all currently registered measured tables.
func ListMeasuredProps() []string {
	measuredPropMu.RLock()
	keys := make([]string, 0, len(measuredPropReg))
	for k := range measuredPropReg {
		keys = append(keys, k)
	}
	measuredPropMu.RUnlock()
	sort.Strings(keys)
	return keys
}

package mission

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const maxMotorFileBytes = 4 << 20 // 4 MiB safety cap

// ThrustSample is one point on a rocket motor thrust curve.
type ThrustSample struct {
	TimeS   float64 `json:"time_s"`
	ThrustN float64 `json:"thrust_n"`
	MassKg  float64 `json:"mass_kg,omitempty"` // Optional instantaneous motor mass (kg)
}

// RocketMotor holds a parsed RASP (.eng) or RockSim (.rse) rocket motor definition
// with wet/dry casing mass and time-varying mass depletion.
type RocketMotor struct {
	Name             string         `json:"name"`
	Manufacturer     string         `json:"manufacturer"`
	Format           string         `json:"format"` // "rasp" or "rocksim"
	Delays           string         `json:"delays,omitempty"`
	DiameterM        float64        `json:"diameter_m"`
	LengthM          float64        `json:"length_m"`
	TotalMassKg      float64        `json:"total_mass_kg"` // Wet motor mass (casing + propellant)
	PropMassKg       float64        `json:"prop_mass_kg"`  // Propellant mass
	DryMassKg        float64        `json:"dry_mass_kg"`   // Burnout casing mass (Total - Prop)
	BurnTimeS        float64        `json:"burn_time_s"`
	TotalImpulseNs   float64        `json:"total_impulse_ns"`
	AvgThrustN       float64        `json:"avg_thrust_n"`
	PeakThrustN      float64        `json:"peak_thrust_n"`
	SpecificImpulseS float64        `json:"specific_impulse_s"`
	ImpulseClass     string         `json:"impulse_class"`
	Samples          []ThrustSample `json:"samples"`

	cumImpulse []float64
	hasMass    bool
}

// ParseMotorFile auto-detects RASP (.eng) or RockSim (.rse) by extension or XML header.
func ParseMotorFile(filename string, data []byte) (*RocketMotor, error) {
	if len(data) == 0 {
		return nil, errors.New("mission: empty motor file")
	}
	if len(data) > maxMotorFileBytes {
		return nil, fmt.Errorf("mission: motor file exceeds %d byte limit", maxMotorFileBytes)
	}
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(filename)))
	trimmed := bytes.TrimSpace(data)
	if ext == ".rse" || ext == ".xml" || bytes.HasPrefix(trimmed, []byte("<")) {
		return ParseRockSimBytes(data)
	}
	return ParseRASPBytes(data)
}

// ParseRASP parses a RASP (.eng) rocket motor thrust curve from r.
func ParseRASP(r io.Reader) (*RocketMotor, error) {
	if r == nil {
		return nil, errors.New("mission: nil reader")
	}
	data, err := io.ReadAll(io.LimitReader(r, maxMotorFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("mission: read rasp motor: %w", err)
	}
	if len(data) > maxMotorFileBytes {
		return nil, fmt.Errorf("mission: rasp motor exceeds %d byte limit", maxMotorFileBytes)
	}
	return ParseRASPBytes(data)
}

// ParseRASPBytes parses a RASP (.eng) rocket motor thrust curve from bytes.
func ParseRASPBytes(data []byte) (*RocketMotor, error) {
	if len(data) == 0 {
		return nil, errors.New("mission: empty rasp motor data")
	}
	if len(data) > maxMotorFileBytes {
		return nil, fmt.Errorf("mission: rasp motor exceeds %d byte limit", maxMotorFileBytes)
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	var motor *RocketMotor
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		fields := strings.Fields(line)
		if motor == nil {
			if len(fields) < 7 {
				return nil, fmt.Errorf("mission: rasp header line %d: expected >=7 fields, got %d", lineNo, len(fields))
			}
			diaMM, err := parseFiniteFloat(fields[1])
			if err != nil || diaMM <= 0 {
				return nil, fmt.Errorf("mission: rasp header line %d: invalid diameter %q", lineNo, fields[1])
			}
			lenMM, err := parseFiniteFloat(fields[2])
			if err != nil || lenMM <= 0 {
				return nil, fmt.Errorf("mission: rasp header line %d: invalid length %q", lineNo, fields[2])
			}
			propKg, err := parseFiniteFloat(fields[4])
			if err != nil || propKg <= 0 {
				return nil, fmt.Errorf("mission: rasp header line %d: invalid propellant mass %q", lineNo, fields[4])
			}
			totKg, err := parseFiniteFloat(fields[5])
			if err != nil || totKg < propKg {
				return nil, fmt.Errorf("mission: rasp header line %d: invalid total mass %q", lineNo, fields[5])
			}
			motor = &RocketMotor{
				Name:         fields[0],
				Manufacturer: strings.Join(fields[6:], " "),
				Format:       "rasp",
				Delays:       fields[3],
				DiameterM:    diaMM * 1e-3,
				LengthM:      lenMM * 1e-3,
				TotalMassKg:  totKg,
				PropMassKg:   propKg,
				DryMassKg:    totKg - propKg,
			}
			continue
		}
		// Data line: <time_s> <thrust_N>
		if len(fields) < 2 {
			continue
		}
		tVal, err1 := parseFiniteFloat(fields[0])
		fVal, err2 := parseFiniteFloat(fields[1])
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("mission: rasp data line %d: invalid sample %q", lineNo, line)
		}
		if tVal < 0 || fVal < 0 {
			return nil, fmt.Errorf("mission: rasp data line %d: negative time or thrust", lineNo)
		}
		motor.Samples = append(motor.Samples, ThrustSample{TimeS: tVal, ThrustN: fVal})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("mission: scan rasp: %w", err)
	}
	if motor == nil {
		return nil, errors.New("mission: rasp file missing header")
	}
	if err := motor.finalize(); err != nil {
		return nil, err
	}
	return motor, nil
}

// RockSim XML schema structs.
type rseDatabase struct {
	XMLName    xml.Name  `xml:"engine-database"`
	EngineList rseList   `xml:"engine-list"`
}

type rseList struct {
	Engines []rseEngine `xml:"engine"`
}

type rseEngine struct {
	XMLName xml.Name `xml:"engine"`
	Code    string   `xml:"code,attr"`
	Mfg     string   `xml:"mfg,attr"`
	Delays  string   `xml:"delays,attr"`
	DiaMM   string   `xml:"dia,attr"`
	LenMM   string   `xml:"len,attr"`
	InitWtG string   `xml:"initWt,attr"`
	PropWtG string   `xml:"propWt,attr"`
	Data    rseData  `xml:"data"`
}

type rseData struct {
	Points []rsePoint `xml:"eng-data"`
}

type rsePoint struct {
	T string `xml:"t,attr"`
	F string `xml:"f,attr"`
	M string `xml:"m,attr"`
}

// ParseRockSim parses a RockSim (.rse) XML rocket motor file from r.
func ParseRockSim(r io.Reader) (*RocketMotor, error) {
	if r == nil {
		return nil, errors.New("mission: nil reader")
	}
	data, err := io.ReadAll(io.LimitReader(r, maxMotorFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("mission: read rocksim motor: %w", err)
	}
	if len(data) > maxMotorFileBytes {
		return nil, fmt.Errorf("mission: rocksim motor exceeds %d byte limit", maxMotorFileBytes)
	}
	return ParseRockSimBytes(data)
}

// ParseRockSimBytes parses a RockSim (.rse) XML rocket motor file from bytes.
func ParseRockSimBytes(data []byte) (*RocketMotor, error) {
	if len(data) == 0 {
		return nil, errors.New("mission: empty rocksim motor data")
	}
	if len(data) > maxMotorFileBytes {
		return nil, fmt.Errorf("mission: rocksim motor exceeds %d byte limit", maxMotorFileBytes)
	}
	if bytes.Contains(bytes.ToUpper(data), []byte("<!DOCTYPE")) || bytes.Contains(bytes.ToUpper(data), []byte("<!ENTITY")) {
		return nil, errors.New("mission: xml DOCTYPE/ENTITY declarations are rejected")
	}
	var eng rseEngine
	var db rseDatabase
	if err := xml.Unmarshal(data, &db); err == nil && len(db.EngineList.Engines) > 0 {
		eng = db.EngineList.Engines[0]
	} else if err2 := xml.Unmarshal(data, &eng); err2 != nil || strings.TrimSpace(eng.Code) == "" {
		return nil, fmt.Errorf("mission: parse rocksim xml: %w", err2)
	}
	if strings.TrimSpace(eng.Code) == "" {
		return nil, errors.New("mission: rocksim engine missing code attribute")
	}
	diaMM, err := parseFiniteFloat(eng.DiaMM)
	if err != nil || diaMM <= 0 {
		return nil, fmt.Errorf("mission: rocksim invalid dia %q", eng.DiaMM)
	}
	lenMM, err := parseFiniteFloat(eng.LenMM)
	if err != nil || lenMM <= 0 {
		return nil, fmt.Errorf("mission: rocksim invalid len %q", eng.LenMM)
	}
	initWtG, err := parseFiniteFloat(eng.InitWtG)
	if err != nil || initWtG <= 0 {
		return nil, fmt.Errorf("mission: rocksim invalid initWt %q", eng.InitWtG)
	}
	propWtG, err := parseFiniteFloat(eng.PropWtG)
	if err != nil || propWtG <= 0 || propWtG > initWtG {
		return nil, fmt.Errorf("mission: rocksim invalid propWt %q", eng.PropWtG)
	}

	motor := &RocketMotor{
		Name:         strings.TrimSpace(eng.Code),
		Manufacturer: strings.TrimSpace(eng.Mfg),
		Format:       "rocksim",
		Delays:       strings.TrimSpace(eng.Delays),
		DiameterM:    diaMM * 1e-3,
		LengthM:      lenMM * 1e-3,
		TotalMassKg:  initWtG * 1e-3,
		PropMassKg:   propWtG * 1e-3,
		DryMassKg:    (initWtG - propWtG) * 1e-3,
		Samples:      make([]ThrustSample, 0, len(eng.Data.Points)),
	}
	massCount := 0
	for i, pt := range eng.Data.Points {
		tVal, err1 := parseFiniteFloat(pt.T)
		fVal, err2 := parseFiniteFloat(pt.F)
		if err1 != nil || err2 != nil || tVal < 0 || fVal < 0 {
			return nil, fmt.Errorf("mission: rocksim eng-data[%d]: invalid t=%q f=%q", i, pt.T, pt.F)
		}
		sample := ThrustSample{TimeS: tVal, ThrustN: fVal}
		if strings.TrimSpace(pt.M) != "" {
			mG, errM := parseFiniteFloat(pt.M)
			if errM != nil || mG < 0 {
				return nil, fmt.Errorf("mission: rocksim eng-data[%d]: invalid m=%q", i, pt.M)
			}
			// RockSim m attribute is propellant remaining in grams; add dry casing mass.
			sample.MassKg = motor.DryMassKg + mG*1e-3
			massCount++
		}
		motor.Samples = append(motor.Samples, sample)
	}
	motor.hasMass = massCount > 0 && massCount == len(motor.Samples)
	if err := motor.finalize(); err != nil {
		return nil, err
	}
	return motor, nil
}

// finalize sorts samples, prepends t=0 if absent, computes total impulse,
// cumulative impulse table, Isp, and NAR/TRA impulse class.
func (m *RocketMotor) finalize() error {
	if len(m.Samples) < 2 {
		return errors.New("mission: motor must contain at least 2 thrust samples")
	}
	sort.SliceStable(m.Samples, func(i, j int) bool {
		return m.Samples[i].TimeS < m.Samples[j].TimeS
	})
	if m.Samples[0].TimeS > 0 {
		first := ThrustSample{TimeS: 0, ThrustN: 0}
		if m.hasMass {
			first.MassKg = m.TotalMassKg
		}
		m.Samples = append([]ThrustSample{first}, m.Samples...)
	}

	m.cumImpulse = make([]float64, len(m.Samples))
	var totImp, peakF float64
	for i, s := range m.Samples {
		if s.ThrustN > peakF {
			peakF = s.ThrustN
		}
		if i > 0 {
			dt := s.TimeS - m.Samples[i-1].TimeS
			if dt > 0 {
				totImp += 0.5 * (m.Samples[i-1].ThrustN + s.ThrustN) * dt
			}
		}
		m.cumImpulse[i] = totImp
	}
	burnTime := m.Samples[len(m.Samples)-1].TimeS
	if burnTime <= 0 || totImp <= 0 {
		return errors.New("mission: motor has zero burn time or zero total impulse")
	}
	m.BurnTimeS = burnTime
	m.TotalImpulseNs = totImp
	m.PeakThrustN = peakF
	m.AvgThrustN = totImp / burnTime
	if m.PropMassKg > 0 {
		m.SpecificImpulseS = totImp / (m.PropMassKg * 9.80665)
	}
	m.ImpulseClass = impulseClassLetter(totImp)
	if !m.hasMass {
		for i := range m.Samples {
			frac := m.cumImpulse[i] / totImp
			m.Samples[i].MassKg = m.TotalMassKg - m.PropMassKg*frac
		}
	}
	return nil
}

// ThrustAt returns linearly interpolated motor thrust [N] at time t [s].
func (m *RocketMotor) ThrustAt(t float64) float64 {
	if m == nil || len(m.Samples) == 0 || math.IsNaN(t) || math.IsInf(t, 0) || t < 0 || t > m.BurnTimeS {
		return 0
	}
	idx := sort.Search(len(m.Samples), func(i int) bool {
		return m.Samples[i].TimeS >= t
	})
	if idx == 0 {
		return m.Samples[0].ThrustN
	}
	if idx >= len(m.Samples) {
		return m.Samples[len(m.Samples)-1].ThrustN
	}
	s0, s1 := m.Samples[idx-1], m.Samples[idx]
	dt := s1.TimeS - s0.TimeS
	if dt <= 1e-12 {
		return s1.ThrustN
	}
	u := (t - s0.TimeS) / dt
	return s0.ThrustN + u*(s1.ThrustN-s0.ThrustN)
}

// MassAt returns instantaneous motor mass (dry casing + remaining propellant) [kg] at time t [s].
func (m *RocketMotor) MassAt(t float64) float64 {
	if m == nil {
		return 0
	}
	if math.IsNaN(t) || math.IsInf(t, 0) || t <= 0 {
		return m.TotalMassKg
	}
	if t >= m.BurnTimeS || len(m.Samples) == 0 {
		return m.DryMassKg
	}
	idx := sort.Search(len(m.Samples), func(i int) bool {
		return m.Samples[i].TimeS >= t
	})
	if idx == 0 {
		return m.TotalMassKg
	}
	if idx >= len(m.Samples) {
		return m.DryMassKg
	}
	s0, s1 := m.Samples[idx-1], m.Samples[idx]
	dt := s1.TimeS - s0.TimeS
	if dt <= 1e-12 {
		return s1.MassKg
	}
	u := (t - s0.TimeS) / dt
	if m.hasMass {
		return math.Max(m.DryMassKg, math.Min(m.TotalMassKg, s0.MassKg+u*(s1.MassKg-s0.MassKg)))
	}
	// Exact quadratic cumulative impulse interpolation within segment.
	fT := s0.ThrustN + u*(s1.ThrustN-s0.ThrustN)
	impSeg := 0.5 * (s0.ThrustN + fT) * (t - s0.TimeS)
	imp := m.cumImpulse[idx-1] + impSeg
	frac := math.Max(0, math.Min(1, imp/math.Max(m.TotalImpulseNs, 1e-9)))
	return m.TotalMassKg - m.PropMassKg*frac
}

// BurnFractionAt returns propellant burn fraction in [0, 1] at time t [s].
func (m *RocketMotor) BurnFractionAt(t float64) float64 {
	if m == nil || m.PropMassKg <= 0 {
		return 1.0
	}
	rem := m.MassAt(t) - m.DryMassKg
	return math.Max(0, math.Min(1, 1.0-rem/m.PropMassKg))
}

// FormatRASP serializes a RocketMotor to standard RASP (.eng) text.
func FormatRASP(m *RocketMotor) (string, error) {
	if m == nil || len(m.Samples) < 2 {
		return "", errors.New("mission: invalid motor for RASP export")
	}
	delays := m.Delays
	if delays == "" {
		delays = "P"
	}
	mfg := m.Manufacturer
	if mfg == "" {
		mfg = "Generic"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "; %s %s\n", mfg, m.Name)
	fmt.Fprintf(&sb, "%s %.1f %.1f %s %.4f %.4f %s\n",
		m.Name, m.DiameterM*1e3, m.LengthM*1e3, delays, m.PropMassKg, m.TotalMassKg, mfg)
	for _, s := range m.Samples {
		fmt.Fprintf(&sb, "  %.4f %.3f\n", s.TimeS, s.ThrustN)
	}
	return sb.String(), nil
}

// FormatRockSim serializes a RocketMotor to standard RockSim (.rse) XML.
func FormatRockSim(m *RocketMotor) (string, error) {
	if m == nil || len(m.Samples) < 2 {
		return "", errors.New("mission: invalid motor for RockSim export")
	}
	delays := m.Delays
	if delays == "" {
		delays = "P"
	}
	pts := make([]rsePoint, len(m.Samples))
	for i, s := range m.Samples {
		propRemG := math.Max(0, (s.MassKg-m.DryMassKg)*1e3)
		pts[i] = rsePoint{
			T: fmt.Sprintf("%.4f", s.TimeS),
			F: fmt.Sprintf("%.3f", s.ThrustN),
			M: fmt.Sprintf("%.2f", propRemG),
		}
	}
	db := rseDatabase{
		EngineList: rseList{
			Engines: []rseEngine{{
				Code:    m.Name,
				Mfg:     m.Manufacturer,
				Delays:  delays,
				DiaMM:   fmt.Sprintf("%.1f", m.DiameterM*1e3),
				LenMM:   fmt.Sprintf("%.1f", m.LengthM*1e3),
				InitWtG: fmt.Sprintf("%.2f", m.TotalMassKg*1e3),
				PropWtG: fmt.Sprintf("%.2f", m.PropMassKg*1e3),
				Data:    rseData{Points: pts},
			}},
		},
	}
	raw, err := xml.MarshalIndent(db, "", "  ")
	if err != nil {
		return "", fmt.Errorf("mission: marshal rocksim xml: %w", err)
	}
	return xml.Header + string(raw) + "\n", nil
}

// DefaultSampleMotor returns a realistic K-class solid sounding rocket motor
// (54 mm x 410 mm, 1.52 kg wet / 0.85 kg propellant, ~1750 Ns) for default previews.
func DefaultSampleMotor() *RocketMotor {
	const sampleRASP = `; Sample K550-class high-power sounding rocket motor
K550W 54.0 410.0 P 0.850 1.520 AeroTech
  0.000 0.0
  0.040 620.0
  0.150 740.0
  0.500 680.0
  1.200 610.0
  2.100 540.0
  2.800 410.0
  3.100 160.0
  3.300 0.0
`
	m, _ := ParseRASPBytes([]byte(sampleRASP))
	return m
}

func parseFiniteFloat(s string) (float64, error) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, errors.New("non-finite float")
	}
	return v, nil
}

func impulseClassLetter(impNs float64) string {
	type band struct {
		maxNs float64
		code  string
	}
	bands := []band{
		{2.5, "A"}, {5, "B"}, {10, "C"}, {20, "D"}, {40, "E"},
		{80, "F"}, {160, "G"}, {320, "H"}, {640, "I"}, {1280, "J"},
		{2560, "K"}, {5120, "L"}, {10240, "M"}, {20480, "N"}, {40960, "O"},
	}
	for _, b := range bands {
		if impNs <= b.maxNs {
			return b.code
		}
	}
	return "P+"
}

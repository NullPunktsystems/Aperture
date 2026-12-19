package l1

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

// MaxPolarFileBytes bounds imported XFOIL/XFLR5 polar files to prevent memory DoS.
const MaxPolarFileBytes = 8 << 20 // 8 MiB

// XFOILPolarType identifies the Reynolds-number constraint of an XFOIL/XFLR5 polar.
type XFOILPolarType int

const (
	// XFOILPolarType1 is a standard fixed-Re, fixed-Mach polar.
	XFOILPolarType1 XFOILPolarType = 1
	// XFOILPolarType2 is a fixed-lift polar where Re * sqrt(Cl) = const.
	XFOILPolarType2 XFOILPolarType = 2
)

// XFOILPolarPoint is a single row parsed from an XFOIL or XFLR5 .polar file.
type XFOILPolarPoint struct {
	AlphaDeg float64
	AlphaRad float64
	Cl       float64
	Cd       float64
	CDp      float64
	Cm       float64
	TopXtr   float64
	BotXtr   float64
}

// XFOILPolar holds one parsed XFOIL or XFLR5 polar curve at a nominal Reynolds number.
type XFOILPolar struct {
	AirfoilName string
	Type        XFOILPolarType
	Mach        float64
	Re          float64 // Fixed Re (Type 1) or Re*sqrt(Cl) constant (Type 2)
	NCrit       float64
	XtrTop      float64
	XtrBot      float64
	Points      []XFOILPolarPoint
}

// XFOILPolarSample is an interpolated 2D aerodynamic query from a polar or multi-Re set.
type XFOILPolarSample struct {
	Cl        float64
	DClDAlpha float64 // [1/rad]
	Cd        float64
	CDp       float64
	Cm        float64
	TopXtr    float64
	BotXtr    float64
	Clamped   bool
}

// MultiRePolarSet holds one or more XFOIL/XFLR5 polars sorted by ascending Re
// and provides bilinear (alpha, ln(Re)) interpolation with safe boundary clamping.
type MultiRePolarSet struct {
	AirfoilName string
	polars      []XFOILPolar
}

// LoadXFOILPolarFile reads and parses one or more XFOIL/XFLR5 polars from path.
func LoadXFOILPolarFile(path string) (*MultiRePolarSet, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("l1: open polar file: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("l1: stat polar file: %w", err)
	}
	if info.Size() > MaxPolarFileBytes {
		return nil, fmt.Errorf("l1: polar file exceeds %d bytes", MaxPolarFileBytes)
	}
	return ParseXFOILPolarSet(io.LimitReader(f, MaxPolarFileBytes))
}

// ParseXFOILPolar parses a single XFOIL or XFLR5 .polar stream.
func ParseXFOILPolar(r io.Reader) (*XFOILPolar, error) {
	set, err := ParseXFOILPolarSet(r)
	if err != nil {
		return nil, err
	}
	if len(set.polars) == 0 {
		return nil, errors.New("l1: no valid polar data found")
	}
	p := set.polars[0]
	return &p, nil
}

// ParseXFOILPolarSet parses one or more concatenated XFOIL/XFLR5 .polar blocks.
func ParseXFOILPolarSet(r io.Reader) (*MultiRePolarSet, error) {
	if r == nil {
		return nil, errors.New("l1: nil polar reader")
	}
	scanner := bufio.NewScanner(io.LimitReader(r, MaxPolarFileBytes))
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 512*1024)

	set := &MultiRePolarSet{}
	cur := newEmptyXFOILPolar()
	inTable := false
	colIdx := defaultPolarColumns()

	flushCurrent := func() {
		if len(cur.Points) == 0 {
			return
		}
		finalizeXFOILPolar(&cur)
		_ = set.AddPolar(cur)
		cur = newEmptyXFOILPolar()
		inTable = false
		colIdx = defaultPolarColumns()
	}

	for scanner.Scan() {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		// Skip comment lines.
		if strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "!") || strings.HasPrefix(raw, "//") {
			continue
		}
		// Detect start of a new concatenated polar block.
		lower := strings.ToLower(raw)
		if inTable && (strings.Contains(lower, "calculated polar for:") || strings.HasPrefix(lower, "xfoil") || strings.HasPrefix(lower, "xflr5")) {
			flushCurrent()
		}

		// Separator line (e.g. "------ -------- ---------").
		if isDashSeparator(raw) {
			inTable = true
			continue
		}

		// Header metadata lines.
		if parsePolarHeaderLine(raw, lower, &cur) {
			continue
		}

		// Column header line (e.g. "alpha CL CD CDp CM Top_Xtr Bot_Xtr").
		if parsedCols, ok := parsePolarColumnHeader(lower); ok {
			colIdx = parsedCols
			inTable = true
			continue
		}

		// Try to parse a numeric data row.
		if pt, ok := parsePolarDataRow(raw, colIdx); ok {
			inTable = true
			cur.Points = append(cur.Points, pt)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("l1: read polar stream: %w", err)
	}
	flushCurrent()

	if len(set.polars) == 0 {
		return nil, errors.New("l1: no valid XFOIL/XFLR5 polar points parsed")
	}
	return set, nil
}

type polarColumns struct {
	alpha  int
	cl     int
	cd     int
	cdp    int
	cm     int
	topXtr int
	botXtr int
}

func defaultPolarColumns() polarColumns {
	return polarColumns{
		alpha:  0,
		cl:     1,
		cd:     2,
		cdp:    3,
		cm:     4,
		topXtr: 5,
		botXtr: 6,
	}
}

func newEmptyXFOILPolar() XFOILPolar {
	return XFOILPolar{
		Type:   XFOILPolarType1,
		NCrit:  9.0,
		XtrTop: 1.0,
		XtrBot: 1.0,
	}
}

func isDashSeparator(s string) bool {
	dashes := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '-' || c == '=' {
			dashes++
		} else if c != ' ' && c != '\t' {
			return false
		}
	}
	return dashes >= 4
}

func parsePolarHeaderLine(raw, lower string, p *XFOILPolar) bool {
	if idx := strings.Index(lower, "calculated polar for:"); idx >= 0 {
		name := strings.TrimSpace(raw[idx+len("calculated polar for:"):])
		if name != "" {
			p.AirfoilName = name
		}
		return true
	}
	if strings.Contains(lower, "reynolds number") || strings.Contains(lower, "re.sqrt(cl)") || strings.Contains(lower, "type 2") || strings.Contains(lower, "type 1") {
		fields := strings.Fields(raw)
		if len(fields) >= 1 && fields[0] == "2" {
			p.Type = XFOILPolarType2
		} else if strings.Contains(lower, "sqrt(cl)") || strings.Contains(lower, "type 2") || strings.Contains(lower, "fixed lift") {
			p.Type = XFOILPolarType2
		} else if len(fields) >= 1 && fields[0] == "1" {
			p.Type = XFOILPolarType1
		}
		return true
	}
	if strings.Contains(lower, "xtrf") {
		nums := extractFloatsAfterEquals(raw)
		if len(nums) >= 1 && isFiniteF(nums[0]) {
			p.XtrTop = nums[0]
		}
		if len(nums) >= 2 && isFiniteF(nums[1]) {
			p.XtrBot = nums[1]
		}
		return true
	}
	if strings.Contains(lower, "mach") && strings.Contains(lower, "re") {
		if v, ok := extractKeyFloat(raw, "mach"); ok && isFiniteF(v) && v >= 0 && v < 1.0 {
			p.Mach = v
		}
		if v, ok := extractReynolds(raw); ok && isFiniteF(v) && v > 0 {
			p.Re = v
		}
		if v, ok := extractKeyFloat(raw, "ncrit"); ok && isFiniteF(v) && v > 0 {
			p.NCrit = v
		}
		return true
	}
	if strings.Contains(lower, "re =") || strings.Contains(lower, "re=") {
		if v, ok := extractReynolds(raw); ok && isFiniteF(v) && v > 0 {
			p.Re = v
			return true
		}
	}
	return false
}

// extractReynolds handles XFOIL spaced scientific notation ("Re = 0.100 e 6"),
// standard scientific ("Re = 1.5e5"), and plain integers ("Re = 250000").
func extractReynolds(line string) (float64, bool) {
	lower := strings.ToLower(line)
	idx := strings.Index(lower, "re")
	for idx >= 0 {
		// Ensure "re" is a standalone token (not part of "pressure" etc.).
		prevOK := idx == 0 || !isASCIIAlpha(lower[idx-1])
		rest := strings.TrimSpace(line[idx+2:])
		if prevOK && (strings.HasPrefix(rest, "=") || strings.HasPrefix(strings.ToLower(rest), "*sqrt")) {
			eq := strings.IndexByte(rest, '=')
			if eq < 0 {
				return 0, false
			}
			afterEq := strings.TrimSpace(rest[eq+1:])
			fields := strings.Fields(afterEq)
			if len(fields) == 0 {
				return 0, false
			}
			mantStr := strings.ReplaceAll(fields[0], ",", "")
			mant, err := strconv.ParseFloat(mantStr, 64)
			if err != nil || !isFiniteF(mant) || mant <= 0 {
				return 0, false
			}
			// Check for spaced scientific notation: "0.100 e 6" or "0.100 e6".
			if len(fields) >= 2 {
				f1 := strings.ToLower(fields[1])
				if f1 == "e" && len(fields) >= 3 {
					if exp, err := strconv.ParseFloat(fields[2], 64); err == nil && isFiniteF(exp) && math.Abs(exp) <= 12 {
						return mant * math.Pow(10, exp), true
					}
				} else if strings.HasPrefix(f1, "e") && len(f1) > 1 {
					if exp, err := strconv.ParseFloat(f1[1:], 64); err == nil && isFiniteF(exp) && math.Abs(exp) <= 12 {
						return mant * math.Pow(10, exp), true
					}
				}
			}
			return mant, true
		}
		next := strings.Index(lower[idx+2:], "re")
		if next < 0 {
			break
		}
		idx = idx + 2 + next
	}
	return 0, false
}

func extractKeyFloat(line, key string) (float64, bool) {
	lower := strings.ToLower(line)
	idx := strings.Index(lower, key)
	if idx < 0 {
		return 0, false
	}
	rest := line[idx+len(key):]
	eq := strings.IndexByte(rest, '=')
	if eq < 0 {
		return 0, false
	}
	fields := strings.Fields(rest[eq+1:])
	if len(fields) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(fields[0], ",", ""), 64)
	if err != nil || !isFiniteF(v) {
		return 0, false
	}
	return v, true
}

func extractFloatsAfterEquals(line string) []float64 {
	eq := strings.IndexByte(line, '=')
	if eq < 0 {
		return nil
	}
	fields := strings.Fields(line[eq+1:])
	out := make([]float64, 0, 2)
	for _, f := range fields {
		f = strings.Trim(f, "(),;")
		if v, err := strconv.ParseFloat(f, 64); err == nil && isFiniteF(v) {
			out = append(out, v)
		}
	}
	return out
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func parsePolarColumnHeader(lower string) (polarColumns, bool) {
	if !strings.Contains(lower, "alpha") || !strings.Contains(lower, "cl") || !strings.Contains(lower, "cd") {
		return polarColumns{}, false
	}
	// Normalize XFLR5 "Top Xtr" / "Bot Xtr" into single tokens before splitting.
	norm := strings.ReplaceAll(lower, "top xtr", "top_xtr")
	norm = strings.ReplaceAll(norm, "bot xtr", "bot_xtr")
	norm = strings.ReplaceAll(norm, "top itr", "top_itr")
	norm = strings.ReplaceAll(norm, "bot itr", "bot_itr")
	fields := strings.Fields(norm)
	cols := polarColumns{
		alpha:  -1,
		cl:     -1,
		cd:     -1,
		cdp:    -1,
		cm:     -1,
		topXtr: -1,
		botXtr: -1,
	}
	for i, tok := range fields {
		switch tok {
		case "alpha":
			cols.alpha = i
		case "cl":
			cols.cl = i
		case "cd":
			cols.cd = i
		case "cdp":
			cols.cdp = i
		case "cm":
			cols.cm = i
		case "top_xtr":
			cols.topXtr = i
		case "bot_xtr":
			cols.botXtr = i
		}
	}
	if cols.alpha < 0 || cols.cl < 0 || cols.cd < 0 {
		return polarColumns{}, false
	}
	return cols, true
}

func parsePolarDataRow(raw string, cols polarColumns) (XFOILPolarPoint, bool) {
	fields := strings.Fields(raw)
	minCols := cols.alpha
	if cols.cl > minCols {
		minCols = cols.cl
	}
	if cols.cd > minCols {
		minCols = cols.cd
	}
	if len(fields) <= minCols {
		return XFOILPolarPoint{}, false
	}
	parseAt := func(idx int, def float64) (float64, bool) {
		if idx < 0 || idx >= len(fields) {
			return def, false
		}
		v, err := strconv.ParseFloat(fields[idx], 64)
		if err != nil || !isFiniteF(v) {
			return def, false
		}
		return v, true
	}
	alphaDeg, okA := parseAt(cols.alpha, 0)
	cl, okL := parseAt(cols.cl, 0)
	cd, okD := parseAt(cols.cd, 0)
	if !okA || !okL || !okD {
		return XFOILPolarPoint{}, false
	}
	// Reject physically nonsensical rows (e.g. non-polar tables or corrupted lines).
	if alphaDeg < -180 || alphaDeg > 180 || math.Abs(cl) > 10 || cd < 0 || cd > 10 {
		return XFOILPolarPoint{}, false
	}
	cdp, _ := parseAt(cols.cdp, 0)
	cm, _ := parseAt(cols.cm, 0)
	topXtr, okTop := parseAt(cols.topXtr, 1.0)
	if !okTop {
		topXtr = 1.0
	}
	botXtr, okBot := parseAt(cols.botXtr, 1.0)
	if !okBot {
		botXtr = 1.0
	}
	return XFOILPolarPoint{
		AlphaDeg: alphaDeg,
		AlphaRad: alphaDeg * math.Pi / 180.0,
		Cl:       cl,
		Cd:       math.Max(0.0005, cd),
		CDp:      math.Max(0, cdp),
		Cm:       cm,
		TopXtr:   clamp01(topXtr),
		BotXtr:   clamp01(botXtr),
	}, true
}

func finalizeXFOILPolar(p *XFOILPolar) {
	if p.Re <= 0 || !isFiniteF(p.Re) {
		p.Re = 1.0e6
	}
	// Sort by ascending alpha and deduplicate near-identical angles (keeping latest).
	sort.SliceStable(p.Points, func(i, j int) bool {
		return p.Points[i].AlphaDeg < p.Points[j].AlphaDeg
	})
	dedup := p.Points[:0]
	for _, pt := range p.Points {
		if len(dedup) > 0 && math.Abs(pt.AlphaDeg-dedup[len(dedup)-1].AlphaDeg) < 1e-4 {
			dedup[len(dedup)-1] = pt
			continue
		}
		dedup = append(dedup, pt)
	}
	p.Points = dedup
}

// AddPolar merges a parsed polar into the multi-Re set, replacing any existing
// polar with the same Type and matching Re (within 0.5%).
func (s *MultiRePolarSet) AddPolar(p XFOILPolar) error {
	if s == nil {
		return errors.New("l1: nil MultiRePolarSet")
	}
	if len(p.Points) == 0 {
		return errors.New("l1: cannot add empty polar")
	}
	finalizeXFOILPolar(&p)
	if s.AirfoilName == "" && p.AirfoilName != "" {
		s.AirfoilName = p.AirfoilName
	}
	replaced := false
	for i := range s.polars {
		if s.polars[i].Type == p.Type && math.Abs(s.polars[i].Re-p.Re) <= 0.005*math.Max(1.0, p.Re) {
			s.polars[i] = p
			replaced = true
			break
		}
	}
	if !replaced {
		s.polars = append(s.polars, p)
	}
	sort.Slice(s.polars, func(i, j int) bool {
		return s.polars[i].Re < s.polars[j].Re
	})
	return nil
}

// Merge combines all polars from other into s.
func (s *MultiRePolarSet) Merge(other *MultiRePolarSet) {
	if s == nil || other == nil {
		return
	}
	for _, p := range other.polars {
		_ = s.AddPolar(p)
	}
}

// Polars returns a copy of the sorted polars in the set.
func (s *MultiRePolarSet) Polars() []XFOILPolar {
	if s == nil {
		return nil
	}
	out := make([]XFOILPolar, len(s.polars))
	copy(out, s.polars)
	return out
}

// Len returns the number of distinct Reynolds-number polars in the set.
func (s *MultiRePolarSet) Len() int {
	if s == nil {
		return 0
	}
	return len(s.polars)
}

// ReRange returns the minimum and maximum nominal Reynolds numbers in the set.
func (s *MultiRePolarSet) ReRange() (minRe, maxRe float64) {
	if s == nil || len(s.polars) == 0 {
		return 0, 0
	}
	return s.polars[0].Re, s.polars[len(s.polars)-1].Re
}

// AlphaRangeDeg returns the overlapping/envelope alpha range [deg] across the set.
func (s *MultiRePolarSet) AlphaRangeDeg() (minDeg, maxDeg float64) {
	if s == nil || len(s.polars) == 0 {
		return 0, 0
	}
	minDeg = math.Inf(1)
	maxDeg = math.Inf(-1)
	for _, p := range s.polars {
		if len(p.Points) == 0 {
			continue
		}
		if p.Points[0].AlphaDeg < minDeg {
			minDeg = p.Points[0].AlphaDeg
		}
		if p.Points[len(p.Points)-1].AlphaDeg > maxDeg {
			maxDeg = p.Points[len(p.Points)-1].AlphaDeg
		}
	}
	if !isFiniteF(minDeg) || !isFiniteF(maxDeg) {
		return 0, 0
	}
	return minDeg, maxDeg
}

// Eval evaluates a single XFOILPolar at alphaRad [rad] using linear interpolation
// with safe boundary clamping.
func (p *XFOILPolar) Eval(alphaRad float64) XFOILPolarSample {
	if p == nil || len(p.Points) == 0 {
		return XFOILPolarSample{Cd: 0.01}
	}
	if !isFiniteF(alphaRad) {
		alphaRad = 0
	}
	pts := p.Points
	n := len(pts)
	if n == 1 {
		pt := pts[0]
		return XFOILPolarSample{
			Cl:      pt.Cl,
			Cd:      pt.Cd,
			CDp:     pt.CDp,
			Cm:      pt.Cm,
			TopXtr:  pt.TopXtr,
			BotXtr:  pt.BotXtr,
			Clamped: true,
		}
	}
	if alphaRad <= pts[0].AlphaRad {
		da := math.Max(1e-6, pts[1].AlphaRad-pts[0].AlphaRad)
		pt := pts[0]
		return XFOILPolarSample{
			Cl:        pt.Cl,
			DClDAlpha: (pts[1].Cl - pts[0].Cl) / da,
			Cd:        pt.Cd,
			CDp:       pt.CDp,
			Cm:        pt.Cm,
			TopXtr:    pt.TopXtr,
			BotXtr:    pt.BotXtr,
			Clamped:   alphaRad < pts[0].AlphaRad,
		}
	}
	if alphaRad >= pts[n-1].AlphaRad {
		da := math.Max(1e-6, pts[n-1].AlphaRad-pts[n-2].AlphaRad)
		pt := pts[n-1]
		return XFOILPolarSample{
			Cl:        pt.Cl,
			DClDAlpha: (pts[n-1].Cl - pts[n-2].Cl) / da,
			Cd:        pt.Cd,
			CDp:       pt.CDp,
			Cm:        pt.Cm,
			TopXtr:    pt.TopXtr,
			BotXtr:    pt.BotXtr,
			Clamped:   alphaRad > pts[n-1].AlphaRad,
		}
	}

	hi := sort.Search(n, func(i int) bool { return pts[i].AlphaRad >= alphaRad })
	if hi <= 0 {
		hi = 1
	}
	lo := hi - 1
	a0, a1 := pts[lo].AlphaRad, pts[hi].AlphaRad
	da := math.Max(1e-9, a1-a0)
	t := (alphaRad - a0) / da
	lerp := func(u, v float64) float64 { return u + t*(v-u) }

	return XFOILPolarSample{
		Cl:        lerp(pts[lo].Cl, pts[hi].Cl),
		DClDAlpha: (pts[hi].Cl - pts[lo].Cl) / da,
		Cd:        math.Max(0.0005, lerp(pts[lo].Cd, pts[hi].Cd)),
		CDp:       math.Max(0, lerp(pts[lo].CDp, pts[hi].CDp)),
		Cm:        lerp(pts[lo].Cm, pts[hi].Cm),
		TopXtr:    clamp01(lerp(pts[lo].TopXtr, pts[hi].TopXtr)),
		BotXtr:    clamp01(lerp(pts[lo].BotXtr, pts[hi].BotXtr)),
		Clamped:   false,
	}
}

// Eval performs bilinear (alpha, ln(Re)) interpolation across the multi-Re polar set
// with safe boundary clamping. For Type 2 polars (Re * sqrt(Cl) = const), effective
// Re is mapped consistently at the queried angle of attack.
func (s *MultiRePolarSet) Eval(alphaRad, re float64) XFOILPolarSample {
	if s == nil || len(s.polars) == 0 {
		return XFOILPolarSample{Cd: 0.01}
	}
	if !isFiniteF(alphaRad) {
		alphaRad = 0
	}
	if !isFiniteF(re) || re <= 0 {
		re = s.polars[0].Re
	}
	if len(s.polars) == 1 {
		smp := s.polars[0].Eval(alphaRad)
		return smp
	}

	// Effective Re for each polar at this alpha (identical to Re for Type 1,
	// Re_const / sqrt(max(Cl, 0.05)) for Type 2 fixed-lift polars).
	effRe := func(idx int, smp XFOILPolarSample) float64 {
		p := s.polars[idx]
		if p.Type == XFOILPolarType2 {
			clPos := math.Max(0.05, math.Abs(smp.Cl))
			return p.Re / math.Sqrt(clPos)
		}
		return p.Re
	}

	// Find bracketing polars by effective Re.
	n := len(s.polars)
	samples := make([]XFOILPolarSample, n)
	effRes := make([]float64, n)
	for i := 0; i < n; i++ {
		samples[i] = s.polars[i].Eval(alphaRad)
		effRes[i] = effRe(i, samples[i])
	}

	// Sort indices by effective Re (usually already sorted for Type 1).
	loIdx, hiIdx := 0, n-1
	if re <= effRes[0] {
		smp := samples[0]
		smp.Clamped = true
		return smp
	}
	if re >= effRes[n-1] {
		smp := samples[n-1]
		smp.Clamped = true
		return smp
	}
	for i := 1; i < n; i++ {
		if effRes[i] >= re {
			loIdx = i - 1
			hiIdx = i
			break
		}
	}

	re0, re1 := effRes[loIdx], effRes[hiIdx]
	if re1 <= re0*(1.0+1e-9) {
		return samples[loIdx]
	}
	w := (math.Log(re) - math.Log(re0)) / (math.Log(re1) - math.Log(re0))
	w = clamp01(w)
	s0, s1 := samples[loIdx], samples[hiIdx]
	lerp := func(u, v float64) float64 { return u + w*(v-u) }

	return XFOILPolarSample{
		Cl:        lerp(s0.Cl, s1.Cl),
		DClDAlpha: lerp(s0.DClDAlpha, s1.DClDAlpha),
		Cd:        math.Max(0.0005, lerp(s0.Cd, s1.Cd)),
		CDp:       math.Max(0, lerp(s0.CDp, s1.CDp)),
		Cm:        lerp(s0.Cm, s1.Cm),
		TopXtr:    clamp01(lerp(s0.TopXtr, s1.TopXtr)),
		BotXtr:    clamp01(lerp(s0.BotXtr, s1.BotXtr)),
		Clamped:   s0.Clamped || s1.Clamped,
	}
}

func isFiniteF(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

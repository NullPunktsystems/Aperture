//go:build amd64

package l2

var useAVX2 = hasAVX2FMA()

type horseshoeRowArgs struct {
	px, py, pz float64
	nx, ny, nz float64
	n4         int64
	ax         *float64
	ay         *float64
	az         *float64
	bx         *float64
	by         *float64
	bz         *float64
	r0x        *float64
	r0y        *float64
	r0z        *float64
	rc2        *float64
	rc2r02     *float64
	out        *float64
}

//go:noescape
func hasAVX2FMA() bool

//go:noescape
func horseshoeDotRowAVX2(args *horseshoeRowArgs) int64

//go:noescape
func luRank1UpdateAVX2(a *float64, n, k int64, invDiag float64)

func evalHorseshoeDotRowFast(
	px, py, pz, nx, ny, nz float64,
	p *packedHalfSoA,
	out []float64,
) bool {
	if !useAVX2 || p.n4 == 0 {
		return false
	}
	args := horseshoeRowArgs{
		px:     px,
		py:     py,
		pz:     pz,
		nx:     nx,
		ny:     ny,
		nz:     nz,
		n4:     int64(p.n4),
		ax:     &p.ax[0],
		ay:     &p.ay[0],
		az:     &p.az[0],
		bx:     &p.bx[0],
		by:     &p.by[0],
		bz:     &p.bz[0],
		r0x:    &p.r0x[0],
		r0y:    &p.r0y[0],
		r0z:    &p.r0z[0],
		rc2:    &p.rc2[0],
		rc2r02: &p.rc2r02[0],
		out:    &out[0],
	}
	return horseshoeDotRowAVX2(&args) == 0
}

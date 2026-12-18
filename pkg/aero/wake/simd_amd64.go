//go:build amd64

package wake

var useAVX2 = hasAVX2FMA()

type vatistasSegArgs struct {
	px, py, pz float64
	n4         int64
	ax         *float64
	ay         *float64
	az         *float64
	r0x        *float64
	r0y        *float64
	r0z        *float64
	r02        *float64
	g4pi       *float64
	qRc2       *float64
	rc2r02sq   *float64
	outX       float64
	outY       float64
	outZ       float64
}

//go:noescape
func hasAVX2FMA() bool

//go:noescape
func biotSavartVatistasAVX2(args *vatistasSegArgs)

func evalVatistasSegmentsFast(px, py, pz float64, soa *segSoA) (vx, vy, vz float64) {
	if soa.n4 == 0 {
		return 0, 0, 0
	}
	if useAVX2 {
		args := vatistasSegArgs{
			px:       px,
			py:       py,
			pz:       pz,
			n4:       int64(soa.n4),
			ax:       &soa.ax[0],
			ay:       &soa.ay[0],
			az:       &soa.az[0],
			r0x:      &soa.r0x[0],
			r0y:      &soa.r0y[0],
			r0z:      &soa.r0z[0],
			r02:      &soa.r02[0],
			g4pi:     &soa.g4pi[0],
			qRc2:     &soa.qRc2[0],
			rc2r02sq: &soa.rc2r02sq[0],
		}
		biotSavartVatistasAVX2(&args)
		return args.outX, args.outY, args.outZ
	}
	return evalVatistasSegmentsScalar(px, py, pz, soa)
}

//go:build !amd64

package wake

func evalVatistasSegmentsFast(px, py, pz float64, soa *segSoA) (vx, vy, vz float64) {
	return evalVatistasSegmentsScalar(px, py, pz, soa)
}

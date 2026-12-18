//go:build !unix

package cycles_test

func readCPUTimeSec() float64 {
	return 0
}

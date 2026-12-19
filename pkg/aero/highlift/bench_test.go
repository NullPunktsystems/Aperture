package highlift

import "testing"

var (
	benchHLDeviceSink  DeviceResult
	benchHLSpoilerSink SpoilerResult
)

func BenchmarkHighLiftEvaluateDevice(b *testing.B) {
	wing := DefaultWingConfig()
	dev := DeviceSpec{
		ID:                  "fowler_main",
		Kind:                Fowler,
		EtaIn:               0.12,
		EtaOut:              0.68,
		ChordRatio:          0.28,
		ChordExtensionRatio: 0.22,
		DeflectionDeg:       35.0,
		HingeSweepDeg:       12.0,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := EvaluateDevice(wing, dev)
		if err != nil {
			b.Fatalf("EvaluateDevice: %v", err)
		}
		benchHLDeviceSink = res
	}
}

func BenchmarkHighLiftEvaluateSpoilers(b *testing.B) {
	wing := DefaultWingConfig()
	spoilers := []SpoilerSpec{
		{ID: "sp_in", Kind: GroundLiftDump, EtaIn: 0.15, EtaOut: 0.40, ChordRatio: 0.14, HingeXFrac: 0.65, DeflectionDeg: 45.0},
		{ID: "sp_out", Kind: FlightSpoiler, EtaIn: 0.42, EtaOut: 0.68, ChordRatio: 0.12, HingeXFrac: 0.68, DeflectionDeg: 25.0},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := EvaluateSpoilers(wing, spoilers)
		if err != nil {
			b.Fatalf("EvaluateSpoilers: %v", err)
		}
		benchHLSpoilerSink = res
	}
}

package ftm_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/ftm"
)

func TestIRIG106Ch10RoundTripTMATSAndCampbellFlutter(t *testing.T) {
	t.Parallel()

	// 1. Multi-channel IRIG-106 Ch.10 stream (TMATS + MIL-STD-1553 + ARINC 429) with zero dropped sync words.
	tmatsRaw := "G\\PN:NARA-X1-FT01;G\\TA:APERTURE-FTI;R-1\\ID:REC01;R-1\\DSI-1:CH1_ACCEL;"
	p1, err := ftm.EncodeCh10Packet(ftm.Ch10Packet{
		ChannelID:   0,
		SequenceNum: 0,
		DataType:    ftm.DataTypeTMATS,
		RTC10MHz:    1000000,
		Payload:     []byte(tmatsRaw),
	})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := ftm.EncodeCh10Packet(ftm.Ch10Packet{
		ChannelID:   1,
		SequenceNum: 1,
		DataType:    ftm.DataTypeMIL1553,
		RTC10MHz:    1010000,
		Payload:     []byte{0x12, 0x34, 0x56, 0x78},
	})
	if err != nil {
		t.Fatal(err)
	}
	p3, err := ftm.EncodeCh10Packet(ftm.Ch10Packet{
		ChannelID:   2,
		SequenceNum: 2,
		DataType:    ftm.DataTypeARINC429,
		RTC10MHz:    1020000,
		Payload:     []byte{0xAA, 0xBB, 0xCC, 0xDD},
	})
	if err != nil {
		t.Fatal(err)
	}

	stream := append(append(p1, p2...), p3...)
	pkts, dropped, err := ftm.DecodeCh10Stream(stream)
	if err != nil {
		t.Fatalf("DecodeCh10Stream: %v", err)
	}
	if dropped != 0 || len(pkts) != 3 {
		t.Fatalf("expected 3 packets with 0 dropped sync, got len=%d dropped=%d", len(pkts), dropped)
	}
	meta := ftm.ParseTMATS(string(pkts[0].Payload))
	if meta["G\\PN"] != "NARA-X1-FT01" {
		t.Fatalf("TMATS parse failed: %+v", meta)
	}

	// 2. Roadmap AERO-1401 gate: detect injected 12.5 Hz flutter mode within <0.1 Hz!
	const fs = 200.0
	const n = 512
	samples := make([]float64, n)
	for i := 0; i < n; i++ {
		ts := float64(i) / fs
		// 12.5 Hz wing bending-torsion flutter mode + slight damping + low-amp 31 Hz harmonic
		samples[i] = 2.4*math.Exp(-0.15*ts)*math.Sin(2.0*math.Pi*12.5*ts) + 0.3*math.Sin(2.0*math.Pi*31.0*ts)
	}
	mode, err := ftm.ExtractFlutterMode(samples, fs)
	if err != nil {
		t.Fatalf("ExtractFlutterMode: %v", err)
	}
	if math.Abs(mode.DominantFreqHz-12.5) > 0.1 {
		t.Fatalf("flutter frequency error > 0.1 Hz: got %.4f Hz want 12.5 Hz", mode.DominantFreqHz)
	}
	t.Logf("Extracted Campbell flutter mode: %.4f Hz (zeta=%.4f)", mode.DominantFreqHz, mode.DampingRatio)
}

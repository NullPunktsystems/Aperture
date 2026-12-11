// Package ftm implements Roadmap Phase 14 (AERO-1401): Flight-Test Operations
// Management (FTOM), pure-Go IRIG-106 Chapter 10 binary packet encoding/decoding,
// TMATS metadata parsing, and Campbell spectral flutter-mode frequency/damping
// extraction from flight-test accelerometer streams.
package ftm

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

const (
	// Ch10SyncPattern is the standard IRIG-106 Chapter 10 16-bit sync word.
	Ch10SyncPattern uint16 = 0xEB25
	ch10HeaderBytes        = 24

	DataTypeTMATS    uint8 = 0x01
	DataTypePCM      uint8 = 0x09
	DataTypeMIL1553  uint8 = 0x19
	DataTypeARINC429 uint8 = 0x38
)

// Ch10Packet represents one decoded IRIG-106 Chapter 10 telemetry packet.
type Ch10Packet struct {
	ChannelID   uint16 `json:"channel_id"`
	SequenceNum uint8  `json:"sequence_num"`
	DataType    uint8  `json:"data_type"`
	RTC10MHz    uint64 `json:"rtc_10mhz"` // 48-bit 10 MHz relative time counter
	Payload     []byte `json:"payload"`
}

// EncodeCh10Packet serializes a standards-compliant 24-byte-header IRIG-106
// Chapter 10 binary packet with 32-bit alignment padding and 16-bit header checksum.
func EncodeCh10Packet(p Ch10Packet) ([]byte, error) {
	dataLen := len(p.Payload)
	pad := (4 - (dataLen % 4)) % 4
	pktLen := ch10HeaderBytes + dataLen + pad
	buf := make([]byte, pktLen)

	binary.LittleEndian.PutUint16(buf[0:2], Ch10SyncPattern)
	binary.LittleEndian.PutUint16(buf[2:4], p.ChannelID)
	binary.LittleEndian.PutUint32(buf[4:8], uint32(pktLen))
	binary.LittleEndian.PutUint32(buf[8:12], uint32(dataLen))
	buf[12] = 0x07 // IRIG-106 Data Type Version
	buf[13] = p.SequenceNum
	buf[14] = 0x00 // Packet Flags
	buf[15] = p.DataType
	// 48-bit Relative Time Counter (bytes 16..21)
	binary.LittleEndian.PutUint32(buf[16:20], uint32(p.RTC10MHz&0xFFFFFFFF))
	binary.LittleEndian.PutUint16(buf[20:22], uint16((p.RTC10MHz>>32)&0xFFFF))

	// 16-bit Header Checksum: arithmetic sum of first 11 uint16 words.
	var csum uint16
	for off := 0; off < 22; off += 2 {
		csum += binary.LittleEndian.Uint16(buf[off : off+2])
	}
	binary.LittleEndian.PutUint16(buf[22:24], csum)
	copy(buf[ch10HeaderBytes:], p.Payload)
	return buf, nil
}

// DecodeCh10Stream decodes all packets in a binary IRIG-106 Ch.10 recording stream,
// validating sync words and 16-bit header checksums (supporting forensic recovery).
func DecodeCh10Stream(raw []byte) ([]Ch10Packet, int, error) {
	var out []Ch10Packet
	droppedSync := 0
	off := 0
	for off+ch10HeaderBytes <= len(raw) {
		sync := binary.LittleEndian.Uint16(raw[off : off+2])
		if sync != Ch10SyncPattern {
			droppedSync++
			off += 2
			continue
		}
		var csum uint16
		for h := 0; h < 22; h += 2 {
			csum += binary.LittleEndian.Uint16(raw[off+h : off+h+2])
		}
		gotCsum := binary.LittleEndian.Uint16(raw[off+22 : off+24])
		if csum != gotCsum {
			return out, droppedSync, fmt.Errorf("ftm: ch10 header checksum mismatch at offset %d", off)
		}
		pktLen := int(binary.LittleEndian.Uint32(raw[off+4 : off+8]))
		dataLen := int(binary.LittleEndian.Uint32(raw[off+8 : off+12]))
		if pktLen < ch10HeaderBytes || off+pktLen > len(raw) || dataLen > pktLen-ch10HeaderBytes {
			return out, droppedSync, fmt.Errorf("ftm: truncated ch10 packet at offset %d", off)
		}
		rtcLo := uint64(binary.LittleEndian.Uint32(raw[off+16 : off+20]))
		rtcHi := uint64(binary.LittleEndian.Uint16(raw[off+20 : off+22]))
		payload := append([]byte(nil), raw[off+ch10HeaderBytes:off+ch10HeaderBytes+dataLen]...)
		out = append(out, Ch10Packet{
			ChannelID:   binary.LittleEndian.Uint16(raw[off+2 : off+4]),
			SequenceNum: raw[off+13],
			DataType:    raw[off+15],
			RTC10MHz:    rtcLo | (rtcHi << 32),
			Payload:     payload,
		})
		off += pktLen
	}
	return out, droppedSync, nil
}

// ParseTMATS extracts IRIG-106 Chapter 9 TMATS attribute key:value; records.
func ParseTMATS(raw string) map[string]string {
	out := map[string]string{}
	for _, entry := range strings.Split(raw, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		k, v, ok := strings.Cut(entry, ":")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out
}

// FlutterModeResult captures the dominant modal frequency and damping ratio
// extracted from a flight-test wingtip accelerometer channel.
type FlutterModeResult struct {
	DominantFreqHz float64 `json:"dominant_freq_hz"`
	PeakMagnitude  float64 `json:"peak_magnitude"`
	DampingRatio   float64 `json:"damping_ratio"`
	MarginSafe     bool    `json:"margin_safe"` // true if damping >= 0.03 (3% FAR/MIL flutter clearance)
}

// ExtractFlutterMode runs a Hann-windowed spectral analysis with parabolic peak
// interpolation and half-power (-3 dB) damping extraction on a uniformly sampled
// flight-test accelerometer series.
func ExtractFlutterMode(samples []float64, sampleRateHz float64) (FlutterModeResult, error) {
	n := len(samples)
	if n < 32 || sampleRateHz <= 0 {
		return FlutterModeResult{}, errors.New("ftm: need >= 32 samples and positive sample rate")
	}

	// Remove DC mean and apply Hann window.
	mean := 0.0
	for _, s := range samples {
		mean += s
	}
	mean /= float64(n)
	win := make([]float64, n)
	for i, s := range samples {
		w := 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(n-1)))
		win[i] = (s - mean) * w
	}

	nBins := n / 2
	mags := make([]float64, nBins)
	bestK := 1
	bestMag := -1.0
	for k := 1; k < nBins; k++ {
		re, im := 0.0, 0.0
		angStep := -2.0 * math.Pi * float64(k) / float64(n)
		for i, x := range win {
			th := angStep * float64(i)
			re += x * math.Cos(th)
			im += x * math.Sin(th)
		}
		mag := math.Hypot(re, im) * 2.0 / float64(n)
		mags[k] = mag
		if mag > bestMag {
			bestMag = mag
			bestK = k
		}
	}

	// Parabolic interpolation around peak bin for sub-bin frequency accuracy (<0.05 Hz).
	deltaK := 0.0
	if bestK > 1 && bestK < nBins-1 {
		yL, yC, yR := mags[bestK-1], mags[bestK], mags[bestK+1]
		denom := yL - 2.0*yC + yR
		if math.Abs(denom) > 1e-12 {
			deltaK = 0.5 * (yL - yR) / denom
		}
	}
	df := sampleRateHz / float64(n)
	freqHz := (float64(bestK) + deltaK) * df

	// Half-power (-3 dB = 0.7071 * peak) bandwidth damping ratio estimate zeta = (f2 - f1) / (2 * f0).
	thresh := bestMag * math.Sqrt(0.5)
	fLow, fHigh := freqHz-df, freqHz+df
	for k := bestK; k > 1; k-- {
		if mags[k] < thresh {
			frac := (thresh - mags[k]) / math.Max(mags[k+1]-mags[k], 1e-12)
			fLow = (float64(k) + frac) * df
			break
		}
	}
	for k := bestK; k < nBins-1; k++ {
		if mags[k] < thresh {
			frac := (thresh - mags[k]) / math.Max(mags[k-1]-mags[k], 1e-12)
			fHigh = (float64(k) - frac) * df
			break
		}
	}
	zeta := math.Max(0, (fHigh-fLow)/(2.0*math.Max(freqHz, 1e-6)))

	return FlutterModeResult{
		DominantFreqHz: freqHz,
		PeakMagnitude:  bestMag,
		DampingRatio:   zeta,
		MarginSafe:     zeta >= 0.03,
	}, nil
}

package cpacs

import (
	"math"
	"testing"
)

func FuzzCPACSImportXML(f *testing.F) {
	f.Add([]byte(`<?xml version="1.0"?><cpacs version="3.5"><vehicles><aircraft><model uID="a1"><name>A1</name><reference><area>16</area><length>1.6</length><span>10</span></reference></model></aircraft></vehicles></cpacs>`))
	f.Add([]byte(`<?xml version="1.0"?><cpacs><vehicles><aircraft><model uID="bad"><fuselages><fuselage uID="f"><sections><section><width>NaN</width><height>Inf</height></section></sections></fuselage></fuselages></model></aircraft></vehicles></cpacs>`))
	f.Add([]byte(`<!DOCTYPE foo [<!ENTITY xxe SYSTEM "file:///etc/passwd">]><cpacs>&xxe;</cpacs>`))
	f.Add([]byte(`<cpacs><truncated`))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 256*1024 {
			return
		}
		ac, err := ImportXML(raw)
		if err != nil || ac == nil {
			return
		}
		for _, v := range []float64{ac.Ref.SRef, ac.Ref.BRef, ac.Ref.CRef, ac.Ref.MRCCAD.X, ac.Ref.MRCCAD.Y, ac.Ref.MRCCAD.Z} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("ImportXML returned non-finite reference scalar %v", v)
			}
		}
	})
}

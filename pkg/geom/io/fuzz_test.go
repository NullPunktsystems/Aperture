package io

import (
	"bytes"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/io/cpacs"
)

func FuzzGeomParsers(f *testing.F) {
	f.Add([]byte(`<?xml version="1.0"?><cpacs version="3.5"><vehicles><aircraft><model uID="a1"><name>A1</name><reference><area>16</area><length>1.6</length><span >10</span></reference></model></aircraft></vehicles></cpacs>`))
	f.Add([]byte(`<?xml version="1.0"?><cpacs><vehicles><aircraft><model uID="bad"><fuselages><fuselage uID="f"><sections><section><width>NaN</width><height>Inf</height></section></sections></fuselage></fuselages></model></aircraft></vehicles></cpacs>`))
	f.Add([]byte(`<cpacs><truncated`))
	f.Add([]byte(``))

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 128*1024 {
			return
		}
		if ac, err := cpacs.ImportXML(raw); err == nil && ac != nil {
			var vspBuf, jsbBuf bytes.Buffer
			_ = WriteOpenVSP3(&vspBuf, ac)
			_ = WriteJSBSimMetrics(&jsbBuf, ac)
		}
	})
}

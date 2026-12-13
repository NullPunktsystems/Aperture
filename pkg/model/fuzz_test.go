package model

import (
	"encoding/json"
	"testing"
)

func FuzzAircraftModelUnmarshalAndValidate(f *testing.F) {
	f.Add([]byte(`{"schema":"aperture.aircraft.v1","meta":{"id":"f1","name":"Test"},"ref":{"s_ref":16.0,"b_ref":10.0,"c_ref":1.6},"geometry":{"wings":[{"id":"w1","name":"Main","role":"main_wing","symmetric":true,"sections":[{"span_y":0,"chord":2.0},{"span_y":5,"chord":1.0}]}]}}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"meta":{"id":"x"},"ref":{"s_ref":1e308,"b_ref":-1,"c_ref":0}}`))
	f.Add([]byte(`{"geometry":{"fuselages":[{"id":"f","sections":[{"station_x":0,"width":1,"height":1}]}]}}`))
	f.Add([]byte(`not-json`))
	f.Add([]byte(``))

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 128*1024 {
			return
		}
		var m AircraftModel
		if err := json.Unmarshal(raw, &m); err != nil {
			return
		}
		if err := m.Finalize(); err == nil {
			if m.Revision == "" {
				t.Fatalf("Finalize succeeded with empty Revision")
			}
			if cp, err := m.Clone(); err != nil {
				t.Fatalf("Clone failed after valid Finalize: %v", err)
			} else if _, err := CanonicalJSON(cp); err != nil {
				t.Fatalf("CanonicalJSON failed on cloned model: %v", err)
			}
		}
	})
}

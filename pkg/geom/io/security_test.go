package io

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestSecurity_SEC_APT_003_XMLEscaping(t *testing.T) {
	ac := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			Name: `X"><injected/>&`,
		},
		Ref: model.ReferenceGeom{SRef: 16, BRef: 10, CRef: 1.6},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        `w1"><bad/>`,
					Name:      `Main <Wing> & "Test"`,
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 1.5, Airfoil: model.AirfoilSpec{Code: `2412"><x/>`}},
					},
				},
			},
		},
	}

	var vsp bytes.Buffer
	if err := WriteOpenVSP3(&vsp, ac); err != nil {
		t.Fatalf("WriteOpenVSP3: %v", err)
	}
	if strings.Contains(vsp.String(), "<injected/>") || strings.Contains(vsp.String(), "<bad/>") {
		t.Fatalf("WriteOpenVSP3 allowed unescaped XML injection:\n%s", vsp.String())
	}
	var vspDoc any
	if err := xml.Unmarshal(vsp.Bytes(), &vspDoc); err != nil {
		t.Fatalf("WriteOpenVSP3 produced invalid XML: %v\n%s", err, vsp.String())
	}

	var jsb bytes.Buffer
	if err := WriteJSBSimMetrics(&jsb, ac); err != nil {
		t.Fatalf("WriteJSBSimMetrics: %v", err)
	}
	if strings.Contains(jsb.String(), "<injected/>") {
		t.Fatalf("WriteJSBSimMetrics allowed unescaped XML injection:\n%s", jsb.String())
	}
	var jsbDoc any
	if err := xml.Unmarshal(jsb.Bytes(), &jsbDoc); err != nil {
		t.Fatalf("WriteJSBSimMetrics produced invalid XML: %v\n%s", err, jsb.String())
	}
}

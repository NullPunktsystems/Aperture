package oei

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestDerivativesFromVLM(t *testing.T) {
	var sd l2.Derivatives
	sd.CYBeta = -0.42
	sd.ClBeta = -0.11
	sd.CnBeta = 0.14
	sd.ClDelta[model.SlotAileron] = -0.21
	sd.CnDelta[model.SlotAileron] = -0.015
	sd.CYDelta[model.SlotRudder] = 0.24
	sd.ClDelta[model.SlotRudder] = 0.018
	sd.CnDelta[model.SlotRudder] = -0.115

	got := DerivativesFromVLM(sd)
	if math.Abs(got.CnDeltaR-(-0.115)) > 1e-9 || math.Abs(got.ClDeltaA-(-0.21)) > 1e-9 {
		t.Fatalf("DerivativesFromVLM did not preserve live VLM control derivatives: %+v", got)
	}
	if math.Abs(got.CnBeta-0.14) > 1e-9 || math.Abs(got.CYBeta-(-0.42)) > 1e-9 {
		t.Fatalf("DerivativesFromVLM did not preserve live VLM beta derivatives: %+v", got)
	}
}

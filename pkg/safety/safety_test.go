package safety

import "testing"

func TestSafetyDelegationSmoke(t *testing.T) {
	res, err := EvaluateFTA(DefaultTriplexFBWTree(), SeverityCatastrophic)
	if err != nil {
		t.Fatalf("EvaluateFTA: %v", err)
	}
	if !res.Pass || res.SinglePointFailure {
		t.Fatalf("expected triplex FBW tree to pass without SPF: %+v", res)
	}
}

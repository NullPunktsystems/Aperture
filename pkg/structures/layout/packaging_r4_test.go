package layout

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
)

func TestEvaluateItemOMLMarginCachedMatchesUncached_R4(t *testing.T) {
	m := sampleCivilAircraft()
	hw := hardware.DefaultLayoutForModel(m)
	cache := prepareOMLEnvelopeCache(m)
	for _, it := range hw.Items {
		if it.Mount != hardware.MountInternal {
			continue
		}
		centers := it.InstanceCenters()
		obbs := it.InstanceOBBCorners()
		for i := range centers {
			inst := itemInstance{
				id:      it.ID,
				name:    it.Name,
				mount:   it.Mount,
				center:  centers[i],
				corners: obbs[i],
			}
			gotM, gotPt := evaluateItemOMLMarginCached(&cache, inst)
			wantM, wantPt := evaluateItemOMLMargin(m, inst)
			if math.Abs(gotM-wantM) > 1e-12 || gotPt.Dist(wantPt) > 1e-12 {
				t.Fatalf("item %s[%d]: cached=(%.15g, %+v) != uncached=(%.15g, %+v)", it.ID, i, gotM, gotPt, wantM, wantPt)
			}
		}
	}
}

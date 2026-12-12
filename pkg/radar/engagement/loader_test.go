package engagement

import "testing"

func TestThreatLibraryEmbedded(t *testing.T) {
	lib := DefaultThreatLibrary()
	wantIDs := []string{"threat_4g_flanker", "threat_5g_lo", "threat_sam_s400", "threat_awacs_sband"}
	if len(lib) != len(wantIDs) {
		t.Fatalf("threats = %d, want %d", len(lib), len(wantIDs))
	}
	for i, id := range wantIDs {
		if lib[i].ID != id {
			t.Fatalf("threat[%d] = %q, want %q", i, lib[i].ID, id)
		}
	}
	sam := lib[2]
	if sam.WeaponRangeKm != 250.0 || sam.BandScaleRCS != 1.8 || sam.HasIRST {
		t.Fatalf("sam fields drifted: %+v", sam)
	}
	if lib[1].Radar.FreqHz != 10.0e9 || !lib[1].Radar.LPIMode || lib[1].Radar.LPIProcessGainDB != 24.0 {
		t.Fatalf("5g radar fields drifted: %+v", lib[1].Radar)
	}
}

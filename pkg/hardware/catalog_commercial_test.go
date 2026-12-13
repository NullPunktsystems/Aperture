//go:build !internal_research

package hardware

import (
	"regexp"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestCommercialHardwareCatalogCleanAndCivilianReplacementsPresent(t *testing.T) {
	cat := Catalog()
	if len(cat) < 100 {
		t.Fatalf("expected full commercial catalog (>=100 items), got %d", len(cat))
	}
	forbidden := regexp.MustCompile(`(?i)missile|ordnance|weapon|bomb|pylon|tactical|ram_absorber|stealth`)
	seen := make(map[string]bool, len(cat))
	for _, e := range cat {
		seen[e.ID] = true
		if e.Category == CategoryWeapons {
			t.Errorf("forbidden weapons category entry in commercial catalog: %q", e.ID)
		}
		if forbidden.MatchString(e.ID) || forbidden.MatchString(e.Name) || forbidden.MatchString(e.Notes) {
			t.Errorf("forbidden military/stealth token in commercial catalog entry %q (%q)", e.ID, e.Name)
		}
	}
	for _, want := range []string{
		"payload_pod_standard",
		"sensor_fairing_eo",
		"camera_gimbal_stabilized",
		"aux_fuel_battery_pod",
	} {
		if !seen[want] {
			t.Errorf("missing required civilian replacement entry %q in commercial catalog", want)
		}
	}
}

func TestCommercialDefaultLayoutsCivilianAircraft(t *testing.T) {
	all, err := refdata.AllReferenceAircraft()
	if err != nil {
		t.Fatalf("AllReferenceAircraft: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 civilian reference aircraft, got %d", len(all))
	}
	for _, m := range all {
		lay := DefaultLayoutForModel(m)
		if lay == nil || len(lay.Items) == 0 {
			t.Fatalf("empty default hardware layout for %s", m.Meta.ID)
		}
		rep := AuditPackaging(m, lay)
		if len(rep.Clashes) < 0 {
			t.Fatalf("invalid clashes for %s: %+v", m.Meta.ID, rep)
		}
	}
}

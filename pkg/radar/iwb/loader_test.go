package iwb

import "testing"

func TestOrdnanceLibraryEmbedded(t *testing.T) {
	lib := OrdnanceLibrary()
	if len(lib) != 7 {
		t.Fatalf("stores = %d, want 7", len(lib))
	}
	a := lib["AIM-120D"]
	if a.ID != "AIM-120D" || a.MassKg != 157.0 || a.FinSpanM != 0.447 || a.ExternalRCSM2 != 0.18 {
		t.Fatalf("AIM-120D drifted: %+v", a)
	}
	for k, v := range lib {
		if v.ID != k {
			t.Fatalf("store key %q has ID %q", k, v.ID)
		}
	}
	delete(lib, "AIM-120D")
	if _, ok := OrdnanceLibrary()["AIM-120D"]; !ok {
		t.Fatal("library shared between calls")
	}
}

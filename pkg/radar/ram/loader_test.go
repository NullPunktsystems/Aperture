package ram

import "testing"

func TestEmbeddedIEEEBands(t *testing.T) {
	if len(IEEEBands) != 8 {
		t.Fatalf("bands = %d, want 8", len(IEEEBands))
	}
	x := IEEEBands[BandX]
	if x.MinFreqHz != 8e9 || x.MaxFreqHz != 12e9 || x.CenterHz != 10e9 {
		t.Fatalf("X band drifted: %+v", x)
	}
	if BandForFreq(10e9) != BandX || BandForFreq(35e9) != BandKa {
		t.Fatal("BandForFreq broken")
	}
}

func TestEmbeddedStackPresets(t *testing.T) {
	bs := BroadbandStealthRAM()
	if len(bs.Layers) != 3 || bs.Layers[1].SheetResistanceOhm != 1.15*Eta0 {
		t.Fatalf("broadband stealth drifted: %+v", bs.Layers)
	}
	bs.Layers[0].ThicknessM = 1 // presets must be fresh copies
	if BroadbandStealthRAM().Layers[0].ThicknessM != 0.0003 {
		t.Fatal("preset shared between calls")
	}
	if ito := ITOGoldCanopy(); ito.Backing != BackingFreeSpace || ito.Layers[0].SheetResistanceOhm != 15.0 {
		t.Fatalf("ITO canopy drifted: %+v", ito)
	}
	ci := CarbonylIronRAM(0)
	if ci.Layers[0].ThicknessM != 0.0018 || ci.Name != "Carbonyl-Iron Magnetic RAM (1.80 mm)" {
		t.Fatalf("carbonyl default drifted: %q %v", ci.Name, ci.Layers[0].ThicknessM)
	}
	if ci2 := CarbonylIronRAM(0.003); ci2.Name != "Carbonyl-Iron Magnetic RAM (3.00 mm)" {
		t.Fatalf("carbonyl custom name: %q", ci2.Name)
	}
}

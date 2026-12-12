package avionics_test

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/avionics"
)

func TestARINC653ScheduleValidationAndXMLExport(t *testing.T) {
	t.Parallel()

	mod := avionics.ARINC653Module{
		ModuleName:    "IMA_CORE_01",
		MajorFrameMs:  20.0,
		TotalMemoryKB: 4096,
		Partitions: []avionics.ARINC653Partition{
			{ID: "P_FBW", Name: "Primary_FBW", DAL: "A", MemoryKB: 1024, WindowOffsetMs: 0.0, WindowDurMs: 6.0},
			{ID: "P_FADEC", Name: "FADEC_Monitor", DAL: "A", MemoryKB: 512, WindowOffsetMs: 6.0, WindowDurMs: 4.0},
			{ID: "P_NAV", Name: "INS_GPS_Nav", DAL: "B", MemoryKB: 1024, WindowOffsetMs: 10.0, WindowDurMs: 5.0},
			{ID: "P_HUD", Name: "Cockpit_MFD", DAL: "C", MemoryKB: 512, WindowOffsetMs: 15.0, WindowDurMs: 4.0},
		},
	}

	rep, err := avionics.ValidateARINC653Schedule(mod)
	if err != nil {
		t.Fatalf("ValidateARINC653Schedule: %v", err)
	}
	if !rep.Valid || rep.OverlapCount != 0 || math.Abs(rep.CPUUtilizationPct-95.0) > 1e-6 {
		t.Fatalf("unexpected ARINC 653 report: %+v", rep)
	}

	xmlBytes, err := avionics.ExportARINC653XML(mod)
	if err != nil {
		t.Fatalf("ExportARINC653XML: %v", err)
	}
	if !strings.Contains(string(xmlBytes), "ARINC_653_Module") || !strings.Contains(string(xmlBytes), "Primary_FBW") {
		t.Fatalf("unexpected ARINC 653 XML output:\n%s", string(xmlBytes))
	}

	// Inject overlap -> must fail validation!
	mod.Partitions[1].WindowOffsetMs = 5.0
	bad, err := avionics.ValidateARINC653Schedule(mod)
	if err != nil {
		t.Fatal(err)
	}
	if bad.Valid || bad.OverlapCount != 1 {
		t.Fatalf("expected overlap violation, got %+v", bad)
	}
}

func TestAFDXNetworkCalculusLatencyBounds(t *testing.T) {
	t.Parallel()

	vls := []avionics.AFDXVirtualLink{
		{VLID: 1001, Name: "FBW_Actuator_Cmd", BAGMs: 2.0, LMaxBytes: 128, Hops: 2, MaxAllowedMs: 2.0},
		{VLID: 1002, Name: "ADC_AirData", BAGMs: 4.0, LMaxBytes: 256, Hops: 2, MaxAllowedMs: 5.0},
		{VLID: 1003, Name: "AESA_Tracks", BAGMs: 8.0, LMaxBytes: 1024, Hops: 3, MaxAllowedMs: 10.0},
	}
	rep, err := avionics.EvaluateAFDXLatency(100.0, 0.016, vls)
	if err != nil {
		t.Fatalf("EvaluateAFDXLatency: %v", err)
	}
	if !rep.Pass || rep.AggregateLoadMbps <= 0 || rep.MaxEndToEndMs <= 0 || rep.MaxEndToEndMs > 2.0 {
		t.Fatalf("unexpected AFDX network calculus report: %+v", rep)
	}
}

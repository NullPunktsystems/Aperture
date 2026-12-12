package sovereign_test

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/sovereign"
)

func TestABACExportControlAndTamperEvidentAuditChain(t *testing.T) {
	t.Parallel()

	euEng := sovereign.Subject{UserID: "cinder", Nationality: "DE", EUPerson: true, USPerson: false, Clearance: 2, Programs: []string{"NARA-X1"}}
	itarRes := sovereign.Resource{ID: "f119_hot_section", Marking: sovereign.MarkingITAR}
	euRes := sovereign.Resource{ID: "nara_x1_oml", Marking: sovereign.MarkingEUExport}

	// Non-US person MUST be denied ITAR USML; EU engineer MUST be allowed EU Dual-Use.
	if dec := sovereign.EvaluateABAC(euEng, itarRes); dec.Allowed {
		t.Fatalf("expected ITAR deny for non-US person, got %+v", dec)
	}
	if dec := sovereign.EvaluateABAC(euEng, euRes); !dec.Allowed {
		t.Fatalf("expected EU Dual-Use allow for EU engineer, got %+v", dec)
	}

	// Cryptographic hash-chain audit log tamper detection.
	ledger := sovereign.NewAuditLedger()
	ledger.Append("cinder", "export_tdp", "nara_x1_oml", true, "EU Dual-Use authorized")
	ledger.Append("cinder", "read_engine", "f119_hot_section", false, "403 Export Control Denied")
	ledger.Append("cinder", "export_c99", "nara_x1_fw", true, "CUI authorized")

	snap := ledger.Entries()
	if err := sovereign.VerifyChain(snap); err != nil {
		t.Fatalf("valid audit chain failed verification: %v", err)
	}

	// Single-field tamper MUST be detected immediately!
	snap[1].Allowed = true
	if err := sovereign.VerifyChain(snap); err == nil {
		t.Fatalf("expected tamper detection when flipping Allowed on seq 2")
	}
}

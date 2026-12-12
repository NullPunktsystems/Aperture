// Package sovereign delegates export-control ABAC and tamper-evident audit
// ledger primitives to github.com/NullPunktsystems/Gongjang-core/pkg/sovereign.
package sovereign

import (
	coresov "github.com/NullPunktsystems/Gongjang-core/pkg/sovereign"
)

// Marking identifies an export-control or sovereignty classification tag.
type Marking = coresov.Marking

const (
	MarkingPublic     = coresov.MarkingPublic
	MarkingCUI        = coresov.MarkingCUI
	MarkingEUExport   = coresov.MarkingEUExport
	MarkingITAR       = coresov.MarkingITAR
	MarkingClassified = coresov.MarkingClassified
)

type (
	// Subject represents an authenticated user/service requesting access.
	Subject = coresov.Subject
	// Resource describes a protected project, component, or artifact.
	Resource = coresov.Resource
	// ABACDecision is the deterministic export-control policy verdict.
	ABACDecision = coresov.ABACDecision
	// AuditEntry is one immutable link in the CMMC 2.0 / NIST 800-171 hash chain.
	AuditEntry = coresov.AuditEntry
	// AuditLedger maintains a thread-safe cryptographic SHA-256 hash chain.
	AuditLedger = coresov.AuditLedger
)

// EvaluateABAC enforces strict export-control & sovereignty rules.
func EvaluateABAC(sub Subject, res Resource) ABACDecision {
	return coresov.EvaluateABAC(sub, res)
}

// NewAuditLedger creates an empty tamper-evident audit ledger.
func NewAuditLedger() *AuditLedger {
	return coresov.NewAuditLedger()
}

// VerifyChain validates the entire hash chain and returns an error on any tamper.
func VerifyChain(entries []AuditEntry) error {
	return coresov.VerifyChain(entries)
}

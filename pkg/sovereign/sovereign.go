// Package sovereign implements Roadmap Phase 16 (AERO-1601): Sovereign EU /
// Export-Control Attribute-Based Access Control (ABAC for CUI / ITAR / BAFA /
// EU-Dual-Use) and a CMMC 2.0 / NIST SP 800-171 cryptographic SHA-256
// hash-chained tamper-evident audit ledger.
package sovereign

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Marking identifies an export-control or sovereignty classification tag.
type Marking string

const (
	MarkingPublic    Marking = "PUBLIC"
	MarkingCUI       Marking = "CUI//SP-EXPT"
	MarkingEUExport  Marking = "EU-DUAL-USE"
	MarkingITAR      Marking = "ITAR-USML"
	MarkingClassified Marking = "SECRET-ENCLAVE"
)

// Subject represents an authenticated user/service requesting access.
type Subject struct {
	UserID       string   `json:"user_id"`
	Nationality  string   `json:"nationality"` // ISO-3166 alpha-2 (e.g. "DE", "FR", "US")
	USPerson     bool     `json:"us_person"`
	EUPerson     bool     `json:"eu_person"`
	Clearance    int      `json:"clearance"` // 0=none, 1=CUI, 2=Secret
	Programs     []string `json:"programs,omitempty"`
}

// Resource describes a protected project, component, or artifact.
type Resource struct {
	ID       string  `json:"id"`
	Marking  Marking `json:"marking"`
	Program  string  `json:"program,omitempty"`
}

// ABACDecision is the deterministic export-control policy verdict.
type ABACDecision struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
}

// EvaluateABAC enforces strict export-control & sovereignty rules.
func EvaluateABAC(sub Subject, res Resource) ABACDecision {
	switch res.Marking {
	case "", MarkingPublic:
		return ABACDecision{Allowed: true, Reason: "public resource"}
	case MarkingCUI:
		if sub.Clearance < 1 {
			return ABACDecision{Allowed: false, Reason: "CUI clearance required"}
		}
		return ABACDecision{Allowed: true, Reason: "CUI authorized"}
	case MarkingEUExport:
		if !sub.EUPerson || sub.Clearance < 1 {
			return ABACDecision{Allowed: false, Reason: "EU Dual-Use / BAFA sovereignty authorization required"}
		}
		return ABACDecision{Allowed: true, Reason: "EU Dual-Use authorized"}
	case MarkingITAR:
		if !sub.USPerson || sub.Clearance < 1 {
			return ABACDecision{Allowed: false, Reason: "403 Export Control Denied: ITAR USML requires U.S. Person"}
		}
		return ABACDecision{Allowed: true, Reason: "ITAR USML authorized"}
	case MarkingClassified:
		if sub.Clearance < 2 {
			return ABACDecision{Allowed: false, Reason: "403 Denied: Secret clearance required"}
		}
		if res.Program != "" {
			for _, p := range sub.Programs {
				if p == res.Program {
					return ABACDecision{Allowed: true, Reason: "program compartment authorized"}
				}
			}
			return ABACDecision{Allowed: false, Reason: "403 Denied: missing program compartment " + res.Program}
		}
		return ABACDecision{Allowed: true, Reason: "classified clearance authorized"}
	default:
		return ABACDecision{Allowed: false, Reason: "403 Denied: unrecognized marking"}
	}
}

// AuditEntry is one immutable link in the CMMC 2.0 / NIST 800-171 hash chain.
type AuditEntry struct {
	Seq       uint64    `json:"seq"`
	Timestamp time.Time `json:"timestamp"`
	UserID    string    `json:"user_id"`
	Action    string    `json:"action"`
	Resource  string    `json:"resource"`
	Allowed   bool      `json:"allowed"`
	Reason    string    `json:"reason"`
	PrevHash  string    `json:"prev_hash"`
	Hash      string    `json:"hash"`
}

// AuditLedger maintains a thread-safe cryptographic SHA-256 hash chain that
// detects any single-byte post-hoc modification or entry deletion.
type AuditLedger struct {
	mu      sync.RWMutex
	entries []AuditEntry
}

// NewAuditLedger creates an empty tamper-evident audit ledger.
func NewAuditLedger() *AuditLedger {
	return &AuditLedger{}
}

// Append records a new audit event chained cryptographically to the prior hash.
func (l *AuditLedger) Append(userID, action, resource string, allowed bool, reason string) AuditEntry {
	l.mu.Lock()
	defer l.mu.Unlock()

	prev := "0000000000000000000000000000000000000000000000000000000000000000"
	if len(l.entries) > 0 {
		prev = l.entries[len(l.entries)-1].Hash
	}
	e := AuditEntry{
		Seq:       uint64(len(l.entries) + 1),
		Timestamp: time.Now().UTC(),
		UserID:    userID,
		Action:    action,
		Resource:  resource,
		Allowed:   allowed,
		Reason:    reason,
		PrevHash:  prev,
	}
	e.Hash = computeEntryHash(e)
	l.entries = append(l.entries, e)
	return e
}

// Entries returns a snapshot copy of all ledger entries.
func (l *AuditLedger) Entries() []AuditEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]AuditEntry(nil), l.entries...)
}

// VerifyChain validates the entire hash chain and returns an error on any tamper.
func VerifyChain(entries []AuditEntry) error {
	prev := "0000000000000000000000000000000000000000000000000000000000000000"
	for i, e := range entries {
		if e.Seq != uint64(i+1) {
			return fmt.Errorf("sovereign: audit sequence gap at index %d (got seq %d)", i, e.Seq)
		}
		if e.PrevHash != prev {
			return fmt.Errorf("sovereign: broken hash link at seq %d", e.Seq)
		}
		want := computeEntryHash(e)
		if e.Hash != want {
			return errors.New("sovereign: audit tamper detected at seq " + fmt.Sprint(e.Seq))
		}
		prev = e.Hash
	}
	return nil
}

func computeEntryHash(e AuditEntry) string {
	e.Hash = ""
	raw, _ := json.Marshal(e)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

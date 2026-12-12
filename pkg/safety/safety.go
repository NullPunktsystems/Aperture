// Package safety delegates ARP4754B/ARP4761A FHA, MOCUS Minimal-Cut-Set, and
// exact Inclusion-Exclusion FTA evaluation to Gongjang-core/pkg/safety.
package safety

import coresafety "github.com/NullPunktsystems/Gongjang-core/pkg/safety"

type (
	Severity      = coresafety.Severity
	DAL           = coresafety.DAL
	GateKind      = coresafety.GateKind
	FTANode       = coresafety.FTANode
	MinimalCutSet = coresafety.MinimalCutSet
	FTAResult     = coresafety.FTAResult
)

const (
	SeverityCatastrophic   = coresafety.SeverityCatastrophic
	SeverityHazardous      = coresafety.SeverityHazardous
	SeverityMajor          = coresafety.SeverityMajor
	SeverityMinor          = coresafety.SeverityMinor
	SeverityNoSafetyEffect = coresafety.SeverityNoSafetyEffect

	DALA = coresafety.DALA
	DALB = coresafety.DALB
	DALC = coresafety.DALC
	DALD = coresafety.DALD
	DALE = coresafety.DALE

	GateBasic = coresafety.GateBasic
	GateAND   = coresafety.GateAND
	GateOR    = coresafety.GateOR
	GateKofN  = coresafety.GateKofN
)

var (
	EvaluateFTA           = coresafety.EvaluateFTA
	DefaultTriplexFBWTree = coresafety.DefaultTriplexFBWTree
)

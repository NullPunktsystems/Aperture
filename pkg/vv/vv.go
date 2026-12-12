// Package vv delegates Verification & Validation primitives to
// github.com/NullPunktsystems/Gongjang-core/pkg/vv while preserving Aperture's
// schema identifier and model.SolverDiagnostics case signatures.
package vv

import (
	"context"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	corevv "github.com/NullPunktsystems/Gongjang-core/pkg/vv"
)

// SchemaVVReport is the canonical schema ID for serialized V&V certification dossiers.
const SchemaVVReport = "aperture.vv.report.v1"

// CASLevel represents the NASA-STD-7009B Credibility Assessment Scale (0..4).
type CASLevel = corevv.CASLevel

const (
	CASLevel0 = corevv.CASLevel0
	CASLevel1 = corevv.CASLevel1
	CASLevel2 = corevv.CASLevel2
	CASLevel3 = corevv.CASLevel3
	CASLevel4 = corevv.CASLevel4
)

// Category classifies a V&V test case per AIAA G-077-1998.
type Category = corevv.Category

const (
	CategoryCodeVerification     = corevv.CategoryCodeVerification
	CategorySolutionVerification = corevv.CategorySolutionVerification
	CategorySolutionValidation   = corevv.CategorySolutionValidation
	CategoryVisualRegression     = corevv.CategoryVisualRegression
	CategoryMCPCompliance        = corevv.CategoryMCPCompliance
	CategoryBlueprintDFM         = corevv.CategoryBlueprintDFM
	CategoryPerformanceBudget    = corevv.CategoryPerformanceBudget
)

type (
	// Verdict represents the outcome of a V&V check or case.
	Verdict = corevv.Verdict
	// ToleranceSpec defines acceptable error bounds for a scalar metric.
	ToleranceSpec = corevv.ToleranceSpec
	// CheckResult captures the quantitative outcome of a single V&V check.
	CheckResult = corevv.CheckResult
	// GCIResult holds Roache's Grid Convergence Index metrics.
	GCIResult = corevv.GCIResult
	// GoldenOptions controls golden JSON regression comparisons.
	GoldenOptions = corevv.GoldenOptions
	// CaseReport captures the execution results of one Case.
	CaseReport = corevv.CaseReport
	// SuiteReport aggregates all executed CaseReports into a certification scorecard.
	SuiteReport = corevv.SuiteReport
)

const (
	VerdictPass = corevv.VerdictPass
	VerdictWarn = corevv.VerdictWarn
	VerdictFail = corevv.VerdictFail
)

// Case defines a single executable V&V benchmark or truth test.
type Case struct {
	ID           string
	Name         string
	Subsystem    string
	Category     Category
	TargetCAS    CASLevel
	ReferenceDOI string
	Run          func(ctx context.Context) ([]CheckResult, *model.SolverDiagnostics, error)
}

// Suite is an ordered collection of V&V Cases.
type Suite struct {
	Name  string
	Cases []Case
}

// Run executes every Case in the Suite deterministically and builds a SuiteReport.
func (s *Suite) Run(ctx context.Context) SuiteReport {
	cs := &corevv.Suite{
		Name:  s.Name,
		Cases: make([]corevv.Case, len(s.Cases)),
	}
	for i, c := range s.Cases {
		runFn := c.Run
		cs.Cases[i] = corevv.Case{
			ID:           c.ID,
			Name:         c.Name,
			Subsystem:    c.Subsystem,
			Category:     c.Category,
			TargetCAS:    c.TargetCAS,
			ReferenceDOI: c.ReferenceDOI,
			Run: func(ctx context.Context) ([]corevv.CheckResult, *corevv.SolverDiagnostics, error) {
				checks, diag, err := runFn(ctx)
				return checks, toCoreDiagnostics(diag), err
			},
		}
	}
	rep := cs.Run(ctx)
	rep.Schema = SchemaVVReport
	return rep
}

func toCoreDiagnostics(d *model.SolverDiagnostics) *corevv.SolverDiagnostics {
	if d == nil {
		return nil
	}
	return &corevv.SolverDiagnostics{
		Converged:      d.Converged,
		Iterations:     d.Iterations,
		FinalResidual:  d.FinalResidual,
		CondEst:        d.CondEst,
		ElapsedNs:      d.ElapsedNs,
		ProvenanceHash: corevv.ProvenanceHash(d.ProvenanceHash),
		Warnings:       d.Warnings,
	}
}

// CheckScalar evaluates actual against expected using ToleranceSpec.
func CheckScalar(spec ToleranceSpec, expected, actual float64) CheckResult {
	return corevv.CheckScalar(spec, expected, actual)
}

// CheckSliceRMSE compares two equal-length float64 slices by root-mean-square error.
func CheckSliceRMSE(name, unit string, expected, actual []float64, maxRMSE float64) CheckResult {
	return corevv.CheckSliceRMSE(name, unit, expected, actual, maxRMSE)
}

// CheckSliceL2 compares two equal-length float64 slices by relative L2 norm.
func CheckSliceL2(name, unit string, expected, actual []float64, maxRelL2 float64) CheckResult {
	return corevv.CheckSliceL2(name, unit, expected, actual, maxRelL2)
}

// ComputeGCI computes Roache's Grid Convergence Index from a 3-grid refinement sequence.
func ComputeGCI(r, f1Fine, f2Med, f3Coarse, fs float64) (GCIResult, error) {
	return corevv.ComputeGCI(r, f1Fine, f2Med, f3Coarse, fs)
}

// CompareGoldenJSON compares actual against a golden JSON file within tolerance.
func CompareGoldenJSON(goldenPath string, actual any, opts GoldenOptions) error {
	return corevv.CompareGoldenJSON(goldenPath, actual, opts)
}

// AssertDeterministic runs fn twice and verifies canonical JSON byte-identity.
func AssertDeterministic(fn func() (any, error)) error {
	return corevv.AssertDeterministic(fn)
}

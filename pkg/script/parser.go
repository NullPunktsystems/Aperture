// Package script implements Aperture's sandboxed, deterministic, zero-network,
// zero-filesystem-escape batch macro language and parametric sweep engine (#153).
// Lexing and AST parsing are delegated to Gongjang-core/pkg/script.
package script

import (
	corescript "github.com/NullPunktsystems/Gongjang-core/pkg/script"
)

const (
	MaxDefaultScriptBytes  = corescript.MaxDefaultScriptBytes
	MaxDefaultSteps        = corescript.MaxDefaultSteps
	MaxDefaultSweepPoints  = corescript.MaxDefaultSweepPoints
	MaxDefaultNestingDepth = corescript.MaxDefaultNestingDepth
	MaxExprNestingDepth    = corescript.MaxExprNestingDepth
)

var (
	ErrStepBudgetExceeded  = corescript.ErrStepBudgetExceeded
	ErrSweepBudgetExceeded = corescript.ErrSweepBudgetExceeded
	ErrNestingDepth        = corescript.ErrNestingDepth
	ErrAssertionFailed     = corescript.ErrAssertionFailed
)

// Program holds a parsed batch macro AST ready for deterministic execution.
type Program = corescript.Program

type (
	stmt       = corescript.Stmt
	setStmt    = corescript.SetStmt
	sweepStmt  = corescript.SweepStmt
	runStmt    = corescript.RunStmt
	assertStmt = corescript.AssertStmt
	recordStmt = corescript.RecordStmt
	namedArg   = corescript.NamedArg
	expr       = corescript.Expr
	numExpr    = corescript.NumExpr
	identExpr  = corescript.IdentExpr
	unaryExpr  = corescript.UnaryExpr
	binaryExpr = corescript.BinaryExpr
	callExpr   = corescript.CallExpr
)

// Parse compiles a batch macro script into an immutable AST Program.
func Parse(src string) (*Program, error) {
	return corescript.Parse(src)
}

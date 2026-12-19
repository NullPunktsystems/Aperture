// Package equations delegates Aperture's deterministic pure-Go parametric
// expression evaluator and topological dependency DAG to
// Gongjang-core/pkg/equations, retaining AircraftModel parameter bindings.
package equations

import (
	coreeq "github.com/NullPunktsystems/Gongjang-core/pkg/equations"
)

const (
	MaxExprBytes = coreeq.MaxExprBytes
	MaxExprDepth = coreeq.MaxExprDepth
)

var (
	ErrInvalidExpression  = coreeq.ErrInvalidExpression
	ErrUndefinedVariable  = coreeq.ErrUndefinedVariable
	ErrDivisionByZero     = coreeq.ErrDivisionByZero
	ErrNonFinite          = coreeq.ErrNonFinite
	ErrReservedIdentifier = coreeq.ErrReservedIdentifier
	ErrInvalidBinding     = coreeq.ErrInvalidBinding

	ValidateIdentifier = coreeq.ValidateIdentifier
	ParseExpr          = coreeq.ParseExpr
)

type (
	CycleError = coreeq.CycleError
	Expr       = coreeq.Expr
	Binding    = coreeq.Binding
)

// Graph embeds Gongjang-core/pkg/equations.Graph and attaches AircraftModel
// parameter target validation, seeding, and Copy-on-Write model application.
type Graph struct {
	*coreeq.Graph
}

// NewGraph constructs an empty thread-safe parametric equation graph configured
// with AircraftModel target path validation.
func NewGraph() *Graph {
	g := coreeq.NewGraph()
	g.SetTargetValidator(ValidateBindingTarget)
	return &Graph{Graph: g}
}

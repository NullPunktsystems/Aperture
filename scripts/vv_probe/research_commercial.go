//go:build !internal_research

package main

import (
	"fmt"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func loadResearchRefAircraft(ref string) (*model.AircraftModel, error) {
	return nil, fmt.Errorf("unknown ref aircraft %q", ref)
}

func runResearchRCSBench() []map[string]any {
	return []map[string]any{}
}

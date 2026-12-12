// Package cfd implements Aperture's Level 4 external high-fidelity CFD bridge:
// asynchronous CFDRunner interface, SU2 & OpenFOAM case exporters, and residual
// history / surface field CSV parsers into aero.AeroFieldMesh.
package cfd

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

type SolverBackend string

const (
	BackendSU2      SolverBackend = "su2"
	BackendOpenFOAM SolverBackend = "openfoam"
)

type CFDCaseSpec struct {
	RunID       string
	Backend     SolverBackend
	Turbulence  string // "EULER", "SA", "SST"
	Mach        float64
	AlphaRad    float64
	BetaRad     float64
	Re          float64
	Atmo        atmo.AtmoState
	Ref         aero.RefGeometry
	MaxIter     int
	ResidualTol float64
	WorkDir     string
}

type ResidualSample struct {
	Iter          int
	RmsRho        float64
	RmsMom        float64
	RmsE          float64
	CL, CD, CM    float64
}

type CFDSolution struct {
	RunID                  string
	Provenance             model.RunProvenance
	CL, CD, CY, Cl, Cm, Cn float64
	Residuals              []ResidualSample
	Surface                *aero.AeroFieldMesh
	Diag                   model.SolverDiagnostics
}

type CFDRunner interface {
	ExportCase(ctx context.Context, spec CFDCaseSpec) (string, error)
	Run(ctx context.Context, spec CFDCaseSpec, onResidual func(ResidualSample)) (*CFDSolution, error)
}

// ExportSU2Case writes a ready-to-run SU2 configuration file (.cfg) in spec.WorkDir.
func ExportSU2Case(spec CFDCaseSpec) (string, error) {
	if spec.WorkDir == "" {
		return "", fmt.Errorf("cfd: WorkDir required")
	}
	if err := validateCFDFloats(spec); err != nil {
		return "", err
	}
	if err := os.MkdirAll(spec.WorkDir, 0o755); err != nil {
		return "", err
	}
	solver := "RANS"
	turb := sanitizeCFDToken(spec.Turbulence)
	if turb == "" || turb == "EULER" {
		solver = "EULER"
		turb = "NONE"
	}
	runID := sanitizeCFDToken(spec.RunID)
	maxIter := spec.MaxIter
	if maxIter <= 0 {
		maxIter = 500
	}
	cfg := fmt.Sprintf(`%% Aperture Generated SU2 Configuration (%s)
SOLVER= %s
KIND_TURB_MODEL= %s
MATH_PROBLEM= DIRECT
MACH_NUMBER= %.6f
AOA= %.6f
SIDESLIP_ANGLE= %.6f
FREESTREAM_TEMPERATURE= %.4f
FREESTREAM_PRESSURE= %.4f
REYNOLDS_NUMBER= %.4e
REF_AREA= %.6f
REF_LENGTH= %.6f
REF_ORIGIN_MOMENT_X= %.6f
REF_ORIGIN_MOMENT_Y= %.6f
REF_ORIGIN_MOMENT_Z= %.6f
ITER= %d
CONV_RESIDUAL_MINVAL= -8
MESH_FILENAME= aircraft.su2
HISTORY_OUTPUT= (ITER, RMS_RES, AERO_COEFF)
SURFACE_FILENAME= surface_flow
OUTPUT_FILES= (RESTART, PARAVIEW, SURFACE_CSV)
`, runID, solver, turb, spec.Mach, spec.AlphaRad*180.0/math.Pi,
		spec.BetaRad*180.0/math.Pi, spec.Atmo.T, spec.Atmo.P, spec.Re,
		spec.Ref.SRef, spec.Ref.CRef, spec.Ref.MRCCAD.X, spec.Ref.MRCCAD.Y, spec.Ref.MRCCAD.Z, maxIter)

	cfgPath := filepath.Join(spec.WorkDir, "aperture.cfg")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		return "", err
	}
	return cfgPath, nil
}

// ExportOpenFOAMCase writes canonical OpenFOAM system/controlDict and fvSchemes scaffolding.
func ExportOpenFOAMCase(spec CFDCaseSpec) (string, error) {
	if spec.WorkDir == "" {
		return "", fmt.Errorf("cfd: WorkDir required")
	}
	if math.IsNaN(spec.Mach) || math.IsInf(spec.Mach, 0) {
		return "", fmt.Errorf("cfd: non-finite Mach number")
	}
	sysDir := filepath.Join(spec.WorkDir, "system")
	if err := os.MkdirAll(sysDir, 0o755); err != nil {
		return "", err
	}
	app := "simpleFoam"
	if spec.Mach > 0.3 && spec.Mach < 1.0 {
		app = "rhoSimpleFoam"
	} else if spec.Mach >= 1.0 {
		app = "rhoCentralFoam"
	}
	maxIter := spec.MaxIter
	if maxIter <= 0 {
		maxIter = 500
	}
	controlDict := fmt.Sprintf(`FoamFile { version 2.0; format ascii; class dictionary; object controlDict; }
application     %s;
startFrom       startTime;
startTime       0;
stopAt          endTime;
endTime         %d;
deltaT          1;
writeControl    timeStep;
writeInterval   100;
`, app, maxIter)
	if err := os.WriteFile(filepath.Join(sysDir, "controlDict"), []byte(controlDict), 0o644); err != nil {
		return "", err
	}
	return spec.WorkDir, nil
}

// ParseSU2HistoryCSV parses SU2 history.csv residual & aerodynamic coefficient histories.
func ParseSU2HistoryCSV(r io.Reader) ([]ResidualSample, error) {
	sc := bufio.NewScanner(r)
	var samples []ResidualSample
	headerIdx := map[string]int{}
	lineNum := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "%") {
			continue
		}
		cols := strings.Split(line, ",")
		if lineNum == 0 {
			for i, c := range cols {
				key := strings.Trim(strings.TrimSpace(c), `"`)
				headerIdx[key] = i
			}
			lineNum++
			continue
		}
		getF := func(keys ...string) float64 {
			for _, k := range keys {
				if idx, ok := headerIdx[k]; ok && idx < len(cols) {
					v, err := strconv.ParseFloat(strings.TrimSpace(cols[idx]), 64)
					if err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
						return v
					}
				}
			}
			return 0
		}
		iter := int(getF("Inner_Iter", "Time_Iter", "Iteration"))
		samples = append(samples, ResidualSample{
			Iter:   iter,
			RmsRho: getF("rms[Rho]", "Res_Flow[0]"),
			RmsMom: getF("rms[RhoU]", "Res_Flow[1]"),
			RmsE:   getF("rms[RhoE]", "Res_Flow[4]"),
			CL:     getF("CL"),
			CD:     getF("CD"),
			CM:     getF("CMz", "CMy", "CM"),
		})
		lineNum++
	}
	return samples, sc.Err()
}

// ParseSurfaceCSV parses a surface CSV (x,y,z,Cp,Cf,Mach) into aero.AeroFieldMesh.
func ParseSurfaceCSV(r io.Reader) (*aero.AeroFieldMesh, error) {
	sc := bufio.NewScanner(r)
	mesh := &aero.AeroFieldMesh{}
	headerIdx := map[string]int{}
	lineNum := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		cols := strings.Split(line, ",")
		if lineNum == 0 {
			for i, c := range cols {
				headerIdx[strings.Trim(strings.TrimSpace(c), `"`)] = i
			}
			lineNum++
			continue
		}
		getF := func(keys ...string) float32 {
			for _, k := range keys {
				if idx, ok := headerIdx[k]; ok && idx < len(cols) {
					v, err := strconv.ParseFloat(strings.TrimSpace(cols[idx]), 64)
					if err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
						return float32(v)
					}
				}
			}
			return 0
		}
		mesh.Positions = append(mesh.Positions, getF("x", "Points:0"), getF("y", "Points:1"), getF("z", "Points:2"))
		mesh.Cp = append(mesh.Cp, getF("Pressure_Coefficient", "Cp"))
		mesh.Cf = append(mesh.Cf, getF("Skin_Friction_Coefficient", "Cf"))
		mesh.MachLocal = append(mesh.MachLocal, getF("Mach", "MachLocal"))
		lineNum++
	}
	return mesh, sc.Err()
}

func sanitizeCFDToken(s string) string {
	for i, r := range s {
		if r < 0x20 || r == 0x7f {
			return strings.TrimSpace(s[:i])
		}
	}
	return strings.TrimSpace(s)
}

func validateCFDFloats(spec CFDCaseSpec) error {
	for _, v := range [11]float64{
		spec.Mach, spec.AlphaRad, spec.BetaRad, spec.Re,
		spec.Atmo.T, spec.Atmo.P,
		spec.Ref.SRef, spec.Ref.CRef,
		spec.Ref.MRCCAD.X, spec.Ref.MRCCAD.Y, spec.Ref.MRCCAD.Z,
	} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("cfd: non-finite case parameter")
		}
	}
	return nil
}

package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appmesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

func TestCrossAppCosimEndToEndRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tmp := t.TempDir()
	sockPath := filepath.Join(tmp, "cosim.sock")
	regDir := filepath.Join(tmp, "registry")

	apertureMesh, err := busbridge.JoinLiveMesh(ctx, busbridge.LiveMeshOptions{
		SocketPath:        sockPath,
		RegistryDir:       regDir,
		Version:           "1.0.0",
		DisableAutoLaunch: true,
	})
	if err != nil {
		t.Fatalf("JoinLiveMesh(aperture): %v", err)
	}
	defer apertureMesh.Close()

	tracePeer, err := appmesh.Join(ctx, appmesh.Options{
		SocketPath:        sockPath,
		RegistryDir:       regDir,
		DisableAutoLaunch: true,
		Manifest: appmesh.AppManifest{
			AppID:       "trace",
			DisplayName: "Nullpunkt Trace",
			Version:     "1.0.0",
			Domain:      "electronics",
		},
	})
	if err != nil {
		t.Fatalf("appmesh.Join(trace): %v", err)
	}
	defer tracePeer.Close()

	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	ctrl.AttachLiveMesh(apertureMesh)

	envCh := make(chan busbridge.AirframeEnvPayload, 4)
	tracePeer.OnStateUpdate(busbridge.TopicAirframeEnvV1, func(upd appmesh.StateUpdate) {
		var env busbridge.AirframeEnvPayload
		if err := json.Unmarshal(upd.Payload, &env); err == nil {
			select {
			case envCh <- env:
			default:
			}
		}
	})

	hilFeedbackCh := make(chan busbridge.HILTelemetryPayload, 4)
	tracePeer.OnStateUpdate(busbridge.TopicHILTelemetryV1, func(upd appmesh.StateUpdate) {
		var pkt busbridge.HILTelemetryPayload
		if err := json.Unmarshal(upd.Payload, &pkt); err == nil && pkt.Direction == busbridge.HILDirectionApertureToTrace {
			select {
			case hilFeedbackCh <- pkt:
			default:
			}
		}
	})

	harnessDone := make(chan struct{}, 1)
	apertureMesh.SetHarnessLiveHandler(func(payload busbridge.AirframeHarnessPayload) {
		if err := ctrl.ApplySyncedHarness(payload, "trace-live"); err == nil {
			select {
			case harnessDone <- struct{}{}:
			default:
			}
		}
	})
	hilDone := make(chan struct{}, 1)
	apertureMesh.SetHILTelemetryHandler(func(pkt busbridge.HILTelemetryPayload) {
		ctrl.ApplyLiveHILCommand(pkt)
		select {
		case hilDone <- struct{}{}:
		default:
		}
	})
	boardDone := make(chan struct{}, 1)
	apertureMesh.SetBoardLiveHandler(func(bp mechatronics.BoardPackage) {
		if err := ctrl.ApplySyncedBoard(bp, "trace-live"); err == nil {
			select {
			case boardDone <- struct{}{}:
			default:
			}
		}
	})

	// 1. Backward-compatible .np-board sync still works.
	bp := mechatronics.DefaultFlightControllerBoard()
	bp.ID = "fc_cosim_v1"
	if _, err := tracePeer.PublishState(ctx, "np-board", bp.ID, bp); err != nil {
		t.Fatalf("PublishState(np-board): %v", err)
	}
	select {
	case <-boardDone:
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for .np-board sync")
	}

	// 2. Trace -> Aperture 3D avionics harness sync (aperture-harness/v1).
	ctrl.mu.RLock()
	beforeMassKg := ctrl.LiveMass.MassKg
	ctrl.mu.RUnlock()
	harness := busbridge.AirframeHarnessPayload{
		SchemaVersion:     busbridge.TopicApertureHarnessV1,
		SystemID:          "np-avionics-uav-v1",
		SystemName:        "Nullpunkt Tactical UAV Avionics Suite",
		Vehicle:           "NP-X14",
		TotalHarnessMassG: 215.4,
		TotalSystemMassG:  1120.0,
		Boards: []busbridge.AirframeBoardMount{
			{BoardID: "FC-H7", Name: "Flight Controller", BayID: "fwd_bay", PositionMM: busbridge.HarnessVec3MM{X: 0, Y: 0, Z: 0}, MassG: 48.0},
			{BoardID: "PDB-28V", Name: "Power Dist", BayID: "fwd_bay", PositionMM: busbridge.HarnessVec3MM{X: 120, Y: 0, Z: -10}, MassG: 72.0},
		},
		Bundles: []busbridge.AirframeBundle3D{
			{
				LinkID:          "L-PWR-28V",
				FromBoardID:     "PDB-28V",
				ToBoardID:       "FC-H7",
				Protocol:        "POWER_28V",
				SignalClass:     "power",
				AWG:             14,
				ConductorCount:  2,
				OuterDiameterMM: 7.4,
				MassG:           128.0,
				Waypoints3D: []busbridge.HarnessVec3MM{
					{X: 120, Y: 0, Z: -10},
					{X: 60, Y: 25, Z: 12},
					{X: 0, Y: 0, Z: 0},
				},
			},
			{
				LinkID:          "L-CAN-1",
				FromBoardID:     "FC-H7",
				ToBoardID:       "PDB-28V",
				Protocol:        "DRONECAN",
				SignalClass:     "data",
				AWG:             22,
				ConductorCount:  4,
				Shielded:        true,
				OuterDiameterMM: 5.2,
				MassG:           87.4,
				Waypoints3D: []busbridge.HarnessVec3MM{
					{X: 0, Y: -15, Z: 5},
					{X: 60, Y: -30, Z: 15},
					{X: 120, Y: -10, Z: -5},
				},
			},
		},
	}
	if _, err := tracePeer.PublishState(ctx, busbridge.TopicApertureHarnessV1, harness.SystemID, harness); err != nil {
		t.Fatalf("PublishState(aperture-harness/v1): %v", err)
	}
	select {
	case <-harnessDone:
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for aperture-harness/v1 sync")
	}

	snap := ctrl.SyncedBoardSnapshot()
	if snap.HarnessMassG < 215.0 || snap.HarnessBundleCount != 2 {
		t.Fatalf("unexpected synced harness state: mass=%.2f bundles=%d", snap.HarnessMassG, snap.HarnessBundleCount)
	}
	ctrl.mu.RLock()
	afterMassKg := ctrl.LiveMass.MassKg
	ctrl.mu.RUnlock()
	if afterMassKg <= beforeMassKg {
		t.Fatalf("expected harness mass to increase airframe mass: before=%.4f after=%.4f", beforeMassKg, afterMassKg)
	}
	sc := ctrl.Scene()
	if sc == nil {
		t.Fatal("expected non-nil 3D scene after harness sync")
	}
	harnessMeshes, pcbMeshes := 0, 0
	for _, part := range sc.HardwareParts {
		if part.Role == "avionics_harness" && part.Mesh != nil && part.Mesh.TriangleCount() > 0 {
			harnessMeshes++
		}
		if part.Role == "avionics_pcb" && part.Mesh != nil && part.Mesh.TriangleCount() > 0 {
			pcbMeshes++
		}
	}
	if harnessMeshes != 2 || pcbMeshes != 2 {
		t.Fatalf("expected 2 3D harness wire bundles and 2 mounted PCBs in scene, got harness=%d pcb=%d", harnessMeshes, pcbMeshes)
	}

	// 3. Aperture -> Trace avionics bay envelope & flight condition (airframe-env/v1).
	ctrl.SetBayEnvelopeMM(200.0, 140.0, 8.5)
	ctrl.SetFlightConditionForEnv(20.0, 0.85, 35.0, 0.25)
	if _, err := ctrl.PublishAirframeEnvToTraceSync(ctx); err != nil {
		t.Fatalf("PublishAirframeEnvToTraceSync: %v", err)
	}
	select {
	case env := <-envCh:
		if env.BayRoofHeightMM != 8.5 || env.AltitudeKM != 20.0 {
			t.Fatalf("unexpected airframe-env/v1 payload: %+v", env)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for airframe-env/v1 on trace peer")
	}

	// 4. Closed-loop Virtual HIL shoot-through fault propagation (hil-telemetry/v1).
	hilCmd := busbridge.HILTelemetryPayload{
		SchemaVersion: busbridge.TopicHILTelemetryV1,
		Direction:     busbridge.HILDirectionTraceToAperture,
		SourceApp:     "trace",
		BoardID:       bp.ID,
		Arch:          "thumb2",
		Seq:           1,
		Throttle:      0.8,
		Aileron:       0.25,
		Elevator:      0.30,
		Rudder:        0.05,
		FaultActive:   true,
		FaultKind:     "SHOOT_THROUGH",
		PeakJunctionC: 164.2,
		PeakCurrentA:  210.0,
	}
	if _, err := tracePeer.PublishState(ctx, busbridge.TopicHILTelemetryV1, hilCmd.BoardID, hilCmd); err != nil {
		t.Fatalf("PublishState(hil-telemetry/v1): %v", err)
	}
	select {
	case <-hilDone:
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for hil-telemetry/v1 on aperture")
	}

	snapAfterHIL := ctrl.SyncedBoardSnapshot()
	if !snapAfterHIL.HILFaultActive || snapAfterHIL.HILBusVoltV >= 24.0 || snapAfterHIL.HILActuatorAuthority >= 0.5 {
		t.Fatalf("expected shoot-through 28V bus sag & authority drop, got Vbus=%.2f auth=%.2f fault=%v",
			snapAfterHIL.HILBusVoltV, snapAfterHIL.HILActuatorAuthority, snapAfterHIL.HILFaultActive)
	}
	select {
	case fb := <-hilFeedbackCh:
		if fb.Direction != busbridge.HILDirectionApertureToTrace || fb.BusVoltageV >= 24.0 || fb.AltitudeM < 19000 {
			t.Fatalf("unexpected 6-DOF HIL feedback: %+v", fb)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for aperture->trace 6-DOF HIL feedback")
	}
}

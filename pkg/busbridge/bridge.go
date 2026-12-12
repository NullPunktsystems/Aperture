// Package busbridge delegates Aperture's Unix IPC bus, zero-daemon appmesh,
// .np-board hot-reload, wire-harness/bay-env co-simulation, and HIL telemetry
// to Gongjang-core/pkg/appmesh/busbridge.
package busbridge

import corebb "github.com/NullPunktsystems/Gongjang-core/pkg/appmesh/busbridge"

const (
	TopicApertureHarnessV1      = corebb.TopicApertureHarnessV1
	TopicAirframeEnvV1          = corebb.TopicAirframeEnvV1
	TopicHILTelemetryV1         = corebb.TopicHILTelemetryV1
	HILDirectionTraceToAperture = corebb.HILDirectionTraceToAperture
	HILDirectionApertureToTrace = corebb.HILDirectionApertureToTrace
)

type (
	BoardHotReloadHandler  = corebb.BoardHotReloadHandler
	Bridge                 = corebb.Bridge
	LiveMeshOptions        = corebb.LiveMeshOptions
	LiveMesh               = corebb.LiveMesh
	HarnessVec3MM          = corebb.HarnessVec3MM
	HarnessEulerDeg        = corebb.HarnessEulerDeg
	AirframeBoardMount     = corebb.AirframeBoardMount
	AirframeBundle3D       = corebb.AirframeBundle3D
	AirframeHarnessPayload = corebb.AirframeHarnessPayload
	AirframeEnvPayload     = corebb.AirframeEnvPayload
	HILTelemetryPayload    = corebb.HILTelemetryPayload
)

var (
	Connect              = corebb.Connect
	ConnectIfAvailable   = corebb.ConnectIfAvailable
	DefaultApertureMenus = corebb.DefaultApertureMenus
	JoinLiveMesh         = corebb.JoinLiveMesh
	ValidateAirframeEnv  = corebb.ValidateAirframeEnv
	ValidateHILTelemetry = corebb.ValidateHILTelemetry
	CloneHarnessPayload  = corebb.CloneHarnessPayload
)

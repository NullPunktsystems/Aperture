// Platform viewport backend selection and desktop packaging manifests for Aperture,
// delegated to Gongjang-core/pkg/render/backendprobe.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/fastjson"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/backendprobe"
)

const (
	RenderBackendVulkan = backendprobe.RenderBackendVulkan
	RenderBackendMetal  = backendprobe.RenderBackendMetal
	RenderBackendD3D11  = backendprobe.RenderBackendD3D11
	RenderBackendSWRast = backendprobe.RenderBackendSWRast

	EnvRenderBackendOverride = backendprobe.EnvRenderBackendOverride
	EnvDisableVulkan         = backendprobe.EnvDisableVulkan
)

type (
	BackendCapabilityReport = backendprobe.BackendCapabilityReport
	BackendProbe            = backendprobe.BackendProbe
	BackendProbeFunc        = backendprobe.BackendProbeFunc
	MultiBackendProbe       = backendprobe.MultiBackendProbe
	RenderBackendSelection  = backendprobe.RenderBackendSelection
	FileAssociationSpec     = backendprobe.FileAssociationSpec
	PackagingManifest       = backendprobe.PackagingManifest
)

var (
	DefaultPlatformBackendProbe = backendprobe.DefaultPlatformBackendProbe
	SelectDefaultRenderBackend  = backendprobe.SelectDefaultRenderBackend
	SelectHostRenderBackend     = backendprobe.SelectHostRenderBackend
	SelectRenderBackend         = backendprobe.SelectRenderBackend
)

func InstantiateDefaultRenderBackend() panels.ViewportBackendResolution {
	return panels.ResolveViewportBackend(
		runtime.GOOS,
		os.Getenv(EnvRenderBackendOverride),
		panels.DefaultViewportBackendFactory(),
	)
}

func aperturePackagingSpec() backendprobe.PackagingAppSpec {
	return backendprobe.PackagingAppSpec{
		AppName:             "Aperture",
		Vendor:              "Nullpunkt Systems",
		BundleID:            "systems.nullpunkt.aperture",
		Executable:          "aperture",
		GenericName:         "Aerospace Engineering IDE",
		Comment:             "Deterministic aerospace CAD, aerodynamics, and flight simulation IDE",
		Icon:                "systems.nullpunkt.aperture",
		Categories:          "Engineering;Science;Graphics;3DGraphics;",
		StartupWMClass:      "Aperture",
		WindowsIdentityName: "NullpunktSystems.Aperture",
		WindowsAppID:        "Aperture",
		WindowsAssociation:  "aperture-files",
		WindowsLogo:         "Assets\\StoreLogo.png",
		WindowsSquare150:    "Assets\\Square150x150Logo.png",
		WindowsSquare44:     "Assets\\Square44x44Logo.png",
		BackgroundColor:     "#131415",
		PrimaryProjectExt:   ".aperture",
		PrimaryProjectUTI:   "systems.nullpunkt.aperture.project",
		RequiredExtensions:  []string{".aperture", ".dat", ".eng", ".rse", ".step", ".stp", ".stl", ".vsp3"},
		Associations: []FileAssociationSpec{
			{Extension: ".aperture", MIMEType: "application/vnd.nullpunkt.aperture", UTIType: "systems.nullpunkt.aperture.project", Role: "Editor", Description: "Aperture Aerospace Project"},
			{Extension: ".dat", MIMEType: "application/vnd.nullpunkt.airfoil-dat", UTIType: "systems.nullpunkt.aperture.airfoil-dat", Role: "Viewer", Description: "Selig or Lednicer Airfoil Coordinates"},
			{Extension: ".eng", MIMEType: "application/vnd.nullpunkt.rocket-eng", UTIType: "systems.nullpunkt.aperture.motor-eng", Role: "Viewer", Description: "RASP Rocket Motor Thrust Curve"},
			{Extension: ".rse", MIMEType: "application/vnd.nullpunkt.rocket-rse+xml", UTIType: "systems.nullpunkt.aperture.motor-rse", Role: "Viewer", Description: "RockSim Rocket Motor Definition"},
			{Extension: ".step", MIMEType: "model/step", UTIType: "systems.nullpunkt.aperture.step", Role: "Viewer", Description: "ISO 10303-21 STEP CAD Geometry"},
			{Extension: ".stp", MIMEType: "model/step", UTIType: "systems.nullpunkt.aperture.step", Role: "Viewer", Description: "ISO 10303-21 STEP CAD Geometry"},
			{Extension: ".stl", MIMEType: "model/stl", UTIType: "systems.nullpunkt.aperture.stl", Role: "Viewer", Description: "Stereolithography Triangle Mesh"},
			{Extension: ".vsp3", MIMEType: "application/vnd.openvsp.vsp3+xml", UTIType: "systems.nullpunkt.aperture.vsp3", Role: "Viewer", Description: "OpenVSP Aircraft Geometry"},
		},
	}
}

func PackagingManifestForTarget(goos, goarch, version string) (PackagingManifest, error) {
	return backendprobe.PackagingManifestForTarget(aperturePackagingSpec(), goos, goarch, version)
}

func ValidatePackagingManifest(m PackagingManifest) error {
	return backendprobe.ValidatePackagingManifest(aperturePackagingSpec(), m)
}

func EmitPackagingManifestFiles(goos, goarch, version, outDir string) (PackagingManifest, error) {
	m, err := PackagingManifestForTarget(goos, goarch, version)
	if err != nil {
		return PackagingManifest{}, err
	}
	if strings.TrimSpace(outDir) == "" {
		return PackagingManifest{}, errors.New("packaging: outDir must not be empty")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return PackagingManifest{}, fmt.Errorf("packaging: mkdir %s: %w", outDir, err)
	}
	rawJSON, err := fastjson.MarshalIndent(m, "", "  ")
	if err != nil {
		return PackagingManifest{}, fmt.Errorf("packaging: marshal manifest: %w", err)
	}
	rawJSON = append(rawJSON, '\n')
	if err := os.WriteFile(filepath.Join(outDir, "packaging-manifest.json"), rawJSON, 0o644); err != nil {
		return PackagingManifest{}, err
	}
	switch m.TargetOS {
	case "linux":
		if err := os.WriteFile(filepath.Join(outDir, "systems.nullpunkt.aperture.desktop"), []byte(m.LinuxDesktopEntry), 0o644); err != nil {
			return PackagingManifest{}, err
		}
		if err := os.WriteFile(filepath.Join(outDir, "systems.nullpunkt.aperture.xml"), []byte(m.LinuxMimeXML), 0o644); err != nil {
			return PackagingManifest{}, err
		}
	case "darwin":
		if err := os.WriteFile(filepath.Join(outDir, "Info.plist"), []byte(m.MacOSInfoPlist), 0o644); err != nil {
			return PackagingManifest{}, err
		}
	case "windows":
		if err := os.WriteFile(filepath.Join(outDir, "AppxManifest.xml"), []byte(m.WindowsAppxManifest), 0o644); err != nil {
			return PackagingManifest{}, err
		}
	}
	return m, nil
}

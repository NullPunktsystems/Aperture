package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpu_d3d11"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpu_metal"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
)

// Canonical cross-platform GPU and CPU viewport render backend identifiers (#149).
const (
	RenderBackendVulkan = "vulkan"
	RenderBackendMetal  = "metal"
	RenderBackendD3D11  = "d3d11"
	RenderBackendSWRast = "swrast"

	EnvRenderBackendOverride = "NULLPUNKT_RENDER_BACKEND"
)

// BackendCapabilityReport mirrors Gongjang-core's gpu_metal, gpu_d3d11, and
// gpuvk capability reports for cross-platform viewport selection.
type BackendCapabilityReport struct {
	BackendID         string `json:"backend_id"`
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	HardwareAvailable bool   `json:"hardware_available"`
	DeviceName        string `json:"device_name,omitempty"`
	DriverInfo        string `json:"driver_info,omitempty"`
	MSAA              int    `json:"msaa,omitempty"`
	FallbackBackend   string `json:"fallback_backend,omitempty"`
	Reason            string `json:"reason,omitempty"`
}

// BackendProbe queries hardware render capabilities for a candidate backend ID
// ("vulkan", "metal", or "d3d11") via Gongjang-core v1.30.0 capability probes.
type BackendProbe interface {
	ProbeCapabilities(backendID string) BackendCapabilityReport
}

// BackendProbeFunc adapts a plain function to BackendProbe.
type BackendProbeFunc func(backendID string) BackendCapabilityReport

// ProbeCapabilities implements BackendProbe.
func (f BackendProbeFunc) ProbeCapabilities(backendID string) BackendCapabilityReport {
	if f == nil {
		return BackendCapabilityReport{
			BackendID:         backendID,
			HardwareAvailable: false,
			FallbackBackend:   RenderBackendSWRast,
			Reason:            "no capability probe registered",
		}
	}
	return f(backendID)
}

// MultiBackendProbe dispatches capability probes to per-backend callbacks
// (e.g. Vulkan on Linux, Metal on macOS, Direct3D 11 on Windows).
type MultiBackendProbe struct {
	Vulkan func() BackendCapabilityReport
	Metal  func() BackendCapabilityReport
	D3D11  func() BackendCapabilityReport
}

// ProbeCapabilities implements BackendProbe for all three hardware backends.
func (m MultiBackendProbe) ProbeCapabilities(backendID string) BackendCapabilityReport {
	switch normalizeBackendToken(backendID) {
	case RenderBackendVulkan:
		if m.Vulkan != nil {
			return m.Vulkan()
		}
	case RenderBackendMetal:
		if m.Metal != nil {
			return m.Metal()
		}
	case RenderBackendD3D11:
		if m.D3D11 != nil {
			return m.D3D11()
		}
	}
	return BackendCapabilityReport{
		BackendID:         normalizeBackendToken(backendID),
		HardwareAvailable: false,
		FallbackBackend:   RenderBackendSWRast,
		Reason:            fmt.Sprintf("backend %q probe not linked", backendID),
	}
}

// RenderBackendSelection captures the resolved runtime viewport backend and status label.
type RenderBackendSelection struct {
	OS                  string                  `json:"os"`
	Arch                string                  `json:"arch"`
	RequestedBackend    string                  `json:"requested_backend"`
	SelectedBackend     string                  `json:"selected_backend"`
	HardwareAccelerated bool                    `json:"hardware_accelerated"`
	IsFallback          bool                    `json:"is_fallback"`
	DeviceName          string                  `json:"device_name,omitempty"`
	DriverInfo          string                  `json:"driver_info,omitempty"`
	MSAA                int                     `json:"msaa,omitempty"`
	StatusLabel         string                  `json:"status_label"`
	Reason              string                  `json:"reason,omitempty"`
	Report              BackendCapabilityReport `json:"report"`
}

// DefaultPlatformBackendProbe binds Gongjang-core v1.30.0 cross-OS capability probes
// (gpuvk on Linux, gpu_metal on macOS, gpu_d3d11 on Windows) into a MultiBackendProbe.
func DefaultPlatformBackendProbe() MultiBackendProbe {
	return MultiBackendProbe{
		Vulkan: func() BackendCapabilityReport {
			disabled := strings.TrimSpace(os.Getenv("NULLPUNKT_DISABLE_VULKAN"))
			if disabled == "1" || strings.EqualFold(disabled, "true") {
				return BackendCapabilityReport{
					BackendID:         RenderBackendVulkan,
					OS:                runtime.GOOS,
					Arch:              runtime.GOARCH,
					HardwareAvailable: false,
					FallbackBackend:   RenderBackendSWRast,
					Reason:            "disabled via NULLPUNKT_DISABLE_VULKAN",
				}
			}
			avail := gpuvk.Available()
			reason := ""
			if !avail {
				reason = "hardware Vulkan ICD unavailable"
			}
			return BackendCapabilityReport{
				BackendID:         RenderBackendVulkan,
				OS:                runtime.GOOS,
				Arch:              runtime.GOARCH,
				HardwareAvailable: avail,
				MSAA:              4,
				FallbackBackend:   RenderBackendSWRast,
				Reason:            reason,
			}
		},
		Metal: func() BackendCapabilityReport {
			rep := gpu_metal.ProbeCapabilities()
			return BackendCapabilityReport{
				BackendID:         rep.Backend,
				OS:                rep.GOOS,
				Arch:              rep.GOARCH,
				HardwareAvailable: rep.HardwareAvailable,
				DeviceName:        rep.DeviceName,
				DriverInfo:        rep.DriverInfo,
				MSAA:              rep.PreferredMSAA,
				FallbackBackend:   rep.FallbackBackend,
				Reason:            rep.Reason,
			}
		},
		D3D11: func() BackendCapabilityReport {
			rep := gpu_d3d11.ProbeCapabilities()
			return BackendCapabilityReport{
				BackendID:         rep.Backend,
				OS:                rep.GOOS,
				Arch:              rep.GOARCH,
				HardwareAvailable: rep.HardwareAvailable,
				DeviceName:        rep.DeviceName,
				DriverInfo:        rep.DriverInfo,
				MSAA:              rep.PreferredMSAA,
				FallbackBackend:   rep.FallbackBackend,
				Reason:            rep.Reason,
			}
		},
	}
}

// SelectDefaultRenderBackend resolves the host render backend using Gongjang-core v1.30.0
// hardware capability probes (gpuvk, gpu_metal, gpu_d3d11) with deterministic swrast fallback.
func SelectDefaultRenderBackend() RenderBackendSelection {
	return SelectHostRenderBackend(DefaultPlatformBackendProbe())
}

// InstantiateDefaultRenderBackend resolves and instantiates the active OS viewport
// renderer (gpuvk on Linux, gpu_metal.NewWithFallback on macOS, gpu_d3d11.NewWithFallback
// on Windows) via panels.ResolveViewportBackend.
func InstantiateDefaultRenderBackend() panels.ViewportBackendResolution {
	return panels.ResolveViewportBackend(
		runtime.GOOS,
		os.Getenv(EnvRenderBackendOverride),
		panels.DefaultViewportBackendFactory(),
	)
}

// SelectHostRenderBackend resolves the active host OS/Arch render backend using
// runtime.GOOS, runtime.GOARCH, and NULLPUNKT_RENDER_BACKEND.
func SelectHostRenderBackend(probe BackendProbe) RenderBackendSelection {
	var fn BackendProbeFunc
	if probe != nil {
		fn = probe.ProbeCapabilities
	}
	return SelectRenderBackend(runtime.GOOS, runtime.GOARCH, os.Getenv(EnvRenderBackendOverride), fn)
}

// SelectRenderBackend deterministically selects the primary GPU backend for the target
// platform (vulkan on linux, metal on darwin, d3d11 on windows) and falls back to swrast
// when hardware acceleration is unavailable or NULLPUNKT_RENDER_BACKEND=swrast is set.
func SelectRenderBackend(goos, goarch, envOverride string, probe BackendProbeFunc) RenderBackendSelection {
	normOS := strings.ToLower(strings.TrimSpace(goos))
	normArch := strings.ToLower(strings.TrimSpace(goarch))
	override := normalizeBackendToken(envOverride)

	native := nativeHardwareBackendForOS(normOS)
	requested := native
	if override != "" {
		requested = override
	}

	// Explicit CPU software rasterizer request.
	if override == RenderBackendSWRast {
		rep := BackendCapabilityReport{
			BackendID:         RenderBackendSWRast,
			OS:                normOS,
			Arch:              normArch,
			HardwareAvailable: false,
			Reason:            "forced software rasterizer via NULLPUNKT_RENDER_BACKEND=swrast",
		}
		return RenderBackendSelection{
			OS:                  normOS,
			Arch:                normArch,
			RequestedBackend:    RenderBackendSWRast,
			SelectedBackend:     RenderBackendSWRast,
			HardwareAccelerated: false,
			IsFallback:          false,
			StatusLabel:         "CPU: swrast",
			Reason:              rep.Reason,
			Report:              rep,
		}
	}

	// Unknown override value or unsupported OS without a hardware backend.
	if requested != RenderBackendVulkan && requested != RenderBackendMetal && requested != RenderBackendD3D11 {
		reason := fmt.Sprintf("no hardware backend defined for os=%q", normOS)
		isFallback := false
		if override != "" && override != RenderBackendSWRast {
			reason = fmt.Sprintf("unrecognized NULLPUNKT_RENDER_BACKEND=%q; falling back to swrast", strings.TrimSpace(envOverride))
			isFallback = true
		}
		rep := BackendCapabilityReport{
			BackendID:         requested,
			OS:                normOS,
			Arch:              normArch,
			HardwareAvailable: false,
			FallbackBackend:   RenderBackendSWRast,
			Reason:            reason,
		}
		label := "CPU: swrast"
		if isFallback {
			label = "CPU: swrast (fallback)"
		}
		return RenderBackendSelection{
			OS:                  normOS,
			Arch:                normArch,
			RequestedBackend:    requested,
			SelectedBackend:     RenderBackendSWRast,
			HardwareAccelerated: false,
			IsFallback:          isFallback,
			StatusLabel:         label,
			Reason:              reason,
			Report:              rep,
		}
	}

	// Guard cross-OS exclusives before probing (Metal requires darwin; D3D11 requires windows).
	if !backendCompatibleWithOS(requested, normOS) {
		reason := fmt.Sprintf("%s backend is unavailable on %s", requested, normOS)
		rep := BackendCapabilityReport{
			BackendID:         requested,
			OS:                normOS,
			Arch:              normArch,
			HardwareAvailable: false,
			FallbackBackend:   RenderBackendSWRast,
			Reason:            reason,
		}
		return RenderBackendSelection{
			OS:                  normOS,
			Arch:                normArch,
			RequestedBackend:    requested,
			SelectedBackend:     RenderBackendSWRast,
			HardwareAccelerated: false,
			IsFallback:          true,
			StatusLabel:         fmt.Sprintf("%s -> swrast fallback", backendDisplayName(requested)),
			Reason:              reason,
			Report:              rep,
		}
	}

	var rep BackendCapabilityReport
	if probe != nil {
		rep = probe(requested)
	} else {
		rep = BackendCapabilityReport{
			BackendID:         requested,
			OS:                normOS,
			Arch:              normArch,
			HardwareAvailable: false,
			FallbackBackend:   RenderBackendSWRast,
			Reason:            "hardware capability probe unavailable",
		}
	}
	if rep.BackendID == "" {
		rep.BackendID = requested
	}
	if rep.OS == "" {
		rep.OS = normOS
	}
	if rep.Arch == "" {
		rep.Arch = normArch
	}

	if rep.HardwareAvailable {
		msaa := rep.MSAA
		if msaa <= 0 {
			msaa = 4
		}
		dev := strings.TrimSpace(rep.DeviceName)
		disp := backendDisplayName(requested)
		status := fmt.Sprintf("%s (%dx MSAA)", disp, msaa)
		if dev != "" {
			status = fmt.Sprintf("%s: %s (%dx MSAA)", disp, dev, msaa)
		}
		return RenderBackendSelection{
			OS:                  normOS,
			Arch:                normArch,
			RequestedBackend:    requested,
			SelectedBackend:     requested,
			HardwareAccelerated: true,
			IsFallback:          false,
			DeviceName:          dev,
			DriverInfo:          strings.TrimSpace(rep.DriverInfo),
			MSAA:                msaa,
			StatusLabel:         status,
			Reason:              strings.TrimSpace(rep.Reason),
			Report:              rep,
		}
	}

	reason := strings.TrimSpace(rep.Reason)
	if reason == "" {
		reason = fmt.Sprintf("%s hardware context unavailable", requested)
	}
	if rep.FallbackBackend == "" {
		rep.FallbackBackend = RenderBackendSWRast
	}
	rep.Reason = reason
	return RenderBackendSelection{
		OS:                  normOS,
		Arch:                normArch,
		RequestedBackend:    requested,
		SelectedBackend:     RenderBackendSWRast,
		HardwareAccelerated: false,
		IsFallback:          true,
		StatusLabel:         fmt.Sprintf("%s -> swrast fallback", backendDisplayName(requested)),
		Reason:              reason,
		Report:              rep,
	}
}

func normalizeBackendToken(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto", "default":
		return ""
	case "vulkan", "vk", "gpuvk":
		return RenderBackendVulkan
	case "metal", "mtl", "gpu_metal":
		return RenderBackendMetal
	case "d3d11", "dx11", "direct3d11", "gpu_d3d11":
		return RenderBackendD3D11
	case "swrast", "cpu", "software", "soft":
		return RenderBackendSWRast
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func nativeHardwareBackendForOS(goos string) string {
	switch goos {
	case "linux":
		return RenderBackendVulkan
	case "darwin":
		return RenderBackendMetal
	case "windows":
		return RenderBackendD3D11
	default:
		return RenderBackendSWRast
	}
}

func backendCompatibleWithOS(backendID, goos string) bool {
	switch backendID {
	case RenderBackendVulkan:
		return goos == "linux"
	case RenderBackendMetal:
		return goos == "darwin"
	case RenderBackendD3D11:
		return goos == "windows"
	case RenderBackendSWRast:
		return true
	default:
		return false
	}
}

func backendDisplayName(backendID string) string {
	switch backendID {
	case RenderBackendVulkan:
		return "Vulkan"
	case RenderBackendMetal:
		return "Metal"
	case RenderBackendD3D11:
		return "D3D11"
	default:
		return "CPU: swrast"
	}
}

// FileAssociationSpec describes an OS desktop file-type association for Aperture.
type FileAssociationSpec struct {
	Extension   string `json:"extension"`
	MIMEType    string `json:"mime_type"`
	UTIType     string `json:"uti_type"`
	Role        string `json:"role"`
	Description string `json:"description"`
}

// PackagingManifest holds cross-platform release packaging metadata and generated
// OS integration descriptors for Linux (.desktop/AppDir), macOS (.app Info.plist),
// and Windows (.msix AppxManifest.xml) (#149).
type PackagingManifest struct {
	TargetOS            string                `json:"target_os"`
	Arch                string                `json:"arch"`
	AppName             string                `json:"app_name"`
	Vendor              string                `json:"vendor"`
	BundleID            string                `json:"bundle_id"`
	Version             string                `json:"version"`
	Executable          string                `json:"executable"`
	DefaultBackend      string                `json:"default_backend"`
	Associations        []FileAssociationSpec `json:"associations"`
	LinuxDesktopEntry   string                `json:"linux_desktop_entry,omitempty"`
	LinuxMimeXML        string                `json:"linux_mime_xml,omitempty"`
	MacOSInfoPlist      string                `json:"macos_info_plist,omitempty"`
	WindowsAppxManifest string                `json:"windows_appx_manifest,omitempty"`
}

func canonicalFileAssociations() []FileAssociationSpec {
	return []FileAssociationSpec{
		{
			Extension:   ".aperture",
			MIMEType:    "application/vnd.nullpunkt.aperture",
			UTIType:     "systems.nullpunkt.aperture.project",
			Role:        "Editor",
			Description: "Aperture Aerospace Project",
		},
		{
			Extension:   ".dat",
			MIMEType:    "application/vnd.nullpunkt.airfoil-dat",
			UTIType:     "systems.nullpunkt.aperture.airfoil-dat",
			Role:        "Viewer",
			Description: "Selig or Lednicer Airfoil Coordinates",
		},
		{
			Extension:   ".eng",
			MIMEType:    "application/vnd.nullpunkt.rocket-eng",
			UTIType:     "systems.nullpunkt.aperture.motor-eng",
			Role:        "Viewer",
			Description: "RASP Rocket Motor Thrust Curve",
		},
		{
			Extension:   ".rse",
			MIMEType:    "application/vnd.nullpunkt.rocket-rse+xml",
			UTIType:     "systems.nullpunkt.aperture.motor-rse",
			Role:        "Viewer",
			Description: "RockSim Rocket Motor Definition",
		},
		{
			Extension:   ".step",
			MIMEType:    "model/step",
			UTIType:     "systems.nullpunkt.aperture.step",
			Role:        "Viewer",
			Description: "ISO 10303-21 STEP CAD Geometry",
		},
		{
			Extension:   ".stp",
			MIMEType:    "model/step",
			UTIType:     "systems.nullpunkt.aperture.step",
			Role:        "Viewer",
			Description: "ISO 10303-21 STEP CAD Geometry",
		},
		{
			Extension:   ".stl",
			MIMEType:    "model/stl",
			UTIType:     "systems.nullpunkt.aperture.stl",
			Role:        "Viewer",
			Description: "Stereolithography Triangle Mesh",
		},
		{
			Extension:   ".vsp3",
			MIMEType:    "application/vnd.openvsp.vsp3+xml",
			UTIType:     "systems.nullpunkt.aperture.vsp3",
			Role:        "Viewer",
			Description: "OpenVSP Aircraft Geometry",
		},
	}
}

// PackagingManifestForTarget generates and validates the release desktop packaging
// manifest for Linux, macOS, or Windows with strictly civilian Nullpunkt Systems branding.
func PackagingManifestForTarget(goos, goarch, version string) (PackagingManifest, error) {
	normOS := strings.ToLower(strings.TrimSpace(goos))
	normArch := strings.ToLower(strings.TrimSpace(goarch))
	if normArch == "" {
		normArch = "amd64"
	}
	if normArch != "amd64" && normArch != "arm64" {
		return PackagingManifest{}, fmt.Errorf("packaging: unsupported architecture %q", goarch)
	}
	ver := strings.TrimSpace(version)
	ver = strings.TrimPrefix(ver, "v")
	if ver == "" {
		ver = "1.0.0"
	}

	assocs := canonicalFileAssociations()
	m := PackagingManifest{
		TargetOS:       normOS,
		Arch:           normArch,
		AppName:        "Aperture",
		Vendor:         "Nullpunkt Systems",
		BundleID:       "systems.nullpunkt.aperture",
		Version:        ver,
		Executable:     "aperture",
		DefaultBackend: nativeHardwareBackendForOS(normOS),
		Associations:   assocs,
	}

	switch normOS {
	case "linux":
		m.LinuxDesktopEntry = renderLinuxDesktopEntry(m)
		m.LinuxMimeXML = renderLinuxMimeXML(m)
	case "darwin":
		m.MacOSInfoPlist = renderMacOSInfoPlist(m)
	case "windows":
		m.Executable = "aperture.exe"
		m.WindowsAppxManifest = renderWindowsAppxManifest(m)
	default:
		return PackagingManifest{}, fmt.Errorf("packaging: unsupported target OS %q (expected linux, darwin, or windows)", goos)
	}

	if err := ValidatePackagingManifest(m); err != nil {
		return PackagingManifest{}, err
	}
	return m, nil
}

// ValidatePackagingManifest verifies required file associations, OS manifest completeness,
// and strict civilian branding hygiene (zero internal engine leaks or banned military tokens).
func ValidatePackagingManifest(m PackagingManifest) error {
	if strings.TrimSpace(m.AppName) != "Aperture" {
		return fmt.Errorf("packaging: unexpected AppName %q", m.AppName)
	}
	if strings.TrimSpace(m.Vendor) != "Nullpunkt Systems" {
		return fmt.Errorf("packaging: unexpected Vendor %q", m.Vendor)
	}
	if strings.TrimSpace(m.BundleID) != "systems.nullpunkt.aperture" {
		return fmt.Errorf("packaging: unexpected BundleID %q", m.BundleID)
	}

	requiredExts := map[string]bool{
		".aperture": false,
		".dat":      false,
		".step":     false,
		".vsp3":     false,
	}
	for _, a := range m.Associations {
		if _, ok := requiredExts[a.Extension]; ok {
			requiredExts[a.Extension] = true
		}
		if strings.TrimSpace(a.MIMEType) == "" || strings.TrimSpace(a.UTIType) == "" {
			return fmt.Errorf("packaging: incomplete MIME/UTI mapping for %q", a.Extension)
		}
	}
	for ext, ok := range requiredExts {
		if !ok {
			return fmt.Errorf("packaging: missing required file association for %s", ext)
		}
	}

	var payload string
	switch m.TargetOS {
	case "linux":
		if !strings.Contains(m.LinuxDesktopEntry, "[Desktop Entry]") || !strings.Contains(m.LinuxDesktopEntry, "MimeType=") {
			return errors.New("packaging: invalid Linux .desktop entry")
		}
		if !strings.Contains(m.LinuxMimeXML, "<mime-info") || !strings.Contains(m.LinuxMimeXML, "*.aperture") {
			return errors.New("packaging: invalid Linux shared-mime-info XML")
		}
		payload = m.LinuxDesktopEntry + "\n" + m.LinuxMimeXML
	case "darwin":
		if !strings.Contains(m.MacOSInfoPlist, "CFBundleDocumentTypes") ||
			!strings.Contains(m.MacOSInfoPlist, "UTExportedTypeDeclarations") ||
			!strings.Contains(m.MacOSInfoPlist, "systems.nullpunkt.aperture.project") {
			return errors.New("packaging: invalid macOS Info.plist UTI configuration")
		}
		payload = m.MacOSInfoPlist
	case "windows":
		if !strings.Contains(m.WindowsAppxManifest, "uap:FileTypeAssociation") ||
			!strings.Contains(m.WindowsAppxManifest, "<uap:FileType>.aperture</uap:FileType>") {
			return errors.New("packaging: invalid Windows MSIX AppxManifest.xml")
		}
		payload = m.WindowsAppxManifest
	default:
		return fmt.Errorf("packaging: unsupported TargetOS %q", m.TargetOS)
	}

	lower := strings.ToLower(payload)
	banned := []string{
		"gong" + "jang",
		"mil-" + "dtl",
		"\u2014",
	}
	for _, tok := range banned {
		if strings.Contains(lower, tok) {
			return fmt.Errorf("packaging: forbidden token %q detected in manifest", tok)
		}
	}
	return nil
}

func renderLinuxDesktopEntry(m PackagingManifest) string {
	seen := make(map[string]bool, len(m.Associations))
	var mimes []string
	for _, a := range m.Associations {
		if !seen[a.MIMEType] {
			seen[a.MIMEType] = true
			mimes = append(mimes, a.MIMEType)
		}
	}
	return fmt.Sprintf(`[Desktop Entry]
Type=Application
Version=1.0
Name=%s
GenericName=Aerospace CAD and Flight Engineering IDE
Comment=Parametric aerospace CAD, multi-fidelity aerodynamics, and ASME Y14.5 / ISO 128 engineering blueprints by %s
Exec=%s %%F
Icon=systems.nullpunkt.aperture
Terminal=false
Categories=Science;Engineering;Graphics;3DGraphics;
MimeType=%s;
StartupWMClass=aperture
`, m.AppName, m.Vendor, m.Executable, strings.Join(mimes, ";"))
}

func renderLinuxMimeXML(m PackagingManifest) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<mime-info xmlns="http://www.freedesktop.org/standards/shared-mime-info">` + "\n")
	seen := make(map[string][]string, len(m.Associations))
	var order []FileAssociationSpec
	for _, a := range m.Associations {
		if _, exists := seen[a.MIMEType]; !exists {
			order = append(order, a)
		}
		seen[a.MIMEType] = append(seen[a.MIMEType], a.Extension)
	}
	for _, a := range order {
		fmt.Fprintf(&b, `  <mime-type type="%s">`+"\n", a.MIMEType)
		fmt.Fprintf(&b, `    <comment>%s</comment>`+"\n", a.Description)
		for _, ext := range seen[a.MIMEType] {
			fmt.Fprintf(&b, `    <glob pattern="*%s"/>`+"\n", ext)
		}
		b.WriteString("  </mime-type>\n")
	}
	b.WriteString("</mime-info>\n")
	return b.String()
}

func renderMacOSInfoPlist(m PackagingManifest) string {
	type utiGroup struct {
		spec FileAssociationSpec
		exts []string
	}
	groups := make(map[string]*utiGroup, len(m.Associations))
	var order []string
	for _, a := range m.Associations {
		g, ok := groups[a.UTIType]
		if !ok {
			g = &utiGroup{spec: a}
			groups[a.UTIType] = g
			order = append(order, a.UTIType)
		}
		g.exts = append(g.exts, strings.TrimPrefix(a.Extension, "."))
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	b.WriteString("  <key>CFBundleDevelopmentRegion</key>\n  <string>en</string>\n")
	fmt.Fprintf(&b, "  <key>CFBundleIdentifier</key>\n  <string>%s</string>\n", m.BundleID)
	fmt.Fprintf(&b, "  <key>CFBundleName</key>\n  <string>%s</string>\n", m.AppName)
	fmt.Fprintf(&b, "  <key>CFBundleDisplayName</key>\n  <string>%s</string>\n", m.AppName)
	fmt.Fprintf(&b, "  <key>CFBundleExecutable</key>\n  <string>%s</string>\n", m.Executable)
	b.WriteString("  <key>CFBundleIconFile</key>\n  <string>Aperture.icns</string>\n")
	b.WriteString("  <key>CFBundleInfoDictionaryVersion</key>\n  <string>6.0</string>\n")
	fmt.Fprintf(&b, "  <key>CFBundleShortVersionString</key>\n  <string>%s</string>\n", m.Version)
	fmt.Fprintf(&b, "  <key>CFBundleVersion</key>\n  <string>%s</string>\n", m.Version)
	b.WriteString("  <key>CFBundlePackageType</key>\n  <string>APPL</string>\n")
	b.WriteString("  <key>LSMinimumSystemVersion</key>\n  <string>12.0</string>\n")
	b.WriteString("  <key>NSHighResolutionCapable</key>\n  <true/>\n")
	b.WriteString("  <key>CFBundleDocumentTypes</key>\n  <array>\n")
	for _, uti := range order {
		g := groups[uti]
		b.WriteString("    <dict>\n")
		fmt.Fprintf(&b, "      <key>CFBundleTypeName</key>\n      <string>%s</string>\n", g.spec.Description)
		fmt.Fprintf(&b, "      <key>CFBundleTypeRole</key>\n      <string>%s</string>\n", g.spec.Role)
		b.WriteString("      <key>LSItemContentTypes</key>\n      <array>\n")
		fmt.Fprintf(&b, "        <string>%s</string>\n", g.spec.UTIType)
		b.WriteString("      </array>\n    </dict>\n")
	}
	b.WriteString("  </array>\n")
	b.WriteString("  <key>UTExportedTypeDeclarations</key>\n  <array>\n")
	for _, uti := range order {
		g := groups[uti]
		b.WriteString("    <dict>\n")
		fmt.Fprintf(&b, "      <key>UTTypeIdentifier</key>\n      <string>%s</string>\n", g.spec.UTIType)
		fmt.Fprintf(&b, "      <key>UTTypeDescription</key>\n      <string>%s</string>\n", g.spec.Description)
		b.WriteString("      <key>UTTypeConformsTo</key>\n      <array>\n        <string>public.data</string>\n      </array>\n")
		b.WriteString("      <key>UTTypeTagSpecification</key>\n      <dict>\n")
		b.WriteString("        <key>public.filename-extension</key>\n        <array>\n")
		for _, ext := range g.exts {
			fmt.Fprintf(&b, "          <string>%s</string>\n", ext)
		}
		b.WriteString("        </array>\n")
		fmt.Fprintf(&b, "        <key>public.mime-type</key>\n        <string>%s</string>\n", g.spec.MIMEType)
		b.WriteString("      </dict>\n    </dict>\n")
	}
	b.WriteString("  </array>\n</dict>\n</plist>\n")
	return b.String()
}

func renderWindowsAppxManifest(m PackagingManifest) string {
	winArch := "x64"
	if m.Arch == "arm64" {
		winArch = "arm64"
	}
	msixVer := m.Version
	if strings.Count(msixVer, ".") == 2 {
		msixVer += ".0"
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.WriteString(`<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10" xmlns:uap="http://schemas.microsoft.com/appx/manifest/uap/windows10">` + "\n")
	fmt.Fprintf(&b, `  <Identity Name="NullpunktSystems.Aperture" Publisher="CN=%s" Version="%s" ProcessorArchitecture="%s"/>`+"\n", m.Vendor, msixVer, winArch)
	b.WriteString("  <Properties>\n")
	fmt.Fprintf(&b, "    <DisplayName>%s</DisplayName>\n", m.AppName)
	fmt.Fprintf(&b, "    <PublisherDisplayName>%s</PublisherDisplayName>\n", m.Vendor)
	b.WriteString("    <Logo>Assets\\ApertureLogo.png</Logo>\n")
	b.WriteString("  </Properties>\n")
	b.WriteString("  <Applications>\n")
	fmt.Fprintf(&b, `    <Application Id="Aperture" Executable="%s" EntryPoint="Windows.FullTrustApplication">`+"\n", m.Executable)
	fmt.Fprintf(&b, `      <uap:VisualElements DisplayName="%s" Description="Parametric Aerospace CAD and Flight Engineering IDE" BackgroundColor="#131415" Square150x150Logo="Assets\Square150x150Logo.png" Square44x44Logo="Assets\Square44x44Logo.png"/>`+"\n", m.AppName)
	b.WriteString("      <Extensions>\n")
	b.WriteString("        <uap:Extension Category=\"windows.fileTypeAssociation\">\n")
	b.WriteString("          <uap:FileTypeAssociation Name=\"aperture-files\">\n")
	b.WriteString("            <uap:SupportedFileTypes>\n")
	for _, a := range m.Associations {
		fmt.Fprintf(&b, "              <uap:FileType>%s</uap:FileType>\n", a.Extension)
	}
	b.WriteString("            </uap:SupportedFileTypes>\n")
	b.WriteString("          </uap:FileTypeAssociation>\n")
	b.WriteString("        </uap:Extension>\n")
	b.WriteString("      </Extensions>\n")
	b.WriteString("    </Application>\n")
	b.WriteString("  </Applications>\n")
	b.WriteString("</Package>\n")
	return b.String()
}

// EmitPackagingManifestFiles generates the single-source packaging manifest for
// goos/goarch/version and writes the OS integration files into outDir.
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
	rawJSON, err := json.MarshalIndent(m, "", "  ")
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

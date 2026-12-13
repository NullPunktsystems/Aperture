//go:build internal_research

package scene

import (
	"embed"
	"strings"
)

//go:embed assets/*.obj.gz
var embeddedAssetsFS embed.FS

func matchResearchAssetID(id string) string {
	switch {
	case strings.Contains(id, "iwb_") || strings.Contains(id, "weapons_bay"):
		return "iwb_weapons_bay"
	case strings.Contains(id, "jassm") || strings.Contains(id, "lrasm") ||
		strings.Contains(id, "storm_shadow") || strings.Contains(id, "jsow"):
		return "jassm_cruise"
	case strings.Contains(id, "gbu39") || strings.Contains(id, "sdb"):
		return "gbu39_sdb"
	case strings.Contains(id, "jdam") || strings.Contains(id, "gbu31") ||
		strings.Contains(id, "gbu32") || strings.Contains(id, "gbu38"):
		return "jdam_gbu31"
	case strings.Contains(id, "aim120") || strings.Contains(id, "amraam"):
		return "aim120_amraam"
	case strings.Contains(id, "aim9") || strings.Contains(id, "sidewinder") ||
		strings.Contains(id, "iris_t") || strings.Contains(id, "hellfire") ||
		strings.Contains(id, "brimstone"):
		return "aim9x_sidewinder"
	case strings.Contains(id, "meteor"):
		return "meteor_bvraam"
	case strings.Contains(id, "lau128") || strings.Contains(id, "lau129") ||
		strings.Contains(id, "launch_rail") || strings.Contains(id, "wing_pylon_launcher") ||
		strings.Contains(id, "bru61"):
		return "lau128_rail"
	case strings.Contains(id, "m61") || strings.Contains(id, "vulcan") ||
		strings.Contains(id, "cannon") || strings.Contains(id, "gun"):
		return "m61a2_vulcan"
	case strings.Contains(id, "eots") || strings.Contains(id, "irst") ||
		strings.Contains(id, "flir") || strings.Contains(id, "sniper") ||
		strings.Contains(id, "legion") || strings.Contains(id, "litening"):
		return "eots_turret"
	case strings.Contains(id, "aesa") || strings.Contains(id, "apg") ||
		strings.Contains(id, "captor_e") || strings.Contains(id, "rbe2") ||
		strings.Contains(id, "satcom") || strings.Contains(id, "radar"):
		return "aesa_radar"
	case strings.Contains(id, "tailhook") || strings.Contains(id, "arrest"):
		return "tailhook_assembly"
	}
	return ""
}

func mapAssetForBuild(name string) string {
	return name
}

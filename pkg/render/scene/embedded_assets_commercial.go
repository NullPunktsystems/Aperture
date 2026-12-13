//go:build !internal_research

package scene

import "embed"

//go:embed assets/avionics_ecs_rack.obj.gz
//go:embed assets/conformal_fuel_tank.obj.gz
//go:embed assets/dorsal_speedbrake.obj.gz
//go:embed assets/drop_tank_370gal.obj.gz
//go:embed assets/eha_actuator.obj.gz
//go:embed assets/exhaust_nozzle_cd.obj.gz
//go:embed assets/fuel_manifold_pipes.obj.gz
//go:embed assets/landing_gear_heavy_bogie.obj.gz
//go:embed assets/landing_gear_main.obj.gz
//go:embed assets/landing_gear_nose.obj.gz
//go:embed assets/landing_gear_tailwheel.obj.gz
//go:embed assets/piston_prop_engine.obj.gz
//go:embed assets/pitot_intake_duct.obj.gz
//go:embed assets/turbofan_high_bpr.obj.gz
//go:embed assets/turboprop_engine.obj.gz
//go:embed assets/vtol_pegasus_turbofan.obj.gz
var embeddedAssetsFS embed.FS

func matchResearchAssetID(_ string) string {
	return ""
}

func mapAssetForBuild(name string) string {
	switch name {
	case "turbofan_afterburner", "turbofan_stealth_2d", "turbofan_tvc_3d", "ramjet_scramjet":
		return "turbofan_high_bpr"
	case "caret_inlet_duct":
		return "pitot_intake_duct"
	case "aces_ii_cockpit", "refueling_probe":
		return "avionics_ecs_rack"
	default:
		return name
	}
}

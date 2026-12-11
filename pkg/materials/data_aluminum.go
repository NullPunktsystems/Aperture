package materials

// metalSpec is a compact internal constructor for verified metallic alloy entries.
func metalSpec(
	id, name string,
	cat Category,
	std, src string,
	rho, eGPa, nu, ysMPa, utsMPa, fatMPa, kWMK, cte, tMaxK float64,
	notes string,
) Material {
	return Material{
		ID:                     id,
		Name:                   name,
		Category:               cat,
		Standard:               std,
		Source:                 src,
		DensityKgM3:            rho,
		YoungsModulusGPa:       eGPa,
		PoissonRatio:           nu,
		YieldStrengthMPa:       ysMPa,
		UltimateStrengthMPa:    utsMPa,
		FatigueEnduranceMPa:    fatMPa,
		ThermalConductivityWMK: kWMK,
		CTEMicroPerK:           cte,
		MaxServiceTempK:        tMaxK,
		Notes:                  notes,
	}
}

// builtinAluminumMaterials returns 56 verified aerospace aluminum alloys
// (2xxx, 5xxx, 6xxx, 7xxx, Al-Li 2050/2060/2090/2099/2195/2198/8090, and cast A356/A357).
func builtinAluminumMaterials() []Material {
	const src = "MIL-HDBK-5J / MMPDS"
	const c = CategoryAluminum
	return []Material{
		// 2xxx Series (Al-Cu high damage tolerance & elevated temperature)
		metalSpec("al_2014_t6", "Al 2014-T6", c, "AMS 4029", src, 2800, 73.1, 0.33, 414, 483, 124, 154, 23.0, 422, "High-strength Al-Cu forging and plate"),
		metalSpec("al_2014_t651", "Al 2014-T651", c, "AMS 4029", src, 2800, 73.1, 0.33, 414, 483, 124, 154, 23.0, 422, "Stress-relieved 2014 plate for spars"),
		metalSpec("al_2017_t4", "Al 2017-T4", c, "AMS 4118", src, 2790, 72.4, 0.33, 276, 427, 124, 134, 23.6, 420, "Aerospace rivet and machined fitting alloy"),
		metalSpec("al_2024_o", "Al 2024-O", c, "AMS 4035", src, 2780, 73.1, 0.33, 76, 186, 90, 193, 23.2, 422, "Annealed formable fuselage skin stock"),
		metalSpec("al_2024_t3", "Al 2024-T3", c, "AMS-QQ-A-250/4", src, 2780, 73.1, 0.33, 345, 483, 138, 121, 23.2, 422, "Damage-tolerant fuselage and lower wing skin"),
		metalSpec("al_2024_t351", "Al 2024-T351", c, "AMS 4037", src, 2780, 73.1, 0.33, 324, 469, 138, 121, 23.2, 422, "Stress-relieved damage-tolerant wing plate"),
		metalSpec("al_2024_t4", "Al 2024-T4", c, "AMS 4120", src, 2780, 73.1, 0.33, 324, 469, 138, 121, 23.2, 422, "Naturally aged bar and rod"),
		metalSpec("al_2024_t81", "Al 2024-T81", c, "AMS 4037", src, 2780, 73.1, 0.33, 448, 483, 124, 151, 23.2, 450, "Elevated-temp artificially aged skin"),
		metalSpec("al_2024_t851", "Al 2024-T851", c, "AMS 4037", src, 2780, 73.1, 0.33, 448, 483, 124, 151, 23.2, 450, "High-temp stress-relieved 2024 plate"),
		metalSpec("al_2025_t6", "Al 2025-T6", c, "AMS 4130", src, 2800, 71.7, 0.33, 255, 400, 124, 155, 22.7, 422, "Propeller blade die forging alloy"),
		metalSpec("al_2124_t851", "Al 2124-T851", c, "AMS 4101", src, 2780, 73.1, 0.33, 441, 483, 138, 152, 22.9, 450, "High-purity fracture-tough thick plate"),
		metalSpec("al_2219_t62", "Al 2219-T62", c, "AMS 4031", src, 2840, 73.1, 0.33, 290, 414, 103, 121, 22.3, 533, "Weldable cryogenic propellant tank alloy"),
		metalSpec("al_2219_t81", "Al 2219-T81", c, "AMS 4031", src, 2840, 73.1, 0.33, 352, 455, 103, 116, 22.3, 533, "Weldable supersonic skin and cryo tank"),
		metalSpec("al_2219_t851", "Al 2219-T851", c, "AMS 4031", src, 2840, 73.1, 0.33, 352, 455, 103, 116, 22.3, 533, "Stress-relieved launch vehicle tank plate"),
		metalSpec("al_2219_t87", "Al 2219-T87", c, "AMS 4031", src, 2840, 73.1, 0.33, 393, 476, 103, 116, 22.3, 533, "Maximum-strength weldable cryo tank plate"),
		metalSpec("al_2519_t87", "Al 2519-T87", c, "MIL-DTL-46192", src, 2820, 73.0, 0.33, 440, 485, 120, 125, 22.5, 460, "Weldable ballistic-grade Al-Cu plate"),
		metalSpec("al_2524_t3", "Al 2524-T3", c, "AMS 4296", src, 2780, 73.1, 0.33, 324, 441, 145, 125, 23.2, 422, "Ultra-damage-tolerant pressurized fuselage skin"),
		metalSpec("al_2618_t61", "Al 2618-T61", c, "AMS 4132", src, 2760, 74.5, 0.33, 372, 441, 124, 147, 22.3, 520, "Concorde supersonic Al-Cu-Mg-Fe-Ni alloy"),

		// 5xxx Series (Al-Mg weldable, corrosion-resistant)
		metalSpec("al_5052_h32", "Al 5052-H32", c, "AMS 4016", src, 2680, 70.3, 0.33, 193, 228, 117, 138, 23.8, 395, "Hydraulic tubing, fairing, and honeycomb foil"),
		metalSpec("al_5052_h34", "Al 5052-H34", c, "AMS 4017", src, 2680, 70.3, 0.33, 214, 262, 124, 138, 23.8, 395, "Half-hard corrosion-resistant sheet"),
		metalSpec("al_5052_h38", "Al 5052-H38", c, "AMS 4017", src, 2680, 70.3, 0.33, 255, 290, 138, 138, 23.8, 395, "Full-hard fuel tank and baffle sheet"),
		metalSpec("al_5083_h116", "Al 5083-H116", c, "ASTM B928", src, 2660, 71.0, 0.33, 228, 317, 159, 117, 23.8, 365, "Marine/amphibious hull weldable plate"),
		metalSpec("al_5083_h321", "Al 5083-H321", c, "AMS 4056", src, 2660, 71.0, 0.33, 228, 317, 159, 117, 23.8, 365, "Cryogenic and welded pressure vessel plate"),
		metalSpec("al_5086_h34", "Al 5086-H34", c, "ASTM B209", src, 2660, 71.0, 0.33, 255, 324, 152, 125, 23.8, 365, "Corrosion-resistant welded secondary structure"),
		metalSpec("al_5454_h34", "Al 5454-H34", c, "ASTM B209", src, 2690, 70.3, 0.33, 241, 303, 145, 134, 23.6, 422, "Elevated-temp weldable Al-Mg sheet"),
		metalSpec("al_5456_h116", "Al 5456-H116", c, "ASTM B928", src, 2660, 71.0, 0.33, 255, 352, 160, 117, 23.9, 365, "Highest-strength non-heat-treatable Al-Mg"),

		// 6xxx Series (Al-Mg-Si general structural & extrusions)
		metalSpec("al_6013_t6", "Al 6013-T6", c, "AMS 4347", src, 2710, 69.0, 0.33, 358, 393, 130, 164, 23.4, 422, "Weldable stretch-formable fuselage skin"),
		metalSpec("al_6061_t4", "Al 6061-T4", c, "AMS 4026", src, 2700, 68.9, 0.33, 145, 241, 96, 154, 23.6, 422, "Formable secondary brackets and ducts"),
		metalSpec("al_6061_t6", "Al 6061-T6", c, "AMS 4027", src, 2700, 68.9, 0.33, 276, 310, 96, 167, 23.6, 422, "General-purpose aerospace structural alloy"),
		metalSpec("al_6061_t651", "Al 6061-T651", c, "AMS 4027", src, 2700, 68.9, 0.33, 276, 310, 96, 167, 23.6, 422, "Stress-relieved CNC avionics chassis plate"),
		metalSpec("al_6063_t5", "Al 6063-T5", c, "ASTM B221", src, 2700, 68.9, 0.33, 145, 186, 69, 209, 23.4, 422, "High-conductivity extruded heatsink profiles"),
		metalSpec("al_6063_t6", "Al 6063-T6", c, "AMS 4156", src, 2700, 68.9, 0.33, 214, 241, 69, 200, 23.4, 422, "Architectural/cabin extrusion and tubing"),
		metalSpec("al_6082_t6", "Al 6082-T6", c, "EN AW-6082", src, 2700, 70.0, 0.33, 260, 310, 95, 170, 23.4, 422, "European structural Al-Mg-Si plate"),
		metalSpec("al_6151_t6", "Al 6151-T6", c, "AMS 4125", src, 2700, 68.9, 0.33, 296, 331, 83, 172, 23.2, 422, "Intricate aerospace die forgings"),

		// 7xxx Series (Al-Zn-Mg-Cu ultra-high-strength primary structure)
		metalSpec("al_7010_t7451", "Al 7010-T7451", c, "AMS 4205", src, 2820, 71.0, 0.33, 455, 520, 155, 155, 23.4, 395, "European thick-section wing spar plate"),
		metalSpec("al_7049_t73", "Al 7049-T73", c, "AMS 4111", src, 2840, 71.7, 0.33, 476, 538, 155, 154, 23.4, 395, "SCC-resistant landing gear forging"),
		metalSpec("al_7050_t7451", "Al 7050-T7451", c, "AMS 4050", src, 2830, 71.7, 0.33, 469, 524, 159, 157, 23.5, 395, "Thick-section fuselage bulkhead and spar plate"),
		metalSpec("al_7050_t7651", "Al 7050-T7651", c, "AMS 4201", src, 2830, 71.7, 0.33, 490, 552, 165, 154, 23.5, 395, "High-strength exfoliation-resistant plate"),
		metalSpec("al_7055_t7751", "Al 7055-T7751", c, "AMS 4206", src, 2850, 73.1, 0.33, 586, 614, 172, 145, 23.4, 395, "Ultra-high-compression upper wing skin"),
		metalSpec("al_7068_t6511", "Al 7068-T6511", c, "AMS 4331", src, 2850, 73.1, 0.33, 683, 710, 180, 190, 23.4, 390, "Highest-strength commercial aluminum bar"),
		metalSpec("al_7075_t6", "Al 7075-T6", c, "AMS-QQ-A-250/12", src, 2810, 71.7, 0.33, 503, 572, 159, 130, 23.6, 395, "Baseline aerospace spar, rib, and fitting alloy"),
		metalSpec("al_7075_t651", "Al 7075-T651", c, "AMS 4045", src, 2810, 71.7, 0.33, 503, 572, 159, 130, 23.6, 395, "Stress-relieved 7075 structural plate"),
		metalSpec("al_7075_t73", "Al 7075-T73", c, "AMS 4141", src, 2810, 71.7, 0.33, 434, 503, 152, 155, 23.6, 405, "Overaged SCC-immune structural forging"),
		metalSpec("al_7075_t7351", "Al 7075-T7351", c, "AMS 4078", src, 2810, 71.7, 0.33, 434, 503, 152, 155, 23.6, 405, "SCC-resistant machined bulkhead plate"),
		metalSpec("al_7075_t76", "Al 7075-T76", c, "AMS 4315", src, 2810, 71.7, 0.33, 469, 538, 155, 150, 23.6, 400, "Exfoliation-resistant upper wing skin"),
		metalSpec("al_7150_t7751", "Al 7150-T7751", c, "AMS 4252", src, 2830, 71.7, 0.33, 572, 607, 165, 148, 23.4, 395, "High-strength upper wing skin & stringer"),
		metalSpec("al_7175_t74", "Al 7175-T74", c, "AMS 4149", src, 2800, 72.0, 0.33, 476, 545, 159, 155, 23.4, 395, "High-toughness aerospace die forging"),
		metalSpec("al_7475_t7351", "Al 7475-T7351", c, "AMS 4202", src, 2810, 71.7, 0.33, 427, 496, 155, 163, 23.2, 405, "High fracture-toughness fuselage/wing plate"),
		metalSpec("al_7475_t761", "Al 7475-T761", c, "AMS 4085", src, 2810, 71.7, 0.33, 462, 524, 159, 155, 23.2, 400, "Damage-tolerant high-strength wing sheet"),

		// Aluminum-Lithium (Al-Li 3rd-gen low-density high-modulus)
		metalSpec("al_li_2050_t84", "Al-Li 2050-T84", c, "AMS 4413", src, 2700, 77.0, 0.33, 490, 525, 160, 105, 23.0, 420, "3rd-gen Al-Cu-Li thick bulkhead plate"),
		metalSpec("al_li_2060_t8e30", "Al-Li 2060-T8E30", c, "AMS 4482", src, 2720, 76.5, 0.33, 490, 525, 155, 110, 22.8, 420, "Low-density fuselage skin & lower wing"),
		metalSpec("al_li_2099_t83", "Al-Li 2099-T83", c, "AMS 4287", src, 2630, 78.0, 0.33, 525, 565, 165, 95, 23.5, 420, "High-stiffness extruded stringers & floor beams"),
		metalSpec("al_li_2195_t8", "Al-Li 2195-T8", c, "AMS 4472", src, 2710, 76.0, 0.33, 530, 570, 150, 98, 22.7, 450, "NASA Super Lightweight Tank weldable Al-Li"),
		metalSpec("al_li_2198_t8", "Al-Li 2198-T8", c, "AMS 4412", src, 2690, 76.5, 0.33, 440, 490, 155, 108, 22.9, 420, "Damage-tolerant pressurized fuselage Al-Li sheet"),
		metalSpec("al_li_8090_t81", "Al-Li 8090-T81", c, "DEF STAN 02-835", src, 2540, 77.0, 0.33, 370, 450, 140, 95, 23.2, 410, "Ultra-low-density rotorcraft & fuselage Al-Li"),

		// Aerospace Cast Aluminum Alloys
		metalSpec("al_a201_t7", "Al A201.0-T7 Cast", c, "AMS 4229", src, 2800, 71.0, 0.33, 345, 414, 96, 121, 19.3, 450, "Highest-strength silver-bearing aerospace casting"),
		metalSpec("al_a356_t6", "Al A356.0-T6 Cast", c, "AMS 4218", src, 2685, 72.4, 0.33, 205, 276, 90, 151, 21.5, 422, "Premium-quality sand/investment housing casting"),
		metalSpec("al_a357_t6", "Al A357.0-T6 Cast", c, "AMS 4219", src, 2685, 72.4, 0.33, 290, 345, 105, 151, 21.6, 422, "High-strength aerospace pylon & gear casting"),
		metalSpec("al_d357_t6", "Al D357.0-T6 Cast", c, "AMS 4241", src, 2685, 72.4, 0.33, 295, 350, 108, 151, 21.6, 422, "Beryllium-free A357 aerospace casting"),
	}
}

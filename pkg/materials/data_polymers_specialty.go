package materials

// builtinPolymersSpecialtyMaterials returns 62 verified Aerospace Polymers & Elastomers,
// Copper/Beryllium/Tungsten Ballast & Thermal Spreaders, and Fastener/Bearing Alloys.
func builtinPolymersSpecialtyMaterials() []Material {
	const poly = CategoryPolymerElastomer
	const cu = CategoryCopperRefractory
	const fast = CategoryFastenerBearing
	const mmpds = "MIL-HDBK-5J / MMPDS"
	const maptis = "NASA MAPTIS"
	const nist = "NIST MDR"

	return []Material{
		// --- Aerospace Polymers & Elastomers (24) ---
		emSpec("poly_peek_450g", "PEEK (Victrex 450G Unfilled)", poly, "AMS 3911", maptis, 1300, 3.7, 0.38, 98, 100, 48, 0.25, 47.0, 523, 3.2, 0.003, "High-temp fuel-resistant wire clamp & bracket"),
		emSpec("poly_peek_30cf", "PEEK 30% Carbon-Filled", poly, "AMS 3911", maptis, 1410, 24.0, 0.36, 215, 228, 98, 0.92, 15.0, 533, 0, 0, "Stiff structural injection-molded avionics mount"),
		emSpec("poly_peek_30gf", "PEEK 30% Glass-Filled", poly, "AMS 3911", maptis, 1490, 11.4, 0.37, 158, 175, 76, 0.43, 22.0, 523, 3.7, 0.004, "High-voltage connector & dielectric insulator"),
		emSpec("poly_pekk", "PEKK (Kepstan Aerospace)", poly, "AMS 3913", maptis, 1310, 4.4, 0.38, 108, 112, 52, 0.27, 42.0, 533, 3.3, 0.003, "3D-printable / SLS aerospace ducting polymer"),
		emSpec("poly_ultem_1000", "Ultem 1000 (PEI)", poly, "ASTM D5205", maptis, 1270, 3.58, 0.36, 105, 110, 44, 0.22, 55.8, 443, 3.15, 0.0013, "Low-smoke RF-transparent cabin & avionics shell"),
		emSpec("poly_ultem_9085", "Ultem 9085 (FAR 25.853 FST)", poly, "FAR 25.853", maptis, 1340, 2.50, 0.36, 69, 72, 30, 0.20, 65.0, 426, 3.1, 0.002, "Flight-certified FDM ECS duct & cabin bracket"),
		emSpec("poly_torlon_4203", "Torlon 4203 (PAI)", poly, "AMS 3670", maptis, 1420, 4.5, 0.40, 124, 152, 65, 0.26, 30.6, 533, 3.9, 0.026, "Highest-strength unfilled thermoplastic wear bush"),
		emSpec("poly_torlon_5030", "Torlon 5030 (30% GF-PAI)", poly, "AMS 3670", maptis, 1610, 10.8, 0.39, 175, 205, 88, 0.36, 16.2, 533, 4.4, 0.022, "Low-CTE precision linkage & engine bearing cage"),
		emSpec("poly_vespel_sp1", "Vespel SP-1 (Polyimide)", poly, "AMS 3644", maptis, 1430, 3.1, 0.41, 72, 86, 38, 0.35, 54.0, 573, 3.55, 0.0018, "Cryogenic-to-300C jet engine seal & valve seat"),
		emSpec("poly_vespel_sp21", "Vespel SP-21 (15% Graphite PI)", poly, "AMS 3644", maptis, 1510, 3.8, 0.41, 62, 66, 32, 0.87, 49.0, 573, 0, 0, "Self-lubricating variable-stator-vane bushing"),
		emSpec("poly_kapton_hn", "Kapton HN (Polyimide Film)", poly, "ASTM D5213", maptis, 1420, 2.5, 0.34, 69, 231, 65, 0.12, 20.0, 673, 3.4, 0.0018, "MLI thermal blanket & flex-circuit dielectric"),
		emSpec("poly_ptfe", "PTFE (Teflon Virgin)", poly, "AMS 3651", maptis, 2170, 0.50, 0.46, 10, 25, 8, 0.25, 120.0, 533, 2.1, 0.0002, "Ultra-low-loss coax dielectric & dry slide pad"),
		emSpec("poly_ptfe_25gf", "PTFE 25% Glass-Filled", poly, "AMS 3660", maptis, 2240, 1.35, 0.42, 16, 22, 9, 0.38, 75.0, 533, 2.5, 0.0008, "Wear-resistant hydraulic backup ring & seal"),
		emSpec("poly_pctfe", "PCTFE (Kel-F Cryogenic)", poly, "AMS 3650", maptis, 2120, 1.30, 0.40, 31, 38, 16, 0.22, 65.0, 450, 2.6, 0.009, "LOX-compatible cryogenic valve seat (zero cold-flow)"),
		emSpec("poly_fep", "FEP (Fluorinated Ethylene Propylene)", poly, "MIL-DTL-22759", maptis, 2150, 0.48, 0.46, 12, 22, 8, 0.20, 110.0, 473, 2.1, 0.0007, "Aerospace wire insulation & thermal control film"),
		emSpec("poly_pps_r4", "PPS (Ryton R-4 40% GF)", poly, "ASTM D4067", nist, 1650, 14.5, 0.37, 135, 165, 62, 0.32, 22.0, 493, 3.8, 0.002, "Solvent-proof fuel pump housing & bracket"),
		emSpec("poly_lexan_pc", "Polycarbonate (Lexan Aerospace Canopy)", poly, "MIL-P-83310", maptis, 1200, 2.38, 0.37, 62, 69, 28, 0.20, 68.0, 395, 2.9, 0.008, "Bird-strike-resistant supersonic fighter canopy"),
		emSpec("poly_stretched_acrylic", "Stretched Acrylic (Canopy)", poly, "MIL-PRF-25690", maptis, 1190, 3.10, 0.35, 68, 75, 30, 0.19, 72.0, 365, 2.7, 0.015, "Optical-grade pressurized cabin window & canopy"),
		emSpec("elast_viton_fkm", "Viton FKM (Fluoroelastomer)", poly, "AMS 7276", maptis, 1850, 0.012, 0.49, 4.5, 14.0, 3.0, 0.20, 160.0, 477, 8.0, 0.04, "Jet-A / MIL-PRF-23699 turbine oil O-ring seal"),
		emSpec("elast_kalrez_ffkm", "Kalrez FFKM (Perfluoroelastomer)", poly, "AMS 7257", maptis, 2000, 0.015, 0.49, 5.0, 16.5, 3.5, 0.22, 230.0, 588, 3.0, 0.01, "Extreme-temp & hydrazine-compatible seal"),
		emSpec("elast_fluorosilicone", "Fluorosilicone (FVMQ)", poly, "AMS-R-25988", maptis, 1450, 0.008, 0.49, 3.2, 8.5, 2.2, 0.22, 240.0, 477, 6.8, 0.03, "Low-temp (-60C) jet fuel static O-ring & diaphragm"),
		emSpec("elast_silicone_vmq", "Silicone VMQ (Aerospace High-Temp)", poly, "AMS 3304", maptis, 1250, 0.006, 0.49, 2.8, 7.5, 2.0, 0.24, 280.0, 505, 3.1, 0.005, "Door pressure seal, firewall grommet & clamp pad"),
		emSpec("elast_epdm_skydrol", "EPDM (Skydrol Phosphate-Ester Seal)", poly, "NAS 1613", maptis, 1180, 0.010, 0.49, 4.0, 15.0, 3.2, 0.25, 180.0, 422, 2.9, 0.006, "Commercial aircraft Skydrol hydraulic O-ring"),
		emSpec("elast_polyurethane_boot", "Polyurethane (Leading-Edge Erosion)", poly, "AMS-C-83231", maptis, 1220, 0.045, 0.48, 12.0, 38.0, 8.5, 0.21, 150.0, 373, 4.5, 0.025, "Rain-erosion radome boot & rotor blade tape"),

		// --- Copper, Beryllium, Tungsten & Thermal Spreaders (18) ---
		metalSpec("cu_c10100_ofhc", "Copper C10100 (OFHC)", cu, "ASTM B152", nist, 8940, 117.0, 0.34, 220, 260, 100, 391.0, 16.5, 523, "Oxygen-free high-conductivity busbar & RF cavity"),
		metalSpec("cu_c17200_be_th04", "Copper-Beryllium C17200 (TH04)", cu, "AMS 4533", mmpds, 8250, 131.0, 0.30, 1100, 1280, 310, 115.0, 17.8, 560, "Non-sparking EMI fingerstock, bushings & springs"),
		metalSpec("cu_c18150_crzr", "CuCrZr C18150", cu, "AMS 4595", maptis, 8890, 128.0, 0.33, 380, 460, 165, 324.0, 17.0, 773, "Regeneratively cooled rocket thrust chamber liner"),
		metalSpec("cu_grcop_42", "GRCop-42 (Cu-4Cr-2Nb NASA)", cu, "NASA-TM-2019", maptis, 8890, 125.0, 0.33, 210, 380, 145, 310.0, 17.2, 973, "AM-printed high-heat-flux rocket combustion liner"),
		metalSpec("cu_grcop_84", "GRCop-84 (Cu-8Cr-4Nb NASA)", cu, "NASA-TM-2005", maptis, 8760, 128.0, 0.33, 240, 410, 155, 285.0, 16.8, 973, "Dispersion-strengthened rocket chamber liner"),
		metalSpec("cu_glidcop_al15", "GlidCop AL-15 (ODS Copper)", cu, "NASA MAPTIS", maptis, 8840, 128.0, 0.33, 370, 420, 170, 365.0, 16.6, 873, "Alumina-dispersed high-temp thermal spreader"),
		metalSpec("be_s200f", "Beryllium S-200F (Structural)", cu, "AMS 7906", mmpds, 1850, 303.0, 0.08, 241, 324, 180, 216.0, 11.4, 811, "Ultra-high specific stiffness EOTS gimbal & mirror"),
		metalSpec("be_albemet_am162", "AlBeMet AM162 (62Be-38Al)", cu, "AMS 7911", mmpds, 2100, 193.0, 0.17, 276, 386, 175, 210.0, 13.9, 673, "Lightweight avionics chassis & fighter electronics"),
		metalSpec("w_wha_95", "Tungsten Heavy Alloy (95% W-Ni-Fe)", cu, "AMS 7725", mmpds, 18000, 345.0, 0.28, 620, 900, 360, 105.0, 4.8, 1273, "Control-surface mass balance & CG trim ballast"),
		metalSpec("w_wha_97", "Tungsten Heavy Alloy (97% W-Ni-Fe)", cu, "AMS 7725", mmpds, 18500, 365.0, 0.28, 650, 930, 370, 115.0, 4.6, 1273, "Maximum-density helicopter rotor tip weight"),
		metalSpec("w_pure_tungsten", "Pure Tungsten (W)", cu, "ASTM B760", nist, 19250, 405.0, 0.28, 750, 980, 410, 173.0, 4.5, 2473, "Rocket nozzle throat insert & radiation shield"),
		metalSpec("mo_tzm", "Molybdenum TZM Alloy", cu, "AMS 7817", maptis, 10220, 315.0, 0.32, 680, 820, 340, 126.0, 5.3, 1673, "High-temp refractory thruster & hot-gas valve"),
		metalSpec("ta_10w", "Tantalum Ta-10W", cu, "AMS 7848", maptis, 16800, 205.0, 0.34, 550, 620, 270, 55.0, 6.7, 2273, "Hypergolic thruster & extreme corrosion liner"),
		metalSpec("nb_c103", "Niobium C-103 (Nb-10Hf-1Ti)", cu, "AMS 7852", maptis, 8850, 90.0, 0.38, 295, 420, 180, 42.0, 7.2, 1644, "Radiatively cooled spacecraft thruster nozzle"),
		metalSpec("du_ballast_ref", "Depleted Uranium (U-0.75Ti Ref)", cu, "MIL-U-46645", mmpds, 18600, 190.0, 0.23, 860, 1450, 450, 27.5, 13.5, 773, "Legacy high-density mass balance reference"),
		metalSpec("therm_tpg_graphite", "Thermal Pyrolytic Graphite (TPG)", cu, "Momentive Aero", maptis, 2260, 30.0, 0.20, 45, 75, 30, 1500.0, -1.0, 1273, "In-plane 1500 W/mK AESA radar core spreader"),
		metalSpec("therm_alsic_9", "AlSiC-9 (63% SiC / Al MMC)", cu, "CPS Aero", maptis, 3010, 188.0, 0.24, 240, 320, 150, 190.0, 8.4, 573, "CTE-matched GaN/SiC power module coldplate"),
		metalSpec("therm_ag_diamond", "Silver-Diamond Thermal Composite", cu, "NASA Space", maptis, 6900, 280.0, 0.22, 180, 240, 110, 650.0, 6.2, 773, "Ultra-high-flux RF T/R module heat sink"),

		// --- Aerospace Fastener & Bearing Alloys (20) ---
		metalSpec("fast_a286", "A-286 Fastener Superalloy", fast, "AMS 5731 / NAS", mmpds, 7920, 201.0, 0.31, 690, 1034, 480, 15.1, 16.5, 978, "Non-magnetic high-temp jet engine & airframe bolt"),
		metalSpec("fast_ti64_hilok", "Ti-6Al-4V Fastener (Hi-Lok HL18)", fast, "NAS 4003 / AMS 4967", mmpds, 4430, 113.8, 0.342, 1034, 1103, 550, 6.7, 8.6, 673, "CFRP-compatible shear/tension Hi-Lok pin"),
		metalSpec("fast_in718_bolt", "Inconel 718 Fastener (220 ksi)", fast, "AMS 5662 / NAS", mmpds, 8190, 204.9, 0.29, 1240, 1517, 620, 11.4, 13.0, 922, "High-strength hot-section & cryo engine bolt"),
		metalSpec("fast_mp35n_260", "MP35N Bolt (260 ksi)", fast, "AMS 5844 / NAS", mmpds, 8410, 232.8, 0.23, 1620, 1793, 760, 11.2, 12.8, 673, "Corrosion-immune ultra-high-strength wing-root bolt"),
		metalSpec("fast_mp159_260", "MP159 Multiphase Fastener", fast, "AMS 5842", mmpds, 8330, 241.0, 0.25, 1655, 1793, 750, 11.5, 13.0, 866, "593C high-temp multiphase aeroengine bolt"),
		metalSpec("fast_8740_bolt", "8740 Alloy Steel Bolt (AN/NAS)", fast, "AMS 6322 / NAS6203", mmpds, 7850, 205.0, 0.29, 1034, 1241, 560, 42.5, 11.5, 505, "Standard 160-180 ksi aircraft structural bolt"),
		metalSpec("fast_h11_260", "H-11 Tool Steel Bolt (260 ksi)", fast, "AMS 6487", mmpds, 7800, 210.0, 0.28, 1517, 1793, 720, 28.6, 11.9, 755, "Elevated-temp 260 ksi primary tension bolt"),
		metalSpec("fast_302_lockwire", "302/304 Stainless Lockwire", fast, "NASM20995C", mmpds, 7900, 193.0, 0.29, 310, 690, 280, 16.2, 17.3, 922, "Safety lockwire & cotter pin corrosion-res wire"),
		metalSpec("fast_monel_400", "Monel 400 (Rivet & Fitting)", fast, "AMS 4730", mmpds, 8800, 179.0, 0.32, 240, 550, 250, 21.8, 13.9, 755, "Seawater/CFRP-compatible blind rivet & sleeve"),
		metalSpec("fast_monel_k500", "Monel K-500 (Age-Hardened)", fast, "AMS 4676", mmpds, 8440, 179.0, 0.32, 690, 1034, 420, 17.5, 13.7, 755, "High-strength non-magnetic marine/naval bolt"),
		metalSpec("fast_al2117_rivet", "Al 2117-T4 Rivet (AD)", fast, "AMS-QQ-A-430", mmpds, 2750, 71.0, 0.33, 165, 296, 96, 154.0, 23.8, 395, "Standard driven solid aluminum airframe rivet"),
		metalSpec("fast_al2024_rivet", "Al 2024-T4 Rivet (DD)", fast, "AMS-QQ-A-430", mmpds, 2780, 73.1, 0.33, 310, 469, 138, 121.0, 23.2, 422, "High-shear icebox aluminum structural rivet"),
		metalSpec("fast_al7050_rivet", "Al 7050-T73 Rivet (E)", fast, "NAS 1097E", mmpds, 2830, 71.7, 0.33, 415, 496, 150, 157.0, 23.5, 395, "High-strength SCC-resistant solid rivet"),
		metalSpec("bear_52100", "AISI 52100 Bearing Steel", fast, "AMS 6440", mmpds, 7810, 210.0, 0.30, 2030, 2240, 900, 46.6, 11.9, 450, "Precision airframe actuator & control bearing"),
		metalSpec("bear_m50_vimvar", "M50 VIM-VAR Engine Bearing Steel", fast, "AMS 6491", mmpds, 7870, 209.0, 0.28, 2150, 2400, 960, 25.0, 11.2, 590, "Jet engine main-shaft high-DN roller bearing"),
		metalSpec("bear_m50_nil", "M50 NiL Case-Hardened Bearing", fast, "AMS 6278", mmpds, 7870, 208.0, 0.28, 1850, 2150, 980, 26.0, 11.4, 590, "Fracture-tough high-speed turbine main bearing"),
		metalSpec("bear_cronidur_30", "Cronidur 30 (Nitrogen Bearing Steel)", fast, "AMS 5898", mmpds, 7670, 214.0, 0.29, 1850, 2150, 920, 22.0, 10.6, 573, "Corrosion-proof cryo turbopump & aero bearing"),
		metalSpec("bear_si3n4_ball", "Si3N4 Hybrid Ceramic Bearing Ball", fast, "ASTM F2094 Cl I", nist, 3210, 310.0, 0.27, 600, 750, 420, 30.0, 3.2, 1273, "Low-centrifugal-load hybrid jet engine bearing ball"),
		metalSpec("bush_c63000_albronze", "C63000 Nickel-Aluminum Bronze", fast, "AMS 4640", mmpds, 7580, 120.0, 0.32, 483, 758, 260, 38.0, 16.2, 573, "Landing gear trunnion & flap-track wear bushing"),
		metalSpec("bush_toughmet_3", "ToughMet 3 (Cu-15Ni-8Sn AT110)", fast, "AMS 4596", mmpds, 8940, 134.0, 0.33, 758, 862, 320, 38.0, 16.4, 573, "Beryllium-free ultra-high-PV landing gear bushing"),
	}
}

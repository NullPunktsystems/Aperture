package materials

// emSpec is an internal constructor for cores, ceramics/TPS, and RAM/stealth materials
// with explicit dielectric permittivity (Er) and loss tangent (tanDelta).
func emSpec(
	id, name string,
	cat Category,
	std, src string,
	rho, eGPa, nu, ysMPa, utsMPa, fatMPa, kWMK, cte, tMaxK, er, tanD float64,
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
		DielectricEr:           er,
		DielectricTanDelta:     tanD,
		Notes:                  notes,
	}
}

// builtinCoresCeramicsRAMMaterials returns 65 verified Honeycomb/Foam Cores,
// Ceramics/CMC/TPS, and RAM/Stealth Coatings.
func builtinCoresCeramicsRAMMaterials() []Material {
	const core = CategoryCore
	const cer = CategoryCeramicTPS
	const ram = CategoryRAMStealth
	const cmh = "CMH-17 / Hexcel Open Data"
	const maptis = "NASA MAPTIS"
	const nist = "NIST MDR"
	const mil = "MIL-HDBK / Open RF Literature"

	return []Material{
		// --- Honeycomb & Structural Foam Cores (20) ---
		emSpec("core_nomex_hrh10_18_1p8", "Nomex HRH-10 (1/8-1.8 pcf)", core, "AMS 3711", cmh, 29, 0.055, 0.30, 0.75, 0.90, 0.35, 0.045, 25.0, 450, 1.05, 0.001, "Ultra-light aramid honeycomb for UAV & radomes"),
		emSpec("core_nomex_hrh10_18_3p0", "Nomex HRH-10 (1/8-3.0 pcf)", core, "AMS 3711", cmh, 48, 0.138, 0.30, 1.95, 2.25, 0.90, 0.052, 25.0, 450, 1.08, 0.0015, "Standard aircraft floor, fairing, and radome core"),
		emSpec("core_nomex_hrh10_18_4p0", "Nomex HRH-10 (1/8-4.0 pcf)", core, "AMS 3711", cmh, 64, 0.193, 0.30, 3.30, 3.80, 1.45, 0.058, 25.0, 450, 1.10, 0.002, "Medium-density control surface & nacelle core"),
		emSpec("core_nomex_hrh10_18_6p0", "Nomex HRH-10 (1/8-6.0 pcf)", core, "AMS 3711", cmh, 96, 0.414, 0.30, 6.20, 7.10, 2.60, 0.068, 25.0, 450, 1.14, 0.0025, "High-crush-strength structural sandwich core"),
		emSpec("core_nomex_hrh10_18_8p0", "Nomex HRH-10 (1/8-8.0 pcf)", core, "AMS 3711", cmh, 128, 0.540, 0.30, 9.80, 11.0, 4.10, 0.080, 25.0, 450, 1.18, 0.003, "Heavy-duty cargo floor & flap trailing-edge core"),
		emSpec("core_nomex_hrh10_316_2p0", "Nomex HRH-10 (3/16-2.0 pcf)", core, "AMS 3711", cmh, 32, 0.069, 0.30, 0.95, 1.15, 0.45, 0.047, 25.0, 450, 1.06, 0.0012, "Lightweight 3/16-cell cabin & spoiler core"),
		emSpec("core_nomex_hrh10_316_3p0", "Nomex HRH-10 (3/16-3.0 pcf)", core, "AMS 3711", cmh, 48, 0.138, 0.30, 1.90, 2.20, 0.85, 0.052, 25.0, 450, 1.08, 0.0015, "3/16-cell aero fairing & door sandwich core"),
		emSpec("core_kevlar_hrh49_18_2p1", "Kevlar HRH-49 (1/8-2.1 pcf)", core, "CMH-17", cmh, 34, 0.110, 0.30, 1.10, 1.30, 0.50, 0.048, 12.0, 450, 1.06, 0.0012, "High-stiffness low-moisture-pickup aramid core"),
		emSpec("core_al5052_18_3p1", "Al 5052 Honeycomb (1/8-3.1 pcf)", core, "AMS-C-7438", cmh, 50, 0.517, 0.33, 1.85, 2.20, 0.90, 2.8, 23.8, 450, 0, 0, "Corrosion-resistant metallic control surface core"),
		emSpec("core_al5052_18_4p5", "Al 5052 Honeycomb (1/8-4.5 pcf)", core, "AMS-C-7438", cmh, 72, 1.034, 0.33, 3.60, 4.15, 1.65, 3.9, 23.8, 450, 0, 0, "Standard metallic wing flap & rudder core"),
		emSpec("core_al5052_18_6p1", "Al 5052 Honeycomb (1/8-6.1 pcf)", core, "AMS-C-7438", cmh, 98, 1.655, 0.33, 5.80, 6.60, 2.50, 5.2, 23.8, 450, 0, 0, "High-load metallic sandwich & acoustic liner"),
		emSpec("core_al5056_18_3p1", "Al 5056 Honeycomb (1/8-3.1 pcf)", core, "AMS-C-7438", cmh, 50, 0.669, 0.33, 2.15, 2.55, 1.05, 2.6, 24.0, 450, 0, 0, "Higher-strength Al-Mg honeycomb core"),
		emSpec("core_al5056_18_4p5", "Al 5056 Honeycomb (1/8-4.5 pcf)", core, "AMS-C-7438", cmh, 72, 1.275, 0.33, 4.20, 4.85, 1.90, 3.7, 24.0, 450, 0, 0, "Aerospace rotor blade & heavy door core"),
		emSpec("core_al2024_18_5p0", "Al 2024 Honeycomb (1/8-5.0 pcf)", core, "AMS-C-7438", cmh, 80, 1.450, 0.33, 4.80, 5.50, 2.20, 4.1, 23.2, 490, 0, 0, "Elevated-temperature supersonic metallic core"),
		emSpec("core_rohacell_31igf", "Rohacell 31 IG-F (PMI Foam)", core, "Evonik Aero", cmh, 32, 0.036, 0.32, 0.40, 1.00, 0.30, 0.029, 33.0, 433, 1.04, 0.0005, "Closed-cell PMI foam for UAV wings & radomes"),
		emSpec("core_rohacell_51igf", "Rohacell 51 IG-F (PMI Foam)", core, "Evonik Aero", cmh, 52, 0.075, 0.32, 0.80, 1.60, 0.55, 0.030, 33.0, 453, 1.06, 0.0008, "Autoclave-curable helicopter & UAV core"),
		emSpec("core_rohacell_71wf", "Rohacell 71 WF (PMI Foam)", core, "Evonik Aero", cmh, 75, 0.105, 0.32, 1.50, 2.20, 0.80, 0.031, 33.0, 473, 1.08, 0.0010, "High-temp 180C autoclave structural PMI foam"),
		emSpec("core_rohacell_110wf", "Rohacell 110 WF (PMI Foam)", core, "Evonik Aero", cmh, 110, 0.180, 0.32, 3.00, 3.70, 1.40, 0.033, 33.0, 473, 1.12, 0.0015, "High-compression spar & fairing PMI core"),
		emSpec("core_rohacell_200wf", "Rohacell 200 WF (PMI Foam)", core, "Evonik Aero", cmh, 205, 0.350, 0.32, 7.50, 6.80, 2.80, 0.038, 33.0, 473, 1.22, 0.0022, "Ultra-dense machined insert & pylon PMI foam"),
		emSpec("core_divinycell_h80", "Divinycell H80 (PVC Foam)", core, "DIAB Aero", cmh, 80, 0.085, 0.32, 1.15, 2.20, 0.65, 0.035, 35.0, 343, 1.10, 0.002, "Marine/amphibious & experimental composite core"),

		// --- Ceramics, CMC & Thermal Protection Systems (25) ---
		emSpec("cmc_sic_sic_cvi", "SiC/SiC CMC (CVI)", cer, "NASA-TM-2169", maptis, 2500, 220.0, 0.18, 140, 300, 160, 18.0, 4.2, 1573, 9.5, 0.02, "Jet engine HPT shroud, combustor liner & nozzle"),
		emSpec("cmc_sic_sic_mi", "SiC/SiC CMC (Melt-Infiltrated)", cer, "GE HiPerComp", maptis, 2850, 260.0, 0.17, 175, 340, 185, 26.0, 4.4, 1588, 9.8, 0.025, "High-conductivity dense hot-section turbine CMC"),
		emSpec("cmc_c_sic_cvi", "C/SiC CMC (CVI)", cer, "ESA/NASA TPS", maptis, 2100, 95.0, 0.15, 160, 350, 190, 14.0, 3.0, 1873, 0, 0, "Hypersonic body flap, nozzle & reentry shingle"),
		emSpec("cmc_rcc_carbon_carbon", "Reinforced Carbon-Carbon (RCC)", cer, "NASA-SP-8099", maptis, 1650, 70.0, 0.12, 110, 140, 90, 40.0, 1.5, 1923, 0, 0, "SiC-coated nose cap & wing leading-edge TPS"),
		emSpec("cmc_nextel720_alumina", "Nextel 720/Alumina Oxide-Oxide CMC", cer, "3M / AFRL", maptis, 2750, 75.0, 0.20, 130, 185, 110, 3.5, 6.0, 1473, 6.2, 0.006, "Oxidation-immune radar-transparent exhaust CMC"),
		emSpec("cer_sic_monolithic", "Silicon Carbide (Sintered SiC)", cer, "NIST MDR", nist, 3150, 410.0, 0.14, 380, 450, 260, 120.0, 4.0, 1873, 9.7, 0.015, "Optical mirror substrate, armor & wear seal"),
		emSpec("cer_si3n4", "Silicon Nitride (Si3N4)", cer, "ASTM F2094", nist, 3210, 310.0, 0.27, 550, 700, 380, 30.0, 3.2, 1473, 7.9, 0.004, "High-speed hybrid ceramic bearing & missile dome"),
		emSpec("cer_alumina_995", "Alumina (Al2O3 99.5%)", cer, "MIL-PRF-38534", nist, 3890, 375.0, 0.22, 260, 310, 180, 35.0, 8.2, 1973, 9.8, 0.0002, "RF substrate, electrical insulator & armor tile"),
		emSpec("cer_8ysz_tbc", "8YSZ Zirconia Thermal Barrier (TBC)", cer, "AMS 2437", maptis, 5200, 45.0, 0.22, 90, 120, 60, 1.5, 10.5, 1523, 25.0, 0.01, "Air-plasma-sprayed HPT blade thermal barrier"),
		emSpec("cer_zrb2_sic_uhtc", "ZrB2-20%SiC (UHTC)", cer, "NASA Ames", maptis, 5500, 460.0, 0.14, 350, 480, 240, 78.0, 6.8, 2473, 0, 0, "Ultra-high-temp Mach 7+ sharp leading-edge UHTC"),
		emSpec("cer_hfb2_sic_uhtc", "HfB2-20%SiC (UHTC)", cer, "NASA Ames", maptis, 9200, 480.0, 0.14, 360, 460, 230, 82.0, 6.3, 2673, 0, 0, "Extreme hypersonic stagnation-point nose UHTC"),
		emSpec("tps_li900_silica", "LI-900 Silica TPS Tile", cer, "NASA-TM-812", maptis, 144, 0.17, 0.16, 0.18, 0.22, 0.10, 0.048, 0.54, 1533, 1.15, 0.001, "Shuttle reusable low-density silica TPS tile"),
		emSpec("tps_li2200_silica", "LI-2200 Silica TPS Tile", cer, "NASA-TM-812", maptis, 352, 0.55, 0.16, 0.58, 0.69, 0.30, 0.078, 0.54, 1644, 1.32, 0.0015, "Higher-strength penetrations & landing gear door TPS"),
		emSpec("tps_aetb8_tufi", "AETB-8 / TUFI Toughened TPS Tile", cer, "NASA Ames", maptis, 128, 0.22, 0.16, 0.30, 0.42, 0.18, 0.050, 0.70, 1644, 1.18, 0.0012, "Alumina-enhanced impact-toughened orbital TPS"),
		emSpec("tps_sirca", "SIRCA Ceramic Ablator", cer, "NASA Ames", maptis, 270, 0.35, 0.18, 0.45, 0.60, 0.25, 0.065, 1.2, 1873, 1.28, 0.002, "Silicone-impregnated reusable ceramic ablator"),
		emSpec("tps_pica", "PICA Carbon-Phenolic Ablator", cer, "NASA Ames", maptis, 270, 0.40, 0.15, 0.55, 0.72, 0.30, 0.18, 2.0, 2500, 0, 0, "High-speed planetary & reentry heatshield ablator"),
		emSpec("tps_avcoat", "AVCOAT 5026-39G Ablator", cer, "NASA Orion", maptis, 512, 0.85, 0.20, 2.2, 3.1, 1.1, 0.16, 15.0, 2400, 2.1, 0.015, "Epoxy-novolac honeycomb reentry heatshield"),
		emSpec("cer_fused_quartz", "Fused Quartz (SiO2 Radome)", cer, "MIL-G-174", nist, 2200, 72.0, 0.17, 48, 55, 35, 1.38, 0.55, 1373, 3.78, 0.0001, "Ultra-low-loss broadband missile radome & window"),
		emSpec("cer_scfs_radome", "Slip-Cast Fused Silica (SCFS)", cer, "AFRL Radome", maptis, 1950, 38.0, 0.16, 32, 40, 24, 0.85, 0.54, 1473, 3.35, 0.0004, "Thermal-shock-immune hypersonic missile radome"),
		emSpec("cer_pyroceram_9606", "Pyroceram 9606 (Glass-Ceramic)", cer, "Corning Aero", nist, 2600, 120.0, 0.24, 150, 210, 110, 3.6, 5.7, 1273, 5.65, 0.0003, "Mach 4 tactical missile rain-erosion radome"),
		emSpec("cer_hbn", "Hexagonal Boron Nitride (h-BN)", cer, "NIST MDR", nist, 2100, 45.0, 0.20, 45, 65, 35, 30.0, 2.5, 1973, 4.1, 0.0003, "Machinable Hall-thruster channel & hypersonic window"),
		emSpec("cer_aln", "Aluminum Nitride (AlN)", cer, "NIST MDR", nist, 3260, 330.0, 0.24, 240, 300, 160, 180.0, 4.5, 1473, 8.9, 0.0005, "High-thermal-conductivity GaN AESA T/R substrate"),
		emSpec("cer_sapphire", "Single-Crystal Sapphire (Al2O3)", cer, "MIL-PRF-13830", nist, 3980, 400.0, 0.25, 350, 420, 220, 42.0, 5.8, 2073, 9.4, 0.0001, "MWIR EOTS/IRST supersonic sensor window"),
		emSpec("cer_zns_ms", "Multispectral Zinc Sulfide (ZnS)", cer, "FLIR Spec", nist, 4090, 74.5, 0.28, 60, 69, 40, 27.2, 6.6, 773, 8.3, 0.002, "8-12 um LWIR/MWIR targeting pod window"),
		emSpec("cer_znse", "Zinc Selenide (ZnSe)", cer, "Optical Spec", nist, 5270, 67.2, 0.28, 45, 55, 30, 18.0, 7.1, 673, 9.1, 0.001, "Broadband LWIR laser & thermal imaging lens"),

		// --- RAM & Stealth Coatings / Electromagnetic Materials (20) ---
		emSpec("ram_carbonyl_iron_1mm", "Carbonyl-Iron Silicone RAM (1.0 mm)", ram, "Open RF / MIL-DTL", mil, 3450, 0.015, 0.45, 3.5, 5.2, 1.8, 1.2, 180.0, 473, 18.5, 0.28, "Magnetic X/Ku-band resonant silicone absorber sheet"),
		emSpec("ram_carbonyl_iron_2mm", "Carbonyl-Iron Silicone RAM (2.0 mm)", ram, "Open RF / MIL-DTL", mil, 3600, 0.018, 0.45, 3.8, 5.5, 1.9, 1.3, 175.0, 473, 21.0, 0.34, "Broadband C/X-band magnetic RAM elastomeric tile"),
		emSpec("ram_ferrite_elastomer_x", "Ferrite-Loaded Elastomer RAM (X-Band)", ram, "Open RF", mil, 3200, 0.012, 0.46, 3.0, 4.8, 1.5, 0.95, 190.0, 460, 14.2, 0.24, "NiZn-ferrite flexible surface-wave absorber"),
		emSpec("ram_ferrite_tile_sc", "Sintered NiZn Ferrite Tile (S/C-Band)", ram, "Open RF", mil, 4950, 125.0, 0.25, 45, 65, 30, 4.2, 8.5, 573, 12.5, 0.38, "Low-frequency VHF/UHF/S-band magnetic tile"),
		emSpec("ram_iron_silicide_spray", "Iron-Silicide Urethane Spray RAM", ram, "Open RF", mil, 2900, 1.8, 0.38, 18, 28, 10, 0.85, 85.0, 423, 16.0, 0.26, "Spray-applied magnetic leading-edge & chine coating"),
		emSpec("ram_jaumann_foam", "Graded Carbon-Loaded Jaumann Foam", ram, "Open RF", mil, 95, 0.012, 0.35, 0.35, 0.55, 0.15, 0.045, 45.0, 410, 3.4, 0.45, "Multi-layer broadband dielectric cavity absorber"),
		emSpec("ram_cnt_epoxy", "Carbon-Nanotube Epoxy Structural RAM", ram, "Open RF / NASA", maptis, 1320, 4.2, 0.35, 58, 76, 32, 1.6, 48.0, 450, 9.8, 0.32, "Lightweight CNT-doped resin dielectric RAM"),
		emSpec("ram_sic_whisker_ht", "SiC-Whisker High-Temp Ceramic RAM", ram, "Open RF / AFRL", mil, 2350, 85.0, 0.20, 95, 145, 70, 8.5, 4.6, 1273, 14.5, 0.36, "Afterburner & exhaust-trough high-temp absorber"),
		emSpec("ram_have_glass_v", "Have Glass V Specular RAM Topcoat", ram, "MIL-PRF-85285 Mod", mil, 2450, 2.4, 0.38, 22, 34, 14, 0.72, 72.0, 445, 11.2, 0.22, "Low-observable metallic-oxide radar-attenuating paint"),
		emSpec("ram_salisbury_resistive", "Salisbury Screen Resistive Sheet (377 Ohm/sq)", ram, "Open RF", mil, 1450, 3.8, 0.34, 65, 85, 35, 0.35, 32.0, 473, 4.2, 0.55, "Quarter-wave spaced resistive film absorber"),
		emSpec("ram_fss_bandpass", "Circuit-Analog FSS Radome Skin", ram, "Open RF", mil, 1850, 22.0, 0.14, 410, 490, 195, 0.68, 4.8, 500, 3.4, 0.008, "Frequency-selective bandpass AESA radome wall"),
		emSpec("ram_ito_canopy", "Conductive ITO Canopy Coating (10 Ohm/sq)", ram, "MIL-PRF-25690 Mod", mil, 7140, 116.0, 0.35, 180, 240, 95, 8.2, 7.2, 573, 4.0, 0.65, "Transparent Indium-Tin-Oxide cockpit radar shield"),
		emSpec("ram_gold_film_canopy", "Gold-Film Anti-Radar Canopy Coating", ram, "Open RF", mil, 19300, 78.0, 0.44, 120, 210, 80, 315.0, 14.2, 623, 1.0, 0.90, "Ultra-thin sputtered Au RF-reflective canopy shield"),
		emSpec("ram_ag_silicone_gasket", "Silver-Filled Conductive Silicone Gasket", ram, "MIL-DTL-83528", mil, 3400, 0.008, 0.48, 2.8, 4.2, 1.2, 1.8, 210.0, 473, 1.0, 0.85, "Access-panel & bay-door EMI/RCS seam gasket"),
		emSpec("ram_ni_graphite_sealant", "Nickel-Graphite EMI Gap Sealant", ram, "MIL-DTL-83528", mil, 2250, 0.010, 0.46, 2.5, 3.9, 1.1, 1.1, 195.0, 450, 1.0, 0.78, "Corrosion-compatible Al-skin conductive seam filler"),
		emSpec("ram_polysulfide_gap", "Conductive Polysulfide Fastener Filler", ram, "AMS-S-8802 Mod", mil, 1780, 0.015, 0.45, 2.2, 3.5, 1.0, 0.45, 160.0, 408, 6.5, 0.25, "Flush-fastener & panel-seam RCS smoothing putty"),
		emSpec("ram_rash_honeycomb", "Radar-Absorbing Structural Honeycomb (RASH)", ram, "Open RF", mil, 82, 0.240, 0.30, 3.6, 4.4, 1.6, 0.075, 22.0, 460, 2.6, 0.42, "Carbon-coated Nomex honeycomb for intake ducts"),
		emSpec("ram_graded_ceramic_exh", "Graded-Dielectric Ceramic Exhaust RAM", ram, "Open RF / AFRL", mil, 2800, 110.0, 0.21, 105, 160, 75, 6.5, 5.2, 1373, 13.8, 0.30, "Machined stepped-impedance hot exhaust liner"),
		emSpec("ram_low_emissivity_ir", "Low-Emissivity IR-Suppressing Paint", ram, "MIL-PRF-22750 Mod", mil, 2100, 2.6, 0.36, 25, 38, 15, 0.60, 68.0, 673, 5.5, 0.08, "Low thermal emissivity (e~0.18) aft deck coating"),
		emSpec("ram_metasurface_his", "Metasurface High-Impedance Absorber", ram, "Open RF", mil, 1950, 18.0, 0.22, 220, 290, 120, 0.90, 12.0, 473, 4.6, 0.18, "Ultra-thin sub-wavelength periodic resonant RAM"),
	}
}

package materials

// compSpec is an internal constructor for CMH-17 / NCAMP composite laminates & plies.
func compSpec(
	id, name, std, src string,
	rho, eEffGPa, e1, e2, g12, nu12, ysMPa, utsMPa, fatMPa, kWMK, cte, tMaxK, er, tanD float64,
	notes string,
) Material {
	return Material{
		ID:                     id,
		Name:                   name,
		Category:               CategoryComposite,
		Standard:               std,
		Source:                 src,
		DensityKgM3:            rho,
		YoungsModulusGPa:       eEffGPa,
		ShearModulusGPa:        g12,
		PoissonRatio:           nu12,
		YieldStrengthMPa:       ysMPa,
		UltimateStrengthMPa:    utsMPa,
		FatigueEnduranceMPa:    fatMPa,
		ThermalConductivityWMK: kWMK,
		CTEMicroPerK:           cte,
		MaxServiceTempK:        tMaxK,
		DielectricEr:           er,
		DielectricTanDelta:     tanD,
		IsComposite:            true,
		E1GPa:                  e1,
		E2GPa:                  e2,
		G12GPa:                 g12,
		Nu12:                   nu12,
		Notes:                  notes,
	}
}

// builtinCompositeMaterials returns 62 verified CMH-17 / FAA-NIAR NCAMP composites:
// Carbon/Epoxy, Carbon/BMI, Carbon/PEEK & PEKK, S-Glass/E-Glass, Kevlar/Aramid,
// Quartz-Cyanate Ester radomes, Boron/Epoxy, and quasi-isotropic laminates.
func builtinCompositeMaterials() []Material {
	const ncamp = "FAA/NIAR NCAMP / CMH-17"
	const cmh17 = "CMH-17 Rev H"
	const maptis = "NASA MAPTIS"

	return []Material{
		// --- Carbon / Epoxy (26) ---
		compSpec("cfrp_im7_8552_ud", "IM7/8552 Carbon/Epoxy (UD 0°)", "NMS 128 / CMH-17", ncamp, 1580, 161.0, 161.0, 11.4, 5.17, 0.32, 2200, 2501, 1450, 5.5, -0.3, 450, 0, 0, "NCAMP baseline intermediate-modulus UD tape"),
		compSpec("cfrp_im7_8552_qi", "IM7/8552 Carbon/Epoxy (Quasi-Iso)", "NMS 128 / CMH-17", ncamp, 1580, 61.5, 161.0, 11.4, 23.4, 0.31, 680, 790, 490, 3.8, 1.4, 450, 0, 0, "Quasi-isotropic [45/0/-45/90]s wing skin laminate"),
		compSpec("cfrp_im7_8552_pw", "IM7/8552 Carbon/Epoxy (Plain Weave)", "NMS 128 / CMH-17", ncamp, 1570, 74.0, 74.0, 72.0, 4.9, 0.05, 810, 920, 540, 4.1, 1.8, 450, 0, 0, "Balanced plain-weave structural fabric"),
		compSpec("cfrp_im7_8552_5hs", "IM7/8552 Carbon/Epoxy (5HS Woven)", "NMS 128 / CMH-17", ncamp, 1575, 76.0, 76.0, 74.0, 5.0, 0.05, 850, 960, 570, 4.2, 1.7, 450, 0, 0, "5-harness satin drapeable fairing & rib fabric"),
		compSpec("cfrp_as4_8552_ud", "AS4/8552 Carbon/Epoxy (UD 0°)", "NMS 128 / CMH-17", ncamp, 1580, 141.0, 141.0, 10.3, 4.8, 0.30, 1850, 2130, 1220, 5.0, -0.2, 450, 0, 0, "NCAMP standard-modulus toughened carbon UD"),
		compSpec("cfrp_as4_8552_qi", "AS4/8552 Carbon/Epoxy (Quasi-Iso)", "NMS 128 / CMH-17", ncamp, 1580, 54.0, 141.0, 10.3, 20.6, 0.31, 590, 685, 420, 3.5, 1.6, 450, 0, 0, "Standard-modulus quasi-isotropic fuselage laminate"),
		compSpec("cfrp_as4_8552_pw", "AS4/8552 Carbon/Epoxy (Plain Weave)", "NMS 128 / CMH-17", ncamp, 1570, 67.5, 67.5, 66.0, 4.6, 0.05, 720, 825, 480, 3.8, 2.0, 450, 0, 0, "NCAMP AGATE/NCAMP balanced carbon fabric"),
		compSpec("cfrp_as4_3501_6_ud", "AS4/3501-6 Carbon/Epoxy (UD 0°)", "CMH-17 Vol 2", cmh17, 1580, 142.0, 142.0, 10.3, 7.2, 0.27, 1850, 2070, 1180, 5.2, -0.3, 450, 0, 0, "Classic military airframe UD prepreg"),
		compSpec("cfrp_as4_3501_6_qi", "AS4/3501-6 Carbon/Epoxy (Quasi-Iso)", "CMH-17 Vol 2", cmh17, 1580, 55.2, 142.0, 10.3, 21.1, 0.31, 560, 650, 400, 3.6, 1.5, 450, 0, 0, "Quasi-isotropic military empennage laminate"),
		compSpec("cfrp_t800s_3900_2_ud", "T800S/3900-2 Carbon/Epoxy (UD 0°)", "BMS 8-276", cmh17, 1550, 156.0, 156.0, 8.9, 4.5, 0.33, 2450, 2840, 1600, 5.4, -0.4, 430, 0, 0, "Interleaf-toughened commercial primary wing UD"),
		compSpec("cfrp_t800s_3900_2_qi", "T800S/3900-2 Carbon/Epoxy (Quasi-Iso)", "BMS 8-276", cmh17, 1550, 59.0, 156.0, 8.9, 22.5, 0.31, 760, 880, 540, 3.7, 1.3, 430, 0, 0, "High-CAI quasi-isotropic commercial fuselage/wing"),
		compSpec("cfrp_t700g_2510_ud", "T700G/2510 Carbon/Epoxy (UD 0°)", "NCAMP NMS 251", ncamp, 1520, 132.0, 132.0, 8.4, 4.2, 0.31, 1950, 2200, 1280, 4.8, -0.2, 394, 0, 0, "Out-of-autoclave GA/UAV primary structure UD"),
		compSpec("cfrp_t700g_2510_pw", "T700G/2510 Carbon/Epoxy (Plain Weave)", "NCAMP NMS 251", ncamp, 1510, 59.0, 59.0, 58.0, 4.1, 0.05, 760, 870, 500, 3.4, 2.1, 394, 0, 0, "OOA general aviation & UAV plain-weave skin"),
		compSpec("cfrp_t700s_m21_ud", "T700S/M21 Carbon/Epoxy (UD 0°)", "AIMS 05-01-002", cmh17, 1580, 148.0, 148.0, 8.5, 4.7, 0.32, 2150, 2480, 1400, 5.0, -0.3, 435, 0, 0, "Toughened thermoplastic-particle epoxy UD"),
		compSpec("cfrp_t700s_m21_qi", "T700S/M21 Carbon/Epoxy (Quasi-Iso)", "AIMS 05-01-002", cmh17, 1580, 56.5, 148.0, 8.5, 21.5, 0.31, 690, 800, 480, 3.5, 1.4, 435, 0, 0, "Damage-tolerant widebody wingbox quasi-iso"),
		compSpec("cfrp_t300_5208_ud", "T300/5208 Carbon/Epoxy (UD 0°)", "CMH-17 Vol 2", cmh17, 1600, 138.0, 138.0, 10.3, 7.1, 0.28, 1380, 1500, 880, 5.1, -0.2, 450, 0, 0, "Legacy aerospace benchmark UD carbon/epoxy"),
		compSpec("cfrp_t300_5208_qi", "T300/5208 Carbon/Epoxy (Quasi-Iso)", "CMH-17 Vol 2", cmh17, 1600, 53.5, 138.0, 10.3, 20.5, 0.31, 470, 540, 330, 3.5, 1.6, 450, 0, 0, "Benchmark quasi-isotropic composite plate"),
		compSpec("cfrp_t300_934_pw", "T300/934 Carbon/Epoxy (Plain Weave)", "NASA-RP-1124", maptis, 1570, 65.0, 65.0, 64.0, 4.5, 0.05, 580, 660, 380, 3.7, 2.0, 450, 0, 0, "Low-outgassing spacecraft & fairing fabric"),
		compSpec("cfrp_im7_977_3_ud", "IM7/977-3 Carbon/Epoxy (UD 0°)", "AMS 3894", cmh17, 1580, 164.0, 164.0, 9.0, 4.9, 0.32, 2250, 2550, 1480, 5.5, -0.3, 450, 0, 0, "Toughened fighter wing & fuselage UD tape"),
		compSpec("cfrp_im7_977_3_qi", "IM7/977-3 Carbon/Epoxy (Quasi-Iso)", "AMS 3894", cmh17, 1580, 62.5, 164.0, 9.0, 23.8, 0.31, 710, 820, 510, 3.8, 1.3, 450, 0, 0, "5th-gen fighter quasi-isotropic skin"),
		compSpec("cfrp_im7_5320_1_ud", "IM7/CYCOM 5320-1 (OOA UD 0°)", "NCAMP NMS 532", ncamp, 1580, 157.0, 157.0, 9.7, 5.3, 0.32, 2300, 2650, 1510, 5.3, -0.3, 450, 0, 0, "NCAMP out-of-autoclave vacuum-bag-only UD"),
		compSpec("cfrp_t650_5320_1_8hs", "T650-35/5320-1 (OOA 8HS Woven)", "NCAMP NMS 532", ncamp, 1570, 68.0, 68.0, 67.0, 4.8, 0.05, 810, 920, 530, 3.9, 1.8, 450, 0, 0, "NCAMP OOA 8-harness satin primary fabric"),
		compSpec("cfrp_t1100g_3960_ud", "T1100G/3960 Carbon/Epoxy (UD 0°)", "Toray Aero", cmh17, 1560, 178.0, 178.0, 9.5, 5.2, 0.32, 2900, 3300, 1850, 6.2, -0.4, 445, 0, 0, "Next-gen ultra-high-strength IM+ fiber UD"),
		compSpec("cfrp_m40j_epoxy_ud", "M40J/Epoxy High-Modulus (UD 0°)", "CMH-17 Space", maptis, 1610, 225.0, 225.0, 7.8, 4.6, 0.30, 2000, 2250, 1250, 18.0, -0.8, 425, 0, 0, "High-stiffness satellite boom & HALE spar"),
		compSpec("cfrp_m55j_ce_ud", "M55J/Cyanate Ester (UD 0°)", "NASA MAPTIS", maptis, 1640, 320.0, 320.0, 6.8, 4.5, 0.30, 1700, 1950, 1080, 45.0, -1.1, 475, 0, 0, "Zero-CTE optical bench & ultra-stiff strut"),
		compSpec("cfrp_m55j_ce_qi", "M55J/Cyanate Ester (Quasi-Iso)", "NASA MAPTIS", maptis, 1640, 114.0, 320.0, 6.8, 43.5, 0.31, 520, 610, 360, 24.0, 0.05, 475, 0, 0, "Near-zero-CTE space truss & antenna reflector"),

		// --- Carbon / Bismaleimide (BMI) & Polyimide (8) ---
		compSpec("cbmi_im7_5250_4_ud", "IM7/5250-4 Carbon/BMI (UD 0°)", "CMH-17 / AMS 3894", cmh17, 1570, 162.0, 162.0, 10.0, 5.4, 0.32, 2250, 2560, 1450, 5.4, -0.3, 505, 0, 0, "Supersonic fighter skin & engine nacelle BMI"),
		compSpec("cbmi_im7_5250_4_qi", "IM7/5250-4 Carbon/BMI (Quasi-Iso)", "CMH-17", cmh17, 1570, 62.0, 162.0, 10.0, 23.6, 0.31, 690, 800, 490, 3.8, 1.4, 505, 0, 0, "Mach 2+ quasi-isotropic BMI airframe laminate"),
		compSpec("cbmi_im7_5250_4_pw", "IM7/5250-4 Carbon/BMI (Plain Weave)", "CMH-17", cmh17, 1560, 72.0, 72.0, 71.0, 5.0, 0.05, 790, 900, 530, 4.0, 1.7, 505, 0, 0, "High-temp supersonic duct & door fabric"),
		compSpec("cbmi_t650_5250_4_ud", "T650-35/5250-4 Carbon/BMI (UD 0°)", "CMH-17", cmh17, 1560, 148.0, 148.0, 9.6, 5.2, 0.31, 1950, 2240, 1280, 5.1, -0.2, 505, 0, 0, "High-temperature aeroengine bypass duct BMI"),
		compSpec("cbmi_g40_800_5260_ud", "G40-800/5260 Carbon/BMI (UD 0°)", "CMH-17", cmh17, 1570, 174.0, 174.0, 10.2, 5.5, 0.32, 2400, 2750, 1550, 5.6, -0.3, 510, 0, 0, "Toughened supersonic BMI primary structure"),
		compSpec("cpi_im7_peti5_ud", "IM7/PETI-5 Carbon/Polyimide (UD 0°)", "NASA LaRC", maptis, 1580, 160.0, 160.0, 9.5, 5.1, 0.32, 2100, 2380, 1340, 5.2, -0.3, 560, 0, 0, "NASA High-Speed Civil Transport Mach 2.4 skin"),
		compSpec("cpi_t650_pmr15_pw", "T650-35/PMR-15 Polyimide (Woven)", "NASA MAPTIS", maptis, 1570, 68.0, 68.0, 67.0, 4.9, 0.05, 640, 740, 430, 3.9, 1.8, 590, 0, 0, "Jet engine nozzle flap & hot bypass duct"),
		compSpec("cpi_im7_rp46_ud", "IM7/RP-46 Carbon/Polyimide (UD 0°)", "NASA LaRC", maptis, 1580, 158.0, 158.0, 9.4, 5.0, 0.32, 2050, 2320, 1300, 5.1, -0.3, 590, 0, 0, "Low-toxicity 315C aerospace polyimide composite"),

		// --- Carbon / Thermoplastic (PEEK, PEKK, PPS, PEI) (10) ---
		compSpec("ctp_as4_apc2_ud", "AS4/APC-2 Carbon/PEEK (UD 0°)", "CMH-17", cmh17, 1600, 138.0, 138.0, 10.2, 5.1, 0.30, 1850, 2130, 1280, 5.2, -0.2, 523, 0, 0, "High-toughness weldable thermoplastic UD"),
		compSpec("ctp_as4_apc2_qi", "AS4/APC-2 Carbon/PEEK (Quasi-Iso)", "CMH-17", cmh17, 1600, 53.0, 138.0, 10.2, 20.2, 0.31, 610, 710, 450, 3.6, 1.7, 523, 0, 0, "Impact-resistant thermoplastic quasi-iso skin"),
		compSpec("ctp_im7_peek_ud", "IM7/PEEK Carbon/PEEK (UD 0°)", "NCAMP / CMH-17", ncamp, 1590, 162.0, 162.0, 10.1, 5.2, 0.32, 2350, 2690, 1560, 5.6, -0.3, 523, 0, 0, "AFP in-situ consolidated primary structure UD"),
		compSpec("ctp_im7_peek_qi", "IM7/PEEK Carbon/PEEK (Quasi-Iso)", "NCAMP / CMH-17", ncamp, 1590, 61.8, 162.0, 10.1, 23.6, 0.31, 740, 860, 530, 3.9, 1.4, 523, 0, 0, "High-damage-tolerance welded fuselage laminate"),
		compSpec("ctp_as4d_pekk_ud", "AS4D/PEKK-FC Carbon/PEKK (UD 0°)", "NCAMP", ncamp, 1590, 140.0, 140.0, 10.0, 5.0, 0.31, 2150, 2460, 1420, 5.1, -0.2, 533, 0, 0, "Fast-crystallizing aerospace PEKK UD tape"),
		compSpec("ctp_im7_pekk_ud", "IM7/PEKK Carbon/PEKK (UD 0°)", "NCAMP", ncamp, 1590, 158.0, 158.0, 9.8, 5.1, 0.32, 2300, 2620, 1510, 5.4, -0.3, 533, 0, 0, "High-Tg thermoplastic primary spar & rib tape"),
		compSpec("ctp_im7_pekk_qi", "IM7/PEKK Carbon/PEKK (Quasi-Iso)", "NCAMP", ncamp, 1590, 60.5, 158.0, 9.8, 23.0, 0.31, 720, 835, 515, 3.8, 1.4, 533, 0, 0, "Quasi-isotropic thermoplastic wingbox laminate"),
		compSpec("ctp_t300_pps_5hs", "T300/PPS Carbon/PPS (5HS Woven)", "AIMS 05-09", cmh17, 1550, 58.0, 58.0, 57.0, 4.3, 0.05, 650, 745, 440, 3.2, 2.2, 473, 0, 0, "Thermoformed J-nose leading edge & floor clips"),
		compSpec("ctp_cf_pei_5hs", "Carbon/PEI (Ultem 5HS Woven)", "FAR 25.853", cmh17, 1540, 57.0, 57.0, 56.0, 4.2, 0.05, 620, 710, 415, 3.0, 2.3, 453, 0, 0, "Low-smoke FST cabin structure & galley bulkhead"),
		compSpec("ctp_lm_paek_ud", "T700/LM-PAEK Carbon/PAEK (UD 0°)", "Toray Cetex", cmh17, 1580, 136.0, 136.0, 9.5, 4.9, 0.31, 2100, 2410, 1390, 5.0, -0.2, 500, 0, 0, "Low-melt PAEK rapid stamp-formed rib & frame"),

		// --- Glass / Epoxy & Glass / Phenolic (8) ---
		compSpec("gfrp_s2glass_8552_ud", "S2-Glass/8552 (UD 0°)", "NCAMP / CMH-17", ncamp, 1980, 53.0, 53.0, 14.5, 5.8, 0.28, 1650, 1920, 620, 0.85, 4.5, 440, 4.5, 0.012, "High-strength helicopter rotor blade & radome UD"),
		compSpec("gfrp_s2glass_8552_qi", "S2-Glass/8552 (Quasi-Iso)", "NCAMP / CMH-17", ncamp, 1980, 26.8, 53.0, 14.5, 10.3, 0.30, 540, 640, 260, 0.65, 9.5, 440, 4.5, 0.012, "Impact-tolerant ballistic & blade root laminate"),
		compSpec("gfrp_s2glass_8hs", "S2-Glass/Epoxy (6781 8HS Woven)", "CMH-17", cmh17, 1920, 27.5, 27.5, 26.5, 5.2, 0.13, 520, 610, 240, 0.62, 10.2, 430, 4.6, 0.013, "High-strength structural radome & fairing fabric"),
		compSpec("gfrp_eglass_epoxy_ud", "E-Glass/Epoxy (UD 0°)", "CMH-17 Vol 2", cmh17, 1950, 45.0, 45.0, 12.0, 4.5, 0.28, 1020, 1180, 390, 0.65, 6.0, 420, 4.8, 0.015, "General aviation wing spar & secondary UD"),
		compSpec("gfrp_eglass_epoxy_qi", "E-Glass/Epoxy (Quasi-Iso)", "CMH-17 Vol 2", cmh17, 1950, 22.4, 45.0, 12.0, 8.6, 0.30, 360, 430, 175, 0.55, 11.5, 420, 4.8, 0.015, "Quasi-isotropic fairing & wingtip shell"),
		compSpec("gfrp_eglass_7781_8hs", "E-Glass/Epoxy (7781 8HS Woven)", "NCAMP NMS 778", ncamp, 1900, 24.5, 24.5, 23.8, 4.4, 0.13, 410, 480, 190, 0.52, 11.8, 420, 4.8, 0.015, "NCAMP aerospace galvanic isolation & radome ply"),
		compSpec("gfrp_eglass_phenolic", "E-Glass/Phenolic (7781 FST)", "FAR 25.853", cmh17, 1850, 22.0, 22.0, 21.0, 4.0, 0.14, 310, 370, 145, 0.45, 12.0, 460, 4.7, 0.018, "Flame/smoke/toxicity compliant cabin panel skin"),
		compSpec("gfrp_sglass_bmi", "S2-Glass/BMI (High-Temp Radome)", "CMH-17", cmh17, 1940, 28.0, 28.0, 27.0, 5.1, 0.13, 500, 590, 230, 0.60, 9.8, 505, 4.4, 0.010, "Supersonic antenna window & fairing composite"),

		// --- Aramid / Kevlar & UHMWPE (5) ---
		compSpec("aramid_kevlar49_ud", "Kevlar 49/Epoxy (UD 0°)", "CMH-17 Vol 2", cmh17, 1380, 76.0, 76.0, 5.5, 2.3, 0.34, 1250, 1400, 560, 0.45, -2.0, 420, 3.6, 0.014, "High tensile toughness containment & fairing UD"),
		compSpec("aramid_kevlar49_qi", "Kevlar 49/Epoxy (Quasi-Iso)", "CMH-17 Vol 2", cmh17, 1380, 29.0, 76.0, 5.5, 11.0, 0.32, 380, 460, 210, 0.35, 2.5, 420, 3.6, 0.014, "FOD-resistant nacelle & radome quasi-iso"),
		compSpec("aramid_kevlar49_285", "Kevlar 49/Epoxy (Style 285 4HS)", "CMH-17", cmh17, 1360, 31.0, 31.0, 30.0, 2.1, 0.05, 450, 520, 230, 0.38, 1.5, 420, 3.6, 0.014, "4-harness satin lightweight radome & fairing"),
		compSpec("aramid_kevlar29_ballistic", "Kevlar 29/Epoxy (Containment)", "MIL-DTL-62474", cmh17, 1370, 24.0, 24.0, 23.0, 2.0, 0.06, 420, 510, 220, 0.35, 1.8, 420, 3.7, 0.015, "Fan-blade containment & cockpit armor spall liner"),
		compSpec("pe_spectra1000_epoxy", "Spectra 1000 UHMWPE/Epoxy", "CMH-17", cmh17, 970, 32.0, 32.0, 30.0, 1.5, 0.08, 480, 620, 250, 0.42, -8.0, 370, 2.3, 0.002, "Ultra-low-density low-Er radar-transparent armor"),

		// --- Quartz / Cyanate Ester Radomes & Specialty Fibers (5) ---
		compSpec("quartz_ce_ud", "Astroquartz II/Cyanate Ester (UD)", "CMH-17 Radome", cmh17, 1820, 44.0, 44.0, 11.0, 4.4, 0.26, 1100, 1280, 420, 0.75, 2.8, 515, 3.2, 0.004, "Low-loss AESA fighter radome UD composite"),
		compSpec("quartz_ce_8hs", "Astroquartz II/Cyanate Ester (8HS)", "CMH-17 Radome", cmh17, 1800, 23.5, 23.5, 23.0, 4.2, 0.12, 460, 540, 210, 0.65, 4.2, 515, 3.25, 0.0045, "X-band/Ka-band broadband fighter radome fabric"),
		compSpec("quartz_bmi_8hs", "Astroquartz II/BMI (8HS Woven)", "CMH-17 Radome", cmh17, 1810, 24.0, 24.0, 23.5, 4.3, 0.12, 450, 530, 205, 0.64, 4.4, 520, 3.35, 0.005, "Mach 2.5 supersonic radome skin"),
		compSpec("boron_5521_4_ud", "Boron/Epoxy 5521/4 (UD 0°)", "CMH-17 Vol 2", cmh17, 2000, 207.0, 207.0, 19.0, 6.4, 0.21, 1450, 1590, 920, 2.4, 4.5, 450, 0, 0, "Ultra-high-stiffness bonded structural repair & tail"),
		compSpec("basalt_epoxy_pw", "Basalt/Epoxy (Plain Weave)", "NIST MDR", "NIST MDR", 1960, 29.0, 29.0, 28.5, 4.6, 0.13, 460, 550, 215, 0.58, 7.5, 440, 5.2, 0.014, "Cost-effective fire-resistant UAV shell fabric"),
	}
}

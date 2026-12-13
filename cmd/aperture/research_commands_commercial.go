//go:build !internal_research

package main

type aircraftOption struct {
	id    string
	label string
	cmdID string
}

var aircraftOptions = []aircraftOption{
	{"blank", "+ New Blank Aircraft", "new_blank"},
	{"ref2_b747", "Boeing 747 Airliner", "load_b747"},
	{"ref1_c172", "Cessna 172 Trainer", "load_c172"},
	{"ref4_hale", "HALE UAV", "load_hale"},
}

func defaultStartupRefFlag() string { return "c172" }

func startupRefFlagUsage() string {
	return "Initial reference aircraft: blank|c172|b747|hale"
}

func modeFlagUsage() string {
	return "Initial document tab: model|3d|aero|prop|struct|fly|optimize|blueprint|plm"
}

func shadingFlagUsage() string {
	return "Initial 3D shading: matte|pathtrace|wire|cp|xray"
}

func solveNowLogMessage() string {
	return "Refreshed Aero/Prop/Struct/Flight physics"
}

func isDefaultStartupRef(refLower string) bool {
	return refLower == "" || refLower == "c172" || refLower == "ref1_c172"
}

func (s *ideShell) isResearchCmdActive(_ string) (bool, bool) { return false, false }

func (s *ideShell) execResearchCmd(_ string) bool { return false }

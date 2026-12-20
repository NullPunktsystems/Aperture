//go:build internal_research

package main

type aircraftOption struct {
	id    string
	label string
	cmdID string
}

var aircraftOptions = []aircraftOption{
	{"blank", "+ New Blank Aircraft", "new_blank"},
}

func defaultStartupRefFlag() string { return "blank" }

func startupRefFlagUsage() string {
	return "Initial aircraft workspace: blank"
}

func modeFlagUsage() string {
	return "Initial document tab: model|3d|aero|prop|struct|stealth|fly|optimize|blueprint|plm"
}

func shadingFlagUsage() string {
	return "Initial 3D shading: matte|pathtrace|wire|cp|rcs|xray"
}

func solveNowLogMessage() string {
	return "Refreshed Aero/Prop/Struct/Flight/RCS physics"
}

func isDefaultStartupRef(refLower string) bool {
	return refLower == "" || refLower == "blank" || refLower == "new_blank"
}

func (s *ideShell) isResearchCmdActive(_ string) (bool, bool) { return false, false }

func (s *ideShell) execResearchCmd(_ string) bool { return false }

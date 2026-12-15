//go:build internal_research

package main

type aircraftOption struct {
	id    string
	label string
	cmdID string
}

var aircraftOptions = []aircraftOption{
	{"blank", "+ New Blank Aircraft", "new_blank"},
	{"arrow-x1", "The Arrow (Arrow-X1)", "load_arrow_x1"},
	{"5thgen", "5th-Gen Stealth Fighter", "load_5thgen"},
	{"ref3_f16", "F-16 Supersonic Fighter", "load_f16"},
	{"ref2_b747", "Boeing 747 Airliner", "load_b747"},
	{"ref1_c172", "Cessna 172 Trainer", "load_c172"},
	{"ref4_hale", "HALE UAV", "load_hale"},
}

func defaultStartupRefFlag() string { return "f16" }

func startupRefFlagUsage() string {
	return "Initial reference aircraft: blank|c172|b747|f16|hale|5thgen"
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
	return refLower == "" || refLower == "f16" || refLower == "ref3_f16"
}

func (s *ideShell) isResearchCmdActive(cmdID string) (bool, bool) {
	switch cmdID {
	case "load_arrow_x1":
		return s.ctrl.ActiveRefID == "arrow-x1", true
	case "load_5thgen":
		return s.ctrl.ActiveRefID == "5thgen", true
	case "load_f16":
		return s.ctrl.ActiveRefID == "ref3_f16", true
	}
	return false, false
}

func (s *ideShell) execResearchCmd(cmdID string) bool {
	switch cmdID {
	case "load_arrow_x1":
		s.confirmIfDirty("Unsaved Changes", "Discard unsaved changes and load The Arrow (Arrow-X1)?", "Discard & Load", func() {
			_ = s.ctrl.LoadWorkstationPreset("arrow-x1")
			s.ctrl.LogConsole("FILE", "Loaded The Arrow (Arrow-X1)")
		})
		return true
	case "load_5thgen":
		s.confirmIfDirty("Unsaved Changes", "Discard unsaved changes and load 5th-Gen Stealth Fighter?", "Discard & Load", func() {
			_ = s.ctrl.LoadReferenceAircraft("5thgen")
			s.ctrl.LogConsole("FILE", "Loaded 5th-Gen Stealth Fighter")
		})
		return true
	case "load_f16":
		s.confirmIfDirty("Unsaved Changes", "Discard unsaved changes and load F-16 Supersonic Fighter?", "Discard & Load", func() {
			_ = s.ctrl.LoadReferenceAircraft("ref3_f16")
			s.ctrl.LogConsole("FILE", "Loaded F-16 Supersonic Fighter")
		})
		return true
	}
	return false
}

// Package report delegates V&V dossier rendering to
// github.com/Ingeniumware/gongjang-core/pkg/vv/report.
package report

import (
	"github.com/Ingeniumware/aperture/pkg/vv"
	corereport "github.com/Ingeniumware/gongjang-core/pkg/vv/report"
)

// RenderJSON serializes a SuiteReport into deterministic indented JSON.
func RenderJSON(rep vv.SuiteReport) ([]byte, error) {
	return corereport.RenderJSON(rep)
}

// RenderMarkdown renders a NASA-STD-7009B & AIAA G-077-1998 V&V Certification Dossier.
func RenderMarkdown(rep vv.SuiteReport) string {
	return corereport.RenderMarkdown(rep)
}

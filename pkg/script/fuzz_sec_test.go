package script

import (
	"strings"
	"testing"
)

func TestParseScriptRejectsDeepExprNesting(t *testing.T) {
	t.Parallel()

	deepParens := "set x = " + strings.Repeat("(", 512) + "1" + strings.Repeat(")", 512) + "\n"
	if _, err := Parse(deepParens); err == nil {
		t.Fatal("VULN-AP-04: script.Parse accepted 512-deep nested expression parens")
	}

	deepUnary := "set x = " + strings.Repeat("-", 512) + "1\n"
	if _, err := Parse(deepUnary); err == nil {
		t.Fatal("VULN-AP-04: script.Parse accepted 512-deep unary chain")
	}
}

func FuzzParseScript(f *testing.F) {
	f.Add("set wing.0.span = 10.5\nrun vlm(alpha=2.0)\nassert aero.cl > 0.1\n")
	f.Add("sweep alpha 0 10 2 { run vlm(alpha=alpha); record }\n")
	f.Add("set x = " + strings.Repeat("(", 200) + "1" + strings.Repeat(")", 200) + "\n")

	f.Fuzz(func(t *testing.T, src string) {
		_, _ = Parse(src)
	})
}

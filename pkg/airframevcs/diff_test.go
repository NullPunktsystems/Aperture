package airframevcs

import (
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/diff"
)

func TestDiffAirframesDelegatesToGongjangCoreDiff(t *testing.T) {
	before, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	after, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747 clone: %v", err)
	}
	hwBefore := hardware.DefaultLayoutForModel(before)
	hwAfter := hwBefore.Clone()

	// Move main wing +0.4m in X and add a new avionics LRU.
	if len(after.Geometry.Wings) > 0 {
		after.Geometry.Wings[0].OriginCAD.X += 0.4
	}
	hwAfter.Items = append(hwAfter.Items, hardware.HardwareItem{
		ID:        "test_lidar_pod",
		Name:      "Test LiDAR Pod",
		Category:  hardware.CategoryAvionics,
		DryMassKg: 14.5,
		LengthM:   0.6,
		WidthM:    0.25,
		HeightM:   0.25,
	})

	rep := DiffAirframes(before, after, hwBefore, hwAfter)
	if rep.Moved < 1 || rep.Added < 1 {
		t.Fatalf("expected >=1 moved and >=1 added change, got %+v", rep)
	}
	markers := BuildDiffMarkers(rep)
	if len(markers) != len(rep.Changes) {
		t.Fatalf("markers len=%d != changes len=%d", len(markers), len(rep.Changes))
	}
	foundMoved := false
	for _, m := range markers {
		if m.Change == diff.ChangeMoved {
			foundMoved = true
		}
	}
	if !foundMoved {
		t.Fatalf("expected moved marker in %+v", markers)
	}
	svg := RenderDiffSVG(rep, "F-16 Airframe Diff", 800, 480)
	if !strings.Contains(svg, "<svg") || !strings.Contains(svg, "F-16 Airframe Diff") {
		t.Fatalf("expected valid SVG output, got %q", svg[:min(80, len(svg))])
	}
}

package panels_test

import (
	"image"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func makeTestContext(w, h int) layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops: &ops,
		Metric: unit.Metric{
			PxPerDp: 1,
			PxPerSp: 1,
		},
		Constraints: layout.Exact(image.Pt(w, h)),
	}
}

package scene

import gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"

const defaultSmoothCreaseAngleDeg = 42.0

func recalcSmoothNormalsFast(m *MeshBuffer, creaseAngleDeg float64) {
	gjscene.RecalcSmoothNormalsFast(m, creaseAngleDeg)
}

func recalcSmoothNormalsFastSerial(m *MeshBuffer, creaseAngleDeg float64) {
	if creaseAngleDeg <= 0 {
		creaseAngleDeg = defaultSmoothCreaseAngleDeg
	}
	gjscene.ComputeSmoothNormalsFastWithWorkers(m, creaseAngleDeg, 1)
}

func recalcSmoothNormalsFastSerialNoFlatWithBBox(m *MeshBuffer, creaseAngleDeg float64) {
	gjscene.RecalcSmoothNormalsFastSerialNoFlatWithBBox(m, creaseAngleDeg)
}

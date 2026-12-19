package scene

import gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"

const defaultSmoothCreaseAngleDeg = 28.0

func recalcSmoothNormalsFast(m *MeshBuffer, creaseAngleDeg float64) {
	gjscene.RecalcSmoothNormalsFast(m, creaseAngleDeg)
}

func recalcSmoothNormalsFastSerial(m *MeshBuffer, creaseAngleDeg float64) {
	gjscene.ComputeSmoothNormalsFastWithWorkers(m, creaseAngleDeg, 1)
}

func recalcSmoothNormalsFastSerialNoFlatWithBBox(m *MeshBuffer, creaseAngleDeg float64) {
	gjscene.RecalcSmoothNormalsFastSerialNoFlatWithBBox(m, creaseAngleDeg)
}

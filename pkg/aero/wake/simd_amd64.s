//go:build amd64

#include "textflag.h"

DATA minDenom24<>+0(SB)/8, $1.0e-24
GLOBL minDenom24<>(SB), RODATA|NOPTR, $8

// func hasAVX2FMA() bool
TEXT ·hasAVX2FMA(SB), NOSPLIT, $0-1
	MOVL $1, AX
	XORL CX, CX
	CPUID
	// Check OSXSAVE (ECX bit 27) and FMA (ECX bit 12) and AVX (ECX bit 28)
	MOVL CX, DX
	ANDL $((1<<27)|(1<<28)|(1<<12)), DX
	CMPL DX, $((1<<27)|(1<<28)|(1<<12))
	JNE no_avx2

	// Check XGETBV(0) has XMM (bit 1) and YMM (bit 2) enabled by OS
	XORL CX, CX
	XGETBV
	ANDL $6, AX
	CMPL AX, $6
	JNE no_avx2

	// Check AVX2 (CPUID leaf 7, subleaf 0, EBX bit 5)
	MOVL $7, AX
	XORL CX, CX
	CPUID
	TESTL $(1<<5), BX
	JZ no_avx2

	MOVB $1, ret+0(FP)
	RET

no_avx2:
	MOVB $0, ret+0(FP)
	RET

// func biotSavartVatistasAVX2(args *vatistasSegArgs)
//
// Struct layout (all 8-byte fields):
//   0: px, 8: py, 16: pz, 24: n4
//   32: ax, 40: ay, 48: az
//   56: r0x, 64: r0y, 72: r0z, 80: r02
//   88: g4pi, 96: qRc2, 104: rc2r02sq
//   112: outX, 120: outY, 128: outZ
TEXT ·biotSavartVatistasAVX2(SB), NOSPLIT, $0-8
	MOVQ args+0(FP), DI
	MOVQ 24(DI), CX        // n4
	TESTQ CX, CX
	JLE done_zero

	// Load pointers into GP registers
	MOVQ 32(DI), R8        // ax
	MOVQ 40(DI), R9        // ay
	MOVQ 48(DI), R10       // az
	MOVQ 56(DI), R11       // r0x
	MOVQ 64(DI), R12       // r0y
	MOVQ 72(DI), R13       // r0z
	MOVQ 88(DI), R14       // g4pi
	MOVQ 96(DI), R15       // qRc2
	MOVQ 104(DI), BX       // rc2r02sq
	MOVQ 80(DI), DX        // r02

	// Zero accumulators: Y13=vx, Y14=vy, Y15=vz
	VXORPD Y13, Y13, Y13
	VXORPD Y14, Y14, Y14
	VXORPD Y15, Y15, Y15

	XORQ SI, SI            // byte offset = 0

loop:
	// r1x = px - ax[j], r1y = py - ay[j], r1z = pz - az[j]
	VBROADCASTSD 0(DI), Y0
	VSUBPD (R8)(SI*1), Y0, Y0      // Y0 = r1x
	VBROADCASTSD 8(DI), Y1
	VSUBPD (R9)(SI*1), Y1, Y1      // Y1 = r1y
	VBROADCASTSD 16(DI), Y2
	VSUBPD (R10)(SI*1), Y2, Y2     // Y2 = r1z

	// Load r0x, r0y, r0z
	VMOVUPD (R11)(SI*1), Y3        // Y3 = r0x
	VMOVUPD (R12)(SI*1), Y4        // Y4 = r0y
	VMOVUPD (R13)(SI*1), Y5        // Y5 = r0z

	// r2 = r1 - r0 -> Y6=r2x, Y7=r2y, Y8=r2z
	VSUBPD Y3, Y0, Y6              // Y6 = r2x
	VSUBPD Y4, Y1, Y7              // Y7 = r2y
	VSUBPD Y5, Y2, Y8              // Y8 = r2z

	// r1sq + qRc2 -> Y9
	VMOVUPD (R15)(SI*1), Y9        // Y9 = qRc2
	VFMADD231PD Y0, Y0, Y9
	VFMADD231PD Y1, Y1, Y9
	VFMADD231PD Y2, Y2, Y9
	VSQRTPD Y9, Y9                 // Y9 = r1Safe

	// r2sq + qRc2 -> Y10
	VMOVUPD (R15)(SI*1), Y10       // Y10 = qRc2
	VFMADD231PD Y6, Y6, Y10
	VFMADD231PD Y7, Y7, Y10
	VFMADD231PD Y8, Y8, Y10
	VSQRTPD Y10, Y10               // Y10 = r2Safe

	// d1 = r0.r1 -> Y11; d2 = r0.r2 -> Y12
	VMULPD Y3, Y0, Y11
	VFMADD231PD Y4, Y1, Y11
	VFMADD231PD Y5, Y2, Y11        // Y11 = r0.r1

	VMULPD Y3, Y6, Y12
	VFMADD231PD Y4, Y7, Y12
	VFMADD231PD Y5, Y8, Y12        // Y12 = r0.r2

	// dot = d1/r1Safe - d2/r2Safe -> Y11
	VDIVPD Y9, Y11, Y11
	VDIVPD Y10, Y12, Y12
	VSUBPD Y12, Y11, Y11           // Y11 = dot

	// c = r1 x r2:
	//   cx = r1y*r2z - r1z*r2y -> Y9
	//   cy = r1z*r2x - r1x*r2z -> Y10
	//   cz = r1x*r2y - r1y*r2x -> Y12
	VMULPD Y1, Y8, Y9
	VFNMADD231PD Y2, Y7, Y9        // Y9 = cx

	VMULPD Y2, Y6, Y10
	VFNMADD231PD Y0, Y8, Y10       // Y10 = cy

	VMULPD Y0, Y7, Y12
	VFNMADD231PD Y1, Y6, Y12       // Y12 = cz

	// c2 = cx^2 + cy^2 + cz^2 -> Y0
	VMULPD Y9, Y9, Y0
	VFMADD231PD Y10, Y10, Y0
	VFMADD231PD Y12, Y12, Y0       // Y0 = c2

	// denom = sqrt(c2*c2 + rc2r02sq) -> Y1
	VMOVUPD (BX)(SI*1), Y1         // Y1 = rc2r02sq
	VFMADD231PD Y0, Y0, Y1
	VSQRTPD Y1, Y1                 // Y1 = denom

	// Mask out denom < 1e-24 (Y2 = mask)
	VBROADCASTSD minDenom24<>(SB), Y2
	VCMPPD $13, Y2, Y1, Y2         // Y1 >= 1e-24 (CMP_GE_OS = 13)

	// fac = (g4pi * dot) / denom, masked
	VMULPD (R14)(SI*1), Y11, Y11
	VDIVPD Y1, Y11, Y11
	VANDPD Y2, Y11, Y11            // Y11 = fac (0 where denom < 1e-24)

	// Accumulate vx, vy, vz
	VFMADD231PD Y9, Y11, Y13
	VFMADD231PD Y10, Y11, Y14
	VFMADD231PD Y12, Y11, Y15

	ADDQ $32, SI
	DECQ CX
	JNZ loop

	// Horizontal sum of Y13, Y14, Y15
	VEXTRACTF128 $1, Y13, X0
	VADDPD X0, X13, X13
	VHADDPD X13, X13, X13
	VMOVSD X13, 112(DI)

	VEXTRACTF128 $1, Y14, X1
	VADDPD X1, X14, X14
	VHADDPD X14, X14, X14
	VMOVSD X14, 120(DI)

	VEXTRACTF128 $1, Y15, X2
	VADDPD X2, X15, X15
	VHADDPD X15, X15, X15
	VMOVSD X15, 128(DI)

	VZEROUPPER
	RET

done_zero:
	VXORPD X0, X0, X0
	VMOVSD X0, 112(DI)
	VMOVSD X0, 120(DI)
	VMOVSD X0, 128(DI)
	RET

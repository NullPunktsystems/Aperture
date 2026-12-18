//go:build amd64

#include "textflag.h"

DATA l2MinSq24<>+0(SB)/8, $1.0e-24
GLOBL l2MinSq24<>(SB), RODATA|NOPTR, $8

DATA l2One<>+0(SB)/8, $1.0
GLOBL l2One<>(SB), RODATA|NOPTR, $8

DATA l2Inv4Pi<>+0(SB)/8, $0.0795774715459476678844418816862571810172298228702282243738336720
GLOBL l2Inv4Pi<>(SB), RODATA|NOPTR, $8

// func hasAVX2FMA() bool
TEXT ·hasAVX2FMA(SB), NOSPLIT, $0-1
	MOVL $1, AX
	XORL CX, CX
	CPUID
	MOVL CX, DX
	ANDL $((1<<27)|(1<<28)|(1<<12)), DX
	CMPL DX, $((1<<27)|(1<<28)|(1<<12))
	JNE no_avx2

	XORL CX, CX
	XGETBV
	ANDL $6, AX
	CMPL AX, $6
	JNE no_avx2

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

// func horseshoeDotRowAVX2(args *horseshoeRowArgs) int64
//
// Computes out[j] = horseshoeVelocityFused(p, panel[j]) . n for j in [0, 4*n4).
// Returns 0 on success, or (groupIdx+1) if a group had a degenerate r1sq/r2sq < 1e-24
// so the Go caller can fix up that 4-panel group with horseshoeVelocityDegenerate.
//
// Struct layout (all 8-byte aligned):
//   0: px, 8: py, 16: pz
//   24: nx, 32: ny, 40: nz
//   48: n4
//   56: ax, 64: ay, 72: az
//   80: bx, 88: by, 96: bz
//   104: r0x, 112: r0y, 120: r0z
//   128: rc2, 136: rc2r02
//   144: out
TEXT ·horseshoeDotRowAVX2(SB), NOSPLIT, $0-16
	MOVQ args+0(FP), DI
	MOVQ 48(DI), CX        // n4
	TESTQ CX, CX
	JLE done_ok

	MOVQ 56(DI), R8        // ax
	MOVQ 64(DI), R9        // ay
	MOVQ 72(DI), R10       // az
	MOVQ 80(DI), R11       // bx
	MOVQ 88(DI), R12       // by
	MOVQ 96(DI), R13       // bz
	MOVQ 128(DI), R14      // rc2
	MOVQ 136(DI), R15      // rc2r02
	MOVQ 144(DI), BX       // out

	XORQ SI, SI            // byte offset = 0
	XORQ AX, AX            // degenerate count / flag (0 = none)

loop:
	// r1 = p - a -> Y0=r1x, Y1=r1y, Y2=r1z
	VBROADCASTSD 0(DI), Y0
	VSUBPD (R8)(SI*1), Y0, Y0
	VBROADCASTSD 8(DI), Y1
	VSUBPD (R9)(SI*1), Y1, Y1
	VBROADCASTSD 16(DI), Y2
	VSUBPD (R10)(SI*1), Y2, Y2

	// r2 = p - b -> Y3=r2x, Y4=r2y, Y5=r2z
	VBROADCASTSD 0(DI), Y3
	VSUBPD (R11)(SI*1), Y3, Y3
	VBROADCASTSD 8(DI), Y4
	VSUBPD (R12)(SI*1), Y4, Y4
	VBROADCASTSD 16(DI), Y5
	VSUBPD (R13)(SI*1), Y5, Y5

	// r1sq -> Y6, r2sq -> Y7
	VMULPD Y0, Y0, Y6
	VFMADD231PD Y1, Y1, Y6
	VFMADD231PD Y2, Y2, Y6

	VMULPD Y3, Y3, Y7
	VFMADD231PD Y4, Y4, Y7
	VFMADD231PD Y5, Y5, Y7

	// Check degenerate: r1sq < 1e-24 || r2sq < 1e-24
	VBROADCASTSD l2MinSq24<>(SB), Y8
	VCMPPD $1, Y8, Y6, Y9          // r1sq < 1e-24 (CMP_LT_OS = 1)
	VCMPPD $1, Y8, Y7, Y10         // r2sq < 1e-24
	VORPD Y10, Y9, Y9
	VMOVMSKPD Y9, DX
	TESTL DX, DX
	JNZ mark_degen

	// invR1 = 1 / sqrt(r1sq) -> Y6; invR2 = 1 / sqrt(r2sq) -> Y7
	VSQRTPD Y6, Y6
	VSQRTPD Y7, Y7
	VBROADCASTSD l2One<>(SB), Y11
	VDIVPD Y6, Y11, Y6             // Y6 = invR1
	VDIVPD Y7, Y11, Y7             // Y7 = invR2

	// Bound segment A -> B:
	// cx = r1y*r2z - r1z*r2y -> Y9
	// cy = r1z*r2x - r1x*r2z -> Y10
	// cz = r1x*r2y - r1y*r2x -> Y11
	VMULPD Y1, Y5, Y9
	VFNMADD231PD Y2, Y4, Y9
	VMULPD Y2, Y3, Y10
	VFNMADD231PD Y0, Y5, Y10
	VMULPD Y0, Y4, Y11
	VFNMADD231PD Y1, Y3, Y11

	// denom = cx^2 + cy^2 + cz^2 + rc2r02 -> Y12
	VMOVUPD (R15)(SI*1), Y12
	VFMADD231PD Y9, Y9, Y12
	VFMADD231PD Y10, Y10, Y12
	VFMADD231PD Y11, Y11, Y12

	// mask = (denom >= 1e-24) -> Y13 (Y8 still holds 1e-24)
	VCMPPD $13, Y8, Y12, Y13

	// dot1 = (r0x*r1x + r0y*r1y + r0z*r1z)*invR1 -> Y14
	// dot2 = (r0x*r2x + r0y*r2y + r0z*r2z)*invR2 -> Y15
	MOVQ 104(DI), DX               // r0x
	VMOVUPD (DX)(SI*1), Y8
	VMULPD Y8, Y0, Y14
	VMULPD Y8, Y3, Y15

	MOVQ 112(DI), DX               // r0y
	VMOVUPD (DX)(SI*1), Y8
	VFMADD231PD Y8, Y1, Y14
	VFMADD231PD Y8, Y4, Y15

	MOVQ 120(DI), DX               // r0z
	VMOVUPD (DX)(SI*1), Y8
	VFMADD231PD Y8, Y2, Y14
	VFMADD231PD Y8, Y5, Y15

	VMULPD Y6, Y14, Y14            // dot1
	VMULPD Y7, Y15, Y15            // dot2
	VSUBPD Y15, Y14, Y14           // dot1 - dot2
	VBROADCASTSD l2Inv4Pi<>(SB), Y8
	VMULPD Y8, Y14, Y14
	VDIVPD Y12, Y14, Y14
	VANDPD Y13, Y14, Y14           // Y14 = fac

	// vx = cx*fac -> Y9, vy = cy*fac -> Y10, vz = cz*fac -> Y11
	VMULPD Y14, Y9, Y9
	VMULPD Y14, Y10, Y10
	VMULPD Y14, Y11, Y11

	// Right trailing leg B -> +inf:
	// d2B = r2y^2 + r2z^2 + rc2 -> Y12
	VMOVUPD (R14)(SI*1), Y12       // rc2
	VFMADD231PD Y4, Y4, Y12
	VFMADD231PD Y5, Y5, Y12
	// facB = (1 + r2x*invR2) * inv4Pi / d2B -> Y13
	VBROADCASTSD l2One<>(SB), Y13
	VFMADD231PD Y3, Y7, Y13
	VMULPD Y8, Y13, Y13            // Y8 = inv4Pi
	VDIVPD Y12, Y13, Y13
	// vy -= r2z * facB; vz += r2y * facB
	VFNMADD231PD Y5, Y13, Y10
	VFMADD231PD Y4, Y13, Y11

	// Left trailing leg +inf -> A:
	// d2A = r1y^2 + r1z^2 + rc2 -> Y12
	VMOVUPD (R14)(SI*1), Y12       // rc2
	VFMADD231PD Y1, Y1, Y12
	VFMADD231PD Y2, Y2, Y12
	// facA = (1 + r1x*invR1) * inv4Pi / d2A -> Y13
	VBROADCASTSD l2One<>(SB), Y13
	VFMADD231PD Y0, Y6, Y13
	VMULPD Y8, Y13, Y13
	VDIVPD Y12, Y13, Y13
	// vy += r1z * facA; vz -= r1y * facA
	VFMADD231PD Y2, Y13, Y10
	VFNMADD231PD Y1, Y13, Y11

	// out = vx*nx + vy*ny + vz*nz
	VBROADCASTSD 24(DI), Y12
	VMULPD Y12, Y9, Y9
	VBROADCASTSD 32(DI), Y13
	VFMADD231PD Y13, Y10, Y9
	VBROADCASTSD 40(DI), Y14
	VFMADD231PD Y14, Y11, Y9

	VMOVUPD Y9, (BX)(SI*1)

	ADDQ $32, SI
	DECQ CX
	JNZ loop

done_ok:
	VZEROUPPER
	MOVQ AX, ret+8(FP)
	RET

mark_degen:
	// Mark output with NaN-safe sentinel? No, just return (1) and let Go handle degenerate row!
	MOVQ $1, AX
	VZEROUPPER
	MOVQ AX, ret+8(FP)
	RET

// func luRank1UpdateAVX2(a *float64, n, k int64, invDiag float64)
// For i = k+1..n-1:
//   lik := a[i*n + k] * invDiag
//   a[i*n + k] = lik
//   a[i*n + j] -= lik * a[k*n + j]  for j = k+1..n-1
TEXT ·luRank1UpdateAVX2(SB), NOSPLIT, $0-32
	MOVQ a+0(FP), R8          // base pointer a
	MOVQ n+8(FP), R9          // n
	MOVQ k+16(FP), R10        // k
	VMOVSD invDiag+24(FP), X15 // invDiag

	// rem = n - k - 1
	MOVQ R9, R11
	SUBQ R10, R11
	DECQ R11
	TESTQ R11, R11
	JLE lu_done

	// stride = n * 8
	MOVQ R9, R12
	SHLQ $3, R12

	// uRow = a + (k*n + k + 1)*8 -> R13
	MOVQ R10, AX
	IMULQ R9, AX
	ADDQ R10, AX
	INCQ AX
	LEAQ (R8)(AX*8), R13

	// rowPtr = a + ((k+1)*n + k)*8 -> R14 (points to a[i*n + k])
	LEAQ -8(R13)(R12*1), R14

	// rowCount = rem -> R15
	MOVQ R11, R15

lu_row_loop:
	VMOVSD (R14), X0          // a[i*n + k]
	VMULSD X15, X0, X0        // lik = a[i*n + k] * invDiag
	VMOVSD X0, (R14)          // store lik

	// Broadcast lik to Y0
	VBROADCASTSD X0, Y0

	LEAQ 8(R14), DI           // dst = &a[i*n + k + 1]
	MOVQ R13, SI              // src = uRow
	MOVQ R11, CX              // rem
	XORQ AX, AX               // j = 0

	CMPQ CX, $8
	JL lu_j4

lu_j8:
	VMOVUPD (SI)(AX*8), Y1
	VMOVUPD 32(SI)(AX*8), Y2
	VMOVUPD (DI)(AX*8), Y3
	VMOVUPD 32(DI)(AX*8), Y4
	VFNMADD231PD Y0, Y1, Y3
	VFNMADD231PD Y0, Y2, Y4
	VMOVUPD Y3, (DI)(AX*8)
	VMOVUPD Y4, 32(DI)(AX*8)
	ADDQ $8, AX
	SUBQ $8, CX
	CMPQ CX, $8
	JGE lu_j8

lu_j4:
	CMPQ CX, $4
	JL lu_j1
	VMOVUPD (SI)(AX*8), Y1
	VMOVUPD (DI)(AX*8), Y3
	VFNMADD231PD Y0, Y1, Y3
	VMOVUPD Y3, (DI)(AX*8)
	ADDQ $4, AX
	SUBQ $4, CX

lu_j1:
	TESTQ CX, CX
	JLE lu_next_row
lu_j1_loop:
	VMOVSD (SI)(AX*8), X1
	VMOVSD (DI)(AX*8), X3
	VFNMADD231SD X0, X1, X3
	VMOVSD X3, (DI)(AX*8)
	INCQ AX
	DECQ CX
	JNZ lu_j1_loop

lu_next_row:
	ADDQ R12, R14             // next row
	DECQ R15
	JNZ lu_row_loop

lu_done:
	VZEROUPPER
	RET

#include "textflag.h"

// Ядро свёртки: четыре соседние точки, шестнадцать каналов на выходе, rows строк подряд.
// func kernFast(acc, src, w *float32, n, step, rows, line int)
TEXT ·kernFast(SB), NOSPLIT, $0-56
	MOVQ acc+0(FP), DI
	MOVQ src+8(FP), AX
	MOVQ w+16(FP), DX
	MOVQ step+32(FP), R8
	MOVQ rows+40(FP), BX
	MOVQ line+48(FP), R12
	VMOVUPS (DI), Y0
	VMOVUPS 32(DI), Y1
	VMOVUPS 64(DI), Y2
	VMOVUPS 96(DI), Y3
	VMOVUPS 128(DI), Y4
	VMOVUPS 160(DI), Y5
	VMOVUPS 192(DI), Y6
	VMOVUPS 224(DI), Y7
row:
	MOVQ n+24(FP), CX
	MOVQ AX, SI
	LEAQ (SI)(R8*1), R9
	LEAQ (SI)(R8*2), R10
	LEAQ (R9)(R8*2), R11
loop:
	VMOVUPS (DX), Y8
	VMOVUPS 32(DX), Y9
	VBROADCASTSS (SI), Y10
	VBROADCASTSS (R9), Y11
	VFMADD231PS Y8, Y10, Y0
	VFMADD231PS Y9, Y10, Y1
	VFMADD231PS Y8, Y11, Y2
	VFMADD231PS Y9, Y11, Y3
	VBROADCASTSS (R10), Y12
	VBROADCASTSS (R11), Y13
	VFMADD231PS Y8, Y12, Y4
	VFMADD231PS Y9, Y12, Y5
	VFMADD231PS Y8, Y13, Y6
	VFMADD231PS Y9, Y13, Y7
	ADDQ $4, SI
	ADDQ $4, R9
	ADDQ $4, R10
	ADDQ $4, R11
	ADDQ $64, DX
	DECQ CX
	JNZ loop
	ADDQ R12, AX
	DECQ BX
	JNZ row
	VMOVUPS Y0, (DI)
	VMOVUPS Y1, 32(DI)
	VMOVUPS Y2, 64(DI)
	VMOVUPS Y3, 96(DI)
	VMOVUPS Y4, 128(DI)
	VMOVUPS Y5, 160(DI)
	VMOVUPS Y6, 192(DI)
	VMOVUPS Y7, 224(DI)
	VZEROUPPER
	RET

// То же для старых процессоров без AVX2: по четыре числа за раз, точки по очереди.
// func kernSlow(acc, src, w *float32, n, step, rows, line int)
TEXT ·kernSlow(SB), NOSPLIT, $0-56
	MOVQ acc+0(FP), DI
	MOVQ src+8(FP), AX
	MOVQ step+32(FP), R8
	MOVQ line+48(FP), R12
	MOVQ $4, R13
point:
	MOVQ w+16(FP), DX
	MOVQ rows+40(FP), BX
	MOVQ AX, R9
	MOVUPS (DI), X0
	MOVUPS 16(DI), X1
	MOVUPS 32(DI), X2
	MOVUPS 48(DI), X3
rowS:
	MOVQ n+24(FP), CX
	MOVQ R9, SI
loopS:
	MOVSS (SI), X8
	SHUFPS $0, X8, X8
	MOVUPS (DX), X4
	MOVUPS 16(DX), X5
	MOVUPS 32(DX), X6
	MOVUPS 48(DX), X7
	MULPS X8, X4
	MULPS X8, X5
	MULPS X8, X6
	MULPS X8, X7
	ADDPS X4, X0
	ADDPS X5, X1
	ADDPS X6, X2
	ADDPS X7, X3
	ADDQ $4, SI
	ADDQ $64, DX
	DECQ CX
	JNZ loopS
	ADDQ R12, R9
	DECQ BX
	JNZ rowS
	MOVUPS X0, (DI)
	MOVUPS X1, 16(DI)
	MOVUPS X2, 32(DI)
	MOVUPS X3, 48(DI)
	ADDQ $64, DI
	ADDQ R8, AX
	DECQ R13
	JNZ point
	RET

DATA nums<>+0(SB)/4, $2.0
DATA nums<>+4(SB)/4, $4.0
DATA nums<>+8(SB)/4, $5.0
DATA nums<>+12(SB)/4, $8.0
GLOBL nums<>(SB), RODATA|NOPTR, $16

// Шесть строк src превращаются в шесть строк dst (см. waveIn в tokens_wave.go). n — чисел в строке, кратно восьми.
// func waveIn(dst, src *float32, to, from, n int)
TEXT ·waveIn(SB), NOSPLIT, $0-40
	MOVQ dst+0(FP), DI
	MOVQ src+8(FP), SI
	MOVQ to+16(FP), R8
	MOVQ from+24(FP), R9
	MOVQ n+32(FP), CX
	LEAQ (R8)(R8*2), R10
	LEAQ (R9)(R9*2), R11
	LEAQ (DI)(R10*1), DX
	LEAQ (SI)(R11*1), BX
	VBROADCASTSS nums<>+0(SB), Y13
	VBROADCASTSS nums<>+4(SB), Y14
	VBROADCASTSS nums<>+8(SB), Y15
loopI:
	VMOVUPS (SI), Y0
	VMOVUPS (SI)(R9*1), Y1
	VMOVUPS (SI)(R9*2), Y2
	VMOVUPS (BX), Y3
	VMOVUPS (BX)(R9*1), Y4
	VMOVUPS (BX)(R9*2), Y5
	// 4a - 5c + e
	VMOVAPS Y4, Y6
	VFMADD231PS Y14, Y0, Y6
	VFNMADD231PS Y15, Y2, Y6
	VMOVUPS Y6, (DI)
	// 4b - 5d + f
	VMOVAPS Y5, Y7
	VFMADD231PS Y14, Y1, Y7
	VFNMADD231PS Y15, Y3, Y7
	VMOVUPS Y7, (DX)(R8*2)
	// e - 4c и d - 4b
	VMOVAPS Y4, Y8
	VFNMADD231PS Y14, Y2, Y8
	VMOVAPS Y3, Y9
	VFNMADD231PS Y14, Y1, Y9
	VADDPS Y9, Y8, Y10
	VSUBPS Y9, Y8, Y11
	VMOVUPS Y10, (DI)(R8*1)
	VMOVUPS Y11, (DI)(R8*2)
	// e - c и 2(d - b)
	VSUBPS Y2, Y4, Y8
	VSUBPS Y1, Y3, Y9
	VMULPS Y13, Y9, Y9
	VADDPS Y9, Y8, Y10
	VSUBPS Y9, Y8, Y11
	VMOVUPS Y10, (DX)
	VMOVUPS Y11, (DX)(R8*1)
	ADDQ $32, SI
	ADDQ $32, BX
	ADDQ $32, DI
	ADDQ $32, DX
	SUBQ $8, CX
	JG loopI
	VZEROUPPER
	RET

// Шесть строк обратно в четыре.
// func waveOut(dst, src *float32, to, from, n int)
TEXT ·waveOut(SB), NOSPLIT, $0-40
	MOVQ dst+0(FP), DI
	MOVQ src+8(FP), SI
	MOVQ to+16(FP), R8
	MOVQ from+24(FP), R9
	MOVQ n+32(FP), CX
	LEAQ (R8)(R8*2), R10
	LEAQ (R9)(R9*2), R11
	LEAQ (SI)(R11*1), BX
	VBROADCASTSS nums<>+0(SB), Y13
	VBROADCASTSS nums<>+4(SB), Y14
	VBROADCASTSS nums<>+12(SB), Y15
loopO:
	VMOVUPS (SI), Y0
	VMOVUPS (SI)(R9*1), Y1
	VMOVUPS (SI)(R9*2), Y2
	VMOVUPS (BX), Y3
	VMOVUPS (BX)(R9*1), Y4
	VMOVUPS (BX)(R9*2), Y5
	VADDPS Y2, Y1, Y6
	VSUBPS Y2, Y1, Y7
	VADDPS Y4, Y3, Y8
	VSUBPS Y4, Y3, Y9
	VADDPS Y6, Y0, Y0
	VADDPS Y8, Y0, Y0
	VMOVUPS Y0, (DI)
	VADDPS Y7, Y5, Y5
	VFMADD231PS Y15, Y9, Y5
	VMOVUPS Y5, (DI)(R10*1)
	VFMADD231PS Y13, Y9, Y7
	VMOVUPS Y7, (DI)(R8*1)
	VFMADD231PS Y14, Y8, Y6
	VMOVUPS Y6, (DI)(R8*2)
	ADDQ $32, SI
	ADDQ $32, BX
	ADDQ $32, DI
	SUBQ $8, CX
	JG loopO
	VZEROUPPER
	RET

// Четыре готовые точки ложатся на свои места, а всё, что меньше least, становится least. step — сколько байт между точками.
// func put(dst, acc *float32, step int, least float32)
TEXT ·put(SB), NOSPLIT, $0-28
	MOVQ dst+0(FP), DI
	MOVQ acc+8(FP), SI
	MOVQ step+16(FP), R8
	VBROADCASTSS least+24(FP), Y1
	MOVQ $4, CX
loopP:
	VMAXPS (SI), Y1, Y0
	VMAXPS 32(SI), Y1, Y2
	VMOVUPS Y0, (DI)
	VMOVUPS Y2, 32(DI)
	ADDQ $64, SI
	ADDQ R8, DI
	DECQ CX
	JNZ loopP
	VZEROUPPER
	RET

// func relu(p *float32, n int)
TEXT ·relu(SB), NOSPLIT, $0-16
	MOVQ p+0(FP), DI
	MOVQ n+8(FP), CX
	VXORPS Y1, Y1, Y1
loopL:
	VMAXPS (DI), Y1, Y0
	VMOVUPS Y0, (DI)
	ADDQ $32, DI
	SUBQ $8, CX
	JG loopL
	VZEROUPPER
	RET

// func plus(a, b *float32, n int)
TEXT ·plus(SB), NOSPLIT, $0-24
	MOVQ a+0(FP), DI
	MOVQ b+8(FP), SI
	MOVQ n+16(FP), CX
loopA:
	VMOVUPS (DI), Y0
	VADDPS (SI), Y0, Y0
	VMOVUPS Y0, (DI)
	ADDQ $32, DI
	ADDQ $32, SI
	SUBQ $8, CX
	JG loopA
	VZEROUPPER
	RET

// Строка снимка с весом k прибавляется к сумме. n — сколько байт, кратно восьми.
// func addRow(sum *float32, pix *byte, k float32, n int)
TEXT ·addRow(SB), NOSPLIT, $0-32
	MOVQ sum+0(FP), DI
	MOVQ pix+8(FP), SI
	VBROADCASTSS k+16(FP), Y1
	MOVQ n+24(FP), CX
loopR:
	VPMOVZXBD (SI), Y0
	VCVTDQ2PS Y0, Y0
	VFMADD213PS (DI), Y1, Y0
	VMOVUPS Y0, (DI)
	ADDQ $8, SI
	ADDQ $32, DI
	SUBQ $8, CX
	JG loopR
	VZEROUPPER
	RET

DATA swapMask<>+0(SB)/8, $0x0704050603000102
DATA swapMask<>+8(SB)/8, $0x0F0C0D0E0B08090A
DATA swapMask<>+16(SB)/8, $0x0704050603000102
DATA swapMask<>+24(SB)/8, $0x0F0C0D0E0B08090A
GLOBL swapMask<>(SB), RODATA|NOPTR, $32

// Синий и красный меняются местами, прозрачность становится полной. n кратно восьми.
// func swapFast(dst, src *uint32, n int)
TEXT ·swapFast(SB), NOSPLIT, $0-24
	MOVQ dst+0(FP), DI
	MOVQ src+8(FP), SI
	MOVQ n+16(FP), CX
	VMOVDQU swapMask<>(SB), Y1
	VPCMPEQD Y2, Y2, Y2
	VPSLLD $24, Y2, Y2
loopW:
	VMOVDQU (SI), Y0
	VPSHUFB Y1, Y0, Y0
	VPOR Y2, Y0, Y0
	VMOVDQU Y0, (DI)
	ADDQ $32, SI
	ADDQ $32, DI
	SUBQ $8, CX
	JG loopW
	VZEROUPPER
	RET

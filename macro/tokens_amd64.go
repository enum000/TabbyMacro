package main

import "golang.org/x/sys/cpu"

// Быстрые куски нейросети на ассемблере. AVX2 есть почти у всех процессоров с 2013 года, kernSlow работает и на остальных.

//go:noescape
func kernFast(acc, src, w *float32, n, step, rows, line int)

//go:noescape
func kernSlow(acc, src, w *float32, n, step, rows, line int)

//go:noescape
func waveIn(dst, src *float32, to, from, n int)

//go:noescape
func waveOut(dst, src *float32, to, from, n int)

//go:noescape
func put(dst, acc *float32, step int, least float32)

//go:noescape
func relu(p *float32, n int)

//go:noescape
func plus(a, b *float32, n int)

//go:noescape
func addRow(sum *float32, pix *byte, k float32, n int)

//go:noescape
func swapFast(dst, src *uint32, n int)

var fastCPU = cpu.X86.HasAVX2 && cpu.X86.HasFMA

// kern считает свёртку rows×(n/каналы) для четырёх соседних точек и шестнадцати каналов на выходе и прибавляет её к acc.
// step — сколько байт от точки к точке, line — от строки к строке.
func kern(acc, src, w *float32, n, step, rows, line int) {
	if fastCPU {
		kernFast(acc, src, w, n, step, rows, line)
	} else {
		kernSlow(acc, src, w, n, step, rows, line)
	}
}

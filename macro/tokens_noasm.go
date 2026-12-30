//go:build !amd64

package main

import "unsafe"

const fastCPU = false

func waveIn(dst, src *float32, to, from, n int)        { panic("нет быстрого ядра") }
func waveOut(dst, src *float32, to, from, n int)       { panic("нет быстрого ядра") }
func put(dst, acc *float32, step int, least float32)   { panic("нет быстрого ядра") }
func relu(p *float32, n int)                           { panic("нет быстрого ядра") }
func plus(a, b *float32, n int)                        { panic("нет быстрого ядра") }
func addRow(sum *float32, pix *byte, k float32, n int) { panic("нет быстрого ядра") }

func swapFast(dst, src *uint32, n int) { panic("нет быстрого ядра") }

func kern(acc, src, w *float32, n, step, rows, line int) {
	at := func(p *float32, bytes int) float32 { return *(*float32)(unsafe.Add(unsafe.Pointer(p), bytes)) }
	out := unsafe.Slice(acc, 64)
	for y := range rows {
		for i := range n {
			for q := range 4 {
				v := at(src, y*line+q*step+i*4)
				for j := range 16 {
					out[q*16+j] += v * at(w, ((y*n+i)*16+j)*4)
				}
			}
		}
	}
}

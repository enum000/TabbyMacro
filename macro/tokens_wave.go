package main

import "unsafe"

// Короткий счёт свёртки 3×3 (способ Винограда): квадрат 4×4 точки получается за 36 умножений вместо 144.
// Вход 6×6 заранее складывается и вычитается хитрым образом, потом перемножается с пересчитанными весами,
// и ещё несколько сложений дают ровно тот же ответ, что и обычная свёртка.

// waves пересчитывает веса слоя.
func (c *conv) waves() []float32 {
	g := [6][3]float64{{1. / 4, 0, 0}, {-1. / 6, -1. / 6, -1. / 6}, {-1. / 6, 1. / 6, -1. / 6}, {1. / 24, 1. / 12, 1. / 6}, {1. / 24, -1. / 12, 1. / 6}, {0, 0, 1}}
	blocks := (c.out + 15) / 16
	out := make([]float32, 36*blocks*c.in*16)
	for o := range blocks {
		for i := range c.in {
			for j := range 16 {
				for u := range 6 {
					for v := range 6 {
						s := 0.0
						for y := range 3 {
							for x := range 3 {
								s += g[u][y] * g[v][x] * float64(c.w[((o*9+y*3+x)*c.in+i)*16+j])
							}
						}
						out[(((u*6+v)*blocks+o)*c.in+i)*16+j] = float32(s)
					}
				}
			}
		}
	}
	return out
}

func (n *tokenNet) draft(size int) *[]float32 {
	if p, ok := n.spare.Get().(*[]float32); ok && cap(*p) >= size {
		*p = (*p)[:size]
		return p
	}
	v := make([]float32, size)
	return &v
}

// runWave считает слой полосами по четыре строки.
func (n *tokenNet) runWave(c *conv, x, out *grid) {
	const f = 4 // байт в числе
	in, wide, blocks := c.in, out.c, out.c/16
	tiles := (out.w + 3) / 4
	round := (tiles + 3) / 4 * 4 // ядро берёт по четыре квадрата
	line := (tiles*4 + 2) * in   // строка с нулями по краям
	back := tiles * 4 * wide
	n.crew.each((out.h+3)/4, 1, func(from, to int) {
		a, b, d := 6*line, 6*6*round*in, 6*6*round*wide
		all := n.draft(2*a + b + d + 6*back)
		defer n.spare.Put(all)
		edge, rows, points, sums, half := (*all)[:a], (*all)[a:2*a], (*all)[2*a:][:b], (*all)[2*a+b:][:d], (*all)[2*a+b+d:]
		clear(rows)
		for s := from; s < to; s++ {
			// шесть строк входа вниз
			src := x.v
			if at := s*4 - 1; at >= 0 && at+6 <= x.h {
				src = src[at*x.w*in:]
			} else {
				clear(edge)
				for y := range 6 {
					if y+at >= 0 && y+at < x.h {
						copy(edge[y*x.w*in:][:x.w*in], x.v[(y+at)*x.w*in:])
					}
				}
				src = edge
			}
			six(rows[in:], src, line, x.w*in, x.w*in)
			// и вправо
			for t := range tiles {
				for u := range 6 {
					six(points[(u*6*round+t)*in:], rows[u*line+t*4*in:], round*in, in, in)
				}
			}
			// умножение
			clear(sums)
			for o := range blocks { // сдвиг прибавляется сразу ко всем шестнадцати точкам
				for t := range round {
					copy(sums[((7*blocks+o)*round+t)*16:][:16], c.b[o*16:])
				}
			}
			for p := range 36 {
				for o := range blocks {
					w := c.wave[(p*blocks+o)*in*16:][:in*16]
					for t := 0; t < tiles; t += 4 {
						acc, v := sums[((p*blocks+o)*round+t)*16:][:64], points[(p*round+t)*in:][:4*in]
						kern(&acc[0], &v[0], &w[0], in, in*f, 1, 0)
					}
				}
			}
			// обратно вправо
			for t := range tiles {
				for o := range blocks {
					for u := range 6 {
						four(half[u*back+t*4*wide+o*16:], sums[((u*6*blocks+o)*round+t)*16:], wide, blocks*round*16, 16)
					}
				}
			}
			// и вниз
			dst := out.v[s*4*out.w*wide:]
			if left := out.h - s*4; left >= 4 {
				four(dst, half, out.w*wide, back, out.w*wide)
			} else {
				low := make([]float32, 4*out.w*wide)
				four(low, half, out.w*wide, back, out.w*wide)
				copy(dst, low[:left*out.w*wide])
			}
			if dst = dst[:min(4, out.h-s*4)*out.w*wide]; c.relu {
				if fastCPU {
					relu(&dst[0], len(dst))
				} else {
					for i, v := range dst {
						dst[i] = max(v, 0)
					}
				}
			}
		}
	})
}

// six складывает шесть строк src в шесть строк dst; to и from — расстояния между строками, n — чисел в строке.
func six(dst, src []float32, to, from, n int) {
	_, _ = dst[5*to+n-1], src[5*from+n-1]
	if fastCPU {
		waveIn(&dst[0], &src[0], to*int(unsafe.Sizeof(dst[0])), from*int(unsafe.Sizeof(dst[0])), n)
		return
	}
	for i := range n {
		a, b, c, d, e, f := src[i], src[from+i], src[2*from+i], src[3*from+i], src[4*from+i], src[5*from+i]
		p, q, r, s := e-4*c, d-4*b, e-c, 2*(d-b)
		dst[i], dst[to+i], dst[2*to+i], dst[3*to+i], dst[4*to+i], dst[5*to+i] = 4*a-5*c+e, p+q, p-q, r+s, r-s, 4*b-5*d+f
	}
}

// four — обратно: из шести строк четыре.
func four(dst, src []float32, to, from, n int) {
	_, _ = dst[3*to+n-1], src[5*from+n-1]
	if fastCPU {
		waveOut(&dst[0], &src[0], to*int(unsafe.Sizeof(dst[0])), from*int(unsafe.Sizeof(dst[0])), n)
		return
	}
	for i := range n {
		b, c, d, e := src[from+i], src[2*from+i], src[3*from+i], src[4*from+i]
		p, q, r, s := b+c, b-c, d+e, d-e
		dst[i], dst[to+i], dst[2*to+i], dst[3*to+i] = src[i]+p+r, q+2*s, p+4*r, q+8*s+src[5*from+i]
	}
}

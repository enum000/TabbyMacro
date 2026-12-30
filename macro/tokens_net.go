package main

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"sync"
)

// Нейросеть, которая находит токены. Обучена с нуля на записях из игры и считается прямо здесь,
// без посторонних библиотек: только свёртки и сложения.

// grid — числа по точкам: строка за строкой, у каждой точки c каналов подряд.
type grid struct {
	w, h, c int
	v       []float32
}

// conv — свёртка k×k с шагом st. Веса лежат пачками по 16 выходных каналов.
type conv struct {
	in, out, k, st int
	relu           bool
	w              []float32 // [out/16][k*k*in][16]
	b              []float32
	wave           []float32 // те же веса для короткого счёта: [36][out/16][in][16]
}

type tokenNet struct {
	layers  []conv
	classes int
	crew    *crew
	pool    []*grid   // чтобы не выделять память на каждый кадр
	spare   sync.Pool // черновики для короткого счёта
}

// loadNet читает файл весов: число слоёв, затем у каждого in, out, k, шаг, есть ли ReLU, веса и сдвиги (float16).
func loadNet(b []byte) (*tokenNet, error) {
	bad := errors.New("файл нейросети повреждён")
	next := func() int {
		if len(b) < 2 {
			return -1
		}
		v := int(binary.LittleEndian.Uint16(b))
		b = b[2:]
		return v
	}
	n := &tokenNet{classes: next(), crew: newCrew(eyeThreads())}
	count := next()
	if count != 13 {
		return nil, bad
	}
	for range count {
		c := conv{in: next(), out: next(), k: next(), st: next()}
		c.relu = next() == 1
		nw := c.in * c.k * c.k
		if c.in <= 0 || c.out <= 0 || c.k <= 0 || len(b) < 2*(c.out*nw+c.out) {
			return nil, bad
		}
		blocks := (c.out + 15) / 16
		c.w, c.b = make([]float32, blocks*nw*16), make([]float32, blocks*16)
		for o := range c.out {
			for i := range nw {
				c.w[(o/16*nw+i)*16+o%16] = half(uint16(next()))
			}
		}
		for o := range c.out {
			c.b[o] = half(uint16(next()))
		}
		if c.k == 3 && c.st == 1 && c.in%16 == 0 {
			c.wave = c.waves()
		}
		n.layers = append(n.layers, c)
	}
	return n, nil
}

// swapRow переводит строку снимка из порядка Windows (синий, зелёный, красный) в обычный.
func swapRow(to, from []uint32) {
	to = to[:len(from)]
	at := 0
	if n := len(from) / 8 * 8; fastCPU && n > 0 {
		swapFast(&to[0], &from[0], n)
		at = n
	}
	for i, p := range from[at:] {
		to[at+i] = p&0x0000FF00 | p>>16&0xFF | p&0xFF<<16 | 0xFF000000
	}
}

func half(h uint16) float32 {
	s, e, m := uint32(h>>15)<<31, uint32(h>>10)&31, uint32(h)&1023
	if e == 0 {
		f := float32(m) / (1 << 24)
		if s != 0 {
			f = -f
		}
		return f
	}
	return math.Float32frombits(s | (e+112)<<23 | m<<13)
}

// take берёт самую маленькую из свободных памятей, куда всё поместится: куски экрана каждый раз немного разные. Что в ней лежит, неизвестно.
func (n *tokenNet) take(w, h, c int) *grid {
	need, best := w*h*c, -1
	for i, g := range n.pool {
		if size := cap(g.v); size >= need && size <= 4*need && (best < 0 || size < cap(n.pool[best].v)) {
			best = i
		}
	}
	if best < 0 {
		return &grid{w, h, c, make([]float32, need, need+need/4)}
	}
	g := n.pool[best]
	n.pool = slices.Delete(n.pool, best, best+1)
	return &grid{w, h, c, g.v[:need]}
}

func (n *tokenNet) free(g *grid) {
	if len(n.pool) >= 12 { // самую старую отпускает
		n.pool = slices.Delete(n.pool, 0, 1)
	}
	n.pool = append(n.pool, g)
}

func (n *tokenNet) run(l int, x *grid) *grid {
	c := &n.layers[l]
	out := n.take((x.w+c.st-1)/c.st, (x.h+c.st-1)/c.st, (c.out+15)/16*16)
	if c.wave != nil {
		n.runWave(c, x, out)
		return out
	}
	p := c.k / 2
	src := x
	if p > 0 { // нули по краям
		src = n.take(x.w+2*p, x.h+2*p, x.c)
		row := src.w * x.c
		clear(src.v[:p*row])
		clear(src.v[(src.h-p)*row:])
		n.crew.each(x.h, 16, func(a, b int) {
			for y := a; y < b; y++ {
				to := src.v[(y+p)*row:][:row]
				clear(to[:p*x.c])
				copy(to[p*x.c:], x.v[y*x.w*x.c:(y+1)*x.w*x.c])
				clear(to[(p+x.w)*x.c:])
			}
		})
	}
	run, nw := c.k*c.in, c.k*c.k*c.in
	step, line := c.st*c.in, src.w*c.in
	least := float32(math.Inf(-1))
	if c.relu {
		least = 0
	}
	n.crew.each(out.h, 4, func(from, to int) {
		var acc [64]float32
		four := make([]float32, (c.k-1)*line+3*step+run) // последние точки строки, если их меньше четырёх
		for y := from; y < to; y++ {
			for o := 0; o < out.c; o += 16 {
				w, bias := c.w[o/16*nw*16:][:nw*16], c.b[o:o+16]
				for px := 0; px < out.w; px += 4 {
					for q := range 4 {
						copy(acc[q*16:], bias)
					}
					in := src.v[(y*c.st*src.w+px*c.st)*c.in:]
					cnt := min(4, out.w-px)
					if cnt < 4 {
						for ky := range c.k {
							copy(four[ky*line:][:(cnt-1)*step+run], in[ky*line:])
						}
						in = four
					}
					_ = in[(c.k-1)*line+3*step+run-1]
					kern(&acc[0], &in[0], &w[0], run, step*4, c.k, line*4)
					to := out.v[(y*out.w+px)*out.c+o:]
					if fastCPU && cnt == 4 {
						_ = to[3*out.c+15]
						put(&to[0], &acc[0], out.c*4, least)
						continue
					}
					for q := range cnt {
						d := to[q*out.c:][:16]
						for j, v := range acc[q*16:][:16] {
							d[j] = max(v, least)
						}
					}
				}
			}
		}
	})
	if p > 0 {
		n.free(src)
	}
	return out
}

func (n *tokenNet) add(a, b *grid) { // a += b, b больше не нужен
	n.crew.each(a.h, 8, func(from, to int) {
		w := a.w * a.c
		sum(a.v[from*w:to*w], b.v[from*w:to*w])
	})
	n.free(b)
}

func sum(p, q []float32) {
	if fastCPU && len(p)%8 == 0 && len(p) == len(q) && len(p) > 0 {
		plus(&p[0], &q[0], len(p))
		return
	}
	for i := range p {
		p[i] += q[i]
	}
}

// forward считает сеть. Стороны входа кратны 16. В ответе на каждый квадрат 8×8 точек: оценки классов, сдвиг центра и размер.
func (n *tokenNet) forward(x *grid) *grid {
	step := func(l int, x *grid) *grid { y := n.run(l, x); n.free(x); return y }
	a := n.run(0, x)
	a = step(1, a)
	n.add(a, n.run(2, a))
	a = step(3, a)
	n.add(a, step(5, n.run(4, a)))
	b := n.run(6, a)
	n.add(b, step(8, n.run(7, b)))
	u := step(9, b)
	n.crew.each(a.h, 8, func(from, to int) { // вдвое крупнее и прибавить
		for y := from; y < to; y++ {
			for x := range a.w {
				sum(a.v[(y*a.w+x)*a.c:][:a.c], u.v[(y/2*u.w+x/2)*u.c:][:a.c])
			}
		}
	})
	n.free(u)
	return step(12, step(11, step(10, a)))
}

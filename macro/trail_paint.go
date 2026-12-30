package main

import (
	"image"
	"math"
)

// Рисование линии. Она плоская и лежит на земле, а прямые на земле остаются прямыми и на экране, поэтому хватает
// обычных многоугольников: края у них ровные на любом расстоянии, а процессору это почти ничего не стоит.

type trailCanvas struct {
	pix  []byte // чужая память: картинка окна или, в проверках, обычная картинка
	size image.Point
	ui   image.Point // см. use
	bgr  bool        // порядок цветов у Windows обратный

	sum    []float32 // насколько каждая точка закрыта, накопительно вдоль строки
	lo, hi []int     // занятое в строке этим слоем
	from   []int     // и всеми слоями вместе
	to     []int
	top    int
	bottom int
	hide   [][]hidden // где меню игры

	f, sin, cos, high, back float64
	near                    float64 // ближе этого к камере не рисовать
}

type hidden struct{ a, b int } // от точки до точки в строке

type trailColor struct{ r, g, b, a float32 }

var (
	trailDark  = trailColor{46, 28, 4, .88}
	trailGreen = trailColor{46, 204, 96, .96}
	trailArrow = trailColor{255, 252, 236, 1}
)

func smooth(a, b, v float64) float64 {
	v = clamp((v-a)/(b-a), 0, 1)
	return v * v * (3 - 2*v)
}

// use говорит, куда рисовать. ui — размер этого же окна, каким он был бы при масштабе Windows 125 %: кнопки и меню игры
// растут вместе с масштабом, а covered знает их места только при таком.
func (c *trailCanvas) use(pix []byte, size, ui image.Point, bgr bool) {
	c.pix, c.bgr = pix, bgr
	if c.size == size && c.ui == ui {
		return
	}
	kx, ky := float64(ui.X)/float64(size.X), float64(ui.Y)/float64(size.Y)
	under := func(x, y int) bool { return covered(ui, float64(x)*kx, float64(y)*ky) }
	c.ui = ui
	c.size = size
	c.sum = make([]float32, (size.X+2)*size.Y)
	c.lo, c.hi, c.from, c.to = make([]int, size.Y), make([]int, size.Y), make([]int, size.Y), make([]int, size.Y)
	c.hide = make([][]hidden, size.Y)
	for y := range size.Y {
		c.lo[y], c.from[y] = size.X, size.X
		for x := 0; x < size.X; x++ {
			if !under(x, y) {
				continue
			}
			a := x
			for x < size.X && under(x, y) {
				x++
			}
			c.hide[y] = append(c.hide[y], hidden{a, x})
		}
	}
	c.top, c.bottom = size.Y, 0
}

// paint рисует линию и возвращает занятый ею прямоугольник. now — секунды, по ним бегут стрелки.
func (c *trailCanvas) paint(v trailView, now float64) image.Rectangle {
	for y := range c.size.Y { // прошлый кадр
		if c.from[y] < c.to[y] {
			clear(c.pix[(y*c.size.X+c.from[y])*4 : (y*c.size.X+c.to[y])*4])
		}
		c.from[y], c.to[y] = c.size.X, 0
	}
	if v.empty() {
		return image.Rectangle{}
	}
	c.f, c.sin, c.cos, c.high, c.back = lens{c.size, v.pitch}.place()
	c.near = 12
	run := math.Mod(now*trailRun, trailStep)
	c.strip(v.pts, trailWide+trailEdge)
	c.ring(v.ring, .42+trailEdge)
	c.fill(trailDark)
	c.strip(v.pts, trailWide)
	c.ring(v.ring, .42)
	c.fill(trailGreen)
	c.arrows(v.pts, run)
	c.fill(trailArrow)
	return c.finish()
}

// lit — насколько линия плотная так далеко от персонажа.
func lit(lead float64) float64 { return clamp((trailAhead-lead)/trailTail, 0, 1) }

// strip кладёт полосу: прямоугольник на каждый отрезок и круг на каждый поворот.
func (c *trailCanvas) strip(pts []spotXY, wide float64) {
	lead := 0.0
	for i := 1; i < len(pts) && lead < trailAhead; i++ {
		a, b := pts[i-1], pts[i]
		n := math.Hypot(b.x-a.x, b.y-a.y)
		if n < 1e-6 {
			continue
		}
		d := spotXY{(b.x - a.x) / n, (b.y - a.y) / n}
		solid := clamp(trailAhead-trailTail-lead, 0, n)
		if solid > 0 {
			c.bar(a, d, 0, solid, wide, 1)
		}
		for k := solid; k < n && lead+k < trailAhead; k += 2 { // тает ступеньками, на глаз их не видно
			c.bar(a, d, k, min(n, k+2), wide, lit(lead+k+1))
		}
		if i == 1 {
			c.circle(a, wide, 20, 1)
		}
		if lit(lead+n) == 1 {
			c.circle(b, wide, 20, 1)
		}
		lead += n
	}
}

func (c *trailCanvas) bar(a, d spotXY, from, to, wide, weight float64) {
	p := func(along, side float64) spotXY {
		return spotXY{a.x + d.x*along + d.y*side, a.y + d.y*along - d.x*side}
	}
	c.poly(weight, p(from, wide), p(to, wide), p(to, -wide), p(from, -wide))
}

// circle: с отрицательным weight вырезает круг из уже положенного.
func (c *trailCanvas) circle(o spotXY, r float64, n int, weight float64) {
	if weight == 0 || r <= 0 {
		return
	}
	var pts [64]spotXY
	for i := range n {
		sn, cs := math.Sincos(float64(i) / float64(n) * 2 * math.Pi)
		pts[i] = spotXY{o.x + r*cs, o.y + r*sn}
	}
	c.poly(weight, pts[:n]...)
}

func (c *trailCanvas) ring(q *trailRing, half float64) {
	if q == nil {
		return
	}
	w := lit(math.Hypot(q.x, q.y))
	c.circle(q.spotXY, q.r+half, 60, w)
	c.circle(q.spotXY, q.r-half, 60, -w)
}

// arrows бегут от персонажа вперёд с одной и той же скоростью. К земле они не привязаны, поэтому и дрожать им не от чего.
func (c *trailCanvas) arrows(pts []spotXY, run float64) {
	lead := 0.0
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		n := math.Hypot(b.x-a.x, b.y-a.y)
		if n < 1e-6 {
			continue
		}
		d := spotXY{(b.x - a.x) / n, (b.y - a.y) / n}
		k := math.Mod(run-lead, trailStep)
		if k < 0 {
			k += trailStep
		}
		for ; k < n; k += trailStep {
			big := min(1, k/1.4, (n-k)/1.4) // у поворота стрелка сжимается и вырастает за ним
			if big < .15 {
				continue
			}
			p := func(along, side float64) spotXY {
				along, side = k+along*big, side*big
				return spotXY{a.x + d.x*along + d.y*side, a.y + d.y*along - d.x*side}
			}
			const w, tip, thick = trailWide * .68, .75, .72
			c.poly(lit(lead+k), p(tip-w, w), p(tip, 0), p(tip-w, -w), p(tip-w-thick, -w), p(tip-thick, 0), p(tip-w-thick, w))
		}
		lead += n
	}
}

// poly добавляет многоугольник на земле к слою. Все кладутся с одним знаком: тогда там, где они
// налегают друг на друга, нет ни швов, ни двойной краски, ни дыр.
func (c *trailCanvas) poly(weight float64, pts ...spotXY) {
	if weight == 0 {
		return
	}
	var scr [68]spotXY
	n := 0
	deep := func(p spotXY) float64 { return (p.y+c.back)*c.cos + c.high*c.sin }
	add := func(p spotXY) {
		z := deep(p)
		scr[n] = spotXY{float64(c.size.X)/2 + c.f*p.x/z, float64(c.size.Y)/2 + c.f*(c.high*c.cos-(p.y+c.back)*c.sin)/z}
		n++
	}
	for i, p := range pts {
		q := pts[(i+1)%len(pts)]
		a, b := deep(p), deep(q)
		if a >= c.near {
			add(p)
		}
		if (a >= c.near) != (b >= c.near) && n < len(scr)-1 { // срезать то, что под самой камерой
			add(p.to(q, (c.near-a)/(b-a)))
		}
	}
	if n < 3 {
		return
	}
	area := 0.0
	for i := range n {
		j := (i + 1) % n
		area += scr[i].x*scr[j].y - scr[j].x*scr[i].y
	}
	if area < 0 {
		weight = -weight
	}
	for i := range n {
		c.edge(scr[i], scr[(i+1)%n], float32(weight))
	}
}

// edge записывает, какую часть каждой точки отрезает край. Считается точная площадь, поэтому края гладкие и не рябят.
func (c *trailCanvas) edge(p, q spotXY, weight float32) {
	if p.y == q.y {
		return
	}
	if p.y > q.y {
		p, q, weight = q, p, -weight
	}
	if q.y <= 0 || p.y >= float64(c.size.Y) {
		return
	}
	slope := (q.x - p.x) / (q.y - p.y)
	if p.y < 0 {
		p.x, p.y = p.x-p.y*slope, 0
	}
	most := float64(c.size.X)
	last := min(c.size.Y, int(math.Ceil(q.y)))
	x := p.x
	for y := int(p.y); y < last; y++ {
		dy := min(float64(y+1), q.y) - max(float64(y), p.y)
		if dy <= 0 {
			continue
		}
		next := x + slope*dy
		a, b := clamp(min(x, next), 0, most), clamp(max(x, next), 0, most)
		x = next
		d := weight * float32(dy)
		row := c.sum[y*(c.size.X+2):]
		i, j := int(a), int(math.Ceil(b))
		c.lo[y], c.hi[y] = min(c.lo[y], i), max(c.hi[y], j+1, i+2)
		if j <= i+1 {
			m := float32((a+b)/2 - float64(i))
			row[i] += d * (1 - m)
			row[i+1] += d * m
			continue
		}
		s := float32(1 / (b - a))
		a0 := float32(a - float64(i))
		am := .5 * s * (1 - a0) * (1 - a0)
		b0 := float32(b - float64(j) + 1)
		bm := .5 * s * b0 * b0
		row[i] += d * am
		if j == i+2 {
			row[i+1] += d * (1 - am - bm)
		} else {
			a1 := s * (1.5 - a0)
			row[i+1] += d * (a1 - am)
			for k := i + 2; k < j-1; k++ {
				row[k] += d * s
			}
			a2 := a1 + float32(j-i-3)*s
			row[j-1] += d * (1 - a2 - bm)
		}
		row[j] += d * bm
	}
	c.top, c.bottom = min(c.top, int(p.y)), max(c.bottom, last)
}

// fill закрашивает набранный слой одним цветом поверх прежних.
func (c *trailCanvas) fill(ink trailColor) {
	if c.bgr {
		ink.r, ink.b = ink.b, ink.r
	}
	full := [4]byte{byte(ink.r*ink.a + .5), byte(ink.g*ink.a + .5), byte(ink.b*ink.a + .5), byte(255*ink.a + .5)}
	for y := c.top; y < c.bottom; y++ {
		lo, hi := c.lo[y], min(c.hi[y], c.size.X)
		if lo >= hi {
			c.lo[y], c.hi[y] = c.size.X, 0
			continue
		}
		row := c.sum[y*(c.size.X+2) : (y+1)*(c.size.X+2)]
		pix := c.pix[y*c.size.X*4 : (y+1)*c.size.X*4]
		sum := float32(0)
		for x := lo; x < hi; x++ {
			sum += row[x]
			k := sum
			if k < 0 {
				k = -k
			}
			if k < .004 {
				continue
			}
			p := pix[x*4 : x*4+4 : x*4+4]
			a := min(k, 1) * ink.a
			left := 1 - a
			if k > .996 && (left < .001 || p[3] == 0) {
				p[0], p[1], p[2], p[3] = full[0], full[1], full[2], full[3]
				continue
			}
			p[0] = byte(ink.r*a + float32(p[0])*left + .5)
			p[1] = byte(ink.g*a + float32(p[1])*left + .5)
			p[2] = byte(ink.b*a + float32(p[2])*left + .5)
			p[3] = byte(255*a + float32(p[3])*left + .5)
		}
		clear(row[lo:min(c.hi[y]+1, len(row))])
		c.from[y], c.to[y] = min(c.from[y], lo), max(c.to[y], hi)
		c.lo[y], c.hi[y] = c.size.X, 0
	}
	c.top, c.bottom = c.size.Y, 0
}

// finish убирает линию с персонажа (он стоит на ней, а не под ней) и с меню игры.
func (c *trailCanvas) finish() image.Rectangle {
	eye := func(ahead, h float64) (x, y, z float64) {
		z = (ahead+c.back)*c.cos + (c.high-h)*c.sin
		return float64(c.size.X) / 2, float64(c.size.Y)/2 + c.f*((c.high-h)*c.cos-(ahead+c.back)*c.sin)/z, z
	}
	mx, foot, z := eye(0, 0)
	_, head, _ := eye(0, 5.5)
	body := 1.9 * c.f / z
	out := image.Rectangle{}
	for y := range c.size.Y {
		if c.from[y] >= c.to[y] {
			continue
		}
		pix := c.pix[y*c.size.X*4 : (y+1)*c.size.X*4]
		if fy := float64(y) + .5; fy > head-body-1 && fy < foot+body+1 {
			for x := max(c.from[y], int(mx-body)-1); x < min(c.to[y], int(mx+body)+2); x++ {
				p := pix[x*4 : x*4+4]
				if p[3] == 0 {
					continue
				}
				k := clamp(lineFar(float64(x)+.5, fy, mx, foot, mx, head)-body+.5, 0, 1)
				for i := range p {
					p[i] = byte(float64(p[i])*k + .5)
				}
			}
		}
		for _, r := range c.hide[y] {
			if a, b := max(r.a, c.from[y]), min(r.b, c.to[y]); a < b {
				clear(pix[a*4 : b*4])
			}
		}
		out = out.Union(image.Rect(c.from[y], y, c.to[y], y+1))
	}
	return out
}

// lineFar — сколько точек от (x, y) до отрезка.
func lineFar(x, y, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	k := clamp(((x-ax)*dx+(y-ay)*dy)/(dx*dx+dy*dy+1e-9), 0, 1)
	return math.Hypot(x-ax-k*dx, y-ay-k*dy)
}

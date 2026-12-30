package main

import (
	"image"
	"math"
)

// Проверка поворота камеры по самому полю: клетки и цветы вокруг персонажа до и после поворота те же,
// только повёрнуты. Макрос накладывает второй снимок на первый и смотрит, при каком повороте они сошлись.

const (
	turfR    = 22  // сколько студов вокруг персонажа сравнивать
	turfStep = 0.5 // через сколько студов брать точки
)

// turf — поле вокруг персонажа, как если смотреть на него ровно сверху.
type turf struct {
	eye lens
	img *image.RGBA
}

func (h *gatherer) ground() *turf {
	size, ok := h.e.g.Window()
	if !ok {
		return nil
	}
	img, err := h.e.g.Capture(image.Rectangle{Max: size})
	if err != nil {
		return nil
	}
	return &turf{h.lens(size), img}
}

// sample берёт цвет поля в точках вокруг персонажа, повёрнутых на turn градусов вправо и сдвинутых на (sx, sy).
func (t *turf) sample(turn, sx, sy float64) (out [][3]float64, ok []bool) {
	s, c := math.Sincos(turn * math.Pi / 180)
	for y := -turfR + 0.0; y <= turfR; y += turfStep {
		for x := -turfR + 0.0; x <= turfR; x += turfStep {
			d := math.Hypot(x, y)
			if d < 5 || d > turfR {
				continue
			}
			u, v := x+sx, y+sy
			px, py := t.eye.screen(u*c-v*s, v*c+u*s, 0)
			q := image.Pt(int(px), int(py))
			good := q.In(t.img.Bounds().Inset(3)) && !covered(t.eye.size, px, py)
			var p [3]float64
			if good {
				for _, d := range []image.Point{{}, {-2, 0}, {2, 0}, {0, -2}, {0, 2}} {
					i := t.img.PixOffset(q.X+d.X, q.Y+d.Y)
					for k := range p {
						p[k] += float64(t.img.Pix[i+k])
					}
				}
			}
			out, ok = append(out, p), append(ok, good)
		}
	}
	return
}

// alike — насколько похожи две выборки, от -1 до 1.
func alike(a, b [][3]float64, oa, ob []bool) float64 {
	sum, n := 0.0, 0
	for k := range 3 {
		var sa, sb, saa, sbb, sab, m float64
		for i := range a {
			if oa[i] && ob[i] {
				x, y := a[i][k], b[i][k]
				sa, sb, saa, sbb, sab, m = sa+x, sb+y, saa+x*x, sbb+y*y, sab+x*y, m+1
			}
		}
		if va, vb := saa-sa*sa/m, sbb-sb*sb/m; m > 500 && va > m*200 && vb > m*200 {
			sum, n = sum+(sab-sa*sb/m)/math.Sqrt(va*vb), n+1
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// turned — на сколько шагов вправо повернулась камера между снимками: -1, 0 или 1. sure — по полю это видно ясно.
func turned(a, b *turf) (n int, sure bool) {
	if a == nil || b == nil {
		return 0, false
	}
	pa, oa := a.sample(0, 0, 0)
	best, second := -1.0, -1.0
	for turn := -1; turn <= 1; turn++ {
		top := -1.0
		for _, s := range [][2]float64{{0, 0}, {1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {-1, -1}, {1, -1}, {-1, 1}} {
			pb, ob := b.sample(float64(turn)*camTurn, s[0], s[1])
			top = max(top, alike(pa, pb, oa, ob))
		}
		if top > best {
			best, second, n = top, best, turn
		} else {
			second = max(second, top)
		}
	}
	return n, best > .3 && best-second > .12
}

// tilted — под каким углом камера смотрит на снимке b, если на a угол известен. 0 — по полю не понять.
func tilted(a, b *turf) (pitch float64) {
	if a == nil || b == nil {
		return 0
	}
	pa, oa := a.sample(0, 0, 0)
	best := .35
	for p := a.eye.pitch - 25; p <= a.eye.pitch-2; p += .5 {
		pb, ob := (&turf{lens{b.eye.size, p}, b.img}).sample(0, 0, 0)
		if v := alike(pa, pb, oa, ob); v > best {
			best, pitch = v, p
		}
	}
	return pitch
}

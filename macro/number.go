package main

import (
	"image"
	"strconv"
	"strings"
)

// Число пыльцы в полоске рюкзака: «собрано/вместимость». Знаки белые на тёмном, поэтому
// каждый вырезается отдельно, приводится к одному размеру и сравнивается с образцами.

const glyphW, glyphH = 8, 12

type glyph struct {
	box  image.Rectangle
	grid [glyphW * glyphH]float64 // яркость 0..1
	wide float64                  // ширина к высоте
}

func glow(c rgb) float64 { return max(0, min(1, float64(c.min()-130)/115)) }

// glyphs — все белые знаки в полоске слева направо. from — с какой яркости точка считается знаком.
func glyphs(img *image.RGBA, r image.Rectangle, from int) []glyph {
	r = r.Intersect(img.Bounds())
	w, h := r.Dx(), r.Dy()
	if w < 20 || h < 8 {
		return nil
	}
	seen := make([]bool, w*h)
	on := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < w && y < h && !seen[y*w+x] && at(img, r.Min.X+x, r.Min.Y+y).min() >= from
	}
	var out []glyph
	for x := 0; x < w; x++ { // по столбцам, поэтому знаки сразу идут слева направо
		for y := 0; y < h; y++ {
			if !on(x, y) {
				continue
			}
			box := image.Rect(x, y, x+1, y+1)
			seen[y*w+x] = true
			for todo := []image.Point{{X: x, Y: y}}; len(todo) > 0; {
				p := todo[len(todo)-1]
				todo = todo[:len(todo)-1]
				box = box.Union(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
				for dy := -1; dy <= 1; dy++ {
					for dx := -1; dx <= 1; dx++ {
						if on(p.X+dx, p.Y+dy) {
							seen[(p.Y+dy)*w+p.X+dx] = true
							todo = append(todo, image.Pt(p.X+dx, p.Y+dy))
						}
					}
				}
			}
			// в мелком тексте соседние цифры слипаются, такой кусок делится поровну
			n := max(1, int(float64(box.Dx())/float64(box.Dy())/.68+.4))
			for i := 0; i < n; i++ {
				part := image.Rect(box.Min.X+box.Dx()*i/n, box.Min.Y, box.Min.X+box.Dx()*(i+1)/n, box.Max.Y)
				out = append(out, shape(img, part.Add(r.Min)))
			}
		}
	}
	return out
}

// shape сжимает знак до общей сетки, усредняя точки.
func shape(img *image.RGBA, b image.Rectangle) glyph {
	g := glyph{box: b, wide: float64(b.Dx()) / float64(b.Dy())}
	const sub = 4
	for i := range g.grid {
		sum := 0.0
		for k := 0; k < sub*sub; k++ {
			fx := (float64(i%glyphW) + (float64(k%sub)+.5)/sub) / glyphW
			fy := (float64(i/glyphW) + (float64(k/sub)+.5)/sub) / glyphH
			sum += glow(at(img, b.Min.X+int(fx*float64(b.Dx())), b.Min.Y+int(fy*float64(b.Dy()))))
		}
		g.grid[i] = sum / (sub * sub)
	}
	return g
}

type sample struct {
	char byte
	wide float64
	grid string // яркость каждой клетки буквами от a до z
}

func (g glyph) far(s sample) float64 {
	d := 0.0
	for i, v := range g.grid {
		q := v - float64(s.grid[i]-'a')/25
		d += q * q
	}
	q := (g.wide - s.wide) * 2
	return d/float64(len(g.grid)) + q*q
}

// readNumber читает «собрано/вместимость». Мелкие цифры лучше видны при другой яркости, поэтому попыток несколько.
func readNumber(img *image.RGBA, r image.Rectangle, with []sample) (have, room int64, ok bool) {
	for _, from := range []int{165, 200, 185, 145} {
		if have, room, ok = readAt(img, r, with, from); ok {
			return
		}
	}
	if resized.Load() { // на другом масштабе цифры мельче, и нужная яркость уже
		for _, from := range []int{155, 175, 192, 215} {
			if have, room, ok = readAt(img, r, with, from); ok {
				return
			}
		}
	}
	return
}

// readAt: если хоть один знак непонятен, лучше не читать ничего.
func readAt(img *image.RGBA, r image.Rectangle, with []sample, from int) (have, room int64, ok bool) {
	a, b, slash := strings.Cut(readText(img, r, with, from), "/")
	if !slash {
		return
	}
	have, e1 := strconv.ParseInt(a, 10, 64)
	room, e2 := strconv.ParseInt(b, 10, 64)
	return have, room, e1 == nil && e2 == nil && room >= 100 && have <= room*20 // на поле рюкзак бывает в разы больше, чем у улья
}

// readText — цифры и косая черта в начале строки, без запятых. Пусто, если хоть один знак непонятен.
func readText(img *image.RGBA, r image.Rectangle, with []sample, from int) string {
	all := glyphs(img, r, from)
	tall := 0
	for _, g := range all {
		if g.box.Dy() < r.Dy()*9/10 && g.box.Dy() > tall && g.box.Min.X < r.Min.X+r.Dx()/2 {
			tall = g.box.Dy()
		}
	}
	if tall < 7 {
		return ""
	}
	var text []byte
	right := r.Min.X
	for _, g := range all {
		if len(text) > 0 && g.box.Min.X-right > tall*7/10 { // дальше уже «(+723/sec)»
			break
		}
		if g.box.Dy()*10 < tall*6 { // запятая или соринка
			if g.box.Dy()*4 > tall {
				right = max(right, g.box.Max.X)
			}
			continue
		}
		best, next, char := 9.0, 9.0, byte(0)
		for _, s := range with {
			switch d := g.far(s); {
			case d < best:
				if s.char != char {
					next = best
				}
				best, char = d, s.char
			case s.char != char:
				next = min(next, d)
			}
		}
		if best > 0.2 || next < best*1.2 {
			return ""
		}
		text, right = append(text, char), g.box.Max.X
	}
	return string(text)
}

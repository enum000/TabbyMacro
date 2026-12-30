package main

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
)

// Шар у улья. Над ним висит «Blessing x38», а под этим серым цветом число: сколько пыльцы внутри.
// Цвет у числа всегда один и тот же, днём и ночью, поэтому его видно даже среди пчёл с белыми номерами.

var balloonInk = rgb{215, 222, 225}

// balloonBox — где искать число: персонаж стоит посередине экрана, а шар висит над ним.
func balloonBox(size image.Point) image.Rectangle {
	return image.Rect(size.X*30/100, size.Y*40/100, size.X*75/100, size.Y*75/100)
}

// balloonHigh — при такой высоте окна сняты образцы. Число висит в самом мире, поэтому в низком окне оно мельче.
const balloonHigh = 1351

// balloonSee читает число на шаре со снимка balloonBox. Если окно ниже или выше обычного, снимок сначала увеличивается.
func balloonSee(img *image.RGBA, size image.Point) (n int64, box image.Rectangle, ok bool) {
	mid := image.Pt(size.X/2, size.Y*56/100)
	if !resized.Load() && size.Y >= balloonHigh*9/10 && size.Y <= balloonHigh*11/10 {
		return readBalloon(img, mid)
	}
	b := img.Rect
	k := float64(balloonHigh) / float64(size.Y)
	big := image.NewRGBA(image.Rect(0, 0, int(float64(b.Dx())*k), int(float64(b.Dy())*k)))
	draw.CatmullRom.Scale(big, big.Rect, img, b, draw.Src, nil)
	to := mid.Sub(b.Min)
	n, r, ok := balloonNumber(big, image.Pt(int(float64(to.X)*k), int(float64(to.Y)*k)), 10, 6, 50)
	back := func(v int) int { return int(float64(v) / k) }
	return n, image.Rect(back(r.Min.X), back(r.Min.Y), back(r.Max.X), back(r.Max.Y)).Add(b.Min), ok
}

// readBalloon читает число на шаре. Шаров бывает видно несколько, наш ближе всех к middle.
func readBalloon(img *image.RGBA, middle image.Point) (n int64, box image.Rectangle, ok bool) {
	return balloonNumber(img, middle, 3, 3, 30)
}

// balloonNumber: точно цвета числа (с ошибкой до close) должна быть хотя бы каждая part-я точка знака.
func balloonNumber(img *image.RGBA, middle image.Point, close, part, comma int) (n int64, box image.Rectangle, ok bool) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	seen := make([]bool, w*h)
	is := func(x, y int) bool {
		if x < 0 || y < 0 || x >= w || y >= h || seen[y*w+x] {
			return false
		}
		p := img.Pix[y*img.Stride+x*4:]
		return abs(int(p[0])-balloonInk.r) <= 24 && abs(int(p[1])-balloonInk.g) <= 24 && abs(int(p[2])-balloonInk.b) <= 24
	}
	var signs []image.Rectangle
	var todo []image.Point
	for y := range h {
		for x := range w {
			if !is(x, y) {
				continue
			}
			sign, exact, all := image.Rect(x, y, x+1, y+1), 0, 0
			seen[y*w+x] = true
			for todo = append(todo[:0], image.Pt(x, y)); len(todo) > 0; {
				p := todo[len(todo)-1]
				todo = todo[:len(todo)-1]
				sign = sign.Union(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
				all++
				if q := img.Pix[p.Y*img.Stride+p.X*4:]; abs(int(q[0])-balloonInk.r) <= close && abs(int(q[1])-balloonInk.g) <= close && abs(int(q[2])-balloonInk.b) <= close {
					exact++
				}
				for dy := -1; dy <= 1; dy++ {
					for dx := -1; dx <= 1; dx++ {
						if is(p.X+dx, p.Y+dy) {
							seen[(p.Y+dy)*w+p.X+dx] = true
							todo = append(todo, image.Pt(p.X+dx, p.Y+dy))
						}
					}
				}
			}
			if d := sign.Dy(); d >= 9 && d <= 48 && sign.Dx() <= d && exact*part >= all && exact >= 8 { // запятые не нужны
				signs = append(signs, sign)
			}
		}
	}
	slices.SortFunc(signs, func(a, b image.Rectangle) int { return a.Min.X - b.Min.X })
	near := 0
	for len(signs) > 0 { // собираем знаки в строки
		line, rest := signs[:1:1], []image.Rectangle(nil)
		for _, s := range signs[1:] {
			last := line[len(line)-1]
			tall := last.Dy()
			if abs(s.Min.Y-last.Min.Y) <= 1+tall/8 && abs(s.Max.Y-last.Max.Y) <= 1+tall/8 && s.Min.X-last.Max.X <= tall && s.Min.X >= last.Max.X-1 {
				line = append(line, s)
			} else {
				rest = append(rest, s)
			}
		}
		signs = rest
		text, all := "", image.Rectangle{}
		for _, s := range line {
			c := nameSign(tint(img, s.Add(b.Min)), glyphSamples())
			if c < '0' || c > '9' {
				text = ""
				break
			}
			text, all = text+string(c), all.Union(s)
		}
		v, err := strconv.ParseInt(text, 10, 64)
		if err != nil || !inThrees(line, comma) || comma > 30 && len(line) < 4 { // на пересчитанном снимке одиночные цифры — это номера пчёл
			continue
		}
		all = all.Add(b.Min)
		d := abs((all.Min.X+all.Max.X)/2-middle.X) + abs((all.Min.Y+all.Max.Y)/2-middle.Y)
		if !ok || d < near {
			n, box, ok, near = v, all, true, d
		}
	}
	return
}

// inThrees: запятые стоят через каждые три цифры с конца. Если нет, часть числа чем-то закрыта. part — какой просвет считать запятой, в процентах высоты цифр.
func inThrees(line []image.Rectangle, part int) bool {
	for i := 1; i < len(line); i++ {
		comma := line[i].Min.X-line[i-1].Max.X >= line[i].Dy()*part/100
		if comma != ((len(line)-i)%3 == 0) {
			return false
		}
	}
	return true
}

// tint вырезает знак и превращает серый цвет числа в белый на чёрном, как в полоске рюкзака.
func tint(img *image.RGBA, r image.Rectangle) glyph {
	out := image.NewRGBA(r)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := at(img, x, y)
			far := max(abs(c.r-balloonInk.r), abs(c.g-balloonInk.g), abs(c.b-balloonInk.b))
			v := uint8(max(0, 245-far*2))
			out.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	return shape(out, r)
}

// nameSign — какой это знак; 0, если непонятно.
func nameSign(g glyph, with []sample) byte {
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
		return 0
	}
	return char
}

// hiveHint — что написано у улья: синяя «Make Honey» или красная «Stop Making Honey», пока пчёлы сдают.
type hiveHint int

const (
	noHint hiveHint = iota
	canSell
	isSelling
)

func hintKind(img *image.RGBA) hiveHint {
	if hasHint(img) {
		if isTrade(img) {
			return noHint
		}
		return canSell
	}
	b := img.Bounds()
	rows := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		red, n := 0, 0
		for x := b.Min.X; x < b.Max.X; x += 2 {
			c := at(img, x, y)
			n++
			if c.r >= 150 && c.r-c.g >= 80 && c.r-c.b >= 80 {
				red++
			}
		}
		if red*10 >= n*6 {
			rows++
		}
	}
	if rows >= 14 && hintBar(img) {
		return isSelling
	}
	return noHint
}

func (e *Engine) hint() hiveHint {
	size, ok := e.g.Window()
	if !ok {
		return noHint
	}
	img, err := e.glimpse(hintArea(size))
	if err != nil {
		return noHint
	}
	return hintKind(img)
}

// balloonLeft — сколько пыльцы в шаре у улья.
func (e *Engine) balloonLeft() (int64, bool) {
	size, ok := e.g.Window()
	if !ok || size.X < 400 || size.Y < 300 {
		return 0, false
	}
	img, err := e.g.Capture(balloonBox(size))
	if err != nil {
		return 0, false
	}
	n, _, ok := balloonSee(img, size)
	return n, ok
}

// big пишет большое число коротко: 13,6 млрд.
func big(n int64) string {
	for _, u := range []struct {
		v    int64
		name string
	}{{1e12, " трлн"}, {1e9, " млрд"}, {1e6, " млн"}, {1e3, " тыс"}} {
		if n >= u.v {
			return strings.Replace(strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/float64(u.v)), ".0"), ".", ",", 1) + u.name
		}
	}
	return strconv.FormatInt(n, 10)
}

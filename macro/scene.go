package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"time"
)

var dialogGray = hexRGB(0x393b3d) // так Roblox рисует свои окна, например о потере связи

// scene — что на экране, когда ресет не сработал. Игра могла потерять связь, могла пересадить на другой сервер, где улей ещё не
// занят, а записи о сбоях раньше этого не различали.
func (e *Engine) scene() string {
	size, ok := e.g.Window()
	if !ok {
		return "После ресета: окна игры нет"
	}
	c := size.Div(2)
	area := image.Rect(c.X-size.X/5, c.Y-size.Y/5, c.X+size.X/5, c.Y+size.Y/5)
	a, errA := e.g.Capture(area)
	if e.sleep(700*time.Millisecond) != nil {
		return ""
	}
	b, errB := e.g.Capture(area)
	if errA != nil || errB != nil {
		return "После ресета: экран не снимается"
	}
	n, moved, gray := 0, 0, 0
	for y := area.Min.Y; y < area.Max.Y; y += 6 {
		for x := area.Min.X; x < area.Max.X; x += 6 {
			p, q := at(a, x, y), at(b, x, y)
			n++
			if !sameColor(p, q, 6) {
				moved++
			}
			if sameColor(q, dialogGray, 8) {
				gray++
			}
		}
	}
	bag := "нет"
	if _, ok := e.look(); ok {
		bag = "есть"
	}
	return fmt.Sprintf("После ресета: движется %d%%, серого окна %d%%, рюкзак %s", moved*100/max(1, n), gray*100/max(1, n), bag)
}

// terrain — какого цвета земля слева, справа, позади и впереди от персонажа. По этому видно, где оборвалась дорога домой. Смотрит
// на последний снимок чёрного ящика: нового не делает, чтобы не задерживать ходьбу.
func (e *Engine) terrain() string {
	out := "земля"
	e.box.mu.Lock()
	var shot boxShot
	if n := len(e.box.shots); n > 0 {
		shot = e.box.shots[n-1]
	}
	e.box.mu.Unlock()
	pic, err := jpeg.Decode(bytes.NewReader(shot.jpg))
	if err != nil {
		return out
	}
	size := pic.Bounds().Size()
	r := max(size.Y/40, 1)
	for _, p := range []image.Point{{size.X/2 - size.Y/5, size.Y / 2}, {size.X/2 + size.Y/5, size.Y / 2}, {size.X / 2, size.Y * 7 / 10}, {size.X / 2, size.Y * 3 / 10}} {
		var sum [3]uint32
		n := uint32(0)
		for y := p.Y - r; y < p.Y+r; y++ {
			for x := p.X - r; x < p.X+r; x++ {
				R, G, B, _ := pic.At(x, y).RGBA()
				sum[0], sum[1], sum[2], n = sum[0]+R>>8, sum[1]+G>>8, sum[2]+B>>8, n+1
			}
		}
		out += fmt.Sprintf(" %02x%02x%02x", sum[0]/n, sum[1]/n, sum[2]/n)
	}
	return out + bluePanel(pic)
}

// bluePanel — где на снимке синее цвета окон игры, в процентах экрана. Одно и то же место в нескольких записях подряд значит, что
// экран закрывает окно, а не что макрос заблудился.
func bluePanel(pic image.Image) string {
	b := pic.Bounds()
	var xs, ys [20]int
	n, all := 0, 0
	for j := range ys {
		for i := range xs {
			R, G, B, _ := pic.At(b.Min.X+(2*i+1)*b.Dx()/40, b.Min.Y+(2*j+1)*b.Dy()/40).RGBA()
			r, g, bl := int(R>>8), int(G>>8), int(B>>8)
			all++
			if r < 70 && g > 75 && g < 150 && bl > 150 && bl > g*3/2 {
				xs[i], ys[j], n = xs[i]+1, ys[j]+1, n+1
			}
		}
	}
	if n*50 < all {
		return ""
	}
	span := func(v [20]int) (int, int) { // крайние ряды, где такого цвета хотя бы две точки
		from, to := -1, 0
		for i, c := range v {
			if c >= 2 {
				if from < 0 {
					from = i
				}
				to = i + 1
			}
		}
		return max(from, 0) * 5, to * 5
	}
	x0, x1 := span(xs)
	y0, y1 := span(ys)
	return fmt.Sprintf(", синее %d%%, %d-%d на %d-%d", n*100/all, x0, x1, y0, y1)
}

// faded — что видно, когда пыльца на поле перестала расти. Погибший персонаж стоит у улья с пустым рюкзаком, а сошедший с поля
// стоит за его краем, и рюкзак там вмещает меньше. Раньше запись их не различала.
func (e *Engine) faded(field string, worked bool, gained, roomy int64, stay time.Duration) string {
	where := "место неизвестно"
	if at, _, _, ok := e.here.now(); ok {
		if area, ok := theMap().field(field); ok {
			d := at.sub(area.mid())
			where = fmt.Sprintf("от середины %.0f и %.0f", d.x, d.y)
			if !area.has(at) {
				where += ", за краем"
			}
		}
	}
	return fmt.Sprintf("Пыльца не растёт: было %d, стало %d, вмещает %d из %d, росла %v, на поле %.0f с, %s, подсказка улья %v, %s",
		gained, e.have, e.fits, roomy, worked, stay.Seconds(), where, e.hiveHint() != noHint, e.terrain())
}

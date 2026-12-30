package main

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"time"
)

// Окошко «Токены»: весь экран игры и рамки вокруг токенов, которые макрос видит прямо сейчас.
// Показывает тот самый снимок, на который смотрела нейросеть, поэтому рамки не отстают от картинки.

const (
	tviewHead = 34.0
	tviewFoot = 26.0
	tviewMin  = 260.0
	tviewMax  = 1100.0
	tviewStep = 80.0
	tviewGrip = 22.0 // уголок, за который тянут
)

type tokenView struct {
	size  image.Point
	shot  *image.RGBA
	list  []token
	part  image.Rectangle // где искала нейросеть, пусто — везде
	level func(kind int) int
	ranks []int  // место каждого вида в списке
	note  string // почему смотреть не на что
}

// peek отдаёт последний снимок нейросети с её находками; made — когда он сделан.
func (y *tokenEye) peek() (img *image.RGBA, list []token, made time.Time) {
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.shot, y.last, y.lastAt
}

const tviewOften = 80 * time.Millisecond // чаще перерисовывать незачем, глаз не заметит

// tviewRest — сколько ждать до следующего взгляда, когда макрос стоит. Нет токенов, значит, персонаж, скорее всего, не на поле.
func tviewRest(list []token, shot, think time.Duration) time.Duration {
	if len(list) == 0 {
		return 1500 * time.Millisecond
	}
	return max(150*time.Millisecond, lookRest(shot, think))
}

// looked — какую часть снимка смотрела нейросеть.
func (y *tokenEye) looked() image.Rectangle {
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.part
}

// tviewSize — размер окошка шириной w без тени.
func tviewSize(v tokenView, w float64) (float64, float64) {
	if v.size.X == 0 {
		return w, tviewHead + 34
	}
	return w, tviewHead + (w-2*eyesPad)*float64(v.size.Y)/float64(v.size.X) + tviewFoot
}

// tviewSpots — кнопки окошка: меньше, больше, закрыть и уголок.
func tviewSpots(w, h float64) map[string]box {
	return map[string]box{"less": {w - 92, 4, 26, 26}, "more": {w - 62, 4, 26, 26}, "close": {w - 32, 4, 26, 26}, "grip": {w - tviewGrip, h - tviewGrip, tviewGrip, tviewGrip}}
}

func tviewHit(w, h, x, y float64) string {
	for id, b := range tviewSpots(w, h) {
		if b.has(x, y) {
			return id
		}
	}
	return ""
}

// Цвет рамки показывает, собирает ли макрос такой токен.
var levelColor = [4]color.RGBA{tokNever: idleColor, tokNear: {126, 178, 255, 255}, tokTake: foundColor}

func shortToken(kind int) string {
	return strings.SplitN(tokenKinds[kind].Name, ":", 2)[0]
}

// counted — «Token Link, Мёд ×3», важные первыми.
func (v tokenView) counted() string {
	n := map[int]int{}
	var kinds []int
	for _, t := range v.list {
		if n[t.kind]++; n[t.kind] == 1 {
			kinds = append(kinds, t.kind)
		}
	}
	slices.SortFunc(kinds, func(a, b int) int { return v.ranks[a] - v.ranks[b] })
	var out []string
	for _, k := range kinds {
		s := shortToken(k)
		if n[k] > 1 {
			s += fmt.Sprintf(" ×%d", n[k])
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return "Токенов сейчас не видно"
	}
	return strings.Join(out, ", ")
}

// tviewBack — всё, что в окошке не меняется: тень, подложка и кнопки. Рисуется один раз, ведь картинка меняется много раз в секунду.
type tviewBack struct {
	w, h, scale float64
	hover       string
	en          bool
	img         *image.RGBA
}

func (p *painter) tokensBack(w, h float64, hover string) *image.RGBA {
	k := p.scale
	if b := p.back; b != nil && b.w == w && b.h == h && b.scale == k && b.hover == hover && b.en == english.Load() {
		return b.img
	}
	c := canvas{image.NewRGBA(image.Rect(0, 0, int((w+2*shadow)*k+1), int((h+2*shadow)*k+1))), k, 1}
	for i := range 6 {
		g := shadow - 2 - float64(i)*2
		c.round(box{shadow - g, shadow - g + 3, w + 2*g, h + 2*g - 3}, 16+g, color.RGBA{0, 0, 0, 16})
	}
	c.round(box{shadow - 1.5, shadow - 1.5, w + 3, h + 3}, 17.5, color.RGBA{255, 255, 255, 34})
	c.round(box{shadow, shadow, w, h}, 16, body)
	c.text(p.label, tr("Токены"), shadow+eyesPad, shadow+22, ink)

	for id, b := range tviewSpots(w, h) {
		b.x, b.y = b.x+shadow, b.y+shadow
		mx, my, col := b.x+b.w/2, b.y+b.h/2, dim
		if hover == id {
			col = ink
			if id != "grip" {
				c.round(b, 13, button)
			}
		}
		switch id {
		case "close":
			c.line(mx-4.5, my-4.5, mx+4.5, my+4.5, 1.7, col)
			c.line(mx-4.5, my+4.5, mx+4.5, my-4.5, 1.7, col)
		case "more":
			c.line(mx, my-5.5, mx, my+5.5, 1.7, col)
			fallthrough
		case "less":
			c.line(mx-5.5, my, mx+5.5, my, 1.7, col)
		case "grip":
			for _, d := range []float64{5, 9.5} {
				c.line(mx+4-d, my+4, mx+4, my+4-d, 1.5, col)
			}
		}
	}
	p.back = &tviewBack{w, h, k, hover, english.Load(), c.img}
	return c.img
}

// tviewShot — сколько точек занимает картинка в окошке шириной w.
func tviewShot(size image.Point, w, scale float64) image.Point {
	left, top := shadow+eyesPad, shadow+tviewHead
	wide, high := w-2*eyesPad, (w-2*eyesPad)*float64(size.Y)/float64(size.X)
	return image.Pt(int((left+wide)*scale)-int(left*scale), max(1, int((top+high)*scale)-int(top*scale)))
}

func (p *painter) paintTokens(v tokenView, w float64, hover string) *image.RGBA {
	w, h := tviewSize(v, w)
	back := p.tokensBack(w, h, hover)
	c := canvas{&image.RGBA{Pix: slices.Clone(back.Pix), Stride: back.Stride, Rect: back.Rect}, p.scale, 1}
	left, top := shadow+eyesPad, shadow+tviewHead
	if v.shot == nil {
		c.text(p.sub, tr(upper(v.note)), left, top+14, dim)
		return c.img
	}
	screen := box{left, top, w - 2*eyesPad, (w - 2*eyesPad) * float64(v.size.Y) / float64(v.size.X)}
	c.picture(v.shot, screen)
	s := screen.w / float64(v.size.X)
	if !v.part.Empty() { // остальное темнее: туда макрос не пойдёт и токены там не ищет
		at := func(x, y int) image.Point {
			return image.Pt(int((left+float64(x)*s)*c.scale), int((top+float64(y)*s)*c.scale))
		}
		c.shade(image.Rectangle{Min: at(0, 0), Max: at(v.size.X, v.size.Y)}, image.Rectangle{Min: at(v.part.Min.X, v.part.Min.Y), Max: at(v.part.Max.X, v.part.Max.Y)})
	}
	list := slices.Clone(v.list)
	slices.SortStableFunc(list, func(a, b token) int { return v.ranks[a.kind] - v.ranks[b.kind] })
	var names []box
	for _, t := range list {
		col := levelColor[v.level(t.kind)]
		b := box{left + float64(t.at.Min.X)*s, top + float64(t.at.Min.Y)*s, float64(t.at.Dx()) * s, float64(t.at.Dy()) * s}
		c.frame(b, 2, col)
		if w < 340 { // на маленьком подписи закрыли бы всё поле, виды перечислены внизу
			continue
		}
		text := tr(shortToken(t.kind))
		q := box{b.x - 1, b.y - 17, p.width(p.sub, text) + 8, 16}
		q.x = clamp(q.x, left, max(left, left+screen.w-q.w))
		if q.y < top {
			q.y = b.y + b.h + 1
		}
		if slices.ContainsFunc(names, func(o box) bool { return q.x < o.x+o.w && o.x < q.x+q.w && q.y < o.y+o.h && o.y < q.y+q.h }) {
			continue // подписи не должны лежать друг на друге, важная уже подписана
		}
		names = append(names, q)
		c.round(q, 4, col)
		c.text(p.sub, text, q.x+4, q.y+12.5, dark)
	}
	line := tr(v.counted())
	for limit := w - 2*eyesPad - tviewGrip; p.width(p.sub, line) > limit; {
		r := []rune(strings.TrimSuffix(line, "…"))
		line = strings.TrimRight(string(r[:len(r)-1]), " ,") + "…"
	}
	c.text(p.sub, line, left, top+screen.h+18, dim)
	return c.img
}

// shade затемняет всё внутри r, кроме but.
func (c canvas) shade(r, but image.Rectangle) {
	r = r.Intersect(c.img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := c.img.Pix[c.img.PixOffset(0, y):]
		for x := r.Min.X; x < r.Max.X; x++ {
			if y >= but.Min.Y && y < but.Max.Y && x == but.Min.X {
				x = max(x, but.Max.X-1)
				continue
			}
			p := row[x*4 : x*4+3]
			p[0], p[1], p[2] = p[0]/2, p[1]/2, p[2]/2
		}
	}
}

// coin — кнопка окошка «Токены» на острове: монетка с чёрточками, как у Token Link.
func (p *painter) coin(c canvas, x, y float64, col color.RGBA) {
	c.round(box{x - 9.5, y - 9.5, 19, 19}, 9.5, col)
	c.round(box{x - 7.7, y - 7.7, 15.4, 15.4}, 7.7, body)
	for _, d := range []float64{-3.4, 0, 3.4} {
		c.line(x-5, y+d*1.2, x-1.8, y+d*.5, 1.5, col)
		c.line(x+5, y+d*1.2, x+1.8, y+d*.5, 1.5, col)
	}
}

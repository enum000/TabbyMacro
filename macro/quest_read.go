package main

import (
	_ "embed"
	"image"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Чтение журнала квестов со снимка. Natro ищет в нём готовые картинки слов и потому знает только те квесты, которые
// авторы вырезали, и только в одном размере интерфейса. Здесь текст читается по буквам: шрифт игры почти тот же, что Overpass
// (OFL, см. web/font-license.txt), поэтому буквы рисуются сразу нужного размера и накладываются на строку.

//go:embed font/quest.ttf
var questTTF []byte

var questFont = sync.OnceValue(func() *opentype.Font {
	f, err := opentype.Parse(questTTF)
	if err != nil {
		panic(err)
	}
	return f
})

const (
	questTaskSize  = 14.4 // кегль заданий в точках при интерфейсе как у Natro
	questTitleSize = 23.0 // и коротких названий: чем название длиннее, тем сильнее игра его ужимает
	questChars     = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.,:;!?'\"()/%+-&"
)

// letter — буква, нарисованная в клетке своей ширины. phase — сдвиг на полточки.
type letter struct {
	char byte
	w    int
	adv  float64
	v    []float32
}

type letters struct {
	size      float64
	up, down  int // сколько точек над строкой и под ней
	all       [2][]letter
	spaceWide float64
}

var letterCache sync.Map // кегль в сотых → *letters

func lettersOf(size float64) *letters {
	key := int(size*20 + .5)
	if l, ok := letterCache.Load(key); ok {
		return l.(*letters)
	}
	size = float64(key) / 20
	face, err := opentype.NewFace(questFont(), &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		panic(err)
	}
	defer face.Close()
	l := &letters{size: size, up: int(math.Ceil(size * .8)), down: int(math.Ceil(size * .26))}
	h := l.up + l.down
	sp, _ := face.GlyphAdvance(' ')
	l.spaceWide = float64(sp) / 64
	for phase := range l.all {
		for i := range len(questChars) {
			c := questChars[i]
			dot := fixed.Point26_6{X: fixed.Int26_6(phase * 32), Y: fixed.I(l.up)}
			dr, mask, at, adv, ok := face.Glyph(dot, rune(c))
			if !ok {
				continue
			}
			g := letter{char: c, adv: float64(adv) / 64}
			g.w = int(math.Ceil(g.adv + float64(phase)/2))
			g.v = make([]float32, g.w*h)
			for y := max(0, dr.Min.Y); y < min(h, dr.Max.Y); y++ {
				for x := max(0, dr.Min.X); x < min(g.w, dr.Max.X); x++ {
					_, _, _, a := mask.At(at.X+x-dr.Min.X, at.Y+y-dr.Min.Y).RGBA()
					g.v[y*g.w+x] = float32(a) / 0xffff
				}
			}
			l.all[phase] = append(l.all[phase], g)
		}
	}
	letterCache.Store(key, l)
	return l
}

// questInk — сколько в каждой точке чернил. Буквы заданий тёмные на красном и зелёном, названия бывают и белые с обводкой.
func questInk(img *image.RGBA, r image.Rectangle, white bool) *inkMap {
	r = r.Intersect(img.Bounds())
	p := &inkMap{w: r.Dx(), h: r.Dy(), v: make([]float32, r.Dx()*r.Dy())}
	for y := range p.h {
		for x := range p.w {
			c := at(img, r.Min.X+x, r.Min.Y+y)
			v := float32(205-c.max()) / 150
			if white {
				v = float32(c.min()-95) / 145
			}
			p.v[y*p.w+x] = max(0, min(1, v))
		}
	}
	return p
}

// lines режет надпись на строки: верх и низ каждой.
func (p *inkMap) lines(size float64) (out [][2]int) {
	from := -1
	for y := 0; y <= p.h; y++ {
		sum := float32(0)
		if y < p.h {
			for x := range p.w {
				sum += p.v[y*p.w+x]
			}
		}
		switch {
		case sum > .9 && from < 0:
			from = y
		case sum <= .9 && from >= 0:
			if float64(y-from) > size*.4 {
				out = append(out, [2]int{from, y})
			}
			from = -1
		}
	}
	return
}

// readLine читает строку: ищет буквы, которые вместе лучше всего закрывают чернила. base — где низ букв.
// Возвращает текст и сколько чернил осталось не объяснено, на одну точку чернил.
// Хуже most не нужно: такой вариант бросается на полпути.
func (p *inkMap) readLine(base int, l *letters, most float64) (string, float64) {
	h, top := l.up+l.down, base-l.up
	get := func(x, y int) float32 {
		if y += top; x < 0 || y < 0 || x >= p.w || y >= p.h {
			return 0
		}
		return p.v[y*p.w+x]
	}
	x0, x1, total := p.w, 0, float32(0)
	blank := make([]float32, p.w+1) // во что обходится пропустить столбец
	for x := range p.w {
		for y := range h {
			v := get(x, y)
			blank[x+1] += v * v
			total += v
		}
		if blank[x+1] > .3 {
			x0, x1 = min(x0, x), max(x1, x+1)
		}
		blank[x+1] += blank[x]
	}
	if x1 <= x0 || total < 4 {
		return "", 1
	}
	x0, x1 = max(0, x0-2), x1+1
	type state struct {
		cost float32
		from int
		char byte
	}
	// шаги по полточки
	n := (x1-x0)*2 + 1
	best := make([]state, n+1)
	for i := range best {
		best[i].cost = math.MaxFloat32
	}
	best[0] = state{}
	limit := float32(min(most, 100)) * total
	const letterPrice = .25 // чтобы одна буква не складывалась из нескольких
	sum := func(a, b int) float32 { return blank[clamp(b, 0, p.w)] - blank[clamp(a, 0, p.w)] }
	for i := 0; i < n; i++ {
		s := best[i]
		if s.cost > limit {
			continue
		}
		// пустые полточки
		x := x0 + i/2
		c := s.cost
		if i%2 == 1 {
			c += sum(x, x+1)
		}
		if c < best[i+1].cost {
			best[i+1] = state{c, i, 0}
		}
		if sum(x, x+3) < .25 { // здесь букве начаться не с чего
			continue
		}
		for k := range l.all[i%2] {
			g := &l.all[i%2][k]
			end := i + int(g.adv*2+.5)
			if end > n+3 {
				continue
			}
			lim := best[min(end, n)].cost - s.cost - letterPrice
			if lim <= 0 {
				continue
			}
			var d float32
			for gx := 0; gx < g.w && d < lim; gx++ {
				for y := range h {
					q := get(x+gx, y) - g.v[y*g.w+gx]
					d += q * q
				}
			}
			if d < lim {
				c := s.cost + d + letterPrice
				for _, slack := range []int{0, -1, 1} { // буквы стоят не ровно по ширине
					to := min(end+slack, n)
					cc := c + float32(abs(slack))*.1
					if to > i && cc < best[to].cost {
						best[to] = state{cc, i, g.char}
					}
				}
			}
		}
	}
	if best[n].cost > limit {
		return "", math.MaxFloat64
	}
	type put struct {
		at, end int
		c       byte
	}
	var puts []put
	for i := n; i > 0; i = best[i].from {
		if best[i].char != 0 {
			puts = append(puts, put{best[i].from, i, best[i].char})
		}
	}
	slices.Reverse(puts)
	var out strings.Builder
	last := -1
	for _, q := range puts {
		if last >= 0 && float64(q.at-last)/2 > l.spaceWide*.55 {
			out.WriteByte(' ')
		}
		out.WriteByte(q.c)
		last = q.end
	}
	return out.String(), float64(best[n].cost) / float64(total)
}

// Журнал перечитывается после каждого поля, а меняются в нём только числа. Поэтому прочитанные строки запоминаются.
type lineRead struct {
	text string
	cost float64
}

var (
	lineCache sync.Map
	lineCount atomic.Int64
)

type lineKey struct {
	sum  uint64
	size int
}

func (p *inkMap) key(ln [2]int, size float64) lineKey {
	sum := uint64(14695981039346656037)
	for _, v := range p.v[ln[0]*p.w : ln[1]*p.w] {
		sum = (sum ^ uint64(v*63)) * 1099511628211
	}
	return lineKey{sum, int(size*100)<<8 | ln[1] - ln[0]}
}

// questText читает надпись в одну или две строки. size — ожидаемый кегль, spread — на сколько он может отличаться в меньшую сторону.
func questText(img *image.RGBA, r image.Rectangle, white bool, size, spread float64) (string, float64) {
	p := questInk(img, r, white)
	var parts []string
	worst := 0.0
	for _, ln := range p.lines(size) {
		key := p.key(ln, size)
		if v, ok := lineCache.Load(key); ok {
			was := v.(lineRead)
			parts, worst = append(parts, was.text), max(worst, was.cost)
			continue
		}
		text, cost := "", math.MaxFloat64
		try := func(s float64) {
			l := lettersOf(s)
			for base := ln[1] - l.down; base <= ln[1]+1; base++ {
				if tall := float64(base - ln[0]); tall < s*.66 || tall > s*.8 { // каждая строка начинается с высокой буквы или цифры
					continue
				}
				if t, c := p.readLine(base, l, cost); c < cost {
					text, cost = t, c
				}
			}
		}
		for s := size; s >= size*(1-spread); s *= .96 {
			try(s)
		}
		if text == "" {
			continue
		}
		if lineCount.Add(1)%2000 == 0 {
			lineCache.Clear()
		}
		lineCache.Store(key, lineRead{text, cost})
		parts, worst = append(parts, text), max(worst, cost)
	}
	return strings.Join(parts, " "), worst
}

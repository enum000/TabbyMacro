package main

import (
	"image"
	"math"
	"slices"
	"sync/atomic"
	"time"
)

// Зелёные круги на земле: туда вот-вот упадёт звезда Star Shower (маленький круг) или кокос (большой).
// Кто стоит в круге в этот момент, тот их поймал. Круг лежит на земле, поэтому ищем его на поле, а не на экране:
// если посмотреть на поле ровно сверху, он всегда круглый и всегда одного размера.

type ring struct {
	right, ahead float64 // середина, в студах от персонажа, как видит камера
	r            float64
	kind         int
	sure         float64
}

// Круги стоят в tokenKinds после всего, что знает нейросеть.
var (
	kindStar = slices.IndexFunc(tokenKinds, func(k tokenKind) bool { return k.ID == "starshower" })
	kindNut  = kindStar + 1
)

const (
	starRing = 3.8 // радиусы в студах, измерены по записи
	nutRing  = 10.8
	ringStep = .5 // клетка, на которые делится поле
	ringWide = 60 // насколько далеко смотреть вправо и влево
	ringNear = 32
	ringFar  = 62

	starFall = 2800 * time.Millisecond // столько круг лежит до падения
	nutFall  = 3 * time.Second
	ringLong = 3 * time.Second // а если он лежит ещё настолько дольше, это не круг
)

func ringGreen(img *image.RGBA, x, y int) bool {
	p := img.Pix[(y-img.Rect.Min.Y)*img.Stride+(x-img.Rect.Min.X)*4:]
	r, g, b := int(p[0]), int(p[1]), int(p[2])
	return g >= 240 && g-r >= 90 && g-b >= 128 // круги светятся, 250 и ярче, а полоска здоровья над мобом около 226
}

// ringMap — где на снимке лежит каждая клетка поля. Камера почти всегда стоит одинаково, поэтому считается один раз.
type ringMap struct {
	eye  lens
	in   image.Rectangle // какая часть окна снята
	at   []int32         // номер точки окна, а -1 значит не видно
	seen []int32         // суммы вдоль строк: сколько клеток видно
}

const ringW, ringH = int(2 * ringWide / ringStep), int((ringNear + ringFar) / ringStep)

var ringLast atomic.Pointer[ringMap]

func ringCells(l lens, in image.Rectangle) *ringMap {
	if m := ringLast.Load(); m != nil && m.eye == l && m.in == in {
		return m
	}
	whole := image.Rectangle{Max: l.size}
	if in != whole { // кусок каждый раз другой, а клетки те же
		m := *ringCells(l, whole)
		m.in, m.seen = in, make([]int32, len(m.seen))
		cells := slices.Clone(m.at)
		wide := int32(l.size.X)
		for j := range ringH {
			for i := range ringW {
				k, p := j*(ringW+1)+i, &cells[j*ringW+i]
				m.seen[k+1] = m.seen[k]
				if *p >= 0 && image.Pt(int(*p%wide), int(*p/wide)).In(in) {
					m.seen[k+1]++
				} else {
					*p = -1
				}
			}
		}
		m.at = cells
		return &m
	}
	m := &ringMap{l, in, make([]int32, ringW*ringH), make([]int32, (ringW+1)*ringH)}
	for j := range ringH {
		for i := range ringW {
			x, y := l.screen((float64(i)+.5)*ringStep-ringWide, (float64(j)+.5)*ringStep-ringNear, 0)
			k := j*(ringW+1) + i
			m.at[j*ringW+i], m.seen[k+1] = -1, m.seen[k]
			if x < 0 || y < 0 || x >= float64(l.size.X) || y >= float64(l.size.Y) || covered(l.size, x, y) {
				continue
			}
			m.at[j*ringW+i] = int32(int(y)*l.size.X + int(x))
			m.seen[k+1]++
		}
	}
	ringLast.Store(m)
	return m
}

// rings находит круги. Часть круга могут закрывать пчёлы, токены и шары, поэтому хватает половины,
// зато вокруг него такого же зелёного быть не должно.
func rings(img *image.RGBA, l lens) []token {
	const w, h = ringW, ringH
	m := ringCells(l, img.Rect)
	seen, green := m.seen, make([]int32, (w+1)*h) // суммы вдоль строк: сколько клеток видно и сколько из них зелёных
	total := 0
	wide := int32(l.size.X)
	for j := range h {
		for i, at := range m.at[j*w:][:w] {
			k := j*(w+1) + i
			green[k+1] = green[k]
			if at >= 0 && ringGreen(img, int(at%wide), int(at/wide)) {
				green[k+1]++
				total++
			}
		}
	}
	if total < 50 {
		return nil
	}
	// суммы ещё и вниз: сколько зелёного во всём прямоугольнике, узнаётся сразу
	block := make([]int32, (w+1)*(h+1))
	for j := range h {
		for i := range w + 1 {
			block[(j+1)*(w+1)+i] = block[j*(w+1)+i] + green[j*(w+1)+i]
		}
	}
	near := func(ci, cj, n int) int32 {
		a, b, c, d := max(0, ci-n), min(w, ci+n+1), max(0, cj-n)*(w+1), min(h, cj+n+1)*(w+1)
		return block[d+b] - block[d+a] - block[c+b] + block[c+a]
	}
	disc := func(ci, cj int, r float64) (s, g, all int32) {
		n := int(r / ringStep)
		for d := -n; d <= n; d++ {
			half := int(math.Sqrt(r*r/ringStep/ringStep - float64(d*d)))
			all += int32(2*half + 1)
			if j := cj + d; j >= 0 && j < h {
				a, b := max(0, ci-half), min(w, ci+half+1)
				if a < b {
					a, b = a+j*(w+1), b+j*(w+1)
					s, g = s+seen[b]-seen[a], g+green[b]-green[a]
				}
			}
		}
		return
	}
	var out []ring
	for _, size := range []struct {
		r      float64
		kind   int
		view   float64 // какая часть круга должна быть на экране
		around float64 // сколько зелёного терпеть вокруг: большие круги часто заходят друг на друга
	}{{nutRing, kindNut, .35, .45}, {starRing, kindStar, .6, .22}} {
		var list []ring
		_, _, full := disc(w/2, h/2, size.r)
		least := int32(size.view * float64(full) / 2) // меньше зелёного в круге быть не может
		for cj := 0; cj < h; cj += 2 {
			for ci := 0; ci < w; ci += 2 {
				if near(ci, cj, int(size.r/ringStep)) < least {
					continue
				}
				s, g, all := disc(ci, cj, size.r)
				if float64(s) < size.view*float64(all) || g*2 < s {
					continue
				}
				in := float64(g) / float64(s)
				s1, g1, _ := disc(ci, cj, size.r*1.1)
				s2, g2, _ := disc(ci, cj, size.r*1.45)
				around := float64(g2-g1) / float64(max(1, s2-s1))
				if around > size.around || in-around < .4 {
					continue
				}
				list = append(list, ring{(float64(ci)+.5)*ringStep - ringWide, (float64(cj)+.5)*ringStep - ringNear, size.r, size.kind, in - around})
			}
		}
		for len(list) > 0 {
			best := 0
			for i := range list {
				if list[i].sure > list[best].sure {
					best = i
				}
			}
			b, rest := list[best], list[:0]
			for _, q := range list {
				if math.Hypot(q.right-b.right, q.ahead-b.ahead) > size.r*1.1 {
					rest = append(rest, q)
				}
			}
			list = rest
			free := true
			for _, q := range out {
				free = free && math.Hypot(q.right-b.right, q.ahead-b.ahead) > q.r
			}
			if free {
				out = append(out, b)
			}
		}
	}
	list := make([]token, len(out))
	for i := range out {
		list[i] = token{out[i].kind, out[i].sure, out[i].box(l), &out[i]}
	}
	return list
}

// box — рамка вокруг круга на экране.
func (r ring) box(l lens) image.Rectangle {
	left, _ := l.screen(r.right-r.r, r.ahead, 0)
	right, _ := l.screen(r.right+r.r, r.ahead, 0)
	_, top := l.screen(r.right, r.ahead+r.r, 0)
	_, low := l.screen(r.right, r.ahead-r.r, 0)
	return image.Rect(int(left), int(top), int(right), int(low))
}

// ringHold — насколько далеко от середины круга можно стоять. Середину видно не идеально, поэтому с запасом.
func ringHold(kind int) float64 {
	if kind == kindNut {
		return 6
	}
	return 2
}

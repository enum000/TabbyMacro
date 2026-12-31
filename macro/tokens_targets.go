package main

import (
	"image"
	"math"
	"slices"
	"time"
)

// Мишени Precise Bee: плоские кольца из четырёх дуг, пчела кладёт их на поле по три сразу. По мишени надо пробежать,
// тогда пчела в неё стреляет. Оранжевые дают токен Focus. Фиолетовая, самая дальняя, ставит Precise Mark:
// кто рядом с ней, у того чаще криты. А за все три мишени игра добавляет Precision.
// Ищем их так же, как зелёные круги, на поле сверху, а не на экране.

var (
	kindPrecise = slices.IndexFunc(tokenKinds, func(k tokenKind) bool { return k.ID == "precise" })
	kindTarget  = kindPrecise + 1
)

const (
	targetIn, targetOut = 3.1, 4.5 // края кольца в студах, измерены по записи
	targetSure          = .42
	targetReach         = 3.5  // кто наступил на кольцо, тот уже попал
	targetFar           = 12.0 // мишень лежит на поле, поэтому за ней можно выйти и дальше рисунка

	preciseLong = 12 * time.Second // столько стоит Precise Mark
	preciseWide = 20.0             // и вот так далеко действует
)

// targetPaint: 1 фиолетовый, 2 оранжевый. Мишени светятся, поэтому днём и ночью цвет у них один.
func targetPaint(p []uint8) uint8 {
	r, g, b := int(p[0]), int(p[1]), int(p[2])
	switch {
	case b > 228 && abs(r-190) < 30 && abs(g-114) < 22:
		return 1
	case r > 225 && abs(g-203) < 28 && abs(b-122) < 40:
		return 2
	}
	return 0
}

type targetCell struct{ i, j, part int }

// targetCells — клетки самого кольца по четвертям, дырки в нём и земли вокруг.
var targetCells = func() (out [3][]targetCell) {
	n := int(math.Ceil(6.2 / ringStep))
	for j := -n; j <= n; j++ {
		for i := -n; i <= n; i++ {
			c := targetCell{i, j, btoi(i > 0) + 2*btoi(j > 0)}
			switch d := math.Hypot(float64(i), float64(j)) * ringStep; {
			case d < 2.6:
				out[1] = append(out[1], c)
			case d >= targetIn && d <= targetOut:
				out[0] = append(out[0], c)
			case d > 5 && d < 6.2:
				out[2] = append(out[2], c)
			}
		}
	}
	return
}()

func targets(img *image.RGBA, l lens) []token {
	const w, h = ringW, ringH
	m := ringCells(l, img.Rect)
	paint := make([]uint8, w*h)
	wide := int32(l.size.X)
	var total [3]int
	for k, at := range m.at {
		if at >= 0 {
			c := targetPaint(img.Pix[(int(at/wide)-img.Rect.Min.Y)*img.Stride+(int(at%wide)-img.Rect.Min.X)*4:])
			paint[k] = c
			total[c]++
		}
	}
	// share — какая часть клеток видна и какая из видимых нужного цвета. Ещё считает, в скольких четвертях он есть.
	share := func(cells []targetCell, ci, cj int, c uint8) (seen, in float64, parts int) {
		var all, own [4]int
		for _, q := range cells {
			if i, j := ci+q.i, cj+q.j; i >= 0 && j >= 0 && i < w && j < h && m.at[j*w+i] >= 0 {
				all[q.part]++
				own[q.part] += btoi(paint[j*w+i] == c)
			}
		}
		a, b := 0, 0
		for p := range all {
			a, b = a+all[p], b+own[p]
			parts += btoi(own[p]*4 > all[p])
		}
		return float64(a) / float64(len(cells)), float64(b) / float64(max(1, a)), parts
	}
	var out []token
	for c := uint8(1); c <= 2; c++ {
		kind := kindPrecise + int(c) - 1
		if total[c] < len(targetCells[0])/4 {
			continue
		}
		sums := make([]int32, (w+1)*(h+1))
		for j := range h {
			row := int32(0)
			for i := range w {
				row += int32(btoi(paint[j*w+i] == c))
				sums[(j+1)*(w+1)+i+1] = sums[j*(w+1)+i+1] + row
			}
		}
		n := int(targetOut / ringStep)
		var list []ring
		for cj := range h {
			for ci := range w {
				a, b, y0, y1 := max(0, ci-n), min(w, ci+n+1), max(0, cj-n)*(w+1), min(h, cj+n+1)*(w+1)
				if int(sums[y1+b]-sums[y1+a]-sums[y0+b]+sums[y0+a]) < len(targetCells[0])/4 {
					continue
				}
				seen, in, parts := share(targetCells[0], ci, cj, c)
				if seen < .6 || in < targetSure || parts < 3 {
					continue
				}
				_, hole, _ := share(targetCells[1], ci, cj, c)
				_, around, _ := share(targetCells[2], ci, cj, c)
				if sure := in - .7*hole - .7*around; sure >= targetSure {
					list = append(list, ring{(float64(ci)+.5)*ringStep - ringWide, (float64(cj)+.5)*ringStep - ringNear, targetOut, kind, sure})
				}
			}
		}
		slices.SortStableFunc(list, func(a, b ring) int { return int(math.Copysign(1, b.sure-a.sure)) * btoi(a.sure != b.sure) })
		var kept []*ring
		for i := range list {
			q := &list[i]
			if !slices.ContainsFunc(kept, func(k *ring) bool { return math.Hypot(k.right-q.right, k.ahead-q.ahead) < 4 }) {
				kept = append(kept, q)
				out = append(out, token{kind, q.sure, q.box(l), q})
			}
		}
	}
	return out
}

// nearMark: пока стоит Precise Mark, макрос ходит тем же рисунком, но сдвигает его так, чтобы не отходить от неё дальше,
// чем она действует. Метка стоит на поле, поэтому за его край рисунок при этом не выйдет. За токенами макрос бегает как обычно.
func (h *gatherer) nearMark(x, y float64) (float64, float64) {
	const most, mid = preciseWide - 3, 10.0
	m := h.mark
	if h.wise != nil || !h.e.g.Now().Before(m.until) {
		return x, y
	}
	u, v := x, y
	if d := math.Hypot(m.x, m.y); d > mid {
		u, v = u+m.x*(1-mid/d), v+m.y*(1-mid/d)
	}
	if far := math.Hypot(u-m.x, v-m.y); far > most {
		u, v = m.x+(u-m.x)*most/far, m.y+(v-m.y)*most/far
	}
	l, t := h.left-tokMargin, h.top-tokMargin
	u, v = clamp(u, min(-l, m.x), max(l, m.x)), clamp(v, min(-t, m.y), max(t, m.y))
	if g := h.fence.spot; g != nil && slices.ContainsFunc(h.fence.blocks, func(b plot) bool { return b.has(g.onMap(spotXY{u, v})) }) {
		return x, y
	}
	return u, v
}

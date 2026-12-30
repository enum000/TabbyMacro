package main

import (
	"image"
	"math"
	"sort"
)

// Полоска рюкзака: белая плашка «Pollen» вверху экрана, справа от середины.
// Внутри плашки цветная часть (сколько собрано) и серая (сколько осталось).
type bagBar struct {
	rect image.Rectangle
	fill float64 // 0..1
}

func bagStrip(size image.Point) image.Rectangle {
	h := size.Y / 6
	if h < 60 {
		h = 60
	}
	if h > 160 {
		h = 160
	}
	return image.Rect(size.X/2-20, 0, size.X, min(h, size.Y))
}

type rgb struct{ r, g, b int }

func at(img *image.RGBA, x, y int) rgb {
	i := img.PixOffset(x, y)
	return rgb{int(img.Pix[i]), int(img.Pix[i+1]), int(img.Pix[i+2])}
}
func (c rgb) max() int { return max(c.r, c.g, c.b) }
func (c rgb) min() int { return min(c.r, c.g, c.b) }

// Плашка слегка прозрачная: даже поверх чёрного она не темнее 200.
func (c rgb) white() bool { return c.min() >= 198 }
func (c rgb) grey() bool  { return c.max()-c.min() <= 26 && c.max() >= 70 && c.max() <= 175 }
func (c rgb) paint() bool { return c.max()-c.min() >= 45 && c.max() >= 110 }

// findBags ищет всё, что похоже на полоску: белое, затем ровная цветная или серая полоса, затем снова белое.
// Так же выглядят подсказки, таблички и ульи, поэтому полоску среди них узнаёт bagEye. Самые широкие идут первыми.
func findBags(img *image.RGBA) []bagBar {
	b := img.Bounds()
	minLen, maxLen := max(60, b.Dx()/9), b.Dx()*7/10
	type run struct{ x0, x1, y, split int }
	var runs []run
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X + 3; x < b.Max.X-minLen; x++ {
			if !at(img, x-1, y).white() || !at(img, x-3, y).white() || at(img, x, y).white() {
				continue
			}
			end := x
			for end < b.Max.X && !at(img, end, y).white() {
				end++
			}
			n := end - x
			if n < minLen || n > maxLen || end+2 >= b.Max.X || !at(img, end+2, y).white() {
				x = end
				continue
			}
			// слева краска, справа серое, граница одна
			split, bad := splitRow(img, x+2, end-2, y)
			if bad*12 <= n {
				runs = append(runs, run{x, end, y, split})
			}
			x = end
		}
	}
	// одинаковые строки складываются в одну полоску
	var out []bagBar
	used := make([]bool, len(runs))
	for i, r := range runs {
		if used[i] {
			continue
		}
		top, low := r.y, r.y
		var splits []int
		for k, q := range runs {
			if abs(q.x0-r.x0) <= 2 && abs(q.x1-r.x1) <= 2 && abs(q.y-r.y) <= 45 {
				used[k] = true
				top, low = min(top, q.y), max(low, q.y)
				splits = append(splits, q.split)
			}
		}
		// высота настоящей полоски — примерно восьмая часть длины, тонкие линии не в счёт
		if len(splits) < 3 || (low-top+1)*14 < r.x1-r.x0 {
			continue
		}
		fill := float64(median(splits)-(r.x0+2)) / float64(r.x1-r.x0-4)
		out = append(out, bagBar{image.Rect(r.x0, top, r.x1, low+1), math.Max(0, math.Min(1, fill))})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].rect.Dx() > out[j].rect.Dx() })
	return out
}

// bagEye помнит, где полоска. Место считается верным, только если там прочиталось число
// «собрано/вместимость»: после этого ничто другое на экране за рюкзак не принимается.
type bagEye struct {
	rect   image.Rectangle
	size   image.Point // при каком размере окна
	proven bool
}

// usualBag — где полоска стоит в нынешнем интерфейсе игры, считая от левого края bagStrip.
// Выручает, когда за плашкой яркий улей и по строению её не видно.
var usualBag = image.Rect(94, 31, 370, 67)

type bagView struct {
	rect image.Rectangle
	fill float64
	have int64
	room int64 // сколько всего влезает
	read bool  // число прочиталось, а не только цвет полоски
}

func (b *bagEye) see(img *image.RGBA, size image.Point) (bagView, bool) {
	if b.size != size {
		*b = bagEye{size: size}
	}
	try := func(r image.Rectangle) (bagView, bool) {
		have, room, ok := readNumber(img, r, glyphSamples())
		if !ok {
			return bagView{}, false
		}
		b.rect, b.proven = r, true
		return bagView{r, min(1, float64(have)/float64(room)), have, room, true}, true
	}
	if !b.rect.Empty() {
		if v, ok := try(b.rect); ok {
			return v, true
		}
	}
	all := findBags(img)
	if v, ok := try(usualBag.Add(img.Bounds().Min)); ok {
		return v, true
	}
	for _, c := range all {
		if v, ok := try(c.rect); ok {
			return v, true
		}
	}
	if b.proven { // место известно, а цифры сейчас чем-то закрыты: остаётся цвет
		fill, ok := readBag(img, b.rect)
		return bagView{rect: b.rect, fill: fill}, ok
	}
	for _, c := range all { // цифры на этом экране не читаются совсем; подсказки и таблички ниже полоски
		if c.rect.Min.Y <= size.Y/20 && c.rect.Dx() >= b.rect.Dx()-4 {
			b.rect = c.rect
			return bagView{rect: c.rect, fill: c.fill}, true
		}
	}
	fill, ok := readBag(img, b.rect)
	return bagView{rect: b.rect, fill: fill}, ok
}

// readBag читает полоску там, где её уже видели: плашку вокруг искать не нужно.
func readBag(img *image.RGBA, r image.Rectangle) (float64, bool) {
	if !r.In(img.Bounds()) || r.Dx() < 60 {
		return 0, false
	}
	var splits []int
	for y := r.Min.Y; y < r.Max.Y; y++ {
		if split, bad := splitRow(img, r.Min.X+2, r.Max.X-2, y); bad*12 <= r.Dx() {
			splits = append(splits, split)
		}
	}
	if len(splits) < 3 {
		return 0, false
	}
	return float64(median(splits)-r.Min.X-2) / float64(r.Dx()-4), true
}

// digits — белые точки цифр внутри полоски. Пока пыльца собирается, цифры всё время меняются.
func digits(img *image.RGBA, r image.Rectangle) []bool {
	r = r.Intersect(img.Bounds())
	out := make([]bool, 0, r.Dx()*r.Dy())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			out = append(out, at(img, x, y).min() >= 225)
		}
	}
	return out
}

// differ: сколько точек изменилось; снимки разного размера считаются разными целиком.
func differ(a, b []bool) int {
	if len(a) != len(b) {
		return max(len(a), len(b))
	}
	n := 0
	for i := range a {
		if a[i] != b[i] {
			n++
		}
	}
	return n
}

// splitRow находит границу между цветной и серой частью и сколько точек в неё не укладываются.
func splitRow(img *image.RGBA, x0, x1, y int) (split, bad int) {
	n := x1 - x0
	kind := make([]int8, n)
	greys := 0
	for i := range kind {
		c := at(img, x0+i, y)
		switch {
		case c.grey():
			kind[i] = 1
			greys++
		case c.paint():
			kind[i] = 2
		}
	}
	other := 0
	for _, k := range kind {
		if k == 0 {
			other++
		}
	}
	// ошибки, если граница стоит в самом начале: всё цветное лишнее
	wrong := n - greys - other
	split, bad = x0, wrong
	for i, k := range kind {
		if k == 1 {
			wrong++
		} else if k == 2 {
			wrong--
		}
		if wrong < bad {
			bad, split = wrong, x0+i+1
		}
	}
	return split, bad + other
}

// Подсказка у улья — синяя надпись под плашками Honey и Pollen.
func hintArea(size image.Point) image.Rectangle {
	return image.Rect(size.X/2-160, 40, size.X/2+160, 158).Intersect(image.Rectangle{Max: size})
}

func hasHint(img *image.RGBA) bool {
	b := img.Bounds()
	rows := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		blue, n := 0, 0
		for x := b.Min.X; x < b.Max.X; x += 2 {
			c := at(img, x, y)
			n++
			if c.b >= 150 && c.b-c.r >= 60 && c.b-c.g >= 35 {
				blue++
			}
		}
		if blue*10 >= n*6 {
			rows++
		}
	}
	return rows >= 14 && hintBar(img)
}

// hintBar: у любой подсказки игры ровные верхний и нижний края во всю ширину. Одного цвета мало: на поле туда попадают синие
// шары, а когда камера подъезжает вплотную, и синие пчёлы. 27 декабря на Pumpkin макрос из-за такой пчелы решил, что погиб
// и стоит у улья. Подсказка всегда на одном месте, но пока она выезжает или на чужом экране может быть и чуть в стороне:
// там края должны быть ещё ровнее.
func hintBar(img *image.RGBA) bool {
	b := img.Bounds()
	edge := make([]int, b.Dy()) // на сколько процентов ширины в этой строке один край
	for y := 2; y < len(edge)-2; y++ {
		cut, n := 0, 0
		for x := b.Min.X; x < b.Max.X; x += 2 {
			n++
			if u, d := at(img, x, b.Min.Y+y-2), at(img, x, b.Min.Y+y+2); max(abs(u.r-d.r), abs(u.g-d.g), abs(u.b-d.b)) >= 20 {
				cut++
			}
		}
		edge[y] = cut * 100 / max(n, 1)
	}
	for top := range edge {
		need := 80
		if top >= 34 && top <= 40 {
			need = 62
		}
		for high := 68; high < 76 && edge[top] >= need && top+high < len(edge); high++ {
			if edge[top+high] >= need {
				return true
			}
		}
	}
	return false
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

func median(v []int) int {
	s := append([]int(nil), v...)
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s[len(s)/2]
}

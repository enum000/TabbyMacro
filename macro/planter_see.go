package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
)

// Глаза для плантеров: названия в инвентаре, кнопки Yes и No, красные сообщения, полоски нектара и роста.
// Образцы надписей собраны из картинок Natro Macro и лежат в natro/planters. Там интерфейс игры мельче,
// поэтому надпись ищется в размере, который подходит к этому окну.

// inkMap — картинка, где в каждой точке от 0 до 1, сколько там букв.
type inkMap struct {
	w, h int
	v    []float32

	adds    sync.Once
	sum, sq []float64 // суммы чисел и их квадратов от угла картинки до каждой точки: на одном снимке ищут десятки надписей
	draws   sync.Once
	dots    []inkDot
	s, ss   float32 // сумма всех чисел и их квадратов
}

// inkDot — точка образца, где есть буква.
type inkDot struct {
	x, y int
	v    float32
}

func (p *inkMap) sums() (sum, sq []float64) {
	p.adds.Do(func() {
		p.sum, p.sq = make([]float64, (p.w+1)*(p.h+1)), make([]float64, (p.w+1)*(p.h+1))
		for y := range p.h {
			var a, b float64
			for x := range p.w {
				v := float64(p.at(x, y))
				a, b = a+v, b+v*v
				i := (y+1)*(p.w+1) + x + 1
				p.sum[i], p.sq[i] = p.sum[i-p.w-1]+a, p.sq[i-p.w-1]+b
			}
		}
	})
	return p.sum, p.sq
}

// drawn — точки образца. Буквы занимают меньше половины места, поэтому перемножаются только они.
func (p *inkMap) drawn() (dots []inkDot, s, ss float32) {
	p.draws.Do(func() {
		for y := range p.h {
			for x := range p.w {
				v := p.at(x, y)
				if p.s, p.ss = p.s+v, p.ss+v*v; v > .02 {
					p.dots = append(p.dots, inkDot{x, y, v})
				}
			}
		}
	})
	return p.dots, p.s, p.ss
}

func (p *inkMap) at(x, y int) float32 { return p.v[y*p.w+x] }

// inkOf: dark — буквы тёмные на светлом, иначе белые на цветном.
func inkOf(img *image.RGBA, r image.Rectangle, dark bool) *inkMap {
	r = r.Intersect(img.Bounds())
	p := &inkMap{w: r.Dx(), h: r.Dy(), v: make([]float32, r.Dx()*r.Dy())}
	for y := range p.h {
		row := img.Pix[img.PixOffset(r.Min.X, r.Min.Y+y):]
		for x := range p.w {
			q := row[x*4 : x*4+3]
			v := float32(min(q[0], q[1], q[2])) / 255
			if dark {
				v = 1 - v
			}
			p.v[y*p.w+x] = v
		}
	}
	return p
}

// less усредняет квадратики n на n.
func (p *inkMap) less(n int) *inkMap {
	o := &inkMap{w: p.w / n, h: p.h / n, v: make([]float32, (p.w/n)*(p.h/n))}
	for y := range o.h {
		for x := range o.w {
			s := float32(0)
			for dy := range n {
				for dx := range n {
					s += p.at(x*n+dx, y*n+dy)
				}
			}
			o.v[y*o.w+x] = s / float32(n*n)
		}
	}
	return o
}

type wordKey struct {
	name string
	pct  int
	n    int
}

var wordCache sync.Map

// word — образец надписи, увеличенный до pct процентов и потом уменьшенный в n раз.
func word(name string, pct, n int) *inkMap {
	key := wordKey{name, pct, n}
	if v, ok := wordCache.Load(key); ok {
		return v.(*inkMap)
	}
	f, err := natroFiles.Open("natro/planters/" + name + ".png")
	if err != nil {
		return nil
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		return nil
	}
	b := src.Bounds()
	w, h := (b.Dx()*pct+50)/100, (b.Dy()*pct+50)/100
	big := image.NewRGBA(image.Rect(0, 0, (w+n-1)/n*n, (h+n-1)/n*n))
	draw.Draw(big, big.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(big, image.Rect(0, 0, w, h), src, b, draw.Src, nil)
	p := inkOf(big, big.Bounds(), false)
	if n > 1 {
		p = p.less(n)
	}
	wordCache.Store(key, p)
	return p
}

// best ищет место, больше всего похожее на образец. Похожесть от -1 до 1.
func (p *inkMap) best(t *inkMap, r image.Rectangle) (float64, image.Point) {
	r = r.Intersect(image.Rect(0, 0, p.w-t.w+1, p.h-t.h+1))
	if t == nil || r.Empty() {
		return 0, image.Point{}
	}
	n := float32(t.w * t.h)
	list, st, stt := t.drawn()
	dt := stt - st*st/n
	type dot struct {
		at int
		v  float32
	}
	dots := make([]dot, len(list))
	for i, d := range list {
		dots[i] = dot{d.y*p.w + d.x, d.v}
	}
	sum, sq := p.sums()
	box := func(s []float64, x, y int) float32 {
		w := p.w + 1
		return float32(s[(y+t.h)*w+x+t.w] - s[y*w+x+t.w] - s[(y+t.h)*w+x] + s[y*w+x])
	}
	top, spot := -1.0, image.Point{}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			sp := box(sum, x, y)
			dp := box(sq, x, y) - sp*sp/n
			if dp < .004*n { // ровное место, букв нет
				continue
			}
			from, s := p.v[y*p.w+x:], float32(0)
			for _, d := range dots {
				s += from[d.at] * d.v
			}
			if c := float64((s - sp*st/n) / float32(math.Sqrt(float64(dp*dt)))); c > top {
				top, spot = c, image.Pt(x, y)
			}
		}
	}
	return top, spot
}

const wordLess = 3 // сначала надпись ищется на картинке, уменьшенной во столько раз

// find ищет надпись в размерах pcts и возвращает похожесть, место и размер, в котором она нашлась.
func (p *inkMap) find(name string, pcts []int) (like float64, at image.Rectangle, pct int) {
	return p.findIn(p.less(wordLess), name, pcts)
}

func (p *inkMap) findIn(small *inkMap, name string, pcts []int) (like float64, at image.Rectangle, pct int) {
	for _, q := range pcts {
		t, full := word(name, q, wordLess), word(name, q, 1)
		if t == nil || full == nil {
			continue
		}
		rough, spot := small.best(t, image.Rect(0, 0, small.w, small.h))
		if rough < .35 {
			continue
		}
		spot = spot.Mul(wordLess)
		c, exact := p.best(full, image.Rectangle{Min: spot, Max: spot}.Inset(-wordLess-1))
		if c > like {
			like, at, pct = c, image.Rectangle{Min: exact, Max: exact.Add(image.Pt(full.w, full.h))}, q
		}
	}
	return
}

const wordLike = .72

// wordSizes — размеры вокруг pct: точный заранее неизвестен.
func wordSizes(pct int) []int {
	return []int{pct, pct * 95 / 100, pct * 105 / 100, pct * 90 / 100, pct * 110 / 100, pct * 80 / 100}
}

// nameSizes — то же для названий в инвентаре. На настоящих снимках они чуть мельче самого интерфейса: 120 при 125.
func nameSizes(pct int) []int { return []int{pct * 96 / 100, pct, pct * 92 / 100} }

const nameLike = .8

// nameNeed: у этого образца буквы стоят чуть иначе, чем в игре: на настоящем снимке похожесть 0.79, а у чужих слов до 0.55.
var nameNeed = map[string]float64{"Gumdrops": .68}

// sharpen подбирает размер точнее: на 2 процента мимо, и похожесть падает с 0.94 до 0.8.
func (p *inkMap) sharpen(name string, like float64, at image.Rectangle, pct int) (float64, image.Rectangle, int) {
	mid := at.Min.Add(at.Max).Div(2)
	for _, q := range []int{pct - 2, pct - 1, pct + 1, pct + 2} {
		t := word(name, q, 1)
		if t == nil {
			continue
		}
		from := mid.Sub(image.Pt(t.w/2, t.h/2))
		if c, spot := p.best(t, image.Rectangle{Min: from, Max: from.Add(image.Pt(1, 1))}.Inset(-4)); c > like {
			like, at, pct = c, image.Rectangle{Min: spot, Max: spot.Add(image.Pt(t.w, t.h))}, q
		}
	}
	return like, at, pct
}

// --- инвентарь ---

// special — та часть образца, которая есть только у этого названия: слово «Planter» в конце общее у всех.
func special(name string, pct int) *inkMap {
	t := word(name, pct, 1)
	if t == nil || !strings.HasSuffix(name, "Planter") {
		return t
	}
	w := t.w - 72*pct/100
	if w < 20 {
		return t
	}
	key := wordKey{name, pct, -1}
	if v, ok := wordCache.Load(key); ok {
		return v.(*inkMap)
	}
	p := &inkMap{w: w, h: t.h, v: make([]float32, 0, w*t.h)}
	for y := range t.h {
		p.v = append(p.v, t.v[y*t.w:y*t.w+w]...)
	}
	wordCache.Store(key, p)
	return p
}

// seePlanter ищет в списке инвентаря название плантера. Похожего места мало: своё слово («Tacky», «Red Clay») должно
// подходить лучше, чем слова других плантеров.
func seePlanter(p, small *inkMap, name string, pcts []int) (at image.Rectangle, pct int, like float64, ok bool) {
	need := nameLike
	if v, ok := nameNeed[name]; ok {
		need = v
	}
	if like, at, pct = p.findIn(small, name, pcts); like < .55 {
		return
	}
	if like, at, pct = p.sharpen(name, like, at, pct); like < need {
		return
	}
	own, _ := p.best(special(name, pct), image.Rectangle{Min: at.Min, Max: at.Min.Add(image.Pt(1, 1))}.Inset(-2))
	if own < need {
		return
	}
	for _, k := range planterKinds {
		t := special(k.id, pct)
		if k.id == name || t == nil {
			continue
		}
		// названия разной длины начинаются в одном месте, но кончаться могут тоже в одном
		full := word(k.id, pct, 1)
		for _, x := range []int{at.Min.X, at.Max.X - full.w} {
			r := image.Rect(x, at.Min.Y, x+1, at.Min.Y+1).Inset(-3)
			if c, _ := p.best(t, r); c > own-.04 {
				if whole, _ := p.best(full, r); whole > like-.02 {
					return
				}
			}
		}
	}
	return at, pct, like, true
}

// --- масштаб интерфейса ---

// menuScales — во сколько раз интерфейс игры может быть крупнее, чем у Natro, в процентах.
var menuScales = []int{125, 100, 150, 175, 200, 110, 140, 90, 80}

// menuScale узнаёт масштаб по шестерёнке в ряду значков слева вверху: где она похожа больше всего.
func menuScale(img *image.RGBA) (int, bool) {
	best, top := 125, 0.0
	for _, pct := range menuScales {
		c := image.Pt(gearAt.X*pct/125, gearAt.Y*pct/125)
		r := 42 * pct / 125
		box := image.Rectangle{Min: c.Sub(image.Pt(r, r)), Max: c.Add(image.Pt(r, r))}
		if !box.In(img.Bounds()) {
			continue
		}
		part := img.SubImage(box).(*image.RGBA)
		if pct != 125 {
			o := image.NewRGBA(gearArea())
			draw.ApproxBiLinear.Scale(o, o.Bounds(), img, box, draw.Src, nil)
			part = o
		}
		if v := gearLike(part); v > top+.05 {
			best, top = pct, v
		}
	}
	return best, top > .6
}

// gearLike — насколько картинка похожа на шестерёнку: светлое кольцо с дыркой, зубцы и тёмное вокруг.
func gearLike(img *image.RGBA) float64 {
	b := img.Bounds()
	c := image.Pt((b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2)
	at := func(d, a float64) float64 {
		s := 0.0
		for i := range 4 { // повёрнутая на четверть, она такая же
			sin, cos := math.Sincos(a + float64(i)*math.Pi/2)
			q := at(img, c.X+int(math.Round(d*sin)), c.Y+int(math.Round(d*cos)))
			s += float64(q.r + q.g + q.b)
		}
		return s / 4 / 765
	}
	// своя картинка: кольцо от 12 до 21 светлое, в середине до 7 и снаружи дальше 34 темнее
	var x, y []float64
	for d := 1.0; d < 40; d += 1.5 {
		want := 0.0
		switch {
		case d > 12 && d < 21:
			want = 1
		case d > 7 && d <= 12 || d >= 21 && d < 34:
			continue
		}
		for a := 0.0; a < math.Pi/2; a += .2 {
			x, y = append(x, want), append(y, at(d, a))
		}
	}
	var sx, sy, xx, yy, xy float64
	for i := range x {
		sx, sy, xx, yy, xy = sx+x[i], sy+y[i], xx+x[i]*x[i], yy+y[i]*y[i], xy+x[i]*y[i]
	}
	n := float64(len(x))
	d := (xx - sx*sx/n) * (yy - sy*sy/n)
	if d <= 1e-9 || (yy-sy*sy/n)/n < .0006 {
		return 0
	}
	return (xy - sx*sy/n) / math.Sqrt(d)
}

// --- полоски ---

func hexRGB(v int) rgb { return rgb{v >> 16 & 255, v >> 8 & 255, v & 255} }

func sameColor(a, b rgb, d int) bool {
	return abs(a.r-b.r) <= d && abs(a.g-b.g) <= d && abs(a.b-b.b) <= d
}

// nectarArea — ряд значков, где игра показывает нектар.
func nectarArea(size image.Point, pct int) image.Rectangle {
	return image.Rect(0, 30*pct/100, 860*pct/100, 150*pct/100).Intersect(image.Rectangle{Max: size})
}

// readNectars — сколько процентов каждого нектара. Значок закрашивается снизу вверх, полный — 38 точек у Natro.
func readNectars(img *image.RGBA, pct int) map[string]float64 {
	out, b, full := map[string]float64{}, img.Bounds(), float64(38*pct)/100
	for _, n := range nectars {
		want := hexRGB(n.color)
		most := 0
	scan:
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X-4; x++ {
				if !sameColor(at(img, x, y), want, 2) || !sameColor(at(img, x+3, y), want, 2) {
					continue
				}
				run := 0
				for y+run < b.Max.Y && sameColor(at(img, x, y+run), want, 2) {
					run++
				}
				most = run
				break scan
			}
		}
		if most > 0 {
			out[n.name] = min(99.99, math.Round(float64(most)/full*100))
		}
	}
	return out
}

// --- сообщения и кнопки ---

type planterWord int

const (
	wordNone     planterWord = iota
	wordThree                // уже стоят три
	wordAlready              // на этом поле уже есть
	wordStanding             // нужно стоять на поле
)

// redWords читает красные сообщения справа внизу.
func redWords(img *image.RGBA, pcts []int) planterWord {
	b, red := img.Bounds(), 0
	want := hexRGB(0xc9281d)
	for y := b.Min.Y; y < b.Max.Y; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			if sameColor(at(img, x, y), want, 34) {
				red++
			}
		}
	}
	if red < 40 {
		return wordNone
	}
	p := inkOf(img, b, false)
	small := p.less(wordLess)
	best, kind := wordLike, wordNone
	for k, name := range map[planterWord]string{wordThree: "three", wordAlready: "already", wordStanding: "standing"} {
		if like, at, _ := p.findIn(small, name, pcts); like > best {
			c := at.Min.Add(b.Min).Add(image.Pt(-2, at.Dy()/2))
			if !c.In(b) || !sameColor(atPoint(img, c), want, 60) { // такие же слова бывают и в чате, но там фон не красный
				continue
			}
			best, kind = like, k
		}
	}
	return kind
}

func atPoint(img *image.RGBA, p image.Point) rgb { return at(img, p.X, p.Y) }

// askArea — где игра спрашивает Yes или No.
func askArea(size image.Point, pct int) image.Rectangle {
	c := size.Div(2)
	return image.Rect(c.X-250*pct/100, c.Y-52*pct/100, c.X+250*pct/100, c.Y+98*pct/100).Intersect(image.Rectangle{Max: size})
}

// seeButton ищет Yes или No и возвращает середину надписи в окне игры.
func seeButton(img *image.RGBA, name string, pcts []int) (image.Point, bool) {
	p := inkOf(img, img.Bounds(), false)
	like, at, pct := p.find(name, pcts)
	if like < .66 {
		return image.Point{}, false
	}
	other := map[string]string{"yes": "no", "no": "yes"}[name]
	if t := word(other, pct, 1); t != nil {
		if c, _ := p.best(t, image.Rectangle{Min: at.Min, Max: at.Min.Add(image.Pt(1, 1))}.Inset(-3)); c >= like {
			return image.Point{}, false
		}
	}
	return at.Min.Add(at.Max).Div(2).Add(img.Bounds().Min), true
}

// --- снимки ---

func (e *Engine) uiScale() int {
	if e.planter.pct == 0 {
		if size, ok := e.g.Window(); ok {
			if img, err := e.g.Capture(image.Rect(0, 0, 520, 320).Intersect(image.Rectangle{Max: size})); err == nil {
				if pct, ok := menuScale(img); ok {
					if resized.Load() && abs(pct-uiBase) <= 15 { // снимок уже пересчитан, а мягкие края путают соседние размеры
						pct = uiBase
					}
					e.planter.pct = pct
					if pct != 125 {
						e.note("Интерфейс игры крупнее обычного в " + percent(pct))
					}
				}
			}
		}
	}
	if e.planter.pct == 0 {
		return 125
	}
	return e.planter.pct
}

// words — размеры надписей, которые стоит пробовать. Когда надпись хоть раз нашлась, размер уже известен.
func (e *Engine) words() []int {
	if e.planter.text > 0 {
		return []int{e.planter.text}
	}
	return nameSizes(e.uiScale())
}

func (e *Engine) button(name string) (image.Point, bool) {
	size, ok := e.g.Window()
	if !ok {
		return image.Point{}, false
	}
	img, err := e.g.Capture(askArea(size, e.uiScale()))
	if err != nil {
		return image.Point{}, false
	}
	return seeButton(img, name, wordSizes(e.uiScale()))
}

func (e *Engine) redWord() planterWord {
	size, ok := e.g.Window()
	if !ok {
		return wordNone
	}
	img, err := e.g.Capture(image.Rect(size.X/2, size.Y/2, size.X, size.Y))
	if err != nil {
		return wordNone
	}
	return redWords(img, wordSizes(e.uiScale()))
}

func (e *Engine) seeNectars() map[string]float64 {
	size, ok := e.g.Window()
	if !ok {
		return nil
	}
	pct := e.uiScale()
	img, err := e.g.Capture(nectarArea(size, pct))
	if err != nil {
		return nil
	}
	return readNectars(img, pct)
}

// click ставит мышь и нажимает.
func (e *Engine) click(p image.Point) error {
	if !e.g.Focused() {
		return errFocus
	}
	e.g.Point(p)
	if err := e.sleep(150 * time.Millisecond); err != nil {
		return err
	}
	return e.tap(MouseL)
}

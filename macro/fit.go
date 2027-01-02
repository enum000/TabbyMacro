package main

import (
	"errors"
	"fmt"
	"image"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// Игра на любом экране. Надписи и кнопки Bee Swarm меряются не в долях окна, а в точках, и Roblox увеличивает их вместе
// с масштабом Windows. Весь макрос измерен при масштабе 125 %, поэтому между ним и окном стоит fitGame: он показывает
// игру так, как она выглядела бы при 125 %, а точки, куда нажимать, переводит обратно. При 125 % он ничего не меняет.
//
// Мир за интерфейсом от масштаба не зависит: его размер считается от высоты окна (см. lens), и при пересчёте он остаётся верным.

const uiBase = 125

// resized: снимки пересчитаны из другого масштаба, и края на них чуть мягче настоящих.
var resized atomic.Bool

type fitGame struct {
	raw Game

	mu   sync.Mutex
	ui   int         // масштаб интерфейса игры в процентах
	size image.Point // при каком окне и масштабе Windows он выбран
	dpi  int
	sure bool // шестерёнка на экране его подтвердила
	seen int  // какой другой масштаб показала шестерёнка в прошлый раз
	next time.Time
}

func newFit(raw Game) *fitGame { return &fitGame{raw: raw} }

// Zoom — масштаб Windows на мониторе с игрой в процентах, 0 — неизвестен.
func (g *fitGame) Zoom() int {
	if r, ok := g.raw.(interface{ Zoom() int }); ok {
		return r.Zoom()
	}
	return 0
}

// scale — масштаб интерфейса игры. Сначала берётся масштаб Windows, а потом его проверяет шестерёнка в углу экрана.
func (g *fitGame) scale(size image.Point) int {
	dpi := g.Zoom()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ui == 0 || g.size != size || g.dpi != dpi {
		if g.ui == 0 || g.dpi != dpi || !g.sure {
			g.ui, g.sure = uiBase, false
			if dpi > 0 {
				g.ui = dpi
			}
		}
		g.size, g.dpi, g.seen, g.next = size, dpi, 0, time.Time{}
	}
	if now := g.raw.Now(); !now.Before(g.next) && g.raw.Focused() {
		g.prove()
		if g.next = now.Add(proveSoon); g.sure && g.seen == 0 {
			g.next = now.Add(proveLater)
		}
	}
	resized.Store(g.ui != uiBase)
	return g.ui
}

const (
	proveSoon  = 2 * time.Second
	proveLater = 10 * time.Second // масштаб известен, но игра могла поменять его и сама
	gearTrue   = .82              // настоящая шестерёнка похожа на .91 и больше, при чужом масштабе не больше .72
)

// prove: настоящий масштаб виден по самой игре. Если шестерёнка дважды подряд нашлась там, где она стоит при другом масштабе,
// верить надо ей: в свойствах файла Roblox масштаб Windows можно и отключить, а может, игра ещё не успела под него подстроиться.
func (g *fitGame) prove() {
	box := image.Rect(0, 0, 360*g.top()/uiBase, 200*g.top()/uiBase).Intersect(image.Rectangle{Max: g.size})
	img, err := g.raw.Capture(box)
	if err != nil {
		return
	}
	if gearAtScale(img, g.ui) > gearTrue {
		g.sure, g.seen = true, 0
		return
	}
	best, like := 0, gearTrue
	for _, pct := range uiScales {
		if v := gearAtScale(img, pct); v > like {
			best, like = pct, v
		}
	}
	if best > 0 && best == g.seen {
		g.ui, g.sure, best = best, true, 0
	}
	g.seen = best
}

// uiScales — какие масштабы бывают в Windows.
var uiScales = []int{100, 125, 150, 175, 200, 225, 250, 300}

func (g *fitGame) top() int { return max(g.ui, 200) }

// gearAtScale — насколько похоже на шестерёнку то место, где она стоит при таком масштабе.
func gearAtScale(img *image.RGBA, pct int) float64 {
	b := img.Bounds()
	if r := gearArea(); !toRaw(r, pct).In(b) {
		return 0
	}
	return gearLike(resize(img, gearArea(), pct))
}

// --- пересчёт ---

// toRaw — какие точки экрана нужны, чтобы показать кусок r. С запасом по краям для сглаживания.
func toRaw(r image.Rectangle, pct int) image.Rectangle {
	down := func(v int) int { return int(math.Floor(float64(v)*float64(pct)/uiBase)) - 1 }
	up := func(v int) int { return int(math.Ceil(float64(v)*float64(pct)/uiBase)) + 1 }
	return image.Rect(down(r.Min.X), down(r.Min.Y), up(r.Max.X), up(r.Max.Y))
}

func fitSize(size image.Point, pct int) image.Point {
	return image.Pt(size.X*uiBase/pct, size.Y*uiBase/pct)
}

func (g *fitGame) Window() (image.Point, bool) {
	size, ok := g.raw.Window()
	if !ok || size.X < 1 || size.Y < 1 {
		return size, ok
	}
	return fitSize(size, g.scale(size)), true
}

func (g *fitGame) Capture(r image.Rectangle) (*image.RGBA, error) {
	size, ok := g.raw.Window()
	if !ok {
		return g.raw.Capture(r)
	}
	pct := g.scale(size)
	if pct == uiBase {
		return g.raw.Capture(r)
	}
	in := toRaw(r, pct).Intersect(image.Rectangle{Max: size})
	if in.Empty() {
		return nil, errors.New("этого места в окне Roblox нет")
	}
	img, err := g.raw.Capture(in)
	if err != nil {
		return nil, err
	}
	return resize(img, r, pct), nil
}

func (g *fitGame) Point(p image.Point) {
	if size, ok := g.raw.Window(); ok {
		p = rawPoint(p, g.scale(size))
	}
	g.raw.Point(p)
}

func rawPoint(p image.Point, pct int) image.Point {
	if pct == uiBase {
		return p
	}
	at := func(v int) int { return int((float64(v) + .5) * float64(pct) / uiBase) }
	return image.Pt(at(p.X), at(p.Y))
}

// Меньше этого макросу не хватает места: строку Movespeed в меню закрывают слоты, и он ходил бы вслепую.
const (
	leastWide = 1490 // меню слева и слоты посередине рядом
	leastHigh = 780
)

// cramped говорит, что не так с окном игры и как это исправить. Пустая строка: всё хорошо.
func cramped(size image.Point, pct int) string {
	fits := func(pct int) bool {
		v := fitSize(size, pct)
		return v.X >= leastWide && v.Y >= leastHigh
	}
	switch {
	case fits(pct):
		return ""
	case pct > 100 && fits(100):
		return fmt.Sprintf("окно Roblox слишком маленькое для масштаба Windows %d %%, и часть меню игры не видна. Разверни Roblox на весь экран, а если не поможет, поставь масштаб 100 %% в параметрах экрана Windows и перезапусти Roblox", pct)
	}
	return "окно Roblox слишком маленькое, и часть меню игры не видна. Разверни Roblox на весь экран"
}

// Screen — настоящий размер окна игры и масштаб её интерфейса.
func (g *fitGame) Screen() (image.Point, int) {
	size, ok := g.raw.Window()
	if !ok {
		return size, uiBase
	}
	return size, g.scale(size)
}

// Settled: масштаб уже подтвердила сама игра.
func (g *fitGame) Settled() bool {
	g.Screen()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.sure && g.seen == 0
}

// onScreen и fromScreen переводят места на экране туда и обратно: окошки макроса стоят в точках экрана, а он сам думает в своих.
func (g *fitGame) onScreen(p image.Point) image.Point {
	if size, ok := g.raw.Window(); ok {
		return rawPoint(p, g.scale(size))
	}
	return p
}

func (g *fitGame) fromScreen(r image.Rectangle) image.Rectangle {
	size, ok := g.raw.Window()
	if !ok {
		return r
	}
	if pct := g.scale(size); pct != uiBase {
		return image.Rect(r.Min.X*uiBase/pct, r.Min.Y*uiBase/pct, (r.Max.X*uiBase+pct-1)/pct, (r.Max.Y*uiBase+pct-1)/pct)
	}
	return r
}

func (g *fitGame) Focus() bool           { return g.raw.Focus() }
func (g *fitGame) Focused() bool         { return g.raw.Focused() }
func (g *fitGame) Send(k Key, down bool) { g.raw.Send(k, down) }
func (g *fitGame) Pressed(k Key) bool    { return g.raw.Pressed(k) }
func (g *fitGame) Tapped(k Key) bool {
	if r, ok := g.raw.(interface{ Tapped(Key) bool }); ok {
		return r.Tapped(k)
	}
	return g.raw.Pressed(k)
}
func (g *fitGame) Wheel(n int)          { g.raw.Wheel(n) }
func (g *fitGame) MoveMouse(dx, dy int) { g.raw.MoveMouse(dx, dy) }

// Relaunch закрывает игру и открывает её по ссылке.
func (g *fitGame) Relaunch(link string) error {
	if r, ok := g.raw.(interface{ Relaunch(string) error }); ok {
		return r.Relaunch(link)
	}
	return errors.New("здесь игру не открыть")
}

func (g *fitGame) Running() bool {
	r, ok := g.raw.(interface{ Running() bool })
	return ok && r.Running()
}

func (g *fitGame) Swung() (s swing) {
	if r, ok := g.raw.(interface{ Swung() swing }); ok {
		s = r.Swung()
	}
	return
}
func (g *fitGame) CenterMouse()          { g.raw.CenterMouse() }
func (g *fitGame) Beep(ok bool)          { g.raw.Beep(ok) }
func (g *fitGame) Now() time.Time        { return g.raw.Now() }
func (g *fitGame) Sleep(d time.Duration) { g.raw.Sleep(d) }

func (g *fitGame) Doze(d time.Duration) {
	if r, ok := g.raw.(interface{ Doze(time.Duration) }); ok {
		r.Doze(d)
		return
	}
	g.raw.Sleep(d)
}

func (g *fitGame) Thumb(width int) (*image.RGBA, error) {
	if r, ok := g.raw.(thumber); ok {
		return r.Thumb(width)
	}
	return nil, errors.New("уменьшенный снимок не снять")
}

func (g *fitGame) Where() string {
	if r, ok := g.raw.(interface{ Where() string }); ok {
		return r.Where()
	}
	return "open"
}

// taps — из каких точек исходной строки и с каким весом складывается одна точка новой.
type taps struct {
	from int
	w    [4]float32
}

// tapsFor: при увеличении берутся четыре соседние точки (Catmull-Rom), так мелкие буквы остаются чёткими.
// При уменьшении точки усредняются.
func tapsFor(first, end, lo, hi int, q float64) []taps {
	out := make([]taps, end-first)
	for i := range out {
		mid := (float64(first+i)+.5)*q - .5
		t := &out[i]
		var w [4]float64
		if q <= 1 {
			t.from = int(math.Floor(mid)) - 1
			f := mid - math.Floor(mid)
			w = [4]float64{f * (-.5 + f*(1-f*.5)), 1 + f*f*(-2.5+1.5*f), f * (.5 + f*(2-1.5*f)), f * f * (-.5 + f*.5)}
		} else {
			a, b := mid+.5-q/2, mid+.5+q/2 // кусок строки, который занимает новая точка
			t.from = int(math.Floor(a))
			for j := range w {
				x := float64(t.from + j)
				w[j] = math.Max(0, math.Min(b, x+1)-math.Max(a, x)) / q
			}
		}
		if t.from < lo { // за краем окна ничего нет: повторяется крайняя точка
			d := lo - t.from
			var v [4]float64
			for j := range w {
				v[max(0, j-d)] += w[j]
			}
			t.from, w = lo, v
		}
		if over := t.from + 4 - hi; over > 0 && hi-lo >= 4 {
			var v [4]float64
			for j := range w {
				v[min(3, j+over)] += w[j]
			}
			t.from, w = hi-4, v
		}
		for j := range w {
			t.w[j] = float32(w[j])
		}
	}
	return out
}

// resize показывает кусок r так, как он выглядел бы при масштабе uiBase. img снят при масштабе pct.
func resize(img *image.RGBA, r image.Rectangle, pct int) *image.RGBA {
	return resizeBy(img, r, float64(pct)/uiBase)
}

// resizeBy: точка x новой картинки стоит там, где у img точка x*q.
func resizeBy(img *image.RGBA, r image.Rectangle, q float64) *image.RGBA {
	out := image.NewRGBA(r)
	b := img.Rect
	if b.Dx() < 4 || b.Dy() < 4 {
		return out
	}
	cols, rows := tapsFor(r.Min.X, r.Max.X, b.Min.X, b.Max.X, q), tapsFor(r.Min.Y, r.Max.Y, b.Min.Y, b.Max.Y, q)
	part := func(from, to int) {
		row := make([]float32, b.Dx()*4+8)
		for y := from; y < to; y++ {
			clear(row)
			t := &rows[y]
			for j, k := range t.w {
				if k != 0 {
					blendRow(row, img.Pix[img.PixOffset(b.Min.X, t.from+j):][:b.Dx()*4], k)
				}
			}
			d := out.Pix[y*out.Stride:][:len(cols)*4]
			for x := range cols {
				c := &cols[x]
				s := row[(c.from-b.Min.X)*4:][:16]
				w0, w1, w2, w3 := c.w[0], c.w[1], c.w[2], c.w[3]
				q := d[x*4:][:4]
				q[0] = byteOf(s[0]*w0 + s[4]*w1 + s[8]*w2 + s[12]*w3)
				q[1] = byteOf(s[1]*w0 + s[5]*w1 + s[9]*w2 + s[13]*w3)
				q[2] = byteOf(s[2]*w0 + s[6]*w1 + s[10]*w2 + s[14]*w3)
				q[3] = 255
			}
		}
	}
	if n := min(4, runtime.NumCPU()/2); n > 1 && r.Dx()*r.Dy() > 300000 { // большой снимок делят между собой несколько ядер
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				part(len(rows)*i/n, len(rows)*(i+1)/n)
			}()
		}
		wg.Wait()
	} else {
		part(0, len(rows))
	}
	return out
}

func byteOf(v float32) uint8 {
	return uint8(max(0, min(255, v+.5)))
}

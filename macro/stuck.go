package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Антизастревание. Пока персонаж идёт, макрос несколько раз в секунду сравнивает землю вокруг него с прошлым снимком
// и видит, на сколько студов персонаж сдвинулся на самом деле. Клавиша нажата, а земля стоит на месте, значит, он упёрся.
// Тогда время в записи останавливается, макрос прыгает, пробует обойти препятствие с боков и возвращается на свою дорогу.
//
// Но часто упор нужен: человек сам дошёл до стенки и пошёл вдоль неё. Такие места макрос помнит для каждой дороги
// (их видно при записи, а у старых дорог они запоминаются после удачного прохода) и там ничего не обходит.

const (
	feelEvery = 150 * time.Millisecond
	feelTouch = 1                       // а столько — уже касание стенки, его надо запомнить
	feelStill = 3                       // столько взглядов подряд без движения, и персонаж застрял
	feelJump  = 1000 * time.Millisecond // в прыжке земля уходит вниз, сравнивать рано
	feelTurn  = 400 * time.Millisecond

	groundR     = 20.0 // сколько студов вокруг персонажа сравнивать
	groundSelf  = 5.0  // сам персонаж и пчёлы над ним
	groundSame  = .8   // на записи игры стоящий персонаж даёт от .81, идущий не больше .71
	groundBlank = .7   // если земля похожа сама на себя через столько студов, по ней ничего не понять,
	groundGap   = .1   // если только стоящий персонаж не похож на себя заметно больше
	groundRoot  = .05  // настолько хуже она похожа после любого сдвига, если персонаж стоит
	groundSure  = .55  // на записи игры сдвиг угадан верно и при .6, а случайные места дают меньше .4
	groundTwin  = 4    // через столько студов на поле повторяются цветы
	groundPlain = 600  // если краёв поперёк хода меньше, земля почти без рисунка: на полях их от 650 и до 3000,
	groundLean  = 1.5  // на столько студов снимок для сравнения бывает раньше самого упора
	groundFixed = .6   // а в синем коридоре у Rose 120-370. Там на месте должна остаться хотя бы такая их доля
	groundBare  = 450  // а если их меньше стольких, и таким краям верить нельзя: спросить весь экран
	groundStay  = .95  // если только на месте не осталось почти всё: при ходьбе такого не бывает и в коридоре
	wholeGap    = .28  // секунд между снимками всего экрана: за это время при ходьбе съезжает почти всё
	wholeFew    = 150  // если краёв на всём экране меньше, и он ничего не скажет
	wholeFixed  = .6   // на кадрах игры в коридоре при ходьбе на месте остаётся .11-.52 краёв, а когда упёрся, от .69
	wholeMoved  = .25  // на пёстрой земле меньше остаётся только при ходьбе, а у стоящего под шарами и пчёлами обычно от .3

	wallField  = 1500                   // то же на поле: домой макрос уходит с любого его места, поэтому стенка бывает и раньше
	wallLast   = 3000                   // мс записи: последние столько перед углом человек уже может упираться в него с запасом
	wallSoon   = 1500                   // мс записи: до запомненной стенки ещё столько, а он уже упёрся: может быть, это она и есть
	wallBrush  = 800                    // мс записи: за столько до поворота мог достать до стенки, которой в прошлый раз чуть-чуть не коснулся
	wallNear   = 800                    // мс записи: упор не дальше этого от запомненного — тот же самый
	peekWide   = 9.0                    // на столько студов вбок заглянуть, если неясно, стенка это или камень
	hopClear   = 300 * time.Millisecond // за столько в прыжке поднимается выше любого камня, который можно перепрыгнуть
	checkWide  = 9                      // на столько студов счёт мог ошибиться за один шаг в обход
	checkPlain = 3                      // а на полу одного цвета он точнее земли, и поправка больше этой случайна
	stuckMin   = 4.0                    // если до конца отрезка меньше студов, обходить незачем
)

var errStuck = errors.New("застреваю по дороге и не могу обойти препятствие. Посмотри снимок «застрял.png» и перепиши этот этап")

// --- сдвиг земли ---

type ground struct {
	eye lens
	img *image.RGBA
}

// groundBox — кусок экрана с землёй вокруг персонажа. Весь экран снимать незачем.
func groundBox(l lens) image.Rectangle {
	x0, _ := l.screen(-groundR, groundR/3, 0)
	x1, _ := l.screen(groundR, groundR/3, 0)
	_, y0 := l.screen(0, groundR, 0)
	_, y1 := l.screen(0, -groundR, 0)
	return image.Rect(int(x0)-4, int(y0)-4, int(x1)+4, int(y1)+4).Intersect(image.Rectangle{Max: l.size})
}

// groundNow снимает землю под персонажем. pitch — под каким углом смотрит камера.
func (e *Engine) groundNow(pitch float64) *ground {
	size, ok := e.g.Window()
	if !ok {
		return nil
	}
	l, at := lens{size, pitch}, e.g.Now()
	img, err := e.g.Capture(groundBox(l))
	if err != nil {
		return nil
	}
	g := &ground{l, img}
	e.vigil.watch(e, g, at)
	return g
}

// frozen: снимки совпадают до последней точки.
func (g *ground) frozen(b *ground) bool {
	if g == nil || b == nil || g.eye != b.eye || g.img.Rect != b.img.Rect {
		return false
	}
	wide := g.img.Rect.Dx() * 4
	for y := range g.img.Rect.Dy() {
		if !bytes.Equal(g.img.Pix[y*g.img.Stride:][:wide], b.img.Pix[y*b.img.Stride:][:wide]) {
			return false
		}
	}
	return true
}

type groundDot struct {
	c  [3]float64
	ok bool
}

// dots — цвет земли в точках вокруг персонажа, сдвинутых на (sx, sy) студов вправо и вперёд.
func (g *ground) dots(sx, sy float64) []groundDot {
	f, sin, cos, high, back := g.eye.place()
	w, h := float64(g.eye.size.X), float64(g.eye.size.Y)
	in := g.img.Bounds().Inset(2)
	out := make([]groundDot, 0, 1300)
	for y := -groundR; y <= groundR; y++ {
		for x := -groundR; x <= groundR; x++ {
			if d := x*x + y*y; d < groundSelf*groundSelf || d > groundR*groundR {
				continue
			}
			a := y + sy + back // то же, что lens.screen, но без лишних синусов на каждую точку
			z := a*cos + high*sin
			px, py := w/2+f*(x+sx)/z, h/2+f*(high*cos-a*sin)/z
			q := image.Pt(int(px), int(py))
			var d groundDot
			if q.In(in) && !covered(g.eye.size, px, py) {
				i := g.img.PixOffset(q.X, q.Y)
				for _, j := range [5]int{i, i - 4, i + 4, i - g.img.Stride, i + g.img.Stride} {
					for k := range d.c {
						d.c[k] += float64(g.img.Pix[j+k]) / 5
					}
				}
				d.ok = true
			}
			out = append(out, d)
		}
	}
	return out
}

// sameGround — насколько похожи два куска земли, от -1 до 1. 0 — сравнивать нечего: всё гладкое.
func sameGround(a, b []groundDot) float64 {
	sum, n := 0.0, 0
	for k := range 3 {
		var sa, sb, saa, sbb, sab, m float64
		for i := range a {
			if a[i].ok && b[i].ok {
				x, y := a[i].c[k], b[i].c[k]
				sa, sb, saa, sbb, sab, m = sa+x, sb+y, saa+x*x, sbb+y*y, sab+x*y, m+1
			}
		}
		if m < 300 {
			return 0
		}
		if va, vb := saa-sa*sa/m, sbb-sb*sb/m; va > m*30 && vb > m*30 {
			sum, n = sum+(sab-sa*sb/m)/math.Sqrt(va*vb), n+1
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// shifted — на сколько студов персонаж прошёл в сторону (dx, dy) между снимками, если на открытом месте прошёл бы want.
// sure=false: по земле не понять.
func shifted(a, b *ground, dx, dy, want float64) (studs float64, sure bool) {
	studs, sure, plain := moved(a, b, dx, dy, want)
	return studs, sure && !plain
}

// moved — то же, а plain значит: похоже, что стоит, но пол почти без рисунка, и по кусочку земли этому верить нельзя.
func moved(a, b *ground, dx, dy, want float64) (studs float64, sure, plain bool) {
	if a == nil || b == nil || a.eye != b.eye {
		return 0, false, false
	}
	from := a.dots(0, 0)
	look := func(d float64) float64 { return sameGround(from, b.dots(-dx*d, -dy*d)) }
	best := look(0)
	same := best
	if best > .97 { // картинка та же самая
		return 0, true, false
	}
	const step = .75
	for d := step; d <= want*1.4+1.5; d += step {
		if v := look(d); v > best {
			best, studs = v, d
		}
	}
	if best < groundSure {
		return 0, false, false
	}
	if studs > 0 {
		for _, d := range []float64{studs - step/3, studs + step/3} {
			if v := look(d); v > best {
				best, studs = v, d
			}
		}
	}
	if studs < want/4 && same < groundSame && !rooted(from, b, same, want) { // куда-то сдвинулся, но не туда: скользит вдоль стенки
		return 0, false, false
	}
	return studs, true, studs < want/4 && !a.fixed(b, dx, dy, min(want/4, groundLean))
}

// blank: на этой земле не видно, идёт персонаж в сторону (dx, dy) или стоит. В ровном коридоре и на полу без рисунка
// снимок после far студов ходьбы почти такой же, как до неё. next — следующий снимок.
func (g *ground) blank(next *ground, dx, dy, far float64) bool {
	from := g.dots(0, 0)
	limit := max(groundBlank, sameGround(from, next.dots(0, 0))-groundGap)
	for _, d := range []float64{far * .8, far, far * 1.2} {
		if v := sameGround(from, g.dots(dx*d, dy*d)); v == 0 || v > limit {
			return true
		}
	}
	return false
}

// stays — какая доля рисунка вокруг осталась на месте, хотя персонаж должен был идти в сторону (dx, dy). Земли для этого
// не нужно: когда камера едет, все точки экрана, хоть на полу, хоть на стене, бегут по прямым из одной точки. Поэтому
// считаются только те края, которые при ходьбе обязаны съехать. Края вдоль самого хода не в счёт: в коридоре его стены
// стоят на экране неподвижно, и из-за них ходьба по ровному полу выглядела как стояние. n — сколько таких точек нашлось.
//
// moved — на сколько студов он всё же мог сдвинуться: снимок для сравнения бывает сделан чуть раньше, чем он упёрся.
func (g *ground) stays(next *ground, dx, dy, moved float64) (part float64, n int) {
	return g.held(next, dx, dy, moved, false)
}

// held — то же, а whole значит, что снят весь экран: персонажа с его пчёлами вырезать шире, а края, которые идут почти
// вдоль хода, не считать совсем. У стенок коридора из-за одной ступеньки на такой линии выходило, что они стоят.
func (g *ground) held(next *ground, dx, dy, moved float64, whole bool) (part float64, n int) {
	size := g.eye.size
	f, sin, cos, _, _ := g.eye.place()
	px, py := g.eye.screen(0, 0, 2)
	k := float64(size.Y) / 1351
	in, step, q, self := g.img.Rect.Inset(int(3*k)+2), max(3, int(8*k)), max(1, int(3*k+.5)), 120*k
	in = in.Intersect(next.img.Rect) // снимки бывают вырезаны из окна по-разному
	still := 0
	for y := in.Min.Y; y < in.Max.Y; y += step {
		for x := in.Min.X; x < in.Max.X; x += step {
			fx, fy := float64(x), float64(y)
			if math.Abs(fx-px) < self && math.Abs(fy-py) < self || covered(size, fx, fy) {
				continue
			}
			if whole && math.Abs(fx-px) < 150*k && fy < py && fy > py-260*k { // пчёлы и ник над головой
				continue
			}
			u, v := (fx-float64(size.X)/2)/f, (fy-float64(size.Y)/2)/f
			mx, my := u*dy*cos-dx, dy*sin+v*dy*cos
			m := math.Hypot(mx, my)
			if m < .05 { // отсюда всё разбегается, здесь и при ходьбе ничего не сдвинется
				continue
			}
			ox, oy := int(math.Round(mx/m*float64(q))), int(math.Round(my/m*float64(q)))
			i, o := g.img.PixOffset(x, y), ox*4+oy*g.img.Stride
			j := next.img.PixOffset(x, y)
			if moved != 0 { // где эта же точка земли на новом снимке
				right, ahead, ok := g.eye.ground(fx, fy, 0)
				nx, ny := g.eye.screen(right-moved*dx, ahead-moved*dy, 0)
				at := image.Pt(int(math.Round(nx)), int(math.Round(ny)))
				if !ok || !at.In(next.img.Rect) {
					continue
				}
				j = next.img.PixOffset(at.X, at.Y)
			}
			edge, along, diff, p := 0, 0, 0, ox*g.img.Stride-oy*4
			for c := range 3 {
				edge += abs(int(g.img.Pix[i+o+c]) - int(g.img.Pix[i-o+c]))
				along += abs(int(g.img.Pix[i+p+c]) - int(g.img.Pix[i-p+c]))
				diff += abs(int(g.img.Pix[i+c]) - int(next.img.Pix[j+c]))
			}
			if edge < 40 || whole && edge < along {
				continue
			}
			if n++; diff*2 < edge {
				still++
			}
		}
	}
	return float64(still) / float64(max(n, 1)), n
}

// fixed: персонаж и правда может стоять. На полу без рисунка земля похожа на себя, куда ни иди, поэтому там видно должно
// быть по краям.
func (g *ground) fixed(next *ground, dx, dy, most float64) bool {
	for moved := 0.0; moved <= most; moved += .25 {
		if part, n := g.stays(next, dx, dy, moved); n >= groundPlain || part >= groundFixed {
			return true
		}
	}
	return false
}

// way — куда ведут клавиши: вправо и вперёд, единичный вектор.
func way(keys []Key) (dx, dy float64) {
	for _, k := range keys {
		switch k {
		case KeyW:
			dy++
		case KeyS:
			dy--
		case KeyD:
			dx++
		case KeyA:
			dx--
		}
	}
	if n := math.Hypot(dx, dy); n > 0 {
		return dx / n, dy / n
	}
	return 0, 0
}

// wayKeys — какими клавишами идти в эту сторону.
func wayKeys(dx, dy float64) []Key {
	return rose[int(math.Round(math.Atan2(dx, dy)/(math.Pi/4)))&7]
}

func (e *Engine) walkKeys(down func(Key) bool) (keys []Key) {
	for _, k := range []Key{KeyW, KeyA, KeyS, KeyD} {
		if down(k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// --- наблюдение на ходу ---

// feeler смотрит, двигается ли персонаж, пока нажаты клавиши.
type feeler struct {
	e     *Engine
	pitch float64
	last  *ground
	at    time.Time
	mark  float64 // отметка пути на прошлом снимке
	dx    float64
	dy    float64
	wait  time.Time // раньше не смотреть
	still int
	slip  float64       // сколько пути потеряно между двумя последними снимками: упёрся где-то посередине
	since float64       // отметка, на которой персонаж встал
	lost  float64       // сколько пути потерял, если постоял и пошёл дальше
	free  bool          // на последнем взгляде точно шёл, а не стоял
	cost  time.Duration // сколько занимает один взгляд
	now   bool          // смотреть сейчас, не дожидаясь своего времени
	mute  bool          // про этот отрезок уже всё решено
	wide  *ground       // весь экран, когда показалось, что персонаж встал
	seen  time.Time     // когда он снят
	sure  bool          // и весь экран говорит, что стоит
	doubt *halt         // где показалось, что встал, пока весь экран этого не подтвердил
	base  *ground       // земля, когда персонаж встал
	from  float64       // и отметка на том снимке
	again int           // постоял и, похоже, пошёл дальше: сколько взглядов назад

	skid skid // скользит наискосок вдоль стенки, см. slide.go
}

// halt — где персонаж, похоже, встал.
type halt struct {
	base        *ground
	since, from float64
}

func (e *Engine) feeler() *feeler { return &feeler{e: e, pitch: camPitch} }

func (f *feeler) reset() {
	f.last, f.still, f.slip, f.lost, f.again, f.free, f.skid = nil, 0, 0, 0, 0, false, skid{}
	f.goes()
}

// goes: персонаж идёт, снимок всего экрана больше не нужен.
func (f *feeler) goes() { f.wide, f.sure, f.doubt = nil, false, nil }

// stands проверяет по всему экрану, правда ли персонаж стоит. По кусочку земли вокруг него это видно не всегда: в синем
// коридоре у Rose пол одного цвета, а мелкие края на нём летят вместе с персонажем. 27 декабря макрос дважды принял там
// ходьбу за упор. А весь экран при ходьбе съезжает всегда: заборы, стены, поля и вывески.
// plain — пол почти без рисунка: пока весь экран не подтвердит, что персонаж стоит, считать, что идёт. На пёстрой земле
// наоборот: верить земле, если только весь экран явно не съехал.
func (f *feeler) stands(now time.Time, plain bool) bool {
	if f.wide == nil {
		f.wide, f.seen = f.e.wholeGround(f.pitch), now
		return !plain
	}
	last := f.still >= feelStill-1 // сейчас начнёт обходить: проверить ещё раз
	if now.Sub(f.seen).Seconds() < wholeGap || f.sure && !last || !plain && !last {
		return !plain || f.sure
	}
	img := f.e.wholeGround(f.pitch)
	if img == nil || f.wide.eye != img.eye {
		return !plain
	}
	part, n := f.wide.held(img, f.dx, f.dy, 0, true)
	if n < wholeFew {
		return !plain
	}
	if f.sure = plain && part >= wholeFixed || !plain && part >= wholeMoved; !f.sure {
		f.wide, f.seen, f.doubt = img, now, nil
	}
	return f.sure
}

// wholeBox — весь экран без меню со статистикой слева и значков сверху: они при ходьбе стоят на месте.
func wholeBox(size image.Point) image.Rectangle { return image.Rect(menuW, 165, size.X, size.Y) }

func (e *Engine) wholeGround(pitch float64) *ground {
	size, ok := e.g.Window()
	if !ok || wholeBox(size).Empty() {
		return nil
	}
	img, err := e.g.Capture(wholeBox(size))
	if err != nil {
		return nil
	}
	return &ground{lens{size, pitch}, img}
}

// resume: постоял и пошёл дальше, значит, кто-то был на дороге и отошёл. Пока стоял, отметка пути шла вперёд. По снимку,
// на котором он встал, видно, сколько он прошёл на самом деле. perMark — сколько студов в единице отметки.
// full — на последнем взгляде точно шёл в полную силу: первый неполный шаг бывает и у забора.
func (f *feeler) resume(old, img *ground, full bool, was, mark, perMark float64) {
	switch {
	case mark <= was || perMark <= 0 || old.blank(img, f.dx, f.dy, (mark-was)*perMark): // пол ровный: по нему ничего не видно
		f.again = 0
		return
	case f.still > 0:
		f.again = 1
	case f.again == 0:
		return
	}
	if far, _, sure := gone(f.base, img, f.dx, f.dy, min((mark-f.from)*perMark, groundR*.8)); full && sure && far > 1 {
		f.lost, f.again = mark-f.from-far/perMark, 0
	} else if f.again++; f.again > 3 {
		f.again = 0
	}
}

// feel отвечает, сколько взглядов подряд персонаж стоит на месте с нажатыми клавишами. mark — любая отметка пути (мс записи или студы): по ней видно, где он встал.
func (f *feeler) feel(keys []Key, mark float64) int { return f.see(nil, f.e.g.Now(), keys, mark) }

// see — то же по готовому снимку, сделанному в now. Если снимка нет, макрос снимает землю сам, но только когда пора.
func (f *feeler) see(img *ground, now time.Time, keys []Key, mark float64) int {
	dx, dy := way(keys)
	if dx != f.dx || dy != f.dy {
		f.dx, f.dy, f.mute = dx, dy, false
		f.reset()
	}
	if t := f.e.jumped.Add(feelJump); t.After(f.wait) {
		f.wait = t
	}
	if t := f.e.turnedAt.Add(feelTurn); t.After(f.wait) {
		f.wait = t
	}
	if now.Before(f.wait) {
		f.reset()
		return 0
	}
	if f.mute || dx == 0 && dy == 0 || f.last != nil && now.Sub(f.at) < feelEvery && !(f.now && now.Sub(f.at) > feelEvery/4) {
		return 0
	}
	given := img != nil // на поле снимок общий со всеми, и земля там всегда пёстрая
	if !given {
		img = f.e.groundNow(f.pitch)
	}
	old, at, was := f.last, f.at, f.mark
	if old.frozen(img) { // подвисла сама игра: даже персонаж не шевелится. Это не упор
		f.at, f.mark = now, mark
		return 0
	}
	f.last, f.at, f.mark = img, now, mark
	defer func() { f.cost = f.e.g.Now().Sub(now) }()
	if old == nil || now.Sub(at) > 3*feelEvery { // был занят чем-то другим
		f.still = 0
		f.goes()
		return 0
	}
	want, skew := f.e.speed*now.Sub(at).Seconds(), dx != 0 && dy != 0 // наискосок вдоль стенки скользят, см. skate
	d, sure, plain := moved(old, img, dx, dy, want)
	if given && plain { // весь экран на поле не снять, а земля ничего не сказала
		sure, plain = false, false
	}
	if !sure || d > want/4 || old.blank(img, dx, dy, want) {
		f.goes()
		f.resume(old, img, sure && d > want*.85, was, mark, want/(mark-was))
		f.still, f.slip = 0, 0
		if f.free = sure && d > want/2 && !old.blank(img, dx, dy, want); f.free {
			f.e.vigil.walks()
		}
		if skew && (f.skid.n > 0 || !sure || skewed(old, img, dx, dy, d, want)) {
			f.skate(old, img, want, was)
		}
		if part := d / want; sure && part < .85 {
			f.slip = (mark - was) * (1 - part)
		}
		return 0
	}
	crept := was + (mark-was)*max(0, d)/want // до упора в этот взгляд ещё немного прошёл
	here := halt{base: old, since: min(crept, was-f.slip), from: was}
	if f.slip == 0 {
		here.since = crept
	}
	if n := 0; !plain && !given {
		var part float64
		part, n = old.stays(img, dx, dy, 0)
		plain = n < groundBare && (n < groundPlain/2 || part < groundStay)
	}
	if f.doubt == nil && f.still == 0 {
		f.doubt = &here
	}
	if !given && !f.stands(now, plain) {
		f.still, f.free, f.slip = 0, false, 0
		return 0
	}
	f.free = false
	if f.skid.n > 0 { // ехал вдоль забора и приехал в угол
		f.skid.jam, f.skid.n, f.skid.lost = true, f.skid.n+1, f.skid.lost+want*math.Sqrt2/2
	}
	if f.still++; f.still == 1 && f.again > 0 { // только казалось, что пошёл
		f.again = 0
	} else if f.still == 1 {
		if f.doubt != nil { // встал ещё тогда, когда это только показалось
			here = *f.doubt
		}
		f.since, f.base, f.from = here.since, here.base, here.from
	} else if f.sure && plain { // по земле тут не измерить, а весь экран стоит
	} else if d, s, sure := gone(f.base, img, dx, dy, want); !sure || math.Hypot(d, s) > want/2 {
		f.still = 0
	} else if math.Hypot(d, s) > 1 { // по чуть-чуть, а всё-таки идёт, или упёрся посреди прошлого взгляда
		f.still, f.base, f.from, f.since = 1, old, was, max(f.since, min(f.since+(mark-was)*math.Max(0, d)/want, was))
	}
	return f.still
}

// --- какие упоры нужны ---

// Wall — место в дороге, где человек сам упёрся: после какого нажатия и на какой миллисекунде.
type Wall struct {
	Leg int `json:"leg"`
	Ms  int `json:"ms"`
}

// roadWalls — что макрос узнал о дороге сам, хранится отдельно от неё.
type roadWalls struct {
	Walls []Wall `json:"walls"`
}

func (s Store) wallsPath() string { return filepath.Join(s.dir, "упоры.json") }

// passed — дорога, пройденная после последней проверки: пока не ясно, куда она привела.
type passed struct {
	road   *Route
	id     string
	from   string // номер в каталоге, если дорога оттуда
	back   bool
	fresh  bool // где на ней нужные упоры, ещё не известно или известное не подошло
	walls  []Wall
	mend   string // как дорога была починена в этот раз, см. mend.go
	slides []Wall // где скользил вдоль чего-то
	early  []Wall // что обошёл заранее, не упираясь
	snags  []Wall // где по дороге пришлось обходить
	cures  []Cure // и чем: пусто, если не вышло
	track  *tracker
}

func (e *Engine) known() map[string]roadWalls {
	if e.walls == nil {
		e.walls = map[string]roadWalls{}
		if b, err := os.ReadFile(e.store.wallsPath()); err == nil && json.Unmarshal(b, &e.walls) != nil {
			e.walls = map[string]roadWalls{}
		}
	}
	return e.walls
}

// learnt — нужные упоры, которые макрос запомнил на своей дороге, пока ходил по ней. Читает с диска: зовётся и не из движка.
func (s Store) learnt(r *Route) ([]Wall, bool) {
	all := map[string]roadWalls{}
	b, err := os.ReadFile(s.wallsPath())
	if err != nil || json.Unmarshal(b, &all) != nil {
		return nil, false
	}
	k, ok := all[r.ID]
	walls := trusted(r, k.Walls)
	return walls, ok && len(walls) == len(k.Walls)
}

// roadKnown: про эту дорогу уже известно, где на ней нужные упоры.
func (e *Engine) roadKnown(r *Route) ([]Wall, bool) {
	k, ok := e.known()[r.ID]
	if len(trusted(r, k.Walls)) < len(k.Walls) { // запомнил ложное касание, а с ним мог пропустить и настоящую стенку: изучить заново
		delete(e.walls, r.ID)
		k, ok = roadWalls{}, false
	}
	return slices.Concat(r.Walls, trusted(r, k.Walls), cornerWalls(r)), ok || r.Watched
}

// trusted: упоры, о которых макрос узнал сам. Если после касания человек шёл туда же ещё долго, это был не упор,
// а помеха или ровный пол, на котором ходьбы не видно.
func trusted(r *Route, walls []Wall) []Wall {
	if r == nil {
		return walls
	}
	return slices.DeleteFunc(slices.Clone(walls), func(w Wall) bool {
		if w.Leg < 0 || w.Leg >= len(r.Events) || lastPush(r, w.Leg) {
			return false
		}
		for _, ev := range r.Events[w.Leg+1:] {
			if isWalk(ev.Key) {
				return ev.Ms-w.Ms > wallLast
			}
		}
		return false
	})
}

// cornerWalls: дорога в угол заканчивается упором в его стенки, даже если при записи человек их едва коснулся.
func cornerWalls(r *Route) (out []Wall) {
	if r.Hive > 0 && r.Back || r.Hive == 0 && !r.Back {
		return nil
	}
	walls, down, leg := sides(r.Events, 0), map[Key]bool{}, 0
	last := map[Key]Wall{}
	for i, ev := range r.Events {
		if !isWalk(ev.Key) {
			continue
		}
		if ev.Down {
			leg = i
		} else if down[ev.Key] && slices.Contains(walls, ev.Key) {
			last[ev.Key] = Wall{leg, ev.Ms}
		}
		down[ev.Key] = ev.Down
	}
	for _, w := range last {
		out = append(out, w)
	}
	return out
}

// intoCorner: дорога уже кончается, и персонаж идёт только в стенки того угла, в который она ведёт. Упёрся — значит, дошёл.
func intoCorner(r *Route, leg int, since float64) bool {
	if r.Hive > 0 || !r.Back { // только с поля к пушке
		return false
	}
	walls, down, last := sides(r.Events, 0), map[Key]bool{}, 0
	for i, ev := range r.Events {
		if !isWalk(ev.Key) {
			continue
		}
		if i <= leg {
			down[ev.Key] = ev.Down
		}
		if !ev.Down {
			last = ev.Ms
		}
	}
	for k, on := range down {
		if on && !slices.Contains(walls, k) {
			return false
		}
	}
	return since > float64(last-wallLast)
}

// lastPush: дорога ведёт в угол, и до её конца персонаж идёт только в стенки этого угла. Если он уже упёрся,
// сколько человек стоял так при записи, не важно. В других местах касание бывает случайным, и пропускать ничего нельзя.
func lastPush(r *Route, leg int) bool {
	if r.Hive > 0 == r.Back { // не в угол
		return false
	}
	walls, down := sides(r.Events, 0), map[Key]bool{}
	for i, ev := range r.Events {
		if !isWalk(ev.Key) {
			continue
		}
		if down[ev.Key] = ev.Down; i < leg {
			continue
		}
		for k, on := range down {
			if on && !slices.Contains(walls, k) {
				return false
			}
		}
	}
	return true
}

// expected: здесь упор и должен быть.
func expected(walls []Wall, leg int, ms float64) bool {
	return slices.ContainsFunc(walls, func(w Wall) bool { return w.Leg == leg && ms > float64(w.Ms-wallNear) })
}

// setOut отмечает, что макрос пошёл по дороге r.
func (e *Engine) setOut(r *Route) {
	_, known := e.roadKnown(r)
	e.passed = append(e.passed, passed{id: r.ID, road: r, from: r.common(), back: r.Back, fresh: known != (e.fails[r.ID]%2 == 0)})
}

// alien: на этом месте дороги упора быть не должно, значит, это препятствие.
func (e *Engine) alien(r *Route, leg int, since float64) bool {
	if !e.Config().Dodge || r.Hive > 0 && !r.Back && !e.outToo { // к пушке обходить нечего, там персонаж упирается в угол
		return false
	}
	switch e.early { // память дороги знает точнее
	case 1:
		return true
	case -1:
		return e.dodgedHere(r, leg, since) // в прошлый раз он тут тоже стоял, но потом обошёл
	}
	walls, known := e.roadKnown(r)
	at := since
	if r.anywhere {
		at += wallField
	}
	switch {
	case r.anywhere && e.tooSoon(r, leg, since): // стенка поля ещё далеко, но счёт шагов на поле неточный: сначала заглянуть вбок
		return false
	case expected(walls, leg, at) || intoCorner(r, leg, at):
		return false
	case !known && (goesOn(r, leg, at) || e.beyond(r, leg, since)):
		return true
	case e.unsure(r, leg, since): // сначала заглянуть вбок
		return false
	case known && brushes(r, leg, at) && !walled(walls, leg) && !e.dodgedHere(r, leg, at): // заглядывал, решил, что стенка, и дорога сбилась: значит, нет
		return e.fails[r.ID]%2 == 1
	case known:
		return e.fails[r.ID]%2 == 0 || goesOn(r, leg, at)
	}
	if r.anywhere || !r.Back && r.Hive > 0 {
		return e.fails[r.ID]%2 == 1
	}
	return true
}

// unsure: упор на дороге, которую макрос ещё ни разу не прошёл до конца, и не в том углу, куда она ведёт. В угол поля
// макрос идёт с любого места и упирается где угодно, хоть у самого края стенки: там заглядывать вбок опасно.
func (e *Engine) unsure(r *Route, leg int, since float64) bool {
	if r.anywhere {
		return e.Config().Dodge && e.tooSoon(r, leg, since)
	}
	if !e.Config().Dodge || r.Hive > 0 && !r.Back || e.early != 0 {
		return false
	}
	walls, known := e.roadKnown(r)
	if expected(walls, leg, since) || intoCorner(r, leg, since) {
		return false
	}
	if e.dodgedHere(r, leg, since) {
		return false
	}
	if known { // стенку в конце отрезка в прошлый раз мог и не задеть
		return e.fails[r.ID] == 0 && (soon(walls, leg, since) || !walled(walls, leg) && brushes(r, leg, since))
	}
	return e.fails[r.ID]%3 < 2 // не помогло дважды: на третий раз обходить всё подряд
}

// brushes: до конца отрезка совсем немного. Там персонаж мог достать до стенки, которой в прошлый раз чуть-чуть не коснулся.
// Раньше на изученной дороге это уже препятствие.
func brushes(r *Route, leg int, since float64) bool {
	return !r.anywhere && !r.bare && !goesOn(r, leg, since-wallLast+wallBrush)
}

// dodgedHere: здесь уже обходил, и дорога после этого привела куда надо. Значит, это препятствие, а не стенка.
func (e *Engine) dodgedHere(r *Route, leg int, since float64) bool {
	return slices.ContainsFunc(e.trouble()[r.ID], func(s Snag) bool {
		return s.Leg == leg && s.Cure != "" && s.Row > 0 && math.Abs(float64(s.Ms)-since) <= wallNear
	})
}

func walled(walls []Wall, leg int) bool {
	return slices.ContainsFunc(walls, func(w Wall) bool { return w.Leg == leg })
}

// soon: на этом же отрезке скоро должна быть запомненная стенка. После рывка или обхода счёт пути неточный, и упор раньше
// времени может быть как раз в неё.
func soon(walls []Wall, leg int, ms float64) bool {
	return slices.ContainsFunc(walls, func(w Wall) bool { return w.Leg == leg && ms > float64(w.Ms-wallSoon) })
}

// goesOn: после этого места человек шёл туда же ещё долго. Столько в стенку не упираются, значит, её при записи не было,
// даже если дорога ещё не изучена.
func goesOn(r *Route, leg int, since float64) bool {
	if leg < 0 || leg >= len(r.Events) || r.anywhere {
		return false
	}
	end := r.Ms
	for _, ev := range r.Events[leg+1:] {
		if isWalk(ev.Key) || ev.Key == KeyWall {
			end = ev.Ms
			break
		}
	}
	return float64(end)-since > wallLast
}

// queued: на дороге к пушке макрос ничего не обходит, но если до угла ещё далеко, значит, на ней кто-то стоит.
func (e *Engine) queued(r *Route, leg int, since float64) bool {
	if r.Hive == 0 || r.Back || e.alien(r, leg, since) {
		return false
	}
	walls, known := e.roadKnown(r)
	return !expected(walls, leg, since) && (known && walled(walls, leg) || goesOn(r, leg, since))
}

const queueLong = 8 * time.Second

// queue ждёт, пока освободится дорога: клавиши зажаты, и как только человек отойдёт, персонаж пойдёт дальше.
// Раньше макрос принимал его за угол и бросал дорогу посередине.
func (e *Engine) queue(r *Route, leg int, pos *float64, since, base float64) (bool, error) {
	road := &e.passed[len(e.passed)-1]
	keys := e.walkKeys(func(k Key) bool { return e.held[k] })
	dx, dy := way(keys)
	from, at, blind := e.groundNow(camPitch), e.g.Now(), 0
	e.note("Кто-то стоит на дороге к пушке, жду")
	for end := at.Add(queueLong); e.g.Now().Before(end); {
		if err := e.sleep(80 * time.Millisecond); err != nil {
			return false, err
		}
		img, now := e.groundNow(camPitch), e.g.Now()
		far, _, sure := gone(from, img, dx, dy, e.pace()*now.Sub(at).Seconds()*1.2)
		if at = now; !sure {
			if blind++; blind < 3 {
				continue
			}
		} else if blind = 0; far < 1 {
			continue
		}
		road.walls = slices.DeleteFunc(road.walls, func(w Wall) bool { return w.Leg == leg })
		*pos = since + max(far, 0)/(paceAt(r.Haste, since, base)/1000)
		return true, nil
	}
	road.fresh = true // видно, угол здесь и есть, а запомнен он не там
	return false, nil
}

// proven: все пройденные дороги привели куда надо, значит, упоры на них правильные.
func (e *Engine) proven() {
	if len(e.passed) == 0 {
		return
	}
	known, changed := e.known(), false
	e.owed = nil
	for _, p := range e.passed {
		if p.id == "" {
			continue
		}
		delete(e.fails, p.id)
		e.memorize(p)
		k, ok := known[p.id]
		if !p.fresh && !ok {
			continue
		}
		for _, w := range trusted(p.road, lastTouches(p.walls)) {
			// прошёл дальше запомненной стенки и упёрся потом: там был не угол, а кто-то стоял
			wrong := slices.ContainsFunc(k.Walls, func(o Wall) bool { return o.Leg == w.Leg && w.Ms-o.Ms > wallSoon })
			if wrong || p.fresh && !expected(k.Walls, w.Leg, float64(w.Ms)) {
				k.Walls = append(slices.DeleteFunc(slices.Clone(k.Walls), func(o Wall) bool { return o.Leg == w.Leg }), w)
				ok = false
			}
		}
		if !ok {
			known[p.id], changed = k, true
		}
	}
	e.learnSlides()
	e.learn(true)
	e.passed = nil
	if changed {
		if err := save(e.store.wallsPath(), known); err != nil {
			e.note("Не смог запомнить упоры: " + err.Error())
		}
	}
}

// lastTouches оставляет на каждом отрезке последний упор: раз после прежних персонаж шёл дальше, стенки там нет.
func lastTouches(walls []Wall) (out []Wall) {
	for _, w := range walls {
		out = append(slices.DeleteFunc(out, func(o Wall) bool { return o.Leg == w.Leg }), w)
	}
	return out
}

// failed: дорога привела не туда. В следующий раз макрос отнесётся к упорам на ней наоборот:
// если терпел, то обойдёт, если обходил, то пойдёт строго по записи.
func (e *Engine) failed() {
	for _, p := range e.passed {
		if e.fails == nil {
			e.fails = map[string]int{}
		}
		if e.fails[p.id]++; e.fails[p.id] >= 2 && p.track != nil && p.track.known() { // может, запомнилось не то
			e.forget(p.id)
		}
	}
	e.learn(false)
	e.passed = nil
}

// --- обход ---

// slide идёт вперёд и вбок сразу, пока вперёд не станет свободно. most — сколько студов вбок самое большее.
// fwd и side — сколько прошёл вперёд и вбок, sure — движение было видно.
func (e *Engine) slide(ahead, aside []Key, most float64) (fwd, side float64, free, sure bool, err error) {
	if most < 1 {
		return 0, 0, false, true, nil
	}
	fx, fy := way(ahead)
	sx, sy := way(aside)
	if g := e.groundNow(camPitch); g != nil && g.bare(sx, sy) { // на полу одного цвета не видно, где препятствие кончилось
		return 0, 0, false, false, nil
	}
	keys := wayKeys(fx+sx, fy+sy)
	defer func() { // сколько прошёл на самом деле, по карте. Вдоль забора вперёд не пройдёшь, что бы там ни намерилось
		f := 0.0
		if free {
			f = fwd
		}
		e.went = e.went.add(rotated(spotXY{f*fx + side*sx, f*fy + side*sy}, e.yaw))
	}()
	defer func() {
		for _, k := range keys {
			e.press(k, false)
		}
	}()
	// Мерит от опорного снимка, а не от прошлого: так ошибки не складываются.
	base, last, baseF, baseS := e.groundNow(camPitch), e.walkTime(), 0.0, 0.0
	measure := func() bool {
		began := e.walkTime()
		img, now := e.groundNow(camPitch), e.walkTime()
		if now.Sub(began) > 400*time.Millisecond { // компьютер замер: снимок старый, а персонаж всё это время шёл
			return false
		}
		want := e.speed * now.Sub(last).Seconds()
		// Вдоль забора он идёт в 1.4 раза медленнее, но скорость могла вырасти, а меню об этом ещё не сказало. Дальше не искать:
		// цветы на поле посажены ровно, и земля похожа на себя через каждые несколько студов.
		along, over, ok := goneFrom(base, img, sx, sy, side-baseS, side-baseS+want)
		if !ok {
			return false // и время не сбрасывать: в следующий раз уйдёт ещё дальше
		}
		last = now
		x, y := sx*along+sy*over, sy*along-sx*over
		fwd, side = baseF+x*fx+y*fy, baseS+x*sx+y*sy
		if side-baseS > groundR*.4 {
			base, baseF, baseS = img, max(fwd, 0), side // назад он уехать не мог, это неточность
		}
		return true
	}
	for _, k := range keys {
		if err = e.press(k, true); err != nil {
			return
		}
	}
	blind, still := 0, 0
	for side < most && still < 3 && blind < 4 && fwd < 2.5 {
		wasF, wasS, from := fwd, side, last
		if err = e.sleep(time.Duration(min(.1, 3/e.pace()) * float64(time.Second))); err != nil {
			return
		}
		if !measure() { // пол одного цвета или пчёлы: сколько прошёл, не видно, но дальше, чем надо, вслепую не идти
			if blind++; side+e.speed*e.walkTime().Sub(last).Seconds()/math.Sqrt2 >= most {
				break
			}
			continue
		}
		blind = 0
		if math.Hypot(fwd-wasF, side-wasS) < e.speed*last.Sub(from).Seconds()/4 {
			still++
		} else {
			still = 0
		}
	}
	for _, k := range keys {
		if err = e.press(k, false); err != nil {
			return
		}
	}
	unseen := e.walkTime().Sub(last)
	if err = e.sleep(100 * time.Millisecond); err != nil {
		return
	}
	ok := measure()
	if !ok { // землю закрыли пчёлы, но всё это время он шёл вдоль забора наискосок
		side += e.speed * unseen.Seconds() / math.Sqrt2
	}
	return fwd, side, fwd > 1.5, ok, nil
}

// stuck вызывается каждый раз, когда персонаж застрял по дороге. helped — макрос обошёл препятствие сам.
func (e *Engine) stuck(stage int, helped bool) {
	how := "обошёл"
	if !helped {
		how = "не обошёл"
	}
	e.note(fmt.Sprintf("Застрял на этапе %d, %s", stage, how))
	e.set(func(s *State) { s.Stuck++ })
	e.mishap("stuck", helped, "")
}

// blocked решает, что делать с упором на дороге r. leg — номер последнего нажатия, since и ms — где персонаж встал и где
// запись сейчас. Отвечает, с какого места записи идти дальше.
func (e *Engine) blocked(r *Route, leg int, since, ms, base float64) (float64, error) {
	road := &e.passed[len(e.passed)-1]
	walls, known := e.roadKnown(r)
	alien := e.alien(r, leg, since)
	left, speed, next := e.room(r, walls, leg, since, base)
	if left < stuckMin {
		return ms, nil
	}
	if !alien && !e.unsure(r, leg, since) {
		return ms, nil // касание уже записано, и если дорога приведёт куда надо, оно запомнится
	}
	if !alien { // дорога ещё не изучена: это и нужная стенка, и камень перед поворотом. Камень узкий, его видно сбоку
		far, how, ok, err := e.around(e.walkKeys(func(k Key) bool { return e.held[k] }), left, next, Snag{}, peekWide)
		if !ok || err != nil {
			road.fresh = road.fresh || !walled(walls, leg) // похоже, стенка: если дорога приведёт куда надо, запомнить её
			return ms, err
		}
		road.walls = slices.DeleteFunc(road.walls, func(w Wall) bool { return w.Leg == leg })
		e.stuck(e.State().At, true)
		// Память дороги запомнит, что персонаж здесь стоял. Без записи об обходе она в следующий раз сочтёт это нужным упором.
		e.remember(r, leg, since, how, true)
		return since + far/speed, nil
	}
	e.keep("застрял.png")
	sample := e.lessonStart(r, leg, since)
	stage := e.State().At
	e.say("Упёрся, обхожу препятствие")
	e.note(fmt.Sprintf("Почему обхожу: %s. Место: %.1f с записи, нажатие %d", e.whyAlien(r, leg, since), since/1000, leg))
	snag := e.snag(r, leg, since)
	snag.doubt = !known && !e.beyond(r, leg, since) // а если от стенки дорога не дошла бы до конца, это точно не она
	if snag.people > 0 {
		e.note(fmt.Sprintf("Здесь застревали и другие, помог способ «%s», людей: %d. Начинаю с него", snag.Cure, snag.people))
	} else if snag.Times > 0 {
		e.note(fmt.Sprintf("Здесь уже застревал, раз: %d. %s", snag.Times, snag.plan()))
	}
	far, how, ok, err := e.around(e.walkKeys(func(k Key) bool { return e.held[k] }), left, next, snag, 0)
	if err != nil {
		return ms, err
	}
	e.lessonEnd(sample, how, far, ok)
	e.stuck(stage, ok)
	if ok {
		e.spill("обходил препятствие")
	}
	e.remember(r, leg, since, how, ok)
	if !ok {
		e.keep("не обошёл.png")
		// Обойти нельзя: скорее всего, это стенка, в которую упирался и человек. На изученной дороге так только перед самым поворотом
		if r.Back && !r.anywhere && (!known || !goesOn(r, leg, since)) {
			road.fresh = true
			e.note("Обойти нельзя, похоже, это стенка из записи. Иду от неё дальше по дороге")
			return ms, nil
		}
		return ms, errStuck
	}
	road.walls = slices.DeleteFunc(road.walls, func(w Wall) bool { return w.Leg == leg })
	e.say("Обошёл, иду дальше")
	return since + far/speed, nil
}

// whyAlien объясняет для журнала, почему этот упор не похож на нужную стенку.
func (e *Engine) whyAlien(r *Route, leg int, since float64) string {
	_, known := e.roadKnown(r)
	switch {
	case e.early == 1:
		return "по памяти дороги здесь свободно"
	case !known && goesOn(r, leg, since):
		return "по записи отсюда ещё долго идти прямо"
	case !known && e.beyond(r, leg, since):
		return "если повернуть здесь, дорога не дойдёт до угла"
	case known:
		return "раньше здесь было свободно"
	}
	return "в прошлый раз дорога сбилась"
}

// room — сколько студов дорога с этого места идёт туда же, с какой скоростью, студов за мс записи, и куда повернёт потом.
func (e *Engine) room(r *Route, walls []Wall, leg int, since, base float64) (left, speed float64, next []Key) {
	speed = paceAt(r.Haste, since, base) / 1000
	end, next := float64(r.Ms), []Key(nil)
	held := map[Key]bool{}
	for i, ev := range r.Events {
		if isWalk(ev.Key) {
			held[ev.Key] = ev.Down
		}
		if i <= leg {
			continue
		}
		if turnKey := ev.Key == KeyLeft || ev.Key == KeyRight; isWalk(ev.Key) || turnKey || ev.Key == KeyE || ev.Key == KeyWall {
			if end == float64(r.Ms) {
				end = float64(ev.Ms)
			}
			if turnKey {
				break
			}
			if next = e.walkKeys(func(k Key) bool { return held[k] }); len(next) > 0 && !slices.Equal(next, e.walkKeys(func(k Key) bool { return e.held[k] })) {
				break
			}
		}
	}
	for _, w := range walls { // дальше на этом отрезке нужный упор, за него идти нельзя
		if w.Leg == leg {
			end = min(end, float64(w.Ms))
		}
	}
	return (end - since) * speed, speed, next
}

// around обходит препятствие впереди и возвращается на ту же линию. keys — куда шёл, left — сколько студов ещё идти туда,
// next — куда дорога повернёт потом: с той стороны и пробует сначала. was — что здесь помогало и не помогало раньше.
// peek — если не 0, только заглянуть вбок на столько студов: не вышло — вернуться, где стоял.
// far — сколько прошёл вперёд, how — что помогло.
func (e *Engine) around(keys []Key, left float64, next []Key, was Snag, peek float64) (far float64, how Cure, ok bool, err error) {
	defer e.hitch("Обхожу препятствие")()
	e.tried = nil
	defer func() { // дальше дорога продолжается с теми же клавишами
		for _, k := range keys {
			if err == nil {
				err = e.press(k, true)
			}
		}
	}()
	dx, dy := way(keys)
	back := wayKeys(-dx, -dy)
	sides := map[float64][]Key{1: wayKeys(dy, -dx), -1: wayKeys(-dy, dx)}
	order := []float64{1, -1}
	if nx, ny := way(next); nx*dy-ny*dx < -.1 {
		order = []float64{-1, 1}
	}
	hop, from := !slices.Contains(was.Bad, byHop) && peek == 0, 0.0 // нужная стенка бывает и низкой, через неё не прыгать
	switch bad := func(s Cure) bool { return slices.Contains(was.Bad, s) }; {
	case was.Cure == byRight || was.Cure == byLeft:
		hop, from = false, was.Wide
		order = []float64{1, -1}
		if was.Cure == byLeft {
			order = []float64{-1, 1}
		}
	case bad(byRight) && !bad(byLeft):
		order = []float64{-1, 1}
	case bad(byLeft) && !bad(byRight):
		order = []float64{1, -1}
	}
	from = min(from, mostWide)
	lead := order[0] // если обходить пора шире, то с этой стороны
	off := 0.0       // на сколько студов правее своей линии
	for _, k := range []Key{KeyW, KeyA, KeyS, KeyD} {
		e.press(k, false)
	}
	land := e.groundNow(camPitch)
	start, plain := land.plate(), land != nil && land.bare(1, 0) && land.bare(0, 1)
	// check сверяет счёт с землёй, на которой он упёрся. На большой скорости и при лагах каждый шаг меряется неточно, а ошибки
	// складываются: у фургона на Sunflower он возвращался на 10-20 студов мимо своей линии.
	check := func() {
		want := spotXY{dx*far + dy*off, dy*far - dx*off}
		p := e.groundNow(camPitch).plate()
		if start == nil || p == nil || start.many < plateLeast || p.many < plateLeast || want.far(spotXY{}) > groundR {
			return
		}
		f := start.seek(p, want, checkWide)
		if f.brink && f.like >= markPlace { // нашёл на самом краю: посмотреть, не сходится ли дальше ещё лучше
			f = start.seek(p, f.at, checkWide)
		}
		if !f.place() || start.vague(p, want, f) || plain && f.at.far(want) > checkPlain {
			return
		}
		e.went = e.went.add(rotated(f.at.sub(want), e.yaw))
		far, off = f.at.x*dx+f.at.y*dy, f.at.x*dy-f.at.y*dx
	}
	forward := func(studs float64, hop bool) (bool, error) {
		studs = max(studs, 0)
		got, err := e.stride(keys, studs, hop)
		if far, off = far+got, off+e.drift; err == nil {
			check()
		}
		return got > studs-1, err
	}
	aside := func(to float64) error {
		for range 3 {
			s := math.Copysign(1, to-off)
			got, err := e.stride(sides[s], math.Abs(to-off), false)
			off += s * (got + e.guess) // вбок к препятствию не прижат: если землю не разобрать, верить клавишам
			if far -= s * e.drift; err != nil {
				return err
			}
			check()
			if s*(off-to) < overWalk+1 { // а дальше бывает, только если компьютер замер: тогда вернуться
				break
			}
		}
		return nil
	}
	// again проверяет по земле, что он вернулся туда, где стоял. Иначе дальше дорога пойдёт со сдвигом.
	again := func() error {
		for range 2 {
			p := e.groundNow(camPitch).plate()
			if start == nil || p == nil || start.many < plateLeast || p.many < plateLeast {
				return nil
			}
			f := start.seek(p, spotXY{}, markWide)
			sx, sy := way(sides[1])
			d := f.at.x*sx + f.at.y*sy
			if !f.ok() || sx != 0 && !f.sx || sy != 0 && !f.sy || math.Abs(d) < markEnd {
				return nil
			}
			off = d
			if err := aside(0); err != nil {
				return err
			}
		}
		return nil
	}
	if hop {
		e.tried = append(e.tried, string(byHop))
		for range 3 { // за одним низким забором бывает и второй
			was := far
			if _, err := forward(min(left-far, 9), true); err != nil { // невысокое можно перепрыгнуть
				return far, "", false, err
			}
			flown := e.guess
			if free, err := forward(min(left-far, 3), false); free || err != nil {
				if err == nil && math.Abs(off) > 1.5 { // в прыжке наискосок его унесло вдоль стенки
					err = aside(0)
				}
				if free { // значит, и в прыжке летел, а не бился в стенку
					far += flown
				}
				return far, byHop, free, err
			}
			e.went = e.went.sub(rotated(spotXY{dx * flown, dy * flown}, e.yaw)) // а этот бился
			if far-was < 2.5 {
				break
			}
		}
	}
	name := map[float64]Cure{1: byRight, -1: byLeft}
	// past зовётся, когда сбоку от препятствия стало свободно: пройти мимо него и вернуться на свою линию
	past := func(wide float64) (bool, error) {
		for {
			if err := aside(0); err != nil {
				return false, err
			}
			if math.Abs(off) < 1 || math.Abs(off) < 3 && far > 8 { // или на своей линии стенка: ближе не подойти
				if far < 1 { // только показалось, что свободно: стоит там же, где упёрся
					return false, nil
				}
				if far > left+1 { // обошёл с запасом, лишнее назад
					got, err := e.stride(back, far-left, false)
					if far -= got; err != nil {
						return false, err
					}
				}
				e.wide = wide
				return true, nil
			}
			if far > left+groundR {
				return false, nil
			}
			was := far
			if _, err := forward(4, false); err != nil || far-was < 1.5 { // короткий шаг бывает и от лага, а не от стенки
				return false, err
			}
		}
	}
	// Сначала скользит вдоль препятствия, нажимая и вперёд, и вбок: так он сам проваливается в первый же проход.
	shut, seen := map[float64]bool{}, true
	wides := []float64{9, 20, mostWide}
	if peek > 0 {
		wides = []float64{peek}
	}
	for _, wide := range wides {
		for _, s := range order {
			if shut[s] || s == lead && wide < from-1 { // уже известно, что с этой стороны надо обходить шире
				continue
			}
			e.tried = append(e.tried, fmt.Sprintf("%s до %.0f", name[s], wide))
			f, side, free, sure, err := e.slide(keys, sides[s], wide-off*s)
			if off += s * side; free { // а вдоль забора вперёд не пройдёшь, что бы там ни намерилось
				far += f
			}
			if err != nil {
				return far, "", false, err
			}
			check()
			if !sure { // землю не разобрать, мерить нечем
				shut, seen = map[float64]bool{1: true, -1: true}, false
				break
			}
			if !free {
				shut[s] = off*s < wide-1.5
				continue
			}
			w := math.Abs(off)
			if ok, err := past(w); ok || err != nil {
				return far, name[s], ok, err
			}
		}
	}
	if peek > 0 {
		if err = aside(0); err == nil {
			err = again()
		}
		return far, "", false, err
	}
	// Зажат с боков или земля не видна: отойти назад и пробовать шагами.
	for _, away := range []float64{0, 6, 12} {
		if was.doubt && (seen || !shut[1] || !shut[-1]) || !shut[1] && !shut[-1] { // если это может быть стенка, отходить незачем
			break
		}
		if away == 0 && seen {
			continue
		}
		// С одной стороны свободно, а пройти нельзя: зашёл в выемку, как между колёсами фургона у Sunflower, и край не пускает
		// обратно. Отойти и попробовать сначала с той стороны, куда не пускало.
		if shut[1] != shut[-1] && shut[-order[0]] {
			slices.Reverse(order)
		}
		start := far
		clear(shut)
		for _, wide := range []float64{4, 8, 14, 22} {
			for _, s := range order {
				if shut[s] || s == lead && wide < from-1 {
					continue
				}
				e.tried = append(e.tried, fmt.Sprintf("%s %.0f", name[s], wide))
				if d := far - start + away; away > 0 && d > 1 {
					got, err := e.stride(back, d, false)
					if far -= got; err != nil {
						return far, "", false, err
					}
				}
				if err := aside(s * wide); err != nil {
					return far, "", false, err
				}
				shut[s] = off*s < wide-1.5 // и сбоку стенка
				free, err := forward(4+max(0, start-far), false)
				if err != nil {
					return far, "", false, err
				}
				if free {
					if ok, err := past(wide); ok || err != nil {
						return far, name[s], ok, err
					}
				}
			}
			if shut[1] && shut[-1] {
				break
			}
		}
	}
	if err = aside(0); err == nil {
		err = again()
	}
	return far, "", false, err
}

const (
	strideOver  = 1.15 // скорость могла вырасти, а меню об этом ещё не сказало
	strideFirst = 50 * time.Millisecond
)

// stride проходит studs студов и отвечает, сколько прошёл на самом деле. Если упёрся, останавливается раньше.
// В конце он сверяет землю до и после: по отдельным шагам легко ошибиться, если персонаж прыгал или скользил вдоль стенки.
func (e *Engine) stride(keys []Key, studs float64, hop bool) (got float64, err error) {
	e.drift, e.guess = 0, 0
	if studs < .5 {
		return 0, nil
	}
	defer func() { // сколько прошёл на самом деле, по карте
		dx, dy := way(keys)
		far := got + e.guess
		e.went = e.went.add(rotated(spotXY{dx*far + dy*e.drift, dy*far - dx*e.drift}, e.yaw))
	}()
	seen := 0.0 // самый долгий взгляд на этом отрезке
	defer func() {
		for _, k := range keys {
			e.press(k, false)
		}
		e.gaze += (min(seen, .15) - e.gaze) / 3 // если компьютер задумался один раз, это скоро забудется
	}()
	dx, dy := way(keys)
	speed := e.pace()
	begin := e.walkTime()
	slow := func(look float64) bool { return look > .015 && !hop } // слабый компьютер: пока смотрит, уходит дальше, чем надо
	old, last, start := e.groundNow(camPitch), e.walkTime(), e.walkTime()
	seen = start.Sub(begin).Seconds()
	look, tail := max(seen, e.gaze), 1.5 // сколько занимает взгляд и сколько студов пройдено после последнего
	moving, first := !hop, old
	blind := 0.0 // сколько студов посчитано только по часам
	slid := 0.0  // на сколько ушёл вправо от своей линии
	// На полу одного цвета картинка под ногами одинаковая, стоит он или идёт. Там шаги считает по часам, а весь экран говорит,
	// шёл ли он вообще. Без этого 28 декабря в симуляции на красном спуске к Rose он шагал вперёд и думал, что стоит.
	whole, over := newWholeWalk(e, dx, dy), 0.0 // over — сколько лишнего могло быть в прошлом шаге, если он упёрся посреди него
	// clocked считает шаг want по часам. seen — сколько увидел по земле, если вообще увидел.
	clocked := func(want, seen float64) float64 {
		switch went, ok := whole.went(); {
		case !ok:
			blind += want
			return want
		case went:
			over = want - seen
			return want
		}
		back := over
		over = 0
		return -back
	}
	measure := func() float64 {
		img, now := e.groundNow(camPitch), e.walkTime()
		want := e.speed * now.Sub(last).Seconds()
		d, sure := shifted(old, img, dx, dy, want)
		if want > groundR && d > want/4 && d < want*.8 { // компьютер замер, и общей земли на снимках почти нет: такой ответ случаен
			sure = false
		}
		if !sure && dx != 0 && dy != 0 && want <= groundR*.7 { // наискосок вдоль стенки он скользит только в одну сторону
			var side float64
			if d, side, sure = gone(old, img, dx, dy, want); sure {
				slid += side
			}
		}
		most, bare := want/2, whole != nil && old.bare(dx, dy) // most — сколько он прошёл, если потом окажется, что упёрся
		if bare && sure && d < want*.8 {
			sure, most = false, max(d, 0)
		}
		switch {
		case sure:
			if over = 0; bare && !hop {
				whole.look()
			}
		case whole != nil && !hop:
			d = clocked(want, most)
		case moving || hop && now.Sub(start) > hopClear: // в прыжке весь экран едет, даже если он бьётся в стенку
			d = want // землю не разобрать, верим часам
			blind += want
		}
		if sure && want > 1 && d > want/2 {
			e.vigil.walks()
		}
		moving = d > want/4 || !hop
		old, last = img, now
		return d
	}
	for _, k := range keys {
		if err := e.press(k, true); err != nil {
			return 0, err
		}
	}
	if hop {
		if err := e.tap(KeySpace); err != nil {
			return 0, err
		}
	}
	if slow(look) {
		last = e.walkTime()
	}
	for still := 0; got < studs-.4 && still < 2; {
		if !slow(look) || (studs-got)/speed > 3*look+.1 {
			speed = e.pace()
		}
		if left := (studs-got)/speed - e.walkTime().Sub(last).Seconds(); slow(look) && left < 1.3*look+.03 { // последний кусок по часам
			if err := e.sleep(time.Duration(max(0, left) * float64(time.Second))); err != nil {
				return got, err
			}
			tail = max(tail, speed*e.walkTime().Sub(last).Seconds())
			break
		}
		d := time.Duration(min(.12, 5/speed, (studs-got)/speed) * float64(time.Second))
		if whole != nil && !hop && old == first && first.bare(dx, dy) { // сразу до стенки он ещё мог чуть дойти: решать по второму взгляду
			d = min(d, strideFirst)
		}
		if err := e.sleep(max(d, 20*time.Millisecond)); err != nil {
			return got, err
		}
		begin = e.walkTime()
		took := begin.Sub(last).Seconds()
		m := measure()
		seen = max(seen, last.Sub(begin).Seconds())
		look = max(look, seen)
		got += m
		switch {
		case m > speed*took/4 || hop && last.Sub(start) < feelJump+100*time.Millisecond:
			still = 0
		default:
			still++
		}
	}
	for _, k := range keys {
		e.press(k, false)
	}
	clock := speed * e.walkTime().Sub(start).Seconds() // дальше, чем успел бы дойти, персонаж уйти не мог, что бы ни намерилось
	rest := 100 * time.Millisecond
	if hop {
		rest = max(rest, start.Add(feelJump).Sub(e.walkTime()))
	}
	if err := e.sleep(rest); err != nil {
		return got, err
	}
	if hop && whole != nil { // до прыжка он стоял и сейчас стоит. В полёте едет весь экран, а теперь видно, сдвинулся ли он вообще
		if went, ok := whole.went(); ok && !went {
			return 0, nil
		}
	}
	if img := e.groundNow(camPitch); img != nil { // остановился не сразу
		switch d, sure := shifted(old, img, dx, dy, tail); {
		case sure && (whole == nil || d >= tail*.8 || !old.bare(dx, dy)):
			got += d
		case tail > 1.5 && whole != nil && !hop:
			got += clocked(tail, 0)
		case tail > 1.5:
			got, blind = got+tail, blind+tail
		}
		if far := max(studs, got); far <= groundR*.7 && (whole == nil || !first.bare(dx, dy) && !img.bare(dx, dy)) { // если компьютер замер посреди шага, персонаж ушёл дальше, и на прошлых снимках уже другая земля
			if along, side, sure := gone(first, img, dx, dy, far); sure && along <= clock*strideOver+1 {
				if math.Abs(along-got) > groundTwin/2 { // цветы стоят ровно через 4 студа, и земля там похожа на себя: верить шагам
					_, _, there := goneBest(first, img, dx, dy, along, along/1.2)
					if u, v, like := goneBest(first, img, dx, dy, got, got/1.2); like >= groundSure && like > there-groundGap {
						along, side = u, v
					}
				}
				got, e.drift = along, side
				return got, nil
			}
		}
	}
	if got > clock*strideOver+1 {
		got, blind = clock, min(blind, clock)
	}
	e.drift = slid
	if blind > got/2 { // почти весь путь на веру: столько персонаж, может быть, и не прошёл
		got, e.guess = got-blind, blind
	}
	return max(got, 0), nil
}

// wholeWalk по всему экрану решает, шёл ли персонаж. Нужен там, где пол одного цвета.
type wholeWalk struct {
	e      *Engine
	dx, dy float64
	last   *ground
}

func newWholeWalk(e *Engine, dx, dy float64) *wholeWalk {
	w := &wholeWalk{e: e, dx: dx, dy: dy}
	if w.look(); w.last == nil {
		return nil
	}
	return w
}

// look: сравнивать дальше с этим снимком.
func (w *wholeWalk) look() { w.last = w.e.wholeGround(camPitch) }

// went: сошёл ли персонаж с места после прошлого снимка. ok = false — на экране не за что зацепиться.
func (w *wholeWalk) went() (went, ok bool) {
	was := w.last
	w.look()
	img := w.last
	if img == nil || was == nil || img.eye != was.eye {
		return true, false
	}
	part, n := was.held(img, w.dx, w.dy, 0, true)
	return part < wholeFixed, n >= wholeFew
}

// bare: на этой земле почти нет рисунка, по которому видно ход в сторону (dx, dy).
func (g *ground) bare(dx, dy float64) bool {
	_, n := g.stays(g, dx, dy, 0)
	return n < groundBare
}

// rooted: персонаж стоит, хотя вокруг летают пчёлы и шары и картинка поменялась. Земля должна быть больше похожа
// на саму себя на том же месте, чем после любого сдвига.
func rooted(from []groundDot, b *ground, same, want float64) bool {
	for _, r := range []float64{want, 3, 1.5} {
		for a := 0.0; a < 8; a++ {
			sin, cos := math.Sincos(a * math.Pi / 4)
			if sameGround(from, b.dots(sin*r, cos*r)) > same-groundRoot {
				return false
			}
		}
	}
	return true
}

// gone — где персонаж оказался между двумя снимками, на которых он стоит: вперёд по ходу (dx, dy) и вправо от хода.
func gone(a, b *ground, dx, dy, far float64) (along, side float64, sure bool) {
	return goneFrom(a, b, dx, dy, 0, far)
}

// goneFrom — то же, но уже известно, что от a он ушёл не меньше чем на least: назад вдоль забора не едут. Без этого земля
// обманывает: цветы стоят через каждые 4 студа, и 6 студов вперёд выглядят как 2 назад.
func goneFrom(a, b *ground, dx, dy, least, far float64) (along, side float64, sure bool) {
	if a == nil || b == nil || a.eye != b.eye {
		return 0, 0, false
	}
	along, side, like := goneBest(a, b, dx, dy, least, far)
	if like > .97 && along == 0 && side == 0 {
		return 0, 0, true
	}
	if like < groundSure || math.Hypot(along, side) < min(far/4, 1) && !a.fixed(b, dx, dy, min(far/4, 1)) {
		return 0, 0, false
	}
	return along, side, true
}

// goneBest ищет, на сколько b ушёл от a: вдоль (dx, dy) от least до far студов и вбок. like — насколько земля сошлась.
func goneBest(a, b *ground, dx, dy, least, far float64) (along, side, like float64) {
	from := a.dots(0, 0)
	look := func(u, v float64) float64 { return sameGround(from, b.dots(-dx*u-dy*v, -dy*u+dx*v)) }
	const step = .9
	low := least - 2*step
	if low <= 0 {
		if like = look(0, 0); like > .97 {
			return 0, 0, like
		}
	}
	try := func(u, v float64) {
		if x := look(u, v); x > like {
			like, along, side = x, u, v
		}
	}
	wide := 3.0
	if dx != 0 && dy != 0 { // наискосок вдоль стенки уносит вбок на столько же, на сколько вперёд
		wide = max(wide, math.Ceil(far*.8/step))
	}
	for u := low; u <= far*1.2+1.5; u += step {
		for v := -wide * step; v <= (wide+.1)*step; v += step {
			try(u, v)
		}
	}
	for _, d := range []float64{.45, .25} {
		u, v := along, side
		for _, q := range [][2]float64{{d, 0}, {-d, 0}, {0, d}, {0, -d}} {
			try(u+q[0], v+q[1])
		}
	}
	return along, side, like
}

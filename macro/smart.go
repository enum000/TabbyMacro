package main

import (
	"math"
	"slices"
	"time"
)

// Умный рисунок. Готовых углов у него нет: каждый раз макрос выбирает, куда идти дальше. Он помнит, где на поле давно
// не был (там отросла пыльца) и где в последнее время чаще появлялись токены, и держится в круге вокруг спринклера,
// потому что рядом с ним цветы отрастают быстрее всего.

const (
	wiseCell  = 4.0  // цветок в игре занимает 4 студа
	wiseReach = 5.0  // докуда достаёт инструмент
	wiseGrow  = 15.0 // за столько секунд цветы заметно отрастают
	wiseWarm  = 20.0 // столько секунд помнит, где появлялись токены
	wiseMost  = 27.0 // самый слабый спринклер поливает на 7 цветков вокруг себя
	wiseAhead = 3    // на сколько углов вперёд загадывает
	wiseDist  = 4    // спринклер дальше этого от середины не ставит: в углу поля умному почти негде ходить
)

func wiseRound(size int) float64 { return min(wiseMost, 8+4*float64(size)) }

// wise — что макрос помнит о поле. Середина в спринклере, координаты те же, что у gatherer.
type wise struct {
	mx, my float64 // пока стоит Precise Mark, ходит вокруг неё, а не вокруг спринклера
	mr     float64
	r      float64 // дальше этого от спринклера не ходить
	n      int     // клеток от середины до края
	been   []float64
	warm   []float64
	at     []float64 // когда считалось warm
	ok     func(x, y float64) bool
}

func newWise(r float64, ok func(x, y float64) bool) *wise {
	w := &wise{r: r, n: int(math.Ceil((r + tokMargin + targetFar) / wiseCell)), ok: ok}
	all := (2*w.n + 1) * (2*w.n + 1)
	w.been, w.warm, w.at = make([]float64, all), make([]float64, all), make([]float64, all)
	for i := range w.been {
		w.been[i] = math.Inf(-1)
	}
	return w
}

func (w *wise) spot(i int) (x, y float64) {
	k := 2*w.n + 1
	return float64(i%k-w.n) * wiseCell, float64(i/k-w.n) * wiseCell
}

func (w *wise) cell(x, y float64) int {
	i, j := int(math.Round(x/wiseCell)), int(math.Round(y/wiseCell))
	if max(abs(i), abs(j)) > w.n {
		return -1
	}
	return (j+w.n)*(2*w.n+1) + i + w.n
}

// near зовёт f для клеток не дальше d.
func (w *wise) near(x, y, d float64, f func(i int)) {
	k := math.Ceil(d / wiseCell)
	for a := -k; a <= k; a++ {
		for b := -k; b <= k; b++ {
			if i := w.cell(x+a*wiseCell, y+b*wiseCell); i >= 0 {
				if u, v := w.spot(i); math.Hypot(u-x, v-y) <= d {
					f(i)
				}
			}
		}
	}
}

// step: персонаж сейчас в (x, y) и собирает пыльцу вокруг себя.
func (w *wise) step(x, y, now float64) {
	w.near(x, y, wiseReach, func(i int) { w.been[i] = now })
}

// spawn: в (x, y) появился токен.
func (w *wise) spawn(x, y, now float64) {
	w.near(x, y, 2*wiseCell, func(i int) {
		w.warm[i], w.at[i] = w.heat(i, now)+1, now
	})
}

func (w *wise) heat(i int, now float64) float64 {
	return w.warm[i] * math.Exp((w.at[i]-now)/wiseWarm)
}

// off — насколько место далеко от середины круга, в котором макрос ходит: 1 на самом его краю.
func (w *wise) off(x, y float64) float64 {
	if w.mr > 0 {
		return math.Hypot(x-w.mx, y-w.my) / w.mr
	}
	return math.Hypot(x, y) / w.r
}

// worth — сколько пользы в клетке: отросшая пыльца, которой у спринклера больше, и токены.
func (w *wise) worth(i int, been, now, most float64) float64 {
	x, y := w.spot(i)
	k := w.off(x, y)
	if k > 1.3 {
		return 0
	}
	v := (1 - math.Exp((been-now)/wiseGrow)) * (1 - .45*k*k)
	if most > 0 {
		v += .5 * w.heat(i, now) / most
	}
	return v
}

// plan — следующие углы, начиная из (x, y). Каждый выбирается так, чтобы за секунду ходьбы пройти побольше хороших клеток.
func (w *wise) plan(x, y, dx, dy, pace, now float64) []stop {
	most := 0.0
	for i := range w.warm {
		most = max(most, w.heat(i, now))
	}
	been := slices.Clone(w.been)
	var out []stop
	seen := make([]int, len(been)) // чтобы одну клетку на отрезке не посчитать дважды
	mark := 0
	for range wiseAhead {
		best, bx, by := math.Inf(-1), 0.0, 0.0
		for i := range been {
			u, v := w.spot(i)
			far := math.Hypot(u-x, v-y)
			if w.off(u, v) > 1 || far < 7 || far > 30 || !w.ok(u, v) {
				continue
			}
			mark++
			sum := 0.0
			for s := wiseCell; s < far+wiseCell; s += wiseCell {
				k := min(1, s/far)
				w.near(x+(u-x)*k, y+(v-y)*k, wiseReach, func(c int) {
					if seen[c] != mark {
						seen[c] = mark
						sum += w.worth(c, been[c], now, most)
					}
				})
			}
			way := eightFar(spotXY{x, y}, spotXY{u, v})/pace + .25
			if dx*(u-x)+dy*(v-y) < 0 { // разворот на месте: по этой земле он только что прошёл
				way += .25
			}
			if q := sum / way; q > best {
				best, bx, by = q, u, v
			}
		}
		if math.IsInf(best, -1) { // со всех сторон зоны: вернуться к спринклеру или к метке
			if w.mr > 0 {
				return append(out, stop{w.mx, w.my, 0})
			}
			return append(out, stop{0, 0, 0})
		}
		far := math.Hypot(bx-x, by-y)
		now += far / pace
		for s := 0.0; s < far+wiseCell; s += wiseCell {
			k := min(1, s/far)
			w.near(x+(bx-x)*k, y+(by-y)*k, wiseReach, func(c int) { been[c] = now })
		}
		dx, dy = (bx-x)/far, (by-y)/far
		x, y = bx, by
		out = append(out, stop{x, y, 0})
	}
	return out
}

func (c Config) smart(field string) bool {
	if p := c.PerField[field].Pattern; p != "" {
		return p == "smart"
	}
	return c.Pattern == "smart"
}

// natroRim: столько студов до края поля на каждую миллисекунду ходьбы из natroFields.
const natroRim = .018

// rim — края поля от места, где персонаж начинает фармить. nil — неизвестно.
func (c Config) rim(field string) *plot {
	if _, ok := natroFields[field]; !natroOnly || !ok {
		return nil
	}
	f := c.natroSet(field)
	at := f.stand()
	w, l := f.wide*natroRim, f.long*natroRim
	return &plot{-w - at.x, -l - at.y, w - at.x, l - at.y}
}

// indoors придвигает углы рисунка, которые вышли за край поля. За краем пыльцы нет, и макрос принимал это за гибель
// персонажа. Упоры в забор сбивали и счёт шагов: на карте он ошибался до 50 студов, теперь до 30.
func (h *gatherer) indoors(path []stop) []stop {
	if h.rim == nil {
		return path
	}
	for i, s := range path {
		p := h.rim.in(spotXY{s.x, s.y})
		path[i].x, path[i].y = p.x, p.y
	}
	return path
}

// ponder включает умный рисунок. Ходит только по полю и не заходит в зоны.
func (h *gatherer) ponder(size int) {
	r := wiseRound(size)
	g := h.fence.spot
	var area plot
	fits := false
	if g != nil && !natroOnly {
		if area, fits = theMap().field(g.name); fits {
			area = area.grow(-3)
			fits = area.has(g.land)
		}
	}
	var rim *plot
	if natroOnly { // размеры поля берутся у Natro, а не с карты
		rim = h.e.Config().rim(h.field)
	}
	h.left, h.top = max(14, r+tokMargin), max(14, r+tokMargin)
	h.wise = newWise(r, func(x, y float64) bool {
		if rim != nil && !rim.has(spotXY{x, y}) {
			return false
		}
		if g == nil {
			return true
		}
		p := g.onMap(spotXY{x, y})
		if fits && !area.has(p) {
			return false
		}
		return !slices.ContainsFunc(h.fence.blocks, func(b plot) bool { return b.has(p) })
	})
}

func (h *gatherer) clock() float64 { return h.last.Sub(h.born).Seconds() }

// ahead — путь умного рисунка: откуда вышел, а дальше следующие углы.
func (h *gatherer) ahead() []stop {
	h.wise.mx, h.wise.my, h.wise.mr = h.mark.x, h.mark.y, 0
	if h.e.g.Now().Before(h.mark.until) {
		h.wise.mr = preciseWide - 3
	}
	path := append([]stop{{h.x, h.y, 0}}, h.wise.plan(h.x, h.y, h.dx, h.dy, h.e.pace(), h.clock())...)
	if math.Hypot(path[1].x-h.x, path[1].y-h.y) < 4.5 { // идти некуда: постоять и посмотреть снова
		path[1].wait = 200 * time.Millisecond
	}
	return path
}

// --- в каком порядке собирать ---

const (
	runMost = 8 // сколько ближних токенов прикидывает
	runDeep = 4 // и сколько подряд
)

// chain — какой токен взять первым, чтобы по дороге к главному собрать побольше за каждую секунду.
// К главному макрос при этом обязан успеть.
func (h *gatherer) chain(spare, hold, most float64) *prey {
	c, pace := h.aim, h.e.pace()
	type near struct {
		p         *prey
		way, left float64
	}
	var all []near
	now := h.e.g.Now()
	for _, p := range h.list {
		if p == c || p.ring() {
			continue
		}
		if way, ok := h.reach(p); ok {
			all = append(all, near{p, way, (tokenKinds[p.kind()].life - now.Sub(p.since)).Seconds() + 1})
		}
	}
	slices.SortFunc(all, func(a, b near) int { return int(math.Copysign(1, a.way-b.way)) })
	all = all[:min(len(all), runMost)]
	end := func(x, y float64) float64 { return max(0, math.Hypot(c.x-x, c.y-y)-hold) }
	straight := end(h.x, h.y)
	var out *prey
	best := 0.0
	used := 0
	var step func(from *prey, x, y, run, sum float64, deep int)
	step = func(from *prey, x, y, run, sum float64, deep int) {
		if from != nil {
			if all := run + end(x, y); all/pace < spare && all-straight < most {
				v := (sum + 1.5) / (all/pace + .3)
				if from == h.goal { // не мечется между почти одинаковыми
					v *= 1.08
				}
				if v > best {
					best, out = v, from
				}
			}
		}
		if deep == runDeep {
			return
		}
		for i, q := range all {
			if used>>i&1 != 0 {
				continue
			}
			to := run + max(0, math.Hypot(q.p.x-x, q.p.y-y)-tokReach)
			if to/pace > q.left || (to+end(q.p.x, q.p.y))/pace >= spare || to+end(q.p.x, q.p.y)-straight >= most {
				continue
			}
			first := from
			if first == nil {
				first = q.p
			}
			worth := 1.0
			if h.level(q.p) == tokNear {
				worth = .6
			}
			used |= 1 << i
			step(first, q.p.x, q.p.y, to, sum+worth, deep+1)
			used &^= 1 << i
		}
	}
	step(nil, h.x, h.y, 0, 0, 0)
	return out
}

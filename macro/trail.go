package main

import (
	"image"
	"math"
	"slices"
	"sync"
	"time"
)

// Линия к токену поверх игры. Макрос знает, куда побежит, и знает, как стоит камера, поэтому может положить линию прямо
// на землю: она начинается у ног персонажа, сужается вдаль и сворачивает там, где свернёт он. Видна она только на поле и
// только пока макрос бежит за токеном. Здесь считается, где линия лежит и как выглядит, а показывает её trail_windows.go.

const (
	trailAhead = 45.0 // на сколько студов вперёд показывать
	trailTail  = 16.0 // на последних линия тает, а до них плотная и чёткая
	trailWide  = 1.0  // половина ширины
	trailEdge  = .24  // тёмная кромка
	trailStep  = 6.5  // через сколько студов стрелки
	trailRun   = 9.0  // с какой скоростью они бегут вперёд от персонажа
	trailStale = 250 * time.Millisecond
	trailLag   = 50 * time.Millisecond // от нажатия до картинки на экране: игра показывает персонажа чуть позже, чем он пошёл
	trailCalm  = .12                   // за сколько секунд линия плавно догоняет поправку
	trailGrow  = .12                   // за сколько вырастает линия к новому токену
)

type spotXY struct{ x, y float64 }

// trailPoint — место, где дорога сворачивает.
type trailPoint struct {
	spotXY
	ms  float64 // когда персонаж здесь по записи
	far float64 // сколько до этого прошёл
	yaw int     // как камера повёрнута дальше
	air bool    // дальше полёт
	cut bool    // дальше линии нет: выстрел из пушки
}

type trailRoad struct {
	pts  []trailPoint
	ends []int // точки, где стоит круг: пушка и конец дороги
}

// newTrailRoad превращает нажатия в дорогу. base — обычная скорость, walls — где персонаж упирается и дальше не идёт.
func newTrailRoad(r *Route, base float64, walls []Wall) *trailRoad {
	t := &trailRoad{}
	air := flights(r.Events)
	times := []float64{0, float64(r.Ms)}
	for _, ev := range r.Events {
		times = append(times, float64(ev.Ms))
	}
	for _, p := range r.Haste {
		times = append(times, float64(p.Ms))
	}
	for _, w := range walls {
		times = append(times, float64(w.Ms))
	}
	for _, s := range air {
		times = append(times, s.from, min(s.to, float64(r.Ms))) // полёт без посадки в записи длится до её конца
	}
	slices.Sort(times)
	times = slices.Compact(times)

	held := map[Key]bool{}
	at, far, yaw, leg, n := spotXY{}, 0.0, 0, 0, 0
	cannon := false
	for i, ms := range times {
		fired := false
		for ; n < len(r.Events) && float64(r.Events[n].Ms) <= ms; n++ {
			switch ev := r.Events[n]; {
			case isWalk(ev.Key):
				held[ev.Key], leg = ev.Down, n
			case ev.Key == KeyLeft && ev.Down:
				yaw--
			case ev.Key == KeyRight && ev.Down:
				yaw++
			case ev.Key == KeyE && ev.Down && r.Hive == 0 && !r.Back && !cannon:
				cannon, fired = true, true
			}
		}
		p := trailPoint{at, ms, far, yaw, flying(air, ms), fired}
		if fired {
			t.ends = append(t.ends, len(t.pts))
		}
		t.pts = append(t.pts, p)
		if i+1 == len(times) {
			break
		}
		var keys []Key
		for k, on := range held {
			if on {
				keys = append(keys, k)
			}
		}
		dx, dy := way(keys)
		if len(keys) == 1 && slices.ContainsFunc(walls, func(w Wall) bool { return w.Leg == leg && float64(w.Ms) <= ms }) {
			dx, dy = 0, 0
		}
		d := (times[i+1] - ms) / 1000 * paceAt(r.Haste, ms, base)
		dx, dy = spin(dx, dy, yaw)
		at, far = spotXY{at.x + dx*d, at.y + dy*d}, far+math.Hypot(dx, dy)*d
	}
	t.ends = append(t.ends, len(t.pts)-1)
	return t
}

// where — где персонаж в эту минуту записи: перед какой точкой, само место и сколько прошёл.
func (t *trailRoad) where(ms float64) (next int, at spotXY, far float64) {
	next, _ = slices.BinarySearchFunc(t.pts, ms, func(p trailPoint, v float64) int {
		if p.ms <= v {
			return -1
		}
		return 1
	})
	if next == 0 {
		return 1, t.pts[0].spotXY, 0
	}
	a := t.pts[next-1]
	if next == len(t.pts) {
		return next, a.spotXY, a.far
	}
	b := t.pts[next]
	k := (ms - a.ms) / (b.ms - a.ms)
	return next, spotXY{a.x + (b.x-a.x)*k, a.y + (b.y-a.y)*k}, a.far + (b.far-a.far)*k
}

// trailRing — круг вокруг токена, а точки линии так, как их видит камера: вправо и вперёд от персонажа.
type trailRing struct {
	spotXY
	r float64
}

type trailView struct {
	pitch float64
	pts   []spotXY
	ring  *trailRing
}

func (v trailView) empty() bool { return len(v.pts) == 0 && v.ring == nil }

// foresee — как персонаж побежит к токену. Он умеет ходить только в восемь сторон и сворачивает, когда цель заметно ушла
// вбок, поэтому это не прямая. (dx, dy) — куда он идёт сейчас. Правила те же, что у gatherer.walk.
func foresee(at spotXY, dx, dy float64, to spotXY) (out []spotXY) {
	for gone := 0.0; gone < trailAhead; {
		v := to.sub(at)
		far := math.Hypot(v.x, v.y)
		if far < 1 {
			break
		}
		want := math.Atan2(v.x, v.y)
		if dx == 0 && dy == 0 || math.Abs(math.Remainder(want-math.Atan2(dx, dy), 2*math.Pi)) >= walkOff {
			dx, dy = math.Sincos(math.Round(want/(math.Pi/4)) * math.Pi / 4)
			if gone > 0 {
				out = append(out, at)
			}
		}
		step := min(.5, max(.1, far-.9))
		at, gone = at.add(spotXY{dx, dy}.times(step)), gone+step
	}
	return out
}

// --- что сейчас показывать ---

// trailStepAt — где персонаж был в одно мгновение. На дороге x — мс записи, на поле x и y — студы от середины.
type trailStepAt struct {
	at     time.Time
	x, y   float64
	vx, vy float64 // сколько проходит за секунду
}

// trailField — что макрос собирается делать на поле. Всё в студах от середины, поэтому лежит на земле и вместе с персонажем не ездит.
type trailField struct {
	yaw   int
	pitch float64
	chase []spotXY // где свернёт по дороге к токену
	id    any      // за каким токеном бежит, nil — просто ходит, и показывать нечего
	goal  spotXY
	r     float64
}

// trail — то, что макрос рассказывает о своём пути. Пишет рабочий поток, читает окно.
type trail struct {
	mu    sync.Mutex
	here  *locator // заодно карта узнаёт, где персонаж
	road  *trailRoad
	field trailField
	steps []trailStepAt // последние мгновения, свежие в конце

	// что показано сейчас: само место, которое макрос всё время поправляет, прыгает, а линия догоняет его плавно
	on    bool
	at    time.Time
	x, y  float64
	id    any
	goal  spotXY
	since time.Time
}

func (t *trail) clear() {
	t.road, t.field, t.steps, t.on, t.id = nil, trailField{}, t.steps[:0], false, nil
}

func (t *trail) start(r *Route, base float64, walls []Wall) {
	road := newTrailRoad(r, base, walls)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.clear()
	t.road = road
}

// touch: персонаж упёрся там, где и должен. Дальше в эту сторону он не идёт, и линии там делать нечего.
func (t *trail) touch(r *Route, base float64, walls []Wall) {
	road := newTrailRoad(r, base, walls)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.road = road
}

func (t *trail) step(s trailStepAt) {
	if len(t.steps) == 16 {
		t.steps = t.steps[:copy(t.steps, t.steps[1:])]
	}
	t.steps = append(t.steps, s)
}

// move — где он на дороге: мс записи и сколько их проходит за мс.
func (t *trail) move(now time.Time, pos, rate float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.step(trailStepAt{now, pos, 0, rate * 1000, 0})
	if t.here != nil {
		t.here.move(now, pos)
	}
}

// farm — где он на поле, куда и как быстро идёт.
func (t *trail) farm(s trailStepAt, f trailField) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.road != nil || f.yaw != t.field.yaw || f.pitch != t.field.pitch {
		t.clear()
	}
	t.field = f
	t.step(s)
	if t.here != nil {
		t.here.farm(s.at, s.x, s.y, f.yaw)
	}
}

func (t *trail) stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.clear()
}

// where — где персонаж был в это время.
func (t *trail) where(at time.Time) trailStepAt {
	n := len(t.steps) - 1
	for n > 0 && t.steps[n].at.After(at) {
		n--
	}
	s := t.steps[n]
	d := at.Sub(s.at).Seconds()
	if d <= 0 {
		return s
	}
	if n+1 < len(t.steps) {
		e := t.steps[n+1]
		k := d / e.at.Sub(s.at).Seconds()
		s.x, s.y = s.x+(e.x-s.x)*k, s.y+(e.y-s.y)*k
		return s
	}
	s.x, s.y = s.x+s.vx*d, s.y+s.vy*d
	return s
}

// view — что показать прямо сейчас. Если макрос давно ничего не говорил (пауза, обход, поиск пушки), линии нет:
// лучше никакой, чем нарисованная не там. На дорогах её тоже нет: она только для поля.
func (t *trail) view(now time.Time) trailView {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.road != nil || len(t.steps) == 0 || now.Sub(t.steps[len(t.steps)-1].at) > trailStale {
		t.on = false
		return trailView{}
	}
	s := t.where(now.Add(-trailLag))
	const far = 6.0 // дальше этого поправку не сгладить, линия сразу встаёт на место
	dt := now.Sub(t.at).Seconds()
	x, y := t.x+s.vx*dt, t.y+s.vy*dt
	calm := 1 - math.Exp(-dt/trailCalm)
	if !t.on || dt < 0 || math.Hypot(s.x-x, s.y-y) > far {
		x, y = s.x, s.y
	}
	fresh := !t.on
	t.on, t.at, t.x, t.y = true, now, x+(s.x-x)*calm, y+(s.y-y)*calm
	f := &t.field
	if f.id != t.id || fresh {
		t.id, t.goal, t.since = f.id, f.goal, now
	}
	t.goal.x, t.goal.y = t.goal.x+(f.goal.x-t.goal.x)*calm, t.goal.y+(f.goal.y-t.goal.y)*calm
	see := func(p spotXY) spotXY {
		r, a := spin(p.x-t.x, p.y-t.y, -f.yaw)
		return spotXY{r, a}
	}
	if f.id == nil {
		return trailView{}
	}
	q := see(t.goal)
	v := trailView{pitch: f.pitch, ring: &trailRing{q, f.r}}
	run := []spotXY{{}}
	for _, p := range f.chase {
		run = append(run, see(p))
	}
	run = append(run, q)
	long := 0.0
	for i := 1; i < len(run); i++ {
		long += run[i].far(run[i-1])
	}
	if long = (long - f.r - trailWide*.6) * smooth(0, trailGrow, now.Sub(t.since).Seconds()); long > .1 {
		v.pts = shorten(run, long)
	}
	return v
}

// shorten оставляет от линии первые long студов.
func shorten(pts []spotXY, long float64) []spotXY {
	for i := 1; i < len(pts); i++ {
		if d := pts[i].far(pts[i-1]); d < long {
			long -= d
		} else {
			return append(pts[:i:i], pts[i-1].to(pts[i], long/max(1e-6, d)))
		}
	}
	return pts
}

// trail показывает на поле дорогу к токену.
func (h *gatherer) trail() {
	f := trailField{yaw: h.yaw, pitch: h.lens(image.Point{}).pitch}
	if g := h.goal; g != nil {
		f.id, f.goal, f.r = g, spotXY{g.x, g.y}, 2.2
		if g.ring() {
			f.r = ringHold(g.kind())
		}
		f.chase = foresee(spotXY{h.x, h.y}, h.dx, h.dy, f.goal)
	}
	pace := h.e.speed
	h.e.trail.farm(trailStepAt{h.last, h.x, h.y, h.dx * pace, h.dy * pace}, f)
}

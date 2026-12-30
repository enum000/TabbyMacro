package main

import (
	"fmt"
	"math"
	"slices"
)

// Полёт из красной пушки. Пока персонаж летит, компьютер может подвиснуть, и парашют раскрывается позже, чем при записи: за
// 0.3 секунды из пушки улетаешь на 90 студов. Макрос знает, на сколько опоздал, поэтому знает и куда его унесло, и
// возвращает это рулением: одни повороты держит дольше, другие короче. Если ничего не опоздало, полёт не меняется.

const (
	glideSpeed = 80.0 // студов в секунду на парашюте
	flyLate    = 30.0 // мс: такое опоздание бывает всегда
	flyFix     = 5.0  // на столько студов не поправлять
	flyCut     = .85  // какую часть поворота можно отнять
	flyWalk    = 60.0 // столько можно дойти пешком после приземления
	flyLow     = 150  // мс: если парашют опоздал на столько, персонаж теряет высоту и садится раньше, не долетев до поля
)

// cannonSpeed — куда и как быстро летит персонаж до парашюта, если смотреть, как после ресета. Подобрано по записанным полётам.
var cannonSpeed = spotXY{-151, -258}

type glider struct {
	taps int
	fly  bool   // вылетел из пушки
	open bool   // парашют раскрыт
	owe  spotXY // куда и на сколько его надо вернуть
	most float64
	late float64 // на сколько мс опоздал парашют
}

// fired: пушка выстрелила.
func (g *glider) fired() { *g = glider{fly: true} }

// did: событие i случилось на late мс позже, чем надо. was и now — нажатая ходьба до него и после. Отвечает, на сколько
// сдвинуть отметку дороги, чтобы следующий отрезок стал короче или длиннее.
func (g *glider) did(r *Route, i int, late float64, was, now []Key) float64 {
	ev := r.Events[i]
	if !g.fly || late < 0 {
		return 0
	}
	if late < flyLate {
		late = 0
	}
	yaw := turns(r.Events[:i+1])
	glide := func(keys []Key) spotXY {
		dx, dy := way(keys)
		return rotated(spotXY{dx, dy}, yaw).times(glideSpeed)
	}
	switch {
	case ev.Key == KeySpace && ev.Down:
		if g.taps++; g.taps == 2 {
			g.open, g.late = true, late
			g.owe = g.owe.add(glide(now).sub(cannonSpeed).times(late / 1000))
		} else if g.taps > 2 { // парашют закрыт, дальше падает
			g.fly, g.open = false, false
		}
	case isWalk(ev.Key) && g.open:
		g.owe = g.owe.add(glide(now).sub(glide(was)).times(late / 1000))
	}
	g.most = max(g.most, g.owe.far(spotXY{}))
	if !g.open || i+1 >= len(r.Events) || len(now) == 0 || g.owe.far(spotXY{}) < flyFix {
		return 0
	}
	v := glide(now)
	n := (g.owe.x*v.x + g.owe.y*v.y) / glideSpeed // сколько ещё надо пролететь в эту сторону
	if math.Abs(n) < flyFix {
		return 0
	}
	ms := max(n/glideSpeed*1000, -flyCut*float64(r.Events[i+1].Ms-ev.Ms))
	g.owe = g.owe.sub(v.times(ms / 1000))
	return -ms
}

// landing доходит пешком то, что не вышло вернуть в полёте.
func (e *Engine) landing(g *glider, r *Route) error {
	left := g.owe.far(spotXY{})
	e.fell = spotXY{}
	if g.late > flyLow {
		e.fell = lastGlide(r)
	}
	if g.most < 2*flyFix {
		return nil
	}
	e.note(fmt.Sprintf("Компьютер подвис в полёте: унесло бы на %.0f студов, поправил, осталось %.0f", g.most, left))
	if left < 2*flyFix || left > flyWalk {
		return nil
	}
	_, err := e.goBy(rotated(g.owe, -turns(r.Events)))
	return err
}

// lastGlide — в какую сторону от камеры персонаж летел перед самой посадкой. Если он сел раньше, поле там.
func lastGlide(r *Route) (to spotXY) {
	air := flights(r.Events)
	down := map[Key]bool{}
	was := 0.0
	for i, ev := range r.Events {
		if len(air) == 0 || !flying(air, float64(ev.Ms)) {
			continue
		}
		dx, dy := way(slices.DeleteFunc([]Key{KeyW, KeyA, KeyS, KeyD}, func(k Key) bool { return !down[k] }))
		yaw := turns(r.Events[:i]) - turns(r.Events)
		part := float64(ev.Ms) - was
		// чем позже отрезок, тем он важнее: раннее он пролететь успел
		to = to.times(math.Exp(-part / 1500)).add(rotated(spotXY{dx, dy}, yaw).times(1 - math.Exp(-part/1500)))
		if was = float64(ev.Ms); isWalk(ev.Key) {
			down[ev.Key] = ev.Down
		}
	}
	if d := to.far(spotXY{}); d > 0 {
		to = to.times(1 / d)
	}
	return to
}

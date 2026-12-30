package main

import (
	"fmt"
	"math"
	"slices"
)

// Дорога в угол поля начинается с любого его места, а записана с одного. С дальнего края до стенки идти дольше, чем в записи,
// а упереться по пути можно и в другого игрока.

const (
	reachMost = 60.0 // на столько студов самое большее продлить отрезок, если неизвестно, где персонаж
	reachSlop = 25.0 // настолько счёт шагов на поле может врать
)

// toWall: этот отрезок дороги в угол поля должен закончиться у стенки.
func toWall(r *Route, leg int) bool {
	if !r.anywhere || leg < 0 || leg >= len(r.Events) {
		return false
	}
	k := r.Events[leg].Key
	return r.Events[leg].Down && slices.Contains(sides(r.Events, 0), k) &&
		!slices.ContainsFunc(r.Events[leg+1:], func(ev Event) bool { return ev.Key == k && ev.Down })
}

// toGo — сколько ещё студов до стенки поля на отметке ms, если известно, откуда персонаж вышел.
func (e *Engine) toGo(r *Route, leg int, ms float64) (studs float64, ok bool) {
	if !e.partFrom.known {
		return 0, false
	}
	dx, dy := way([]Key{r.Events[leg].Key})
	to, d := e.partFrom.corner.sub(e.partFrom.at), rotated(spotXY{dx, dy}, e.yaw)
	from := float64(r.Events[leg].Ms)
	return to.x*d.x + to.y*d.y - e.stretch - max(0, ms-from)*paceAt(r.Haste, ms, e.Config().Speed)/1000, true
}

// tooSoon: упёрся, а до стенки поля ещё далеко.
func (e *Engine) tooSoon(r *Route, leg int, since float64) bool {
	if !toWall(r, leg) {
		return false
	}
	far, ok := e.toGo(r, leg, since)
	return ok && far > reachSlop
}

// short: отрезок кончился, а персонаж всё ещё идёт. Значит, до стенки не достал, и клавишу отпускать рано.
func (e *Engine) short(r *Route, leg int, ms float64, eyes *feeler) bool {
	if !toWall(r, leg) || !eyes.free || eyes.mute {
		return false
	}
	far, ok := e.toGo(r, leg, ms)
	if !ok {
		return e.stretch < reachMost
	}
	return far > -reachSlop && e.stretch < 2*reachMost
}

// setOff запоминает, откуда персонаж идёт в угол поля.
func (e *Engine) setOff(back *Route) {
	at, _, _, ok := e.here.now()
	g, have := e.fieldSpot(back.Name)
	e.partFrom.at, e.partFrom.corner = at, g.corner
	e.partFrom.known = ok && have && g.known && at.far(g.corner) < 200 && !math.IsNaN(at.x+at.y)
}

const (
	levelLeast = 3.0  // ближе не подравниваться: счёт шагов и так врёт примерно на столько
	levelMost  = 70.0 // дальше от места записи на поле не бывает, значит, макрос не знает, где стоит
)

// level нужен, когда дорога домой записана от одной стенки, а не из угла. Вдоль такой стенки персонаж встаёт там, где кончил
// фармить, и вся дорога домой уходит вбок: на Pumpkin это 30 студов и рама ворот вместо прохода. Записывают этот кусок с места
// посадки, поэтому сначала вернуться туда вдоль стенки.
func (e *Engine) level(back *Route) error {
	walls := sides(back.Part, 0)
	at, yaw, _, ok := e.here.now()
	g, have := e.fieldSpot(back.Name)
	if len(walls) != 1 || !ok || !have || !g.known {
		return nil
	}
	dx, dy := way(walls)
	to := rotated(g.land.sub(at), -e.yaw)
	far := to.x*dy - to.y*dx
	if !(math.Abs(far) >= levelLeast && math.Abs(far) <= levelMost) {
		return nil
	}
	zones, _ := e.zones.list()
	aim := rotated(spotXY{dy, -dx}.times(far), e.yaw)
	if slices.ContainsFunc(zones, func(z Zone) bool { _, _, hit := z.plot().crosses(at, at.add(aim)); return hit }) {
		return nil
	}
	e.note(fmt.Sprintf("Угол поля записан от одной стенки. Сначала встаю против места записи: %.0f студов вдоль неё", math.Abs(far)))
	moved, err := e.goBy(spotXY{dy, -dx}.times(far))
	e.here.put(at.add(rotated(moved, e.yaw)), yaw, e.g.Now())
	return err
}

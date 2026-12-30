package main

import (
	"fmt"
	"math"
	"os"
	"slices"
)

// Что делать, когда по памяти видно, что персонаж не там: на ходу поправить отметку или шагнуть вбок,
// а если он вовсе не на дороге, узнать место и вернуться.

// errHop — персонаж стоит у другого места этой же дороги, идти дальше надо оттуда.
type errHop struct{ place }

func (errHop) Error() string { return "стою не там, где думал" }

// putRoad сохраняет дорогу вместе с памятью о ней.
func (e *Engine) putRoad(r *Route) (map[string]bool, error) {
	t := e.recall(r.ID)
	if r.seen != nil {
		t = &trace{r.seen}
	}
	old, err := e.store.put(r, e.g.Now())
	if err != nil {
		return nil, err
	}
	e.keepTrace(r.ID, t)
	for id := range old {
		e.forget(id)
	}
	return old, nil
}

func (e *Engine) forget(id string) {
	delete(e.traces, id)
	os.Remove(e.store.tracePath(id))
}

// memorize запоминает землю на дороге, которая привела куда надо.
func (e *Engine) memorize(p passed) {
	t := p.track
	if t == nil || p.id == "" || t.any || len(t.seen) == 0 || t.lost() {
		return
	}
	if toCorner := t.r.Hive > 0 != t.r.Back; toCorner && e.likeness > 0 && e.likeness < slotLike { // угол засчитан, но с сомнением
		e.owed = append(e.owed, p)
		return
	}
	if t.old == nil {
		e.keepTrace(p.id, &trace{t.seen})
		return
	}
	if out, changed := t.old.absorb(t.seen, t.checked, t.looks); changed {
		e.keepTrace(p.id, out)
	}
}

// settled: сомневался, тот ли это угол, а потом встал в него как следует. Значит, дорога привела куда надо, и её пора запомнить.
func (e *Engine) settled(share float64) {
	owed := e.owed
	if e.owed = nil; share < slotLike {
		return
	}
	e.likeness = share
	for _, p := range owed {
		e.memorize(p)
	}
}

// steer поправляет место на дороге по памяти. Отвечает, на какой отметке персонаж на самом деле.
func (e *Engine) steer(t *tracker, r *Route, walls []Wall, leg int, pos, end, base float64) (float64, error) {
	if t.strange >= strangeMany && t.sure > 2 && e.vain < 3 && !lastPush(r, leg) && t.mayRing() && !t.ledge(pos) {
		t.rings++
		if err := e.ring(t, r, pos); err != nil {
			return pos, err
		}
	}
	if !t.fix || !t.known() || float64(t.fixed) > markTimes+t.farAt(float64(r.Ms))/markEvery {
		return pos, nil
	}
	for _, w := range walls { // дальше персонаж упирается, отметка там ничего не значит
		if w.Leg == leg {
			end = min(end, float64(w.Ms))
		}
	}
	if pos >= end {
		return pos, nil
	}
	if t.weak >= markWeak {
		t.weak = -4 * markWeak // не нашёл себя сразу, значит, и дальше искать не каждый раз
		if h, ok := e.elsewhere(t, r, pos); ok {
			return pos, h
		}
		return pos, nil
	}
	if t.weak == 3 && t.sure > 2 { // только что узнавал и вдруг перестал: пока далеко не ушёл
		t.weak++
		if h, ok := e.elsewhere(t, r, pos); ok {
			return pos, h
		}
	}
	if leg >= len(r.Events) {
		return pos, nil
	}
	keys := e.walkKeys(func(k Key) bool { return e.held[k] })
	dx, dy := way(keys)
	along, side, okA, okS := t.drift(dx, dy)
	speed := paceAt(r.Haste, pos, base) / 1000                                        // студов за мс записи
	if (lastPush(r, leg) || intoCorner(r, leg, pos)) && (end-pos)*speed < 2*markFar { // угол поправит сам
		return pos, nil
	}
	if okA && math.Abs(along) > markSmall {
		was := pos
		pos = clamp(pos+along/speed, float64(r.Events[leg].Ms), end)
		t.fixed, t.most = t.fixed+1, max(t.most, math.Abs(along))
		if pos != was {
			t.moved(e.g.Now())
			return pos, nil
		}
	}
	if okS && math.Abs(side) > markSide && t.noSide != leg && (end-pos)*speed > 6 {
		s := math.Copysign(1, side)
		for _, k := range keys {
			e.press(k, false)
		}
		got, err := e.stride(wayKeys(-dy*s, dx*s), math.Abs(side), false) // ушёл вправо, значит, шаг влево
		if err != nil {
			return pos, err
		}
		if t.noSide = leg; got > math.Abs(side)-1.2 {
			t.noSide = -1
		}
		t.fixed, t.most = t.fixed+1, max(t.most, math.Abs(side))
		pos = clamp(pos+s*e.drift/speed, float64(r.Events[leg].Ms), end) // шагая вбок, мог съехать и вдоль
		for _, k := range keys {
			if err := e.press(k, true); err != nil {
				return pos, err
			}
		}
		if err := e.sleep(1); err != nil {
			return pos, err
		}
		t.moved(e.g.Now())
	}
	return pos, nil
}

// mayRing: осмотреться ещё раз можно, если с прошлого раза персонаж шёл по дороге и узнавал её.
func (t *tracker) mayRing() bool {
	return t.rings == 0 || t.rings < ringsAll && t.ringMs > 0 && t.sure >= t.ringSure+3
}

// ledge: рядом прыжок или полёт, значит, и обрыв. Шагая вокруг, можно упасть, а обратно уже не подняться.
func (t *tracker) ledge(pos float64) bool {
	far := t.farAt(pos)
	return slices.ContainsFunc(t.r.Events, func(ev Event) bool {
		return ev.Key == KeySpace && ev.Down && math.Abs(t.farAt(float64(ev.Ms))-far) < 1.5*markAround
	})
}

// ring: узнавал дорогу и давно перестал. Осматривается вокруг; не нашёл себя — возвращается и идёт дальше.
func (e *Engine) ring(t *tracker, r *Route, pos float64) error {
	keys := e.walkKeys(func(k Key) bool { return e.held[k] })
	for _, k := range keys {
		e.press(k, false)
	}
	turn := roadTurn(r) + t.yawAt(pos)
	p, ok, err := e.search(turn, []memo{{r: r, marks: t.old.marks}}, markAround)
	if err != nil {
		return err
	}
	if ok && sameSide(r, pos, p.m.ms) && p.m.ms > t.ringMs {
		e.vain, t.ringMs, t.ringSure = 0, p.m.ms, t.sure
		return errHop{p}
	}
	e.vain++
	t.ringMs = 0
	for _, k := range keys {
		if err := e.press(k, true); err != nil {
			return err
		}
	}
	if err := e.sleep(1); err != nil {
		return err
	}
	t.moved(e.g.Now())
	return nil
}

// elsewhere ищет, где на этой дороге персонаж стоит на самом деле, если не там, где думал.
func (e *Engine) elsewhere(t *tracker, r *Route, pos float64) (errHop, bool) {
	if !t.known() || t.last == nil || !t.fix {
		return errHop{}, false
	}
	list := []memo{{r: r, marks: t.old.marks}}
	turn := roadTurn(r) + t.yawAt(pos)
	p, ok := e.locate(t.last, turn, list)
	if !ok || !sameSide(r, pos, p.m.ms) {
		return errHop{}, false
	}
	if p.like < markPlace+.15 { // похоже не совсем: пусть то же место покажет и прошлый взгляд
		q, ok := e.locate(t.before, turn, list)
		_, a, _ := t.road.where(t.lastPos[0])
		_, b, _ := t.road.where(t.lastPos[1])
		if !ok || q.on.far(p.on) > a.far(b)+3 {
			return errHop{}, false
		}
	}
	if _, me, _ := t.road.where(pos); p.on.far(me) < markFar { // он там, где и думал
		return errHop{}, false
	}
	e.say("Сбился с дороги, но узнал место и возвращаюсь")
	e.note(p.String())
	return errHop{p}, true
}

// undershot: пушки не видно, но земля говорит, что персонаж ещё на дороге к ней.
func (e *Engine) undershot(t *tracker, r *Route, ms float64) (place, bool) {
	if !t.fix || !t.known() || e.sure || e.home() {
		return place{}, false
	}
	var marks []mark
	for _, m := range t.old.marks {
		if m.good > 0 && m.ms < ms {
			marks = append(marks, m)
		}
	}
	p, ok := e.locate(e.groundNow(camPitch).plate(), roadTurn(r)+t.yawAt(ms), []memo{{r: r, marks: marks}})
	if !ok || !sameSide(r, p.m.ms, ms-1) || t.farAt(ms)-t.farAt(p.m.ms) < markEvery {
		return place{}, false
	}
	e.note("До пушки не дошёл: " + p.String())
	return p, true
}

// behind: место позади того, где персонаж уже был. Если он просто прошёл меньше, чем думал, это не возврат: пока шёл
// медленнее, он ещё узнавал землю и мог убежать вперёд на markFar.
func (t *tracker) behind(ms float64) bool { return t.farAt(ms) < t.farAt(t.sureAt)-2*markFar }

func (t *tracker) yawAt(ms float64) int { n, _, _ := t.road.where(ms); return t.road.pts[n-1].yaw }

// sameSide: между отметками нет пушки: пешком через полёт не вернуться.
func sameSide(r *Route, a, b float64) bool {
	a, b = min(a, b), max(a, b)
	return !slices.ContainsFunc(r.Events, func(ev Event) bool {
		return ev.Key == KeyE && float64(ev.Ms) >= a && float64(ev.Ms) <= b
	})
}

// goBy проходит на столько студов вправо и вперёд по камере: сначала наискосок, потом прямо.
func (e *Engine) goBy(d spotXY) (at spotXY, err error) {
	for range 6 {
		left := d.sub(at)
		if left.far(spotXY{}) < 1 {
			break
		}
		if mid, _ := eight(at, d, nil); mid.far(at) > .5 {
			left = mid.sub(at)
		}
		far := math.Hypot(left.x, left.y)
		keys := wayKeys(left.x, left.y)
		dx, dy := way(keys)
		want := min(far, groundR*.65)
		got, err := e.stride(keys, want, false)
		if err != nil {
			return at, err
		}
		got += e.guess
		at = at.add(spotXY{dx*got + dy*e.drift, dy*got - dx*e.drift})
		if got < want-1.5 { // упёрся: ближе не подойти
			break
		}
	}
	return at, nil
}

// align сверяет место с тем, где персонаж стоял здесь раньше, и доходит до него. Так макрос делает у пушки и в конце дороги.
func (e *Engine) align(t *tracker, r *Route, end float64, last bool) error {
	e.sure = false
	field := last && r.Hive == 0 && !r.Back // угол и улей проверяются и без этого
	n, me, _ := t.road.where(end)
	yaw := t.road.pts[n-1].yaw
	for try := range 3 {
		p := e.groundNow(camPitch).plate()
		if p == nil || p.many < plateLeast {
			return nil
		}
		if try == 0 && last {
			t.seen = append(t.seen, mark{ms: end, yaw: yaw, p: p, end: true})
		}
		if !t.known() {
			return nil
		}
		off, ok := t.compare(p, me, yaw, end)
		e.sure = ok
		if !t.fix && !field {
			return nil
		}
		if !ok || try == 2 || off.far(spotXY{}) < markEnd {
			return nil
		}
		t.fixed, t.most = t.fixed+1, max(t.most, off.far(spotXY{}))
		if field {
			e.note(fmt.Sprintf("Приземлился в %.0f студах от нужного места, дохожу", off.far(spotXY{})))
		}
		if _, err := e.goBy(off.times(-1)); err != nil {
			return err
		}
	}
	return nil
}

// search обходит всё вокруг, пока не узнает землю на одной из этих дорог.
func (e *Engine) search(turn int, list []memo, wide float64) (place, bool, error) {
	at := spotXY{}
	for i, to := range []spotXY{{}, {0, wide}, {wide, 0}, {0, -wide}, {-wide, 0}, {}} {
		if i == 1 {
			e.say("Не узнаю место, осматриваюсь")
		}
		went, err := e.goBy(to.sub(at))
		if err != nil {
			return place{}, false, err
		}
		at = at.add(went)
		p := e.groundNow(camPitch).plate()
		q, ok := e.locate(p, turn, list)
		if !ok && p != nil && e.veil.g > 0 {
			q, ok = e.locate(e.veil.off(p), turn, list)
		}
		if ok {
			e.note("Узнал место: " + q.String())
			return q, true, nil
		}
	}
	return place{}, false, nil
}

// retrace — по дороге r персонаж пришёл не туда: находит себя на ней и проходит остаток ещё раз.
func (e *Engine) retrace(r *Route) (bool, error) {
	mem := e.recall(r.ID)
	if mem == nil || len(mem.marks) == 0 {
		return false, nil
	}
	e.releaseAll()
	end := roadTurn(r) + turns(r.Events)
	p, ok, err := e.search(end, []memo{{r: r, marks: mem.marks}}, markAround)
	if err != nil || !ok || !sameSide(r, float64(r.Ms), p.m.ms) {
		return false, err
	}
	return true, e.resume(p, end)
}

// resume встаёт на узнанное место дороги и идёт по ней дальше. turn — как камера стоит сейчас.
func (e *Engine) resume(p place, turn int) error {
	if _, err := e.goBy(rotated(p.at.times(-1), roadTurn(p.r)+p.m.yaw-turn)); err != nil {
		return err
	}
	if err := e.turn(roadTurn(p.r) + p.m.yaw - turn); err != nil {
		return err
	}
	return e.playFrom(p.r, p.m.ms)
}

// compare сверяет один снимок сразу с двумя соседними отпечатками: если они говорят одно и то же, ошибки нет.
func (t *tracker) compare(p *plate, me spotXY, yaw int, pos float64) (off spotXY, ok bool) {
	type near struct {
		i   int
		gap float64
	}
	var list []near
	far := t.farAt(pos)
	for i, m := range t.old.marks {
		_, q, _ := t.road.where(m.ms)
		if d := q.far(me); m.yaw == yaw && (m.good > 0 || m.end) && d < markFar && math.Abs(t.farAt(m.ms)-far) < 2*markFar {
			list = append(list, near{i, d})
		}
	}
	slices.SortFunc(list, func(a, b near) int { return int(math.Copysign(1, a.gap-b.gap)) })
	var all []spotXY
	for _, l := range list[:min(3, len(list))] {
		m := t.old.marks[l.i]
		_, q, _ := t.road.where(m.ms)
		d := rotated(me.sub(q), -yaw)
		f := m.p.seek(p, d, markWide)
		if _, was := t.checked[l.i]; !was || f.ok() {
			t.checked[l.i] = f.ok()
		}
		if m.good == 0 { // видел её всего раз, верить ещё рано
			continue
		}
		if !f.sx || !f.sy || f.like < plateSure {
			continue
		}
		o := f.at.sub(d)
		if f.like > markPlace+.1 {
			return o, true
		}
		for _, b := range all {
			if b.far(o) < markAgree {
				return b.add(o).times(.5), true
			}
		}
		all = append(all, o)
	}
	return spotXY{}, false
}

// early отвечает, шёл ли персонаж раньше дальше того места, где сейчас стоит. Смотрит, на сколько он не дошёл до
// следующего отпечатка: если раньше он здесь упирался, то и следующий снят тут же.
func (t *tracker) early(r *Route, leg int, since float64) int {
	if !t.known() || t.last == nil || leg >= len(r.Events) {
		return 0
	}
	end := float64(r.Ms)
	for _, ev := range r.Events[leg+1:] {
		if isWalk(ev.Key) || ev.Key == KeyLeft || ev.Key == KeyRight {
			end = float64(ev.Ms)
			break
		}
	}
	n, me, far := t.road.where(since)
	yaw := t.road.pts[n-1].yaw
	for _, m := range t.old.marks {
		gap := t.farAt(m.ms) - far
		if m.yaw != yaw || m.ms > end || gap < 4 || gap > plateR {
			continue
		}
		_, q, _ := t.road.where(m.ms)
		d := rotated(me.sub(q), -yaw)
		f := m.p.seek(t.last, spotXY{}, 3)                                                     // стоял ли он тогда здесь же
		if g := m.p.seek(t.last, d, markReach); g.like > f.like || g.ok() && !(f.sx && f.sy) { // на краю поиска место неточное
			f = g
		}
		if m.good == 0 && f.like < markPlace { // видел это место всего раз и не уверен: посмотреть на следующее
			continue
		}
		if f.like < plateSure || math.Abs(d.x) > 1 && !f.sx || math.Abs(d.y) > 1 && !f.sy {
			return 0
		}
		if behind := (f.at.x*d.x + f.at.y*d.y) / gap; behind > gap*.6 {
			return 1
		} else if behind < gap*.25 {
			return -1
		}
		return 0
	}
	return 0
}

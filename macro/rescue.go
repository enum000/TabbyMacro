package main

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

// Лестница спасения. Раньше любая неудача в дороге кончалась ресетом. Теперь макрос сначала отходит на пару шагов и узнаёт,
// где он: по земле под ногами и по всем дорогам, которые помнит. Если это место есть на дороге, которая ведёт куда надо, он
// идёт по ней дальше. Если он на другой дороге или не узнал ничего, то строит путь по тем местам, где уже ходил.
// Ресет остаётся последней ступенькой: он всегда работает, поэтому спасаться дольше rescueLong незачем.

const (
	rescueLong  = 40 * time.Second
	rescueTimes = 2    // раз за круг
	straysMost  = 3    // сколько раз подряд верить земле, а не виду
	rescueBack  = 5.0  // на сколько отойти от того, во что упёрся
	pathNear    = 7.0  // между дорогами можно перейти, если они не дальше
	pathStep    = 4.0  // через сколько студов точки пути
	pathReach   = 25.0 // дальше от знакомых мест путь не строить
	hiveNear    = 45.0 // с такого расстояния к улью можно идти напрямик: между ульями и дорогой пусто
	cornerNear  = 20.0 // а с такого можно дожать в угол у пушки
	unknownFar  = 60.0 // дальше от знакомых мест осматриваться незачем
	cornerWait  = 2500 * time.Millisecond
)

// memos — дороги, которые макрос помнит. toCorner: только те, что ведут к углу у пушки.
//
// Ульи стоят в ряд и похожи друг на друга. На кадрах из игры 27 декабря макрос с памятью об улье 4 узнавал его дорогу у улья 1,
// похоже на 92%, а это мимо на 105 студов. Поэтому место он узнаёт только по дорогам своего улья.
func (e *Engine) memos(toCorner bool) (out []memo) {
	own := e.Config().Hive
	for _, q := range e.store.routes() {
		leads := q.Hive > 0 && !q.Back || q.Hive == 0 && q.Back
		if toCorner && !leads {
			continue
		}
		t := e.recall(q.ID)
		if t == nil || len(t.marks) == 0 {
			continue
		}
		r, err := e.store.route(q.ID)
		if err != nil {
			continue
		}
		till := math.Inf(1)
		if air := flights(r.Events); len(air) > 0 { // после полёта это уже не дорога от пушки
			till = air[0].from
		}
		var marks []mark
		for _, m := range t.marks {
			if m.good > 0 && m.ms < till {
				marks = append(marks, m)
			}
		}
		if len(marks) > 0 {
			out = append(out, memo{r: r, marks: marks, twin: r.Hive > 0 && own > 0 && r.Hive != own})
		}
	}
	return out
}

// rescue приводит персонажа к улью (home) или в угол у пушки, откуда бы он ни сбился. false — не вышло, нужен ресет.
func (e *Engine) rescue(cfg Config, home bool) (bool, error) {
	if e.rescues++; e.rescues > rescueTimes || len(e.memos(false)) == 0 {
		return false, nil
	}
	if !e.remembers() {
		e.note("По этой дороге я ещё ни разу не дошёл, узнавать место не по чему")
		return false, nil
	}
	failed := &e.unsaved[e.State().At&7]
	if *failed >= 2 && *failed%5 != 0 { // на этом этапе подряд не выходит: не тратить время, а попробовать позже
		*failed++
		return false, nil
	}
	e.releaseAll()
	e.spill("сбился с дороги, спасается сам")
	defer e.hitch("Сбился с дороги, ищу её")()
	e.say("Сбился с дороги. Ресет не делаю, ищу дорогу сам")
	till := e.g.Now().Add(rescueLong)
	ok, err := e.climb(cfg, home, till)
	switch {
	case errors.Is(err, errStuck) || errors.Is(err, errOff):
		ok, err = false, nil
	case err != nil:
		return false, err
	}
	e.releaseAll()
	if ok {
		*failed = 0
		e.say("Вернулся на дорогу сам, без ресета")
		e.set(func(s *State) { s.Saved++ })
		e.mishap("lost", true, "")
	} else {
		*failed++
		e.mishap("lost", false, "")
		e.say("Сам не выбрался, делаю ресет")
	}
	return ok, nil
}

// remembers: место, где персонаж сбился, макрос может узнать: он помнит эту дорогу или другую рядом. Иначе он только потеряет
// время, пока осматривается, а круг всё равно кончится ресетом.
func (e *Engine) remembers() bool {
	at, known := e.whereOnMap(place{}, false)
	t := e.walked
	if !known || t == nil {
		return true
	}
	all := e.memos(false)
	if slices.ContainsFunc(all, func(m memo) bool { return m.r.ID == t.r.ID }) {
		return true
	}
	return slices.ContainsFunc(e.knownGround(nil, all, nil), func(s step) bool { return s.at.far(at) < unknownFar })
}

func (e *Engine) climb(cfg Config, home bool, till time.Time) (bool, error) {
	// ступенька 1: отойти от препятствия
	if len(e.pushed) > 0 {
		dx, dy := way(e.pushed)
		if _, err := e.goBy(spotXY{-dx * rescueBack, -dy * rescueBack}); err != nil {
			return false, err
		}
		e.pushed = nil
	}
	// ступенька 2: узнать место
	straight, all := e.memos(true), e.memos(false)
	if home {
		if h, ok := e.store.homes()[cfg.Hive]; ok {
			i := slices.IndexFunc(all, func(m memo) bool { return m.r.ID == h.ID })
			if i >= 0 {
				straight = append(straight, all[i])
			}
		}
	}
	p, ok, err := place{}, false, error(nil)
	if e.farLost() { // давно не узнаёт, и вокруг искать незачем
		p, ok = e.locate(e.groundNow(camPitch).plate(), e.yaw, all)
	} else if p, ok, err = e.search(e.yaw, all, markAround); err != nil || e.g.Now().After(till) {
		return false, err
	}
	if !ok {
		// ступенька 3: вернуться по своим следам к последнему месту, которое узнавал
		if p, ok, err = e.stepsBack(all, till); err != nil {
			return false, err
		}
	}
	if home { // улей уже рядом: идти сразу к нему, а не обратно на дорогу
		if at, known := e.whereOnMap(p, ok); known && ok && cfg.Hive > 0 {
			if to := theMap().hive(cfg.Hive); at.far(to) < hiveNear {
				e.note(fmt.Sprintf("До улья %.0f студов, иду прямо к нему", at.far(to)))
				if _, err := e.goBy(rotated(to.sub(at), -e.yaw)); err != nil {
					return false, err
				}
				return true, e.turn(around8(-e.yaw))
			}
		}
	}
	goHome := func() (bool, error) { // стоит в углу у пушки
		h, err := e.store.route(e.store.homes()[cfg.Hive].ID)
		if err != nil {
			return false, nil
		}
		e.stage(stHome)
		return true, e.play(h)
	}
	leads := ok && slices.ContainsFunc(straight, func(m memo) bool { return m.r.ID == p.r.ID })
	if !leads {
		// ступенька 4: построить путь до дороги, которая ведёт куда надо
		at, known := e.whereOnMap(p, ok)
		if !known {
			return false, nil
		}
		if at.far(spotXY{}) < cornerNear { // угол у пушки совсем рядом: просто дожать в него
			went, err := e.goBy(rotated(at.times(-1), -e.yaw))
			if err != nil {
				return false, err
			}
			if ok, err := e.atCorner(cfg); err != nil || ok && !home {
				return ok, err
			} else if ok {
				return goHome()
			}
			at = at.add(rotated(went, e.yaw))
		}
		if p, ok, err = e.pathTo(at, straight, all, till); err != nil || !ok {
			return false, err
		}
	}
	if err := e.resume(p, e.yaw); err != nil {
		return false, err
	}
	if !(p.r.Hive > 0 && p.r.Back) {
		ok, err := e.atCorner(cfg)
		for try := 0; err == nil && !ok && try < 3 && e.g.Now().Before(till); try++ { // перед самым углом может кто-то стоять: подождать
			q, near := e.locate(e.groundNow(camPitch).plate(), e.yaw, e.memos(true))
			if !near || q.r.ID != p.r.ID {
				break
			}
			if err = e.sleep(cornerWait); err != nil {
				break
			}
			if err = e.resume(q, e.yaw); err != nil {
				break
			}
			ok, err = e.atCorner(cfg)
		}
		if err != nil || !ok || !home {
			return ok, err
		}
		return goHome()
	}
	return true, nil
}

// farLost: место, которое он узнал последним, далеко.
func (e *Engine) farLost() bool {
	t := e.walked
	return t != nil && len(t.feet) > 1 && t.feet[len(t.feet)-1].at.far(t.feet[t.sureFoot].at) > 2*markAround
}

// stepsBack возвращается по своим следам до места, которое узнаёт, и ещё немного дальше. Следы — это где он прошёл
// на самом деле, поэтому стенок на них нет.
func (e *Engine) stepsBack(all []memo, till time.Time) (place, bool, error) {
	t := e.walked
	if t == nil || len(t.feet) < 2 || !sameSide(t.r, t.sureAt, t.feet[len(t.feet)-1].ms) {
		return place{}, false, nil
	}
	e.say("Возвращаюсь по своим следам")
	turn := roadTurn(t.r)
	last, went := t.feet[len(t.feet)-1].at, t.went
	me := func() spotXY { return last.add(rotated(e.went.sub(went), -turn)) }
	from := t.sureFoot
	for far := 0.0; from > 0 && far < 2*pathStep && sameSide(t.r, t.feet[from-1].ms, t.sureAt); from-- { // и чуть дальше
		far += t.feet[from].at.far(t.feet[from-1].at)
	}
	for i := len(t.feet) - 1; i >= from && e.g.Now().Before(till); i-- {
		if to := t.feet[i].at; me().far(to) < 9 && i > from {
			continue
		}
		to := t.feet[i].at
		if _, err := e.goBy(rotated(to.sub(me()), turn-e.yaw)); err != nil {
			return place{}, false, err
		}
		if me().far(to) > 2*pathStep { // сюда не пройти
			break
		}
		if p, ok := e.locate(e.groundNow(camPitch).plate(), e.yaw, all); ok {
			e.note("Узнал место: " + p.String())
			return p, true, nil
		}
	}
	return e.search(e.yaw, all, markAround)
}

// atCorner дожимает персонажа в угол и проверяет, что это он.
func (e *Engine) atCorner(cfg Config) (bool, error) {
	if err := e.turn(around8(-e.yaw)); err != nil {
		return false, err
	}
	road, err := e.store.road(cfg.Hive)
	if err != nil {
		return false, nil
	}
	if err := e.squeeze(sides(road.Events, 0), cannonPress); err != nil {
		return false, err
	}
	ground := e.groundCorner()
	share, ok := e.looksLike(cornerShot(road.Name))
	e.note(fmt.Sprintf("Проверяю угол у пушки: земля %s, вид %.0f%%", [3]string{"чужая", "непонятная", "та же"}[ground+1], share*100))
	if ground != 0 {
		return ground > 0, nil
	}
	return !ok || share >= viewSame, nil // снимка угла может и не быть
}

// groundCorner узнаёт угол у пушки по земле: 1 — персонаж в нём, -1 — точно в другом месте, 0 — непонятно.
func (e *Engine) groundCorner() int {
	p, roads := e.groundNow(camPitch).plate(), e.memos(true)
	best, near := 0.0, false
	for _, q := range roads { // в углу человек ещё упирался в стенки, поэтому сравнивать надо с самим концом дороги, а не с путём
		m := q.marks[len(q.marks)-1]
		if !m.end {
			continue
		}
		f := m.p.seek(p.spun(roadTurn(q.r)+m.yaw-e.yaw), spotXY{}, markReach)
		if best = max(best, f.like); f.like >= markPlace && f.sx && f.sy && f.at.far(spotXY{}) < markEvery {
			return 1
		}
		near = near || f.like >= plateSure-.1 && f.at.far(spotXY{}) < 2*markEvery
	}
	if near { // в щели за углом или в паре шагов от него: пусть решает вид
		return 0
	}
	// ульи похожи друг на друга, поэтому другому месту верить, только если оно подходит намного лучше
	if q, ok := e.locate(p, e.yaw, roads); ok && best > 0 && q.like > max(best+.1, .7) {
		return -1
	}
	return 0
}

// strayed: земля говорит, что персонаж пришёл не в угол у пушки. Вид там похож и рядом, поэтому ей веры больше. Но если она
// говорит так раз за разом, значит, ошибается она сама: игра здесь изменилась.
func (e *Engine) strayed() bool {
	ground := e.groundCorner()
	why := ""
	switch {
	case ground > 0:
		e.strays = 0
		return false
	case ground < 0:
		why = "Земля под ногами не та, что в углу у пушки"
	case e.likeness < slotLike && e.walked != nil && e.walked.lost():
		why = "Землю перед углом у пушки я не узнал"
	default:
		return false
	}
	if e.strays++; e.strays > straysMost {
		e.note(why + ", но так уже было. Верю виду")
		return false
	}
	e.note(why)
	return true
}

// whereOnMap — место на карте: по узнанной земле, а если её нет, то по счёту шагов.
func (e *Engine) whereOnMap(p place, seen bool) (spotXY, bool) {
	if seen {
		if m := e.mapRoad(p.r, nil); m != nil {
			at, yaw := m.place(p.m.ms)
			return at.add(rotated(p.at, yaw)), true
		}
	}
	at, _, _, ok := e.here.now()
	return at, ok
}

// step — точка, по которой макрос уже ходил.
type step struct {
	at    spotXY
	r     *Route
	ms    float64
	turn  int
	goal  bool
	nexts []int
}

// knownGround — все места, где макрос ходил по земле. По дороге можно идти туда, куда шёл человек; обратно только там,
// где он не прыгал: спрыгнуть можно, а запрыгнуть назад не всегда.
func (e *Engine) knownGround(straight, all []memo, zones []plot) (out []step) {
	for _, q := range all {
		m := e.mapRoad(q.r, nil)
		if m == nil {
			continue
		}
		goal := slices.ContainsFunc(straight, func(s memo) bool { return s.r.ID == q.r.ID && !s.twin })
		var hops []float64
		shot := false
		for _, ev := range q.r.Events {
			if ev.Key == KeyE && ev.Down && q.r.Hive == 0 && !q.r.Back && !shot {
				hops, shot = nil, true // прыжок до выстрела был из угла на саму пушку, а с неё в угол можно просто спуститься
			}
			if ev.Key == KeySpace && ev.Down {
				hops = append(hops, float64(ev.Ms))
			}
		}
		long := q.marks[len(q.marks)-1].ms
		prev, was := -1, -1e9
		for ms := 0.0; ms <= long; ms += 50 {
			_, _, far := m.where(ms)
			if far-was < pathStep {
				continue
			}
			at, yaw := m.place(ms)
			if slices.ContainsFunc(zones, func(z plot) bool { return z.has(at) }) {
				prev, was = -1, far
				continue
			}
			out = append(out, step{at: at, r: q.r, ms: ms, turn: yaw, goal: goal})
			i := len(out) - 1
			if prev >= 0 {
				out[prev].nexts = append(out[prev].nexts, i)
				from := out[prev].ms
				if !slices.ContainsFunc(hops, func(h float64) bool { return h > from-700 && h < ms+100 }) {
					out[i].nexts = append(out[i].nexts, prev)
				}
			}
			prev, was = i, far
		}
	}
	for i := range out {
		for j := range out {
			if out[i].r != out[j].r && out[i].at.far(out[j].at) < pathNear {
				out[i].nexts = append(out[i].nexts, j)
			}
		}
	}
	return out
}

// planPath ищет по знакомым местам самый короткий путь от at до дороги, которая ведёт куда надо.
func planPath(at spotXY, known []step) []step {
	far, from, done := make([]float64, len(known)), make([]int, len(known)), make([]bool, len(known))
	for i, s := range known {
		far[i], from[i] = math.Inf(1), -1
		if d := s.at.far(at); d < pathReach {
			far[i] = d * 1.5 // незнакомая земля дороже: там может быть стенка
		}
	}
	for {
		best := -1
		for i := range known {
			if !done[i] && !math.IsInf(far[i], 1) && (best < 0 || far[i] < far[best]) {
				best = i
			}
		}
		if best < 0 {
			return nil
		}
		if known[best].goal {
			var out []step
			for i := best; i >= 0; i = from[i] {
				out = append(out, known[i])
			}
			slices.Reverse(out)
			return out
		}
		done[best] = true
		for _, j := range known[best].nexts {
			d := known[best].at.far(known[j].at)
			if known[best].r != known[j].r {
				d = d*1.5 + 2
			}
			if far[best]+d < far[j] {
				far[j], from[j] = far[best]+d, best
			}
		}
	}
}

// pathTo сам строит путь от места at до дороги, которая ведёт куда надо, проходит его и узнаёт место на ней.
func (e *Engine) pathTo(at spotXY, straight, all []memo, till time.Time) (place, bool, error) {
	var zones []plot
	list, _ := e.zones.list()
	for _, z := range list {
		zones = append(zones, z.plot().grow(skirtWide))
	}
	way := planPath(at, e.knownGround(straight, all, zones))
	if len(way) == 0 {
		return place{}, false, nil
	}
	long, was := 0.0, at
	for _, s := range way {
		long, was = long+s.at.far(was), s.at
	}
	e.say("Построил путь сам, %.0f студов", long)
	e.note(fmt.Sprintf("Путь с места %.0f %.0f выходит на %s", at.x, at.y, way[len(way)-1].r.title()))
	for i := 0; i < len(way); i++ {
		for i+1 < len(way) && way[i].at.far(at) < pathStep { // мелкие шажки незачем
			i++
		}
		if e.g.Now().After(till) {
			return place{}, false, nil
		}
		went, err := e.goBy(rotated(way[i].at.sub(at), -e.yaw))
		if err != nil {
			return place{}, false, err
		}
		at = at.add(rotated(went, e.yaw))
		if at.far(way[i].at) > 2*pathStep { // сюда не пройти
			return place{}, false, nil
		}
		// по пути сверяться с землёй: шаги считаются неточно
		if p, ok := e.locate(e.groundNow(camPitch).plate(), e.yaw, all); ok {
			if slices.ContainsFunc(straight, func(m memo) bool { return m.r.ID == p.r.ID }) {
				return p, true, nil
			}
			if real, ok := e.whereOnMap(p, true); ok && real.far(at) < pathReach {
				at = real
			}
		}
	}
	wide := markAround
	if long < 2*pathStep { // никуда и не ушёл, а здесь уже смотрел
		wide *= 2
	}
	return e.searchAt(way[len(way)-1], straight, wide)
}

// searchAt: путь кончился у дороги end, осталось узнать её. Камеру повернуть так, как она стояла на ней.
func (e *Engine) searchAt(end step, straight []memo, wide float64) (place, bool, error) {
	if err := e.turn(around8(end.turn - e.yaw)); err != nil {
		return place{}, false, err
	}
	return e.search(e.yaw, straight, wide)
}

// around8 — тот же поворот камеры, но в ближнюю сторону.
func around8(n int) int {
	if n = n & 7; n > 4 {
		n -= 8
	}
	return n
}

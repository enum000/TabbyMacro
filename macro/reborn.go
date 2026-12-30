package main

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// Персонаж погиб. Секунды три он стоит, какие клавиши ни нажимай, а потом сразу оказывается у своего улья, и рюкзак
// остаётся полным. Камера там приближается и ложится почти на землю, как после ресета, поэтому узнать место у улья по
// земле нельзя, пока макрос не поставит её обратно. Так на кадрах из игры. На поле макрос узнавал это по рюкзаку: у улья он меньше. А по дороге домой не замечал совсем, шёл от улья
// по дороге с поля, терялся и делал ресет.
//
// Одной синей подсказки сверху мало, такая же бывает у горшка и у пушки. Поэтому сначала должно быть видно, что персонаж
// долго стоял, а потом картинка сменилась на место, куда за это время не дойти. Ресет после этого не нужен.

const (
	deadStood  = 1700 * time.Millisecond // от гибели до появления у улья проходит около трёх секунд
	deadPeek   = 250 * time.Millisecond  // если на землю давно никто не смотрел, посмотреть самому
	deadSoon   = 100 * time.Millisecond  // а если он уже долго стоит, то чаще
	deadHint   = 450 * time.Millisecond  // столько после скачка ждать подсказку: персонаж от улья уходит, клавиши-то нажаты
	deadLeant  = 400 * time.Millisecond  // погибший стоит в углу поля и дальше, а живой за это время уже пошёл
	deadWalk   = 6 * time.Second         // если скачок был не раньше, до улья ещё можно вернуться
	deadNear   = 45.0                    // земля не дальше стольких студов от улья видна от него
	deadFar    = 2500                    // мс записи до конца дороги: у самой пушки не следить, там своя подсказка
	wholeStill = .5                      // столько краёв на экране остаётся на месте, если он стоит: в игре от .6, а при ходьбе по ровному полу до .4
	groundLit  = .3                      // похоже хуже, чем одно и то же место, но, может быть, это только свет
)

var errReborn = errors.New("персонаж погиб по дороге домой и появился у улья. Дорога ни при чём, попробуй ещё раз")

// vigil следит, не погиб ли персонаж.
type vigil struct {
	on      bool
	field   bool // он ещё на поле: решает не vigil, а сам фарм, здесь только запоминается скачок
	rest    bool // сейчас не смотреть: он летит или уже у пушки
	flew    bool // только что летел: другая земля под ногами ничего не значит
	last    *ground
	dots    []groundDot
	view    int // как стояла камера на этом снимке
	at      time.Time
	cost    time.Duration
	stood   time.Duration // сколько уже стоит
	leapt   time.Time     // когда картинка сменилась
	yaw     int           // как макрос считал камеру в это время
	home    bool          // он у улья
	turn    int           // как считал камеру перед этим: он появился посреди поворота, и какой из двух счётов верный, неизвестно
	guess   bool          // видно только, что земля после поворота камеры не та. Верить этому, только если погиб точно
	blind   bool          // подсказки у улья он так и не увидел. Камера, которую прижало к стенке, меняет картинку так же
	leant   time.Time     // когда пошёл из угла поля: до этого он стоял, потому что упирался в стенку
	stoodAt time.Time     // когда последний раз видел, что стоит

	whole  *ground // весь экран, пока стоял
	seen   time.Time
	rolled time.Time // тогда весь экран оказался другим, а земля под ногами ещё та же
	hinted bool      // и была ли тогда подсказка

	sure bool // верить только подсказке у улья: дорога Natro упирается в стенки, и по ней не видно, чего ждать дальше
}

// watch получает каждый снимок земли, кто бы его ни сделал. now — когда он снят: нейросеть отдаёт свой позже.
func (v *vigil) watch(e *Engine, img *ground, now time.Time) {
	if !v.on || v.rest || v.home || img == nil || now.Before(v.at) {
		return
	}
	gap := min(now.Sub(v.at), time.Second)
	v.at = now
	if !v.leapt.IsZero() && now.Sub(v.leapt) < deadWalk {
		if !v.field {
			if v.home = e.byPad(img); v.home {
				return
			}
			v.blind = true
			if now.Sub(v.leapt) < deadHint {
				return
			}
			if !v.sure && v.stoodAt.Sub(v.leant) > deadLeant {
				v.home = true
				return
			}
			// Стоял он потому, что упирался в угол поля, и сразу пошёл, как только надо было. А картинку сменила камера: у
			// стенки она прижата к персонажу и теперь вернулась на место.
			v.leapt, v.blind, v.last, v.stood, v.whole, v.rolled = time.Time{}, false, nil, 0, nil, time.Time{}
		}
	}
	old, was, view, dots := v.last, v.dots, v.view, img.dots(0, 0)
	flew := v.flew
	if v.flew = false; old == nil {
		v.last, v.dots, v.view = img, dots, e.yaw
		return
	}
	if view != e.yaw || old.eye != img.eye { // камеру повернули или наклонили, прямо так снимки не сравнить
		v.last, v.dots, v.view, v.whole, v.rolled = img, dots, e.yaw, nil, time.Time{}
		if v.stood < deadStood {
			return
		}
		pad := !v.hinted && e.hiveHint() != noHint
		if pad || v.field && !old.plate().seek(img.plate().spun(view-e.yaw), spotXY{}, 6).ok() {
			v.leap(e, now, gap)
			v.home, v.turn, v.guess, v.blind = !v.field, view, !pad, !pad
		}
		return
	}
	like := sameGround(was, dots)
	if like == 0 && sameGround(was, was) == 0 { // под ногами было ровно, и по земле ничего не понять
		if v.last, v.dots = img, dots; v.stood >= deadStood && !v.hinted && e.hiveHint() != noHint {
			v.leap(e, now, gap)
			v.home = !v.field
		}
		return
	}
	if like <= groundSame && like > groundLit { // экран краснеет, когда персонажа бьют: цвета другие, а место то же
		if v.same(e, old.plate(), img.plate(), gap) {
			like = 1
		}
	}
	if flew && like <= groundSame {
		v.last, v.dots = img, dots
		v.walks()
		return
	}
	if like > groundSame {
		v.last, v.dots, v.stoodAt = img, dots, now
		if !v.rolled.IsZero() && now.After(v.rolled) { // земля прежняя, а экран едет: он идёт по ровному полу
			v.stood, v.whole, v.rolled = deadStood/2, nil, time.Time{}
			return
		}
		if v.stood += gap; v.stood >= deadStood/2 && v.rolled.IsZero() {
			dx, dy := way(e.walkKeys(func(k Key) bool { return e.held[k] }))
			v.still(e, (dx != 0 || dy != 0) && old.blank(img, dx, dy, e.speed*gap.Seconds()))
		}
		return
	}
	jumped := like == 0
	if !jumped && v.stood >= deadStood { // или просто пошёл дальше
		reach := min(int(e.speed*gap.Seconds())+6, 20)
		jumped = !old.plate().seek(img.plate(), spotXY{}, reach).ok()
	}
	if jumped && v.stood >= deadStood {
		pad := !v.hinted && e.hiveHint() != noHint
		if !pad && !v.changed(e) { // землю под ногами что-то закрыло
			return
		}
		v.last, v.dots = img, dots
		v.leap(e, now, gap)
		v.home = !v.field && (pad || e.byPad(img))
		return
	}
	if like != 0 {
		v.last, v.dots, v.stood = img, dots, max(0, v.stood-2*gap)
		if v.stood == 0 {
			v.whole, v.rolled = nil, time.Time{}
		}
	}
}

// gone смотрит под ноги, если не смотрел every, и отвечает, не появился ли персонаж только что у улья.
func (v *vigil) gone(e *Engine, every time.Duration) bool {
	if !v.on {
		return false
	}
	if e.g.Now().Sub(v.at) >= every {
		e.groundNow(camPitch)
	}
	return !v.leapt.IsZero() && !v.guess && e.g.Now().Sub(v.leapt) < deadWalk
}

// walks: точно видно, что персонаж идёт. А погибший стоит до тех пор, пока не появится у улья.
func (v *vigil) walks() { v.stood, v.whole, v.rolled = 0, nil, time.Time{} }

// flies: персонаж летит (или по записи должен лететь), за ним пока не следить.
func (v *vigil) flies(on bool) {
	v.rest = on
	v.flew = v.flew || on
}

// same: свет другой, а персонаж там же. Цветы на поле посажены ровно, и на ходу земля вокруг похожа на прежнюю, где ни
// посмотри. Поэтому она не должна быть ещё больше похожа там, куда он за это время дошёл бы.
func (v *vigil) same(e *Engine, was, now *plate, gap time.Duration) bool {
	f := was.seek(now, spotXY{}, 1)
	if !f.ok() || f.at.far(spotXY{}) >= 1 {
		return false
	}
	dx, dy := way(e.walkKeys(func(k Key) bool { return e.held[k] }))
	want := spotXY{dx, dy}.times(e.speed * gap.Seconds())
	if far := want.far(spotXY{}); far < 2 || far > groundR {
		return true
	}
	return was.seek(now, want, 3).like <= f.like
}

// still снимает весь экран, пока персонаж стоит. На ровном полу (plain) земля под ногами одинаковая и при ходьбе, там ещё и
// проверяет, что он правда стоит. Снимать весь экран дольше, чем землю, поэтому не на каждом взгляде.
func (v *vigil) still(e *Engine, plain bool) {
	now := e.g.Now()
	if v.whole != nil && (!plain || now.Sub(v.seen) < deadPeek) {
		return
	}
	v.seen = now
	img, was := e.wholeGround(camPitch), v.whole
	if was == nil {
		v.hinted = e.hiveHint() != noHint
	} else if img != nil && img.eye == was.eye {
		if part, n := was.held(img, 0, 1, 0, true); n >= wholeFew && part < wholeStill {
			v.rolled = e.g.Now() // или идёт, или как раз появился у улья. Покажет следующий снимок земли
			return
		}
	}
	v.whole = img
}

// changed: на всём экране уже другое место. Шар или чужой персонаж закрывают только кусок.
func (v *vigil) changed(e *Engine) bool {
	img := e.wholeGround(camPitch)
	if v.whole == nil || img == nil || v.whole.eye != img.eye {
		return false
	}
	left, was := v.whole.held(img, 0, 1, 0, true)
	_, now := img.held(v.whole, 0, 1, 0, true)
	return was >= wholeFew && now >= wholeFew && left < wholeMoved
}

// leap запоминает, что персонаж появился в другом месте. Это случилось где-то между снимком now и прошлым, за gap до него.
func (v *vigil) leap(e *Engine, now time.Time, gap time.Duration) {
	v.stood, v.whole, v.rolled = 0, nil, time.Time{}
	v.leapt, v.yaw, v.turn, v.guess = now.Add(-gap/2), e.yaw, e.yaw, false
}

// pace — где был персонаж, если считать по клавишам. По карте, как её видит макрос.
type pace struct {
	at   time.Time
	spot spotXY
}

// paced записывает, сколько прошёл. Вызывать перед каждым нажатием и отпусканием.
func (e *Engine) paced() {
	now := e.g.Now()
	p := pace{at: now}
	if n := len(e.paces); n > 0 {
		was := e.paces[n-1]
		dx, dy := way(e.walkKeys(func(k Key) bool { return e.held[k] }))
		p.spot = was.spot.add(rotated(spotXY{dx, dy}.times(e.speed*now.Sub(was.at).Seconds()), e.yaw))
		if now.Sub(e.paces[0].at) > 3*deadWalk {
			e.paces = slices.DeleteFunc(e.paces, func(q pace) bool { return now.Sub(q.at) > deadWalk && q != was })
		}
	}
	e.paces = append(e.paces, p)
}

// goneSince — куда персонаж ушёл с того времени.
func (e *Engine) goneSince(t time.Time) spotXY {
	e.paced()
	last := e.paces[len(e.paces)-1].spot
	for i := len(e.paces) - 2; i >= 0; i-- {
		a, b := e.paces[i], e.paces[i+1]
		if a.at.After(t) {
			continue
		}
		part := 1.0
		if d := b.at.Sub(a.at); d > 0 {
			part = min(1, float64(t.Sub(a.at))/float64(d))
		}
		return last.sub(a.spot.add(b.spot.sub(a.spot).times(part)))
	}
	return last.sub(e.paces[0].spot)
}

// peek смотрит сам, если давно никто не смотрел, а впереди есть на это время.
func (v *vigil) peek(e *Engine, left time.Duration) {
	now := e.g.Now()
	every := deadPeek
	switch {
	case v.sure && v.stood == 0: // идёт как надо: на слабом компьютере каждый снимок сбивает шаг
		every = 2 * deadPeek
	case v.sure && v.stood >= deadStood: // от своего улья он отойдёт быстро, и подсказка пропадёт
		every = deadSoon
	}
	if !v.on || v.field || v.rest || v.home || now.Sub(v.at) < every || left < 2*v.cost {
		return
	}
	if e.groundNow(camPitch) == nil {
		v.at = now
	}
	v.cost = e.g.Now().Sub(now)
}

// byPad: персонаж у своего улья. Видна подсказка, или под ногами земля, которую макрос видел у этого улья.
func (e *Engine) byPad(img *ground) bool {
	if e.hiveHint() != noHint {
		return true
	}
	if e.vigil.sure {
		return false
	}
	_, ok := e.locate(img.plate(), 0, e.padMemos())
	return ok
}

// padMemos — что макрос помнит о земле у своего улья.
func (e *Engine) padMemos() (near []memo) {
	for _, q := range e.memos(false) {
		if q.twin || q.r.Hive == 0 {
			continue
		}
		road := newTrailRoad(q.r, e.Config().Speed, e.readWalls(q.r))
		pad := spotXY{}
		if q.r.Back {
			pad = road.pts[len(road.pts)-1].spotXY
		}
		q.marks = slices.DeleteFunc(q.marks, func(m mark) bool {
			_, at, _ := road.where(m.ms)
			return at.far(pad) > deadNear
		})
		near = append(near, q)
	}
	return near
}

// cutAt — где персонаж на записанной дороге: на какой отметке и сколько всего прошёл шагами к этому времени.
type cutAt struct {
	r    *Route
	ms   float64
	went spotXY
}

// place — это же место для resume. Если персонаж сошёл с дороги, пока что-то обходил, at скажет, куда.
func (c cutAt) place(e *Engine) place {
	n := 0
	for n < len(c.r.Events) && float64(c.r.Events[n].Ms) <= c.ms {
		n++
	}
	p := place{r: c.r, m: mark{ms: c.ms, yaw: turns(c.r.Events[:n])}}
	if c.ms < float64(c.r.Ms) {
		p.at = rotated(e.went.sub(c.went), -roadTurn(c.r)-p.m.yaw)
	}
	return p
}

// wayOn: показалось, что персонаж погиб, а улья рядом нет. Значит, он всё ещё на дороге, и идти надо дальше с того же места.
func (e *Engine) wayOn(cfg Config, field *Route, p place) (here, selling bool, err error) {
	if p.r == nil || p.r.anywhere { // ещё на поле: к его углу можно идти откуда угодно
		return e.wayBack(cfg, field)
	}
	return e.orSaved(cfg, func() (bool, bool, error) {
		if err := e.resume(p, e.yaw); err != nil {
			return false, false, err
		}
		if p.r.Hive == 0 {
			h, err := e.store.route(e.store.homes()[cfg.Hive].ID)
			if err != nil {
				return false, false, err
			}
			if ok, err := e.atCorner(cfg); err != nil || !ok {
				return false, false, err
			}
			e.stage(stHome)
			if err := e.play(h); err != nil {
				return false, false, err
			}
		}
		return e.atHome(cfg)
	})
}

// guarded ведёт с поля домой и следит, не погиб ли персонаж.
func (e *Engine) guarded(walk func() (here, selling bool, err error), on func(p place) (here, selling bool, err error)) (here, selling bool, err error) {
	e.reborn, e.cut = false, cutAt{}
	// Погибнуть он мог ещё на поле: у улья в рюкзак помещается меньше, и поэтому показалось, что рюкзак полный.
	if v := &e.vigil; !v.leapt.IsZero() && !v.guess && e.g.Now().Sub(v.leapt) < deadWalk {
		err = errReborn
		e.mishap("death", false, "")
	} else {
		v.on, v.field, v.sure, v.leapt = true, false, natroOnly, time.Time{}
		if e.froze() {
			v.stood = max(v.stood, deadStood)
		}
		here, selling, err = walk()
	}
	if !errors.Is(err, errReborn) {
		e.vigil = vigil{}
		if err == nil {
			e.knocked(0)
		}
		return here, selling, err
	}
	e.spill("погиб по дороге домой")
	st, p, blind := e.State().At, place{}, e.vigil.blind
	if e.cut.r != nil {
		p = e.cut.place(e)
	}
	if here, selling, err = e.risen(); err == nil && !here && (blind || e.vigil.blind) {
		e.say("Улья рядом нет, персонаж не погиб. Иду дальше по дороге")
		e.stage(st)
		return on(p)
	}
	e.reborn, e.passed, e.knocks = true, nil, nil // дорога не пройдена, и чему-то учиться по ней нельзя
	return here, selling, err
}

// alive: показалось, что персонаж погиб и появился у улья, а пыльца всё ещё при нём. Гибель опустошает рюкзак, значит, это была
// камера или чужая подсказка, и дорогу бросать незачем: с дороги Natro её уже не продолжить. Число в рюкзаке может чуть
// отстать, поэтому сначала просто идёт дальше.
func (e *Engine) alive() bool {
	v := &e.vigil
	if !v.sure || v.leapt.IsZero() || !e.loaded() {
		return false
	}
	if e.g.Now().Sub(v.leapt) > time.Second {
		v.leapt, v.home, v.blind, v.last, v.stood, v.whole, v.rolled = time.Time{}, false, false, nil, 0, nil, time.Time{}
	}
	return true
}

// missedDeath: персонаж погиб, а сам момент макрос не видел, потому что впереди было другое окно или компьютер замер. Значит, он
// у улья или недалеко, и risen найдёт улей по земле.
func (e *Engine) missedDeath() {
	e.mishap("death", false, "")
	if v, now := &e.vigil, e.g.Now(); now.Sub(v.leapt) > deadWalk {
		v.leapt, v.yaw, v.turn = now, e.yaw, e.yaw
	}
}

// risen: персонаж погиб и появился у улья, а потом мог от него отойти. Возвращается и готовится к новому кругу без ресета.
func (e *Engine) risen() (here, selling bool, err error) {
	v := e.vigil
	e.vigil = vigil{}
	if v.leapt.IsZero() || e.g.Now().Sub(v.leapt) > deadWalk {
		return false, false, nil
	}
	e.releaseAll()
	e.stage(0)
	pitched := false
	if v.turn != v.yaw && e.hiveHint() == noHint {
		if err := e.camera(); err != nil {
			return false, false, err
		}
		pitched = true
		p, near := e.groundNow(camPitch).plate(), e.padMemos()
		a, _ := e.locate(p, e.yaw-v.yaw, near)
		if b, _ := e.locate(p, e.yaw-v.turn, near); b.like > a.like {
			v.yaw = v.turn
		}
	}
	gone, went := rotated(e.goneSince(v.leapt), -v.yaw), e.went
	off := e.yaw - v.yaw
	e.yaw = off // у улья игра ставит камеру ровно, а повернуть её с тех пор мог только сам макрос
	if err := e.turn(-off); err != nil {
		return false, false, err
	}
	if err := e.sleep(150 * time.Millisecond); err != nil {
		return false, false, err
	}
	if e.hiveHint() == noHint {
		if !pitched { // без неё не видно, сколько прошёл
			if err := e.camera(); err != nil {
				return false, false, err
			}
			pitched = true
		}
		if _, err := e.goBy(gone.times(-1)); err != nil {
			return false, false, err
		}
	}
	if e.hiveHint() == noHint { // сколько прошёл, известно только примерно, а по земле у улья видно точно
		at, ok, err := e.square()
		if err != nil {
			return false, false, err
		}
		if ok {
			e.note(fmt.Sprintf("По земле улей в %.0f студах, подхожу", at.far(spotXY{})))
			if _, err := e.goBy(at.times(-1)); err != nil {
				return false, false, err
			}
		}
	}
	if e.hiveHint() == noHint {
		if near, err := e.pushedOff(&prowl{}, 6); err != nil {
			return false, false, err
		} else if !near { // вернуться туда, откуда начал искать
			_, err := e.goBy(went.sub(e.went))
			e.yaw = v.yaw
			return false, false, err
		}
	}
	if !pitched {
		if err := e.camera(); err != nil {
			return false, false, err
		}
	}
	if ok, err := e.sureHome(); err != nil {
		return false, false, err
	} else if !ok {
		e.note("Подсказка здесь не от улья, и земля не та: персонаж не погиб")
		_, err := e.goBy(went.sub(e.went))
		e.yaw, e.vigil.blind = v.yaw, true
		return false, false, err
	}
	if e.loaded() { // гибель опустошила бы рюкзак
		e.say("Пришёл к своему улью")
	} else {
		e.say("Персонаж погиб и появился у улья. Ресет не нужен")
	}
	e.atHive()
	return true, e.hiveHint() == isSelling, e.steady(false)
}

// sureHome проверяет, у улья ли персонаж, когда камера уже отъехала: по тексту подсказки, а если его не прочитать, то по земле.
func (e *Engine) sureHome() (bool, error) {
	for range 4 {
		if e.hiveHint() != noHint {
			return true, nil
		}
		if err := e.sleep(100 * time.Millisecond); err != nil {
			return false, err
		}
	}
	f, _, _ := onPad(e.pad, e.groundNow(camPitch).plate())
	return f.place(), nil
}

// padReach — на сколько студов вокруг искать землю своего улья. Соседний в 36 студах, и пол у них похож. Если макрос выйдет к
// соседнему, подсказки там не будет, и он сделает ресет, как раньше.
const padReach = 24

// padSure — насколько земля у улья должна быть похожа на прежнюю, если её повернуть, чтобы макрос тронул камеру. На настоящих
// снимках пол в плитку, повёрнутый на четверть круга, похож сам на себя на 86%, а прямо в это время на 92%.
const (
	padSure = .8
	padMore = .2 // и на сколько больше, чем без поворота
)

// onPad ищет по земле, где персонаж от улья и на сколько шагов повёрнута камера. Если это видно неясно, считает, что ровно.
func onPad(pad, p *plate) (f fit, turn int, was float64) {
	now := pad.seek(p, spotXY{}, padReach)
	for n := 1; n < 8; n++ {
		if g := pad.seek(p.spun(-n), spotXY{}, padReach); g.place() && g.like > f.like {
			f, turn = g, n
		}
	}
	if turn == 0 || f.like < max(padSure, now.like+padMore) {
		return now, 0, now.like
	}
	return f, turn, now.like
}

// square сверяет камеру по земле у улья и говорит, где от него персонаж. Если он появился там посреди поворота, макрос мог
// ошибиться на шаг, и тогда вся дорога к пушке уходила вбок.
func (e *Engine) square() (at spotXY, ok bool, err error) {
	f, turn, was := onPad(e.pad, e.groundNow(camPitch).plate())
	if turn == 0 {
		return f.at, f.place(), nil
	}
	e.note(fmt.Sprintf("Камера у улья стоит криво: земля похожа на %.0f%%, а повёрнутая на %.0f%%. Поправляю", was*100, f.like*100))
	e.yaw = around8(turn)
	return f.at, true, e.turn(-e.yaw)
}

package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"time"
)

// Дорога с поля домой пешком. Она состоит из трёх кусков, и каждый начинается там, где персонаж упёрся в угол:
//  1. с любого места поля в угол на самом поле,
//  2. оттуда в общий угол у красной пушки,
//  3. от угла к своему улью.
// Первые два записываются один раз для поля (Name — поле, Hive = 0), третий один раз для улья (Hive — его номер).

const (
	fieldPress  = 2500 * time.Millisecond // с дальнего края поля до угла ещё надо дойти
	cannonPress = 1200 * time.Millisecond
)

var errFar = errors.New("не дошёл до улья пешком. Запиши дорогу домой заново")

// turns — на сколько шагов вправо камера повернулась за дорогу.
func turns(evs []Event) (n int) {
	for _, ev := range evs {
		switch {
		case ev.Down && ev.Key == KeyRight:
			n++
		case ev.Down && ev.Key == KeyLeft:
			n--
		}
	}
	return n
}

// turn поворачивает камеру на n шагов вправо, а если n меньше нуля, то влево.
func (e *Engine) turn(n int) error {
	before := e.standing()
	if err := e.spin(n); err != nil {
		return err
	}
	return e.squared(before, n*e.turnSign())
}

// spin только нажимает, без проверки.
func (e *Engine) spin(n int) error {
	k := KeyRight
	if n < 0 {
		k, n = KeyLeft, -n
	}
	for range n {
		if err := e.tap(k); err != nil {
			return err
		}
		if err := e.sleep(150 * time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

// sides — в какие стенки человек упирался: последняя клавиша вперёд или назад и последняя вбок.
// since отбрасывает то, что отпущено раньше этого времени. После поворота камеры прежние стороны уже не те.
func sides(evs []Event, since int) []Key {
	var ahead, side Key
	from := map[Key]int{}
	for _, ev := range evs {
		switch {
		case ev.Down && (ev.Key == KeyLeft || ev.Key == KeyRight):
			ahead, side = "", ""
			for k := range from {
				from[k] = ev.Ms
			}
		case !isWalk(ev.Key):
		case ev.Down:
			from[ev.Key] = ev.Ms
		default:
			held := ev.Ms - from[ev.Key]
			delete(from, ev.Key)
			if held < 200 || ev.Ms < since {
				break
			}
			if ev.Key == KeyW || ev.Key == KeyS {
				ahead = ev.Key
			} else {
				side = ev.Key
			}
		}
	}
	return slices.DeleteFunc([]Key{ahead, side}, func(k Key) bool { return k == "" })
}

// hold держит клавиши вместе. Упершись в одну стенку, персонаж скользит вдоль неё до второй.
func (e *Engine) hold(keys []Key, d time.Duration) error {
	if len(keys) == 0 {
		return nil
	}
	defer func() {
		for _, k := range keys {
			e.press(k, false)
		}
	}()
	for _, k := range keys {
		if err := e.press(k, true); err != nil {
			return err
		}
	}
	return e.sleep(d)
}

// untilStill держит клавиши, пока персонаж не упрётся по-настоящему, но не дольше d.
// Сколько прошёл, пока не упёрся, складывает в e.went.
func (e *Engine) untilStill(keys []Key, d time.Duration) error {
	start := e.g.Now()
	eyes, end := e.feeler(), start.Add(d)
	defer func() {
		took := e.g.Now().Sub(start)
		if eyes.still > feelStill {
			took -= time.Duration(eyes.still) * feelEvery
		}
		dx, dy := way(keys)
		e.went = e.went.add(rotated(spotXY{dx, dy}.times(e.speed*max(0, took.Seconds())), e.yaw))
	}()
	defer func() {
		for _, k := range keys {
			e.press(k, false)
		}
	}()
	for {
		if d, err := e.awayFor(awayMost); err != nil {
			return err
		} else if d > 0 {
			start, end = start.Add(d), end.Add(d)
			eyes.reset()
		}
		left := end.Sub(e.g.Now())
		if left <= 0 || eyes.feel(keys, 0) > feelStill {
			return nil
		}
		if err := e.sleep(min(left, 30*time.Millisecond)); err != nil {
			return err
		}
	}
}

func (e *Engine) squeeze(keys []Key, d time.Duration) error {
	for _, k := range keys {
		if err := e.press(k, true); err != nil {
			return err
		}
	}
	e.leaning(true)
	if err := e.untilStill(keys, d); err != nil {
		return err
	}
	return e.sleep(300 * time.Millisecond)
}

// wander немного ходит по полю рисунком и бросает его на середине: так проверяется, что домой можно уйти с любого места.
func (e *Engine) wander(cfg Config, field string, d time.Duration) error {
	end := e.g.Now().Add(d)
	for {
		for _, l := range cfg.legs(field) {
			left := end.Sub(e.g.Now())
			if left <= 0 || len(l.keys) == 0 {
				return nil
			}
			if err := e.hold(l.keys, min(left, time.Duration(l.studs/e.pace()*float64(time.Second)))); err != nil {
				return err
			}
		}
	}
}

// walkBack ведёт с поля к улью. here — дошёл, selling — пыльца уже сдаётся. Если сбился, сначала спасается сам.
func (e *Engine) walkBack(cfg Config, field *Route) (here, selling bool, err error) {
	return e.guarded(func() (bool, bool, error) { return e.wayBack(cfg, field) }, func(p place) (bool, bool, error) { return e.wayOn(cfg, field, p) })
}

func (e *Engine) wayBack(cfg Config, field *Route) (here, selling bool, err error) {
	_, ok := e.store.homes()[cfg.Hive]
	if _, ok2 := e.store.backs()[field.Name]; !ok || !ok2 {
		return false, false, nil
	}
	return e.orSaved(cfg, func() (bool, bool, error) { return e.walkHome(cfg, field) })
}

// orSaved ведёт к улью, а если персонаж сбился, помогает ему вернуться на дорогу.
func (e *Engine) orSaved(cfg Config, walk func() (here, selling bool, err error)) (here, selling bool, err error) {
	here, selling, err = walk()
	if here || err != nil && !errors.Is(err, errStuck) {
		return here, selling, err
	}
	for {
		saved, stop := e.rescue(cfg, true)
		if stop != nil {
			return false, false, stop
		} else if !saved {
			return false, false, err
		}
		if here, selling, err = e.atHome(cfg); here || err != nil {
			return here, selling, err
		}
	}
}

// atHome: дорога к улью пройдена. Если он не тут, сначала смотрит на землю: может, персонаж ещё на этой дороге.
func (e *Engine) atHome(cfg Config) (here, selling bool, err error) {
	if ok, err := e.hinted(400 * time.Millisecond); err != nil {
		return false, false, err
	} else if ok {
		return e.arrive()
	}
	if h, ok := e.store.homes()[cfg.Hive]; ok {
		home := slices.DeleteFunc(e.memos(false), func(m memo) bool { return m.r.ID != h.ID })
		if p, ok := e.locate(e.groundNow(camPitch).plate(), e.yaw, home); ok {
			e.note("Улья не видно, но место знакомое: " + p.String())
			if err := e.resume(p, e.yaw); err != nil {
				return false, false, err
			}
		}
	}
	return e.arrive()
}

func (e *Engine) walkHome(cfg Config, field *Route) (here, selling bool, err error) {
	h, ok := e.store.homes()[cfg.Hive]
	if _, ok2 := e.store.backs()[field.Name]; !ok || !ok2 {
		return false, false, nil
	}
	home, err := e.store.route(h.ID)
	if err != nil {
		return false, false, err
	}
	back, err := e.backTo(field, stCannon)
	if err != nil {
		return false, false, err
	}
	if err := e.straight(back); err != nil {
		return false, false, err
	}
	e.keep("в углу по дороге домой.png")
	roadName := ""
	if road, err := e.store.road(cfg.Hive); err == nil {
		roadName = road.Name
		err := e.inCorner(road, sides(road.Events, 0))
		if errors.Is(err, errOff) {
			e.failed()
			return false, false, nil // дальше макрос вернётся к улью ресетом
		} else if err != nil {
			return false, false, err
		}
	}
	if e.likeness > 0 && e.likeness < slotLike {
		was := e.likeness
		if err := e.slipOut(); err != nil {
			return false, false, err
		}
		if share, ok := e.looksLike(cornerShot(roadName)); ok {
			e.note(fmt.Sprintf("Встал в угол заново: было похоже на %.0f%%, стало на %.0f%%", was*100, share*100))
			e.settled(share)
		}
	}
	e.stage(stHome)
	if err := e.play(home); err != nil {
		return false, false, err
	}
	if here, selling, err = e.atHome(cfg); here {
		e.settled(1) // раз дошёл, угол у пушки был тот
		e.proven()
	}
	return here, selling, err
}

// slotLike: в самом углу вид совпадает хотя бы на 85%, а в щели за столбом только на 70%.
const slotLike = .8

var against = map[Key]Key{KeyW: KeyS, KeyS: KeyW, KeyA: KeyD, KeyD: KeyA}

// slipOut выводит персонажа из щели между столбом улья и стенкой у пушки. С поля он идёт вдоль стенки и проскакивает угол
// на несколько студов вперёд, а дорога к улью записана от самого угла. Поэтому макрос отходит назад и вбок и встаёт в угол
// заново: сначала вперёд до столба, потом вбок до стенки. Так щели на пути нет, с какой бы клавиши ни начиналась дорога домой.
func (e *Engine) slipOut() error {
	return e.steps([]slipStep{{KeyS, 5, false}, {KeyA, 4, false}, {KeyW, 26, true}, {KeyD, 14, true}})
}

// alongHives: персонаж мог проскочить за столб соседнего улья, до угла ещё целый улей. Отходит от ульев и идёт вдоль них
// до стенки у пушки, но не дальше far студов. Если он и так в углу, то в него и вернётся.
func (e *Engine) alongHives(far float64) error {
	return e.steps([]slipStep{{KeyS, 11, false}, {KeyD, far, true}, {KeyW, 26, true}, {KeyD, 14, true}})
}

// hiveStep — на столько студов отстоят друг от друга соседние ульи.
const hiveStep = 37.0

type slipStep struct {
	k     Key
	studs float64
	wall  bool // идти, пока не упрётся, но не дальше
}

func (e *Engine) steps(list []slipStep) error {
	speed := e.pace()
	for _, step := range list {
		most, err := time.Duration(step.studs/speed*float64(time.Second)), error(nil)
		if step.wall {
			if err = e.press(step.k, true); err == nil {
				err = e.untilStill([]Key{step.k}, most)
			}
		} else {
			err = e.hold([]Key{step.k}, most)
		}
		if err != nil {
			return err
		}
		if err := e.sleep(100 * time.Millisecond); err != nil {
			return err
		}
	}
	if t := e.walked; t != nil && len(t.seen) > 0 { // конец дороги здесь, а не там, где он был до этого
		if p := e.groundNow(camPitch).plate(); p != nil && p.many >= plateLeast && t.seen[len(t.seen)-1].end {
			t.seen[len(t.seen)-1].p = p
		}
	}
	return nil
}

// backTo ведёт с любого места поля до конца этапа until: в угол поля или дальше, в угол у пушки.
func (e *Engine) backTo(field *Route, until int) (*Route, error) {
	back, err := e.store.route(e.store.backs()[field.Name].ID)
	if err != nil {
		return nil, err
	}
	e.releaseAll()
	e.stage(stWall)
	if err := e.turn(back.Turn - turns(field.Events)); err != nil {
		return nil, err
	}
	if err := e.level(back); err != nil {
		return nil, err
	}
	e.setOff(back)
	if err := e.play(partRoute(back)); err != nil {
		return nil, err
	}
	if err := e.squeeze(sides(back.Part, 0), fieldPress); err != nil {
		return nil, err
	}
	if err := e.edge(back); err != nil {
		return nil, err
	}
	e.keep("в углу поля.png")
	e.moment("угол поля")
	if until == stWall {
		return back, nil
	}
	e.stage(stCannon)
	e.vigil.leant = e.g.Now()
	if err := e.play(back); err != nil {
		return nil, err
	}
	e.vigil.on = false // у пушки своя подсказка
	return back, e.toCannon(back)
}

const (
	edgeOff  = 45.0            // на сколько отойти от стенки, чтобы обойти то, что закрыло угол
	edgeTurn = 2               // сколько раз пробовать
	edgeWait = 4 * time.Second // столько идти до стенки
	edgeNear = 12.0            // отпечатки не дальше стольких студов от начала дороги видны из угла
	edgeFirm = 1.5             // настолько может ошибиться сдвиг между соседними отпечатками земли

	edgeLooks = 2                      // столько раз посмотреть ещё, прежде чем уйти из угла
	edgeLook  = 400 * time.Millisecond // и через столько
)

// edge проверяет по земле, что это тот угол поля, откуда начинается дорога домой. У края поля бывает ещё одна стенка, и
// персонаж останавливается в ней. Тогда отходит на поле и идёт в угол заново: сначала до одной стенки, потом до другой.
func (e *Engine) edge(back *Route) error {
	walls := sides(back.Part, 0)
	if len(walls) < 2 || e.sureEdge[back.ID] {
		return nil
	}
	marks := e.edgeMarks(back)
	var before *plate // земля в углу, который макрос принял за чужой
	for try := 0; ; try++ {
		wrong, p, err := e.wrongEdge(marks)
		if err != nil {
			return err
		}
		if !wrong {
			e.notEdge = 0
			return nil
		}
		if before != nil {
			if f := before.seek(p, spotXY{}, 3); f.like >= plateSure { // обошёл всё вокруг и пришёл туда же: угол тот, изменилась земля
				e.note("Пришёл в тот же угол поля, значит, он верный")
				if e.sureEdge == nil {
					e.sureEdge = map[string]bool{}
				}
				e.sureEdge[back.ID], e.notEdge = true, 0
				return nil
			}
		}
		if before = p; try == edgeTurn {
			break
		}
		e.say("Это не тот угол поля, иду в него заново")
		first, second := walls[1], walls[0]
		if try > 0 {
			first, second = second, first
		}
		dx, dy := way([]Key{second})
		if _, err := e.goBy(spotXY{-dx, -dy}.times(edgeOff)); err != nil {
			return err
		}
		for _, keys := range [][]Key{{first}, {second}, walls} {
			for _, k := range keys {
				if err := e.press(k, true); err != nil {
					return err
				}
			}
			if err := e.untilStill(keys, edgeWait); err != nil {
				return err
			}
		}
		if err := e.sleep(300 * time.Millisecond); err != nil {
			return err
		}
	}
	if e.notEdge++; e.notEdge%2 == 0 { // говорит так второй раз подряд: наверное, изменилась сама игра, и дорогу надо запомнить заново
		return nil
	}
	return errStuck
}

// edgeMark — отпечаток у начала дороги домой, его видно из угла поля.
type edgeMark struct {
	p    *plate
	at   spotXY
	firm bool
}

// edgeMarks — чем проверить угол поля. Пусто, если по этим отпечаткам нельзя сказать «угол не тот».
func (e *Engine) edgeMarks(back *Route) (out []edgeMark) {
	old, firm := e.recall(back.ID), false
	if old == nil {
		return nil
	}
	road := newTrailRoad(back, e.Config().Speed, e.readWalls(back))
	for i, m := range old.marks {
		if _, at, far := road.where(m.ms); m.good >= 2 && m.yaw == 0 && far <= edgeNear {
			k := edgeMark{m.p, at, old.firm(road, i)}
			out, firm = append(out, k), firm || k.firm
		}
	}
	if !firm {
		return nil
	}
	return out
}

// wrongEdge: персонаж точно не в том углу. Землю могла закрыть вспышка или пчела, они уходят, поэтому смотрит несколько раз.
func (e *Engine) wrongEdge(marks []edgeMark) (bool, *plate, error) {
	if len(marks) == 0 {
		return false, nil, nil
	}
	for look := 0; ; look++ {
		p := e.groundNow(camPitch).plate()
		if p == nil || p.many < plateLeast || !elsewhere(marks, p) {
			return false, p, nil
		}
		if look == edgeLooks {
			return true, p, nil
		}
		if err := e.sleep(edgeLook); err != nil {
			return false, nil, err
		}
	}
}

// elsewhere: земля p не похожа ни на один отпечаток у начала дороги.
func elsewhere(marks []edgeMark, p *plate) bool {
	for _, m := range marks {
		if f := m.p.seek(p, m.at.times(-1), markReach); f.like >= plateSure || m.firm && f.like >= plateSure-.1 {
			return false
		}
		if f, _ := m.p.through(p, m.at.times(-1), markReach); m.firm && f.ok() { // или весь экран закрыт цветной пеленой
			return false
		}
	}
	return true
}

// firm: на отпечатке i земля, а не листва и не стенка перед камерой. Земля на соседних отпечатках сдвинута ровно на столько,
// сколько между ними прошёл персонаж. Всё, что выше неё, сдвигается сильнее, а листва не сходится совсем.
func (t *trace) firm(road *trailRoad, i int) bool {
	m := t.marks[i]
	_, at, _ := road.where(m.ms)
	for _, j := range [2]int{i - 1, i + 1} {
		if j < 0 || j >= len(t.marks) || t.marks[j].yaw != m.yaw {
			continue
		}
		_, on, _ := road.where(t.marks[j].ms)
		step := on.sub(at)
		if f := m.p.seek(t.marks[j].p, step, 3); step.far(spotXY{}) <= 2*markEvery && f.ok() && f.at.far(step) <= edgeFirm {
			return true
		}
	}
	return false
}

// toCannon дожимает персонажа в угол у пушки.
func (e *Engine) toCannon(back *Route) error {
	return e.squeeze(sides(back.Events, back.Ms-4000), cannonPress)
}

// straight ставит камеру ровно, как после ресета.
func (e *Engine) straight(back *Route) error { return e.turn(-back.Turn - turns(back.Events)) }

// arrive проверяет, что персонаж стоит у своего улья, и если нет, ищет его рядом: сначала в паре шагов, потом у соседних ульев.
// С пыльцой в рюкзаке подсказка у улья может быть другой, тогда улей видно по тому, что после E пыльцы становится меньше.
// Но если подсказка с пыльцой уже хоть раз была видна, вслепую нажимать незачем.
// Ищет по кругу: ошибиться можно и вдоль ульев, и поперёк, а подсказка видна только рядом. Круг не оставляет внутри мест,
// мимо которых персонаж не прошёл. Потом шире вдоль ульев, уже со своей линии: дорога почти вся идёт вдоль них.
func (e *Engine) arrive() (here, selling bool, err error) {
	var p prowl
	for i, step := range []struct {
		k     Key
		studs float64
	}{{}, {KeyA, 7}, {KeyS, 6}, {KeyD, 14}, {KeyW, 12}, {KeyA, 14}, {KeyS, 6}, {KeyA, 13}, {KeyD, 40}, {KeyS, 7}, {KeyA, 40}} {
		if i == 0 {
			_, err = e.hinted(400 * time.Millisecond)
		} else {
			_, err = p.step(e, step.k, step.studs)
		}
		if err != nil {
			return false, false, err
		}
		v, ok := e.look()
		switch e.hint() {
		case canSell:
			e.hintFull = e.hintFull || ok && v >= .01
			return true, false, nil
		case isSelling:
			return true, true, nil
		}
		if e.hintFull || !ok || v < 0.01 || i > 5 {
			continue
		}
		was, read := e.have, e.g.Now().Sub(e.readAt) < time.Second
		if err := e.tap(KeyE); err != nil {
			return false, false, err
		}
		for range 4 {
			if err := e.sleep(300 * time.Millisecond); err != nil {
				return false, false, err
			}
			now, ok := e.look()
			if !ok {
				continue
			}
			if nowRead := e.g.Now().Sub(e.readAt) < time.Second; read && nowRead && e.have < was || !read && !nowRead && now < v-0.005 {
				return true, true, nil
			}
		}
	}
	e.failed()
	e.hintFull = false // вдруг подсказка теперь другая
	e.keep("не дошёл до улья.png")
	e.spill("не дошёл до улья")
	return false, false, nil
}

// --- запись дороги домой ---

// RecordBack записывает дорогу от поля до угла у пушки, а если для этого улья ещё нет дороги от угла, то и её.
func (e *Engine) RecordBack(field string) error {
	if natroOnly {
		return errNatro
	}
	return e.recordBack(field, 0)
}

// recordBack: only — записать лишь один этап, остальные оставить прежними.
func (e *Engine) recordBack(field string, only int) error {
	cfg := e.Config()
	if _, err := e.store.road(cfg.Hive); err != nil {
		return err
	}
	out := e.fieldRoute(field)
	if out == nil {
		return errors.New("сначала запиши путь до поля")
	}
	old, had := e.store.backs()[field]
	r := Route{Name: field, Back: true}
	if only > 0 {
		q, err := e.store.route(old.ID)
		if err != nil {
			return err
		}
		r = *q
	}
	e.retry(func() error { return e.recordBack(field, only) })
	return e.begin("record", func() error {
		if err := e.ready(); err != nil {
			return err
		}
		e.set(func(s *State) { s.Field = field })
		if err := e.prepare(true); err != nil {
			return err
		}
		e.stage(stField)
		if err := e.play(out); err != nil {
			return err
		}
		if only == stCannon {
			if _, err := e.backTo(out, stWall); err != nil {
				return err
			}
		} else {
			if only == 0 {
				r.Turn = turns(out.Events)
			} else if err := e.turn(r.Turn - turns(out.Events)); err != nil {
				return err
			}
			if err := e.recordWall(&r, field); err != nil {
				return err
			}
		}
		if only != stWall {
			if err := e.recordCannon(&r); err != nil {
				return err
			}
		}
		home, ok := e.store.homes()[cfg.Hive]
		if _, err := e.putRoad(&r); err != nil {
			return err
		}
		e.set(func(s *State) { s.Rev++ })
		// последний этап пишется вместе с остальными, если его ещё нет или прошлый раз он писался вместе с этой же дорогой
		if only == 0 && !e.shared() && (!ok || had && home.Made.After(old.Made)) {
			if _, err := e.partHome(cfg.Hive); err != nil {
				return err
			}
		}
		e.recorded(r, only)
		return nil
	})
}

// recordWall пишет кусок с поля в угол этого поля. Персонаж уже стоит на поле.
func (e *Engine) recordWall(r *Route, field string) error {
	got, err := e.part(stWall, "Упрись в угол поля и нажми F2")
	if err != nil {
		return err
	}
	walls := sides(got.Events, 0)
	if len(walls) == 1 { // персонаж ещё стоит у этой стенки: до угла проще дойти сейчас, чем потом переписывать этап
		e.set(func(s *State) { s.OneWall = true })
		more, err := e.part(stWall, "Упор только в одну стенку. Иди вдоль неё до угла и нажми F2. Угла нет: просто нажми F2")
		e.set(func(s *State) { s.OneWall = false })
		if err != nil && !errors.Is(err, errStayed) {
			return err
		} else if err == nil {
			got = got.then(more)
			walls = sides(got.Events, 0)
		}
	}
	e.oneWall = false
	r.Part, r.PartMs, r.PartHaste, r.PartWalls, r.PartSeen = got.Events, got.Ms, got.Haste, got.Walls, true
	if len(walls) == 0 {
		return errors.New("до угла поля нужно дойти. Запиши ещё раз")
	}
	if len(walls) == 1 {
		e.note("на поле «" + field + "» упор только в одну стенку")
		e.oneWall = true
	}
	if err := e.handover(func() error { return e.squeeze(walls, fieldPress) }); err != nil {
		return err
	}
	e.keep("угол поля " + fileName(field) + ".png")
	return nil
}

// recordCannon пишет кусок из угла поля в угол у пушки и ставит камеру ровно.
func (e *Engine) recordCannon(r *Route) error {
	got, err := e.part(stCannon, "Дойди до угла у пушки, упрись в него и нажми F2")
	if err != nil {
		return err
	}
	r.Events, r.Ms, r.Haste, r.Walls, r.Watched, r.seen = got.Events, got.Ms, got.Haste, got.Walls, true, got.marks
	if err := e.handover(func() error { return e.toCannon(r) }); err != nil {
		return err
	}
	if err := e.straight(r); err != nil {
		return err
	}
	e.keep("угол у пушки, дорога домой.png")
	return nil
}

// RecordAll записывает поле целиком за один проход: туда, в угол поля, обратно к пушке, а если нужно, то и к улью.
// whole — писать и первый этап, от улья до пушки, то есть вообще всё с нуля.
func (e *Engine) RecordAll(field string, whole bool) error {
	if natroOnly {
		return errNatro
	}
	field, err := fieldName(field)
	if err != nil {
		return err
	}
	whole = whole && !e.shared()
	hive := e.Config().Hive
	if hive == 0 {
		return errors.New("сначала выбери номер своего улья")
	}
	if _, err := e.store.road(hive); err != nil && !whole {
		return err
	}
	e.retry(func() error { return e.RecordAll(field, whole) })
	return e.begin("record", func() error {
		if err := e.ready(); err != nil {
			return err
		}
		e.set(func(s *State) { s.Field = field })
		if err := e.prepare(!whole); err != nil {
			return err
		}
		if whole {
			got, err := e.part(stOut, "Дойди до угла у пушки, упрись в него и нажми F2")
			if err != nil {
				return err
			}
			name := fmt.Sprintf("Улей %d", hive)
			got.Ms = press(got.Events, got.Ms)
			walls := sides(got.Events, 0)
			if len(walls) == 0 {
				return errors.New("до угла у пушки нужно дойти. Запиши ещё раз")
			}
			if err := e.handover(func() error { return e.squeeze(walls, cannonPress) }); err != nil {
				return err
			}
			e.keep(cornerShot(name))
			if _, err := e.saveRoad(name, hive, got); err != nil {
				return err
			}
			e.set(func(s *State) { s.Rev++ })
		}
		got, err := e.part(stField, "Дойди до середины поля и нажми F2")
		if err != nil {
			return err
		}
		e.keep("конец записи " + fileName(field) + ".png")
		if _, err := e.saveRoad(field, 0, got); err != nil {
			return err
		}
		e.set(func(s *State) { s.Rev++ })
		r := Route{Name: field, Back: true, Turn: turns(got.Events)}
		if err := e.recordWall(&r, field); err != nil {
			return err
		}
		if err := e.recordCannon(&r); err != nil {
			return err
		}
		if _, err := e.putRoad(&r); err != nil {
			return err
		}
		e.set(func(s *State) { s.Rev++ })
		if _, ok := e.store.homes()[hive]; whole || !ok && !e.shared() {
			if _, err := e.partHome(hive); err != nil {
				return err
			}
		}
		e.set(func(s *State) { s.Whole = true })
		e.recorded(r, 0)
		return nil
	})
}

// RecordHome записывает только последний кусок: от угла у пушки к улью.
func (e *Engine) RecordHome() error {
	if natroOnly {
		return errNatro
	}
	if e.shared() {
		return errShared
	}
	hive := e.Config().Hive
	if _, err := e.store.road(hive); err != nil {
		return err
	}
	e.retry(e.RecordHome)
	return e.begin("record", func() error {
		if err := e.ready(); err != nil {
			return err
		}
		e.set(func(s *State) { s.Field = "" })
		if err := e.prepare(true); err != nil {
			return err
		}
		r, err := e.partHome(hive)
		if err != nil {
			return err
		}
		e.recorded(r, stHome)
		return nil
	})
}

func (e *Engine) recorded(r Route, only int) {
	e.set(func(s *State) {
		s.Rev++
		s.Last, s.LastID, s.LastName, s.LastHive, s.LastBack, s.LastAt = "recorded", r.ID, r.Name, r.Hive, r.Back, only
	})
	e.g.Beep(true)
	if weak := e.oneWall; weak && r.Back {
		e.oneWall = false
		e.say("Записано, но на поле упор только в одну стенку. Перепиши этап 3 и упрись в угол, сразу в две")
		return
	}
	if e.State().Whole {
		e.say("%s: записано всё", r.Name)
	} else if only > 0 {
		e.say("Этап %d записан", only)
	} else {
		e.say("Дорога домой записана")
	}
}

func (e *Engine) partHome(hive int) (Route, error) {
	r := Route{Name: fmt.Sprintf("От угла к улью %d", hive), Hive: hive, Back: true}
	got, err := e.part(stHome, fmt.Sprintf("Дойди до своего улья %d, встань на него и нажми F2", hive))
	if err != nil {
		return r, err
	}
	r.Events, r.Ms, r.Haste, r.Walls, r.Watched, r.seen = got.Events, got.Ms, got.Haste, got.Walls, true, got.marks
	e.keep("конец дороги домой.png")
	if !e.home() {
		e.note("в конце дороги домой подсказки у улья не видно")
	}
	_, err = e.putRoad(&r)
	return r, err
}

// part записывает один кусок: человек идёт и жмёт F2.
func (e *Engine) part(step int, text string) (take, error) {
	e.g.Beep(true)
	e.say("%s", text)
	e.set(func(s *State) { s.Step, s.Phase, s.RecSec, s.Walls = step, "you", 0, 0 })
	got, err := e.capture(step != stCannon && step != stField)
	e.phase("macro")
	return got, err
}

// handover забирает управление посреди записи: ждёт, пока человек отпустит клавиши, и делает своё.
// Если человек в это время пошёл, дожимает ещё раз: в угол персонаж приходит откуда угодно.
func (e *Engine) handover(f func() error) error {
	for try := 0; ; try++ {
		e.say("Отпусти клавиши, дожимаю в угол")
		for quiet := 0; quiet < 5; quiet++ {
			if slices.ContainsFunc(recordKeys, e.g.Pressed) {
				quiet = -1
			}
			if err := e.sleep(60 * time.Millisecond); err != nil {
				return err
			}
		}
		e.guard = true
		err := f()
		e.guard = false
		if !errors.Is(err, errMoved) || try >= 5 {
			return err
		}
		e.releaseAll()
	}
}

// put сохраняет дорогу. Прежняя такая же остаётся рядом с пометкой .старый.
func (s Store) put(r *Route, now time.Time) (old map[string]bool, err error) {
	r.ID, r.Made = fmt.Sprint(time.Now().UnixMilli()), now
	p, _ := s.routePath(r.ID)
	for { // две дороги подряд не должны попасть в один файл
		if _, err := os.Stat(p); err != nil {
			break
		}
		time.Sleep(time.Millisecond)
		r.ID = fmt.Sprint(time.Now().UnixMilli())
		p, _ = s.routePath(r.ID)
	}
	if err := save(p, r); err != nil {
		return nil, fmt.Errorf("не смог сохранить дорогу: %w", err)
	}
	old = map[string]bool{}
	for _, q := range s.routes() {
		if q.Name == r.Name && q.Hive == r.Hive && q.Back == r.Back && q.ID != r.ID {
			old[q.ID] = true
			if p, err := s.routePath(q.ID); err == nil {
				os.Rename(p, p+".старый")
			}
		}
	}
	return old, nil
}

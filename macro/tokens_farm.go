package main

import (
	"errors"
	"fmt"
	"image"
	"maps"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Сбор токенов. Макрос ходит рисунком, но всё время смотрит на поле, и когда видит нужный токен, сворачивает к нему,
// а потом идёт дальше по рисунку. Где он сам и где токены, он держит в уме в студах от середины поля
// и на каждом взгляде поправляет себя: токены стоят на месте, значит, всё, что сдвинулось, сдвинулось из-за него.

type tokenFinder func(s snap) ([]token, error)

// prey — токен, который макрос помнит.
type prey struct {
	x, y    float64 // от середины поля: вправо и вперёд при ровной камере
	votes   []float64
	n, miss int           // сколько раз видел и сколько раз подряд не увидел там, где должен был
	gone    time.Duration // сколько времени его там уже нет
	since   time.Time     // когда заметил
	seen    time.Time
	near    time.Time // когда прошёл по нему
	tries   int       // сколько раз прошёл, а он всё лежит
}

// ring: это зелёный круг, в нём надо стоять, пока сверху не упадёт звезда или кокос.
func (p *prey) ring() bool { return kindGroup(p.kind()) == 1 }

// kindGroup: 0 токены, 1 зелёные круги, 2 мишени Precise Bee. Одно за другое макрос принять не может.
func kindGroup(kind int) int {
	switch {
	case kind < kindStar:
		return 0
	case kind < kindPrecise:
		return 1
	}
	return 2
}

// sure: видел его не один раз и не одно мгновение.
func (p *prey) sure() bool { return p.n >= 2 && p.seen.Sub(p.since) >= tokTrust }

func (p *prey) kind() int {
	k := 0
	for i, v := range p.votes {
		if v > p.votes[k] {
			k = i
		}
	}
	return k
}

type glance struct {
	list []token
	weak []token // находки, в которых нейросеть не уверена
	err  error
	at   time.Time     // когда сделан снимок
	done time.Time     // когда готов ответ
	shot time.Duration // сколько из этого делался снимок
	x, y float64
	yaw  int
	eye  lens
	view int // номер положения камеры
	img  *image.RGBA
	run  float64 // сколько к этому времени прошёл
	keys []Key   // и куда шёл

	posts  []spotXY // где увидел спринклеры, считая от персонажа
	sought bool     // искал ли их
}

type spot struct {
	x, y  float64
	until time.Time
}

type gatherer struct {
	rim        *plot // края поля, см. Config.rim
	e          *Engine
	field      string
	cfg        Config
	ranks      []int   // место каждого вида в списке человека, 0 самый важный
	was        Config  // настройки программы, с которыми сверялся в последний раз
	x, y       float64 // где персонаж
	dx, dy     float64 // куда он сейчас идёт, единичный вектор
	last       time.Time
	yaw        int // на сколько шагов вправо повёрнута камера
	low        bool
	moved      bool    // камеру хоть раз опускали
	hands      int     // сколько раз её возвращал после человека
	pitch      float64 // какой наклон, когда камера опущена
	view       int
	viewAt     time.Time // когда камера двигалась
	views      int       // сколько раз поворачивал
	blind      int       // сколько раз подряд поворот не получился
	noTurn     bool
	turns      int  // сколько поворотов поле подтвердило
	unsure     bool // нажимал, а поле не повернулось: куда смотрит камера, неизвестно
	yaw0       int  // куда камера смотрела в начале, по счёту нажатий
	dull       int  // сколько раз не понял, как наклонилась камера
	noTilt     bool
	left, top  float64 // дальше этого от середины не отходить
	list       []*prey
	bad        []spot // здесь лежит то, что не собирается
	mark       spot   // где стоит Precise Mark
	aim        *prey  // что выбрал
	goal       *prey  // куда идёт прямо сейчас: туда же или за токеном по пути
	busy       bool
	back       chan glance
	ready      *glance       // готовый ответ, которого дождался между шагами
	stood      *ground       // прошлый снимок земли
	stillAt    time.Time     // с какого времени она под персонажем одна и та же, хотя клавиши нажаты
	stirs      int           // сколько снимков подряд земля другая
	land       *glance       // снимок, по которому ещё не проверял, идёт ли персонаж
	wideAt     time.Time     // когда последний раз снимал окно целиком
	next       time.Time     // раньше этого снова не смотреть
	seen       time.Time     // с какого снимка последний ответ
	first      time.Time     // когда начал смотреть
	spent      time.Duration // сколько процессора программа потратила до этого
	looks      int           // сколько раз посмотрел
	shots      time.Duration // сколько всего ушло на снимки
	thoughts   time.Duration // и на нейросеть
	goodAt     time.Time     // когда последний раз было за чем идти
	got        map[int]int
	late       int // не успел
	stuck      int // не собралось
	firstError error
	eyes       *feeler
	run        float64 // сколько студов прошёл всего
	fence      fence   // куда не ходить, см. zones.go
	wise       *wise   // умный рисунок, см. smart.go
	born       time.Time
	style      string // каким рисунком ходит, для журнала
	posts      posts  // спринклеры на поле, см. sprinkler.go
	postAt     time.Time
}

const (
	tokReach   = 1.6                     // ближе подходить незачем, токен уже собран
	fieldRim   = 20.0                    // настолько дальше рисунка — уже за краем поля
	tokMargin  = 8.0                     // насколько можно выйти за рисунок
	tokDetour  = 16.0                    // насколько длиннее может стать дорога к главному токену ради тех, что ниже в списке
	tokMatch   = 4.0                     // один и тот же токен на двух взглядах не расходится дальше
	lookOften  = 45 * time.Millisecond   // чаще смотреть незачем, даже если процессор успевает
	lookWide   = 120 * time.Millisecond  // как часто снимать окно целиком: по нему макрос читает скорость и рюкзак
	tokTrust   = 80 * time.Millisecond   // если нейросеть не уверена, токен должен продержаться хотя бы столько
	tokLost    = 900 * time.Millisecond  // столько его не видно, значит, его забрали или он исчез
	tokGone    = 300 * time.Millisecond  // а если макрос по нему только что прошёл, хватит и этого
	viewEvery  = 9 * time.Second         // не чаще, пока токенов хватает
	viewIdle   = 2500 * time.Millisecond // столько без токенов, и пора посмотреть с другой стороны
	lowTilt    = 9.5                     // на сколько градусов опускать камеру
	marksKinds = "honeymark pollenmark"
)

func (e *Engine) canGather(cfg Config) bool { return e.finder != nil && cfg.Tokens }

// gather фармит поле field, собирая токены. tick — всё остальное, за чем надо следить на поле.
func (e *Engine) gather(cfg Config, field string, tick func() (bool, error)) (err error) {
	h := &gatherer{e: e, field: field, cfg: cfg, last: e.g.Now(), viewAt: e.g.Now(), goodAt: e.g.Now(), back: make(chan glance, 1), got: map[int]int{}, left: 14, top: 14, ranks: cfg.tokenRanks(), was: e.Config(), eyes: e.feeler(), born: e.g.Now(), yaw0: e.yaw, noTurn: e.noTurn, hands: e.hands}
	if !e.canGather(cfg) { // токены выключены, а обходить зоны надо
		h.firstError, h.cfg.TokenCam = errNoFinder, false
	}
	h.rim = cfg.rim(field)
	plan := h.indoors(h.path(cfg.legs(field)))
	h.fence.spot = e.onField(field)
	h.zoned(true)
	h.style = cfg.style(field)
	path := h.clip(plan)
	i, chased := 0, false
	var turned time.Time // когда перешёл к этому углу
	idle := 0            // сколько углов подряд прошёл, не сделав ни шага
	if cfg.smart(field) {
		h.ponder(cfg.size(field))
		path, i = h.ahead(), 1
	}
	defer func() { err = h.leave(err) }()
	defer e.trail.stop()
	for ; ; i = (i + 1) % len(path) {
		if h.wise != nil {
			path, i = h.ahead(), 1
		}
		to := path[i]
		wait := to.wait
		for {
			done, err := tick()
			h.last = h.last.Add(e.rested())
			if h.hands != e.hands { // камеру крутил человек, и макрос вернул её на место с обычным наклоном: старые снимки не годятся
				h.hands, h.low, h.moved, h.viewAt = e.hands, false, true, e.g.Now()
				h.view++
			}
			if err != nil || done {
				return err
			}
			h.move()
			if h.zoned(false) {
				if h.wise != nil {
					goto next
				}
				path = h.clip(plan)
				to = path[i]
			}
			if h.blocked() {
				goto next
			}
			if err := h.look(); err != nil {
				return err
			}
			if h.posts.wait(e.g.Now()) {
				if err := h.stop(); err != nil {
					return err
				}
				if err := h.nap(25 * time.Millisecond); err != nil {
					return err
				}
				h.trail()
				continue
			}
			h.choose()
			if err := h.camera(); err != nil {
				return err
			}
			if h.wise != nil { // сбегал за токеном: отсюда лучше может быть уже в другую сторону
				h.wise.step(h.x, h.y, h.clock())
				if was := chased; was && h.goal == nil {
					chased = false
					goto next
				}
				chased = h.goal != nil
			}
			gx, gy := h.nearMark(to.x, to.y)
			if h.goal != nil {
				gx, gy = h.goal.x, h.goal.y
			}
			far := math.Hypot(gx-h.x, gy-h.y)
			switch {
			case h.goal != nil && h.goal.ring() && h.arrived(h.goal, far):
				if err := h.await(); err != nil {
					return err
				}
			case h.goal == nil && (far < 1 || h.past(gx, gy)):
				if wait <= 0 {
					goto next
				}
				if err := h.stop(); err != nil {
					return err
				}
				wait -= 25 * time.Millisecond
			default:
				gx, gy = h.by(gx, gy)
				far = math.Hypot(gx-h.x, gy-h.y)
				if err := h.walk(gx-h.x, gy-h.y); err != nil {
					return err
				}
			}
			h.trail()
			// к близкой цели подходит мелкими шагами, иначе на большой скорости проскочит
			if err := h.nap(min(25*time.Millisecond, max(5*time.Millisecond, time.Duration(far/e.pace()*float64(time.Second))))); err != nil {
				return err
			}
		}
	next:
		if idle++; !turned.Equal(e.g.Now()) {
			turned, idle = e.g.Now(), 0
		} else if idle > len(path) { // все углы уже здесь: идти некуда, просто смотреть дальше
			if err := h.nap(25 * time.Millisecond); err != nil {
				return err
			}
		}
	}
}

type stop struct {
	x, y float64
	wait time.Duration
}

// path — углы рисунка. Заодно узнаёт, как далеко рисунок уходит от середины.
func (h *gatherer) path(legs []leg) []stop {
	var out []stop
	x, y := 0.0, 0.0
	for _, l := range legs {
		var dx, dy float64
		for _, k := range l.keys {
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
		s := stop{x, y, 0}
		if n := math.Hypot(dx, dy); n > 0 {
			x, y = x+dx/n*l.studs, y+dy/n*l.studs
			s.x, s.y = x, y
		} else {
			s.wait = time.Second
		}
		h.left, h.top = max(h.left, math.Abs(x)+tokMargin), max(h.top, math.Abs(y)+tokMargin)
		out = append(out, s)
	}
	return out
}

// --- ходьба ---

// move учитывает, сколько персонаж прошёл с прошлого раза.
func (h *gatherer) move() {
	now := h.e.g.Now()
	d := h.e.pace() * now.Sub(h.last).Seconds()
	if h.dx != 0 || h.dy != 0 {
		h.posts.froze(now, now.Sub(h.last), h.e.pace())
	}
	h.x, h.y, h.last = h.x+h.dx*d, h.y+h.dy*d, now
	if h.dx != 0 || h.dy != 0 {
		h.run += d
	}
}

// watchStill: если земля под персонажем несколько секунд не меняется, какие клавиши ни нажимай, он, скорее всего, погиб.
func (h *gatherer) watchStill(g *ground, at time.Time, walks bool) {
	old := h.stood
	h.stood = g
	if old == nil || old.eye != g.eye || !walks { // камеру повернули, сравнить не с чем
		return
	}
	if sameGround(old.dots(0, 0), g.dots(0, 0)) < groundSame {
		if h.stirs++; h.stirs > 1 {
			h.stillAt = time.Time{}
		}
		return
	}
	h.stirs = 0
	if h.stillAt.IsZero() {
		h.stillAt = at
	} else if at.Sub(h.stillAt) > deadStill {
		h.e.stoodAt = at
	}
}

// blocked замечает, что персонаж упёрся: токен за препятствием бросает, а сам считает себя там, где стоит.
// Ответ true значит, что и угол рисунка за препятствием, пора к следующему.
func (h *gatherer) blocked() bool {
	g := h.land // тот же снимок, на котором нейросеть искала токены: второй раз экран не снимается
	h.land = nil
	switch {
	case h.firstError != nil: // нейросеть не работает, снимков от неё нет
		h.eyes.pitch = h.lens(image.Point{}).pitch
		if h.eyes.feel(h.keys(), h.run) < feelStill {
			return false
		}
	case g == nil || g.view != h.view:
		return false
	default:
		soil := &ground{g.eye, g.img.SubImage(groundBox(g.eye)).(*image.RGBA)}
		h.watchStill(soil, g.at, len(g.keys) > 0)
		h.e.vigil.watch(h.e, soil, g.at)
		if h.eyes.see(soil, g.at, g.keys, g.run) < feelStill || !slices.Equal(g.keys, h.keys()) {
			return false
		}
	}
	miss := h.run - h.eyes.since
	h.x, h.y = h.x-h.dx*miss, h.y-h.dy*miss
	h.e.bumped(h.fence.spot, h.x, h.y, h.dx, h.dy)
	h.eyes.reset()
	h.e.halt()
	h.dx, h.dy = 0, 0
	if h.goal == nil {
		return true
	}
	h.bar(h.goal, 20*time.Second)
	h.aim, h.goal = nil, nil
	return false
}

func (h *gatherer) keys() []Key {
	return h.e.walkKeys(func(k Key) bool { return h.e.held[k] })
}

func (h *gatherer) past(x, y float64) bool {
	return h.dx*(x-h.x)+h.dy*(y-h.y) < 0 && math.Hypot(x-h.x, y-h.y) < 4
}

var rose = [8][]Key{{KeyW}, {KeyW, KeyD}, {KeyD}, {KeyS, KeyD}, {KeyS}, {KeyS, KeyA}, {KeyA}, {KeyW, KeyA}}

const walkOff = 28 * math.Pi / 180 // пока цель вбок не дальше этого, идёт прежней стороной

// walk идёт в сторону (dx, dy) одной из восьми сторон, с учётом того, как повёрнута камера.
func (h *gatherer) walk(dx, dy float64) error {
	want := math.Atan2(dx, dy)
	if h.dx != 0 || h.dy != 0 { // с прежнего направления сворачивает, только если оно заметно мимо
		off := math.Abs(math.Remainder(want-math.Atan2(h.dx, h.dy), 2*math.Pi))
		if off < walkOff {
			return nil
		}
	}
	h.move()
	n := int(math.Round(want/(math.Pi/4))) & 7
	keys := rose[(n-h.yaw)&7]
	for _, k := range []Key{KeyW, KeyA, KeyS, KeyD} {
		if !slices.Contains(keys, k) {
			h.e.press(k, false)
		}
	}
	h.dx, h.dy = 0, 0
	for _, k := range keys {
		if !h.e.held[k] {
			if err := h.e.press(k, true); err != nil {
				return err
			}
		}
	}
	h.dx, h.dy = math.Sincos(float64(n) * math.Pi / 4)
	if h.goal != nil {
		text := "Бегу за " + shortToken(h.goal.kind())
		if h.goal.ring() {
			text = "Бегу в круг: " + shortToken(h.goal.kind())
		}
		h.e.set(func(s *State) { s.Move = text })
	}
	return nil
}

func (h *gatherer) stop() error {
	h.move()
	for _, k := range []Key{KeyW, KeyA, KeyS, KeyD} {
		h.e.press(k, false)
	}
	h.dx, h.dy = 0, 0
	return nil
}

// arrived: стоит в круге. Кто уже встал, тот не топчется, пока не окажется у самого края.
func (h *gatherer) arrived(p *prey, far float64) bool {
	hold := ringHold(p.kind())
	if h.dx == 0 && h.dy == 0 {
		return far < hold
	}
	return far < hold/2 || far < hold && h.past(p.x, p.y)
}

func (h *gatherer) await() error {
	if h.dx == 0 && h.dy == 0 {
		return nil
	}
	text := "Стою в круге: " + shortToken(h.goal.kind())
	h.e.set(func(s *State) { s.Move = text })
	return h.stop()
}

// --- глаза ---

func (h *gatherer) lens(size image.Point) lens {
	if h.low {
		return lens{size, h.pitch}
	}
	return lens{size, camPitch}
}

// look забирает готовый взгляд и начинает новый. Нейросеть считает в стороне, персонаж её не ждёт.
func (h *gatherer) look() error {
	e := h.e
	if h.ready == nil {
		select {
		case g := <-h.back:
			h.ready = &g
		default:
		}
	}
	if g := h.ready; g != nil {
		if e.finderNow && e.g.Now().Before(g.done) { // симуляция: ответ ещё «считается»
			return nil
		}
		h.busy, h.ready = false, nil
		if g.err != nil {
			if h.firstError == nil {
				h.firstError = g.err
				e.note("Токены не вижу: " + g.err.Error())
			}
			return nil
		}
		h.looks, h.shots, h.thoughts = h.looks+1, h.shots+g.shot, h.thoughts+g.done.Sub(g.at)-g.shot
		h.next = g.done.Add(lookRest(g.shot, g.done.Sub(g.at)-g.shot))
		if e.finderNow {
			h.next = g.done.Add(e.finderRest)
		}
		if g.view == h.view {
			h.moor(g)
			h.learn(*g)
		}
		h.land = g
		h.obey()
	}
	if h.busy || h.firstError != nil || e.g.Now().Before(h.next) {
		return nil
	}
	size, ok := e.g.Window()
	if !ok {
		return nil
	}
	h.busy = true
	g := glance{at: e.g.Now(), x: h.x, y: h.y, yaw: h.yaw, eye: h.lens(size), view: h.view, run: h.run, keys: h.keys()}
	if h.first.IsZero() {
		h.first, h.spent = g.at, cpuSpent()
	}
	zone := h.zone(g.eye)
	take := zone.Union(groundBox(g.eye))
	if g.at.Sub(h.wideAt) >= lookWide || theTokens.shown() {
		take, h.wideAt = image.Rectangle{Max: size}, g.at
	}
	var about map[string]any
	if take.Size() == size {
		about = h.frame(g)
	}
	g.sought = h.wantPosts(g, take.Size() == size)
	see := func() {
		img, err := e.g.Capture(take)
		g.shot = e.g.Now().Sub(g.at)
		if err == nil {
			if g.img = img; take.Size() == size && !e.finderNow {
				e.whole.Store(&wideShot{img, g.at})
			}
			g.list, err = e.finder(snap{img, g.eye, zone})
			g.list, g.weak = strong(g.list)
			if g.sought {
				g.posts = e.posts(img, g.eye)
			}
		}
		g.err, g.done = err, e.g.Now().Add(e.finderTook)
		h.back <- g
		if about != nil && g.err == nil && g.img != nil {
			e.keepFrame(about, g)
		}
	}
	if e.finderNow {
		see()
	} else {
		go see()
	}
	return nil
}

// nap спит до следующего шага, но просыпается сразу, как только готов ответ нейросети или пора смотреть снова.
func (h *gatherer) nap(d time.Duration) error {
	e := h.e
	if e.finderNow {
		return e.sleep(d)
	}
	if err := e.sleep(0); err != nil {
		return err
	}
	if !h.busy && h.firstError == nil {
		d = min(d, max(time.Millisecond, h.next.Sub(e.g.Now())))
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case g := <-h.back:
		h.ready = &g
	case <-t.C:
	}
	return nil
}

// zone — где на экране лежат токены, за которыми макрос может пойти: рисунок ходьбы и немного вокруг.
// Остальной экран нейросеть не смотрит, это и быстрее, и легче для компьютера.
func (h *gatherer) zone(l lens) image.Rectangle {
	const more, step = 7.0, 2.0
	_, sin, cos, high, back := l.place()
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for y := -h.top - more; y <= h.top+more; y += step {
		for x := -h.left - more; x <= h.left+more; x += step {
			r, a := spin(x-h.x, y-h.y, -h.yaw)
			if math.Hypot(r, a) > 60 || (a+back)*cos+high*sin < 12 { // слишком далеко или уже под камерой
				continue
			}
			for _, up := range [2]float64{0, 2 * tokHigh} {
				u, v := l.screen(r, a, up)
				x0, y0, x1, y1 = min(x0, u), min(y0, v), max(x1, u), max(y1, v)
			}
		}
	}
	all := image.Rectangle{Max: l.size}
	if x0 > x1 {
		return all
	}
	edge := l.size.Y / 24  // нейросети нужно видеть, что вокруг токена
	all.Min.Y = 165 - edge // выше всегда полоски и значки игры
	if in := image.Rect(int(x0)-edge, int(y0)-edge, int(x1)+edge, int(y1)+edge).Intersect(all); in.Dx() >= 200 && in.Dy() >= 200 {
		return in
	}
	return image.Rectangle{Max: l.size}
}

// lookRest — сколько отдохнуть после взгляда, чтобы игре хватало процессора. На всё вместе, снимок и нейросеть,
// макрос тратит не больше шестнадцатой части процессора: на слабом меньше половины одного ядра, на самом сильном не больше целого.
func lookRest(shot, think time.Duration) time.Duration {
	share := clamp(float64(runtime.NumCPU())/16, .4, 1)
	work := shot.Seconds() + think.Seconds()*float64(eyeThreads())
	took := shot + think
	period := time.Duration(work / share * float64(time.Second))
	return min(time.Second, max(5*time.Millisecond, period-took, lookOften-took))
}

// obey: человек может двигать токены в списке, пока макрос фармит.
func (h *gatherer) obey() {
	c := h.e.Config()
	if slices.Equal(c.TokenOrder, h.was.TokenOrder) && maps.Equal(c.TokenLevel, h.was.TokenLevel) {
		return
	}
	h.was, h.cfg.TokenOrder, h.cfg.TokenLevel = c, c.TokenOrder, c.TokenLevel
	h.ranks = c.tokenRanks()
	h.aim, h.goal = nil, nil
}

// spin поворачивает вектор на n шагов камеры.
func spin(right, ahead float64, n int) (x, y float64) {
	s, c := math.Sincos(float64(n) * math.Pi / 4)
	return right*c + ahead*s, ahead*c - right*s
}

// remind: слабая находка там, где уже лежит такой же токен, значит, что он ещё на месте, просто его плохо видно
// за пчёлами и искрами. Токен, по которому макрос прошёл, она не держит: он как раз тает.
func (h *gatherer) remind(g glance, taken map[*prey]bool) {
	for _, t := range g.weak {
		px, py := t.mid()
		r, a, ok := g.eye.ground(px, py, tokHigh)
		if !ok || math.Hypot(r, a) >= 60 {
			continue
		}
		x, y := spin(r, a, g.yaw)
		x, y = g.x+x, g.y+y
		best, near := tokMatch, (*prey)(nil)
		for _, p := range h.list {
			if d := math.Hypot(p.x-x, p.y-y); d < best && !taken[p] && !p.ring() && p.near.IsZero() && p.n >= 2 && p.kind() == t.kind {
				best, near = d, p
			}
		}
		if near != nil {
			taken[near] = true
			near.miss, near.gone, near.seen = 0, 0, g.at
		}
	}
}

// learn сверяет увиденное с тем, что помнит.
func (h *gatherer) learn(g glance) {
	type found struct {
		token
		x, y, far float64
		p         *prey
	}
	gap := min(g.at.Sub(h.seen), 300*time.Millisecond) // сколько прошло с прошлого взгляда
	h.seen = g.at
	// чем чаще смотрит, тем меньше верит каждому отдельному взгляду
	trust := func(in float64) float64 { return 1 - math.Exp(-gap.Seconds()/in) }
	var all []found
	for _, t := range g.list {
		px, py := t.mid()
		r, a, ok := g.eye.ground(px, py, tokHigh)
		if t.ring != nil {
			r, a, ok = t.ring.right, t.ring.ahead, true
		}
		if far := math.Hypot(r, a); ok && far < 60 {
			x, y := spin(r, a, g.yaw)
			all = append(all, found{t, g.x + x, g.y + y, far, nil})
		}
	}
	slices.SortFunc(all, func(a, b found) int { return int(math.Copysign(1, a.far-b.far)) })
	taken := map[*prey]bool{}
	var ex, ey []float64
	for i := range all {
		f := &all[i]
		best := tokMatch
		for _, p := range h.list {
			d := math.Hypot(p.x-f.x, p.y-f.y)
			if kindGroup(p.kind()) != kindGroup(f.kind) {
				continue
			}
			if p.kind() != f.kind {
				d += 1.5
			}
			if d < best && !taken[p] {
				best, f.p = d, p
			}
		}
		if f.p != nil {
			taken[f.p] = true
			if f.p.n >= 2 && f.far < 35 && f.ring == nil {
				ex, ey = append(ex, f.x-f.p.x), append(ey, f.y-f.p.y)
			}
		}
	}
	var mx, my float64
	if len(ex) >= 2 { // все токены разом «уехали» в одну сторону: на самом деле это персонаж не там, где думал
		k := trust(.4)
		mx, my = middle(ex)*k, middle(ey)*k
		h.x, h.y = h.x-mx, h.y-my
	}
	for _, f := range all {
		f.x, f.y = f.x-mx, f.y-my
		if f.p == nil {
			f.p = &prey{x: f.x, y: f.y, votes: make([]float64, len(tokenKinds)), since: g.at}
			h.list = append(h.list, f.p)
			taken[f.p] = true
		}
		p := f.p
		k := max(trust(.3), 1/float64(p.n+1))
		p.x, p.y = p.x+(f.x-p.x)*k, p.y+(f.y-p.y)*k
		p.votes[f.kind] += f.sure
		p.n, p.miss, p.gone, p.seen = p.n+1, 0, 0, g.at
		if p.n == 2 && h.wise != nil && kindGroup(p.kind()) == 0 {
			h.wise.spawn(p.x, p.y, h.clock())
		}
	}
	h.remind(g, taken)
	h.list = slices.DeleteFunc(h.list, func(p *prey) bool {
		if taken[p] {
			return false
		}
		r, a := spin(p.x-g.x, p.y-g.y, -g.yaw)
		sx, sy := g.eye.screen(r, a, tokHigh)
		if g.at.Before(p.since) || sx > 0 && sy > 0 && sx < float64(g.eye.size.X) && sy < float64(g.eye.size.Y) && !covered(g.eye.size, sx, sy) {
			p.miss, p.gone = p.miss+1, p.gone+gap
		}
		near := !p.near.IsZero()
		if p.ring() { // упало: поймал тот, кто в эту секунду стоял внутри
			near = near && g.at.Sub(p.near) < time.Second
		}
		if p.ring() && p.miss >= 2 && g.at.Sub(p.since) > tokenKinds[p.kind()].life-200*time.Millisecond {
			p.gone = tokLost // пора было упасть, и круг погас
		}
		gone := p.miss >= 3 && p.gone >= tokLost || near && p.miss >= 2 && p.gone >= tokGone || g.at.Sub(p.seen) > 3*time.Second
		if gone && p.n >= 2 {
			switch {
			case near:
				h.collected(p.kind())
				if p.kind() == kindPrecise {
					h.mark = spot{p.x, p.y, p.near.Add(preciseLong)}
				}
			case p == h.aim:
				h.late++
			}
		}
		return gone
	})
	if !slices.Contains(h.list, h.aim) {
		h.aim = nil
	}
	if !slices.Contains(h.list, h.goal) {
		h.goal = nil
	}
}

func middle(v []float64) float64 {
	v = slices.Clone(v)
	slices.Sort(v)
	return (v[(len(v)-1)/2] + v[len(v)/2]) / 2
}

func (h *gatherer) collected(kind int) {
	h.got[kind]++
	id := tokenKinds[kind].ID
	h.e.set(func(s *State) {
		m := map[string]int{id: 1}
		for k, v := range s.Tokens {
			m[k] += v
		}
		s.Tokens = m // новый список, старый могут в это время читать
	})
}

// --- выбор ---

func (h *gatherer) level(p *prey) int { return h.cfg.tokenLevel(tokenKinds[p.kind()].ID) }

// barred: здесь лежит то, что не собирается.
func (h *gatherer) barred(p *prey) bool {
	now := h.e.g.Now()
	return slices.ContainsFunc(h.bad, func(b spot) bool {
		return now.Before(b.until) && math.Hypot(b.x-p.x, b.y-p.y) < tokMatch
	})
}

func (h *gatherer) bar(p *prey, long time.Duration) {
	now := h.e.g.Now()
	h.bad = append(slices.DeleteFunc(h.bad, func(b spot) bool { return now.After(b.until) }), spot{p.x, p.y, now.Add(long)})
	h.stuck++
}

// reach — сколько секунд бежать до токена. Второй ответ: стоит ли вообще, то есть можно ли его брать и успевает ли макрос.
func (h *gatherer) reach(p *prey) (float64, bool) {
	k := p.kind()
	lvl := h.level(p)
	if h.shy(p) {
		return 0, false
	}
	if p.ring() {
		return h.reachRing(p)
	}
	if lvl == tokNever || !p.near.IsZero() || !p.sure() && slices.Max(p.votes) < .75 {
		return 0, false
	}
	more := 0.0
	if kindGroup(k) == 2 {
		more = targetFar
	}
	if math.Abs(p.x) > h.left+more || math.Abs(p.y) > h.top+more || h.barred(p) {
		return 0, false
	}
	far := math.Hypot(p.x-h.x, p.y-h.y)
	if lvl == tokNear && far > 10 {
		return 0, false
	}
	way := far / h.e.pace()
	left := tokenKinds[k].life - h.e.g.Now().Sub(p.since)
	return way, way <= left.Seconds()+1
}

// fall — через сколько упадёт. Круг мог появиться раньше, чем его заметили, поэтому считаем с запасом.
func (h *gatherer) fall(p *prey) time.Duration {
	return tokenKinds[p.kind()].life - 400*time.Millisecond - h.e.g.Now().Sub(p.since)
}

// reachRing — то же, что reach, для зелёного круга: надо успеть встать в него до падения, а кто уже стоит, стоит дальше.
func (h *gatherer) reachRing(p *prey) (float64, bool) {
	lvl, now := h.level(p), h.e.g.Now()
	hold := ringHold(p.kind())
	far := max(0, math.Hypot(p.x-h.x, p.y-h.y)-hold)
	if lvl == tokNever || !p.sure() || lvl == tokNear && far > 10 || math.Abs(p.x) > h.left+hold || math.Abs(p.y) > h.top+hold || h.barred(p) {
		return 0, false
	}
	way := far / h.e.pace()
	if now.Sub(p.since) > tokenKinds[p.kind()].life+400*time.Millisecond { // уже упало, ждать здесь больше нечего
		return 0, false
	}
	return way, way == 0 || now.Sub(p.since).Seconds()+way <= tokenKinds[p.kind()].life.Seconds()+.3
}

// tour — в какие круги и в каком порядке встать, чтобы поймать побольше. Они падают один за другим,
// и часто после первого макрос успевает ещё в один или два. Возвращает, куда бежать сначала.
func (h *gatherer) tour(aim *prey) *prey {
	var all []*prey
	for _, p := range h.list {
		if _, ok := h.reach(p); ok && p.ring() {
			all = append(all, p)
		}
	}
	pace := h.e.pace() / 1.08 // бегает только в восемь сторон, поэтому чуть длиннее, чем по прямой
	best, first := 0.0, aim
	var step func(from *prey, left []*prey, x, y, now, sum, run float64)
	step = func(from *prey, left []*prey, x, y, now, sum, run float64) {
		if from != nil {
			if v := sum - run/100 + float64(btoi(from == aim))*.05; v > best { // бегает поменьше и не мечется
				best, first = v, from
			}
		}
		if len(all)-len(left) >= 3 {
			return
		}
		for i, p := range left {
			way := max(0, math.Hypot(p.x-x, p.y-y)-ringHold(p.kind())) / pace
			fall := (h.fall(p) + 350*time.Millisecond).Seconds()
			if now+way > fall {
				continue
			}
			worth := 1.0
			if h.ranks[p.kind()] > h.ranks[aim.kind()] {
				worth = .3 // тот, что ниже в списке, только если не мешает главным
			}
			rest := slices.Delete(slices.Clone(left), i, i+1)
			start := from
			if start == nil {
				start = p
			}
			step(start, rest, p.x, p.y, max(now+way, fall)+.1, sum+worth, run+way)
		}
	}
	step(nil, all, h.x, h.y, 0, 0, 0)
	return first
}

// errand — токен по пути к главному: сбегать за ним можно, только если к главному макрос всё равно успеет.
func (h *gatherer) errand() *prey {
	c := h.aim
	spare, hold, most := h.fall(c).Seconds()-.3, 0.0, math.Inf(1)
	if c.ring() {
		hold = ringHold(c.kind())
	} else { // токен мог появиться раньше, чем его заметили, поэтому далеко от дороги не уходить
		spare -= .3
		most = tokDetour
	}
	return h.chain(spare, hold, most)
}

func (h *gatherer) choose() {
	now := h.e.g.Now()
	for _, p := range h.list {
		if p.ring() {
			if math.Hypot(p.x-h.x, p.y-h.y) < ringHold(p.kind())+1 {
				p.near = now
			}
			if p.seen.Sub(p.since) > tokenKinds[p.kind()].life+ringLong && !h.barred(p) { // так долго ничего не падает: это просто что-то зелёное
				h.bar(p, time.Minute)
			}
			continue
		}
		flat := kindGroup(p.kind()) == 2
		if reach := []float64{tokReach, targetReach}[btoi(flat)]; p.near.IsZero() && math.Hypot(p.x-h.x, p.y-h.y) < reach {
			p.near = now
		}
		if flat && p.seen.Sub(p.since) > 2*tokenKinds[p.kind()].life && !h.barred(p) { // мишени так долго не лежат
			h.bar(p, time.Minute)
		}
		if p.near.IsZero() || p.seen.Sub(p.near) < 600*time.Millisecond {
			continue
		}
		p.near = time.Time{} // прошёл по нему, а он всё ещё лежит
		if p.tries++; p.tries < 2 {
			continue
		}
		// и во второй раз тоже: значит, это не токен
		long := 15 * time.Second
		if flat || strings.Contains(marksKinds, tokenKinds[p.kind()].ID) {
			long = time.Minute // метка на палке, она тут надолго
		}
		h.bar(p, long)
	}
	// Главный тот, кто выше всех в списке, а среди одинаковых тот, кто ближе.
	best, way := math.MaxInt, 0.0
	if h.aim != nil {
		w, ok := h.reach(h.aim)
		if ok {
			best, way = h.ranks[h.aim.kind()], w/1.4-.2 // чтобы не метался между двумя одинаковыми
		} else {
			h.aim = nil
		}
	}
	for _, p := range h.list {
		if p == h.aim {
			continue
		}
		if w, ok := h.reach(p); ok {
			if rank := h.ranks[p.kind()]; rank < best || rank == best && w < way {
				best, way, h.aim = rank, w, p
			}
		}
	}
	if h.aim != nil && h.aim.ring() {
		h.aim = h.tour(h.aim)
	}
	h.goal = h.aim
	if h.aim != nil {
		if p := h.errand(); p != nil {
			h.goal = p
		}
	}
	if h.goal != nil && h.level(h.goal) >= tokTake {
		h.goodAt = now
	}
}

// --- камера ---

// Откуда смотреть по очереди: ровно, справа, слева, ниже. Шары и облака закрывают разное, а плоские токены видно лучше сбоку.
var angles = []struct {
	yaw int
	low bool
}{{0, false}, {1, false}, {0, true}, {-1, false}, {0, false}, {-1, true}, {1, true}}

// camera время от времени меняет угол: если давно не за чем идти, если нужный токен чем-то закрыло или просто пора.
func (h *gatherer) camera() error {
	if !h.cfg.TokenCam || h.noTurn {
		return nil
	}
	now := h.e.g.Now()
	was := now.Sub(h.viewAt)
	hidden := h.goal != nil && h.goal.miss >= 2 && h.goal.gone >= 450*time.Millisecond && h.goal.sure() && math.Hypot(h.goal.x-h.x, h.goal.y-h.y) > 8
	switch {
	case hidden && was > 3*time.Second:
	case h.goal != nil:
		return nil
	case now.Sub(h.goodAt) > viewIdle && was > viewIdle:
	case was > viewEvery:
	default:
		return nil
	}
	h.views++
	a := angles[h.views%len(angles)]
	return h.face(a.yaw, a.low)
}

// face ставит камеру под нужный угол и проверяет по полю, что она и правда повернулась.
func (h *gatherer) face(yaw int, low bool) error {
	e := h.e
	if yaw == h.yaw && low == h.low {
		return nil
	}
	e.trail.stop() // пока камера движется, линии на земле лежать негде
	if err := h.stop(); err != nil {
		return err
	}
	if low != h.low && !h.noTilt {
		before := h.ground()
		if err := h.tilt(low); err != nil {
			return err
		}
		if low { // у каждого своя чувствительность мыши, поэтому наклон узнаём по полю
			if h.pitch = tilted(before, h.ground()); h.pitch == 0 {
				h.dull++
				h.noTilt = h.dull >= 3
				if err := h.tilt(false); err != nil {
					return err
				}
			}
		}
	}
	for h.yaw != yaw && !h.noTurn {
		step := 1
		if yaw < h.yaw {
			step = -1
		}
		before := h.ground()
		if err := e.spin(step * e.turnSign()); err != nil {
			return err
		}
		h.view++
		n, sure := turned(before, h.ground())
		// На медленном компьютере картинка запаздывает за камерой. Раньше макрос считал такой поворот пропавшим, нажимал ещё раз и потом
		// шёл домой с камерой, повёрнутой на 45° или 90°: до ульев он не доходил совсем.
		for end := e.g.Now().Add(turnLate); sure && n != step && e.g.Now().Before(end); {
			if err := e.sleep(150 * time.Millisecond); err != nil {
				return err
			}
			n, sure = turned(before, h.ground())
		}
		if !sure {
			n = step // поле закрыто, верим клавише
		} else if n == 0 && h.turns > 0 {
			e.yaw -= step // обычно клавиша работает, а эту игра пропустила
		}
		h.yaw += n
		if n == step {
			h.blind = 0
			h.turns += btoi(sure)
			continue
		}
		if n == -step { // в этой игре клавиши поворачивают наоборот
			e.flipTurn = !e.flipTurn
			e.yaw -= 2 * step
		}
		if h.blind++; h.blind >= 3 {
			h.noTurn, h.unsure = true, true
			e.noTurn = h.turns == 0 // ни разу не повернулась: наверное, и не повернётся
			e.note("Камера не поворачивается клавишами, собираю токены с одного угла")
		}
	}
	h.view++
	h.viewAt, h.last = e.g.Now(), e.g.Now()
	return nil
}

const turnLate = 1200 * time.Millisecond

func (e *Engine) turnSign() int {
	if e.flipTurn {
		return -1
	}
	return 1
}

// tilt опускает камеру или возвращает её обратно. Зажать правую кнопку мыши можно, только отпустив левую.
func (h *gatherer) tilt(low bool) error {
	e := h.e
	e.press(MouseL, false)
	e.g.CenterMouse()
	if err := e.press(MouseR, true); err != nil {
		return err
	}
	defer e.press(MouseR, false)
	h.moved = true
	dy := e.mouse.points(lowTilt)
	if low {
		dy = -dy
	}
	if err := e.tug(dy, 10); err != nil {
		return err
	}
	h.low = low
	h.view++
	e.press(MouseR, false)
	if h.cfg.UseTool {
		if err := e.press(MouseL, true); err != nil {
			return err
		}
	}
	return e.sleep(60 * time.Millisecond)
}

// inside: фарм кончился, а персонаж за краем поля, например, убежал, пока компьютер замирал. Дорога домой записана с поля,
// а за его краем другие стенки, поэтому сначала вернуться.
func (h *gatherer) inside() error {
	h.move()
	x, y := max(-h.left, min(h.left, h.x)), max(-h.top, min(h.top, h.y))
	far := math.Hypot(x-h.x, y-h.y)
	if far < fieldRim {
		return nil
	}
	h.e.note(fmt.Sprintf("Фарм кончился за краем поля, сначала возвращаюсь на %.0f студов", far))
	till := h.last.Add(time.Duration(far/h.e.pace()*1.2*float64(time.Second)) + 300*time.Millisecond)
	for ; far > tokReach && h.last.Before(till); far = math.Hypot(x-h.x, y-h.y) {
		if err := h.walk(x-h.x, y-h.y); err != nil {
			return err
		}
		if err := h.nap(25 * time.Millisecond); err != nil {
			return err
		}
		h.move()
	}
	return h.stop()
}

// leave возвращает камеру ровно: дорога домой записана при ровной камере.
func (h *gatherer) leave(err error) error {
	e := h.e
	h.stop()
	risen := err == nil && e.vigil.gone(e, 0) // погиб, когда рюкзак почти наполнился: он уже у улья, и ходить никуда нельзя
	if err == nil && !risen {
		err = h.inside()
	}
	e.here.farm(e.g.Now(), h.x, h.y, h.yaw)
	if err == nil {
		h.noTurn, h.noTilt = false, false
		if err = h.face(0, false); err == nil && h.moved && !risen { // мышь возвращает наклон неточно, а дорога домой сверяется по виду
			err = e.camera()
		}
		// По полю камера ровно, а по нажатиям нет. Кто прав, неизвестно, а с повёрнутой камерой дорога домой уведёт куда угодно.
		if err == nil && h.unsure && (e.yaw-h.yaw0)%8 != 0 {
			err = h.askKeys()
		}
		if err == nil && !risen { // дороги Natro домой начинаются от спринклера
			err = h.toSpot()
		}
	}
	if err != nil { // остановили или окно пропало: просто нажать обратно, ничего не проверяя
		k, step := KeyLeft, -1
		if h.yaw*e.turnSign() < 0 {
			k = KeyRight
		}
		if h.yaw < 0 {
			step = 1
		}
		for range abs(h.yaw) {
			if !e.g.Focused() {
				break
			}
			e.g.Send(k, true)
			e.yaw += step // после гибели на поле ресета не будет, и счёт поворотов ещё нужен
			e.g.Sleep(60 * time.Millisecond)
			e.g.Send(k, false)
			e.g.Sleep(60 * time.Millisecond)
		}
	}
	if h.firstError != errNoFinder {
		h.report()
	}
	return err
}

// askKeys решает, кто прав: поле или счёт нажатий. Поворачивает камеру на шаг и ждёт подольше: на медленном компьютере картинка
// запаздывает, и тогда клавиши работали, а поле показывало старое. Раньше макрос в этом месте всегда делал ресет, и полный рюкзак пропадал.
func (h *gatherer) askKeys() error {
	e := h.e
	if e.flipTurn {
		return errAskew
	}
	const slow = 900 * time.Millisecond
	if err := e.sleep(slow); err != nil {
		return err
	}
	before := h.ground()
	if err := e.spin(1); err != nil {
		return err
	}
	if err := e.sleep(slow); err != nil {
		return err
	}
	n, sure := turned(before, h.ground())
	switch {
	case sure && n == 1, !sure && e.loaded(): // с полным рюкзаком терять нечего: ресет опустошил бы его наверняка
		if err := e.turn(-around8(e.yaw - h.yaw0)); err != nil {
			return err
		}
		e.say("Камеру на поле поправил по нажатиям, иду домой")
	case sure && n == 0 && e.loaded(): // клавиши не работают, и камера стоит, как стояла
		e.yaw = h.yaw0
	default:
		return errAskew
	}
	h.yaw = 0
	h.view++
	return e.sleep(slow)
}

// toSpot идёт к спринклеру, по возможности мимо зон.
func (h *gatherer) toSpot() error {
	deep := false
	if g := h.fence.spot; g != nil && len(h.fence.blocks) > 0 {
		clear := func(turn spotXY) bool {
			at, mid := g.onMap(spotXY{h.x, h.y}), g.onMap(turn)
			return openWay(at, mid, h.fence.blocks) && openWay(mid, g.land, h.fence.blocks)
		}
		deep = !clear(spotXY{0, h.y}) && clear(spotXY{h.x, 0})
	}
	if err := h.e.natroSpot(h.x, h.y, deep); err != nil {
		return err
	}
	h.x, h.y = 0, 0
	h.e.here.farm(h.e.g.Now(), 0, 0, h.yaw)
	return nil
}

var errAskew = errors.New("не знаю, куда смотрит камера")

var errNoFinder = errors.New("токены не собираются")

func (h *gatherer) report() {
	var kinds []int
	sum := 0
	for k, n := range h.got {
		kinds, sum = append(kinds, k), sum+n
	}
	slices.SortFunc(kinds, func(a, b int) int { return (h.got[b]-h.got[a])*100 + a - b })
	text := fmt.Sprintf("Токены: собрал %d", sum)
	for i, k := range kinds {
		text += []string{", ", ": "}[btoi(i == 0)] + fmt.Sprintf("%s %d", shortToken(k), h.got[k])
	}
	h.e.note(fmt.Sprintf("%s. Не успел: %d, не собралось: %d, камеру поворачивал: %d", text, h.late, h.stuck, h.views))
	if min := h.e.g.Now().Sub(h.born).Minutes(); min > .1 {
		h.e.note(fmt.Sprintf("Рисунок: %s. На поле %.1f мин, токенов в минуту %.0f", h.style, min, float64(sum)/min))
		if h.e.posts != nil {
			if len(h.posts.known) > 0 {
				h.e.prove("post")
			}
			h.e.note(h.posts.report())
		}
	}
	if n := time.Duration(h.looks); n > 0 && !h.e.finderNow {
		h.e.note(fmt.Sprintf("Взгляды: %.1f в секунду, снимок %d мс, нейросеть %d мс, высота картинки %d, потоков %d из %d. Процессор: %.0f%% одного ядра", float64(h.looks)/max(.1, h.seen.Sub(h.first).Seconds()),
			(h.shots / n).Milliseconds(), (h.thoughts / n).Milliseconds(), theTokens.tall(), eyeThreads(), runtime.NumCPU(), 100*(cpuSpent()-h.spent).Seconds()/max(.1, h.e.g.Now().Sub(h.first).Seconds())))
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

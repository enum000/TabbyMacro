package main

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

// Место персонажа на карте игры. Начало карты — угол у красной пушки, x вправо, y вперёд, как их видит камера сразу
// после ресета. Все дороги проходят через этот угол, поэтому каждую можно положить на карту, а по отметке в записи
// узнать, где персонаж сейчас. Поля, ульи и магазины лежат в web/map.json, все размеры в студах.

type plot struct{ x0, y0, x1, y1 float64 }

func (b plot) has(p spotXY) bool { return p.x > b.x0 && p.x < b.x1 && p.y > b.y0 && p.y < b.y1 }
func (b plot) grow(d float64) plot {
	return plot{b.x0 - d, b.y0 - d, b.x1 + d, b.y1 + d}
}
func (b plot) shift(d spotXY) plot { return plot{b.x0 + d.x, b.y0 + d.y, b.x1 + d.x, b.y1 + d.y} }
func (b plot) mid() spotXY         { return spotXY{(b.x0 + b.x1) / 2, (b.y0 + b.y1) / 2} }
func (b plot) in(p spotXY) spotXY {
	return spotXY{clamp(p.x, b.x0, b.x1), clamp(p.y, b.y0, b.y1)}
}

type landmark struct {
	Kind string  `json:"kind"`
	Name string  `json:"name"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

type gameMap struct {
	Fields map[string][4]float64 `json:"fields"`
	Hives  [hives][2]float64     `json:"hives"`
	Marks  []landmark            `json:"marks"`
}

var theMap = sync.OnceValue(func() gameMap {
	var m gameMap
	b, err := web.ReadFile("web/map.json")
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err != nil { // файл вшит в программу, такое поймает любая проверка
		panic("карта не читается: " + err.Error())
	}
	return m
})

func (m gameMap) field(name string) (plot, bool) {
	f, ok := m.Fields[name]
	return plot{f[0], f[1], f[2], f[3]}, ok
}

func (m gameMap) hive(n int) spotXY { return spotXY{m.Hives[n-1][0], m.Hives[n-1][1]} }

func rotated(p spotXY, yaw int) spotXY {
	x, y := spin(p.x, p.y, yaw)
	return spotXY{x, y}
}
func (p spotXY) add(q spotXY) spotXY           { return spotXY{p.x + q.x, p.y + q.y} }
func (p spotXY) sub(q spotXY) spotXY           { return spotXY{p.x - q.x, p.y - q.y} }
func (p spotXY) times(k float64) spotXY        { return spotXY{p.x * k, p.y * k} }
func (p spotXY) far(q spotXY) float64          { return math.Hypot(p.x-q.x, p.y-q.y) }
func (p spotXY) to(q spotXY, k float64) spotXY { return p.add(q.sub(p).times(k)) }

// mapRoad — дорога, положенная на карту.
type mapRoad struct {
	*trailRoad
	turn int      // как камера стояла в начале дороги
	at   []spotXY // где на карте каждая точка дороги
}

func layRoad(t *trailRoad, turn int) *mapRoad {
	m := &mapRoad{t, turn, make([]spotXY, len(t.pts))}
	for i, p := range t.pts {
		m.at[i] = rotated(p.spotXY, turn)
	}
	return m
}

func (m *mapRoad) end() spotXY { return m.at[len(m.at)-1] }

// fit ставит начало дороги в a, а конец в b. Мелкая разница между записью и картой расходится по всей дороге поровну.
func (m *mapRoad) fit(a, b spotXY) *mapRoad {
	first, last := m.at[0], m.end()
	long := m.pts[len(m.pts)-1].far
	for i, p := range m.pts {
		k := 1.0
		if long > 0 {
			k = p.far / long
		}
		m.at[i] = m.at[i].add(a.sub(first).to(b.sub(last), k))
	}
	return m
}

func (m *mapRoad) shift(by spotXY) *mapRoad {
	for i := range m.at {
		m.at[i] = m.at[i].add(by)
	}
	return m
}

// flyTo: до полёта дорога идёт от угла у пушки, а после полёта приводит в b. Сколько пролетел, по записи не видно.
func (m *mapRoad) flyTo(b spotXY) *mapRoad {
	by := b.sub(m.end())
	last := -1
	for i, p := range m.pts {
		if p.air {
			last = i
		}
	}
	if last < 0 {
		return m.fit(spotXY{}, b)
	}
	up := slices.IndexFunc(m.pts, func(p trailPoint) bool { return p.air })
	from, to := m.pts[up].ms, m.pts[last].ms
	if last+1 < len(m.pts) {
		to = m.pts[last+1].ms
	}
	for i, p := range m.pts {
		if p.ms > from {
			m.at[i] = m.at[i].add(by.times(clamp((p.ms-from)/max(1, to-from), 0, 1)))
		}
	}
	return m
}

// place — где персонаж на этой миллисекунде записи и как повёрнута камера.
func (m *mapRoad) place(ms float64) (spotXY, int) {
	n, _, _ := m.where(ms)
	a := m.at[n-1]
	yaw := m.turn + m.pts[n-1].yaw
	if n == len(m.pts) {
		return a, yaw
	}
	k := (ms - m.pts[n-1].ms) / (m.pts[n].ms - m.pts[n-1].ms)
	return a.to(m.at[n], clamp(k, 0, 1)), yaw
}

// pasture — поле на карте: где персонаж приземляется, в какой угол потом идёт и как там стоит камера.
type pasture struct {
	name   string
	land   spotXY
	corner spotXY
	turn   int
	known  bool // land и corner настоящие, а не догадка
	exact  bool // corner взят с карты, и запись с ней сошлась
}

// fieldSpot узнаёт место поля по карте и по записанным дорогам.
func (e *Engine) fieldSpot(name string) (g pasture, ok bool) {
	g.name = name
	area, mapped := theMap().field(name)
	if natroOnly { // дороги Natro приводят к середине, а оттуда макрос идёт ставить спринклер
		g.turn = around8(e.yaw)
		if g.land = area.mid(); mapped {
			g.land = area.grow(-4).in(g.onMap(e.Config().natroSet(name).stand()))
		}
		return g, mapped
	}
	if r := e.fieldRoute(name); r != nil {
		g.turn = turns(r.Events)
	}
	b, have := e.store.backs()[name]
	if !have {
		g.land = area.mid()
		return g, mapped
	}
	back, err := e.store.route(b.ID)
	if err != nil {
		g.land = area.mid()
		return g, mapped
	}
	base := e.Config().Speed
	part := layRoad(newTrailRoad(partRoute(back), base, back.PartWalls), back.Turn)
	home := layRoad(newTrailRoad(back, base, back.Walls), back.Turn+turns(back.Part))
	g.corner = home.end().times(-1) // дорога домой заканчивается в начале карты
	if mapped {
		x, y := way(sides(back.Part, 0))
		x, y = spin(x, y, back.Turn+turns(back.Part))
		c := area.in(g.corner)
		if math.Abs(x) > .3 { // в какой угол поля человек упёрся
			c.x = map[bool]float64{false: area.x0, true: area.x1}[x > 0]
		}
		if math.Abs(y) > .3 {
			c.y = map[bool]float64{false: area.y0, true: area.y1}[y > 0]
		}
		// Угол может быть и за полем, у дальней стенки, тогда верим записи. Но если по записи выходит совсем не то место,
		// значит, по дороге домой персонаж падал или летел, и точнее карта.
		g.exact = c.far(g.corner) < 60
		if g.exact || area.in(g.corner).far(g.corner) > 160 {
			g.corner = c
		}
	}
	g.land, g.known = g.corner.sub(part.end()), true
	if mapped {
		g.land = area.grow(-4).in(g.land)
		if at, ok := e.landsAt(name, area); ok { // полёт точнее: по дороге домой упоры в стенки портят счёт
			g.land = at
			walked := at.add(part.end())
			x, y := way(sides(back.Part, 0)) // в конце макрос сам дожимает в угол, пока персонаж не встанет
			x, y = spin(x, y, back.Turn+turns(back.Part))
			pushed := walked.add(spotXY{x, y}.times(paceAt(back.PartHaste, float64(back.PartMs), base) * fieldPress.Seconds()))
			g.corner = area.in(pushed)
			if g.exact = area.grow(80).has(pushed); !g.exact { // угол не у поля, а где-то дальше
				g.corner = walked
			}
		}
	}
	return g, true
}

// landsAt — куда приводит записанный полёт. Не ok — полёта нет или он кончается не на этом поле.
func (e *Engine) landsAt(name string, area plot) (spotXY, bool) {
	r := e.fieldRoute(name)
	if r == nil {
		return spotXY{}, false
	}
	path := flown(r, e.Config().Speed, area)
	if len(path) == 0 {
		return spotXY{}, false
	}
	at := path[len(path)-1].at
	return area.grow(-1).in(at), area.grow(25).has(at)
}

const partMark = "-поле"

// partRoute — кусок дороги домой с любого места поля в его угол.
func partRoute(back *Route) *Route {
	return &Route{ID: back.ID + partMark, Back: true, Events: back.Part, Ms: back.PartMs, Haste: back.PartHaste, Walls: back.PartWalls, Watched: back.PartSeen, anywhere: true}
}

// mapRoad кладёт дорогу на карту. from — где персонаж сейчас, если это известно. nil — где дорога проходит, понять нельзя.
func (e *Engine) mapRoad(r *Route, from *spotXY) *mapRoad {
	walls := e.readWalls(r)
	road := func(turn int) *mapRoad { return layRoad(newTrailRoad(r, e.Config().Speed, walls), turn) }
	switch {
	case r.Hive > 0 && r.Hive <= hives && r.Back:
		return road(0).fit(spotXY{}, theMap().hive(r.Hive))
	case r.Hive > 0 && r.Hive <= hives:
		m := road(0).shift(theMap().hive(r.Hive))
		for i, p := range m.at { // в конце человек давит в обе стенки угла и дальше не идёт
			m.at[i] = spotXY{min(p.x, 0), min(p.y, 0)}
		}
		return m
	case r.anywhere:
		id, _ := strings.CutSuffix(r.ID, partMark)
		back, err := e.store.route(id)
		if err != nil {
			return nil
		}
		g, ok := e.fieldSpot(back.Name)
		if !ok || !g.known {
			return nil
		}
		if from == nil || from.far(g.land) > 60 {
			from = &g.land
		}
		m := road(back.Turn).shift(*from)
		if area, ok := theMap().field(back.Name); ok && g.exact {
			for i := range m.at { // в край поля человек давит дольше, чем до него идти, а в угол макрос дожимает уже после дороги
				m.at[i] = area.in(m.at[i])
			}
		}
		return m
	case r.Back && r.Name != "":
		g, ok := e.fieldSpot(r.Name)
		if !ok || !g.known {
			return nil
		}
		return e.homeRoad(r, walls, g.corner)
	case r.Name != "":
		g, ok := e.fieldSpot(r.Name)
		if !ok {
			return nil
		}
		area, _ := theMap().field(r.Name)
		return road(0).flyTo(g.land).glide(flown(r, e.Config().Speed, area), g.land)
	}
	return nil
}

// homeRoad кладёт дорогу из угла поля к углу у пушки. Начало и конец известны, поэтому видно, каким отметкам о стенках
// верить: с ложной отметкой дорога выходит короче настоящей.
func (e *Engine) homeRoad(r *Route, walls []Wall, from spotXY) (best *mapRoad) {
	if len(walls) > 8 {
		walls = walls[:8]
	}
	least := math.Inf(1)
	for set := range 1 << len(walls) {
		var some []Wall
		for i, w := range walls {
			if set>>i&1 == 0 {
				some = append(some, w)
			}
		}
		m := layRoad(newTrailRoad(r, e.Config().Speed, some), r.Turn+turns(r.Part)).shift(from)
		if fired, landed, ok := lift(r); ok { // домой через другую пушку: что пролетел, видно по тому, чего не хватает до конца
			return m.leap(fired, landed)
		}
		m.cornered()
		if miss := m.end().far(spotXY{}) + float64(len(walls)-len(some)); miss < least {
			least, best = miss, m
		}
	}
	return best.fit(from, spotXY{})
}

// lift — выстрел из пушки по дороге домой и первый шаг после посадки.
func lift(r *Route) (fired, landed float64, ok bool) {
	fired = -1
	for _, ev := range r.Events {
		switch {
		case ev.Key == KeyE && ev.Down && fired < 0:
			fired = float64(ev.Ms)
		case isWalk(ev.Key) && ev.Down && fired >= 0 && float64(ev.Ms)-fired > 1000:
			return fired, float64(ev.Ms), true
		}
	}
	return 0, 0, false
}

// leap: до выстрела дорога идёт от поля, а после посадки кончается в углу у пушки.
func (m *mapRoad) leap(fired, landed float64) *mapRoad {
	by := m.end().times(-1)
	for i, p := range m.pts {
		m.at[i] = m.at[i].add(by.times(clamp((p.ms-fired)/(landed-fired), 0, 1)))
	}
	return m
}

// cornered: в конце человек давит в обе стенки угла у пушки, дальше них не пройти. Лишнего там немного. Если набежало больше,
// человек давил в стенку и где-то раньше, и тогда разницу лучше разложить на всю дорогу.
func (m *mapRoad) cornered() {
	const press = 12
	end := m.end()
	if end.x < press {
		for i := len(m.at) - 1; i >= 0 && m.at[i].x > 0; i-- {
			m.at[i].x = 0
		}
	}
	if end.y < press {
		for i := len(m.at) - 1; i >= 0 && m.at[i].y > 0; i-- {
			m.at[i].y = 0
		}
	}
}

// glide кладёт на дорогу настоящий полёт: на прямой между пушкой и полем персонажа не бывает.
func (m *mapRoad) glide(path []airborne, land spotXY) *mapRoad {
	if len(path) == 0 {
		return m
	}
	last := path[len(path)-1]
	off := land.sub(last.at)
	if math.Hypot(off.x, off.y) > 40 { // записано не на это поле, пусть карта покажет правду
		off = spotXY{}
	}
	t := &trailRoad{ends: slices.Clone(m.ends)}
	var at []spotXY
	a := m.pts[len(m.pts)-1]
	for i, p := range m.pts {
		if p.ms > path[0].ms {
			a = m.pts[max(i-1, 0)]
			break
		}
		t.pts, at = append(t.pts, p), append(at, m.at[i])
	}
	for _, p := range path {
		q := a
		next := slices.IndexFunc(m.pts, func(o trailPoint) bool { return o.ms > p.ms })
		if next > 0 {
			q = m.pts[next-1]
		} else if next < 0 {
			q = m.pts[len(m.pts)-1]
		}
		q.ms, q.cut = p.ms, false
		t.pts = append(t.pts, q)
		k := clamp((p.ms-path[0].ms)/max(1, last.ms-path[0].ms), 0, 1)
		at = append(at, p.at.add(off.times(k)))
	}
	t.ends = []int{len(t.pts) - 1}
	if up := slices.IndexFunc(t.pts, func(p trailPoint) bool { return p.cut }); up >= 0 {
		t.ends = []int{up, len(t.pts) - 1}
	}
	return &mapRoad{t, m.turn, at}
}

// local — то же место, но строго по записи, без подгонки к карте. Рядом с ним мерить путь можно только так.
func (m *mapRoad) local(ms float64) spotXY {
	_, p, _ := m.where(ms)
	return rotated(p, m.turn)
}

// --- где он сейчас ---

// locator помнит место персонажа. Пишет рабочий поток.
type locator struct {
	mu    sync.Mutex
	road  *mapRoad
	field *pasture
	at    spotXY
	yaw   int
	when  time.Time
	ok    bool
	fixed time.Time // когда на этом поле последний раз сверился со спринклером, нуль — ещё ни разу
}

// now — место на карте, поворот камеры и давно ли оно известно.
func (l *locator) now() (at spotXY, yaw int, when time.Time, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.at, l.yaw, l.when, l.ok
}

func (l *locator) start(m *mapRoad) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.road, l.field = m, nil
	l.ok = m != nil
}

// stand: персонаж точно стоит здесь.
func (l *locator) stand(at spotXY, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.road, l.field, l.at, l.yaw, l.when, l.ok = nil, nil, at, 0, now, true
}

func (l *locator) lost() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.road, l.field, l.ok = nil, nil, false
}

func (l *locator) land(g *pasture) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.road, l.field, l.ok = nil, g, g != nil
	l.fixed = time.Time{}
}

func (l *locator) move(now time.Time, ms float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.road != nil {
		l.at, l.yaw = l.road.place(ms)
		l.when = now
	}
}

// farm: x и y — студы от места, куда персонаж пришёл на поле, при камере как в конце дороги. yaw — на сколько она повёрнута ещё.
func (l *locator) farm(now time.Time, x, y float64, yaw int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.field != nil {
		l.at, l.yaw, l.when = l.field.onMap(spotXY{x, y}), l.field.turn+yaw, now
	}
}

// moored: персонаж увидел спринклер, и место по счёту верное.
func (l *locator) moored(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fixed = now
}

func (g *pasture) onMap(p spotXY) spotXY  { return g.land.add(rotated(p, g.turn)) }
func (g *pasture) offMap(p spotXY) spotXY { return rotated(p.sub(g.land), -g.turn) }

// readWalls — то же, что roadKnown, но не трогает память рабочего потока.
func (e *Engine) readWalls(r *Route) []Wall {
	known := map[string]roadWalls{}
	readJSON(e.store.wallsPath(), &known)
	return slices.Concat(r.Walls, trusted(r, known[r.ID].Walls), cornerWalls(r))
}

// onRoad: персонаж пошёл по дороге r.
func (e *Engine) onRoad(r *Route) {
	var from *spotXY
	if at, _, _, ok := e.here.now(); ok {
		from = &at
	}
	e.here.start(e.mapRoad(r, from))
}

// atHive: после ресета персонаж стоит у своего улья.
func (e *Engine) atHive() {
	e.moment("улей")
	if n := e.Config().Hive; n > 0 {
		e.here.stand(theMap().hive(n), e.g.Now())
	} else {
		e.here.lost()
	}
}

// onField: персонаж пришёл на поле. nil — где оно на карте, неизвестно.
func (e *Engine) onField(name string) *pasture {
	g, ok := e.fieldSpot(name)
	if !ok {
		e.here.land(nil)
		return nil
	}
	e.here.land(&g)
	return &g
}

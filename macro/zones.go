package main

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Зоны, куда макросу лучше не ходить. Их рисует человек на карте, а на поле макрос добавляет их и сам: если несколько раз
// упёрся в одном и том же месте, оно становится «трудным». По дороге макрос обходит зону заранее и возвращается на свою
// дорогу, а на поле не берёт там токены, не заходит туда рисунком и строит путь вокруг.

// Zone — прямоугольник на карте, в студах от угла у красной пушки.
type Zone struct {
	ID   int64   `json:"id"`
	X0   float64 `json:"x0"`
	Y0   float64 `json:"y0"`
	X1   float64 `json:"x1"`
	Y1   float64 `json:"y1"`
	Auto bool    `json:"auto,omitempty"` // макрос добавил сам
}

func (z Zone) plot() plot { return plot{z.X0, z.Y0, z.X1, z.Y1} }

// Bump — место, где персонаж во что-то упёрся.
type Bump struct {
	X     float64   `json:"x"`
	Y     float64   `json:"y"`
	Times int       `json:"times"`
	Last  time.Time `json:"last"`
}

const (
	zoneLeast = 3.0   // меньше не нарисовать
	zoneMost  = 140.0 // и больше тоже
	zoneMany  = 60
	zoneHere  = 9.0 // сторона зоны, которую ставит кнопка
	zoneAuto  = 7.0 // и той, что макрос ставит сам

	zoneWide  = 2.5  // на поле обходить с таким запасом: сам персонаж и неточность его места
	skirtWide = 3.5  // то же на дороге
	skirtLast = 3000 // мс записи: перед концом дороги не обходить, там важно прийти точно

	bumpNear  = 4.0 // упёрся не дальше этого от прошлого раза — место то же
	bumpTimes = 3
	bumpLong  = 14 * 24 * time.Hour // потом забывается
	autoMost  = 6                   // столько трудных мест на одном поле, больше уже похоже на ошибку
)

// zoneBook хранит зоны. Меняет их и человек из меню, и рабочий поток.
type zoneBook struct {
	mu   sync.Mutex
	path string
	read bool
	rev  int
	data struct {
		Zones []Zone `json:"zones"`
		Bumps []Bump `json:"bumps,omitempty"`
		Walls []Bump `json:"walls,omitempty"` // что мешало обойти зону по дороге
	}
}

func (s Store) zonesPath() string { return filepath.Join(s.dir, "зоны.json") }

func (b *zoneBook) open() {
	if b.read {
		return
	}
	b.read = true
	if raw, err := os.ReadFile(b.path); err == nil {
		if json.Unmarshal(raw, &b.data) != nil {
			b.data.Zones, b.data.Bumps, b.data.Walls = nil, nil, nil
		}
	}
}

func (b *zoneBook) save() error { b.rev++; return save(b.path, b.data) }

// list — все зоны. rev меняется, когда меняются они.
func (b *zoneBook) list() ([]Zone, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open()
	return slices.Clone(b.data.Zones), b.rev
}

func (b *zoneBook) add(z Zone) (Zone, error) {
	if z.X0 > z.X1 {
		z.X0, z.X1 = z.X1, z.X0
	}
	if z.Y0 > z.Y1 {
		z.Y0, z.Y1 = z.Y1, z.Y0
	}
	w, h := z.X1-z.X0, z.Y1-z.Y0
	switch {
	case !(w >= zoneLeast && h >= zoneLeast): // и если пришло не число
		return z, errors.New("зона слишком маленькая, растяни её побольше")
	case w > zoneMost || h > zoneMost:
		return z, errors.New("зона слишком большая, нарисуй несколько поменьше")
	case z.plot().grow(skirtWide).has(spotXY{}):
		return z, errors.New("здесь угол у пушки, через него проходят все дороги")
	}
	for i := range hives {
		if z.plot().grow(skirtWide).has(theMap().hive(i + 1)) {
			return z, errors.New("здесь ульи, без них макросу никак")
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open()
	if len(b.data.Zones) >= zoneMany {
		return z, errors.New("зон уже слишком много, удали лишние")
	}
	for z.ID = time.Now().UnixMilli(); slices.ContainsFunc(b.data.Zones, func(o Zone) bool { return o.ID == z.ID }); {
		z.ID++
	}
	b.data.Zones = append(b.data.Zones, z)
	return z, b.save()
}

func (b *zoneBook) remove(id int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open()
	b.data.Zones = slices.DeleteFunc(b.data.Zones, func(z Zone) bool { return z.ID == id })
	return b.save()
}

// bumpAt — запись об этом месте. Старые заодно забываются.
func bumpAt(list *[]Bump, at spotXY, now time.Time) *Bump {
	*list = slices.DeleteFunc(*list, func(b Bump) bool { return now.Sub(b.Last) > bumpLong })
	for i := range *list {
		if b := &(*list)[i]; at.far(spotXY{b.X, b.Y}) < bumpNear {
			b.X, b.Y = b.X+(at.x-b.X)/float64(b.Times+1), b.Y+(at.y-b.Y)/float64(b.Times+1)
			return b
		}
	}
	*list = append(*list, Bump{X: at.x, Y: at.y})
	return &(*list)[len(*list)-1]
}

// bump запоминает, что на поле персонаж упёрся в этом месте. true — их набралось столько, что место стало зоной.
func (b *zoneBook) bump(at spotXY, field plot, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open()
	mine := 0
	for _, z := range b.data.Zones {
		if z.plot().grow(1).has(at) {
			return false
		}
		if z.Auto && field.has(z.plot().mid()) {
			mine++
		}
	}
	p := bumpAt(&b.data.Bumps, at, now)
	p.Times, p.Last = p.Times+1, now
	if p.Times < bumpTimes || mine >= autoMost {
		b.save()
		return false
	}
	const r = zoneAuto / 2
	b.data.Zones = append(b.data.Zones, Zone{now.UnixMilli(), math.Round(p.X - r), math.Round(p.Y - r), math.Round(p.X + r), math.Round(p.Y + r), true})
	gone := *p
	b.data.Bumps = slices.DeleteFunc(b.data.Bumps, func(o Bump) bool { return o == gone })
	b.save()
	return true
}

func (b *zoneBook) wall(at spotXY, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open()
	p := bumpAt(&b.data.Walls, at, now)
	p.Times, p.Last = p.Times+1, now
	b.save()
}

func (b *zoneBook) solid() (out []plot) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open()
	for _, w := range b.data.Walls {
		out = append(out, plot{w.X, w.Y, w.X, w.Y}.grow(3))
	}
	return out
}

// --- путь в обход ---

// crosses — отрезок от a до b заходит внутрь прямоугольника. in и out — на какой его части.
func (b plot) crosses(p, q spotXY) (in, out float64, ok bool) {
	in, out = 0, 1
	for _, s := range [2][4]float64{{p.x, q.x, b.x0, b.x1}, {p.y, q.y, b.y0, b.y1}} {
		d := s[1] - s[0]
		if math.Abs(d) < 1e-9 {
			if s[0] <= s[2] || s[0] >= s[3] {
				return 0, 0, false
			}
			continue
		}
		u, v := (s[2]-s[0])/d, (s[3]-s[0])/d
		in, out = max(in, min(u, v)), min(out, max(u, v))
	}
	return in, out, out-in > 1e-9
}

func openWay(p, q spotXY, blocks []plot) bool {
	for _, b := range blocks {
		if _, _, ok := b.crosses(p, q); ok {
			return false
		}
	}
	return true
}

// eight раскладывает путь на два куска, по которым можно идти клавишами: наискосок и прямо. Отвечает, где между ними поворот.
func eight(p, q spotXY, blocks []plot) (mid spotXY, ok bool) {
	d := q.sub(p)
	n := min(math.Abs(d.x), math.Abs(d.y))
	slant := spotXY{math.Copysign(n, d.x), math.Copysign(n, d.y)}
	for _, mid := range [2]spotXY{p.add(slant), q.sub(slant)} {
		if openWay(p, mid, blocks) && openWay(mid, q, blocks) {
			return mid, true
		}
	}
	return p, false
}

func eightFar(p, q spotXY) float64 {
	dx, dy := math.Abs(p.x-q.x), math.Abs(p.y-q.y)
	return max(dx, dy) + (math.Sqrt2-1)*min(dx, dy)
}

// detour — самый короткий путь из a в b мимо blocks, каждый его кусок идёт в одну из восьми сторон. false — пройти нельзя.
func detour(a, b spotXY, blocks []plot) ([]spotXY, bool) {
	const gap = .05
	own := blocks
	var out []spotXY
	for range 4 { // стоит внутри: сначала выйти кратчайшей дорогой
		i := slices.IndexFunc(own, func(p plot) bool { return p.has(a) })
		if i < 0 {
			break
		}
		p := own[i]
		exits := []spotXY{{p.x0 - gap, a.y}, {p.x1 + gap, a.y}, {a.x, p.y0 - gap}, {a.x, p.y1 + gap}}
		slices.SortFunc(exits, func(u, v spotXY) int { return int(math.Copysign(1, u.far(a)-v.far(a))) })
		if d := exits[0].far(a); d < 1.2 { // задел только край запаса: выходить незачем, просто дальше не углубляться
			own = slices.Clone(own)
			own[i] = p.grow(-d - gap)
			continue
		}
		free := slices.IndexFunc(exits, func(q spotXY) bool {
			return !slices.ContainsFunc(own, func(p plot) bool { return p.has(q) })
		})
		a = exits[max(free, 0)]
		out = append(out, a)
	}
	if slices.ContainsFunc(own, func(p plot) bool { return p.has(b) }) {
		return nil, false
	}
	pts := []spotXY{a, b}
	for _, p := range own {
		q := p.grow(gap)
		for _, c := range [4]spotXY{{q.x0, q.y0}, {q.x1, q.y0}, {q.x0, q.y1}, {q.x1, q.y1}} {
			if !slices.ContainsFunc(own, func(p plot) bool { return p.has(c) }) {
				pts = append(pts, c)
			}
		}
	}
	far, from, done := make([]float64, len(pts)), make([]int, len(pts)), make([]bool, len(pts))
	for i := range far {
		far[i] = math.Inf(1)
	}
	far[0] = 0
	for {
		i := -1
		for j := range pts {
			if !done[j] && !math.IsInf(far[j], 1) && (i < 0 || far[j] < far[i]) {
				i = j
			}
		}
		if i < 0 {
			return nil, false
		}
		if done[i] = true; i == 1 {
			break
		}
		for j := range pts {
			if d := far[i] + eightFar(pts[i], pts[j]) + .5; !done[j] && d < far[j] {
				if _, ok := eight(pts[i], pts[j], own); ok {
					far[j], from[j] = d, i
				}
			}
		}
	}
	var back []spotXY
	for i := 1; i != 0; i = from[i] {
		mid, _ := eight(pts[from[i]], pts[i], own)
		back = append(back, pts[i])
		if mid.far(pts[i]) > .3 && mid.far(pts[from[i]]) > .3 {
			back = append(back, mid)
		}
	}
	slices.Reverse(back)
	return append(out, back...), true
}

// outside — ближайшее место вне зон.
func outside(p spotXY, blocks []plot) spotXY {
	in := func(q spotXY) bool { return slices.ContainsFunc(blocks, func(b plot) bool { return b.has(q) }) }
	if !in(p) {
		return p
	}
	best, far := p, math.Inf(1)
	for _, b := range blocks {
		b = b.grow(.1)
		q := b.in(p)
		for _, c := range []spotXY{{b.x0, q.y}, {b.x1, q.y}, {q.x, b.y0}, {q.x, b.y1}, {b.x0, b.y0}, {b.x1, b.y0}, {b.x0, b.y1}, {b.x1, b.y1}} {
			if d := c.far(p); d < far && !in(c) {
				best, far = c, d
			}
		}
	}
	return best
}

// --- на дороге ---

// skirt — кусок дороги, который проходит через зону: с какой и до какой миллисекунды записи его обходить.
type skirt struct {
	from, to float64
	off      spotXY // на сколько здесь карта расходится с записью
}

// skirts находит на дороге зоны. bad — зоны, мимо которых не пройти: макрос пойдёт прямо через них.
func skirts(r *Route, m *mapRoad, walls []Wall, zones []Zone) (out []skirt, bad []int64) {
	if m == nil || r.Hive > 0 && !r.Back {
		return nil, nil
	}
	type run struct {
		skirt
		ids []int64
	}
	var runs []run
	for i := 0; i+1 < len(m.pts); i++ {
		p, q := m.pts[i], m.pts[i+1]
		if p.air || p.far == q.far {
			continue
		}
		for _, z := range zones {
			in, till, ok := z.plot().grow(skirtWide).crosses(m.at[i], m.at[i+1])
			if ok {
				runs = append(runs, run{skirt{from: p.ms + (q.ms-p.ms)*in, to: p.ms + (q.ms-p.ms)*till}, []int64{z.ID}})
			}
		}
	}
	slices.SortFunc(runs, func(a, b run) int { return int(a.from - b.from) })
	var all []run
	for _, s := range runs {
		if n := len(all) - 1; n >= 0 && s.from-all[n].to < 400 {
			all[n].to, all[n].ids = max(all[n].to, s.to), append(all[n].ids, s.ids...)
		} else {
			all = append(all, s)
		}
	}
	last := lastWalk(r)
	for _, s := range all {
		mid := (s.from + s.to) / 2
		on, _ := m.place(mid)
		s.off = on.sub(m.local(mid))
		var blocks []plot
		for _, z := range zones {
			if slices.Contains(s.ids, z.ID) {
				blocks = append(blocks, z.plot().shift(s.off.times(-1)).grow(skirtWide))
			}
		}
		from, to := -1.0, -1.0
		for ms := max(0, s.from-1500); ms < min(s.to+1500, float64(r.Ms)); ms += 10 {
			if at := m.local(ms); slices.ContainsFunc(blocks, func(b plot) bool { return b.has(at) }) {
				if from < 0 {
					from = ms
				}
				to = ms + 10
			}
		}
		if from < 0 { // только задевает край запаса
			continue
		}
		s.from, s.to = from, min(to+30, float64(r.Ms))
		if s.from > 0 && s.from < last-skirtLast && s.to < last-skirtLast/3 && simple(r, m, walls, s.from, s.to) {
			out = append(out, s.skirt)
		} else {
			bad = append(bad, s.ids...)
		}
	}
	return out, bad
}

func lastWalk(r *Route) (last float64) {
	for _, ev := range r.Events {
		if isWalk(ev.Key) {
			last = float64(ev.Ms)
		}
	}
	return last
}

// simple: на этом куске дороги персонаж только идёт, значит, его можно пройти по-другому.
func simple(r *Route, m *mapRoad, walls []Wall, from, to float64) bool {
	for _, ev := range r.Events {
		if ms := float64(ev.Ms); ms > from-100 && ms < to+50 && !isWalk(ev.Key) { // поворот камеры, прыжок, пушка
			return false
		}
	}
	for _, w := range walls { // у стенки персонаж выравнивается, без этого дальше дорога пойдёт мимо
		if ms := float64(w.Ms); ms > from && ms < to {
			return false
		}
	}
	return !slices.ContainsFunc(m.pts, func(p trailPoint) bool { return p.air && p.ms > from && p.ms < to })
}

// skirtsNow — что обойти на дороге, по которой макрос сейчас пошёл.
func (e *Engine) skirtsNow(r *Route, walls []Wall) []skirt {
	zones, _ := e.zones.list()
	if len(zones) == 0 || r.bare {
		return nil
	}
	e.here.mu.Lock()
	m := e.here.road
	e.here.mu.Unlock()
	out, _ := skirts(r, m, walls, zones)
	return out
}

// skirt ведёт персонажа вокруг зоны. pos — где он в записи. Отвечает, с какого места записи идти дальше.
func (e *Engine) skirt(r *Route, walls []Wall, s skirt, pos float64) (float64, error) {
	e.here.mu.Lock()
	m := e.here.road
	e.here.mu.Unlock()
	_, yaw := m.place(pos)
	a, b := m.local(pos), m.local(s.to)
	zones, _ := e.zones.list()
	blocks := func() (out []plot) {
		for _, z := range zones {
			out = append(out, z.plot().grow(skirtWide-.5))
		}
		out = append(out, e.zones.solid()...)
		for i := range out {
			out[i] = out[i].shift(s.off.times(-1))
		}
		return out
	}
	keys := e.walkKeys(func(k Key) bool { return e.held[k] })
	for _, k := range keys {
		e.press(k, false)
	}
	done := func(ms float64) (float64, error) { // дальше дорога продолжается с теми же клавишами
		for _, k := range keys {
			if err := e.press(k, true); err != nil {
				return pos, err
			}
		}
		return ms, nil
	}
	e.say("Обхожу зону, куда ты просил не ходить")
	defer e.hitch("Обхожу зону, куда ты просил не ходить")()
	at, been := a, []spotXY{a}
	// step проходит кусок пути. false — там что-то стоит.
	step := func(to spotXY) (bool, error) {
		for n := 4 + int(at.far(to)/4); n > 0 && at.far(to) > .8; n-- { // точнее студа персонаж не встаёт, не топтаться же
			d := to.sub(at)
			if mid, _ := eight(at, to, nil); mid.far(at) > .5 {
				d = mid.sub(at)
			}
			far := math.Hypot(d.x, d.y)
			x, y := spin(d.x, d.y, -yaw)
			go8 := wayKeys(x, y)
			dx, dy := way(go8)
			want := min(far, groundR*.65) // длиннее проход измеряется хуже
			got, err := e.stride(go8, want, false)
			if err != nil {
				return false, err
			}
			got += e.guess
			at = at.add(rotated(spotXY{dx*got + dy*e.drift, dy*got - dx*e.drift}, yaw))
			e.here.put(at.add(s.off), yaw, e.g.Now())
			if got < want-1.5 {
				x, y = spin(dx, dy, yaw)
				e.zones.wall(at.add(s.off).add(spotXY{x * 3, y * 3}), e.g.Now())
				return false, nil
			}
			been = append(been, at)
		}
		return at.far(to) < 3, nil
	}
	for range 5 {
		all, to := blocks(), s.to
		for slices.ContainsFunc(all, func(p plot) bool { return p.has(b) }) { // за зоной тоже что-то стоит: вернуться на дорогу дальше
			if to += 100; to > s.to+2500 || to > lastWalk(r)-skirtLast/3 || !simple(r, m, walls, s.from, to) {
				break
			}
			b = m.local(to)
		}
		s.to = to
		path, ok := detour(at, b, all)
		if !ok {
			break
		}
		free := true
		for _, p := range path {
			var err error
			if free, err = step(p); err != nil {
				return pos, err
			}
			if !free {
				break
			}
		}
		if free {
			return done(s.to)
		}
	}
	e.say("Обойти зону не вышло, иду прямо")
	for _, p := range slices.Backward(been) { // вернуться туда, где свернул
		if ok, err := step(p); err != nil {
			return pos, err
		} else if !ok {
			break
		}
	}
	return done(pos)
}

// put: персонаж в обходе, дорога при этом та же.
func (l *locator) put(at spotXY, yaw int, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.at, l.yaw, l.when = at, yaw, now
}

// --- на поле ---

// fence — зоны на поле, по которому сейчас ходит макрос.
type fence struct {
	spot   *pasture
	rev    int
	blocks []plot // с запасом
}

// fenced: есть ли зоны там, где макрос ходит по этому полю.
func (e *Engine) fenced(g *pasture, legs []leg) bool {
	if g == nil || natroOnly { // карта игры неточная: по дорогам Natro макрос на неё не смотрит
		return false
	}
	var h gatherer
	reach := 0.0
	for _, s := range h.path(legs) {
		reach = max(reach, math.Hypot(s.x, s.y))
	}
	zones, _ := e.zones.list()
	return slices.ContainsFunc(zones, func(z Zone) bool {
		return z.plot().grow(zoneWide+reach).has(g.land) || z.plot().in(g.land).far(g.land) < reach+zoneWide
	})
}

// zoned обновляет зоны и отвечает, поменялись ли они.
func (h *gatherer) zoned(first bool) bool {
	if h.fence.spot == nil || natroOnly {
		return false
	}
	zones, rev := h.e.zones.list()
	if rev == h.fence.rev && !first {
		return false
	}
	h.fence.rev, h.fence.blocks = rev, nil
	for _, z := range zones {
		if z.plot().in(h.fence.spot.land).far(h.fence.spot.land) < 120 {
			h.fence.blocks = append(h.fence.blocks, z.plot().grow(zoneWide))
		}
	}
	return true
}

// clip отодвигает углы рисунка из зон.
func (h *gatherer) clip(path []stop) []stop {
	if len(h.fence.blocks) == 0 {
		return path
	}
	out, same := slices.Clone(path), true
	for i := range out {
		p := h.fence.spot.offMap(outside(h.fence.spot.onMap(spotXY{out[i].x, out[i].y}), h.fence.blocks))
		out[i].x, out[i].y = p.x, p.y
		same = same && math.Hypot(p.x-out[0].x, p.y-out[0].y) < 1
	}
	if same { // ходить негде: стоять рядом с зоной
		out[0].wait = max(out[0].wait, time.Second)
	}
	return out
}

// shy: токен лежит там, куда ходить не надо.
func (h *gatherer) shy(p *prey) bool {
	if len(h.fence.blocks) == 0 {
		return false
	}
	at := h.fence.spot.onMap(spotXY{p.x, p.y})
	return slices.ContainsFunc(h.fence.blocks, func(b plot) bool { return b.grow(.5 - zoneWide).has(at) })
}

// by — куда шагать сейчас, чтобы дойти до (x, y) мимо зон.
func (h *gatherer) by(x, y float64) (float64, float64) {
	if len(h.fence.blocks) == 0 {
		return x, y
	}
	g := h.fence.spot
	at, to := g.onMap(spotXY{h.x, h.y}), g.onMap(spotXY{x, y})
	inside := slices.ContainsFunc(h.fence.blocks, func(b plot) bool { return b.has(at) })
	if !inside && openWay(at, to, h.fence.blocks) {
		if _, ok := eight(at, to, h.fence.blocks); ok {
			return x, y
		}
	}
	to = outside(to, h.fence.blocks) // токен у самой зоны: подойти к её краю
	path, ok := detour(at, to, h.fence.blocks)
	if !ok {
		return x, y
	}
	for _, p := range path {
		if p.far(at) > .8 {
			q := g.offMap(p)
			return q.x, q.y
		}
	}
	return x, y
}

// bumped: персонаж упёрся на поле в (x, y), шёл в сторону (dx, dy).
func (e *Engine) bumped(g *pasture, x, y, dx, dy float64) {
	if g == nil || natroOnly {
		return
	}
	at := g.onMap(spotXY{x + dx*2, y + dy*2})
	area, ok := theMap().field(g.name)
	if ok && !area.grow(-6).has(at) { // у края поля забор, это не новость
		return
	}
	if !ok {
		area = plot{g.land.x, g.land.y, g.land.x, g.land.y}.grow(60)
	}
	e.knocks = append(e.knocks, knock{at, area, e.g.Now()})
}

// knock — упор на поле, который ещё не записан. Погибший персонаж тоже стоит, куда ни иди, и раньше на месте гибели
// появлялась зона, которую макрос потом обходил. Поэтому упор записывается, только когда ясно, что персонаж жив.
type knock struct {
	at   spotXY
	area plot
	when time.Time
}

// knocked записывает упоры старше wait.
func (e *Engine) knocked(wait time.Duration) {
	now := e.g.Now()
	e.knocks = slices.DeleteFunc(e.knocks, func(k knock) bool {
		if now.Sub(k.when) < wait {
			return false
		}
		if e.zones.bump(k.at, k.area, k.when) {
			e.say("Здесь я упёрся уже в третий раз, дальше буду обходить это место")
		}
		return true
	})
}

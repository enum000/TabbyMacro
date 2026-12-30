package world

import (
	"cmp"
	"container/heap"
	"errors"
	"math"
	"math/bits"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
)

// Поиск пути. Ищется не самая короткая линия, а самая надёжная последовательность нажатий: вместо одного персонажа идут
// сразу несколько, у каждого своя ошибка скорости и времени, как бывает в игре. Нажатие в стенку собирает их обратно
// вместе, поэтому хорошие пути сами получаются «от стенки до стенки».

// Leg — держать направление Dir (0 — вперёд, дальше по часовой через 45°) Ms миллисекунд. Hop — в начале прыгнуть.
type Leg struct {
	Dir int
	Ms  int
	Hop bool
}

type Plan struct {
	Legs   []Leg
	Ms     int
	Spread float64 // насколько персонажи разошлись в конце
}

type Task struct {
	From   Vec
	Wide   float64 // на сколько студов в стороны может быть сдвинуто начало
	To     Vec
	Eps    float64 // как близко к To надо прийти
	Speed  float64
	Region [4]float64 // r0, a0, r1, a1; пусто — вокруг начала и конца
}

var dirs = [8]struct {
	r, a float64
	keys []string
}{}

func init() {
	for i, k := range [8][]string{{"w"}, {"w", "d"}, {"d"}, {"s", "d"}, {"s"}, {"s", "a"}, {"a"}, {"w", "a"}} {
		s, c := math.Sincos(float64(i) * math.Pi / 4)
		dirs[i].r, dirs[i].a, dirs[i].keys = s, c, k
	}
}

// SpeedErr и TimeErr — с какими ошибками дорога обязана приходить: доля скорости и мс на каждом нажатии. Чем они больше,
// тем охотнее она идёт от стенки к стенке по широким местам.
var SpeedErr, TimeErr = .015, 15.

// Nooks — из скольких ближайших к цели углов поля пробовать дорогу.
var Nooks = 8

// Far — сколько студов самое меньшее дожимать до угла поля. У открытых полей стенка бывает далеко.
var Far = 0.

const (
	crowd     = 10  // сколько персонажей идёт сразу
	turnCost  = .35 // с: каждое нажатие — лишний шанс ошибиться
	loose     = 5.  // сильнее расходиться нельзя
	looseCost = .12 // с за студ разброса
	stopEvery = 140 // мс: где можно отпустить клавишу
	longest   = 12000
	maxTries  = 500
	astray    = 2.5 // с: насколько можно отойти от цели одним нажатием
)

// walker — персонаж со своей ошибкой скорости.
type walker struct {
	Body
	off float64
}

// hold держит клавиши ms миллисекунд.
func (w *Walk) hold(x *walker, l Leg, ms int) {
	if l.Hop {
		x.Leap()
	}
	d := dirs[l.Dir]
	v := w.task.Speed * (1 + x.off) * tick / 1000
	for t := 0; t < ms; t += tick {
		x.Walk(d.r*v, d.a*v, tick/1000.)
	}
}

// Walk — поиск на одной карте.
type Walk struct {
	w    *World
	task Task
	far  map[spotKey]float64
}

type spotKey struct {
	r, a int32
	h    int32
}

const grid = 2.0

func at(v Vec) spotKey {
	return spotKey{int32(math.Round(v.R / grid)), int32(math.Round(v.A / grid)), int32(math.Round(v.H / 3))}
}

// left — секунд до цели по сетке, без учёта ошибок.
func (w *Walk) left(v Vec) float64 {
	k, best := at(v), math.Inf(1)
	for dr := int32(-1); dr <= 1; dr++ {
		for da := int32(-1); da <= 1; da++ {
			for dh := int32(-1); dh <= 1; dh++ {
				if d, ok := w.far[spotKey{k.r + dr, k.a + da, k.h + dh}]; ok {
					best = min(best, d+math.Hypot(float64(dr), float64(da))*grid/w.task.Speed)
				}
			}
		}
	}
	return best
}

// survey обходит всю область по сетке и считает от цели, сколько до неё идти.
func (w *Walk) survey() {
	type edge struct {
		from spotKey
		cost float64
	}
	reg := w.task.Region
	r0, r1 := int32(math.Floor(reg[0]/grid)), int32(math.Ceil(reg[2]/grid))
	a0, a1 := int32(math.Floor(reg[1]/grid)), int32(math.Ceil(reg[3]/grid))
	back := map[spotKey][]edge{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	rows := make(chan int32)
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for r := range rows {
				type link struct {
					to spotKey
					e  edge
				}
				var list []link
				for a := a0; a <= a1; a++ {
					x, y := float64(r)*grid, float64(a)*grid
					if !w.w.Sure(x, y) {
						continue
					}
					for _, h := range w.stands(x, y) {
						from := at(Vec{x, y, h})
						for d := range dirs {
							long := grid
							if d%2 == 1 {
								long *= math.Sqrt2
							}
							b := NewBody(w.w, x, y, h+.1)
							cost := long / w.task.Speed
							b.push(dirs[d].r*long, dirs[d].a*long)
							if b.Wall && math.Hypot(b.At.R-x, b.At.A-y) < long*.7 { // не пускает: может, запрыгнет
								b = NewBody(w.w, x, y, h+.1)
								b.Leap()
								for t := 0; t < 700 && (b.Air || t == 0); t += tick {
									v := w.task.Speed * tick / 1000
									if math.Hypot(b.At.R-x, b.At.A-y) > 5 {
										v = 0
									}
									b.Walk(dirs[d].r*v, dirs[d].a*v, tick/1000.)
								}
								cost += .7
							}
							for t := 0; t < 2500 && b.Air || t == 0; t += tick {
								b.fall(tick / 1000.)
							}
							if b.Air {
								continue
							}
							// На склоне ноги чуть выше середины клетки, поэтому высоту берём у самой клетки.
							to, near := at(b.At), 3.0
							for _, h := range w.stands(float64(to.r)*grid, float64(to.a)*grid) {
								if d := math.Abs(h - b.At.H); d < near {
									near, to.h = d, at(Vec{H: h}).h
								}
							}
							if to != from {
								list = append(list, link{to, edge{from, cost}})
							}
						}
					}
				}
				mu.Lock()
				for _, l := range list {
					back[l.to] = append(back[l.to], l.e)
				}
				mu.Unlock()
			}
		})
	}
	for r := r0; r <= r1; r++ {
		rows <- r
	}
	close(rows)
	wg.Wait()

	w.far = map[spotKey]float64{}
	q := &queue[spotKey]{}
	goal := at(w.task.To)
	for dr := int32(-1); dr <= 1; dr++ {
		for da := int32(-1); da <= 1; da++ {
			for dh := int32(-1); dh <= 1; dh++ {
				heap.Push(q, item[spotKey]{spotKey{goal.r + dr, goal.a + da, goal.h + dh}, 0})
			}
		}
	}
	for q.Len() > 0 {
		n := heap.Pop(q).(item[spotKey])
		if _, ok := w.far[n.v]; ok {
			continue
		}
		w.far[n.v] = n.cost
		for _, e := range back[n.v] {
			if _, ok := w.far[e.from]; !ok {
				heap.Push(q, item[spotKey]{e.from, n.cost + e.cost})
			}
		}
	}
}

// stands — на каких высотах здесь можно стоять.
func (w *Walk) stands(r, a float64) (out []float64) {
	spans, _ := w.w.Spans(r, a)
	if f := w.w.Floor; f != nil {
		spans = append(spans, [2]float64{*f - 1, *f})
	}
	for i, s := range spans {
		if !slices.ContainsFunc(spans, func(o [2]float64) bool { return o[1] > s[1]+.01 && o[0] < s[1]+Human.Tall }) &&
			!slices.ContainsFunc(spans[:i], func(o [2]float64) bool { return math.Abs(o[1]-s[1]) < .5 }) {
			out = append(out, s[1])
		}
	}
	return
}

type item[T any] struct {
	v    T
	cost float64
}

type queue[T any] []item[T]

func (q queue[T]) Len() int           { return len(q) }
func (q queue[T]) Less(i, j int) bool { return q[i].cost < q[j].cost }
func (q queue[T]) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *queue[T]) Push(x any)        { *q = append(*q, x.(item[T])) }
func (q *queue[T]) Pop() any {
	x := (*q)[len(*q)-1]
	*q = (*q)[:len(*q)-1]
	return x
}

type node struct {
	who     []walker
	legs    []Leg
	cost    float64
	mid     Vec
	spread  float64
	pressed bool
}

func (n *node) sum() {
	n.mid, n.spread = Vec{}, 0
	for i := range n.who {
		n.mid = n.mid.Add(n.who[i].At.Times(1 / float64(len(n.who))))
	}
	for i := range n.who {
		n.spread = max(n.spread, n.who[i].At.Flat(n.mid), math.Abs(n.who[i].At.H-n.mid.H))
	}
}

type nodeKey struct {
	at  spotKey
	wet int8 // разброс, по степеням двойки
}

var ErrNoWay = errors.New("пути нет")

// Best ищет путь несколько раз, проверяет находки на случайных ошибках и доводит лучшую: где персонаж дожимает в стенку,
// держит клавишу дольше. good — сколько раз из 300 путь привёл куда надо.
func Best(w *World, t Task) (best *Plan, good int, err error) {
	score := func(p *Plan) int {
		evs, ms := p.Events(0)
		n, _ := Luck(w, t.From, t.Wide, evs, ms, t.Speed, t.To, t.Eps+1, max(.02, SpeedErr), max(20, TimeErr), 300)
		return n
	}
	s, e := look(w, t)
	if e != nil {
		return nil, 0, e
	}
	for seed, greed := range []float64{1.8, 3, 5, 3} { // чем больше жадность, тем быстрее поиск и тем случайнее путь
		if good > 295 && seed > 1 {
			break
		}
		p, e := s.find(uint64(seed), greed)
		if e != nil {
			err = e
			continue
		}
		if n := score(p); best == nil || n > good || n == good && p.Ms < best.Ms {
			best, good = p, n
		}
	}
	if best == nil {
		return nil, 0, err
	}
	for range 3 {
		if good == 300 {
			break
		}
		for i := range best.Legs {
			for _, more := range []int{150, 400, 900, -150} {
				p := &Plan{Legs: slices.Clone(best.Legs), Ms: best.Ms + more, Spread: best.Spread}
				if p.Legs[i].Ms += more; p.Legs[i].Ms < 50 {
					continue
				}
				if n := score(p); n > good {
					best, good = p, n
				}
			}
		}
	}
	return best, good, nil
}

// Leave — путь с поля в to из любого его места: сначала gather собирает персонажа в угол поля, где его держат стенки,
// оттуда road ведёт к цели. В макросе это этапы 3 и 4. good — сколько раз из 300 road привёл куда надо.
func Leave(w *World, field Place, wide float64, to Vec, speed float64) (gather, road *Plan, from Vec, good int, err error) {
	err = ErrNoWay
	start := Task{From: field.At, Wide: wide, To: to, Eps: 1.5, Speed: speed}
	// Дожимаем с запасом: через всё поле наискосок. Начать макрос может в любом месте поля.
	far, starts := max(wide*3.2, Far), []Vec(nil)
	if b := field.Box; b[2] > b[0] && b[3] > b[1] {
		far = max(far, max(b[2]-b[0], b[3]-b[1])*math.Sqrt2)
		for i := range 5 {
			for j := range 5 {
				starts = append(starts, Vec{b[0] + (b[2]-b[0])*(.04+.23*float64(i)), b[1] + (b[3]-b[1])*(.04+.23*float64(j)), field.At.H})
			}
		}
	}
	long := int(far/speed*1000)/100*100 + 400
	type nook struct {
		p    *Plan
		at   Vec
		firm bool // и сбившегося вбок вернёт к себе
	}
	var nooks []nook
	add := func(legs ...int) {
		p := &Plan{Ms: len(legs) * long}
		for _, d := range legs {
			p.Legs = append(p.Legs, Leg{Dir: d, Ms: long})
		}
		end, spread := meet(w, start, p, starts...)
		if spread > .5 || !w.Sure(end.R, end.A) || math.Abs(end.H-field.At.H) > 3 ||
			slices.ContainsFunc(nooks, func(n nook) bool { return end.Flat(n.at) < 2 }) {
			return
		}
		// Угол обязан держать и дальше: иначе путь просто кончился у стенки, а макрос, дожимая, уедет вдоль неё.
		b, last := NewBody(w, end.R, end.A, end.H+.1), dirs[legs[len(legs)-1]]
		for range 2000 / tick {
			b.Walk(last.r*speed*tick/1000, last.a*speed*tick/1000, tick/1000.)
		}
		if b.At.Flat(end) > .7 {
			return
		}
		nooks = append(nooks, nook{p, end, w.takesBack(end, legs, speed)})
	}
	for a := range dirs {
		for _, b := range []int{1, 2, 6, 7} {
			add(a, (a+b)%8)
		}
	}
	if len(nooks) == 0 { // на открытом поле двух сторон мало: упираемся ещё в третью
		for a := range dirs {
			for b := range dirs {
				for c := range dirs {
					if a != b && b != c {
						add(a, b, c)
					}
				}
			}
		}
	}
	if slices.ContainsFunc(nooks, func(n nook) bool { return n.firm }) { // остальные углы только если таких нет
		nooks = slices.DeleteFunc(nooks, func(n nook) bool { return !n.firm })
	}
	slices.SortStableFunc(nooks, func(x, y nook) int { return cmp.Compare(x.at.Flat(to), y.at.Flat(to)) })
	for _, k := range nooks[:min(len(nooks), Nooks)] {
		q, n, e := Best(w, Task{From: k.at, Wide: .7, To: to, Eps: 1.5, Speed: speed})
		if e == nil && (road == nil || n > good+3 || n > good-3 && q.Ms < road.Ms) {
			gather, road, from, good, err = k.p, q, k.at, n, nil
		}
	}
	return
}

// takesBack говорит, вернёт ли угол к себе того, кто отошёл от него вбок.
func (w *World) takesBack(end Vec, legs []int, speed float64) bool {
	// Макрос, проверяя стенку, отходит вбок на несколько студов.
	for d := range dirs {
		b := NewBody(w, end.R, end.A, end.H+.1)
		walk := func(d, ms int) {
			for range ms / tick {
				b.Walk(dirs[d].r*speed*tick/1000, dirs[d].a*speed*tick/1000, tick/1000.)
			}
		}
		walk(d, 300)
		for range 2 {
			for _, l := range legs[max(0, len(legs)-2):] {
				walk(l, 500)
			}
		}
		if b.At.Flat(end) > 1 {
			return false
		}
	}
	// Стенка угла должна быть ровной: по косой он, отойдя вбок, проедет дальше угла и не вернётся.
	if n := len(legs); n > 1 {
		for _, l := range [2][2]int{{legs[n-1], legs[n-2]}, {legs[n-2], legs[n-1]}} {
			b, on, side := NewBody(w, end.R, end.A, end.H+.1), dirs[l[0]], dirs[l[1]]
			for t := 0; t < 900; t += tick {
				if v := speed * tick / 1000; t < 250 {
					b.Walk(-side.r*v, -side.a*v, tick/1000.)
				} else {
					b.Walk(on.r*v, on.a*v, tick/1000.)
				}
			}
			if (b.At.R-end.R)*on.r+(b.At.A-end.A)*on.a > 1.5 {
				return false
			}
		}
	}
	return true
}

// meet — куда приходят со всех концов поля и насколько далеко друг от друга.
func meet(w *World, t Task, p *Plan, starts ...Vec) (mid Vec, spread float64) {
	evs, ms := p.Events(0)
	var ends []Vec
	if starts == nil {
		for i := range 9 {
			starts = append(starts, Vec{t.From.R + float64(i%3-1)*t.Wide, t.From.A + float64(i/3-1)*t.Wide, t.From.H})
		}
	}
	for _, v := range starts {
		r, a := v.R, v.A
		b := NewBody(w, r, a, t.From.H+3)
		if b.Air || !b.Free(r, a, b.At.H) {
			continue
		}
		b.Run(evs, ms+500, Steady(t.Speed*.97), nil)
		ends = append(ends, b.At)
	}
	if len(ends) == 0 {
		return t.From, math.Inf(1)
	}
	for _, e := range ends {
		mid = mid.Add(e.Times(1 / float64(len(ends))))
	}
	for _, e := range ends {
		spread = max(spread, e.Flat(mid), math.Abs(e.H-mid.H))
	}
	return
}

// look обходит карту вокруг задачи.
func look(w *World, t Task) (*Walk, error) {
	if t.Region == [4]float64{} {
		t.Region = [4]float64{min(t.From.R, t.To.R) - 120, min(t.From.A, t.To.A) - 80, max(t.From.R, t.To.R) + 120, max(t.From.A, t.To.A) + 80}
	}
	s := &Walk{w: w, task: t}
	if s.survey(); math.IsInf(s.left(t.From), 1) {
		return nil, ErrNoWay
	}
	return s, nil
}

// find ищет путь. seed меняет случайные ошибки.
func (s *Walk) find(seed uint64, greed float64) (*Plan, error) {
	w, t := s.w, s.task
	rnd := rand.New(rand.NewPCG(seed, 7))
	first := &node{}
	for i := range crowd {
		x := walker{Body: *NewBody(w, t.From.R, t.From.A, t.From.H+1), off: (float64(i%5) - 2) / 2 * SpeedErr}
		for try := 0; i > 0 && try < 50; try++ {
			r, a := t.From.R+(rnd.Float64()*2-1)*t.Wide, t.From.A+(rnd.Float64()*2-1)*t.Wide
			if i <= 4 && try == 0 { // самые дальние углы
				r, a = t.From.R+float64(i%2*2-1)*t.Wide, t.From.A+float64(i/3*2-1)*t.Wide
			}
			if b := NewBody(w, r, a, t.From.H+1); !b.Air && math.Abs(b.At.H-t.From.H) < 2 && b.Free(r, a, b.At.H) {
				x.Body = *b
				break
			}
		}
		first.who = append(first.who, x)
	}
	for i := range first.who {
		first.who[i].near = nil
	}
	first.sum()
	q := &queue[*node]{{first, 0}}
	done := map[nodeKey]float64{}
	key := func(n *node) nodeKey { return nodeKey{at(n.mid), int8(bits.Len(uint(min(n.spread, 100))))} }
	for tries := 0; q.Len() > 0 && tries < maxTries; {
		// Несколько лучших узлов сразу, по одному на поток.
		var batch []*node
		for q.Len() > 0 && len(batch) < runtime.GOMAXPROCS(0) {
			n := heap.Pop(q).(item[*node]).v
			if c, ok := done[key(n)]; ok && c <= n.cost {
				continue
			}
			done[key(n)] = n.cost
			if n.mid.Flat(t.To) < t.Eps && n.spread < t.Eps && math.Abs(n.mid.H-t.To.H) < 2 {
				p := &Plan{Legs: n.legs, Spread: n.spread}
				for _, l := range n.legs {
					p.Ms += l.Ms
				}
				return p, nil
			}
			batch = append(batch, n)
		}
		tries += len(batch)
		out := make([][]*node, len(batch))
		var wg sync.WaitGroup
		for i, n := range batch {
			wg.Go(func() { out[i] = s.grow(n) })
		}
		wg.Wait()
		for _, list := range out {
			for _, n := range list {
				left := s.left(n.mid)
				if c, ok := done[key(n)]; !math.IsInf(left, 1) && (!ok || c > n.cost) {
					heap.Push(q, item[*node]{n, n.cost + greed*left})
				}
			}
		}
	}
	return nil, ErrNoWay
}

// grow — куда можно попасть одним нажатием.
func (w *Walk) grow(n *node) (out []*node) {
	was := -1
	if len(n.legs) > 0 {
		was = n.legs[len(n.legs)-1].Dir
	}
	for d := range dirs {
		for _, hop := range []bool{false, true} {
			if d == was && !hop || hop && !n.pressed { // прыгает только вплотную к тому, во что упёрся
				continue
			}
			who, nearest := slices.Clone(n.who), w.left(n.mid)
			for i := range who {
				who[i].near = nil // своя память у каждого
			}
			rnd := uint64(len(n.legs)*8 + d)
			for i := range who { // ошибка времени: кто-то нажал раньше, кто-то позже
				who[i].off = -who[i].off
				late := int(math.Round((float64((uint64(i)*7+rnd*3)%5) - 2) / 2 * TimeErr / tick))
				w.hold(&who[i], Leg{Dir: d}, max(0, late*tick))
			}
			stuck := 0
			for ms := stopEvery; ms <= longest; ms += stopEvery {
				moved, air, wall := 0.0, false, true
				for i := range who {
					from := who[i].At
					w.hold(&who[i], Leg{Dir: d, Hop: hop && ms == stopEvery}, stopEvery)
					moved = max(moved, from.Flat(who[i].At))
					air, wall = air || who[i].Air, wall && who[i].Wall
				}
				reg := w.task.Region
				if m := who[0].At; m.H < -50 || m.R < reg[0] || m.R > reg[2] || m.A < reg[1] || m.A > reg[3] || !w.w.Sure(m.R, m.A) {
					break
				}
				if air {
					continue
				}
				x := &node{who: slices.Clone(who), pressed: wall}
				x.sum()
				left := w.left(x.mid)
				if nearest = min(nearest, left); left > nearest+astray {
					break // уходит от цели
				}
				if x.spread > loose && !wall && x.spread > n.spread*.8 {
					if moved < .05 {
						break
					}
					continue // разбрелись; дальше стенка может их собрать
				}
				x.legs = append(slices.Clip(n.legs), Leg{d, ms, hop})
				x.cost = n.cost + float64(ms)/1000 + turnCost + looseCost*max(0, x.spread-1)
				out = append(out, x)
				if moved < .05 {
					if stuck++; stuck > 2 {
						break
					}
				}
			}
		}
	}
	return
}

// Events — нажатия для макроса. Клавиша, нужная и дальше, не отпускается.
func (p *Plan) Events(from int) (out []Event, ms int) {
	ms = from
	held := []string{}
	say := func(k string, down bool) { out = append(out, Event{ms, k, down}) }
	for _, l := range p.Legs {
		want := dirs[l.Dir].keys
		for _, k := range held {
			if !slices.Contains(want, k) {
				say(k, false)
			}
		}
		for _, k := range want {
			if !slices.Contains(held, k) {
				say(k, true)
			}
		}
		held = want
		if l.Hop {
			say("space", true)
			ms += 60
			say("space", false)
			ms -= 60
		}
		ms += l.Ms
	}
	for _, k := range held {
		say(k, false)
	}
	slices.SortStableFunc(out, func(a, b Event) int { return cmp.Compare(a.Ms, b.Ms) })
	return out, ms
}

// Luck проигрывает нажатия n раз со случайными ошибками начала, скорости и времени и считает, сколько раз пришли в to.
// jitter — ошибка каждого нажатия в мс, off — ошибка скорости, оба по обе стороны.
func Luck(w *World, from Vec, wide float64, events []Event, ms int, speed float64, to Vec, eps, off, jitter float64, n int) (good int, worst float64) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan int)
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := range jobs {
				rnd := rand.New(rand.NewPCG(uint64(i), 11))
				b := NewBody(w, from.R, from.A, from.H+1)
				for range 50 {
					r, a := from.R+(rnd.Float64()*2-1)*wide, from.A+(rnd.Float64()*2-1)*wide
					if c := NewBody(w, r, a, from.H+1); !c.Air && math.Abs(c.At.H-from.H) < 2 && c.Free(r, a, c.At.H) {
						b = c
						break
					}
				}
				evs := slices.Clone(events)
				for j := range evs {
					evs[j].Ms = max(0, evs[j].Ms+int((rnd.Float64()*2-1)*jitter))
				}
				slices.SortStableFunc(evs, func(a, b Event) int { return cmp.Compare(a.Ms, b.Ms) })
				var k [16]float64 // ошибка скорости меняется по дороге
				for j := range k {
					k[j] = speed * (1 + (rnd.Float64()*2-1)*off)
				}
				b.Run(evs, ms+800, func(t int) float64 { return k[t/3000%len(k)] }, nil)
				miss := b.At.Flat(to)
				if math.Abs(b.At.H-to.H) > 3 {
					miss = max(miss, 99)
				}
				mu.Lock()
				if miss <= eps {
					good++
				}
				worst = max(worst, miss)
				mu.Unlock()
			}
		})
	}
	for i := range n {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return
}

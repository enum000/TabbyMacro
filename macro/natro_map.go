package main

import "math"

// Где персонаж, пока он идёт по дороге Natro: скрипт проходится на бумаге, а начало и конец ставятся на свои места. Место
// примерное, оно попадает в записи о застреваниях, а решать по нему макрос ничего не должен.

// natroInk записывает, куда ведёт скрипт, если смотреть сверху.
type natroInk struct {
	yaw   int
	held  []Key
	steps []inkStep
}

type inkStep struct {
	d    spotXY
	air  bool // выстрел пушки: куда он приводит, скрипт не говорит
	gate bool // дошёл до угла у пушки
}

func (n *natroInk) key(k Key, down bool) error {
	switch {
	case k == KeyE && !down:
		n.steps = append(n.steps, inkStep{air: true})
	case (k == KeyLeft || k == KeyRight) && down:
		return n.tap(k, 1)
	case isWalk(k):
		p := natroPen{held: n.held}
		p.key(k, down)
		n.held = p.held
	}
	return nil
}

func (n *natroInk) tap(k Key, times int) error {
	switch k {
	case KeyE:
		n.steps = append(n.steps, inkStep{air: true})
	case KeyLeft:
		n.yaw -= times
	case KeyRight:
		n.yaw += times
	}
	return nil
}

func (n *natroInk) walk(tiles float64) error {
	if dx, dy := way(n.held); dx != 0 || dy != 0 {
		n.steps = append(n.steps, inkStep{d: rotated(spotXY{dx, dy}.times(tiles*natroTile/math.Hypot(dx, dy)), n.yaw)})
	}
	return nil
}

func (n *natroInk) wait(ms float64) error {
	if len(n.steps) > 0 && n.steps[len(n.steps)-1].air { // летит, а не идёт
		return nil
	}
	return n.walk(ms / 1000 * baseSpeed / natroTile)
}
func (n *natroInk) soon(float64, Key) error { return nil }

func (n *natroInk) call(name string) (bool, error) {
	if name == "nm_gotoramp" || name == "nm_gotocannon" {
		n.steps = append(n.steps, inkStep{gate: true})
	}
	return true, nil
}

// natroInked — дорога до поля или домой по местам игры. nil — где она проходит, неизвестно.
func (e *Engine) natroInked(cfg Config, field string, home bool) *inkWalk {
	area, ok := theMap().field(field)
	if !ok {
		return nil
	}
	kind, ink := "gtf", new(natroInk)
	if home {
		kind = "wf"
		ink.yaw = e.natroFacing(cfg, field)
	}
	name, err := natroRoad(kind, field)
	if err != nil {
		return nil
	}
	s, err := natroScript(e.store.dir, name)
	if err != nil {
		return nil
	}
	vars := e.natroVars(cfg)
	if home {
		vars["hiveslot"] = 0.0
	}
	if s.run(ink, vars) != nil {
		return nil
	}
	if home {
		return inkHome(ink.steps, area)
	}
	return inkOut(ink.steps, area)
}

// inkWalk двигает точку вместе с персонажем: какая часть дороги пройдена, там и точка.
type inkWalk struct {
	line       []spotXY
	long, gone float64  // сколько студов в скрипте и сколько из них пройдено
	next       *inkWalk // дорога после полёта
}

func inkWay(line []spotXY, steps []inkStep) *inkWalk {
	w := &inkWalk{line: line}
	for _, s := range steps {
		w.long += math.Hypot(s.d.x, s.d.y)
	}
	return w
}

func inkBetween(a, b spotXY) *inkWalk { return &inkWalk{line: []spotXY{a, b}, long: a.far(b)} }

func (w *inkWalk) at() spotXY {
	long := 0.0
	for i := 1; i < len(w.line); i++ {
		long += w.line[i].far(w.line[i-1])
	}
	left := long * clamp(w.gone/max(1, w.long), 0, 1)
	for i := 1; i < len(w.line); i++ {
		if d := w.line[i].far(w.line[i-1]); left > d {
			left -= d
		} else {
			return w.line[i-1].to(w.line[i], left/max(1e-6, d))
		}
	}
	return w.line[len(w.line)-1]
}

// inked: персонаж прошёл ещё studs.
func (n *natroWalk) inked(studs float64) {
	if n.ink != nil {
		n.ink.gone += studs
		n.e.here.put(n.ink.at(), n.e.yaw, n.e.g.Now())
	}
}

// inkOn: дальше персонаж идёт по следующему куску дороги.
func (n *natroWalk) inkOn(w *inkWalk) {
	n.ink = w
	n.inked(0)
}

// natroFacing — куда смотрит камера на поле, когда макрос туда пришёл.
func (e *Engine) natroFacing(cfg Config, field string) int {
	name, err := natroRoad("gtf", field)
	if err != nil {
		return 0
	}
	ink := new(natroInk)
	if s, err := natroScript(e.store.dir, name); err == nil {
		s.run(ink, e.natroVars(cfg))
	}
	return ink.yaw
}

// inkOut: от угла у пушки, а в конце середина поля.
func inkOut(steps []inkStep, area plot) *inkWalk {
	shot := -1
	for i, s := range steps {
		if s.air {
			shot = i
		}
	}
	line := []spotXY{{}}
	add := func(steps []inkStep) {
		for _, s := range steps {
			if !s.air && !s.gate {
				line = append(line, line[len(line)-1].add(s.d))
			}
		}
	}
	if shot < 0 {
		add(steps)
		line = stretch(line, area.mid())
		return inkWay(line, steps)
	}
	add(steps[:shot])
	rest := spotXY{}
	for _, s := range steps[shot+1:] {
		rest = rest.add(s.d)
	}
	line = append(line, area.grow(12).in(area.mid().sub(rest)))
	from := len(line) - 1
	add(steps[shot+1:])
	after := stretch(line[from:], area.mid())
	w := inkWay(line[:from:from], steps[:shot])
	w.next = inkWay(after, steps[shot+1:])
	return w
}

// inkHome: сначала дорога прижимается к краям поля, а кончается у шестого улья, откуда макрос идёт вдоль ульев к своему.
func inkHome(steps []inkStep, area plot) *inkWalk {
	line := []spotXY{area.mid()}
	from, wide, high := 0, false, false
	top := math.Inf(1)
	if area.y1 < 0 { // ульи стоят у стены, выше них дороги нет
		top = 0
	}
	for _, s := range steps {
		if s.air || s.gate {
			continue
		}
		p := line[len(line)-1].add(s.d)
		if q := area.in(p); !wide || !high { // в углу поля дорога уже настоящая
			wide, high = wide || q.x != p.x, high || q.y != p.y
			p, from = q, len(line)
		}
		p.y = min(p.y, top)
		line = append(line, p)
	}
	line = append(line[:from:from], stretch(line[from:], theMap().hive(hives))...)
	return inkWay(line, steps)
}

// stretch ставит конец дороги в b, а разницу раскладывает по всей длине.
func stretch(line []spotXY, b spotXY) []spotXY {
	long := 0.0
	for i := 1; i < len(line); i++ {
		long += line[i].far(line[i-1])
	}
	if long == 0 {
		return append(line, b)
	}
	by, gone, prev := b.sub(line[len(line)-1]), 0.0, line[0]
	for i := range line {
		p := line[i]
		gone += p.far(prev)
		prev = p
		line[i] = p.add(by.times(gone / long))
	}
	return line
}

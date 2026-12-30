package main

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// Что макрос делает прямо сейчас и что сделает следом. Это читает остров. «Дальше» считается по тем же правилам, по которым
// круг потом и решает, поэтому показывает то, что будет на самом деле, а не догадку.

// task — каким делом занят вместо фарма, act — что именно делает в эту минуту.
func (e *Engine) task(name, act string) { e.set(func(s *State) { s.Task, s.Act = name, act }) }

// begun — начал дело круга: key называет его так же, как errandsAhead.
func (e *Engine) begun(cfg Config, key, name, act string) {
	e.task(name, act)
	if st := e.State(); st.Errand != "" {
		e.job, e.sells = key, !strings.HasPrefix(key, "quest read")
		e.foresee(cfg, onErrand)
	}
}

func (e *Engine) act(what string) { e.set(func(s *State) { s.Act = what }) }

// hitch — заминка: пока она не кончится, остров говорит о ней. Вызывать так: defer e.hitch("…")().
func (e *Engine) hitch(what string) func() {
	was := ""
	e.set(func(s *State) { was, s.Hitch = s.Hitch, what })
	return func() { e.set(func(s *State) { s.Hitch = was }) }
}

// stageAct — чем занят на этапе дороги. far — идёт не на поле, а к другому месту.
func stageAct(n int, far bool) string {
	switch {
	case n == stOut:
		return "Выхожу от улья"
	case n == stField && far:
		return "От пушки к месту"
	case n == stField:
		return "От пушки на поле"
	case n == stWall, n == stCannon:
		return "Иду к ульям"
	case n == stHome:
		return "Ищу свой улей"
	}
	return ""
}

// queue — очередь полей: чей сейчас ход. on — идёт обычный фарм, а не проверка.
type queue struct {
	on    bool
	n     int
	guest bool // на поле пришёл не по очереди: ради квеста или бустера
}

type legOfDay int

const (
	onField  legOfDay = iota // фармит
	goingIn                  // идёт домой
	atHive                   // сдаёт пыльцу
	onErrand                 // занят делом, это дело в список не попадёт
	goingOut                 // идёт на поле
)

const (
	aheadMost = 3
	homeWalk  = 25 * time.Second // примерно столько идти с поля до улья
)

// foresee пересчитывает, что будет дальше. first — то, что точно случится раньше остального. Зовёт только сам круг.
func (e *Engine) foresee(cfg Config, where legOfDay, first ...string) {
	if !e.turns.on {
		return
	}
	now, list, journal := e.g.Now(), slices.Clone(first), false
	st := e.State()
	if where == onField {
		now = now.Add(time.Duration(st.LeaveIn)*time.Second + homeWalk)
	}
	wreath := e.job == "collect "+wreathID // к венку ходят до сдачи, поэтому и она, и все дела ещё впереди
	if wreath {
		list = append(list, "сдать мёд")
	} else if where == onErrand && e.sells {
		road := 15 * time.Second // пока вернётся, шар может успеть созреть
		if e.job != "" {
			road = 75 * time.Second
		}
		if in, ok := e.balloonIn(cfg); ok && in-road <= balloonEarly(cfg) {
			list = append(list, "сдать шар")
		}
	}
	if where == onField || where == goingIn {
		if k, _ := collectKindOf(wreathID); collectOpen(cfg, st.Collect, k, now) && st.Bag >= .1 {
			list = append(list, k.title())
		}
		if in, ok := e.balloonIn(cfg); cfg.Balloon == "always" || ok && in-now.Sub(e.g.Now()) <= balloonEarly(cfg) {
			list = append(list, "сдать мёд и шар")
		} else if where == onField || st.Bag >= .01 {
			list = append(list, "сдать мёд")
		}
	}
	if where == goingOut {
		list = append(list, "фарм "+itoa(e.stayFor(cfg, st.Field))+" мин")
	} else {
		if st.Errand == "" || now.Sub(e.errandsFrom) < errandsMost {
			more := e.errandsAhead(cfg, now, where == onErrand && !wreath)
			list = append(list, more...)
			journal = slices.Contains(more, questJob{kind: "read"}.ahead()) || strings.HasPrefix(e.job, "quest read")
		}
		if f := e.fieldAhead(cfg, where, now); f != "" && journal { // что в журнале, макрос ещё не знает
			list = append(list, "квест или поле "+f)
		} else if f != "" {
			list = append(list, "поле "+f)
		}
	}
	list = list[:min(len(list), aheadMost)]
	e.set(func(s *State) { s.Next = list })
}

// balloonEarly: если до шара осталось столько, макрос сдаёт его сразу вместе с мёдом.
func balloonEarly(cfg Config) time.Duration {
	return min(time.Minute, time.Duration(cfg.BalloonMin)*time.Minute/4)
}

// stayFor — сколько минут пробудет на поле, если рюкзак не наполнится раньше.
func (e *Engine) stayFor(cfg Config, field string) int {
	m := cfg.minutes(field)
	if q := e.questMinutes(cfg, field); q > 0 {
		m = q
	}
	if in, ok := e.balloonIn(cfg); ok {
		m = min(m, int((in+30*time.Second)/time.Minute))
	}
	return max(1, m)
}

// fieldAhead — следующее поле: сначала квест, потом бустер, потом очередь.
func (e *Engine) fieldAhead(cfg Config, where legOfDay, now time.Time) string {
	if cfg.Quests.On {
		b := e.quests()
		e.mu.Lock()
		_, f := b.goal(cfg.Quests, now)
		e.mu.Unlock()
		if f != "" && e.fieldRoute(f) != nil {
			return f
		}
	}
	if r := e.boostAt(cfg, now); r != nil {
		return r.Name
	}
	routes, n := e.plan(cfg), e.turns.n
	if len(routes) == 0 {
		return ""
	}
	if where == onField && !e.turns.guest {
		n++
	}
	return routes[n%len(routes)].Name
}

// errandsAhead — дела, которые макрос начнёт у улья в now, по порядку. busy — первое такое же, как сейчас, уже делается.
func (e *Engine) errandsAhead(cfg Config, now time.Time, busy bool) (out []string) {
	st := e.State()
	add := func(key, name string) {
		if !busy || key != e.job {
			out = append(out, name)
		}
	}
	late := func(id string) bool { // к прежним видам дел в этом же круге макрос не возвращается
		past := st.Errand != "" && e.job != "collect "+wreathID && slices.Index(errandOrder, id) < slices.Index(errandOrder, st.Errand)
		return past || now.Before(e.slips[id].till)
	}
	if cfg.Planters.On && !late("planters") {
		b := e.planters()
		e.mu.Lock()
		c, have := *b, e.planter.have
		c.Missing = maps.Clone(b.Missing)
		e.mu.Unlock()
		for i := c.due(now); i >= 0; i = c.due(now) {
			add("reap "+c.Slots[i].Field, "собрать плантер на "+c.Slots[i].Field)
			c.free(i)
		}
		if j, ok := c.next(cfg.Planters, have, now); ok {
			add("plant "+j.field, "поставить плантер на "+j.field)
		}
	}
	if cfg.Collect.On && !late("collect") {
		seen, boost, last := map[string]bool{}, collectKind{}, false
		for _, k := range collectKinds {
			switch {
			case k.Group == "boost" && now.Sub(st.Collect[k.ID].Last) < boostGap:
				last = true
			case k.ID == wreathID || seen[k.ID] || !collectOpen(cfg, st.Collect, k, now):
			case k.Group == "boost":
				if boost.ID == "" || st.Collect[k.ID].Last.Before(st.Collect[boost.ID].Last) {
					boost = k
				}
			default:
				add("collect "+k.ID, k.title())
				if near, ok := collectKindOf(k.next); ok && !seen[near.ID] && collectOpen(cfg, st.Collect, near, now) {
					seen[near.ID] = true
					add("collect "+near.ID, near.title())
				}
			}
		}
		if boost.ID != "" && !last {
			add("collect "+boost.ID, boost.title())
		}
	}
	if cfg.Quests.On && !late("quests") {
		b := e.quests()
		e.mu.Lock()
		j, ok := b.next(cfg.Quests, questCan, now)
		e.mu.Unlock()
		if key := "quest " + j.kind + j.key(); ok && busy && key == e.job && j.kind != "read" {
			j = questJob{kind: "read"} // после любого дела квеста макрос открывает журнал
			out = append(out, j.ahead())
		} else if ok {
			add(key, j.ahead())
		}
	}
	return out
}

func collectOpen(cfg Config, marks map[string]CollectMark, k collectKind, now time.Time) bool {
	return cfg.Collect.On && cfg.Collect.Items[k.ID] && !(k.Gun && cfg.OnFoot) && !now.Before(marks[k.ID].Next)
}

// ahead — дело квеста словами для «Дальше».
func (j questJob) ahead() string {
	g, _ := questGiverOf(j.giver)
	switch j.kind {
	case "read":
		return "посмотреть журнал квестов"
	case "talk":
		return "сходить к " + g.title
	case "feed":
		return "покормить пчёл"
	case "ants":
		return "Испытание муравьёв"
	case "boost":
		if k, ok := collectKindOf(j.what); ok {
			return k.title()
		}
	case "kill":
		return "бить " + j.what + " на " + j.field
	}
	return ""
}

// now — то же дело для заголовка, пока макрос его делает.
func (j questJob) now() string {
	g, _ := questGiverOf(j.giver)
	switch j.kind {
	case "read":
		return "Смотрю журнал квестов"
	case "talk":
		return "Квест " + g.title
	case "feed":
		return "Кормлю пчёл"
	case "kill":
		return "Бью " + j.what + " на " + j.field
	}
	return j.ahead()
}

// bagPace прикидывает, когда наполнится рюкзак, по тому, как он наполнялся последние полторы минуты.
type bagPace struct{ dots []bagDot }

type bagDot struct {
	at time.Time
	v  float64
}

func (p *bagPace) eta(now time.Time, v, full float64) (time.Duration, bool) {
	if n := len(p.dots); n > 0 && v < p.dots[n-1].v-.01 { // бонус к рюкзаку включился или кончился: прежние точки не годятся
		p.dots = p.dots[:0]
	}
	if n := len(p.dots); n == 0 || now.Sub(p.dots[n-1].at) >= 2*time.Second {
		p.dots = append(p.dots, bagDot{now, v})
	}
	for len(p.dots) > 1 && now.Sub(p.dots[0].at) > 90*time.Second {
		p.dots = p.dots[1:]
	}
	was := p.dots[0]
	d := now.Sub(was.at)
	if d < 20*time.Second || v-was.v < .02 {
		return 0, false
	}
	return max(0, time.Duration(float64(d)*(full-v)/(v-was.v))), true
}

// leaving — через сколько уйдёт с поля и почему: time, balloon или bag. gone — сколько уже там, most — сколько самое большее.
func (e *Engine) leaving(cfg Config, gone, most time.Duration, bag time.Duration, bagOK bool) (time.Duration, string) {
	left, why := most-gone, "time"
	if in, ok := e.balloonIn(cfg); ok && e.examFor == 0 {
		if in = max(in, 45*time.Second-gone); in < left {
			left, why = in, "balloon"
		}
	}
	if bagOK && bag < left {
		left, why = bag, "bag"
	}
	return max(0, left), why
}

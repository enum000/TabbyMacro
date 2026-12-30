package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
)

// Память об ошибках. Макрос помнит каждое место, где застревал: на какой дороге, сколько раз и что там помогло.
// Если дорога после обхода привела куда надо, в следующий раз он сразу делает то же самое. Если не привела,
// этот способ для этого места считается плохим, и макрос пробует другой.

// Cure — чем макрос обходит препятствие.
type Cure string

const (
	byHop   Cure = "прыжок"
	byRight Cure = "справа"
	byLeft  Cure = "слева"
)

// Snag — место, где макрос застревает. Wide — на сколько студов в сторону там пришлось отойти.
type Snag struct {
	Leg   int     `json:"leg"`
	Ms    int     `json:"ms"`
	Times int     `json:"times"`
	Cure  Cure    `json:"cure,omitempty"`
	Wide  float64 `json:"wide,omitempty"`
	Bad   []Cure  `json:"bad,omitempty"`
	Row   int     `json:"row,omitempty"`   // сколько раз подряд помог именно Cure
	Early bool    `json:"early,omitempty"` // обходить заранее пробовал, вышло хуже

	people int // скольким людям помог этот способ, если его подсказала общая память

	last Cure // что сработало в этот раз: помогло ли, станет ясно в конце дороги
	wide float64

	doubt bool // дорога ещё не изучена: это может быть и нужная стенка
}

func (s Snag) plan() string {
	switch {
	case s.Cure == byHop:
		return "Сразу прыгаю"
	case s.Cure != "":
		return "Сразу обхожу " + string(s.Cure)
	case len(s.Bad) > 0:
		return "Пробую по-другому"
	}
	return "Ищу обход"
}

func (s Snag) at(leg int, ms float64) bool {
	return s.Leg == leg && math.Abs(float64(s.Ms)-ms) < wallNear
}

func (s Store) snagsPath() string { return filepath.Join(s.dir, "застревания.json") }

func (e *Engine) trouble() map[string][]Snag {
	if e.snags == nil {
		e.snags = map[string][]Snag{}
		if b, err := os.ReadFile(e.store.snagsPath()); err == nil && json.Unmarshal(b, &e.snags) != nil || e.snags == nil {
			e.snags = map[string][]Snag{}
		}
	}
	return e.snags
}

func (e *Engine) saveSnags() {
	if err := save(e.store.snagsPath(), e.snags); err != nil {
		e.note("Не смог запомнить, где застрял: " + err.Error())
	}
}

// snag — что известно про это место дороги.
func (e *Engine) snag(r *Route, leg int, since float64) Snag {
	var own Snag
	list := e.trouble()[r.ID]
	if i := slices.IndexFunc(list, func(s Snag) bool { return s.at(leg, since) }); i >= 0 {
		own = list[i]
	}
	return e.advice(r, own, leg, since)
}

// remember записывает, что макрос застрял и чем это кончилось.
func (e *Engine) remember(r *Route, leg int, since float64, how Cure, ok bool) {
	if r.bare {
		road := &e.passed[len(e.passed)-1]
		road.snags, road.cures = append(road.snags, Wall{leg, int(since)}), append(road.cures, map[bool]Cure{true: how}[ok])
	}
	if r.ID == "" {
		return
	}
	list := e.trouble()[r.ID]
	i := slices.IndexFunc(list, func(s Snag) bool { return s.at(leg, since) })
	if i < 0 {
		i = len(list)
		list = append(list, Snag{Leg: leg, Ms: int(since)})
	}
	e.snags[r.ID] = list
	s := &list[i]
	s.Times++
	s.last, s.wide = how, e.wide
	if !ok { // ни один способ не помог: в следующий раз всё сначала
		s.Cure, s.Wide, s.Bad, s.last, s.Row = "", 0, nil, "", 0
	}
	road := &e.passed[len(e.passed)-1]
	if slices.Contains(road.early, Wall{s.Leg, s.Ms}) { // обошёл заранее и всё равно упёрся
		s.Early, s.Row = true, 0
	}
	road.snags = append(road.snags, Wall{s.Leg, s.Ms})
	e.saveSnags()
}

// learn подводит итог пройденных дорог: помогли ли на них обходы.
func (e *Engine) learn(good bool) {
	e.lessonsDone(map[bool]string{true: "дошёл", false: "не дошёл"}[good])
	changed := false
	for _, p := range e.passed {
		e.judge(p, good)
		list := e.trouble()[p.id]
		for _, w := range p.snags {
			for i := range list {
				s := &list[i]
				if s.Leg != w.Leg || s.Ms != w.Ms || s.last == "" {
					continue
				}
				e.tell(p, *s, good)
				if changed = true; good {
					if s.Cure != s.last {
						e.note(fmt.Sprintf("Запомнил: здесь помогает %s", s.last))
						s.Row, s.Early = 0, false
					}
					s.Row++
					s.Cure, s.Wide = s.last, s.wide
					s.Bad = slices.DeleteFunc(s.Bad, func(c Cure) bool { return c == s.last })
				} else {
					s.Early, s.Row = s.Early || slices.Contains(p.early, w), 0
					if s.Cure == s.last {
						s.Cure, s.Wide = "", 0
					}
					if !slices.Contains(s.Bad, s.last) {
						s.Bad = append(s.Bad, s.last)
					}
					if len(s.Bad) > 2 { // плохо всё, значит, дело не в способе
						s.Bad = nil
					}
				}
				s.last = ""
			}
		}
	}
	if changed {
		e.saveSnags()
	}
}

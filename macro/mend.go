package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Дороги чинят себя сами. Запись человека остаётся нетронутой: починка лежит отдельно и действует, только пока
// с ней дорога проходит лучше, чем без неё. Чинить макрос умеет двумя способами.
//
// Первый: место, где он раз за разом застревает и выбирается одинаково, обходить заранее, не упираясь.
// Второй: если дорога часто приводит не туда, дольше дожимать в стенки, в которые человек упирался по пути.
// Стенка ставит персонажа ровно, и чем вернее он до неё дошёл, тем точнее остаток дороги.

const (
	mendRow   = 3  // сколько раз подряд способ должен помочь, чтобы обходить заранее
	mendLast  = 8  // сколько последних проходов помнить
	mendBad   = 2  // столько неудач среди них, и дорогу пора чинить
	mendTries = 4  // сколько раз проверить починку, прежде чем оставить
	mendAgain = 10 // раз во столько проходов проверить, стоит ли там ещё что-то: если нет, дальше идти прямо
	mendAhead = 2  // за сколько студов до препятствия сворачивать
)

// mendWays — починки по очереди: на сколько дольше стоять в стенку.
var mendWays = []struct {
	name string
	more time.Duration
}{{"дожим", 400 * time.Millisecond}, {"дожим2", 900 * time.Millisecond}}

// Mend — что известно о починке одной дороги.
type Mend struct {
	Made  time.Time `json:"made"`  // чья это запись: у новой записи всё сначала
	Plain []bool    `json:"plain"` // чем кончились последние проходы как в записи
	Way   string    `json:"way,omitempty"`
	With  []bool    `json:"with,omitempty"` // и с починкой
	Kept  bool      `json:"kept,omitempty"` // починка проверена и осталась
	Bad   []string  `json:"bad,omitempty"`  // что пробовал и не помогло
}

func tallyOf(list []bool) (good, bad int, part float64) {
	for _, ok := range list {
		if ok {
			good++
		} else {
			bad++
		}
	}
	return good, bad, float64(good) / float64(max(1, len(list)))
}

func (s Store) mendsPath() string { return filepath.Join(s.dir, "починки.json") }

func (e *Engine) allMends() map[string]*Mend {
	if e.mends == nil {
		if b, err := os.ReadFile(e.store.mendsPath()); err != nil || json.Unmarshal(b, &e.mends) != nil || e.mends == nil {
			e.mends = map[string]*Mend{}
		}
		for k, m := range e.mends {
			if m == nil {
				delete(e.mends, k)
			}
		}
	}
	return e.mends
}

// ahead — препятствие, которое пора обходить, не дожидаясь упора. from — с какой мс записи.
type ahead struct {
	Snag
	from float64
}

// mended — чем этот проход по дороге будет отличаться от записи. Зовётся сразу после setOut.
func (e *Engine) mended(r *Route, walls []Wall, base float64) (press time.Duration, early []ahead) {
	if r.ID == "" || r.anywhere {
		return
	}
	road := &e.passed[len(e.passed)-1]
	if e.Config().Dodge && (r.Back || e.outToo) { // к полю заранее обходить нечего: до пушки пара шагов, а потом полёт
		for _, s := range e.trouble()[r.ID] {
			if s.Early || s.Row < mendRow || s.Row%mendAgain == mendAgain-1 || s.Cure == "" || s.Leg >= len(r.Events) || !e.alien(r, s.Leg, float64(s.Ms)) {
				continue
			}
			from := float64(s.Ms) - mendAhead/paceAt(r.Haste, float64(s.Ms), base)*1000
			early = append(early, ahead{s, max(from, float64(r.Events[s.Leg].Ms)+20)})
		}
	}
	m := e.allMends()[r.ID]
	if m == nil || !m.Made.Equal(r.Made) {
		m = &Mend{Made: r.Made}
		e.mends[r.ID] = m
	}
	if !slices.ContainsFunc(walls, func(w Wall) bool { return !lastPush(r, w.Leg) }) { // дожимать не во что
		return
	}
	if _, bad, _ := tallyOf(m.Plain); m.Way == "" && bad >= mendBad {
		for _, w := range mendWays {
			if !slices.Contains(m.Bad, w.name) {
				m.Way, m.With = w.name, nil
				e.note("Дорога часто сбивается. Пробую её починить: дольше стою в стенку")
				break
			}
		}
	}
	for _, w := range mendWays {
		if w.name == m.Way {
			press = w.more
		}
	}
	road.mend = m.Way
	return
}

// judge подводит итог прохода: оставить ли починку.
func (e *Engine) judge(p passed, good bool) {
	m := e.allMends()[p.id]
	if m == nil || p.id == "" {
		return
	}
	add := func(list []bool) []bool {
		list = append(list, good)
		return list[max(0, len(list)-mendLast):]
	}
	if p.mend == "" {
		m.Plain = add(m.Plain)
	} else if p.mend == m.Way {
		m.With = add(m.With)
		_, bad, now := tallyOf(m.With)
		_, _, was := tallyOf(m.Plain)
		switch {
		case bad >= mendBad && now <= was || bad > len(m.With)/2 && bad >= mendBad:
			e.note("Починка не помогла, иду снова как в записи")
			m.Bad = append(m.Bad, m.Way)
			m.Way, m.With, m.Kept = "", nil, false
			if len(m.Bad) < len(mendWays) { // следующий способ пробуем сразу, а если все плохи, ждём новых неудач
				break
			}
			m.Plain = nil
		case !m.Kept && len(m.With) >= mendTries && now > was:
			m.Kept = true
			e.note(fmt.Sprintf("Починка помогла и остаётся: дошёл %d из %d, а раньше %.0f%%. Запись не менял", len(m.With)-bad, len(m.With), was*100))
		}
	}
	if err := save(e.store.mendsPath(), e.mends); err != nil {
		e.note("Не смог записать починку: " + err.Error())
	}
}

// dodgeEarly обходит знакомое препятствие, не упираясь в него. Отвечает, с какого места записи идти дальше.
func (e *Engine) dodgeEarly(r *Route, walls []Wall, s ahead, pos, base float64) (float64, error) {
	left, speed, next := e.room(r, walls, s.Leg, pos, base)
	if left < stuckMin+mendAhead {
		return pos, nil
	}
	e.say("Обхожу знакомое препятствие заранее")
	far, how, ok, err := e.around(e.walkKeys(func(k Key) bool { return e.held[k] }), left, next, s.Snag, 0)
	if err != nil {
		return pos, err
	}
	road, at := &e.passed[len(e.passed)-1], Wall{s.Leg, s.Ms}
	list := e.trouble()[r.ID]
	i := slices.IndexFunc(list, func(o Snag) bool { return o.Leg == s.Leg && o.Ms == s.Ms })
	if i < 0 {
		return pos + far/speed, nil
	}
	if !ok || how != s.Cure { // заранее не вышло: дальше как раньше, сначала упереться
		list[i].Early, list[i].Row = true, 0
		e.saveSnags()
		if !ok {
			e.keep("не обошёл.png")
			return pos, errStuck
		}
	}
	list[i].last, list[i].wide = how, e.wide
	road.early, road.snags = append(road.early, at), append(road.snags, at)
	return pos + far/speed, nil
}

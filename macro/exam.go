package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Экзамен проходит все записанные дороги туда и обратно по нескольку раз и показывает, какая надёжная, а какая сбивается.
// На каждом поле макрос стоит совсем недолго: только чтобы пошла пыльца, тогда точно ясно, что он на поле.

const (
	examRounds = 3
	examFarm   = 25 * time.Second // дольше, чем нужно, чтобы понять, что пыльца не прибавляется
)

// ExamRow — как сдаёт экзамен дорога до одного поля.
type ExamRow struct {
	Field  string `json:"field"`
	Tries  int    `json:"tries"`
	Out    int    `json:"out"`   // сколько раз дошёл до поля
	Homes  int    `json:"homes"` // сколько раз шёл домой пешком
	Back   int    `json:"back"`  // и сколько раз дошёл
	Snags  int    `json:"snags"` // сколько раз по дороге обходил препятствия
	Reason string `json:"reason"`
}

type Exam struct {
	At   time.Time `json:"at"`
	Hive int       `json:"hive"`
	N    int       `json:"n"` // сколько проходов сделано
	Of   int       `json:"of"`
	Rows []ExamRow `json:"rows"`
}

func (s Store) examPath() string { return filepath.Join(s.dir, "экзамен.json") }

func (s Store) exam() *Exam {
	b, err := os.ReadFile(s.examPath())
	x := new(Exam)
	if err != nil || json.Unmarshal(b, x) != nil {
		return nil
	}
	return x
}

// Exam запускает экзамен по полям, до которых есть дорога: по всем или только по выбранным для фарма.
func (e *Engine) Exam(chosen bool) error {
	cfg := e.Config()
	if _, err := e.store.road(cfg.Hive); err != nil {
		return err
	}
	var routes []*Route
	if chosen {
		routes = e.plan(cfg)
	} else {
		for _, r := range e.store.fields() {
			full, err := e.store.route(r.ID)
			if err != nil {
				return err
			}
			routes = append(routes, full)
		}
	}
	if len(routes) == 0 {
		return errors.New("сначала запиши путь хотя бы до одного поля")
	}
	return e.begin("run", func() error {
		e.slotAt, e.from, e.farmed = [7]time.Time{}, nil, false
		if err := e.ready(); err != nil {
			return err
		}
		e.set(func(s *State) { s.Check = "exam" })
		x := &Exam{At: e.g.Now(), Hive: cfg.Hive, Of: examRounds * len(routes)}
		for _, r := range routes {
			x.Rows = append(x.Rows, ExamRow{Field: r.Name})
		}
		e.examFor = examFarm
		defer func() { e.examFor = 0 }()
		show := func() {
			y := *x
			y.Rows = slices.Clone(x.Rows)
			e.set(func(s *State) { s.Exam = &y })
		}
		show()
		home := false // стоит у улья после дороги домой
		for range examRounds {
			for i, r := range routes {
				row := &x.Rows[i]
				e.say("Экзамен, проход %d из %d: %s", x.N+1, x.Of, r.Name)
				snags := e.State().Stuck
				here, err := e.examine(cfg, r, row, home)
				if err != nil {
					return err
				}
				home = here
				row.Snags += e.State().Stuck - snags
				x.N++
				show()
				if err := save(e.store.examPath(), x); err != nil {
					e.note("Не смог записать экзамен: " + err.Error())
				}
			}
		}
		out, back, homes := 0, 0, 0
		for _, row := range x.Rows {
			out, back, homes = out+row.Out, back+row.Back, homes+row.Homes
		}
		e.g.Beep(true)
		e.say("Экзамен закончен: до поля дошёл %d раз из %d, домой %d из %d", out, x.N, back, homes)
		return nil
	})
}

// examine — один проход. Ошибки дороги идут в row, а err останавливает весь экзамен.
func (e *Engine) examine(cfg Config, r *Route, row *ExamRow, home bool) (here bool, err error) {
	row.Tries++
	bad := func(err error) error {
		if !pathFault(err) && !errors.Is(err, errHive) && !errors.Is(err, errHome) && !errors.Is(err, errKnocked) && !errors.Is(err, errAskew) {
			return err
		}
		e.releaseAll()
		e.failed()
		e.spill("экзамен: " + err.Error())
		row.Reason = err.Error()
		return nil
	}
	e.from, e.passed = nil, nil
	e.rescues = 0
	e.set(func(s *State) { s.Field = r.Name })
	there := func() error {
		if !home {
			e.say("Возвращаюсь к улью")
			if err := e.reset(cfg); err != nil {
				return err
			}
		}
		if err := e.convert(cfg, e.examSells); err != nil {
			return err
		}
		if err := e.natroOut(cfg, r.Name); err != nil {
			return err
		}
		if err := e.natroPlace(cfg, r.Name); err != nil {
			return err
		}
		return e.farm(cfg, r.Name)
	}
	err = there()
	e.examSells = false
	if err != nil {
		return false, bad(err)
	}
	row.Out++
	e.farmed = true
	_, back := e.store.backs()[r.Name]
	if _, ok := e.store.homes()[cfg.Hive]; !back || !ok {
		return false, nil
	}
	row.Homes++
	here, selling, err := e.natroHome(cfg, r.Name)
	if err != nil {
		return false, bad(err)
	}
	if e.reborn { // дорога тут ни при чём
		row.Homes--
		e.examSells = selling
		return here, nil
	}
	if !here {
		row.Reason = "по дороге домой сбился"
		return false, nil
	}
	row.Back++
	e.examSells = selling
	return true, nil
}

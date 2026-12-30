package main

import (
	"errors"
	"time"
)

// Круг состоит из этапов, и каждый можно проверить и переписать отдельно от остальных.
const (
	stOut    = 1 // от улья в угол у пушки, одна на улей
	stField  = 2 // от угла до середины поля
	stWall   = 3 // с любого места поля в угол этого поля
	stCannon = 4 // из угла поля в угол у пушки
	stHome   = 5 // от угла к улью, одна на улей
)

func stageName(n int, field string, hive int) string {
	switch n {
	case stOut:
		return "От улья " + itoa(hive) + " до пушки"
	case stField:
		return "От пушки до поля " + field
	case stWall:
		return "С поля " + field + " домой"
	case stCannon:
		return "Из угла " + field + " к пушке"
	case stHome:
		return "Ищу улей " + itoa(hive)
	}
	return ""
}

// stage отмечает, какой этап начался.
func (e *Engine) stage(n int) {
	st, was := e.State(), n
	if st.Errand == "collect" || st.Errand == "quests" && st.Field == "" { // дорога не на поле, а куда идёт, уже сказано
		n = 0
	}
	hive := e.Config().Hive
	e.set(func(s *State) {
		s.At, s.Act = n, stageAct(was, n != was)
		if s.Hive > 0 {
			hive = s.Hive
		}
	})
	if n > 0 {
		e.say("Этап %d из 5. %s", n, stageName(n, e.State().Field, hive))
	}
}

// motion описывает движение словами для острова.
func (e *Engine) motion(k Key, down bool) {
	text := ""
	switch {
	case down && k == KeyE:
		text = "Жму E"
	case down && k == KeySpace:
		text = "Прыгаю"
	case down && (k == KeyLeft || k == KeyRight):
		text = "Поворачиваю камеру"
	case isWalk(k):
		text = e.heading("Иду")
	default:
		return
	}
	if text == "" {
		now := e.g.Now()
		e.set(func(s *State) { s.stoodAt = now })
		return
	}
	e.set(func(s *State) { s.Move, s.stoodAt = text, time.Time{} })
}

func (e *Engine) heading(verb string) string {
	var way []string
	for _, q := range []struct {
		k Key
		t string
	}{{KeyW, "вперёд"}, {KeyS, "назад"}, {KeyA, "влево"}, {KeyD, "вправо"}} {
		if e.held[q.k] {
			way = append(way, q.t)
		}
	}
	switch len(way) {
	case 0:
		return ""
	case 1:
		return verb + " " + way[0]
	}
	return verb + " " + way[0] + " и " + way[1]
}

func (e *Engine) leaning(on bool) {
	verb := "Иду"
	if on {
		verb = "Упираюсь в стенку:"
	}
	if t := e.heading(verb); t != "" {
		e.set(func(s *State) { s.Move = t })
	}
}

func (e *Engine) fieldRoute(name string) *Route {
	for _, r := range e.store.fields() {
		if r.Name == name {
			q, _ := e.store.route(r.ID)
			return q
		}
	}
	return nil
}

func (e *Engine) retry(f func() error) { e.mu.Lock(); e.again = f; e.mu.Unlock() }

// Again повторяет запись, которая сорвалась.
func (e *Engine) Again() error {
	e.mu.Lock()
	f := e.again
	e.mu.Unlock()
	if f == nil {
		return errors.New("повторять нечего")
	}
	return f()
}

// Redo записывает заново только один этап.
func (e *Engine) Redo(n int, field string) error {
	if natroOnly {
		return errNatro
	}
	switch n {
	case stOut:
		return e.RecordRoad(e.Config().Hive)
	case stField:
		return e.Record(field)
	case stWall, stCannon:
		if _, ok := e.store.backs()[field]; ok {
			return e.recordBack(field, n)
		}
		return e.RecordBack(field)
	case stHome:
		return e.RecordHome()
	}
	return errors.New("нет такого этапа")
}

// TryStage проходит дорогу и останавливается в конце этапа, чтобы посмотреть, куда он приводит.
func (e *Engine) TryStage(n int, field string) error {
	if natroOnly {
		return errNatro
	}
	cfg := e.Config()
	if n < stOut || n > stHome {
		return errors.New("нет такого этапа")
	}
	if _, err := e.store.road(cfg.Hive); err != nil {
		return err
	}
	out := e.fieldRoute(field)
	if n >= stField && n <= stCannon && out == nil {
		return errors.New("сначала запиши путь до поля")
	}
	if _, ok := e.store.backs()[field]; !ok && (n == stWall || n == stCannon) {
		return errors.New("сначала запиши дорогу домой")
	}
	h, ok := e.store.homes()[cfg.Hive]
	if !ok && n == stHome {
		return errors.New("сначала запиши дорогу от угла к улью")
	}
	return e.begin("try", func() error {
		if err := e.ready(); err != nil {
			return err
		}
		e.set(func(s *State) { s.Field = field })
		if err := e.reset(cfg); err != nil {
			return err
		}
		if err := e.toCorner(cfg); err != nil {
			return err
		}
		if n >= stField && n <= stCannon {
			e.stage(stField)
			if err := e.play(out); err != nil {
				return err
			}
		}
		if n == stWall || n == stCannon {
			if err := e.wander(cfg, field, 5*time.Second); err != nil {
				return err
			}
			if _, err := e.backTo(out, n); err != nil {
				return err
			}
		}
		if n == stHome {
			home, err := e.store.route(h.ID)
			if err != nil {
				return err
			}
			e.stage(stHome)
			if err := e.play(home); err != nil {
				return err
			}
			if here, _, err := e.arrive(); err != nil {
				return err
			} else if !here {
				return errFar
			}
		}
		e.g.Beep(true)
		e.keep("проверка этапа " + itoa(n) + " " + fileName(field) + ".png")
		e.set(func(s *State) {
			s.Last, s.LastID, s.LastName, s.LastHive, s.LastBack, s.LastAt = "tried", "", field, 0, true, n
		})
		e.say("Этап пройден. Если персонаж не там, перепиши его")
		return nil
	})
}

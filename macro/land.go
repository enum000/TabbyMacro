package main

import (
	"errors"
	"fmt"
	"time"
)

// Дорога от улья до поля вместе с проверкой, туда ли персонаж приземлился.

const (
	landWait = 5 * time.Second // за столько пыльца на поле уже точно пойдёт
	landStep = 3 * time.Second
	landWide = 16.0 // на сколько отходить, если упал мимо поля
	landLong = 28.0 // а если не долетел, идти к нему такими шагами
	landFar  = 5    // и столько раз
)

// toField ведёт от улья на поле. Если пушка не нашлась, сначала возвращается в угол и пробует ещё раз.
func (e *Engine) toField(cfg Config, r *Route) error {
	if err := e.toCorner(cfg); err != nil {
		return err
	}
	e.stage(stField)
	err := e.play(r)
	for try := 0; try < 2 && errors.Is(err, errAgain); try++ {
		err = e.play(r)
	}
	if errors.Is(err, errCannon) || errors.Is(err, errStuck) {
		saved, stop := e.rescue(cfg, false)
		if stop != nil {
			return stop
		} else if saved {
			e.stage(stField)
			err = e.play(r)
		}
	}
	if err != nil {
		return err
	}
	if err := e.landed(cfg); err != nil {
		return err
	}
	e.ownCorner(cfg)
	e.stage(0)
	return nil
}

// landed проверяет приземление. Если землю под ногами макрос узнал, он уже дошёл до нужного места. Узор цветов на новом
// сервере другой, тогда смотрит, пошла ли пыльца, и если нет, ищет поле рядом.
func (e *Engine) landed(cfg Config) error {
	e.moment("приземлился")
	if e.sure || !cfg.UseTool {
		return nil
	}
	ok, err := e.pollenIn(landWait)
	if ok || err != nil {
		return err
	}
	e.keep("упал мимо поля.png")
	e.spill("упал мимо поля")
	e.say("Пыльца не идёт, похоже, упал мимо поля. Ищу поле рядом")
	at := spotXY{}
	if to := e.fell; to != at { // парашют раскрылся поздно: поле дальше по пути
		for n := range landFar {
			went, err := e.goBy(to.times(landLong))
			if err != nil {
				return err
			}
			if ok, err := e.pollenIn(landStep); err != nil {
				return err
			} else if ok {
				e.note(fmt.Sprintf("Не долетел до поля, дошёл пешком: ещё %.0f студов", landLong*float64(n+1)))
				_, err = e.goBy(to.times(landLong))
				return err
			}
			if went.far(spotXY{}) < landLong/2 { // дальше не пускает
				break
			}
		}
	}
	for _, to := range []spotXY{{0, landWide}, {landWide, 0}, {0, -landWide}, {-landWide, 0}} {
		went, err := e.goBy(to.sub(at))
		if err != nil {
			return err
		}
		at = at.add(went)
		if ok, err := e.pollenIn(landStep); err != nil {
			return err
		} else if !ok {
			continue
		}
		e.note(fmt.Sprintf("Поле нашлось в %.0f студах", at.far(spotXY{})))
		_, err = e.goBy(to.times(.4)) // от края подальше
		return err
	}
	return errLost
}

// pollenIn машет инструментом и ждёт, пока прибавится пыльца или мёд. Если полоски не видно, верит, что всё в порядке.
func (e *Engine) pollenIn(most time.Duration) (bool, error) {
	e.g.CenterMouse()
	if err := e.press(MouseL, true); err != nil {
		return false, err
	}
	defer e.press(MouseL, false)
	var honey hiveWatch
	t0 := e.g.Now()
	e.textAt = t0
	for e.g.Now().Sub(t0) < most {
		if err := e.sleep(150 * time.Millisecond); err != nil {
			return false, err
		}
		if _, ok := e.look(); !ok {
			return true, nil
		}
		if e.watchHive(&honey); honey.grew || e.textAt.Sub(t0) > 300*time.Millisecond {
			return true, nil
		}
	}
	return false, nil
}

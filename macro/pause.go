package main

import (
	"errors"
	"time"
)

// Пауза в фарме. Встаёт макрос сразу, где бы ни был, кроме полёта: оттуда он сначала приземлится.

// Pause ставит фарм на паузу или снимает с неё.
func (e *Engine) Pause() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.st.Mode == "run" {
		e.st.Paused = !e.st.Paused
	}
}

func (e *Engine) paused() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.st.Paused }

// pausing: пора встать. В полёте нельзя: без клавиш персонаж упадёт мимо поля.
func (e *Engine) pausing() bool { return !e.vigil.rest && e.paused() }

// standBy отпускает клавиши и стоит на месте, пока человек не снимет паузу.
func (e *Engine) standBy() error {
	if !e.paused() {
		return nil
	}
	e.phase("pause")
	return e.stand("Пауза", "Фармлю дальше", func() error {
		for e.paused() {
			if err := e.sleep(100 * time.Millisecond); err != nil {
				return err
			}
		}
		e.phase("macro")
		return e.ready() // паузу могли снять из меню, тогда впереди окно меню
	})
}

const (
	awayMost = time.Minute // стоял дольше: за это время могло случиться что угодно, надёжнее начать круг с ресета
	awayHive = time.Hour   // а у улья пчёлы сдают и без окна впереди, ждать можно сколько угодно
)

// away: человек открыл поверх игры другое окно. Персонаж стоит, где стоял, поэтому, когда игра вернётся, можно идти дальше.
func (e *Engine) away() error { _, err := e.awayFor(awayMost); return err }

// awayFor говорит ещё, сколько ждал.
func (e *Engine) awayFor(most time.Duration) (time.Duration, error) {
	start := e.g.Now()
	if e.pausing() {
		if err := e.standBy(); err != nil {
			return e.g.Now().Sub(start), err
		}
	}
	_, err := e.behind(most)
	return e.g.Now().Sub(start), err
}

// behind ждёт, пока игра снова окажется впереди.
func (e *Engine) behind(most time.Duration) (time.Duration, error) {
	start := e.g.Now()
	if e.g.Focused() {
		err := e.adapt()
		if err == nil {
			err = e.handed()
		}
		return e.g.Now().Sub(start), err
	}
	e.phase("wait")
	err := e.stand("Впереди другое окно, жду Roblox", "Игра снова впереди, продолжаю", func() error {
		for from := e.g.Now(); !e.g.Focused(); {
			if e.g.Now().Sub(from) > most {
				return errFocus
			}
			if err := e.sleep(100 * time.Millisecond); err != nil {
				return err
			}
			if _, ok := e.g.Window(); !ok {
				return errors.New("окно Roblox закрылось")
			}
		}
		e.phase("macro")
		return e.sleep(200 * time.Millisecond)
	})
	if err == nil { // пока его не было, человек мог поменять масштаб или размер окна
		e.screenAt = time.Time{}
		err = e.adapt()
	}
	return e.g.Now().Sub(start), err
}

// stand отпускает клавиши, ждёт и нажимает их снова. Время, пока стоял, никуда не идёт.
func (e *Engine) stand(why, then string, wait func() error) error {
	from, held := e.g.Now(), []Key{}
	for k := range e.held {
		held = append(held, k)
	}
	e.releaseAll()
	e.say("%s", why)
	if err := wait(); err != nil {
		return err
	}
	e.say("%s", then)
	for _, k := range held {
		if k == MouseL {
			e.g.CenterMouse()
		}
		if err := e.press(k, true); err != nil {
			return err
		}
	}
	d := e.g.Now().Sub(from)
	e.rest += d
	e.stood++
	e.textAt = e.g.Now()
	e.income.shift(d)
	return nil
}

// rested говорит, сколько простоял на паузе с прошлого вопроса: это время персонаж не шёл.
func (e *Engine) rested() time.Duration {
	d := e.rest
	e.rest = 0
	return d
}

// walkTime — часы, которые на паузе стоят. По ним считается, сколько он прошёл за шаг: пока впереди другое окно, он не идёт.
func (e *Engine) walkTime() time.Time { return e.g.Now().Add(-e.rest) }

// shift вычитает паузу из времени, на которое делится мёд.
func (i *income) shift(d time.Duration) {
	if !i.from.IsZero() {
		i.from, i.dotAt = i.from.Add(d), i.dotAt.Add(d)
	}
}

// minutes — сколько самое большее стоять на этом поле.
func (c Config) minutes(field string) int {
	if m := c.PerField[field].Min; m > 0 {
		return m
	}
	return c.MaxMin
}

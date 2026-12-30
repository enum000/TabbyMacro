package main

import (
	"errors"
	"fmt"
	"image"
	"time"
)

// Экран может поменяться, пока макрос работает: человек растянул окно, развернул игру или выбрал в Windows другой масштаб.
// Макрос замечает это сам: останавливается, ждёт, пока картинка успокоится, забывает, где что стояло, и идёт дальше.

type gameScreen struct {
	size image.Point // в настоящих точках экрана
	pct  int         // масштаб интерфейса игры
}

func (s gameScreen) String() string {
	return fmt.Sprintf("Окно игры %d на %d, масштаб %d %%", s.size.X, s.size.Y, s.pct)
}

const (
	screenEvery = time.Second
	screenCalm  = 1500 * time.Millisecond // столько размер не меняется: человек отпустил край окна
	screenMost  = 8 * time.Second         // дольше подтверждения масштаба не ждёт: шестерёнку может что-то закрывать
)

// seeScreen — какое окно у игры сейчас. Свёрнутое не считается.
func (e *Engine) seeScreen() (s gameScreen, ok bool) {
	g, ok := e.g.(interface{ Screen() (image.Point, int) })
	if !ok {
		return s, false
	}
	s.size, s.pct = g.Screen()
	return s, s.size.X >= 400 && s.size.Y >= 300
}

// roomy: макрос пишет в журнал, на каком экране работает, и не начинает там, где меню игры не помещается.
func (e *Engine) roomy() error {
	s, ok := e.seeScreen()
	if !ok {
		return nil
	}
	e.fitTo(s)
	if why := cramped(s.size, s.pct); why != "" {
		return errors.New(why)
	}
	return nil
}

// fitTo запоминает окно и забывает всё, что было измерено на прежнем.
func (e *Engine) fitTo(s gameScreen) {
	if e.screenAt = e.g.Now(); s == e.screen {
		return
	}
	e.screen = s
	e.note(s.String())
	e.rowAt, e.menuAt, e.noMenu, e.planter.pct = 0, time.Time{}, 0, 0
	e.vigil.last = nil
}

// adapt подстраивается, если окно игры или масштаб поменялись. Вызывается там, где персонажу можно постоять.
func (e *Engine) adapt() error {
	if e.screen.pct == 0 || e.g.Now().Sub(e.screenAt) < screenEvery {
		return nil
	}
	e.screenAt = e.g.Now()
	now, ok := e.seeScreen()
	if !ok || now == e.screen {
		return nil
	}
	return e.stand("Экран поменялся, подстраиваюсь", "Подстроился под новый экран, продолжаю", func() error {
		from := e.g.Now()
		last, since, told := now, from, false
		for {
			if err := e.sleep(100 * time.Millisecond); err != nil {
				return err
			}
			t := e.g.Now()
			if _, open := e.g.Window(); !open {
				return errors.New("окно Roblox закрылось")
			}
			if !e.g.Focused() {
				return errFocus // дождётся игры и начнёт круг заново
			}
			s, ok := e.seeScreen()
			if !ok || s != last {
				last, since = s, t
				continue
			}
			g, can := e.g.(interface{ Settled() bool })
			if t.Sub(since) < screenCalm || can && !g.Settled() && t.Sub(since) < screenMost {
				continue
			}
			if why := cramped(s.size, s.pct); why != "" { // человек ещё может вернуть как было
				if !told {
					told = true
					e.phase("wait")
					e.say("%s", upperFirst(why))
				}
				continue
			}
			if e.fitTo(s); told {
				e.phase("macro")
			}
			if t.Sub(from) > awayMost { // за это время могло случиться что угодно
				return errFocus
			}
			return nil
		}
	})
}

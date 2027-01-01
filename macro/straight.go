package main

import (
	"fmt"
	"time"
)

// После ресета персонаж появляется у своего улья, и камера должна смотреть на улей. 27 декабря в игре она один раз
// смотрела от улья, макрос этого не заметил и ушёл в другую сторону. Перед ульями пол голубой, другого такого пола у
// персонажа за спиной нет, поэтому по нему видно, куда повёрнута камера.

// floors — какую часть земли занимает голубой пол за спиной персонажа и впереди.
func (p *plate) floors() (back, front float64) {
	var n, all [2]float64
	for v := -plateR; v <= plateR; v++ {
		if abs(v) < 9 {
			continue
		}
		side := 0
		if v > 0 {
			side = 1
		}
		for u := -plateR; u <= plateR; u++ {
			i := (v+plateR)*plateN + u + plateR
			if !p.ok[i] {
				continue
			}
			all[side]++
			r, g, b := float64(p.c[0][i]), float64(p.c[1][i]), float64(p.c[2][i])
			if s := r + g + b; s > 90 && b >= g && g >= r && b-r > .04*s && b-r < .14*s {
				n[side]++
			}
		}
	}
	return n[0] / max(1, all[0]), n[1] / max(1, all[1])
}

const (
	floorSeen   = .12 // пола меньше — его не видно совсем: камера рядом с персонажем или смотрит не вниз
	floorAround = .15 // на пяти снимках у ульев пола за спиной больше, чем впереди, на 18–63%, а если повернуть их кругом, меньше
)

// faceHive проверяет камеру после ресета и поправляет её, только когда по полу точно видно, что с ней не так. Окно пчелы посреди
// экрана не даёт отдалить камеру: тогда макрос отдаляет её ещё раз, а мышь держит сбоку. Если пол не за спиной, а впереди, значит,
// камера смотрит от улья: он поворачивает её кругом, а если это не помогло, возвращает как было. Так же он делает, если пола не видно
// совсем: когда камера смотрит от улья, сам улей подпирает её сзади, она стоит вплотную, и под персонажем виден один круг (1 января).
func (e *Engine) faceHive() error {
	var back, front float64
	look := func() error {
		for {
			if err := e.away(); err != nil {
				return err
			}
			p := e.groundNow(camPitch).plate()
			if !e.g.Focused() { // на снимке уже другое окно
				continue
			}
			if back, front = 1, 0; p != nil {
				back, front = p.floors()
			}
			return nil
		}
	}
	if err := look(); err != nil {
		return err
	}
	e.facing = fmt.Sprintf("Пол у улья: сзади %.0f%%, впереди %.0f%%", back*100, front*100)
	blind := func() bool { return back < floorSeen && front < floorSeen }
	if e.floorless && blind() {
		return nil
	}
	if blind() {
		e.note("Пола перед ульем не видно, отдаляю камеру ещё раз")
		e.keep("камера у улья.png")
		if err := e.cameraAt(.22); err != nil {
			return err
		}
		if err := look(); err != nil {
			return err
		}
		if !blind() {
			e.say("Камеру у улья что-то закрывало, поправил")
		}
	}
	unseen := blind()
	if !unseen && front-back < floorAround {
		return nil
	}
	e.keep("камера у улья.png")
	if err := e.about(); err != nil {
		return err
	}
	if unseen { // отдаляла и наклоняла её вплотную к улью, там наклон не измерить
		if err := e.cameraAt(.22); err != nil {
			return err
		}
	}
	if err := look(); err != nil {
		return err
	}
	e.facing += fmt.Sprintf(", кругом: сзади %.0f%%, впереди %.0f%%", back*100, front*100)
	if back-front >= floorAround {
		e.facing += ", повернул кругом"
		e.say("Камера смотрела от улья, повернул её обратно")
		return nil
	}
	e.floorless = unseen
	e.note("Камера у улья стоит непонятно, оставляю как было")
	return e.about()
}

// about поворачивает камеру кругом. Пока впереди другое окно, нажатия до игры не доходят, поэтому ждёт перед каждым.
func (e *Engine) about() error {
	for range 4 {
		if err := e.away(); err != nil {
			return err
		}
		if err := e.turn(1); err != nil {
			return err
		}
	}
	e.yaw = 0
	return e.sleep(400 * time.Millisecond)
}

package main

import (
	"fmt"
	"math"
	"time"
)

// Человек повернул камеру мышкой, пока макрос работает. Клавиши «вперёд» и «влево» считаются от камеры, поэтому дальше макрос шёл
// бы наискосок: на записи игрока из-за этого он два раза подряд не дошёл с Pepper до улья. Windows отличает настоящую мышь от
// движений макроса, поэтому известно, на сколько камеру сдвинули. Макрос ждёт, пока её отпустят, и сдвигает обратно.

const (
	handLeast = 6                      // точек мыши: случайный щелчок правой кнопкой камеру почти не двигает
	handQuiet = 300 * time.Millisecond // столько мышь не трогают: человек закончил
	warpSure  = .55
	warpMore  = .3
	handStep  = 40 // за одно движение: слишком резкое игра может принять не целиком
)

// swing — на сколько человек повёл мышь, пока зажата правая кнопка. held — держит ли он её сейчас.
type swing struct {
	dx, dy int
	held   bool
}

// takeSwing забирает у игры всё, что человек сдвинул с прошлого раза.
func (e *Engine) takeSwing() (busy bool) {
	g, ok := e.g.(interface{ Swung() swing })
	if !ok {
		return false
	}
	s := g.Swung()
	e.swung.dx, e.swung.dy, e.swung.held = e.swung.dx+s.dx, e.swung.dy+s.dy, s.held
	return s.held || s.dx != 0 || s.dy != 0
}

// forgetSwing: игра сама поставила камеру ровно, и прежние повороты больше не считаются.
func (e *Engine) forgetSwing() {
	e.takeSwing()
	e.swung = swing{held: e.swung.held}
}

// swayed: камеру повернул человек, и её надо вернуть.
func (e *Engine) swayed() bool {
	e.takeSwing()
	return !e.righting && !e.rising && !e.numb && abs(e.swung.dx)+abs(e.swung.dy) >= handLeast
}

// handed возвращает камеру на место, если её повернул человек.
func (e *Engine) handed() error {
	if !e.swayed() {
		return nil
	}
	e.righting = true
	defer func() { e.righting = false }()
	var before *plate // земля до того, как камеру повернули: по ней видно, туда ли она вернулась
	if e.yaw == 0 {
		before = e.pad
	}
	if e.vigil.last != nil && e.vigil.view == e.yaw {
		before = e.vigil.last.plate()
	}
	return e.stand("Камеру повернули мышкой, жду", "Вернул камеру на место, продолжаю", func() error {
		rest := e.vigil.rest // земля поворачивается вместе с камерой, и это не похоже на гибель
		e.vigil.rest = true
		defer func() { e.vigil.rest, e.vigil.last = rest, nil }()
		for from, quiet := e.g.Now(), e.g.Now(); e.g.Now().Sub(quiet) < handQuiet; {
			if e.g.Now().Sub(from) > awayMost {
				return errAskew
			}
			if err := e.sleep(50 * time.Millisecond); err != nil {
				return err
			}
			if e.takeSwing() || !e.g.Focused() {
				quiet = e.g.Now()
			}
		}
		if e.hands++; e.hands == 1 {
			e.mishap("errand", true, "Камеру повернули мышкой, вернул на место")
		}
		if err := e.swingBack(); err != nil {
			return err
		}
		return e.upright(before)
	})
}

// upright сверяет камеру с землёй до поворота. С ускорением мыши в Windows игра поворачивает камеру не настолько, насколько сдвинули
// мышь, и обратный путь выходит другим: камера вставала на 45° и больше мимо, и персонаж уходил от улья или с поля (1 января).
func (e *Engine) upright(before *plate) error {
	now := e.groundNow(camPitch).plate()
	if before == nil || now == nil {
		return nil
	}
	// Персонаж тот же самый и стоит там же, поэтому верить можно и меньшему сходству, чем после гибели, лишь бы без поворота было намного хуже.
	was := before.seek(now, spotXY{}, padReach).like
	best, turn := was+warpMore, 0
	for n := 1; n < 8; n++ {
		if f := before.seek(now.spun(-n), spotXY{}, padReach); f.place() && f.like > max(best, warpSure) {
			best, turn = f.like, n
		}
	}
	if turn == 0 {
		return nil
	}
	e.say("Камера вернулась не туда, поправляю по земле")
	e.mishap("errand", true, fmt.Sprintf("После мышки камера встала мимо на %d°, сходство %.0f%% и %.0f%%. Поправил", 45*around8(turn), was*100, best*100))
	yaw := e.yaw
	err := e.spin(-around8(turn))
	e.yaw = yaw // макрос и считал, что она стоит как надо
	return err
}

func (e *Engine) swingBack() error {
	dx := e.swung.dx
	e.swung = swing{}
	if dx != 0 {
		e.swings++
		e.faced = false
		e.g.CenterMouse()
		if err := e.press(MouseR, true); err != nil {
			return err
		}
		defer e.press(MouseR, false)
		for left := -dx; left != 0; {
			d := int(math.Copysign(float64(min(abs(left), handStep)), float64(left)))
			e.g.MoveMouse(d, 0)
			left -= d
			if err := e.sleep(12 * time.Millisecond); err != nil {
				return err
			}
		}
		e.press(MouseR, false)
		// Поворот клавишей игра округляет до 45°, и шаг туда и обратно убирает то, что мышь вернула неточно.
		if err := e.sleep(100 * time.Millisecond); err != nil {
			return err
		}
		if err := e.spin(1); err != nil {
			return err
		}
		if err := e.spin(-1); err != nil {
			return err
		}
	}
	if err := e.camera(); err != nil { // наклон и отдаление
		return err
	}
	// Если Windows вдруг показывает движения самого макроса как чужие, он возвращал бы камеру без конца.
	if e.takeSwing(); abs(e.swung.dy) > 500 {
		e.numb, e.swung = true, swing{}
		e.note("Свои движения мыши не отличаю от чужих, за камерой не слежу")
	}
	return nil
}

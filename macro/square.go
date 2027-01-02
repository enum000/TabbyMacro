package main

import (
	"fmt"
	"time"
)

// Поворот камеры клавишей игра иногда пропускает. На поле макрос это проверял, а на дорогах нет, и хватало одного пропавшего поворота:
// дорога уходила на 45° в сторону, персонаж не доходил до ульев, и рюкзак пропадал. По земле под ногами видно, докуда камера повернулась.

const (
	squareReach = 4 // персонаж при повороте стоит, дальше искать незачем
	squareTries = 2
)

// standing — земля перед поворотом. В полёте и на ходу сверять нечего.
func (e *Engine) standing() *plate {
	if e.aloft || e.walking() {
		return nil
	}
	return e.groundNow(camPitch).plate()
}

// squared сверяет, что камера повернулась на want шагов вправо, и дожимает пропавшие. На медленном компьютере картинка запаздывает за
// камерой, поэтому сначала ждёт. Когда по земле непонятно, верит клавишам.
func (e *Engine) squared(before *plate, want int) error {
	side, steps := 1, abs(want)
	if want < 0 {
		side = -1
	}
	if before == nil || steps == 0 || steps > 7 {
		return nil
	}
	for range squareTries {
		short, like, full := 0, 0., 0.
		for end := e.g.Now().Add(turnLate); ; {
			now := e.groundNow(camPitch).plate()
			if now == nil {
				return nil
			}
			full, short = before.seek(now.spun(-want), spotXY{}, squareReach).like, 0
			if full >= warpSure {
				return nil
			}
			like = max(warpSure, full+warpMore)
			for n := range steps {
				if f := before.seek(now.spun(-side*n), spotXY{}, squareReach); f.place() && f.like > like {
					like, short = f.like, steps-n
				}
			}
			if short == 0 {
				return nil
			}
			if e.g.Now().After(end) {
				break
			}
			if err := e.sleep(150 * time.Millisecond); err != nil {
				return err
			}
		}
		e.note(fmt.Sprintf("Камера не довернулась на %d°, дожимаю", 45*short))
		if e.skipped++; e.skipped == 1 {
			e.mishap("errand", true, fmt.Sprintf("Игра пропустила поворот камеры на %d° из %d°, сходство %.0f%% и %.0f%%. Довернул", 45*short, 45*steps, full*100, like*100))
		}
		yaw := e.yaw
		err := e.spin(side * short * e.turnSign())
		if e.yaw = yaw; err != nil { // макрос и считал, что она стоит как надо
			return err
		}
	}
	return nil
}

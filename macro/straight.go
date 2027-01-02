package main

import (
	"fmt"
	"image"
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
			if floorish(r, g, b) {
				n[side]++
			}
		}
	}
	return n[0] / max(1, all[0]), n[1] / max(1, all[1])
}

// floorish: точка голубая, как пол перед ульями, на свету и в тени.
func floorish(r, g, b float64) bool {
	s := r + g + b
	return s > 90 && b >= g && g >= r && b-r > .04*s && b-r < .14*s
}

const (
	floorSeen   = .12 // пола меньше — его не видно совсем: камера рядом с персонажем или смотрит не вниз
	floorAround = .15 // на пяти снимках у ульев пола за спиной больше, чем впереди, на 18–63%, а если повернуть их кругом, меньше
)

// vistaBox — середина экрана без меню слева и без строк игры сверху и снизу.
func vistaBox(size image.Point) image.Rectangle {
	return image.Rect(size.X/5, size.Y*12/100, size.X*4/5, size.Y*9/10)
}

const (
	vistaFloor = .25 // на снимках игроков пола впереди 36–62%, когда камера смотрит от улья, и 11%, когда на улей
	vistaMore  = .15 // и на сколько его больше, чем с другой стороны
)

// vista смотрит на весь экран, а не только на землю рядом: украшенная площадка улья закрывает её целиком, и тогда пола вокруг
// персонажа 1–4%, как ни повернись (1 января). Улей высокий, и за ним пола не видно: если голубое вверху экрана, камера смотрит от
// улья, если внизу, на улей. Ответ: 1 на улей, -1 от улья, 0 непонятно.
func vista(img *image.RGBA) (way int, up, low float64) {
	var n, all [2]float64
	r := img.Rect
	for y := r.Min.Y; y < r.Max.Y; y += 3 {
		at, side := float64(y-r.Min.Y)/float64(r.Dy()), 0
		if at > .62 {
			side = 1
		} else if at > .36 {
			continue
		}
		for x := r.Min.X; x < r.Max.X; x += 3 {
			i := img.PixOffset(x, y)
			all[side]++
			n[side] += float64(btoi(floorish(float64(img.Pix[i]), float64(img.Pix[i+1]), float64(img.Pix[i+2]))))
		}
	}
	up, low = n[0]/max(1, all[0]), n[1]/max(1, all[1])
	switch {
	case up >= vistaFloor && up-low >= vistaMore:
		way = -1
	case low >= vistaFloor && low-up >= vistaMore:
		way = 1
	}
	return
}

// faceHive проверяет камеру после ресета и поправляет её, только когда по полу точно видно, что с ней не так. Окно пчелы посреди
// экрана не даёт отдалить камеру: тогда макрос отдаляет её ещё раз, а мышь держит сбоку. Если пол не за спиной, а впереди, значит,
// камера смотрит от улья: он поворачивает её кругом, а если это не помогло, возвращает как было. Так же он делает, если пола не видно
// совсем: когда камера смотрит от улья, сам улей подпирает её сзади, она стоит вплотную, и под персонажем виден один круг (1 января).
// Сначала верит всему экрану, и только если по нему непонятно, земле вокруг персонажа.
func (e *Engine) faceHive() error {
	var back, front, up, low, side float64
	var way int
	e.faced = false
	defer func() { e.faced = way > 0 || way == 0 && back < 1 && back-front >= floorAround }()
	look := func() error {
		for {
			if err := e.away(); err != nil {
				return err
			}
			p := e.groundNow(camPitch).plate()
			way, up, low = 0, 0, 0
			if size, ok := e.g.Window(); ok {
				if img, err := e.g.Capture(vistaBox(size)); err == nil {
					way, up, low = vista(img)
				}
			}
			if !e.g.Focused() { // на снимке уже другое окно
				continue
			}
			if back, front, side = 1, 0, 0; p != nil {
				back, front = p.floors()
				left, right := p.spun(2).floors() // справа стало впереди, а слева сзади
				side = right - left
			}
			return nil
		}
	}
	if err := look(); err != nil {
		return err
	}
	// Сбоку пола бывает больше и при верной камере, поэтому поворачивать по этому числу нельзя. Оно только для записи о сбое: по нему видно,
	// появляется ли персонаж к улью боком.
	e.facing = fmt.Sprintf("Пол у улья: сзади %.0f%%, впереди %.0f%%, вбок %.0f%%, экран %.0f%% и %.0f%%", back*100, front*100, side*100, low*100, up*100)
	blind := func() bool { return way == 0 && back < floorSeen && front < floorSeen }
	if way > 0 || e.floorless && blind() {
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
	if way > 0 || way == 0 && !unseen && front-back < floorAround {
		return nil
	}
	e.keep("камера у улья.png")
	wide := way < 0
	if err := e.about(); err != nil {
		return err
	}
	if unseen || wide { // отдаляла и наклоняла её вплотную к улью, там наклон не измерить
		if err := e.cameraAt(.22); err != nil {
			return err
		}
	}
	if err := look(); err != nil {
		return err
	}
	e.facing += fmt.Sprintf(", кругом: сзади %.0f%%, впереди %.0f%%, экран %.0f%% и %.0f%%", back*100, front*100, low*100, up*100)
	// Весь экран показывал пол впереди, а после поворота больше не показывает: этого довольно, улей мог закрыть остальное.
	if way > 0 || way == 0 && (wide || back-front >= floorAround) {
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
		if err := e.spin(1); err != nil {
			return err
		}
	}
	e.yaw = 0
	return e.sleep(400 * time.Millisecond)
}

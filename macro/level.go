package main

import (
	"fmt"
	"image"
	"math"
	"slices"
	"time"
)

// Наклон камеры по отвесным рёбрам: углы ульев, стен и столбов на снимке сходятся в одной точке, ровно под камерой.
// Где эта точка, такой и наклон. Знать место и помнить снимки для этого не нужно.

const (
	plumbHigh  = 720  // до такой высоты уменьшается снимок
	plumbLong  = 42   // короче ребро не годится
	plumbSide  = .07  // прямо под серединой рёбра стоят ровно при любом наклоне, такие не годятся: доля ширины
	plumbSoft  = .7   // на сколько градусов рёбра расходятся между собой
	plumbLeast = 18.  // наклон меньше этого не узнать
	plumbSure  = 150. // сколько точек рёбер должно сойтись
)

// edge — прямое ребро на снимке.
type edge struct {
	x, y   float64 // середина
	dx, dy float64 // куда идёт, длина 1
	long   float64
}

// plumb возвращает наклон камеры в градусах. ok — рёбер хватило, чтобы ему верить.
func plumb(img *image.RGBA) (pitch float64, ok bool) {
	k := max(1, int(float64(img.Rect.Dy())/plumbHigh+.5))
	w, h := img.Rect.Dx()/k, img.Rect.Dy()/k
	if w < 200 || h < 200 {
		return 0, false
	}
	f := float64(h) / 2 / math.Tan(35*math.Pi/180)
	type vote struct{ at, long, x float64 }
	var list []vote
	// у окошек игры рёбра на экране стоят ровно, их отсекает последняя проверка
	for _, s := range edges(grayed(img, k), w, h, plumbLong*float64(h)/720) {
		off := float64(w)/2 - s.x
		if math.Abs(off) < plumbSide*float64(w) || math.Abs(s.dy) < math.Abs(s.dx) || math.Abs(s.dx) < .012 {
			continue
		}
		at := 90 - math.Atan((s.y+off*s.dy/s.dx-float64(h)/2)/f)*180/math.Pi
		if at > plumbLeast && at < 79 { // почти горизонт
			list = append(list, vote{at, s.long * 720 / float64(h), s.x})
		}
	}
	best, second := 0.0, 0.0
	score := func(p float64) (sum float64) {
		for _, v := range list {
			d := (v.at - p) / plumbSoft
			sum += v.long * math.Exp(-d*d)
		}
		return
	}
	for _, v := range list {
		if s := score(v.at); s > best {
			best, pitch = s, v.at
		}
	}
	// одно длинное ребро может оказаться чем угодно: нужны хотя бы два в разных местах
	sum, all, left, right := 0.0, 0.0, math.Inf(1), math.Inf(-1)
	for _, v := range list {
		if math.Abs(v.at-pitch) < 1.5*plumbSoft {
			sum, all, left, right = sum+v.at*v.long, all+v.long, min(left, v.x), max(right, v.x)
		} else if math.Abs(v.at-pitch) > 3*plumbSoft {
			second = max(second, score(v.at))
		}
	}
	if all == 0 {
		return 0, false
	}
	return sum / all, best > plumbSure && best > second*1.5 && right-left > .04*float64(w)
}

// grayed делает из снимка серую картинку в k раз меньше.
func grayed(img *image.RGBA, k int) []float32 {
	w, h := img.Rect.Dx()/k, img.Rect.Dy()/k
	out := make([]float32, w*h)
	for y := range h {
		for x := range w {
			s := 0
			for j := range k {
				p := img.Pix[(y*k+j)*img.Stride+x*k*4:]
				for i := range k {
					s += 3*int(p[i*4]) + 6*int(p[i*4+1]) + int(p[i*4+2])
				}
			}
			out[y*w+x] = float32(s) / float32(10*k*k)
		}
	}
	return out
}

// edges находит прямые рёбра не короче long: собирает соседние точки, где яркость меняется в одну сторону,
// и смотрит, вытянулись ли они в линию.
func edges(gray []float32, w, h int, long float64) (out []edge) {
	const (
		steep = 3.0         // слабее перепад не считается
		apart = math.Pi / 8 // насколько соседние точки могут расходиться
	)
	gray = soften(gray, w, h)
	power, turn := make([]float32, w*h), make([]float32, w*h)
	var order [64][]int32
	for y := range h - 1 {
		for x := range w - 1 {
			at := y*w + x
			a, b := gray[at+w+1]-gray[at], gray[at+1]-gray[at+w]
			gx, gy := float64(a+b)/2, float64(a-b)/2
			if m := math.Hypot(gx, gy); m > steep {
				power[at], turn[at] = float32(m), float32(math.Atan2(gy, gx))
				i := min(63, int(m/3))
				order[i] = append(order[i], int32(at))
			}
		}
	}
	var group []int32
	for _, list := range slices.Backward(order[:]) {
		for _, from := range list {
			if power[from] <= 0 {
				continue
			}
			// соседние рёбра иногда слипаются, тогда точки собираются заново и строже
			for near := apart; near > .05; near /= 2 {
				group = grow(group[:0], from, power, turn, w, h, near)
				if float64(len(group)) < long {
					break
				}
				if e := straight(group, power, w); e.long >= long {
					out = append(out, e)
					break
				} else if near/2 > .05 {
					for _, at := range group {
						power[at] = -power[at]
					}
				}
			}
		}
	}
	return out
}

// soften чуть размывает: у резкой лесенки направления соседних точек скачут.
func soften(gray []float32, w, h int) []float32 {
	out, row := make([]float32, w*h), make([]float32, w*h)
	copy(row, gray)
	for at := 1; at < w*h-1; at++ {
		row[at] = (gray[at-1] + 2*gray[at] + gray[at+1]) / 4
	}
	copy(out, row)
	for at := w; at < w*(h-1); at++ {
		out[at] = (row[at-w] + 2*row[at] + row[at+w]) / 4
	}
	return out
}

// grow собирает вокруг точки соседние, где яркость меняется в ту же сторону. Взятые точки помечены минусом.
func grow(group []int32, from int32, power, turn []float32, w, h int, near float64) []int32 {
	t := float64(turn[from])
	sy, sx := math.Sincos(t)
	group = append(group, from)
	power[from] = -power[from]
	for i := 0; i < len(group); i++ {
		x, y := int(group[i])%w, int(group[i])/w
		for v := max(0, y-1); v <= min(h-1, y+1); v++ {
			for u := max(0, x-1); u <= min(w-1, x+1); u++ {
				at := int32(v*w + u)
				if power[at] <= 0 {
					continue
				}
				d := math.Abs(float64(turn[at]) - t)
				if min(d, 2*math.Pi-d) > near {
					continue
				}
				b, a := math.Sincos(float64(turn[at]))
				sx, sy = sx+a, sy+b
				t = math.Atan2(sy, sx)
				group = append(group, at)
				power[at] = -power[at]
			}
		}
	}
	return group
}

// straight — ребро из собранных точек. Длина 0, если они не вытянулись в линию.
func straight(group []int32, power []float32, w int) edge {
	var m, mx, my, xx, yy, xy float64
	for _, at := range group {
		v, x, y := math.Abs(float64(power[at])), float64(int(at)%w), float64(int(at)/w)
		m, mx, my, xx, yy, xy = m+v, mx+v*x, my+v*y, xx+v*x*x, yy+v*y*y, xy+v*x*y
	}
	mx, my = mx/m, my/m
	xx, yy, xy = xx/m-mx*mx, yy/m-my*my, xy/m-mx*my
	big := (xx + yy + math.Hypot(xx-yy, 2*xy)) / 2
	long, wide := math.Sqrt(12*big), math.Sqrt(12*max(0, xx+yy-big))
	if wide > max(5, long*.03) {
		return edge{}
	}
	dy, dx := math.Sincos(math.Atan2(2*xy, xx-yy) / 2)
	return edge{mx + .5, my + .5, dx, dy, long}
}

// --- обычный наклон ---

// Камера наклоняется мышью, а сколько градусов в одной точке, зависит от чувствительности мыши в настройках Roblox.
// Все размеры и снимки дорог сняты при camPitch, поэтому макрос смотрит, какой наклон получился, и поправляет его.

const (
	camStop   = 80.0       // выше камера не поднимается
	mousePer  = 23.7 / 200 // градусов в точке мыши при той чувствительности, на которой записаны дороги
	levelNear = 1.5        // такая разница ничего не портит
	levelTry  = 3          // сколько раз мерить, если рёбер не видно
)

type mouseLook struct {
	per   float64 // градусов в точке, 0 — ещё не измерил
	tries int
	calm  bool // только что ресетнулся: есть время искать наклон, даже если рёбер сразу не видно
}

func (m mouseLook) points(deg float64) int {
	per := m.per
	if per == 0 {
		per = mousePer
	}
	return int(deg/per + .5)
}

// tug ведёт мышь вниз на dy точек, step за раз. Правая кнопка уже зажата.
func (e *Engine) tug(dy, step int) error {
	for dy != 0 {
		d := max(-step, min(step, dy))
		e.g.MoveMouse(0, d)
		if err := e.sleep(12 * time.Millisecond); err != nil {
			return err
		}
		dy -= d
	}
	return nil
}

// tip зажимает правую кнопку, поднимает камеру до упора и опускает на back точек. Без full — только сдвигает на back.
func (e *Engine) tip(back int, full bool) error {
	if err := e.press(MouseR, true); err != nil {
		return err
	}
	defer e.press(MouseR, false)
	if full {
		if err := e.tug(1600, 40); err != nil {
			return err
		}
	}
	if err := e.tug(-back, 10); err != nil {
		return err
	}
	e.press(MouseR, false)
	return e.sleep(300 * time.Millisecond)
}

// incline ставит обычный наклон.
func (e *Engine) incline() error {
	back := e.mouse.points(camStop - camPitch)
	if err := e.tip(back, true); err != nil {
		return err
	}
	p, ok := e.pitchNow()
	if ok && math.Abs(p-camPitch) < levelNear {
		if e.mouse.per == 0 {
			e.mouse.per = (camStop - p) / float64(back)
		}
		return nil
	}
	if e.mouse.per != 0 && !ok { // рёбер не видно, но сколько вести мышь, уже известно
		return nil
	}
	if e.mouse.tries >= levelTry {
		return nil
	}
	look := []int{back}
	if e.mouse.calm {
		e.mouse.tries++
		look = append(look, 70, 30)
	} else if !ok {
		return nil
	}
	for _, n := range look { // при большой чувствительности и 70 точек уводят камеру далеко вниз
		if n != back {
			if err := e.tip(n, true); err != nil {
				return err
			}
			p, ok = e.pitchNow()
		}
		if !ok || p > camStop-2 {
			continue
		}
		per := (camStop - p) / float64(n)
		if per < mousePer/8 || per > mousePer*12 {
			continue
		}
		if err := e.tip(int((camStop-camPitch)/per+.5)-n, false); err != nil {
			return err
		}
		if q, sure := e.pitchNow(); sure && math.Abs(q-camPitch) < levelNear { // получилось: дальше сразу так
			e.mouse.per = per
			text := fmt.Sprintf("Мышь в игре другой чувствительности: камера стояла на %.0f°, поставил %.0f°", camStop-float64(back)*per, q)
			e.note(text)
			e.mishap("errand", true, text)
			return nil
		}
	}
	return e.tip(back, true)
}

// pitchNow — под каким углом камера смотрит сейчас.
func (e *Engine) pitchNow() (float64, bool) {
	size, ok := e.g.Window()
	if !ok {
		return 0, false
	}
	img, err := e.g.Capture(image.Rectangle{Max: size})
	if err != nil {
		return 0, false
	}
	return plumb(img)
}

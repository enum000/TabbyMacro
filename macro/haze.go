package main

import "math"

// haze — цветная пелена поверх всего экрана. Пока идёт Honeystorm, игра становится оранжевой: от каждого цвета остаётся доля
// g, а остальное занимает цвет пелены. На кадрах из игры доля была от 0,38 до 0,7, пелена почти одного цвета.
// Обычное сравнение отпечатков такого не прощает: там свет меняется одинаково для всех цветов.
type haze struct {
	g float32
	o [3]float32 // сколько добавила пелена
}

const (
	hazeLeast = .25 // если осталось меньше, цвета под пеленой уже не разобрать
	hazeMost  = .92 // а такая тонкая и так не мешает
	hazeStep  = 2   // через сколько студов искать место
	hazeKeep  = 60  // столько процентов земли должно сойтись, остальное могли закрыть пчёлы
	hazeNear  = 24  // настолько точка может отличаться по трём цветам вместе
	hazeHope  = .5  // если ни на одном месте не сошлась и половина точек, это не пелена
)

// off снимает пелену с отпечатка.
func (h haze) off(p *plate) *plate {
	out := &plate{ok: p.ok, many: p.many}
	for k := range 3 {
		var to [256]uint8
		for v := range to {
			to[v] = uint8(max(0, min(255, (float32(v)-h.o[k])/h.g+.5)))
		}
		for i, v := range p.c[k] {
			out.c[k][i] = to[v]
		}
	}
	return out
}

// tint — цвет самой пелены.
func (h haze) tint() (c [3]float32) {
	for k := range c {
		c[k] = h.o[k] / (1 - h.g)
	}
	return
}

// real: такая пелена бывает. Под настоящей картинка бледнеет к одному цвету, а у чужой земли он выходит за пределы возможного.
func (h haze) real() bool {
	if h.g < hazeLeast || h.g > hazeMost {
		return false
	}
	low, high := float32(255), float32(0)
	for _, v := range h.tint() {
		if v < -10 || v > 265 {
			return false
		}
		low, high = min(low, v), max(high, v)
	}
	return high-low > 30 // серая пелена — это просто другой свет, его понимает lit
}

// near: та же самая пелена, может быть, чуть гуще или тоньше.
func (h haze) near(q haze) bool {
	if h.g == 0 || q.g == 0 {
		return false
	}
	a, b := h.tint(), q.tint()
	return math.Abs(float64(h.g-q.g)) < .2 && abs32(a[0]-b[0])+abs32(a[1]-b[1])+abs32(a[2]-b[2]) < 120
}

// through узнаёт землю a сквозь пелену. Раз искать себя незачем, хватает и одного такого взгляда. А поправлять по нему место
// можно, только если пелена та же, что и на прошлом: к чужой земле подходящая подбирается каждый раз другая.
func (t *tracker) through(a, p *plate, near spotXY) (f fit, sure bool) {
	f, h := a.through(p, near, markReach)
	if !f.ok() {
		return fit{}, false
	}
	sure = t.veil.near(h) && f.place()
	t.veil, t.e.veil, t.strange, t.weak = h, h, 0, 0
	return f, sure
}

func abs32(v float32) float32 { return float32(math.Abs(float64(v))) }

// through узнаёт на отпечатке b землю a сквозь пелену. Место ищет там же, где seek.
func (a *plate) through(b *plate, near spotXY, reach int) (fit, haze) {
	if a == nil || b == nil {
		return fit{}, haze{}
	}
	cx, cy := int(math.Round(near.x)), int(math.Round(near.y))
	var h haze
	best, bx, by := 0.0, 0, 0
	for y := -reach; y <= reach; y += hazeStep {
		for x := -reach; x <= reach; x += hazeStep {
			if q, v := a.veil(b, cx+x, cy+y, 3); v > best && q.real() {
				h, best, bx, by = q, v, cx+x, cy+y
			}
		}
	}
	if best < hazeHope {
		return fit{}, haze{}
	}
	mx, my := bx, by
	for y := my - 1; y <= my+1; y++ {
		for x := mx - 1; x <= mx+1; x++ {
			if q, v := a.veil(b, x, y, 1); (v > best || x == mx && y == my) && q.real() {
				h, best = q, v
			}
		}
	}
	return a.seek(h.off(b), near, reach), h
}

// veil подбирает пелену, если персонаж на b стоит в (dx, dy) от того, где он стоял на a, и отвечает, какая доля земли под ней сошлась.
func (a *plate) veil(b *plate, dx, dy, every int) (h haze, share float64) {
	var pa, pb [plateN * plateN][3]float32
	n := 0
	for y := max(0, dy); y < plateN+min(0, dy); y += every {
		from, to := max(0, dx), plateN+min(0, dx)
		i, j := y*plateN+from, (y-dy)*plateN+from-dx
		for ; from < to; from, i, j = from+every, i+every, j+every {
			if a.ok[i] && b.ok[j] {
				pa[n] = [3]float32{float32(a.c[0][i]), float32(a.c[1][i]), float32(a.c[2][i])}
				pb[n] = [3]float32{float32(b.c[0][j]), float32(b.c[1][j]), float32(b.c[2][j])}
				n++
			}
		}
	}
	if n*every*every < plateOver {
		return
	}
	var off [plateN * plateN]float32
	limit := float32(math.MaxFloat32)
	for round := 0; ; round++ {
		var su, sv [3]float32
		var suu, suv, c float32
		for q := range n {
			if off[q] > limit {
				continue
			}
			c++
			for k := range 3 {
				u, v := pa[q][k], pb[q][k]
				su[k] += u
				sv[k] += v
				suu += u * u
				suv += u * v
			}
		}
		for k := range 3 {
			suu -= su[k] * su[k] / c
			suv -= su[k] * sv[k] / c
		}
		if suu < c*3*64 { // ровный пол: доли по нему не узнать
			return haze{}, 0
		}
		h.g = max(hazeLeast/2, min(1, suv/suu))
		for k := range 3 {
			h.o[k] = (sv[k] - h.g*su[k]) / c
		}
		sum, good := float32(0), 0
		for q := range n {
			off[q] = 0
			for k := range 3 {
				off[q] += abs32(pb[q][k] - h.g*pa[q][k] - h.o[k])
			}
			sum += off[q]
			if off[q] < hazeNear {
				good++
			}
		}
		if round == plateRounds {
			return h, float64(good) / float64(n)
		}
		limit = openest(off[:n], sum)
	}
}

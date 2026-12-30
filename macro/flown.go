package main

import "math"

// Полёт из пушки. По нажатиям видно, когда выстрел, когда открыт и закрыт планер и куда рулит человек, а остальное — числа.
// Они подобраны по восьми настоящим полётам, места посадок измерены на кадрах игры: сходится до 12 студов.
const (
	shotX, shotY, shotUp = -148.4, -263.8, 297.6 // скорость сразу после выстрела, студов в секунду
	seatX, seatY, seatUp = 32.0, -22.5, 26.5     // откуда вылетает
	shotWait             = .031                  // секунд от E до выстрела
	shotDown             = 196.2                 // тяжесть Roblox
	glideFast            = 72.4                  // скорость планера: без клавиш летит, куда летел
	glideTurn            = 9.34                  // как быстро слушается клавиш, 1/с
	glideCoast           = 5.33                  // как быстро приходит к своей скорости без клавиш, 1/с
	glideSink            = 4.69                  // как быстро опускается
	glideDrop            = 7.33                  // как быстро падающий после планера слушается клавиш, 1/с
	flightStep           = 5                     // мс
)

type airborne struct {
	at spotXY
	ms float64
}

// flown — путь по воздуху от выстрела до земли на карте игры. nil — в дороге нет выстрела.
// Высоту полей программа не знает, поэтому если планер не закрыли, полёт кончается вместе с дорогой.
func flown(r *Route, base float64, land plot) (path []airborne) {
	if r.Hive != 0 || r.Back {
		return nil
	}
	const (
		waits = iota
		shot
		glides
		falls
	)
	held := map[Key]bool{}
	at, up := spotXY{seatX, seatY}, seatUp
	var v spotXY
	vUp, yaw, taps, state, fired := 0.0, 0, 0, waits, -1.0
	n := 0
	for ms := 0.0; ms <= float64(r.Ms); ms += flightStep {
		for ; n < len(r.Events) && float64(r.Events[n].Ms) <= ms; n++ {
			switch ev := r.Events[n]; {
			case isWalk(ev.Key):
				held[ev.Key] = ev.Down
			case ev.Key == KeyLeft && ev.Down:
				yaw--
			case ev.Key == KeyRight && ev.Down:
				yaw++
			case ev.Key == KeyE && ev.Down && fired < 0:
				fired = ms
			case ev.Key == KeySpace && ev.Down && (state == shot || state == glides):
				if taps++; taps == 2 {
					state = glides
				} else if taps > 2 {
					state = falls
				}
			}
		}
		if fired < 0 {
			continue
		}
		if state == waits {
			if ms-fired < shotWait*1000 {
				continue
			}
			state, v, vUp = shot, spotXY{shotX, shotY}, shotUp
		}
		var keys []Key
		for k, on := range held {
			if on {
				keys = append(keys, k)
			}
		}
		x, y := way(keys)
		x, y = spin(x, y, yaw)
		to, steered := spotXY{x, y}, x != 0 || y != 0
		const dt = flightStep / 1000.
		switch state {
		case shot:
			vUp -= shotDown * dt
		case glides:
			turn := glideTurn
			if !steered {
				turn = glideCoast
				if fast := math.Hypot(v.x, v.y); fast > 0 {
					to = v.times(1 / fast)
				}
			}
			v = v.to(to.times(glideFast), 1-math.Exp(-turn*dt))
			vUp += (-glideSink - vUp) * (1 - math.Exp(-glideTurn*dt))
		case falls:
			v = v.to(to.times(paceAt(r.Haste, ms, base)), 1-math.Exp(-glideDrop*dt))
			vUp -= shotDown * dt
		}
		was := at
		at, up = at.add(v.times(dt)), up+vUp*dt
		if mid := land.mid(); state == shot && vUp < 0 && land.has(at) && at.far(mid) > was.far(mid) {
			// Пушка сама добросила до поля, без глайдера, как на Mountain Top. На какой оно высоте, карта не знает,
			// поэтому приземлился там, где пролетал ближе всего к середине.
			state, v, up, vUp = falls, spotXY{}, 0, 0
		}
		if up < 0 {
			// Дальше персонаж идёт по земле, как обычно.
			if state = falls; vUp < 0 {
				up, vUp = 0, 0
			}
		}
		if len(path) == 0 || ms-path[len(path)-1].ms >= 100 {
			path = append(path, airborne{at, ms})
		}
	}
	if len(path) > 0 {
		path = append(path, airborne{at, float64(r.Ms)})
	}
	return path
}

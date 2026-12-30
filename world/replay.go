package world

import "math"

// Стройка путей и проверок говорит клавишами: что зажато и сколько миллисекунд.

type Event struct {
	Ms   int    `json:"ms"`
	Key  string `json:"key"`
	Down bool   `json:"down"`
}

const tick = 5 // мс

// Run проигрывает клавиши со скоростью speed студов в секунду. see, если есть, видит каждый шаг.
func (b *Body) Run(events []Event, ms int, speed func(ms int) float64, see func(ms int, b *Body)) {
	down, next := map[string]bool{}, 0
	for t := 0; t < ms; t += tick {
		for next < len(events) && events[next].Ms <= t {
			ev := events[next]
			next++
			if ev.Down && !down[ev.Key] {
				switch ev.Key {
				case "space":
					b.Leap()
				case "e":
					b.Fire()
				case ",":
					b.Yaw--
				case ".":
					b.Yaw++
				}
			}
			down[ev.Key] = ev.Down
		}
		if down["space"] && !b.Air && !b.Flying() { // зажатый пробел прыгает снова
			b.Leap()
		}
		dr, da := 0.0, 0.0
		for k, d := range map[string][2]float64{"d": {1, 0}, "a": {-1, 0}, "w": {0, 1}, "s": {0, -1}} {
			if down[k] {
				dr, da = dr+d[0], da+d[1]
			}
		}
		if n := math.Hypot(dr, da); n > 0 {
			v := speed(t) * tick / 1000 / n
			sin, cos := math.Sincos(float64(b.Yaw) * math.Pi / 4)
			dr, da = (dr*cos+da*sin)*v, (da*cos-dr*sin)*v
		}
		b.Walk(dr, da, tick/1000.0)
		if see != nil {
			see(t+tick, b)
		}
	}
}

func Steady(v float64) func(int) float64 { return func(int) float64 { return v } }

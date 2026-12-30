//go:build kit

package main

import (
	"image/color"
	"math"
	"testing"
	"time"
)

// Цветы на поле посажены ровно, через четыре студа, и на ходу земля вокруг всё время похожа на прежнюю. Макрос принимал это
// за стояние, а когда поле кончалось, думал, что персонаж погиб и появился у улья. А если он и правда стоит, а экран то
// краснеет, то нет, это должно быть видно.
func TestFlowersAreNotDeath(t *testing.T) {
	for i := range 40 {
		seed, walks := i/2, i%2 > 0
		s := newSim()
		s.x, s.z = 5000, 5000
		s.tint = func(x, z float64) (color.RGBA, bool) {
			cx, cz := math.Floor(x/4), math.Floor(z/4)
			c := color.RGBA{60, 120, 50, 255}
			if math.Hypot(x-4*cx-2, z-4*cz-2) < 1.4 {
				c = []color.RGBA{{230, 230, 235, 255}, {60, 110, 230, 255}, {240, 210, 60, 255}}[int(2.99*dice(int(cx), int(cz), seed, 1))]
			}
			if !walks && s.now.UnixMilli()/400%2 == 0 { // бьют
				c = color.RGBA{uint8(min(255, int(c.R)+45)), uint8(int(c.G) * 7 / 10), uint8(int(c.B) * 7 / 10), 255}
			}
			return c, true
		}
		e := newEngine(s, Store{t.TempDir()})
		e.speed, e.vigil.on = 28+float64(seed%7), true
		if walks {
			e.press(KeyW, true)
		}
		most, from := time.Duration(0), s.now
		for s.now.Sub(from).Seconds() < 4 {
			s.Sleep(time.Duration(120+10*(seed%9)) * time.Millisecond)
			e.groundNow(camPitch)
			most = max(most, e.vigil.stood)
		}
		if walks == (most >= deadStood) {
			t.Errorf("%d, идёт %v: насчитал, что стоит %v", seed, walks, most)
		}
	}
}

package main

import (
	"image"
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"testing"
	"time"
)

// Замолчал макрос, значит, и линии нет. На дороге её нет никогда.
func TestTrailStale(t *testing.T) {
	var tr trail
	now := time.Now()
	field := trailField{pitch: camPitch, id: t, goal: spotXY{0, 20}, r: 2}
	if !tr.view(now).empty() {
		t.Error("линия до фарма")
	}
	tr.farm(trailStepAt{now, 0, 0, 0, 20}, field)
	if tr.view(now.Add(40 * time.Millisecond)).empty() {
		t.Error("линии нет")
	}
	if !tr.view(now.Add(time.Second)).empty() {
		t.Error("макрос стоит на паузе, а линия осталась")
	}
	tr.farm(trailStepAt{now, 0, 0, 0, 20}, trailField{pitch: camPitch})
	if !tr.view(now.Add(10 * time.Millisecond)).empty() {
		t.Error("токена нет, а линия есть")
	}
	tr.farm(trailStepAt{now, 0, 0, 0, 20}, field)
	tr.stop()
	if !tr.view(now).empty() {
		t.Error("линия после остановки")
	}
	tr.start(&Route{Hive: 1, Ms: 5000, Events: []Event{{0, KeyW, true}, {5000, KeyW, false}}}, 20, nil)
	tr.move(now, 100, 1)
	if !tr.view(now.Add(40 * time.Millisecond)).empty() {
		t.Error("линия на дороге")
	}
}

// Пока макрос куда-то идёт, поверх игры пусто: к полю, к спринклеру и домой.
func TestTrailOnlyField(t *testing.T) {
	if os.Getenv("BSS_WORLD") == "" {
		t.Skip("нужна карта, см. world/README.md")
	}
	w := bssWorld(t)
	for _, field := range []string{"Pine Tree", "Dandelion", "Clover"} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from = s.now
			settle(t, s, w, 1)
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Hive = 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			cfg = e.Config()
			e.pace()
			// остаток от прошлого поля не должен всплыть в дороге
			e.trail.farm(trailStepAt{s.now, 0, 0, 0, 20}, trailField{pitch: camPitch, id: t, goal: spotXY{0, 20}, r: 2})
			e.trail.stop()
			n, seen := 0, 0
			s.mu.Lock()
			spy := s.spy
			s.spy = func() {
				spy()
				n++
				seen += btoi(!e.trail.view(s.now).empty())
			}
			s.mu.Unlock()
			if err := e.natroOut(cfg, field); err != nil {
				t.Fatal(err)
			}
			if err := e.natroPlace(cfg, field); err != nil {
				t.Fatal(err)
			}
			if err := e.natroSpot(12, -9, true); err != nil {
				t.Fatal(err)
			}
			if _, _, err := e.natroHome(cfg, field); err != nil {
				t.Fatal(err)
			}
			if n < 1000 || seen > 0 {
				t.Errorf("линия видна %d раз из %d", seen, n)
			}
		})
	}
}

// Нарисовано ровно там, где на экране лежит земля, не поверх персонажа и меню игры. Второй кадр стирает первый.
func TestTrailPaint(t *testing.T) {
	size := image.Pt(1920, 1351)
	eye := lens{size, camPitch}
	var c trailCanvas
	v := trailView{pitch: camPitch, pts: []spotXY{{}, {0, 20}, {25, 20}}}
	img, box := picture(&c, v, size, 0)
	at := func(r, a float64) uint8 {
		x, y := eye.screen(r, a, 0)
		return img.RGBAAt(int(x), int(y)).A
	}
	for _, q := range []struct {
		r, a float64
		on   bool
	}{{0, 15, true}, {0, 20, true}, {5, 20, true}, {3, 15, false}, {5, 23, false}, {0, 0, false}, {0, 26, false}, {-3, 20, false}} {
		if (at(q.r, q.a) > 100) != q.on {
			t.Errorf("в точке %v %v прозрачность %d", q.r, q.a, at(q.r, q.a))
		}
	}
	out := 0
	for y := range size.Y {
		for x := range size.X {
			if p := img.RGBAAt(x, y); p.A > 0 && (!image.Pt(x, y).In(box) || covered(size, float64(x), float64(y))) || p.R > p.A || p.G > p.A || p.B > p.A {
				out++
			}
		}
	}
	if out > 0 {
		t.Error("лишних точек", out)
	}
	img, box = picture(&c, trailView{}, size, 0)
	for _, p := range img.Pix {
		if p != 0 {
			t.Fatal("старая линия осталась")
		}
	}
	if !box.Empty() {
		t.Error(box)
	}
}

// picture рисует линию на обычной картинке.
// При другом масштабе Windows кнопки игры другого размера, и линия должна прятаться ровно под них.
func TestTrailScale(t *testing.T) {
	ui := image.Pt(1920, 1351)
	hidden := func(size image.Point) (out []bool) {
		var c trailCanvas
		c.use(make([]byte, 1920*1351*4), ui, ui, false) // холст тот же, а масштаб сменился
		c.use(make([]byte, size.X*size.Y*4), size, ui, false)
		for y := 10; y < ui.Y; y += 20 {
			for x := 10; x < ui.X; x += 20 {
				px, py := x*size.X/ui.X, y*size.Y/ui.Y
				in := false
				for _, h := range c.hide[py] {
					in = in || px >= h.a && px < h.b
				}
				out = append(out, in)
			}
		}
		return
	}
	want := hidden(ui)
	for _, scale := range []int{100, 150, 200} {
		off := 0
		for i, in := range hidden(ui.Mul(scale).Div(125)) {
			off += btoi(in != want[i])
		}
		if off > len(want)/200 {
			t.Errorf("масштаб %d%%: не совпало %d мест из %d", scale, off, len(want))
		}
	}
	var c trailCanvas
	c.use(make([]byte, 1920*1351*4), ui, ui, false)
	was := c.hide
	c.use(c.pix, ui, ui.Mul(125).Div(200), false)
	if !reflect.DeepEqual(was, c.hide) {
		return
	}
	t.Error("масштаб сменился при том же окне, а линия прячется под прежние кнопки")
}

func picture(c *trailCanvas, v trailView, size image.Point, now float64) (*image.RGBA, image.Rectangle) {
	if len(c.pix) != size.X*size.Y*4 {
		c.use(make([]byte, size.X*size.Y*4), size, size, false)
	}
	box := c.paint(v, now)
	return &image.RGBA{Pix: c.pix, Stride: size.X * 4, Rect: image.Rectangle{Max: size}}, box
}

// Макрос говорит о себе неровно и то и дело поправляет своё место, а линия на земле не дёргается:
// от кадра к кадру она едет ровно так же, как земля.
func TestTrailSteady(t *testing.T) {
	const speed = 29.0
	rnd := rand.New(rand.NewPCG(1, 2))
	var tr trail
	t0 := time.Now()
	id := new(int)
	var worst, sum float64
	n := 0
	next, off := 0.0, 0.0
	was := math.NaN()
	for frame := 0; frame < 600; frame++ {
		now := float64(frame) / 60
		for next <= now {
			off += rnd.NormFloat64()*.12 - off*.1 // взгляд на токены поправил
			tr.farm(trailStepAt{t0.Add(time.Duration(next * 1e9)), 0, next*speed + off, 0, speed}, trailField{pitch: camPitch, id: id, goal: spotXY{0, 1000 + off}, r: 2})
			next += .005 + rnd.Float64()*.03
		}
		v := tr.view(t0.Add(time.Duration(now * 1e9)))
		if v.ring == nil {
			t.Fatal("линия пропала")
		}
		if y := v.ring.y; frame > 30 {
			d := math.Abs(was - y - speed/60)
			worst, sum, n = max(worst, d), sum+d, n+1
			was = y
		} else {
			was = y
		}
	}
	t.Logf("от кадра к кадру мимо земли: в среднем %.3f студа, больше всего %.3f", sum/float64(n), worst)
	if worst > .12 {
		t.Error("линия дрожит")
	}
}

// trailSpy запоминает, где линия обещала быть персонажу через несколько студов, и где он прошёл на самом деле.
type trailSpy struct {
	s     *sim
	e     *Engine
	n     int
	path  []spotXY
	marks []trailMark
}

type trailMark struct {
	at int // на каком шаге обещано
	p  spotXY
}

func (w *trailSpy) look() {
	w.n++
	w.path = append(w.path, spotXY{w.s.x, w.s.z})
	if w.n%5 == 0 { // окно смотрит всё время, иначе линия не успеет вырасти
		w.e.trail.view(w.s.now)
	}
	if w.n%40 != 0 || !w.s.flying.IsZero() {
		return
	}
	v := w.e.trail.view(w.s.now)
	if len(v.pts) == 0 {
		return
	}
	p := v.pts
	all := 0.0
	for i := 1; i < len(p); i++ {
		all += p[i].far(p[i-1])
	}
	left := min(12, all*.9)
	if left < 3 {
		return
	}
	for i := 1; i < len(p); i++ {
		d := math.Hypot(p[i].x-p[i-1].x, p[i].y-p[i-1].y)
		if d >= left {
			k := left / d
			r, a := p[i-1].x+(p[i].x-p[i-1].x)*k, p[i-1].y+(p[i].y-p[i-1].y)*k
			sn, cs := math.Sincos(w.s.yaw)
			w.marks = append(w.marks, trailMark{len(w.path), spotXY{w.s.x + a*sn + r*cs, w.s.z + a*cs - r*sn}})
			return
		}
		left -= d
	}
}

// kept — сколько обещанных мест персонаж и правда прошёл в ближайшие секунды.
func (w *trailSpy) kept() (ok, all int) {
	for _, m := range w.marks {
		if m.at+400 > len(w.path) {
			continue
		}
		all++
		for _, p := range w.path[m.at : m.at+400] {
			if math.Hypot(p.x-m.p.x, p.y-m.p.y) < 1.5 {
				ok++
				break
			}
		}
	}
	return
}

// Линия к токену нарисована так, как персонаж и правда ходит в восемь сторон. А пока он не бежит за токеном, поверх игры пусто.
func TestTrailTokens(t *testing.T) {
	for _, pattern := range []string{"smart", "snake", "cornerxsnake"} {
		t.Run(pattern, func(t *testing.T) {
			t.Parallel()
			m := newMeadow(1)
			w := &trailSpy{s: m.sim}
			m.sim.spy = func() {
				if w.e != nil {
					w.look()
				}
			}
			m.farm(t, 2*time.Minute, func(c *Config) { w.e, c.Pattern = m.eng, pattern })
			ok, all := w.kept()
			t.Logf("%d из %d", ok, all)
			if all < 20 || ok < all*9/10 {
				t.Error("персонаж бежит не по линии")
			}

			m = newMeadow(1)
			m.hide = func(*meadow, *lying) bool { return true }
			var e *Engine
			seen := 0
			m.sim.spy = func() {
				if e != nil {
					seen += btoi(!e.trail.view(m.sim.now).empty())
				}
			}
			m.farm(t, time.Minute, func(c *Config) { e, c.Pattern = m.eng, pattern })
			if seen > 0 {
				t.Errorf("токенов нет, а линия видна %d раз", seen)
			}
		})
	}
}

func BenchmarkTrailPaint(b *testing.B) {
	var c trailCanvas
	v := trailView{pitch: camPitch, pts: []spotXY{{}, {0, 15}, {15, 15}, {15, 8}}, ring: &trailRing{spotXY{15, 8}, 2.6}}
	size := image.Pt(1920, 1080)
	c.use(make([]byte, size.X*size.Y*4), size, size, true)
	b.ResetTimer()
	for i := range b.N {
		c.paint(v, float64(i)/60)
	}
}

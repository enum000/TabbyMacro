package world

import (
	"math"
	"os"
	"testing"
)

func roads(t testing.TB) []*Road {
	out, err := Roads("../macro/testdata/roads")
	if err != nil || len(out) == 0 {
		t.Fatal("нет записанных дорог", err)
	}
	return out
}

// theWorld: карта, которую проверяем. BSS_WORLD — другая, например прочитанная из файла Roblox Studio.
func theWorld(t testing.TB) *World {
	p := os.Getenv("BSS_WORLD")
	if p == "" {
		p = "data/pine.json"
	}
	w, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func flat(v float64) *float64 { return &v }

func block(r0, r1, a0, a1, h0, h1 float64) Part {
	return Part{Shape: "block", At: Vec{(r0 + r1) / 2, (a0 + a1) / 2, (h0 + h1) / 2}, Size: [3]float64{r1 - r0, h1 - h0, a1 - a0}, Axes: [3]Vec{{1, 0, 0}, {0, 0, 1}, {0, 1, 0}}}
}

func build(t testing.TB, parts ...Part) *World {
	w := &World{Floor: flat(0), Parts: parts}
	if err := w.Build(); err != nil {
		t.Fatal(err)
	}
	return w
}

func go1(b *Body, dr, da, studs float64) {
	for d := 0.0; d < studs; d += .145 {
		b.Walk(dr*.145, da*.145, .005)
	}
}

func near(t *testing.T, what string, got, want, eps float64) {
	t.Helper()
	if math.Abs(got-want) > eps || math.IsNaN(got) {
		t.Errorf("%s: %.2f, а надо %.2f", what, got, want)
	}
}

func TestBody(t *testing.T) {
	b := NewBody(build(t, block(10, 12, -50, 50, 0, 20)), 0, 0, 1)
	go1(b, 1, 0, 30)
	near(t, "упёрся в стенку", b.At.R, 9.1, .2)
	k := math.Sqrt(.5)
	go1(b, k, k, 20)
	near(t, "скользит вдоль стенки", b.At.A, 20*k, 1)

	b = NewBody(build(t, block(10, 200, -50, 50, 0, 1.5)), 0, 0, 1)
	go1(b, 1, 0, 30)
	near(t, "низкая ступенька", b.At.H, 1.5, .01)
	near(t, "и не мешает", b.At.R, 30, .3)

	w := build(t, block(10, 200, -50, 50, 0, 12))
	b = NewBody(w, 5, 0, 1)
	b.Leap()
	go1(b, 1, 0, 25)
	near(t, "запрыгнул на 12", b.At.H, 12, .01)
	go1(b, -1, 0, 40)
	near(t, "спрыгнул", b.At.H, 0, .01)
	near(t, "упал с 12", b.Drop, 12, .1)

	b = NewBody(build(t, block(10, 200, -50, 50, 0, 17)), 5, 0, 1)
	b.Leap()
	go1(b, 1, 0, 25)
	near(t, "на 17+ не запрыгнуть", b.At.H, 0, 17) // 15,1 прыжок и 2 ступенька: ровно на грани
	b = NewBody(build(t, block(10, 200, -50, 50, 0, 18)), 5, 0, 1)
	b.Leap()
	go1(b, 1, 0, 25)
	near(t, "на 18 не запрыгнуть", b.At.R, 9.1, .2)

	b = NewBody(build(t, block(10, 20, -50, 50, 8, 9)), 0, 0, 1)
	go1(b, 1, 0, 30)
	near(t, "под навесом проходит", b.At.R, 30, .3)

	ramp := Part{Shape: "wedge", At: Vec{0, 20, 5}, Size: [3]float64{10, 10, 20}, Axes: [3]Vec{{1, 0, 0}, {0, 0, 1}, {0, 1, 0}}}
	b = NewBody(build(t, ramp, block(-5, 5, 30, 60, 0, 10)), 0, 0, 1)
	go1(b, 0, 1, 40)
	near(t, "взошёл по склону", b.At.H, 10, .01)
	b = NewBody(build(t, ramp), 0, 60, 1)
	go1(b, 0, -1, 40)
	near(t, "высокая сторона склона — стенка", b.At.A, 30.9, .2)
	b = NewBody(build(t, ramp), -20, 28, 1)
	go1(b, 1, 0, 40)
	near(t, "и бок у высокого края", b.At.R, -5.9, .2)

	b = NewBody(build(t, block(10, 10.2, -50, 50, 0, 6)), 0, 0, 1) // тонкий забор и большая скорость
	for range 100 {
		b.Walk(3, 0, .005)
	}
	near(t, "тонкий забор держит", b.At.R, 9, .4)
}

func TestShapes(t *testing.T) {
	up := [3]Vec{{1, 0, 0}, {0, 0, 1}, {0, 1, 0}}
	tall := [3]Vec{{0, 0, 1}, {1, 0, 0}, {0, 1, 0}} // цилиндр стоит
	top := func(p Part, r, a float64) float64 {
		h, _ := build(t, p).Ground(r, a, 1e3)
		return h
	}
	near(t, "шар", top(Part{Shape: "ball", At: Vec{0, 0, 5}, Size: [3]float64{4, 4, 4}, Axes: up}, 0, 0), 7, .01)
	c := Part{Shape: "cylinder", At: Vec{0, 0, 5}, Size: [3]float64{10, 6, 6}, Axes: tall}
	near(t, "цилиндр", top(c, 2.9, 0), 10, .01)
	near(t, "угол вокруг цилиндра пустой", top(c, 2.5, 2.5), 0, .01)
	k := Part{Shape: "corner", At: Vec{0, 0, 5}, Size: [3]float64{10, 10, 10}, Axes: up}
	near(t, "вершина угла", top(k, 4.99, -4.99), 10, .1)
	near(t, "низ угла", top(k, -4.9, 4.9), 0, .3)
	s := math.Sqrt(.5)
	roof := Part{Shape: "hull", At: Vec{0, 0, 5}, Size: [3]float64{10, 10, 10}, Axes: up,
		Planes: [][4]float64{{0, -1, 0, 5}, {0, 0, 1, 5}, {0, 0, -1, 5}, {s, s, 0, 0}, {-s, s, 0, 0}}}
	near(t, "кусок сложной детали", top(roof, 2, 0), 3, .01)
}

// Дороги, записанные в игре, на карте приводят туда же.
func TestRecordedRoads(t *testing.T) {
	w, tried := theWorld(t), 0
	for _, r := range roads(t) {
		wall := false
		o, ok := w.Try(r, func(ms int, b *Body) {
			if b.Wall != wall && testing.Verbose() && r.Hive == 0 {
				t.Logf("%s %d мс: стенка %v %v в %.1f", r.Name, ms, b.Wall, nameOf(b.Hit), b.At)
			}
			wall = b.Wall
		})
		if !ok {
			t.Logf("%s: этого места на карте ещё нет", r.Name)
			continue
		}
		if tried++; o.OK() {
			t.Log(o)
		} else {
			t.Error(o)
		}
	}
	if tried == 0 {
		t.Error("не проверено ни одной дороги")
	}
}

func nameOf(p *Part) string {
	if p == nil {
		return ""
	}
	return p.Name
}

// Полёт подобран так, чтобы три записанные дороги с пушки заканчивались посередине своих полей. BSS_FIT=1 подбирает заново.
func flown(t testing.TB, w *World, all []*Road, c Cannon) (off []Vec) {
	w.Cannon = c
	corner, _ := w.Place("corner", Corner)
	for name, mid := range map[string]Vec{"Pine Tree": {129, -545, 0}, "Rose": {129, -228, 0}, "Blue Flower": {-346, -261, 0}} {
		for _, r := range all {
			if r.Name == name && !r.Back && r.Hive == 0 {
				b := NewBody(w, corner.At.R, corner.At.A, 1)
				b.Run(r.Events, r.Ms+600, r.Speed(), nil)
				off = append(off, b.At.Add(mid.Times(-1)))
				break
			}
		}
	}
	return
}

func TestFlight(t *testing.T) {
	w, all := theWorld(t), roads(t)
	c := w.Cannon
	cost := func(c Cannon) (s float64) {
		for _, o := range flown(t, w, all, c) {
			s += o.R*o.R + o.A*o.A
		}
		return s + math.Pow((c.Glide-60)/8, 2)
	}
	if os.Getenv("BSS_FIT") != "" {
		best := cost(c)
		for step := .2; step > .002; {
			better := false
			for i := range 5 {
				for _, k := range []float64{1 + step, 1 - step} {
					n := c
					*[]*float64{&n.Speed.R, &n.Speed.A, &n.Glide, &n.Turn, &n.Wait}[i] *= k
					if v := cost(n); v < best && n.Wait < .5 {
						best, c, better = v, n, true
					}
				}
			}
			if !better {
				step /= 2
			}
		}
		t.Logf("%+v", c)
	}
	for _, o := range flown(t, w, all, c) {
		t.Logf("мимо середины поля на %.1f %.1f", o.R, o.A)
		if math.Hypot(o.R, o.A) > 15 {
			t.Error("полёт подобран плохо")
		}
	}
}

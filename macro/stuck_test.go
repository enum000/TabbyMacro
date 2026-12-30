//go:build kit

package main

import (
	"image"
	"image/png"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

// Препятствие на дороге от улья к пушке: макрос его обходит и всё равно приходит в угол.
func TestAround(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	for name, b := range map[string][]rock{
		"пень":         {{12, -30, 14, 3, true}},
		"столб":        {{12, -1.5, 15, 1.5, false}},
		"забор справа": {{12, -40, 14, 4, false}}, // справа по ходу не обойти, слева пять студов
		"толстый":      {{10, -4, 20, 3, false}},
		"два подряд":   {{9, -2, 11, 2, false}, {19, -4, 21, 5, false}},
		"карман":       {{14, -5, 16, 5, false}, {9, -7, 16, -5, false}, {9, 5, 16, 7, false}},
		"у поворота":   {{18, -.5, 22, 1, false}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			e, err := recorded(t, s, walk)
			if err != nil {
				t.Fatal(err)
			}
			e.outToo = true
			s.boxes = b
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 2 })
			if st.Error != "" || st.Cycles < 2 || s.resets > 5 {
				t.Fatalf("кругов %d, ресетов %d: %s %v", st.Cycles, s.resets, st.Error, st.Log)
			}
			if st.Stuck == 0 {
				t.Fatalf("упора не заметил: %v", st.Log)
			}
		})
	}
}

// Человек сам дошёл до стенки и свернул. Такой упор макрос не обходит, даже если дорога записана старой версией.
func TestNeededWall(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	for _, old := range []bool{false, true} {
		s := newSim()
		// длинный забор: вдоль него человек идёт к углу. Обойти его можно, но тогда макрос уйдёт не туда
		s.boxes = []rock{{-9, -12, 30, -10, false}}
		e := newEngine(s, Store{t.TempDir()})
		e.outToo = true
		err := takes(t, s, e, func() error { return e.RecordRoad(1) }, moves(move{1000, 2600, KeyS}, move{2700, 4200, KeyD}, move{4300, 5400, KeyW}, move{5500, 6400, KeyD}))
		if err != nil {
			t.Fatal(err)
		}
		if err := takes(t, s, e, func() error { return e.Record("Сосны") }, walk); err != nil {
			t.Fatal(err)
		}
		r, err := e.store.road(1)
		if err != nil || len(r.Walls) == 0 || !r.Watched {
			t.Fatalf("при записи упор не замечен: %+v %v", r, err)
		}
		if old {
			for _, q := range e.store.routes() {
				full, _ := e.store.route(q.ID)
				full.Walls, full.Watched = nil, false
				p, _ := e.store.routePath(q.ID)
				if err := save(p, full); err != nil {
					t.Fatal(err)
				}
			}
		}
		st := run(t, s, e, func(x State) bool { return x.Cycles >= 3 })
		if st.Error != "" || st.Cycles < 3 || st.Stuck != 0 {
			t.Fatalf("старая=%v: застрял %d, %s %v", old, st.Stuck, st.Error, st.Log)
		}
		if !old {
			continue
		}
		// теперь дорога знакома, и новое препятствие на ней макрос обойдёт
		if k := e.known()[r.ID]; len(k.Walls) == 0 {
			t.Fatalf("упоры не запомнились: %+v", e.known())
		}
		s.boxes = append(s.boxes, rock{10, -10, 12, -6, false})
		st = run(t, s, e, func(x State) bool { return x.Cycles >= 2 })
		if st.Error != "" || st.Cycles < 2 || st.Stuck == 0 {
			t.Fatalf("новое препятствие: застрял %d, %s %v", st.Stuck, st.Error, st.Log)
		}
	}
}

// Обойти нельзя: макрос честно говорит об этом, а не топчется вечно.
func TestShut(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	e.outToo = true
	s.boxes = []rock{{18, -90, 20, 90, false}}
	st := run(t, s, e, func(State) bool { return false })
	if st.Error == "" || st.RunSec > 15*60 {
		t.Fatalf("%+v", st)
	}
}

// Дорога домой: препятствие стоит на поле, по пути к пушке и у ульев.
func TestAroundHome(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	s.walls = true
	e, err := recorded(t, s, turnedWalk)
	if err != nil {
		t.Fatal(err)
	}
	backs(t, s, e, func() error { return e.RecordBack("Сосны") }, home3)
	for _, b := range []rock{{88, 80, 91, 100, true}, {94, 60, 97, 63, false}, {70, 5, 73, 11, false}, {18, 3, 20, 10, false}} {
		s.boxes, s.resets, s.bag = []rock{b}, 0, 0
		st := run(t, s, e, func(x State) bool { return x.Cycles >= 4 })
		if st.Error != "" || st.Cycles < 4 || s.resets > 2 {
			t.Errorf("%+v: кругов %d, ресетов %d, застрял %d, %s %v", b, st.Cycles, s.resets, st.Stuck, st.Error, st.Log)
		}
	}
}

// На гладкой земле ничего не понять. Тогда макрос ходит как раньше, просто по записи.
func TestSmoothGround(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	s.dull = true
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	if st := run(t, s, e, func(x State) bool { return x.Cycles >= 2 }); st.Error != "" || st.Stuck != 0 {
		t.Fatalf("%+v", st)
	}
}

// Камень на поле: рисунок из-за него не уползает.
func TestRockOnField(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	e, err := recorded(t, s, walk)
	if err != nil {
		t.Fatal(err)
	}
	s.boxes = []rock{{s.fx + 4, s.fz + 2, s.fx + 9, s.fz + 9, false}, {s.fx - 9, s.fz - 6, s.fx - 6, s.fz - 1, false}}
	far := 0.0
	st := run(t, s, e, func(x State) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		if strings.HasPrefix(x.Text, "Фармлю") {
			far = max(far, math.Hypot(s.x-s.fx, s.z-s.fz))
		}
		return x.Cycles >= 2
	})
	if st.Error != "" || far > 25 {
		t.Fatalf("ушёл на %.0f: %s %v", far, st.Error, st.Log)
	}
}

func TestStrideMeasures(t *testing.T) {
	s := newSim()
	e := newEngine(s, Store{t.TempDir()})
	e.speed = 28
	for _, haste := range []int{0, 5} {
		s.haste = func(time.Duration) int { return haste }
		s.boxes = nil
		e.paceAt = time.Time{}
		for _, studs := range []float64{4, 11, 22} {
			s.x, s.z = 60, 60
			got, err := e.stride([]Key{KeyW, KeyD}, studs, false)
			if real := math.Hypot(s.x-60, s.z-60); err != nil || math.Abs(got-real) > 1 || math.Abs(got-studs) > 1.5 {
				t.Errorf("Haste %d, %.0f студов: прошёл %.1f, думает %.1f, %v", haste, studs, real, got, err)
			}
		}
		s.boxes = []rock{{0, 66, 200, 70, false}}
		s.x, s.z = 60, 60
		if got, _ := e.stride([]Key{KeyW}, 20, false); math.Abs(got-6) > 1 {
			t.Errorf("Haste %d: до стенки 6 студов, думает %.1f", haste, got)
		}
	}
}

// Кадры из настоящей игры, между ними 0,15 с: персонаж стоит и идёт вправо по полю.
func TestRealGround(t *testing.T) {
	eye := lens{image.Pt(1536, 1080), camPitch}
	shot := func(name string) *ground {
		f, err := os.Open("testdata/ground/" + name + ".png")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		img, err := png.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		at := toRGBA(img)
		at.Rect = at.Rect.Add(groundBox(eye).Min)
		return &ground{eye, at}
	}
	for _, c := range []struct {
		name     string
		from, to float64
	}{{"stand", 0, 0}, {"right", 3.5, 5.5}} {
		d, sure := shifted(shot(c.name+"1"), shot(c.name+"2"), 1, 0, 4.35)
		if !sure || d < c.from || d > c.to {
			t.Errorf("%s: %.1f %v", c.name, d, sure)
		}
	}
	if a, b, sure := gone(shot("stand1"), shot("stand2"), 1, 0, 9); !sure || math.Hypot(a, b) > .6 {
		t.Errorf("стоит, а насчитал %.1f %.1f %v", a, b, sure)
	}
	if a, b, sure := gone(shot("right1"), shot("right2"), 1, 0, 9); !sure || a < 3.5 || a > 5.5 || math.Abs(b) > 1 {
		t.Errorf("идёт вправо, а насчитал %.1f %.1f %v", a, b, sure)
	}
	if a, b, sure := gone(shot("right1"), shot("right2"), 0, 1, 9); sure && (math.Abs(a) > 1 || b < 2) { // жал вперёд, а унесло вправо
		t.Errorf("унесло вправо, а насчитал %.1f %.1f", a, b)
	}
	if d, sure := shifted(shot("right1"), shot("right2"), 0, 1, 4.35); sure && d < 1 {
		t.Error("идёт вбок, а макрос думает, что стоит")
	}
}

// Камни на поле во время сбора токенов: макрос не теряет, где он, и не бьётся в камень за одним и тем же токеном.
func TestGatherRocks(t *testing.T) {
	t.Parallel()
	for seed := range int64(2) {
		m := newMeadow(20 + seed)
		m.boxes = []rock{{m.fx + 5, m.fz - 4, m.fx + 11, m.fz + 6, false}, {m.fx - 12, m.fz + 3, m.fx - 5, m.fz + 7, false}}
		m.farm(t, 2*time.Minute, nil)
		got, born := m.total()
		t.Logf("собрал %d из %d, дальше всего %.0f, упирался %d мс", got, born, m.far, m.bumps*5)
		if m.far > 38 || got*3 < born || m.bumps*5 > 20000 {
			t.Errorf("собрал %d из %d, дальше всего %.0f, упирался %d мс", got, born, m.far, m.bumps*5)
		}
	}
}

// Подвисла сама игра: картинка замерла вместе с персонажем. Это не упор, обходить нечего.
func TestFrozenGame(t *testing.T) {
	s := newSim()
	e := newEngine(s, Store{t.TempDir()})
	e.speed = 28
	f, g := e.feeler(), e.groundNow(camPitch)
	for i := range 20 {
		s.now = s.now.Add(feelEvery)
		f.last, f.at = g, s.now.Add(-feelEvery)
		if !g.frozen(&ground{g.eye, g.img}) {
			t.Fatal("одинаковые снимки не узнал")
		}
		if g.frozen(e.groundNow(camPitch)) {
			t.Fatalf("%d: персонаж шевелится, а макрос думает, что игра зависла", i)
		}
	}
}

// Дороги «Улей 3», записанные в игре: в угол персонаж упирался с запасом, и макрос принимал угол за препятствие.
func TestCornerNotStuck(t *testing.T) {
	ev := func(l ...any) (out []Event) {
		for i := 0; i < len(l); i += 3 {
			out = append(out, Event{l[i].(int), l[i+1].(Key), l[i+2].(bool)})
		}
		return
	}
	for i, c := range []struct {
		r     Route
		leg   int
		since float64
		alien bool
	}{
		{Route{Ms: 6274, Events: ev(200, KeyW, true, 1035, KeyW, false, 1280, KeyD, true, 5777, KeyD, false)}, 2, 4500, false},
		{Route{Ms: 7059, Events: ev(200, KeyW, true, 937, KeyW, false, 1285, KeyD, true, 6049, KeyD, false)}, 2, 4800, false},
		{Route{Ms: 7793, Events: ev(200, KeyW, true, 857, KeyW, false, 1415, KeyD, true, 5859, KeyD, false, 6042, KeyW, true, 6135, KeyD, true, 7030, KeyW, false, 7047, KeyD, false)}, 4, 6050, false},
		{Route{Ms: 7793, Events: ev(200, KeyW, true, 857, KeyW, false, 1415, KeyD, true, 5859, KeyD, false, 6042, KeyW, true, 6135, KeyD, true, 7030, KeyW, false, 7047, KeyD, false)}, 5, 6150, false},
		{Route{Ms: 7155, Events: ev(200, KeyW, true, 1271, KeyW, false, 1455, KeyD, true, 6699, KeyD, false)}, 2, 2500, false}, // от улья к пушке не обходит нигде
		{Route{Back: true, Ms: 12830, Events: ev(200, KeyD, true, 680, KeyD, false, 1052, KeyW, true, 4348, KeyW, false, 4978, KeyD, true, 11512, KeyD, false)}, 4, 9000, false},
		{Route{Back: true, Ms: 12830, Events: ev(200, KeyD, true, 680, KeyD, false, 1052, KeyW, true, 4348, KeyW, false, 4978, KeyD, true, 11512, KeyD, false)}, 4, 7000, true}, // посреди дороги домой это препятствие
	} {
		e := newEngine(newSim(), Store{t.TempDir()})
		c.r.ID, c.r.Watched = "x", true
		if !c.r.Back {
			c.r.Hive = 3
		}
		if got := e.alien(&c.r, c.leg, c.since); got != c.alien {
			t.Errorf("%d: препятствие %v, а должно быть %v", i, got, c.alien)
		}
		off := e.Config()
		off.Dodge = false
		if err := e.SetConfig(off); err != nil || e.alien(&c.r, c.leg, c.since) {
			t.Errorf("%d: обход выключен, а макрос обходит (%v)", i, err)
		}
	}
}

// Кто-то стоял на дороге, и его место запомнилось как стенка. Следующий удачный проход это исправляет.
func TestFalseWallForgotten(t *testing.T) {
	t.Parallel()
	r := &Route{ID: "дорога", Name: "Улей 1", Hive: 1, Ms: 10000, Events: []Event{{200, KeyW, true}, {900, KeyW, false}, {1100, KeyD, true}, {8900, KeyD, false}}}
	e := newEngine(newSim(), Store{t.TempDir()})
	pass := func(fresh bool, at ...int) []Wall {
		p := passed{id: r.ID, road: r, fresh: fresh}
		for _, ms := range at {
			p.walls = append(p.walls, Wall{2, ms})
		}
		e.passed = []passed{p}
		e.proven()
		return e.known()[r.ID].Walls
	}
	for _, c := range []struct {
		fresh bool
		at    []int
		want  int
	}{{true, []int{4000, 8200}, 8200}, {false, []int{8100}, 8200}, {false, []int{5000, 8300}, 8200}, {false, []int{}, 8200}} {
		if w := pass(c.fresh, c.at...); len(w) != 1 || w[0].Ms != c.want {
			t.Errorf("%v: запомнил %v", c, w)
		}
	}
	k := e.known()
	k[r.ID] = roadWalls{Walls: []Wall{{2, 4000}}}
	if w := pass(false, 8250); len(w) != 1 || w[0].Ms != 8250 {
		t.Errorf("ложная стенка осталась: %v", w)
	}
}

// Кто-то постоял на дороге меньше полсекунды и отошёл. Обходить нечего, но и потерянные студы забывать нельзя.
func TestShortStop(t *testing.T) {
	t.Parallel()
	for _, k := range []Key{KeyW, KeyA, KeyD} {
		for _, haste := range []int{0, 4, 9} {
			for _, stand := range []int{150, 250, 350, 420} {
				r := &Route{ID: "9", Watched: true, Back: true, Hive: 1, Haste: []Pace{{Speed: 28}}, Ms: 6000, Events: []Event{{0, k, true}, {4500, k, false}}}
				s := newSim()
				s.x, s.z = 5000, 5000
				s.haste = func(time.Duration) int { return haste }
				dx, dy := way([]Key{k})
				s.boxes = []rock{{5000 + dx*50 - 3, 5000 + dy*50 - 3, 5000 + dx*50 + 3, 5000 + dy*50 + 3, false}}
				var touch time.Time
				x, z, n := 0.0, 0.0, 0
				s.spy = func() {
					if n++; s.x == x && s.z == z && s.down[k] && touch.IsZero() && math.Hypot(x-5000, z-5000) > 30 {
						touch = s.now
					}
					if x, z = s.x, s.z; !touch.IsZero() && s.now.Sub(touch) > time.Duration(stand)*time.Millisecond {
						s.boxes = nil
					}
				}
				s.from = s.now
				e := newEngine(s, Store{t.TempDir()})
				e.pace()
				err := e.play(r)
				far := (s.x-5000)*dx + (s.z-5000)*dy
				if miss := 126 - far; err != nil || math.Abs(miss) > 9 { // раньше бывало и 23
					t.Errorf("%s, Haste %d, стоял %d мс: не дошёл %.1f, %v, %v, %s", k, haste, stand, miss, err, e.tried, e.State().Log)
				}
			}
		}
	}
}

// Компьютер замер на секунду, пока макрос делал короткий шаг: персонаж ушёл далеко, и это надо заметить.
func TestFrozenStep(t *testing.T) {
	t.Parallel()
	for _, to := range []spotXY{{-5, 0}, {4, 0}, {0, 9}, {-14, 0}, {6, -6}} {
		for _, when := range []int{1, 2, 3, 4} {
			for _, long := range []time.Duration{500, 900, 1300} {
				s := newSim()
				s.x, s.z = 5000, 5000
				n := 0
				s.lag = func(shot bool) time.Duration {
					if n++; n == when {
						return long * time.Millisecond
					}
					return 0
				}
				e := newEngine(s, Store{t.TempDir()})
				e.pace()
				n = 0
				at, err := e.goBy(to)
				real := spotXY{s.x - 5000, s.z - 5000}
				if err != nil || real.far(to) > 6 || at.far(real) > 4 {
					t.Errorf("шаг %v, замер на %d мс на %d-м ожидании: пришёл в %.1f, думает, что в %.1f, %v", to, long, when, real, at, err)
				}
			}
		}
	}
}

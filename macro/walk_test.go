//go:build kit

package main

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

type move struct {
	from, to int // мс
	k        Key
}

func moves(list ...move) func(time.Duration) map[Key]bool {
	return func(t time.Duration) map[Key]bool {
		out := map[Key]bool{}
		for _, m := range list {
			if ms := int(t.Milliseconds()); ms >= m.from && ms < m.to {
				out[m.k] = true
			}
		}
		return out
	}
}

// backs проводит запись дороги домой: на каждом куске человек идёт по-своему и жмёт F2.
func backs(t *testing.T, s *sim, e *Engine, start func() error, parts map[int]func(time.Duration) map[Key]bool) {
	t.Helper()
	if err := start(); err != nil {
		t.Fatal(err)
	}
	step, asked := 0, false
	for st := e.State(); st.Mode == "record"; st = e.State() {
		s.mu.Lock()
		if st.Phase == "you" && st.OneWall && !asked { // упёрся в одну стенку: идёт до второй или оставляет как есть
			asked = true
			if s.userFrom, s.user = s.now, parts[stWall*10]; s.user == nil {
				s.user = func(time.Duration) map[Key]bool { return nil }
			}
		}
		if st.Phase == "you" && st.Step != step {
			step = st.Step
			s.userFrom, s.user = s.now, parts[step]
		}
		done := s.user != nil && s.now.Sub(s.userFrom) > 12*time.Second
		if done {
			s.user = nil
		}
		s.mu.Unlock()
		if done {
			e.Finish()
		}
		time.Sleep(50 * time.Microsecond)
	}
	e.Wait()
	if st := e.State(); st.Error != "" || !st.LastBack {
		t.Fatalf("дорога домой не записалась: %+v", st)
	}
}

// На поле камера повёрнута на шаг, по дороге к пушке ещё на шаг: вперёд теперь то, что было вправо.
var (
	turnedWalk = func(t time.Duration) map[Key]bool {
		m := walk(t)
		m[KeyRight] = t > 5500*time.Millisecond && t < 5600*time.Millisecond
		return m
	}
	home3 = map[int]func(time.Duration) map[Key]bool{
		3: moves(move{1000, 4500, KeyW}),
		4: moves(move{1000, 1100, KeyRight}, move{1500, 4200, KeyS}, move{4500, 9000, KeyD}, move{9300, 11000, KeyW}, move{9300, 11000, KeyA}),
		5: moves(move{1000, 2430, KeyA}, move{2600, 2890, KeyS}),
	}
)

// Угол поля записан с упором в одну стенку: макрос сразу просит дойти до второй. Если угла нет, второе F2 оставляет как есть.
func TestOneWallCorner(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	for name, want := range map[string]int{"дошёл до второй": 2, "оставил": 1} {
		s := newSim()
		s.walls = true
		e, err := recorded(t, s, turnedWalk)
		if err != nil {
			t.Fatal(err)
		}
		parts := maps.Clone(home3)
		if want == 2 {
			parts[stWall*10] = moves(move{1000, 6500, KeyD})
		}
		backs(t, s, e, func() error { return e.RecordBack("Сосны") }, parts)
		r, err := e.store.route(e.store.backs()["Сосны"].ID)
		if err != nil {
			t.Fatal(err)
		}
		asked := slices.ContainsFunc(e.State().Log, func(l string) bool { return strings.Contains(l, "Иди вдоль неё до угла") })
		if got := sides(r.Part, 0); len(got) != want || !asked || e.State().OneWall {
			t.Errorf("%s: упор %v, просил %v: %v", name, got, asked, r.Part)
		}
		for i := 1; i < len(r.Part); i++ {
			if r.Part[i].Ms < r.Part[i-1].Ms || r.Part[i].Ms > r.PartMs {
				t.Errorf("%s: время идёт назад: %v", name, r.Part)
			}
		}
	}
}

func TestWalkBack(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	s.walls = true
	e, err := recorded(t, s, turnedWalk)
	if err != nil {
		t.Fatal(err)
	}
	backs(t, s, e, func() error { return e.RecordBack("Сосны") }, home3)
	if s.hives() > 5 || math.Abs(math.Mod(s.yaw, 2*math.Pi)) > .01 {
		t.Fatalf("после записи персонаж в %.1f %.1f, камера %.2f", s.x, s.z, s.yaw)
	}
	id := e.State().LastID
	if err := e.Try(id); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if st := e.State(); st.Error != "" || st.Last != "tried" || s.hives() > 5 {
		t.Fatalf("проверка: %+v", st)
	}
	for _, shy := range []bool{false, true} { // подсказка у улья с пыльцой может быть и другой
		s.shy, s.resets, s.bag, e.hintFull = shy, 0, 0, false
		st := run(t, s, e, func(x State) bool { return x.Cycles >= 4 })
		if st.Error != "" || st.Cycles < 4 || s.resets != 1 {
			t.Errorf("shy=%v: кругов %d, ресетов %d, %s %v", shy, st.Cycles, s.resets, st.Error, st.Log)
		}
		if s.unsold > 0.01 {
			t.Errorf("shy=%v: ушёл с пыльцой %.2f", shy, s.unsold)
		}
	}
	// улей другой, дорога к нему не ведёт: спасает ресет
	s.shy, s.resets, s.bag, s.hx = false, 0, 0, 25
	st := run(t, s, e, func(x State) bool { return x.Cycles >= 3 })
	if st.Error != "" || st.Cycles < 3 || s.resets < 3 {
		t.Errorf("чужой улей: ресетов %d, %+v", s.resets, st)
	}
}

func (s *sim) hives() float64 { return math.Hypot(s.x-s.hx, s.z) }

// Второй раз последний кусок писать не надо: он один на все поля.
func TestHomeOnce(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	s.walls = true
	e, err := recorded(t, s, turnedWalk)
	if err != nil {
		t.Fatal(err)
	}
	backs(t, s, e, func() error { return e.RecordBack("Сосны") }, home3)
	first := e.store.homes()[1].ID
	if err := takes(t, s, e, func() error { return e.Record("Розы") }, turnedWalk); err != nil {
		t.Fatal(err)
	}
	two := map[int]func(time.Duration) map[Key]bool{3: home3[3], 4: home3[4]}
	backs(t, s, e, func() error { return e.RecordBack("Розы") }, two)
	if h := e.store.homes()[1].ID; h != first || len(e.store.backs()) != 2 || len(e.store.fields()) != 2 || len(e.store.roads()) != 1 {
		t.Errorf("дороги перепутались: %v %v", e.store.routes(), h)
	}
	backs(t, s, e, e.RecordHome, home3)
	if e.store.homes()[1].ID == first {
		t.Error("дорога к улью не переписалась")
	}
}

func TestSides(t *testing.T) {
	ev := func(ms int, k Key, d bool) Event { return Event{ms, k, d} }
	evs := []Event{ev(0, KeyA, true), ev(900, KeyA, false), ev(1000, KeyD, true), ev(3000, KeyW, true), ev(3100, KeyD, false), ev(4000, KeyW, false),
		ev(4100, KeyS, true), ev(4150, KeyS, false)}
	if got := sides(evs, 0); !slices.Equal(got, []Key{KeyW, KeyD}) {
		t.Error(got)
	}
	if got := sides(append(evs, ev(4200, KeyLeft, true), ev(4300, KeyLeft, false), ev(4400, KeyA, true), ev(5000, KeyA, false)), 0); !slices.Equal(got, []Key{KeyA}) {
		t.Error("после поворота", got)
	}
}

func TestBackButton(t *testing.T) {
	oldRoads(t)
	my := myData{roads: map[int]Route{2: {}}, hive: 2, inCircle: 1, noBack: "Pine Tree"}
	has := func(v islandView, id string) bool {
		return slices.ContainsFunc(append(v.buttons, v.fields...), func(b islandButton) bool { return b.id == id })
	}
	if v := describe(State{Mode: "idle"}, my, true, "more"); !has(v, "back") || !has(v, "start") {
		t.Error(v)
	}
	my.noBack = ""
	if v := describe(State{Mode: "idle"}, my, true, "more"); has(v, "back") {
		t.Error(v)
	}
}

// Haste приходит и уходит посреди дороги, а персонаж всё равно попадает на место.
func TestHasteAlways(t *testing.T) {
	oldRoads(t)
	hasteRoad(t, func(time.Duration) int { return 6 })
}

func TestHasteJumps(t *testing.T) {
	oldRoads(t)
	hasteRoad(t, func(d time.Duration) int { return []int{0, 3, 10, 1, 7}[int(d.Seconds()/3.7)%5] })
}

// Меню показывает новую скорость с опозданием, но значок виден сразу.
func TestHasteLateMenu(t *testing.T) {
	oldRoads(t)
	hasteRoad(t, func(d time.Duration) int { return []int{0, 3, 10, 1, 7}[int(d.Seconds()/3.7)%5] }, 350*time.Millisecond)
}

func hasteRoad(t *testing.T, haste func(time.Duration) int, lag ...time.Duration) {
	t.Parallel()
	s := newSim()
	s.walls = true
	e, err := recorded(t, s, turnedWalk)
	if err != nil {
		t.Fatal(err)
	}
	backs(t, s, e, func() error { return e.RecordBack("Сосны") }, home3)
	s.haste, s.from, s.bag, s.onField = haste, s.now, 0, 0
	if len(lag) > 0 {
		s.menuLag = lag[0]
	}
	if err := e.TryStage(stField, "Сосны"); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if d := math.Hypot(s.x-60, s.z-90); d > 6 || e.State().Error != "" {
		t.Errorf("до поля не дошёл на %.1f, %s", d, e.State().Error)
	}
	s.resets = 0
	st := run(t, s, e, func(x State) bool { return x.Cycles >= 4 })
	if st.Error != "" || st.Cycles < 4 || s.resets != 1 {
		t.Errorf("кругов %d, ресетов %d, %s %v", st.Cycles, s.resets, st.Error, st.Log)
	}
}

// Один этап переписывается, остальные остаются прежними.
func TestRedoStage(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	s.walls = true
	e, err := recorded(t, s, turnedWalk)
	if err != nil {
		t.Fatal(err)
	}
	backs(t, s, e, func() error { return e.RecordBack("Сосны") }, home3)
	before, _ := e.store.route(e.store.backs()["Сосны"].ID)
	backs(t, s, e, func() error { return e.Redo(stCannon, "Сосны") }, map[int]func(time.Duration) map[Key]bool{4: func(d time.Duration) map[Key]bool {
		m := home3[4](d)
		m[KeyF1] = d > 6*time.Second && d < 6100*time.Millisecond // отметил стенку по дороге
		return m
	}})
	after, _ := e.store.route(e.store.backs()["Сосны"].ID)
	if before.PartMs != after.PartMs || before.ID == after.ID || !slices.ContainsFunc(after.Events, func(v Event) bool { return v.Key == KeyWall }) {
		t.Errorf("переписалось не то: %+v", after)
	}
	backs(t, s, e, func() error { return e.Redo(stWall, "Сосны") }, home3)
	if last, _ := e.store.route(e.store.backs()["Сосны"].ID); len(last.Events) != len(after.Events) {
		t.Error("второй кусок пропал")
	}
	for n := stOut; n <= stHome; n++ {
		if err := e.TryStage(n, "Сосны"); err != nil {
			t.Fatal(err)
		}
		e.Wait()
		if st := e.State(); st.Error != "" || st.LastAt != n {
			t.Errorf("этап %d: %+v", n, st)
		}
	}
	// остановка посреди дороги предлагает переписать этот этап
	if err := e.TryStage(stCannon, "Сосны"); err != nil {
		t.Fatal(err)
	}
	for e.State().At != stCannon {
		time.Sleep(20 * time.Microsecond)
	}
	e.Stop()
	e.Wait()
	if st := e.State(); st.Last != "stopped" || st.LastAt != stCannon || st.LastName != "Сосны" {
		t.Errorf("после остановки: %+v", st)
	}
}

// Всё с нуля за один проход: от улья к пушке, на поле, в угол поля, назад к пушке и к улью.
func TestRecordAll(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	s.walls = true
	e, err := recorded(t, s, turnedWalk)
	if err != nil {
		t.Fatal(err)
	}
	all := map[int]func(time.Duration) map[Key]bool{1: side(40), 2: turnedWalk, 3: home3[3], 4: home3[4], 5: home3[5]}
	backs(t, s, e, func() error { return e.RecordAll("Розы", true) }, all)
	if len(e.store.roads()) != 1 || len(e.store.fields()) != 2 || len(e.store.backs()) != 1 || len(e.store.homes()) != 1 || e.Config().Field != "Розы" {
		t.Fatalf("%+v %+v", e.store.routes(), e.Config())
	}
	s.resets, s.bag = 0, 0
	if st := run(t, s, e, func(x State) bool { return x.Cycles >= 3 }); st.Error != "" || st.Cycles < 3 || s.resets != 1 {
		t.Fatalf("ресетов %d, %+v", s.resets, st)
	}
	field := map[int]func(time.Duration) map[Key]bool{2: turnedWalk, 3: home3[3], 4: home3[4]}
	home := e.store.homes()[1].ID
	backs(t, s, e, func() error { return e.RecordAll("Сосны", false) }, field)
	if e.store.homes()[1].ID != home || len(e.store.backs()) != 2 || e.Config().Field != "Розы" {
		t.Errorf("%+v", e.Config())
	}
}

// С поля персонаж проскакивает угол у пушки и застревает в щели между столбом улья и стенкой.
func TestSlipOut(t *testing.T) {
	for _, c := range []struct {
		name string
		z    float64
	}{{"в щели", 33.4}, {"в самом углу", 29.9}} {
		s := newSim()
		e := newEngine(s, Store{t.TempDir()})
		s.boxes = []rock{{42, 0, 60, 60, false}, {10, 30, 41.5, 60, false}, {41.5, 33.5, 42, 60, false}}
		s.x, s.z = 41.9, c.z
		if err := e.slipOut(); err != nil {
			t.Fatal(err)
		}
		if s.x < 41 || s.z > 30 || s.z < 28 {
			t.Errorf("%s: стоит в %.1f %.1f, %v", c.name, s.x, s.z, e.State().Log)
		}
	}
}

//go:build kit

package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	bss "flozmacro/world"
)

// Настоящий макрос на карте с настоящими стенками, высотами и пушкой (папка world). Земля, меню и улей рисует обычная
// симуляция, а ходит, падает и летает персонаж по модели.
//
// BSS_WORLD=путь берёт другую карту, например прочитанную из файла Roblox Studio.

const (
	worldR = 5000 // место карты в симуляции: подальше от её собственных стенок
	hiveA  = -23  // улей в симуляции всегда на z = 0
)

type trod struct {
	at   bss.Vec
	ms   int
	wall string
}

type onMap struct {
	s        *sim
	w        *bss.World
	b        *bss.Body
	hive     bss.Vec
	corner   bss.Vec
	last     time.Time
	space    bool
	e        bool
	dead     bool
	spawnYaw float64 // куда смотрит тот, кто появился без улья
	path     []trod  // где был, раз в 100 мс
	fast     float64 // во сколько раз скорость не та, что в меню; 0 — та
	kicks    []kick  // толчки: сдвигают персонажа, когда он стоит на земле
	drops    int     // сколько раз падал с высоты больше прыжка
}

func bssWorld(t testing.TB) *bss.World {
	p := os.Getenv("BSS_WORLD")
	if p == "" {
		return drawnWorld(t)
	}
	return loadWorld(t, p)
}

// drawnWorld — всегда нарисованная карта: проверка, где важны сантиметры, не должна зависеть от того, какая под рукой.
func drawnWorld(t testing.TB) *bss.World { return loadWorld(t, "../world/data/pine.json") }

func loadWorld(t testing.TB, p string) *bss.World {
	w, err := bss.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// settle ставит симуляцию на карту: персонаж у улья hive.
func settle(t testing.TB, s *sim, w *bss.World, hive int) *onMap {
	_, ok1 := w.Place("hive", strconv.Itoa(hive))
	_, ok2 := w.Place("corner", bss.Corner)
	if !ok1 || !ok2 {
		t.Fatal("на карте нет улья или угла у пушки")
	}
	return settleQuiet(s, w, hive)
}

func settleQuiet(s *sim, w *bss.World, hive int) *onMap {
	h, _ := w.Place("hive", strconv.Itoa(hive))
	c, _ := w.Place("corner", bss.Corner)
	m := &onMap{s: s, w: w, b: bss.NewBody(w, h.At.R, h.At.A, h.At.H+1), hive: h.At, corner: c.At}
	s.hx = worldR + h.At.R
	s.cx, s.cz, s.reach = worldR+w.Cannon.At.R, w.Cannon.At.A-hiveA, w.Cannon.Reach
	s.boxes = []rock{{math.Inf(-1), math.Inf(-1), math.Inf(1), math.Inf(1), false}} // сама симуляция персонажа не двигает
	if p, ok := w.Place("field", "Pine Tree"); ok {
		s.fx, s.fz = worldR+p.At.R, p.At.A-hiveA
	}
	spy := s.spy
	s.spy = func() {
		if spy != nil {
			spy()
		}
		m.step()
	}
	m.show()
	return m
}

func (m *onMap) put(at bss.Vec) {
	defer m.s.lock()()
	m.b.Put(at.R, at.A, at.H+1)
	m.show()
}

// snapshot кладёт макросу снимок угла у пушки, как после записи дороги, и дальше вид зависит от места.
func (m *onMap) snapshot(st Store, road string) error {
	s, was := m.s, m.b.At
	s.sight = func() float64 { // в самом углу вид похож почти весь, в щели за столбом на 70%, дальше почти не похож
		return min(.9, sightLoss*math.Hypot(s.x-worldR-m.corner.R, s.z+hiveA-m.corner.A))
	}
	m.put(m.corner)
	defer m.put(was)
	size, _ := s.Window()
	img, err := s.Capture(image.Rectangle{Max: size})
	if err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(st.dir, cornerShot(road)))
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

const sightLoss = .08 // за студ, по снимкам из игры: 3,5 студа мимо угла это 68–77%

func (m *onMap) show() { m.s.x, m.s.z = worldR+m.b.At.R, m.b.At.A-hiveA }

func (m *onMap) step() {
	s, b := m.s, m.b
	d := 5 * time.Millisecond
	if !m.last.IsZero() {
		d = min(s.now.Sub(m.last), 5*time.Millisecond)
	}
	m.last = s.now
	if !s.dead.IsZero() {
		m.dead = true
		return
	}
	if m.dead {
		m.dead = false
		if b.Put(m.hive.R, m.hive.A, m.hive.H+1); s.homeless {
			b.Put(-87, -82, 1.5)
			s.yaw = m.spawnYaw
		}
	}
	if !s.flying.IsZero() && !b.Flying() && !b.Fire() { // E сработала у пушки
		s.flying = time.Time{}
	}
	if s.down[KeySpace] && !m.space || s.down[KeySpace] && !b.Air && !b.Flying() {
		b.Leap()
	}
	m.space = s.down[KeySpace]
	if e := s.down[KeyE]; e != m.e { // жёлтая и синяя пушки и порталы
		if m.e = e; e && s.flying.IsZero() && b.Fire() {
			s.flying = s.now.Add(time.Millisecond)
		}
		for _, p := range [][2]bss.Vec{{{R: -525.5, A: -242}, {R: 81.7, A: 26.2, H: 38}}, {{R: 156.5, A: -167.3, H: 16.4}, {R: -515.3, A: -333.7, H: 141}}} {
			if e && b.At.Flat(p[0]) < 14 && math.Abs(b.At.H-p[0].H) < 8 && !b.Flying() {
				b.Put(p[1].R, p[1].A, p[1].H)
			}
		}
	}
	var f, r float64
	for k, v := range map[Key][2]float64{KeyW: {1, 0}, KeyS: {-1, 0}, KeyD: {0, 1}, KeyA: {0, -1}} {
		if s.down[k] {
			f, r = f+v[0], r+v[1]
		}
	}
	if n := math.Hypot(f, r); n > 0 {
		v := 28 * d.Seconds() / n * level(s.hasty()).speed()
		if s.now.Before(s.drag) {
			v *= .25
		}
		f, r = f*v, r*v
	}
	if m.fast > 0 {
		f, r = f*m.fast, r*m.fast
	}
	if len(m.kicks) > 0 && s.now.Sub(s.from) > m.kicks[0].at && !b.Air && !b.Flying() {
		for range 20 { // толчок не проносит сквозь стенки
			b.Walk(m.kicks[0].r/20, m.kicks[0].a/20, 0)
		}
		m.kicks = m.kicks[1:]
	}
	sin, cos := math.Sincos(s.yaw)
	air := b.Air
	b.Walk(f*sin+r*cos, f*cos-r*sin, d.Seconds())
	if air && !b.Air && b.Drop > 16 {
		m.drops++
	}
	if !s.flying.IsZero() {
		if s.flying = s.now.Add(time.Millisecond); !b.Flying() {
			s.flying = time.Time{}
		}
	}
	m.show()
	if n := int(s.now.Sub(s.from).Milliseconds()); len(m.path) == 0 || n-m.path[len(m.path)-1].ms >= 100 {
		wall := ""
		if b.Wall && b.Hit != nil {
			wall = b.Hit.Name
		}
		m.path = append(m.path, trod{b.At, n, wall})
	}
}

func (m *onMap) at() bss.Vec { defer m.s.lock()(); return m.b.At }

// tell печатает путь: где свернул и во что упирался.
func (m *onMap) tell(t *testing.T) {
	defer m.s.lock()()
	was := ""
	for i, p := range m.path {
		if p.wall != was || i%20 == 0 || os.Getenv("FINE") != "" {
			t.Logf("%6d мс  %7.1f %7.1f %5.1f  %s", p.ms, p.at.R, p.at.A, p.at.H, p.wall)
		}
		was = p.wall
	}
}

// onRoad проводит макрос по одной дороге на карте. learnt — что он уже помнит об упорах (упоры.json).
func onRoad(t *testing.T, w *bss.World, r *Route, set func(*sim, *rand.Rand), learnt string) {
	wr := &bss.Road{ID: r.ID, Name: r.Name, Hive: r.Hive, Back: r.Back}
	probe, ok := w.Try(wr, nil) // пустая дорога: только узнать, откуда и куда
	if !ok {
		t.Skip("этого места на карте ещё нет")
	}
	s := newSim()
	rnd := rand.New(rand.NewPCG(1, uint64(r.Ms)))
	set(s, rnd)
	s.from = s.now
	m := settle(t, s, w, max(1, r.Hive))
	m.put(probe.From)
	dir := t.TempDir()
	if learnt != "" {
		if err := os.WriteFile(filepath.Join(dir, "упоры.json"), []byte(learnt), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := newEngine(s, Store{dir})
	e.pace()
	if len(r.Part) > 0 {
		if err := e.play(partRoute(r)); err != nil {
			t.Fatal("в угол поля:", err)
		}
	}
	err := e.play(r)
	if err == nil {
		err = e.sleep(600 * time.Millisecond)
	}
	eps := probe.Eps + 1
	if s.lag != nil {
		eps += 5
	}
	if at := m.at(); err != nil || at.Flat(probe.Want) > eps || math.Abs(at.H-probe.Want.H) > 3 {
		t.Errorf("%s улей %d: пришёл в %.1f, надо в %.1f, застрял %d, %v", r.Name, r.Hive, at, probe.Want, e.State().Stuck, err)
		m.tell(t)
	}
}

// Записанные дороги проигрывает сам макрос, а не проверка карты: с обходом препятствий, при любой скорости и с лагами.
func TestWorldRoads(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	w := bssWorld(t)
	for _, r := range realRoads(t) {
		if (r.Name == "Mountain Top" || r.Name == "Blue Flower") && os.Getenv("BSS_WORLD") == "" {
			continue // этих мест в модели по записям ещё нет
		}
		for name, set := range weathers {
			t.Run(fmt.Sprint(r.ID, " ", name), func(t *testing.T) { t.Parallel(); onRoad(t, w, r, set, "") })
		}
	}
}

// Целый круг Pine Tree от каждого улья: угол, пушка, полёт, поле, красный коридор, угол, улей. Без лишних ресетов.
func TestWorldCircle(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for hive := 1; hive <= 6; hive++ {
		t.Run(strconv.Itoa(hive), func(t *testing.T) { t.Parallel(); circles(t, w, hive, "") })
	}
}

// Дорога домой, которую построила сама модель (go run ./world/way), в руках у настоящего макроса.
func TestWorldOwnWay(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	w := bssWorld(t)
	b, err := os.ReadFile("../world/data/way-pine.json")
	if err != nil {
		t.Fatal(err)
	}
	r := new(Route)
	if err := json.Unmarshal(b, r); err != nil {
		t.Fatal(err)
	}
	for name, set := range weathers {
		t.Run(name, func(t *testing.T) { t.Parallel(); onRoad(t, w, r, set, "") })
	}
	for _, hive := range []int{1, 6} {
		t.Run(fmt.Sprint("круги ", hive), func(t *testing.T) { t.Parallel(); circles(t, w, hive, "", b) })
	}
}

// circles: extra — дороги, которые заменяют записанные.
func circles(t *testing.T, w *bss.World, hive int, learnt string, extra ...[]byte) {
	circlesWith(t, w, hive, learnt, nil, extra...)
}

func circlesWith(t *testing.T, w *bss.World, hive int, learnt string, set func(*sim), extra ...[]byte) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "маршруты"), 0o755); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("testdata/roads/*.json")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "маршруты", filepath.Base(f)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, b := range extra {
		var r Route
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		if _, err := (Store{dir}).put(&r, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if learnt != "" {
		if err := os.WriteFile(filepath.Join(dir, "упоры.json"), []byte(learnt), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := newSim()
	s.from, s.sellSec = s.now, 5
	m := settle(t, s, w, hive)
	e := newEngine(s, Store{dir})
	for _, r := range e.store.fields() {
		if r.Name == "Pine Tree" {
			cfg := e.Config()
			cfg.Hive, cfg.Field, cfg.Many, cfg.Routes = hive, r.Name, false, []string{r.ID}
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := m.snapshot(e.store, fmt.Sprintf("Улей %d", hive)); err != nil {
		t.Fatal(err)
	}
	if set != nil {
		set(s)
	}
	st := run(t, s, e, func(x State) bool { return x.Cycles >= 3 })
	if st.Cycles < 3 || st.Error != "" || s.resets > 2 || s.lost > 0 { // с пустым рюкзаком лишний ресет стоит секунд 20, а с полным всей пыльцы
		t.Errorf("кругов %d, ресетов %d, ошибка %q\n%v", st.Cycles, s.resets, st.Error, st.Log)
		m.tell(t)
	}
	t.Logf("кругов %d, ресетов %d, застреваний %d, на поле %v", st.Cycles, s.resets, st.Stuck, s.onField)
}

// С тем же файлом упоров, что получился в игре, макрос 0.15.16 в игре потерял дорогу с Pine Tree.
func TestWorldLearned(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	b, err := os.ReadFile("testdata/roads/1798315281435.json")
	if err != nil {
		t.Fatal(err)
	}
	r := new(Route)
	if err := json.Unmarshal(b, r); err != nil {
		t.Fatal(err)
	}
	for name, set := range map[string]func(*sim, *rand.Rand){
		"29": func(*sim, *rand.Rand) {}, "33": func(s *sim, _ *rand.Rand) { s.haste = func(time.Duration) int { return 1 } },
		"33 потом 29": func(s *sim, _ *rand.Rand) {
			s.menuLag = 400 * time.Millisecond
			s.haste = func(d time.Duration) int {
				if d < 23*time.Second {
					return 1
				}
				return 0
			}
		},
		"гладкий коридор": func(s *sim, _ *rand.Rand) { // на красном полу одного цвета ходьбы почти не видно
			s.plain = func(x, z float64) bool { a := z + hiveA; return a > -410 && a < -300 }
		},
		"скачет": jumpy(400 * time.Millisecond), "лаги": weathers["лаги"],
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			onRoad(t, w, r, set, savedWalls)
		})
	}
	t.Run("круги", func(t *testing.T) { t.Parallel(); circles(t, w, 6, savedWalls) })
}

// savedWalls — упоры.json после настоящего прогона 0.15.16.
const savedWalls = `{"1798315281433":{"walls":null},"1798315281435":{"walls":[{"leg":4,"ms":11022},{"leg":19,"ms":35107}]},"1798315281435-поле":{"walls":null}}`

// Круги Pine Tree, когда в красном коридоре стоит то, чего при записи не было.
func TestWorldBlocked(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for name, b := range map[string][6]float64{ // от и до: вправо, вперёд, вверх
		"камень посреди коридора": {130, 146, -380, -372, 0, 80},
		"столбик": {137, 139, -380, -378, 0, 80},
		"коридор перегорожен наполовину": {134, 154, -350, -346, 0, 80},
		"низкий забор поперёк":           {121, 154, -360, -359, 0, 46},
		"камень у выхода с поля":         {140, 160, -478, -470, 60, 80},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := &bss.World{Floor: w.Floor, Parts: append(slices.Clone(w.Parts), bss.Part{Name: "помеха", Shape: "block",
				At:   bss.Vec{R: (b[0] + b[1]) / 2, A: (b[2] + b[3]) / 2, H: (b[4] + b[5]) / 2},
				Size: [3]float64{b[1] - b[0], b[5] - b[4], b[3] - b[2]}, Axes: [3]bss.Vec{{R: 1}, {H: 1}, {A: 1}}}), Places: w.Places, Known: w.Known, Cannon: w.Cannon}
			if err := x.Build(); err != nil {
				t.Fatal(err)
			}
			circles(t, x, 3, "")
		})
	}
}

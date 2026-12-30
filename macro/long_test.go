//go:build kit

package main

import (
	"fmt"
	"image"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	bss "flozmacro/world"
)

// storm — всё, что за долгую работу бывает в игре: Haste прыгает, компьютер задумывается, мобы толкают, игроки стоят
// на дороге, персонаж погибает, поверх игры открывают другое окно.
type storm struct {
	e       *Engine
	m       *onMap
	rnd     *rand.Rand
	t       *testing.T
	calm    float64 // во сколько раз реже всё это случается
	levels  []hasteAt
	turnAt  time.Time
	shoveAt time.Time
	shove   [2]float64
	shoving time.Time
	manAt   time.Time
	man     rock
	manTill time.Time
	dieAt   time.Time
	dies    time.Duration // как часто погибает
	awayAt  time.Time
	lie     []lying
	lieAt   time.Time
	got     int
	notes   []string // что и когда случилось
	posAt   time.Time
	landAt  time.Time
	slip    float64 // на поле настоящая скорость бывает на столько не та, что в меню: 0.3
	slipAt  time.Time
	ratio   float64
	post    spotXY // свой спринклер
	posted  bool
	guests  []spotXY // чужие спринклеры, их ставят, забирают и переставляют
	guestAt time.Time
}

type hasteAt struct {
	at    time.Time
	level int
}

func (w *storm) tell(format string, a ...any) {
	at := w.m.b.At
	w.notes = append(w.notes, w.m.s.now.Format("2006-01-02 15:04:05  ")+"     ~ "+fmt.Sprintf(format, a...)+fmt.Sprintf(" (%.0f %.0f %.0f)", at.R, at.A, at.H))
}

func (w *storm) in(mean time.Duration) time.Time {
	return w.m.s.now.Add(time.Duration(w.rnd.ExpFloat64() * float64(mean) * w.calm))
}

func newStorm(t *testing.T, m *onMap, seed uint64, calm float64) *storm {
	w := &storm{m: m, rnd: rand.New(rand.NewPCG(seed, 9)), t: t, calm: calm, dies: 40 * time.Minute}
	if d, err := time.ParseDuration(os.Getenv("LONGDIES")); err == nil {
		w.dies = d
	}
	w.slip, _ = strconv.ParseFloat(os.Getenv("LONGSLIP"), 64)
	n, _ := strconv.Atoi(os.Getenv("LONGGUESTS"))
	w.guests = make([]spotXY, n)
	s := m.s
	w.turnAt, w.shoveAt, w.manAt, w.dieAt, w.awayAt = s.now, w.in(time.Minute), w.in(time.Minute), w.in(w.dies), w.in(2*time.Hour)
	w.levels = []hasteAt{{s.now, 0}}
	s.menuLag = 260 * time.Millisecond
	s.haste = func(d time.Duration) int {
		at := s.from.Add(d)
		for i := len(w.levels) - 1; i >= 0; i-- {
			if !w.levels[i].at.After(at) {
				return w.levels[i].level
			}
		}
		return w.levels[0].level
	}
	s.lag = func(shot bool) time.Duration {
		switch {
		case w.rnd.IntN(25000) == 0:
			w.tell("компьютер замер на секунду с лишним")
			return 1300 * time.Millisecond
		case w.rnd.IntN(2500) == 0:
			return 250 * time.Millisecond
		case shot:
			return time.Duration(8+w.rnd.IntN(14)) * time.Millisecond
		}
		return time.Duration(w.rnd.IntN(3)) * time.Millisecond
	}
	walk := s.spy
	s.spy = func() {
		was := m.b.At
		walk()
		w.step(was)
	}
	return w
}

func (w *storm) step(was bss.Vec) {
	s, b := w.m.s, w.m.b
	now := s.now
	if now.After(w.posAt) {
		w.posAt = now.Add(500 * time.Millisecond)
		keys := ""
		for _, k := range []Key{KeyW, KeyA, KeyS, KeyD, KeySpace, KeyE} {
			if s.down[k] {
				keys += string(k) + " "
			}
		}
		wall := ""
		if b.Wall && b.Hit != nil {
			wall = b.Hit.Name
		}
		if w.man.has(b.At.R+.3, b.At.A) || w.man.has(b.At.R-.3, b.At.A) || w.man.has(b.At.R, b.At.A+.3) || w.man.has(b.At.R, b.At.A-.3) {
			wall += " ИГРОК"
		}
		if w.e != nil { // а где персонаж, по мнению макроса
			if at, _, _, ok := w.e.here.now(); ok {
				wall += fmt.Sprintf(" [%.0f %.0f]", at.x, at.y)
			}
		}
		w.notes = append(w.notes, fmt.Sprintf("%s     · %6.1f %6.1f %5.1f  %s %d° x%d %s", now.Format("2006-01-02 15:04:05  "), b.At.R, b.At.A, b.At.H, keys, int(math.Round(s.yaw*180/math.Pi)), w.levels[len(w.levels)-1].level, wall))
	}
	if !now.Before(w.turnAt) { // Haste копится по одному и пропадает весь сразу
		w.turnAt = now.Add(time.Duration(1000+w.rnd.IntN(9000)) * time.Millisecond)
		n := w.levels[len(w.levels)-1].level
		switch w.rnd.IntN(5) {
		case 0:
			n = 0
		case 1:
		default:
			n = min(10, n+1+w.rnd.IntN(2))
		}
		if w.levels = append(w.levels, hasteAt{now, n}); len(w.levels) > 40 {
			w.levels = append(w.levels[:0], w.levels[20:]...)
		}
	}
	if s.bag < 0.01 && s.making && s.balloon == 0 && s.tail == 0 {
		s.balloon = 5 + w.rnd.Float64()*60
	}
	if s.down[slotKey(1)] {
		w.posted, w.post = true, spotXY{s.x, s.z}
	}
	if !s.dead.IsZero() || b.Flying() {
		w.posted = false // спринклер остаётся на месте, даже если персонаж ненадолго вышел с поля
		w.man = rock{}
		return
	}
	for k := range 4 { // человек на дороге не пускает
		_ = k
		if w.man.has(b.At.R, b.At.A) && !w.man.has(was.R, was.A) {
			switch {
			case !w.man.has(b.At.R, was.A):
				b.At.A = was.A
			case !w.man.has(was.R, b.At.A):
				b.At.R = was.R
			default:
				b.At.R, b.At.A = was.R, was.A
			}
			s.bumps++
			w.m.show()
		}
	}
	if now.After(w.manTill) {
		w.man = rock{}
	}
	dr, da := b.At.R-was.R, b.At.A-was.A
	if v := math.Hypot(dr, da); now.After(w.manAt) && v > .05 && v < 1 {
		w.manAt = w.in(80 * time.Second)
		far := 6 + w.rnd.Float64()*10
		r, a, wide := b.At.R+dr/v*far, b.At.A+da/v*far, .8+w.rnd.Float64()*1.5
		w.man, w.manTill = rock{r - wide, a - wide, r + wide, a + wide, false}, now.Add(time.Duration(2+w.rnd.IntN(9))*time.Second)
		w.tell("на дороге встал игрок, %.1f в ширину", wide*2)
	}
	if now.After(w.shoveAt) {
		w.shoveAt = w.in(70 * time.Second)
		x, l := w.rnd.Float64()*2*math.Pi, 1+w.rnd.Float64()*4
		w.shove, w.shoving = [2]float64{math.Cos(x) * l / 30, math.Sin(x) * l / 30}, now.Add(150*time.Millisecond)
		w.tell("толкнули на %.1f", l)
	}
	if now.Before(w.shoving) {
		b.Walk(w.shove[0], w.shove[1], 0)
		w.m.show()
	}
	if !s.inField() || b.Air {
		w.landAt = now
	}
	if w.m.fast = 1; w.slip > 0 {
		w.slips(now)
	}
	if now.After(w.dieAt) && now.Sub(w.landAt) > 10*time.Second {
		w.dieAt = w.in(w.dies)
		s.dead = now.Add(5 * time.Second)
		w.lie = nil
		w.tell("погиб на поле")
	}
	if now.After(w.awayAt) {
		w.awayAt = w.in(2 * time.Hour)
		s.unfocusedTill = now.Add(time.Duration(2+w.rnd.IntN(8)) * time.Second)
		for k := range s.down {
			s.down[k] = false
		}
		w.tell("открыли другое окно")
	}
	if s.inField() {
		if now.After(w.lieAt) { // токены падают вокруг персонажа
			w.lieAt = now.Add(time.Duration(400+w.rnd.IntN(1000)) * time.Millisecond)
			k := w.rnd.IntN(17)
			x, z := s.x+w.rnd.Float64()*44-22, s.z+w.rnd.Float64()*44-22
			if math.Abs(x-s.fx) < 43 && math.Abs(z-s.fz) < 58 {
				w.lie = append(w.lie, lying{kind: k, x: x, z: z, until: now.Add(tokenKinds[k].life)})
			}
		}
		keep := w.lie[:0]
		for _, l := range w.lie {
			if math.Hypot(l.x-s.x, l.z-s.z) < 3 {
				w.got++
			} else if now.Before(l.until) {
				keep = append(keep, l)
			}
		}
		w.lie = keep
	}
}

// guestsLast — столько в среднем стоит чужой спринклер.
const guestsLast = 2 * time.Minute

// slips сбивает счёт шагов на поле, как в настоящей игре: 27 декабря за 6 минут на Pine Tree он ушёл на 30-50 студов.
func (w *storm) slips(now time.Time) {
	s := w.m.s
	if !s.inField() {
		w.ratio = 1
		return
	}
	if now.After(w.guestAt) && len(w.guests) > 0 {
		w.guestAt = w.in(guestsLast / time.Duration(len(w.guests)))
		w.guests[w.rnd.IntN(len(w.guests))] = spotXY{w.post.x + w.rnd.Float64()*80 - 40, w.post.y + w.rnd.Float64()*60 - 30}
	}
	if now.After(w.slipAt) {
		w.slipAt = now.Add(time.Duration(500+w.rnd.IntN(2500)) * time.Millisecond)
		if w.ratio = 1; w.rnd.IntN(3) > 0 {
			w.ratio += (w.rnd.Float64()*2 - 1) * w.slip
		}
	}
	if now.Sub(w.landAt) > time.Second {
		w.m.fast = w.ratio
	}
}

// sees — спринклер, как его видно на настоящих снимках: в четырёх случаях из десяти.
func (w *storm) sees(_ *image.RGBA, l lens) (out []spotXY) {
	defer w.m.s.lock()()
	s := w.m.s
	for i, p := range append([]spotXY{w.post}, w.guests...) {
		r, a := spinBy(p.x-s.x, p.y-s.z, -s.yaw)
		x, y := l.screen(r, a, postHigh)
		if (i > 0 || w.posted) && p != (spotXY{}) && w.rnd.Float64() < .4 && math.Hypot(r, a) < postFar && image.Pt(int(x), int(y)).In(image.Rectangle{Max: l.size}) && !covered(l.size, x, y) {
			out = append(out, spotXY{r + w.rnd.NormFloat64()*.4, a + w.rnd.NormFloat64()*.4})
		}
	}
	return
}

// find — вместо нейросети.
func (w *storm) find(p snap) (out []token, err error) {
	defer w.m.s.lock()()
	s, l := w.m.s, lens{p.eye.size, p.eye.pitch}
	for _, q := range w.lie {
		if w.rnd.Float64() < .15 {
			continue
		}
		r, a := spinBy(q.x-s.x, q.z-s.z, -s.yaw)
		x, y := l.screen(r, a, tokHigh)
		x, y = x+w.rnd.NormFloat64()*3, y+w.rnd.NormFloat64()*3
		if a < -28 || !image.Pt(int(x), int(y)).In(p.at) || covered(l.size, x, y) {
			continue
		}
		out = append(out, token{q.kind, .8, image.Rect(int(x)-15, int(y)-15, int(x)+15, int(y)+15), nil})
	}
	return out, nil
}

// TestLong — много часов кругов Pine Tree подряд. LONG=сколько часов, LONGSEED=с какого случая, LONGCALM=во сколько раз
// спокойнее, LONGDIES=как часто погибает (1m), LONGSLIP=.3 — счёт шагов на поле сбивается, LONGPOST=1 — видно спринклер, LONGGUESTS=3 — и чужие спринклеры, OUT=куда положить журналы. Без LONG проходит полчаса.
func TestLong(t *testing.T) {
	t.Parallel()
	hours, err := strconv.ParseFloat(os.Getenv("LONG"), 64)
	if err != nil {
		hours = .5
	}
	seed, _ := strconv.Atoi(os.Getenv("LONGSEED"))
	calm, err := strconv.ParseFloat(os.Getenv("LONGCALM"), 64)
	if err != nil {
		calm = 1
	}
	hive := seed%6 + 1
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
	s := newSim()
	s.from, s.sellSec, s.wild = s.now, 6, true
	m := settle(t, s, bssWorld(t), hive)
	w := newStorm(t, m, uint64(seed), calm)
	if f := os.Getenv("LONGFIELD"); f != "" {
		p, _ := bssWorld(t).Place("field", f)
		s.within = func() bool {
			at := m.b.At
			return at.R > p.Box[0]-6 && at.R < p.Box[2]+6 && at.A > p.Box[1]-6 && at.A < p.Box[3]+6 && math.Abs(at.H-p.At.H) < 12
		}
	}
	e := newEngine(s, Store{dir})
	w.e = e
	if os.Getenv("LONGPOST") != "" {
		e.posts = w.sees
	}
	e.finder, e.finderNow, e.finderTook, e.finderRest = w.find, true, 60*time.Millisecond, 40*time.Millisecond
	field, queue := "Pine Tree", []string{}
	if f := os.Getenv("LONGFIELD"); f != "" {
		field = f
	}
	for _, f := range strings.Split(os.Getenv("LONGQUEUE"), ",") { // несколько полей по очереди
		for _, r := range e.store.fields() {
			if r.Name == f {
				queue = append(queue, r.ID)
			}
		}
	}
	for _, r := range e.store.fields() {
		if r.Name == field {
			cfg := e.Config()
			cfg.Hive, cfg.Field, cfg.Many, cfg.Routes, cfg.Learn = hive, r.Name, false, []string{r.ID}, "off"
			if len(queue) > 0 {
				cfg.Many, cfg.Routes = true, queue
			}
			if n, err := strconv.Atoi(os.Getenv("LONGMIN")); err == nil {
				cfg.MaxMin = n
			}
			if w.slip > 0 { // как в записи
				cfg.TokenCam = false
			}
			if seed%4 == 3 {
				cfg.Pattern = "smart"
			}
			if seed%2 == 0 { // на поле недолго: дорог за тот же час больше
				cfg.BagFull = 40
			}
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := m.snapshot(e.store, fmt.Sprintf("Улей %d", hive)); err != nil {
		t.Fatal(err)
	}
	begin, last, heap := s.now, s.now, []uint64{}
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	for e.State().Mode == "run" {
		time.Sleep(5 * time.Millisecond)
		now := s.Now()
		if now.Sub(last) > time.Hour {
			last = now
			runtime.GC()
			var x runtime.MemStats
			runtime.ReadMemStats(&x)
			heap = append(heap, x.HeapAlloc>>10)
		}
		s.mu.Lock()
		if len(m.path) > 3000 {
			m.path = append(m.path[:0], m.path[2000:]...)
		}
		s.mu.Unlock()
		if now.Sub(begin).Hours() > hours {
			break
		}
	}
	e.Stop()
	e.Wait()
	st := e.State()
	log, _ := os.ReadFile(filepath.Join(dir, "журнал.txt"))
	all := s.now.Sub(begin)
	text := string(log)
	t.Logf("случай %d, улей %d: %.1f ч, кругов %d, ресетов %d, застреваний %d, на поле %.0f%%, токенов %d, рюкзаков сдал %.1f, потерял %.1f, падал %d, память %v КБ, ошибка %q",
		seed, hive, all.Hours(), st.Cycles, s.resets, st.Stuck, 100*s.onField.Seconds()/all.Seconds(), w.got, s.sold, s.lost, m.drops, heap, st.Error)
	if out := os.Getenv("OUT"); out != "" {
		lines := append(strings.Split(strings.TrimSpace(text), "\n"), w.notes...)
		sortLines(lines)
		os.MkdirAll(out, 0o755)
		os.WriteFile(filepath.Join(out, fmt.Sprintf("%d.txt", seed)), []byte(strings.Join(lines, "\n")), 0o644)
		var sizes []string
		filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
			if err == nil && !i.IsDir() && i.Size() > 50000 {
				sizes = append(sizes, fmt.Sprintf("%s %d КБ", filepath.Base(p), i.Size()>>10))
			}
			return nil
		})
		t.Log(sizes)
	}
	if st.Error != "" {
		t.Error(st.Error)
	}
}

// sortLines ставит события по времени, не меняя порядка внутри секунды.
func sortLines(l []string) {
	stamp := func(x string) string {
		if len(x) > 19 {
			return x[:19]
		}
		return x
	}
	was := ""
	key := make(map[int]string, len(l))
	for i, x := range l {
		if len(x) > 19 && x[4] == '-' {
			was = stamp(x)
		}
		key[i] = was
	}
	idx := make([]int, len(l))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return strings.Compare(key[a], key[b]) })
	out := make([]string, len(l))
	for i, j := range idx {
		out[i] = l[j]
	}
	copy(l, out)
}

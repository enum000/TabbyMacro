//go:build kit

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	bss "flozmacro/world"
)

// Случайные круги Pine Tree: лаги, скачки скорости, толчки, камни, гладкий пол, неточная карта. Каждый случай задан
// номером и повторяется. BSS_FUZZ=300 — сколько случаев, BSS_CASE=17 — один случай с подробностями,
// BSS_WITHOUT=лаги,камень — то же без части бед, BSS_ROAD=путь — своя дорога вместо записанной.

type trouble struct {
	n       int
	hive    int
	without map[string]bool
}

func (c trouble) rnd(what string) *rand.Rand { // у каждой беды свои случайные числа: одну убрали, другие не изменились
	h := uint64(14695981039346656037)
	for _, b := range []byte(what) {
		h = (h ^ uint64(b)) * 1099511628211
	}
	return rand.New(rand.NewPCG(uint64(c.n), h))
}

func (c trouble) has(what string, chance float64) (*rand.Rand, bool) {
	r := c.rnd(what)
	return r, r.Float64() < chance && !c.without[what]
}

var troubles = []string{"скорость", "Haste", "лаги", "толчки", "камень", "гладко", "карта", "память Floz"}

type outcome struct {
	c      trouble
	what   []string // какие беды были
	resets int      // лишние
	cycles int
	stuck  int
	err    string
	log    []string
	path   []trod
}

func (o outcome) bad() bool { return o.resets > 0 || o.cycles < 2 || o.err != "" }

// kind — на каком этапе и после чего случился первый лишний ресет.
func (o outcome) kind() string {
	stage, last := "", ""
	for i, l := range o.log {
		_, l, _ = strings.Cut(l, "  ")
		if i > 3 && (strings.Contains(l, "Возвращаюсь к улью") || strings.Contains(l, "Делаю ресет")) {
			return stage + " | " + last
		}
		if strings.HasPrefix(l, "Этап") {
			stage, last = l[:len("Этап 1")], "дошёл не туда"
		} else {
			last = l
		}
	}
	return "без ресета: " + o.err
}

// seams — подпорки под стыками: сдвинутые детали расходятся, а щелей, в которые можно провалиться, в игре там нет.
var seams = []bss.Part{
	seam(-80, 176, -640, -606, 62.8), // поле и край карты
	seam(174, 262, -640, -606, 82),   // стена справа и край карты
	seam(121, 154, -426, -414, 60.5), // верх красного коридора
	seam(166, 186, -640, -462, 62.8), // поле и стена справа
	seam(156, 262, -480, -462, 62.8), // стена справа и верх справа от коридора
	seam(-80, 121, -426, -414, 62.5), // верхняя дорожка и коричневый блок
	seam(121, 154, -300, -284, 14.5), // его низ
}

func seam(r0, r1, a0, a1, top float64) bss.Part {
	return bss.Part{Name: "стык", Shape: "block", At: bss.Vec{R: (r0 + r1) / 2, A: (a0 + a1) / 2, H: top / 2},
		Size: [3]float64{r1 - r0, top, a1 - a0}, Axes: [3]bss.Vec{{R: 1}, {H: 1}, {A: 1}}}
}

// shaken двигает детали карты в пределах их ошибки. Карту, где не прошёл бы и записанный путь, не берём.
func shaken(w *bss.World, rnd *rand.Rand, back *bss.Road) *bss.World {
	for range 12 {
		x := &bss.World{Floor: w.Floor, Parts: slices.Clone(w.Parts), Places: w.Places, Known: w.Known, Cannon: w.Cannon}
		for i := range x.Parts {
			p := &x.Parts[i]
			if p.Name == "ульи" || p.Name == "столб за углом" || p.Name == "пандус к пушке" || p.Name == "площадка пушки, левый край" {
				continue
			}
			d := func() float64 { return (rnd.Float64()*2 - 1) * p.Err }
			p.At = p.At.Add(bss.Vec{R: d(), A: d(), H: d() / 2})
		}
		x.Parts = append(x.Parts, seams...)
		if x.Build() == nil {
			if o, ok := x.Try(back, nil); ok && o.OK() {
				return x
			}
		}
	}
	return w
}

func (c trouble) run(dir string, w *bss.World, extra []byte) (o outcome) {
	o.c = c
	os.MkdirAll(filepath.Join(dir, "маршруты"), 0o755)
	files, _ := filepath.Glob("testdata/roads/*.json")
	var back bss.Road // записанная дорога домой
	for _, f := range files {
		b, _ := os.ReadFile(f)
		os.WriteFile(filepath.Join(dir, "маршруты", filepath.Base(f)), b, 0o644)
		if strings.Contains(f, "1798315281435") {
			json.Unmarshal(b, &back)
		}
	}
	if extra != nil {
		var r Route
		json.Unmarshal(extra, &r)
		json.Unmarshal(extra, &back) // и камни кладём на неё
		Store{dir}.put(&r, time.Now())
	}
	s := newSim()
	s.from, s.sellSec = s.now, 5
	add := func(f string, a ...any) { o.what = append(o.what, fmt.Sprintf(f, a...)) }
	if _, ok := c.has("память Floz", .3); ok {
		os.WriteFile(filepath.Join(dir, "упоры.json"), []byte(savedWalls), 0o644)
		add("память Floz")
	}
	if rnd, ok := c.has("карта", .4); ok {
		w = shaken(w, rnd, &back)
		add("карта")
	}
	if rnd, ok := c.has("Haste", .6); ok {
		late := time.Duration(100+rnd.IntN(400)) * time.Millisecond
		if rnd.IntN(3) == 0 {
			n := 1 + rnd.IntN(10)
			s.menuLag, s.haste = late, func(time.Duration) int { return n }
			add("Haste %d", n)
		} else {
			jumpy(late)(s, rnd)
			add("Haste скачет, меню %v", late)
		}
	}
	if rnd, ok := c.has("лаги", .5); ok {
		rare, long, shot := 150+rnd.IntN(600), 80+rnd.IntN(300), 10+rnd.IntN(40)
		s.lag = func(pic bool) time.Duration {
			switch {
			case rnd.IntN(rare) == 0:
				return time.Duration(long) * time.Millisecond
			case pic:
				return time.Duration(shot+rnd.IntN(15)) * time.Millisecond
			}
			return time.Duration(rnd.IntN(4)) * time.Millisecond
		}
		add("лаги: раз в %d по %d мс, снимок %d мс", rare, long, shot)
	}
	if rnd, ok := c.has("гладко", .3); ok {
		a0 := -480 + rnd.Float64()*420
		a1 := a0 + 20 + rnd.Float64()*120
		s.plain = func(x, z float64) bool { a := z + hiveA; return a > a0 && a < a1 }
		add("гладкий пол %.0f..%.0f", a0, a1)
	}
	if rnd, ok := c.has("камень", .4); ok {
		if x, name := boulder(w, rnd, &back); x != nil {
			w = x
			add("%s", name)
		}
	}
	fast := 1.0
	if rnd, ok := c.has("скорость", .5); ok {
		fast = 1 + (rnd.Float64()*2-1)*.04
		add("скорость на %.1f%% не та", (fast-1)*100)
	}
	kicks := []kick{}
	if rnd, ok := c.has("толчки", .5); ok {
		for t := 20 + rnd.Float64()*40; t < 400; t += 15 + rnd.Float64()*60 {
			sin, cos := math.Sincos(rnd.Float64() * 2 * math.Pi)
			d := 1 + rnd.Float64()*6
			kicks = append(kicks, kick{time.Duration(t * float64(time.Second)), sin * d, cos * d})
		}
		add("толчки: %d", len(kicks))
	}
	m := settleQuiet(s, w, c.hive)
	m.fast, m.kicks = fast, kicks
	e := newEngine(s, Store{dir})
	for _, r := range e.store.fields() {
		if r.Name == "Pine Tree" {
			cfg := e.Config()
			cfg.Hive, cfg.Field, cfg.Many, cfg.Routes, cfg.BagFull = c.hive, r.Name, false, []string{r.ID}, 30
			if err := e.SetConfig(cfg); err != nil {
				o.err = err.Error()
				return
			}
		}
	}
	if err := m.snapshot(e.store, fmt.Sprintf("Улей %d", c.hive)); err != nil {
		o.err = err.Error()
		return
	}
	if err := e.Start(); err != nil {
		o.err = err.Error()
		return
	}
	begun := s.Now()
	for real := time.Now(); e.State().Mode == "run" && e.State().Cycles < 2; time.Sleep(time.Millisecond) {
		if s.Now().Sub(begun) > 12*time.Minute || time.Since(real) > 60*time.Second {
			o.err = "завис"
			break
		}
	}
	e.Stop()
	e.Wait()
	st := e.State()
	defer s.lock()()
	if o.err == "" {
		o.err = st.Error
	}
	o.resets, o.cycles, o.stuck, o.log, o.path = s.resets-1, st.Cycles, st.Stuck, st.Log, m.path
	return
}

type kick struct {
	at   time.Duration
	r, a float64
}

// boulder кладёт на дорогу домой камень, столбик или низкий порог. Рядом всегда остаётся проход.
func boulder(w *bss.World, rnd *rand.Rand, back *bss.Road) (*bss.World, string) {
	var at []bss.Vec
	w.Try(back, func(ms int, b *bss.Body) {
		if ms%100 == 0 && !b.Air {
			at = append(at, b.At)
		}
	})
	corner, _ := w.Place("corner", bss.Corner)
	for range 60 {
		p := at[rnd.IntN(len(at))]
		wr, wa, h := .5+rnd.Float64()*5, .5+rnd.Float64()*5, []float64{3, 6, 10, 30}[rnd.IntN(4)]
		p.R, p.A = p.R+(rnd.Float64()*2-1)*wr, p.A+(rnd.Float64()*2-1)*wa
		if p.R < 5 && p.A > -28 { // здесь же и дорога от улья к пушке, а на ней макрос намеренно ничего не обходит
			continue
		}
		if p.Flat(corner.At) < 25 || p.Flat(at[0]) < 25 {
			continue
		}
		x := &bss.World{Floor: w.Floor, Parts: append(slices.Clone(w.Parts), bss.Part{Name: "камень", Shape: "block",
			At: bss.Vec{R: p.R, A: p.A, H: p.H + h/2 - 1}, Size: [3]float64{2 * wr, h + 2, 2 * wa}, Axes: [3]bss.Vec{{R: 1}, {H: 1}, {A: 1}}}),
			Places: w.Places, Known: w.Known, Cannon: w.Cannon}
		if x.Build() == nil {
			return x, fmt.Sprintf("камень %.0fx%.0f высотой %.0f в %.0f %.0f", 2*wr, 2*wa, h, p.R, p.A)
		}
	}
	return nil, ""
}

func (c trouble) without1(k string) trouble {
	d := trouble{c.n, c.hive, map[string]bool{k: true}}
	for x := range c.without {
		d.without[x] = true
	}
	return d
}

// Случаи, на которых 0.15.20 терял круг: камень перед самым поворотом (12, 15, 30), рывок компьютера в полёте, после которого
// не раскрывался парашют (39, 74), рывок на пути к пушке (85), недолёт до улья (73).
func TestWorldTroubles(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	w := bssWorld(t)
	for _, n := range []int{12, 15, 30, 39, 74, 85, 73} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			t.Parallel()
			if o := (trouble{n, 1 + n%6, nil}).run(t.TempDir(), w, nil); o.bad() {
				t.Errorf("%s: ресетов %d, кругов %d %s\n%s", strings.Join(o.what, "; "), o.resets, o.cycles, o.err, strings.Join(o.log, "\n"))
			}
		})
	}
}

func TestWorldFuzz(t *testing.T) {
	w := bssWorld(t)
	many, _ := strconv.Atoi(os.Getenv("BSS_FUZZ"))
	from, _ := strconv.Atoi(os.Getenv("BSS_FROM"))
	one := os.Getenv("BSS_CASE")
	if one != "" {
		from, _ = strconv.Atoi(one)
		many = 1
	}
	if many == 0 {
		t.Skip("BSS_FUZZ=сколько")
	}
	var extra []byte
	if p := os.Getenv("BSS_ROAD"); p != "" {
		var err error
		if extra, err = os.ReadFile(p); err != nil {
			t.Fatal(err)
		}
	}
	without := map[string]bool{}
	for _, k := range strings.Split(os.Getenv("BSS_WITHOUT"), ",") {
		without[k] = true
	}
	stop := time.Now().Add(100 * time.Second)
	kinds := map[string][]int{} // на чём сорвалось: случаи
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan int)
	bad, all := 0, 0
	for range runtime.GOMAXPROCS(0) + 2 {
		wg.Go(func() {
			for n := range jobs {
				c := trouble{n, 1 + n%6, without}
				o := c.run(t.TempDir(), w, extra)
				why := []string{}
				if o.bad() && one == "" && os.Getenv("BSS_BLAME") != "" { // без какой беды проходит
					for _, k := range troubles {
						if !c.without1(k).run(t.TempDir(), w, extra).bad() {
							why = append(why, k)
						}
					}
				}
				mu.Lock()
				if all++; o.bad() {
					bad++
					if d := os.Getenv("BSS_DUMP"); d != "" { // путь каждого сбоя в свой файл
						b := []byte(fmt.Sprintln(o.what) + strings.Join(o.log, "\n") + "\n")
						for _, p := range o.path {
							b = fmt.Appendln(b, p)
						}
						os.WriteFile(filepath.Join(d, fmt.Sprint(n, ".txt")), b, 0o644)
					}
					k := o.kind()
					kinds[k] = append(kinds[k], n)
					t.Logf("СЛУЧАЙ %d улей %d: ресетов %d, кругов %d, %s | %s | виновато: %s", n, c.hive, o.resets, o.cycles, o.err, strings.Join(o.what, "; "), strings.Join(why, ", "))
					for i, l := range o.log { // что было перед каждым лишним ресетом
						if i > 3 && (strings.Contains(l, "Возвращаюсь к улью") || strings.Contains(l, "Делаю ресет")) {
							t.Logf("      %s", strings.Join(o.log[max(0, i-6):i+1], "\n      "))
						}
					}
				}
				if one != "" {
					t.Log(o.what, o.resets, o.cycles, o.err)
					t.Log(strings.Join(o.log, "\n"))
					(&onMap{s: newSim(), path: o.path}).tell(t)
				}
				mu.Unlock()
			}
		})
	}
	for n := from; n < from+many && time.Now().Before(stop); n++ {
		jobs <- n
	}
	close(jobs)
	wg.Wait()
	t.Logf("случаев %d, сбоев %d", all, bad)
	for k, list := range kinds {
		slices.Sort(list)
		t.Logf("%3d  %s: %v", len(list), k, list)
	}
}

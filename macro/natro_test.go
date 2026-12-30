//go:build kit

package main

import (
	"fmt"
	"io/fs"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	bss "flozmacro/world"
)

// Все файлы Natro читаются, а рисунки не пустые.
func TestNatroParse(t *testing.T) {
	files, _ := fs.Glob(natroFiles, "natro/*/*.ahk")
	if len(files) != 117 {
		t.Errorf("файлов %d", len(files))
	}
	for _, f := range files {
		if _, err := natroScript("", strings.TrimPrefix(f, "natro/")); err != nil {
			t.Error(err)
		}
	}
	for id := range natroPatterns() {
		for size := 1; size <= 5; size++ {
			legs := natroLegs(id, natroSizes[size], 2, 0, false, false)
			x, y, far := 0.0, 0.0, 0.0
			for _, l := range legs {
				dx, dy := way(l.keys)
				x, y = x+dx*l.studs, y+dy*l.studs
				far = max(far, math.Hypot(x, y))
			}
			if size == 3 {
				t.Logf("%s: %d отрезков, уходит на %.0f, в конце %.0f %.0f", id, len(legs), far, x, y)
			}
		}
	}
}

// Каждая дорога Natro на карте: туда с пушкой и пешком, потом домой, от каждого улья.
func TestNatroRoads(t *testing.T) {
	w := bssWorld(t)
	for _, field := range fieldNames {
		for hive := 1; hive <= 6; hive++ {
			for _, foot := range []bool{false, true} {
				t.Run(fmt.Sprint(field, " ", hive, " ", map[bool]string{true: "пешком", false: "пушка"}[foot]), func(t *testing.T) {
					t.Parallel()
					p, ok := w.Place("field", field)
					if !ok {
						t.Skip("поля нет на карте")
					}
					s := newSim()
					s.from = s.now
					if n, _ := strconv.Atoi(os.Getenv("HASTE")); n > 0 {
						s.haste = func(time.Duration) int { return n }
					}
					m := settle(t, s, w, hive)
					e := newEngine(s, Store{t.TempDir()})
					cfg := e.Config()
					cfg.Hive, cfg.OnFoot = hive, foot
					if err := e.SetConfig(cfg); err != nil {
						t.Fatal(err)
					}
					cfg = e.Config()
					e.pace()
					err := e.natroOut(cfg, field)
					at := m.at()
					t0 := s.now.Sub(s.from)
					t.Logf("ИТОГ %s|%d|%v|туда %.0f %.0f %.0f|от середины %.0f %.0f %.0f|%.0f с|yaw %d|%v", field, hive, foot, at.R, at.A, at.H, at.R-p.At.R, at.A-p.At.A, at.H-p.At.H, t0.Seconds(), e.yaw, err)
					if err != nil || math.Abs(at.H-p.At.H) > 8 || at.Flat(p.At) > 60 {
						t.Errorf("не дошёл")
						if hive == 6 {
							m.tell(t)
						}
						return
					}
					err = e.natroPlace(cfg, field)
					spot := m.at()
					here, _, err2 := e.natroHome(cfg, field)
					end := m.at()
					h, _ := w.Place("hive", fmt.Sprint(hive))
					t.Logf("ДОМОЙ %s|%d|%v|из %.0f %.0f|в %.0f %.0f %.0f|от улья %.0f %.0f|%.0f с|%v %v %v", field, hive, foot, spot.R-p.At.R, spot.A-p.At.A, end.R, end.A, end.H, end.R-h.At.R, end.A-h.At.A, (s.now.Sub(s.from) - t0).Seconds(), here, err, err2)
					if !here || end.Flat(h.At) > 14 {
						t.Errorf("домой не дошёл")
						if hive == 6 {
							m.tell(t)
						}
					} else if os.Getenv("TELL") != "" {
						m.tell(t)
					}
				})
			}
		}
	}
}

// Целые круги с фармом: улей, пушка, поле, рисунок, домой, сдача. Ресет нужен только в самом начале.
func TestNatroCircles(t *testing.T) {
	w := bssWorld(t)
	seed, _ := strconv.Atoi(os.Getenv("NATROSEED")) // другая погода на тех же полях: одна погода может просто повезти
	for i, field := range fieldNames {
		for _, kind := range []string{"обычно", "быстро", "лаги", "спринклеры", "буря"} {
			t.Run(fmt.Sprint(field, " ", kind), func(t *testing.T) {
				t.Parallel()
				p, _ := w.Place("field", field)
				s := newSim()
				s.from, s.sellSec = s.now, 5
				hive := 1 + (i+len(kind))%6
				if kind != "обычно" && kind != "буря" {
					weathers[map[string]string{"быстро": "Haste скачет", "лаги": "лаги", "спринклеры": "лаги"}[kind]](s, rand.New(rand.NewPCG(uint64(1+seed), uint64(i))))
				}
				m := settle(t, s, w, hive)
				on, off := 0, 0
				s.within = func() bool {
					ok := m.b.At.R > p.Box[0]-6 && m.b.At.R < p.Box[2]+6 && m.b.At.A > p.Box[1]-6 && m.b.At.A < p.Box[3]+6 && math.Abs(m.b.At.H-p.At.H) < 12
					if ok {
						on++
					} else {
						off++
					}
					return ok
				}
				var w *storm
				if kind == "буря" { // лаги, толчки, скачущий Haste, токены и гибель
					s.wild = true
					w = newStorm(t, m, uint64(i+100*seed), 1)
				}
				e := newEngine(s, Store{t.TempDir()})
				if w != nil {
					w.e = e
					e.finder, e.finderNow, e.finderTook, e.finderRest = w.find, true, 60*time.Millisecond, 40*time.Millisecond
				}
				cfg := e.Config()
				cfg.Learn = "off"
				cfg.Hive, cfg.Field, cfg.MaxMin = hive, field, 2
				if kind == "спринклеры" {
					cfg.SprCount = 1 + i%4
				}
				if err := e.SetConfig(cfg); err != nil {
					t.Fatal(err)
				}
				st := run(t, s, e, func(x State) bool { return x.Cycles >= 4 })
				t.Logf("КРУГИ %s|%s|улей %d|кругов %d|ресетов %d|%v|на поле %d%%|%.0f с|%s", field, kind, hive, st.Cycles, s.resets, e.natroBad, on*100/max(1, on+off), s.now.Sub(s.from).Seconds(), st.Error)
				if kind == "буря" {
					w.notes = nil
				}
				if st.Cycles < 4 || s.resets > 1 {
					t.Errorf("%v", st.Log)
					if os.Getenv("TELL") != "" {
						m.tell(t)
					}
				}
			})
		}
	}
}

// У соседних ульев стоят их хозяева, а к своему иногда подходит гость. Макрос должен дойти до своего улья и никому не предлагать обмен.
func TestNatroHosts(t *testing.T) {
	w := bssWorld(t)
	for hive := 1; hive <= 6; hive++ {
		t.Run(fmt.Sprint(hive), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec = s.now, 5
			m := settle(t, s, w, hive)
			guest := time.Duration(0) // сколько он ещё простоит у нашего улья
			s.rivalPic = load(t, "signs/trade.png")
			s.rival = func() bool {
				for n := 1; n <= 6; n++ {
					if h, _ := w.Place("hive", fmt.Sprint(n)); m.b.At.Flat(h.At) < 12 && s.flying.IsZero() {
						return n != hive || s.now.Sub(s.from)%(3*time.Minute) < guest
					}
				}
				return false
			}
			if hive%2 == 0 {
				guest = 25 * time.Second
			}
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn = "off"
			cfg.Hive, cfg.Field, cfg.MaxMin = hive, "Pine Tree", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 4 })
			t.Logf("улей %d: ресетов %d, обменов %d, %v", hive, s.resets, s.trades, st.Error)
			if st.Error != "" || s.trades > 0 || s.resets > 2 || s.resets > 1 && guest == 0 { // с гостем у своего улья макрос пройдёт мимо и вернётся ресетом
				t.Errorf("%v", st.Log)
			}
		})
	}
}

// Кнопка «Проверить дорогу»: поле туда и обратно, в конце персонаж у своего улья.
func TestNatroTry(t *testing.T) {
	w := bssWorld(t)
	for i, field := range []string{"Pine Tree", "Spider"} {
		s := newSim()
		s.from = s.now
		m := settle(t, s, w, 5)
		e := newEngine(s, Store{t.TempDir()})
		cfg := e.Config()
		cfg.Hive, cfg.OnFoot = 5, field == "Spider"
		if err := e.SetConfig(cfg); err != nil {
			t.Fatal(err)
		}
		id := 9101 + slices.Index(fieldNames, field)
		if err := e.Try(fmt.Sprint(id)); err != nil {
			t.Fatal(err)
		}
		for n := 0; n < 4000 && e.State().Mode != ""; n++ {
			time.Sleep(10 * time.Millisecond)
		}
		h, _ := w.Place("hive", "5")
		st := e.State()
		t.Logf("%d %s: %s, ошибка %q, до улья %.0f", i, field, st.Text, st.Error, m.at().Flat(h.At))
		if st.Error != "" || st.Last != "tried" || m.at().Flat(h.At) > 14 {
			t.Errorf("%v", st.Log)
		}
	}
}

// По дорогам Natro тоже видно, где макрос: иначе застревание потом не разобрать.
func TestNatroMarks(t *testing.T) {
	var b blackBox
	now := time.Unix(1e9, 0)
	if _, _, _, ok := b.where(now); ok {
		t.Fatal("никуда не идёт, а место есть")
	}
	done := b.walks("paths/wf-rose.ahk", now)
	if road, ms, _, ok := b.where(now.Add(3 * time.Second)); !ok || road != "paths/wf-rose.ahk" || ms != 3000 {
		t.Fatal(road, ms, ok)
	}
	done()
	if _, _, _, ok := b.where(now); ok {
		t.Fatal("дорога кончилась, а место есть")
	}
}

// Место на карте: спринклер там, куда его поставил макрос, и камера повёрнута так же. По нему считается край поля.
func TestNatroOnMap(t *testing.T) {
	w := bssWorld(t)
	for i, field := range []string{"Pine Tree", "Rose", "Pumpkin", "Bamboo", "Spider", "Mushroom", "Dandelion", "Sunflower"} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from = s.now
			hive := 1 + i%6
			m := settle(t, s, w, hive)
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Hive, cfg.Field = hive, field
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			e.stop, e.speed = make(chan struct{}), 28
			if err := e.reset(cfg); err != nil {
				t.Fatal(err)
			}
			if err := e.natroOut(cfg, field); err != nil {
				t.Fatal(err)
			}
			if err := e.natroPlace(cfg, field); err != nil {
				t.Fatal(err)
			}
			at := m.b.At
			g := e.onField(field)
			if g == nil {
				t.Fatal("поля нет на карте")
			}
			if d := g.land.far(spotXY{at.R, at.A}); d > 25 {
				t.Errorf("стоит в %.0f %.0f, а на карте %.0f %.0f", at.R, at.A, g.land.x, g.land.y)
			}
			n := &natroWalk{e: e, at: s.Now()}
			if err := n.go1(KeyW, 6); err != nil {
				t.Fatal(err)
			}
			went, want := spotXY{m.b.At.R - at.R, m.b.At.A - at.A}, g.onMap(spotXY{0, 6}).sub(g.land)
			if went.far(want) > 2 {
				t.Errorf("вперёд на карте %.1f, а прошёл %.1f", want, went)
			}
		})
	}
}

// У соседних ульев стоят их хозяева, и вместо подсказки улья там висит обмен. Макрос проходит мимо, доходит до своего улья и ни
// разу не отправляет чужому заявку.
func TestNatroRivals(t *testing.T) {
	w := bssWorld(t)
	for _, hive := range []int{2, 4} {
		t.Run(fmt.Sprint(hive), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec = s.now, 5
			m := settle(t, s, w, hive)
			s.rivalPic = load(t, "signs/trade.png")
			f, _ := w.Place("field", "Bamboo")
			s.within = func() bool {
				return m.b.At.R > f.Box[0]-6 && m.b.At.R < f.Box[2]+6 && m.b.At.A > f.Box[1]-6 && m.b.At.A < f.Box[3]+6
			}
			passed := 0
			var stood []bss.Vec
			for n := hive + 1; n <= hives; n++ {
				p, _ := w.Place("hive", fmt.Sprint(n))
				stood = append(stood, p.At)
			}
			s.rival = func() bool {
				for _, p := range stood {
					if math.Hypot(m.b.At.R-p.R, m.b.At.A-p.A) < 9 {
						passed++
						return true
					}
				}
				return false
			}
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Bamboo", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 4 })
			t.Logf("кругов %d, ресетов %d, заявок %d, у чужих ульев видел подсказку %d раз", st.Cycles, s.resets, s.trades, passed)
			if st.Cycles < 4 || s.trades > 0 || s.resets > 1 || passed == 0 {
				t.Errorf("%v", st.Log)
			}
		})
	}
}

// 28 декабря в 12:48 сосед отошёл от своего улья: подсказка мелькнула и пропала, макрос шаг за шагом вернулся к пушке и сбросился.
// До своего улья он не дошёл один улей. Теперь идёт дальше, даже если ещё не знает, что написано у своего.
func TestNatroPassing(t *testing.T) {
	w := bssWorld(t)
	for _, guest := range []time.Duration{0, 20 * time.Second} { // гость при запуске закрывает подсказку, и макрос её не читал
		t.Run(fmt.Sprint(guest), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec = s.now, 5
			m := settle(t, s, w, 3)
			s.rivalPic = load(t, "signs/trade.png")
			near, _ := w.Place("hive", "4")
			own, _ := w.Place("hive", "3")
			passed, armed := 0, true
			s.rival = func() bool {
				d := m.b.At.Flat(near.At)
				if d > 25 {
					armed = true
				} else if armed && d < 8 && s.flying.IsZero() {
					s.pot, armed = s.now.Add(400*time.Millisecond), false
					passed++
				}
				return s.now.Sub(s.from) < guest && m.b.At.Flat(own.At) < 12
			}
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 3, "Pine Tree", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 3 })
			t.Logf("кругов %d, ресетов %d, заявок %d, подсказка мелькала %d раз", st.Cycles, s.resets, s.trades, passed)
			if st.Cycles < 3 || s.trades > 0 || s.resets > 1 || passed == 0 {
				t.Errorf("%v", st.Log)
			}
		})
	}
}

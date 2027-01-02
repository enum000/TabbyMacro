//go:build kit

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	bss "flozmacro/world"
)

// evict: человека пересадило на другой сервер, своего улья нет, а часть ульев занята.
func evict(s *sim, w *bss.World, m *onMap, taken string, yaw float64) {
	near := func() int {
		for i := 1; i <= hives; i++ {
			h, _ := w.Place("hive", strconv.Itoa(i))
			if m.b.At.Flat(h.At) < 6 && taken[i-1] == '.' {
				return i
			}
		}
		return 0
	}
	s.homeless, m.spawnYaw = true, yaw
	s.free1 = func() bool { return near() > 0 }
	s.claim = func() {
		h, _ := w.Place("hive", strconv.Itoa(near()))
		s.homeless, m.hive, s.hx = false, h.At, worldR+h.At.R
	}
}

// Без улья макрос сам находит свободный, запоминает его номер и фармит дальше, а не встаёт до утра.
func TestClaimHive(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for _, c := range []struct {
		taken string
		yaw   float64
		fast  float64
		want  int
	}{
		{"......", 0, 1, 4}, {"xxxx..", 0, 1, 5}, {"xxxxx.", 0, .93, 6}, {"xxxxx.", 0, 1.06, 6}, {"xx.xxx", 0, 1, 3},
		{".xxxxx", 0, .93, 1}, {".xxxxx", 0, 1.06, 1}, {"x.xxxx", math.Pi, 1, 2}, {"......", math.Pi, 1, 4},
	} {
		t.Run(fmt.Sprint(c), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec, s.rounds = s.now, 5, true
			m := settle(t, s, w, 2)
			m.fast = c.fast
			evict(s, w, m, c.taken, c.yaw)
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 2, "Pine Tree", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 1 })
			t.Logf("улей %d, ресетов %d, %.0f с, %q", e.Config().Hive, s.resets, s.now.Sub(s.from).Seconds(), st.Error)
			if st.Error != "" || e.Config().Hive != c.want || s.homeless {
				t.Errorf("занял %d, а свободен %d\n%v", e.Config().Hive, c.want, st.Log)
				m.tell(t)
			}
		})
	}
}

// drawnDialog рисует окно Roblox о потере связи поверх снимка: ширина и высота, две кнопки или одна.
func drawnDialog(img *image.RGBA, w, h int, base color.RGBA, alone bool) image.Rectangle {
	c := img.Bounds().Min.Add(img.Bounds().Size().Div(2))
	box := image.Rect(c.X-w/2, c.Y-h/2, c.X+w/2, c.Y+h/2)
	draw.Draw(img, box, image.NewUniform(base), image.Point{}, draw.Src)
	text := func(r image.Rectangle, ink color.RGBA) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if (x/3+y/4)%3 == 0 && y%22 < 13 {
					img.SetRGBA(x, y, ink)
				}
			}
		}
	}
	text(image.Rect(c.X-80, box.Min.Y+16, c.X+80, box.Min.Y+36), color.RGBA{255, 255, 255, 255})
	draw.Draw(img, image.Rect(box.Min.X+20, box.Min.Y+55, box.Max.X-20, box.Min.Y+56), image.NewUniform(color.RGBA{120, 120, 120, 255}), image.Point{}, draw.Src)
	text(image.Rect(box.Min.X+40, box.Min.Y+76, box.Max.X-40, box.Max.Y-80), color.RGBA{190, 190, 190, 255})
	btn := image.Rect(c.X+6, box.Max.Y-62, box.Max.X-24, box.Max.Y-20)
	if alone {
		btn.Min.X = box.Min.X + 24
	} else {
		left := image.Rect(box.Min.X+24, btn.Min.Y, c.X-6, btn.Max.Y)
		draw.Draw(img, left, image.NewUniform(color.RGBA{190, 190, 190, 255}), image.Point{}, draw.Src)
		draw.Draw(img, left.Inset(2), image.NewUniform(base), image.Point{}, draw.Src)
	}
	draw.Draw(img, btn, image.NewUniform(color.RGBA{255, 255, 255, 255}), image.Point{}, draw.Src)
	mid := btn.Min.Add(btn.Size().Div(2))
	text(image.Rect(mid.X-40, mid.Y-6, mid.X+40, mid.Y+6), base)
	return btn
}

func TestFindDialog(t *testing.T) {
	bg := load(t, "views/"+firstFile(t, "testdata/views"))
	for _, base := range []color.RGBA{{57, 59, 61, 255}, {39, 41, 48, 255}, {25, 27, 31, 255}} {
		for _, size := range []image.Point{{500, 300}, {400, 240}, {620, 380}} {
			for _, alone := range []bool{false, true} {
				img := image.NewRGBA(image.Rect(0, 0, 960, 600))
				draw.Draw(img, img.Rect, bg, bg.Bounds().Min, draw.Src)
				btn := drawnDialog(img, size.X, size.Y, base, alone)
				d, ok := findDialog(img)
				if !ok || d.alone != alone || !d.button.Min.Add(d.button.Size().Div(2)).In(btn) {
					t.Errorf("%v %v одна %v: нашёл %v %+v, кнопка на %v", base, size, alone, ok, d, btn)
				}
			}
		}
	}
	// в самой игре такого окна нигде нет
	n := 0
	filepath.WalkDir("testdata", func(p string, f fs.DirEntry, err error) error {
		if ext := filepath.Ext(p); err != nil || f.IsDir() || ext != ".png" && ext != ".jpg" {
			return nil
		}
		r, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer r.Close()
		pic, _, err := image.Decode(r)
		if err != nil || pic.Bounds().Dx() < 300 || pic.Bounds().Dy() < 200 {
			return nil
		}
		n++
		if d, ok := findDialog(toRGBA(pic)); ok {
			t.Errorf("%s: нашёл окно, которого нет: %+v", p, d)
		}
		return nil
	})
	t.Log("снимков без окна:", n)
}

func firstFile(t *testing.T, dir string) string {
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range list {
		if filepath.Ext(f.Name()) == ".png" || filepath.Ext(f.Name()) == ".jpg" {
			return f.Name()
		}
	}
	t.Skip("нет снимков")
	return ""
}

// Связь пропала посреди круга, у улья и на поле. Макрос возвращается в игру сам, занимает улей и фармит дальше.
func TestRejoin(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for _, c := range []struct {
		name        string
		after       time.Duration
		alone, dead bool
	}{{"на поле", 60 * time.Second, false, false}, {"по дороге на поле", 25 * time.Second, false, false}, {"по дороге домой", 100 * time.Second, false, false},
		{"кнопка не помогла", 60 * time.Second, false, true}, {"одна кнопка", 60 * time.Second, true, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec, s.rounds = s.now, 5, true
			m := settle(t, s, w, 4)
			link, done := &lostLink{alone: c.alone, dead: c.dead}, false
			link.in = func() {
				evict(s, w, m, "..xxxx", 0)
				s.x, s.z, s.yaw, s.bag, s.flying, s.dead = worldR-87, -82-hiveA, 0, 0, time.Time{}, time.Time{}
				m.dead = false
				m.b.Put(-87, -82, 1.5)
			}
			spy := s.spy
			s.spy = func() {
				if !done && s.now.Sub(s.from) > c.after {
					done, s.cut = true, link
				}
				if s.cut == nil {
					spy()
				}
			}
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 4, "Pine Tree", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			st := run(t, s, e, func(x State) bool { return done && link.clicks+link.new > 0 && x.Cycles >= 2 })
			t.Logf("улей %d, нажал %d, открыл заново %d, %.0f с, кругов %d, %q", e.Config().Hive, link.clicks, link.new, s.now.Sub(s.from).Seconds(), st.Cycles, st.Error)
			if st.Error != "" || e.Config().Hive != 2 || (link.new > 0) != (c.alone || c.dead) {
				t.Errorf("%v", st.Log)
			}
		})
	}
}

// Игра идёт, а улья не видно, и свободного нет. Раньше макрос вставал до утра, теперь открывает игру заново. Выключенный
// переключатель оставляет всё как было.
func TestAnew(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for _, c := range []struct {
		on   bool
		late int // сколько запусков игра не загрузится
	}{{true, 0}, {true, 1}, {false, 0}} {
		on := c.on
		t.Run(fmt.Sprint(c), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec, s.rounds = s.now, 5, true
			m := settle(t, s, w, 4)
			evict(s, w, m, "xxxxxx", 0)
			s.link = &lostLink{late: c.late, in: func() {
				evict(s, w, m, "..xxxx", 0)
				s.x, s.z, s.yaw, s.bag, s.flying, s.dead = worldR-87, -82-hiveA, 0, 0, time.Time{}, time.Time{}
				m.dead = false
				m.b.Put(-87, -82, 1.5)
			}}
			spy := s.spy
			s.spy = func() {
				if s.cut == nil {
					spy()
				}
			}
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin, cfg.Rejoin = "off", 4, "Pine Tree", 1, on
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 1 })
			t.Logf("улей %d, открыл заново %d, %.0f с, %q", e.Config().Hive, s.link.new, s.now.Sub(s.from).Seconds(), st.Error)
			if on && (st.Error != "" || e.Config().Hive != 2 || s.link.new != 1+c.late) || !on && (st.Error == "" || s.link.new != 0) {
				t.Errorf("%v", st.Log)
			}
		})
	}
}

// oddSign — красная или синяя подсказка у чужого улья. Слова в ней макросу незнакомы.
func oddSign(t *testing.T, blue bool) *image.RGBA {
	src := load(t, "signs/trade.png")
	b := src.Bounds()
	out := image.NewRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := src.RGBAAt(b.Min.X+b.Max.X-1-x, y)
			if blue {
				out.SetRGBA(x, y, c)
			} else {
				out.SetRGBA(x, y, color.RGBA{c.B, c.R, c.R, 255})
			}
		}
	}
	return out
}

// У занятых ульев висят подсказки, которых макрос не знает: у соседа выключен обмен. Первая такая не должна обрывать поиск.
func TestClaimPastNeighbours(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for _, c := range []struct {
		taken string
		blue  bool
		want  int
	}{{"..xxxx", false, 2}, {"..xxxx", true, 2}, {"x.xxxx", true, 2}, {"xxxxx.", false, 6}, {"xxxxx.", true, 6}, {".xxxxx", true, 1}} {
		t.Run(fmt.Sprint(c), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec, s.rounds = s.now, 5, true
			m := settle(t, s, w, 2)
			evict(s, w, m, c.taken, 0)
			s.rivalPic = oddSign(t, c.blue)
			s.rival = func() bool {
				for i := 1; i <= hives; i++ {
					if h, _ := w.Place("hive", strconv.Itoa(i)); c.taken[i-1] == 'x' && m.b.At.Flat(h.At) < 6 {
						return true
					}
				}
				return false
			}
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 2, "Pine Tree", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 1 })
			t.Logf("улей %d, ресетов %d, E у чужих %d, %.0f с, %q", e.Config().Hive, s.resets, s.trades, s.now.Sub(s.from).Seconds(), st.Error)
			if st.Error != "" || e.Config().Hive != c.want || s.homeless {
				t.Errorf("занял %d, а свободен %d\n%v", e.Config().Hive, c.want, st.Log)
			}
		})
	}
}

// Свой улей на месте, а у соседей с обеих сторон висит незнакомая подсказка. Домой макрос приходит к себе и номер улья не меняет.
func TestHomeBesideNeighbours(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for _, blue := range []bool{false, true} {
		t.Run(fmt.Sprint(blue), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec, s.rounds = s.now, 5, true
			m := settle(t, s, w, 3)
			s.rivalPic = oddSign(t, blue)
			near := 0
			s.rival = func() bool {
				for _, i := range []int{1, 2, 4, 5, 6} {
					if h, _ := w.Place("hive", strconv.Itoa(i)); m.b.At.Flat(h.At) < 6 {
						near++
						return true
					}
				}
				return false
			}
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 3, "Pine Tree", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 2 })
			t.Logf("ресетов %d, чужие подсказки на экране %d, E у чужих %d, %q", s.resets, near, s.trades, st.Error)
			if st.Error != "" || e.Config().Hive != 3 {
				t.Errorf("улей стал %d\n%v", e.Config().Hive, st.Log)
			}
		})
	}
}

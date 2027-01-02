//go:build kit

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Roblox вылетел: на поле, в пути, у улья, пока макрос ждал игру. Макрос открывает его заново, занимает улей и фармит дальше.
// Если возвращаться в игру выключено, останавливается и говорит почему.
func TestReopen(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	for _, c := range []struct {
		after time.Duration
		on    bool
		late  int
		brief bool // окно вернулось само
	}{{60 * time.Second, true, 0, false}, {25 * time.Second, true, 1, false}, {100 * time.Second, true, 0, false}, {110 * time.Second, true, 0, false},
		{60 * time.Second, true, 0, true}, {60 * time.Second, false, 0, false}} {
		t.Run(fmt.Sprint(c), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec, s.rounds = s.now, 5, true
			m := settle(t, s, w, 4)
			s.link = &lostLink{late: c.late, in: func() {
				evict(s, w, m, "..xxxx", 0)
				s.x, s.z, s.yaw, s.bag, s.flying, s.dead = worldR-87, -82-hiveA, 0, 0, time.Time{}, time.Time{}
				m.dead = false
				m.b.Put(-87, -82, 1.5)
			}}
			spy, done := s.spy, time.Time{}
			s.spy = func() {
				if done.IsZero() && s.now.Sub(s.from) > c.after {
					done, s.shut = s.now, true
				}
				if c.brief && s.shut && s.now.Sub(done) > 8*time.Second {
					s.shut = false
				}
				if s.cut == nil {
					spy()
				}
			}
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin, cfg.Rejoin = "off", 4, "Pine Tree", 1, c.on
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			st := run(t, s, e, func(x State) bool { return !done.IsZero() && x.Cycles >= 2 })
			t.Logf("улей %d, открыл заново %d, %.0f с, кругов %d, %q", e.Config().Hive, s.link.new, s.now.Sub(s.from).Seconds(), st.Cycles, st.Error)
			news, hive := 1+c.late, 2
			if c.brief {
				news, hive = 0, 4
			}
			if c.on && (st.Error != "" || s.link.new != news || e.Config().Hive != hive) || !c.on && (!strings.Contains(st.Error, "закрылось") || s.link.new != 0) {
				t.Errorf("%s", strings.Join(st.Log, "\n"))
			}
		})
	}
}

// Полоску Pollen закрыло уже на поле и надолго. Раньше макрос из-за этого останавливался.
func TestBarGoneOnField(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	s := newSim()
	s.from, s.sellSec = s.now, 5
	settle(t, s, w, 4)
	from := time.Time{}
	spy := s.spy
	s.spy = func() {
		if spy(); from.IsZero() && s.onField > 20*time.Second {
			from = s.now
		}
		s.noHUD = !from.IsZero() && s.now.Sub(from) < 50*time.Second
	}
	e := newEngine(s, Store{t.TempDir()})
	cfg := e.Config()
	cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 4, "Pine Tree", 1
	if err := e.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	st := run(t, s, e, func(x State) bool { return x.Cycles >= 2 })
	if from.IsZero() || st.Error != "" || st.Cycles < 2 {
		t.Errorf("закрыло %v, кругов %d, %q\n%s", !from.IsZero(), st.Cycles, st.Error, strings.Join(st.Log, "\n"))
	}
}

// После ресета экран закрывает вопрос с Yes и No или разговор. Макрос отвечает No, прощёлкивает разговор и фармит дальше.
func TestClearWay(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	words := map[string]image.Image{}
	for _, n := range []string{"yes", "no"} {
		words[n] = pngFile(t, filepath.Join("natro/planters", n+".png"))
	}
	for _, what := range []string{"вопрос", "разговор"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec = s.now, 5
			settle(t, s, w, 4)
			if what == "разговор" {
				s.talk = 6
			} else {
				s.askNo = func(img *image.RGBA) {
					for i, n := range []string{"yes", "no"} {
						b := image.Rect(480+i*200, 380, 600+i*200, 430)
						draw.Draw(img, b.Intersect(img.Rect), image.NewUniform([]color.RGBA{{58, 116, 53, 255}, {201, 39, 28, 255}}[i]), image.Point{}, draw.Src)
						stamp(img, words[n], float64(b.Min.X)+40, float64(b.Min.Y)+10, 1, color.RGBA{247, 255, 249, 255})
					}
				}
			}
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 4, "Pine Tree", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 1 })
			t.Logf("ресетов %d, %q", s.resets, st.Error)
			if st.Error != "" || s.resets > 1 || s.talk > 0 || s.askNo != nil || s.askedYes {
				t.Errorf("ресетов %d, разговор %d, вопрос %v\n%s", s.resets, s.talk, s.askNo != nil, strings.Join(st.Log, "\n"))
			}
		})
	}
}

//go:build kit

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bss "flozmacro/world"
)

// Самый первый путь домой, и персонажа унесло далеко с дороги. Памяти об этой дороге ещё нет, поэтому макрос не осматривается
// и не ходит по следам, а сразу делает ресет. Когда дорогу он уже помнит, сначала ищет её.
func TestBlindRescue(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	w := bssWorld(t)
	for name, round := range map[string]int{"первый круг": 1, "четвёртый круг": 4} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, m, e := pineOn(t, w, 4)
			var at time.Time
			pushed, before := false, 0
			spy := s.spy
			s.spy = func() {
				spy()
				if e.st.Cycles != round || e.st.At != stCannon || pushed {
					return
				}
				if at.IsZero() {
					at, before = s.now, s.resets
				}
				if s.now.Sub(at) > 12*time.Second {
					pushed = true
					p := m.b.At
					h, _ := w.Ground(p.R-25, p.A-14, p.H+12)
					m.b.Put(p.R-25, p.A-14, h+.1)
				}
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= round+1 })
			log := strings.Join(st.Log, "\n")
			b, _ := os.ReadFile(filepath.Join(e.store.dir, "журнал.txt"))
			log += string(b)
			looked := strings.Contains(log, "осматриваюсь") || strings.Contains(log, "по своим следам")
			t.Logf("круги %d, ресеты %d, спасся %d, осматривался %v, застреваний %d", st.Cycles, s.resets-before, st.Saved, looked, st.Stuck)
			if !pushed || st.Cycles < round+1 || st.Error != "" {
				t.Fatalf("не прошёл: толкнуло %v, круги %d, %q\n%s", pushed, st.Cycles, st.Error, log)
			}
			if looked != (round > 1) {
				t.Errorf("осматривался %v\n%s", looked, log)
			}
		})
	}
}

// pineOn ставит персонажа к улью на карте. Макрос знает записанные дороги, но по ним ещё не ходил.
func pineOn(t *testing.T, w *bss.World, hive int) (*sim, *onMap, *Engine) {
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
	s.wild, s.from, s.sellSec = true, s.now, 5
	m := settle(t, s, w, hive)
	e := newEngine(s, Store{dir})
	if err := m.snapshot(e.store, fmt.Sprintf("Улей %d", hive)); err != nil {
		t.Fatal(err)
	}
	for _, r := range e.store.fields() {
		if r.Name == "Pine Tree" {
			cfg := e.Config()
			cfg.Hive, cfg.Field, cfg.Many, cfg.Routes, cfg.MaxMin = hive, r.Name, false, []string{r.ID}, 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
		}
	}
	return s, m, e
}

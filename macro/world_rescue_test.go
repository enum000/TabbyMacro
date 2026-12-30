//go:build kit

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Сбой на карте с настоящими стенками: персонажа сносит посреди дороги, а макрос возвращается без ресета.
func TestWorldRescue(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	w := bssWorld(t)
	for name, c := range map[string]struct {
		stage  int
		after  time.Duration
		dr, da float64
		save   bool // с сейвпоинтами
	}{
		"3 с, назад":   {stCannon, 3 * time.Second, 0, -18, true},
		"6 с, влево":   {stCannon, 6 * time.Second, -15, 0, false},
		"9 с, вправо":  {stCannon, 9 * time.Second, 15, 0, true},
		"12 с, вперёд": {stCannon, 12 * time.Second, 0, 18, false},
		"15 с, вправо": {stCannon, 15 * time.Second, 15, 0, false},
		"18 с, влево":  {stCannon, 18 * time.Second, -15, 0, true},
		"21 с, назад":  {stCannon, 21 * time.Second, 0, -18, false},
		"24 с, вперёд": {stCannon, 24 * time.Second, 0, 18, true},
		"к улью":       {stHome, 700 * time.Millisecond, 0, -16, false},
		"от улья":      {stOut, 900 * time.Millisecond, -12, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			os.MkdirAll(filepath.Join(dir, "маршруты"), 0o755)
			files, _ := filepath.Glob("testdata/roads/*.json")
			for _, f := range files {
				b, _ := os.ReadFile(f)
				os.WriteFile(filepath.Join(dir, "маршруты", filepath.Base(f)), b, 0o644)
			}
			s := newSim()
			s.wild = true
			s.from, s.sellSec = s.now, 5
			m := settle(t, s, w, 4)
			e := newEngine(s, Store{dir})
			m.put(m.corner)
			e.keep(cornerShot("Улей 4"))
			m.put(m.hive)
			for _, r := range e.store.fields() {
				if r.Name == "Pine Tree" {
					cfg := e.Config()
					cfg.Hive, cfg.Field, cfg.Many, cfg.Routes, cfg.MaxMin = 4, r.Name, false, []string{r.ID}, 1
					cfg.SavePoints = c.save
					if err := e.SetConfig(cfg); err != nil {
						t.Fatal(err)
					}
				}
			}
			pushed, at, base := map[int]bool{}, time.Time{}, 0
			spy := s.spy
			s.spy = func() {
				spy()
				now, n := e.st.At, e.st.Cycles
				if n < 3 { // первые круги учится
					base = s.resets
					return
				}
				if now != c.stage || !s.flying.IsZero() || !s.dead.IsZero() {
					at = time.Time{}
					return
				}
				if at.IsZero() {
					at = s.now
				}
				if s.now.Sub(at) > c.after && !pushed[n] {
					pushed[n] = true
					p := m.b.At
					h, _ := w.Ground(p.R+c.dr, p.A+c.da, p.H+12)
					m.b.Put(p.R+c.dr, p.A+c.da, h+.1)
				}
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 6 })
			t.Logf("кругов %d, толчков %d, спасся %d, ресетов сверх первого %d, застреваний %d", st.Cycles, len(pushed), st.Saved, s.resets-base, st.Stuck)
			if st.Error != "" || s.resets > base {
				b, _ := os.ReadFile(e.store.dir + "/журнал.txt")
				t.Errorf("%s %s", st.Error, b)
			}
		})
	}
}

//go:build kit

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Персонаж погибает, когда макрос уже повёл его домой: стоит три секунды и появляется у улья с полным рюкзаком. Макрос должен
// сразу сдать пыльцу, без ресета. Перед чётными ульями камера сначала видит только ровную стенку.
func TestReborn(t *testing.T) {
	t.Parallel()
	w := drawnWorld(t)
	type c struct {
		stage int // 0 — фармит, и рюкзак вот-вот наполнится
		after time.Duration
		hive  int
	}
	for name, c := range map[string]c{
		"в конце фарма":           {0, 0, 1},
		"сразу после фарма":       {stWall, 0, 2},
		"по полю, полсекунды":     {stWall, 500 * time.Millisecond, 3},
		"по полю, секунда":        {stWall, time.Second, 4},
		"по полю, 2 с":            {stWall, 2 * time.Second, 5},
		"по полю, 3 с":            {stWall, 3 * time.Second, 6},
		"по полю, 4 с":            {stWall, 4 * time.Second, 4},
		"вышел из угла":           {stWall, 4*time.Second + 500*time.Millisecond, 1},
		"по дороге, 3 с":          {stWall, 4*time.Second + 3*time.Second, 2},
		"по дороге, 7 с":          {stWall, 4*time.Second + 7*time.Second, 3},
		"по дороге, 11 с":         {stWall, 4*time.Second + 11*time.Second, 4},
		"по дороге, 15 с":         {stWall, 4*time.Second + 15*time.Second, 5},
		"по дороге, 19 с":         {stWall, 4*time.Second + 19*time.Second, 6},
		"сразу после фарма, у 6":  {stWall, 0, 6},
		"по полю, 1,5 с, улей 1":  {stWall, 1500 * time.Millisecond, 1},
		"по дороге, 9 с, улей 1":  {stWall, 4*time.Second + 9*time.Second, 1},
		"по дороге, 13 с, улей 6": {stWall, 4*time.Second + 13*time.Second, 6},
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
			s.wild, s.wall = true, c.hive%2 == 0
			s.from, s.sellSec = s.now, 5
			m := settle(t, s, w, c.hive)
			e := newEngine(s, Store{dir})
			for _, r := range e.store.fields() {
				if r.Name == "Pine Tree" {
					cfg := e.Config()
					cfg.Hive, cfg.Field, cfg.Many, cfg.Routes = c.hive, r.Name, false, []string{r.ID}
					cfg.BagFull = 40
					if err := e.SetConfig(cfg); err != nil {
						t.Fatal(err)
					}
				}
			}
			died, at, base := map[int]bool{}, time.Time{}, 0
			spy := s.spy
			s.spy = func() {
				spy()
				now, n := e.st.At, e.st.Cycles
				if n < 2 {
					base = s.resets
					return
				}
				if now != c.stage || !s.flying.IsZero() || !s.dead.IsZero() || c.stage == 0 && !(s.inField() && s.bag > .39) {
					at = time.Time{}
					return
				}
				if at.IsZero() {
					at = s.now
				}
				if s.now.Sub(at) >= c.after && !died[n] && !m.b.Air {
					died[n] = true
					s.dead = s.now.Add(3 * time.Second)
				}
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 5 })
			b, _ := os.ReadFile(filepath.Join(dir, "журнал.txt"))
			saw := strings.Count(string(b), "появился у улья")
			t.Logf("погиб %d, заметил %d, ресетов сверх первого %d", len(died), saw, s.resets-base)
			if z, _ := e.zones.list(); len(z) > 0 {
				t.Errorf("на месте гибели зона: %+v", z)
			}
			if len(died) < 2 || st.Error != "" || s.resets > base {
				t.Errorf("%s %s", st.Error, b)
			}
		})
	}
}

// Персонаж жив, но макросу показалось, что погиб: камеру прижало к стенке, и картинка сразу стала другой. Улья рядом нет.
// Макрос должен вернуться туда, где был, и дойти без ресета, даже если по этой дороге он ещё ни разу не ходил.
func TestNotReborn(t *testing.T) {
	t.Parallel()
	w := drawnWorld(t)
	for name, c := range map[string]struct {
		stage int
		after time.Duration
		hive  int
		pot   time.Duration // сколько рядом видна подсказка горшка
	}{
		"по полю":               {stWall, time.Second, 3, 0},
		"по дороге, 1 с":        {stWall, 4*time.Second + time.Second, 1, 0},
		"по дороге, 5 с":        {stWall, 4*time.Second + 5*time.Second, 4, 0},
		"по дороге, 9 с":        {stWall, 4*time.Second + 9*time.Second, 2, 0},
		"по дороге, 14 с":       {stWall, 4*time.Second + 14*time.Second, 6, 0},
		"у пушки":               {stWall, 4*time.Second + 21*time.Second, 5, 0},
		"по дороге, 11 с":       {stWall, 4*time.Second + 11*time.Second, 3, 0},
		"по дороге, 7,5 с":      {stWall, 4*time.Second + 7500*time.Millisecond, 5, 0},
		"горшок в углу поля":    {stWall, 4*time.Second + 300*time.Millisecond, 5, 1500 * time.Millisecond},
		"горшок по дороге":      {stWall, 4*time.Second + 6*time.Second, 2, 1500 * time.Millisecond},
		"горшок на поле":        {stWall, 1500 * time.Millisecond, 4, time.Second},
		"горшок мелькнул":       {stWall, 4*time.Second + 10*time.Second, 6, 300 * time.Millisecond},
		"горшок после поворота": {stWall, 4*time.Second + 2*time.Second, 1, 2 * time.Second},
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
			settle(t, s, w, c.hive)
			e := newEngine(s, Store{dir})
			for _, r := range e.store.fields() {
				if r.Name == "Pine Tree" {
					cfg := e.Config()
					cfg.Hive, cfg.Field, cfg.Many, cfg.Routes = c.hive, r.Name, false, []string{r.ID}
					cfg.BagFull = 40
					if err := e.SetConfig(cfg); err != nil {
						t.Fatal(err)
					}
				}
			}
			seemed, at, spy := map[int]bool{}, time.Time{}, s.spy
			s.spy = func() {
				spy()
				if e.st.At != c.stage || !e.vigil.on || e.vigil.field {
					at = time.Time{}
					return
				}
				if at.IsZero() {
					at = s.now
				}
				if n := e.st.Cycles; s.now.Sub(at) >= c.after && !seemed[n] {
					seemed[n] = true
					v := &e.vigil
					v.home, v.blind, v.leapt, v.yaw, v.turn = true, true, s.now.Add(-deadHint), e.yaw, e.yaw
					s.pot = s.now.Add(c.pot)
				}
			}
			st := run(t, s, e, func(x State) bool { return x.Cycles >= 3 })
			b, _ := os.ReadFile(filepath.Join(dir, "журнал.txt"))
			on := strings.Count(string(b), "Иду дальше по дороге")
			t.Logf("показалось %d, пошёл дальше %d, ресетов %d", len(seemed), on, s.resets)
			if len(seemed) < 2 || st.Error != "" || s.resets > 1 || s.lost > 0 { // пыльца при нём, поэтому про гибель даже не пишет
				t.Errorf("%s %s", st.Error, b)
			}
		})
	}
}

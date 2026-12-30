//go:build kit

package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Много кругов Pine Tree подряд на карте со стенками, и всё время что-то мешает: Haste приходит и уходит, игра подвисает,
// пчёлы и чужие игроки закрывают землю, персонажа сносит. SOAK=число прогонов, SOAK_FROM — с какого начать,
// SOAK_SLOW — сколько миллисекунд в среднем занимает снимок экрана на слабом компьютере.
func TestWorldSoak(t *testing.T) {
	t.Parallel()
	w := bssWorld(t)
	runs, from, slow, spare := 2, 0, 0, 1 // spare: случайный лишний ресет общую проверку не роняет
	if n, err := strconv.Atoi(os.Getenv("SOAK_SLOW")); err == nil {
		slow = n
	}
	if n, err := strconv.Atoi(os.Getenv("SOAK")); err == nil {
		runs, spare = n, 0
	}
	if n, err := strconv.Atoi(os.Getenv("SOAK_FROM")); err == nil {
		from = n
	}
	for seed := from; seed < from+runs; seed++ {
		t.Run(fmt.Sprint("прогон ", seed), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewPCG(uint64(seed), 77))
			hive := 1 + seed%6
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
			m := settle(t, s, w, hive)
			e := newEngine(s, Store{dir})
			if err := m.snapshot(e.store, fmt.Sprint("Улей ", hive)); err != nil {
				t.Fatal(err)
			}
			if seed%3 == 0 { // снимок угла есть не у всех: чужую дорогу скачивают без него
				os.Remove(filepath.Join(dir, cornerShot(fmt.Sprint("Улей ", hive))))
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
			// Haste меняется раз в 10–60 секунд
			haste, hasteTill := 0, time.Time{}
			s.haste = func(time.Duration) int {
				if s.now.After(hasteTill) {
					haste, hasteTill = rnd.IntN(8), s.now.Add(time.Duration(10+rnd.IntN(50))*time.Second)
					if rnd.IntN(3) == 0 {
						haste = 0
					}
				}
				return haste
			}
			// игра подвисает: то чуть-чуть, то на треть секунды
			hitch, inAir := time.Time{}, 0
			s.lag = func(shot bool) time.Duration {
				if shot && slow > 0 {
					return time.Duration(rnd.IntN(2*slow)) * time.Millisecond
				}
				if hitch.IsZero() {
					hitch = s.now.Add(time.Duration(5+rnd.IntN(40)) * time.Second)
				}
				if s.now.After(hitch) {
					hitch = time.Time{}
					if !s.flying.IsZero() {
						inAir++
					}
					return time.Duration(100+rnd.IntN(300)) * time.Millisecond
				}
				return time.Duration(rnd.IntN(4)) * time.Millisecond
			}
			// пчёлы и игроки: каждую секунду закрыта другая земля
			crowd := .05 + .25*rnd.Float64()
			s.other = func(x, z float64) bool {
				tick := uint32(s.now.Sub(s.from) / time.Second)
				h := (uint32(int(math.Floor(x/8)))*2654435761 ^ uint32(int(math.Floor(z/8)))*2246822519 ^ tick*3266489917) * 668265263
				h ^= h >> 15
				return float64(h%1000)/1000 < crowd
			}
			next := s.now.Add(3 * time.Minute)
			shoves := 0
			spy := s.spy
			last, stage, story, seen := 0, 0, "", time.Time{}
			var when []int
			busy := 0                    // последний начатый этап
			where := map[string]string{} // где персонаж был на каждой секунде
			tell := func(what string) { story += fmt.Sprintf("%s %s\n", s.now.Format("15:04:05"), what) }
			s.spy = func() {
				spy()
				if k := s.now.Format("15:04:05"); where[k] == "" {
					where[k] = fmt.Sprintf("%.0f %.0f", m.b.At.R, m.b.At.A)
				}
				if s.inField() && s.bag > .2 && s.bag < .9 { // на поле интересного мало
					s.bag = .9
				}
				if a, b, ok := strings.Cut(os.Getenv("SOAK_SEE"), "-"); ok {
					if k := s.now.Format("15:04:05"); k >= a && k <= b && s.now.Sub(seen) >= 200*time.Millisecond {
						seen = s.now
						keys := ""
						for k, d := range s.down {
							if d {
								keys += string(k) + " "
							}
						}
						t.Logf("вижу %s %.1f %.1f %.1f взгляд %.2f думает %d, %s", s.now.Format("05.0"), m.b.At.R, m.b.At.A, m.b.At.H, s.yaw, e.yaw, keys)
					}
				}
				if at := e.st.At; at != stage {
					if at > 0 {
						busy = at
					}
					if t := e.walked; t != nil && stage > 0 {
						marks, good := 0, 0
						if t.old != nil {
							marks = len(t.old.marks)
							for _, m := range t.old.marks {
								if m.good > 0 {
									good++
								}
							}
						}
						tell(fmt.Sprintf("память этапа %d %s: отпечатков %d, проверенных %d, узнал %d, подряд мимо %d, осматривался %d, поправок %d до %.0f", stage, t.r.title(), marks, good, t.sure, t.missed, t.rings, t.fixed, t.most))
					}
					stage = at
				}
				if s.resets != last {
					last = s.resets
					when = append(when, busy)
					tell(fmt.Sprintf("РЕСЕТ на этапе %d", e.st.At))
				}
				if s.now.Before(next) || !s.flying.IsZero() || !s.dead.IsZero() || e.st.At == 0 {
					return
				}
				next = s.now.Add(time.Duration(20+rnd.IntN(100)) * time.Second)
				shoves++
				if rnd.IntN(2) == 0 {
					d := time.Duration(500+rnd.IntN(3000)) * time.Millisecond
					s.drag = s.now.Add(d)
					tell(fmt.Sprintf("тормозит %v на этапе %d, %.0f %.0f", d, e.st.At, m.b.At.R, m.b.At.A))
					return
				}
				far, a := 3+12*rnd.Float64(), 2*math.Pi*rnd.Float64()
				p := m.b.At
				tell(fmt.Sprintf("снесло на %.0f %.0f на этапе %d, %.0f %.0f", far*math.Cos(a), far*math.Sin(a), e.st.At, p.R, p.A))
				for range int(far * 4) { // сквозь стенки не сносит
					m.b.Walk(math.Cos(a)/4, math.Sin(a)/4, .005)
				}
			}
			const rounds = 12
			if err := e.Start(); err != nil {
				t.Fatal(err)
			}
			for e.State().Mode == "run" && e.State().Cycles < rounds {
				time.Sleep(5 * time.Millisecond)
			}
			e.Stop()
			e.Wait()
			st := e.State()
			t.Logf("улей %d, закрыто %.0f%%: кругов %d за %.0f мин, бед %d, спасся %d, ресетов %d, застреваний %d, ресеты на этапах %v", hive, crowd*100, st.Cycles, s.now.Sub(s.from).Minutes(), shoves, st.Saved, s.resets, st.Stuck, when)
			if st.Error != "" || s.resets > 1 {
				b, _ := os.ReadFile(e.store.dir + "/журнал.txt")
				text := ""
				for l := range strings.Lines(string(b)) {
					if len(l) > 19 {
						text += where[l[11:19]] + "\t"
					}
					text += l
				}
				t.Logf("%s\n%s\n%s", st.Error, story, text)
				if st.Error != "" || s.resets > 1+inAir+spare { // если компьютер завис в полёте, парашют раскрывается поздно и ресет законный
					t.Error("лишние ресеты")
				}
			}
		})
	}
}

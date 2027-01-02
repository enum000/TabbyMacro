//go:build kit

package main

import (
	"math/rand/v2"
	"os"
	"strconv"
	"testing"
	"time"
)

// haltSeed — другой случайный мир и другие минуты.
func haltSeed() int {
	if n, err := strconv.Atoi(os.Getenv("HALTSEED")); err == nil {
		return n
	}
	return 2
}

// Идёт без других тестов: когда процессор занят, часы игры убегают вперёд, пока тест ждёт своей очереди.
// Стоп и пауза в любом месте круга: стоп сразу, пауза сразу или после приземления, а после неё макрос работает дальше.
func TestHalt(t *testing.T) {
	e, f, _ := superWorld(t, haltSeed(), 1)
	cfg := e.Config()
	cfg.Planters.On, cfg.Collect.On, cfg.Quests.On, cfg.MaxMin = true, true, true, 3
	cfg.Quests.Givers = []string{"polar", "bucko", "riley"}
	if err := e.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(uint64(haltSeed()), 7))
	pass := func(d time.Duration, until func(State) bool) time.Duration {
		from := f.Now()
		for st := e.State(); st.Mode == "run" && f.Now().Sub(from) < d && !until(st); st = e.State() {
			time.Sleep(100 * time.Microsecond)
		}
		return f.Now().Sub(from)
	}
	never := func(State) bool { return false }
	for n := range 24 {
		if err := e.Start(); err != nil {
			t.Fatal(err)
		}
		pass(time.Duration(r.Float64()*r.Float64()*600*float64(time.Second)), never)
		if n%2 == 0 {
			was := e.State()
			e.Pause()
			d := pass(time.Minute, func(s State) bool { return s.Phase == "pause" })
			t.Logf("пауза через %v, «%s»", d, was.Text)
			if d > 20*time.Second {
				t.Errorf("пауза через %v, «%s»", d, was.Text)
			}
			pass(90*time.Second, never)
			if n%4 == 0 { // снять паузу и работать дальше
				e.Pause()
				pass(time.Minute, never)
			}
		}
		st := e.State()
		if st.Mode != "run" {
			t.Fatalf("сам остановился: %s", st.Error)
		}
		at := f.Now()
		e.Stop()
		e.Wait()
		if d := f.Now().Sub(at); d > 500*time.Millisecond {
			t.Errorf("стоп через %v: «%s»", d, st.Text)
		}
		if st = e.State(); st.Halting || st.Paused {
			t.Error("после остановки остались пометки", st.Halting, st.Paused)
		}
	}
}

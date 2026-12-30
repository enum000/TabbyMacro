//go:build kit

package main

import (
	"math/rand/v2"
	"os"
	"testing"
	"time"
)

// Персонажа уносит с дороги, а макрос возвращается сам и ресет не делает.
func TestRescue(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	for name, c := range map[string]struct {
		stage  int
		dx, dz float64
		drag   time.Duration
		after  time.Duration
	}{
		"толкнули по дороге к пушке": {stCannon, 14, 12, 0, 1500 * time.Millisecond},
		"унесло по дороге к пушке":   {stCannon, -18, 12, 0, 6500 * time.Millisecond},
		"потерял две секунды":        {stCannon, 0, 0, 2 * time.Second, 5 * time.Second},
		"потерял четыре секунды":     {stCannon, 0, 0, 4 * time.Second, 2 * time.Second},
		"по дороге к улью":           {stHome, 8, 18, 0, 700 * time.Millisecond},
		"от улья к пушке":            {stOut, -5, 25, 0, 600 * time.Millisecond},
		"от улья еле идёт":           {stOut, 0, 0, 900 * time.Millisecond, 300 * time.Millisecond},
	} {
		for seed := range uint64(3) {
			t.Run(name+" "+itoa(int(seed)), func(t *testing.T) {
				t.Parallel()
				s := newSim()
				s.walls, s.wild = true, true
				e, err := recorded(t, s, turnedWalk)
				if err != nil {
					t.Fatal(err)
				}
				backs(t, s, e, func() error { return e.RecordBack("Сосны") }, home3)
				if n := len(e.memos(false)); n < 3 {
					t.Fatal("дорог в памяти:", n)
				}
				rnd := rand.New(rand.NewPCG(3, seed))
				k := .8 + .4*rnd.Float64()
				var at time.Time
				pushed := map[int]bool{}
				s.resets, s.bag = 0, 0
				st := State{}
				s.spy = func() {
					now := e.st.At // пишет тот же поток, замок не нужен
					if now != c.stage {
						at = time.Time{}
						return
					}
					if at.IsZero() {
						at = s.now
					}
					if n := e.st.Cycles; s.now.Sub(at) > c.after && !pushed[n] {
						pushed[n] = true
						s.x, s.z = s.x+c.dx*k, s.z+c.dz*k
						s.drag = s.now.Add(time.Duration(float64(c.drag) * k))
					}
				}
				st = run(t, s, e, func(x State) bool { return x.Cycles >= 4 })
				t.Logf("кругов %d, толчков %d, спасся %d, ресетов %d, %.0f с", st.Cycles, len(pushed), st.Saved, s.resets, s.now.Sub(e.started).Seconds())
				if st.Error != "" || s.resets > 2 {
					t.Errorf("%s %v", st.Error, func() string { b, _ := os.ReadFile(e.store.dir + "/журнал.txt"); return string(b) }())
				}
			})
		}
	}
}

// Игра обновилась, и земля всюду стала другой: память врёт, но фарм от этого не останавливается.
func TestWorldChanged(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	s := newSim()
	s.walls, s.wild = true, true
	e, err := recorded(t, s, turnedWalk)
	if err != nil {
		t.Fatal(err)
	}
	backs(t, s, e, func() error { return e.RecordBack("Сосны") }, home3)
	s.resets, s.bag, s.other = 0, 0, patches(0)
	st := run(t, s, e, func(x State) bool { return x.Cycles >= 8 })
	t.Logf("кругов %d, спасался %d, ресетов %d", st.Cycles, st.Saved, s.resets)
	if st.Error != "" || st.Cycles < 8 || s.resets > 4 {
		b, _ := os.ReadFile(e.store.dir + "/журнал.txt")
		t.Errorf("%s %s", st.Error, b)
	}
}

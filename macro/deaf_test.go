//go:build kit

package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"
)

// deaf: игра не замечает некоторые повороты камеры.
type deaf struct {
	*sim
	r    *rand.Rand
	rate float64
	skip map[Key]bool
	lost int
}

func (d *deaf) Send(k Key, down bool) {
	if k == KeyLeft || k == KeyRight {
		if down {
			d.skip[k] = d.r.Float64() < d.rate
			if d.skip[k] {
				d.lost++
			}
		}
		if d.skip[k] {
			return
		}
	}
	d.sim.Send(k, down)
}

// Каждый десятый поворот камеры игра не замечает, а домой макрос всё равно приходит. Без сверки по земле любой такой поворот стоил рюкзака.
func TestDeaf(t *testing.T) {
	t.Parallel()
	if os.Getenv("BSS_WORLD") == "" {
		t.Skip("нужна карта, см. world/README.md")
	}
	w := bssWorld(t)
	rate := .1
	if f, err := strconv.ParseFloat(os.Getenv("RATE"), 64); err == nil {
		rate = f
	}
	seeds, _ := strconv.Atoi(os.Getenv("SEEDS"))
	seeds = max(1, seeds)
	for _, field := range fieldNames {
		if field == "Stump" || field == "Pepper" { // сюда пушка на этой карте не доносит
			continue
		}
		t.Run(field, func(t *testing.T) {
			t.Parallel()
			miss, all, lost, hard := 0, 0, 0, 0
			for hive := 1; hive <= 6; hive++ {
				for seed := range seeds {
					s := newSim()
					s.from = s.now
					m := settle(t, s, w, hive)
					d := &deaf{s, rand.New(rand.NewPCG(uint64(seed), uint64(hive))), 0, map[Key]bool{}, 0}
					e := newEngine(d, Store{t.TempDir()})
					cfg := e.Config()
					cfg.Hive = hive
					e.SetConfig(cfg)
					cfg = e.Config()
					e.pace()
					e.stop = make(chan struct{})
					if e.natroOut(cfg, field) != nil || e.natroPlace(cfg, field) != nil {
						continue
					}
					s.mu.Lock()
					s.bag = 1
					s.mu.Unlock()
					e.look()
					d.rate = rate
					here, _, err := e.natroHome(cfg, field)
					h, _ := w.Place("hive", fmt.Sprint(hive))
					all++
					lost += d.lost
					hard += btoi(d.lost > 0)
					if !here || m.at().Flat(h.At) > 14 {
						miss++
						t.Logf("улей %d: потеряно %d, конец %v, %v", hive, d.lost, m.at(), err)
					}
				}
			}
			if miss > 0 {
				t.Error("не дошёл до улья")
			}
			t.Logf("ИТОГ %s: мимо %d из %d, дорог с пропажей %d, поворотов пропало %d", field, miss, all, hard, lost)
		})
	}
}

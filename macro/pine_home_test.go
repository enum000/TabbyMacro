package main

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestPineHomeLags: с Pine Tree домой при лагах. Прежде персонаж прыгал с самого края прохода, цеплял планером забор и чаще,
// чем в каждый третий раз, не доходил до ульев. Если улей с первого раза не нашёлся, его находит второй поиск, и рюкзак не пропадает.
func TestPineHomeLags(t *testing.T) {
	w := bssWorld(t)
	var homes, missed, lost atomic.Int32
	t.Run("круги", func(t *testing.T) {
		for seed := range 24 {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				s := newSim()
				s.from, s.sellSec = s.now, 5
				rnd := rand.New(rand.NewPCG(uint64(seed), 0))
				weathers["лаги"](s, rnd)
				quick := rnd.IntN(8)
				hive := 1 + seed%6
				settle(t, s, w, hive)
				e := newEngine(s, Store{t.TempDir()})
				cfg := e.Config()
				cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Pine Tree", 1
				if err := e.SetConfig(cfg); err != nil {
					t.Fatal(err)
				}
				s.haste = func(d time.Duration) int { return (quick + int(d/(4*time.Second))) % 8 }
				st := run(t, s, e, func(x State) bool { return x.Cycles >= 3 })
				homes.Add(2)
				missed.Add(int32(strings.Count(strings.Join(st.Log, "\n"), "Свой улей не нашёл")))
				lost.Add(int32(100 * s.lost))
			})
		}
	})
	t.Logf("мимо улья %d из %d", missed.Load(), homes.Load())
	if t.Logf("пропало рюкзаков %.2f", float64(lost.Load())/100); lost.Load() > 100 {
		t.Error("пыльца пропадает")
	}
	if missed.Load()*5 > homes.Load() {
		t.Error("слишком часто мимо")
	}
}

// TestLatePrompt: подсказка у улья появляется с опозданием, и на бегу её не поймать. После первого
// промаха макрос сразу ищет улей по середине площадок и больше мимо не ходит.
func TestLatePrompt(t *testing.T) {
	w := bssWorld(t)
	for _, late := range []time.Duration{300 * time.Millisecond, 400 * time.Millisecond} {
		for hive := 1; hive <= 6; hive++ {
			t.Run(fmt.Sprint(late, " ", hive), func(t *testing.T) {
				t.Parallel()
				s := newSim()
				s.from, s.sellSec, s.slowHint = s.now, 5, late
				settle(t, s, w, hive)
				e := newEngine(s, Store{t.TempDir()})
				cfg := e.Config()
				cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Pine Tree", 1
				if err := e.SetConfig(cfg); err != nil {
					t.Fatal(err)
				}
				s.haste = func(time.Duration) int { return 0 }
				st := run(t, s, e, func(x State) bool { return x.Cycles >= 4 })
				n := strings.Count(strings.Join(st.Log, "\n"), "Свой улей не нашёл")
				t.Logf("мимо %d, пропало %.2f", n, s.lost)
				if n > 1 || s.lost > 0 {
					t.Error(st.Log)
				}
			})
		}
	}
}

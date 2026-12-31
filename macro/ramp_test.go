package main

import (
	"fmt"
	"strings"
	"testing"
)

// TestRampFar: персонаж идёт на четверть медленнее, чем показывает меню. Раньше от дальних ульев он не доходил до пушки.
func TestRampFar(t *testing.T) {
	w := bssWorld(t)
	for hive := 1; hive <= 6; hive++ {
		t.Run(fmt.Sprint(hive), func(t *testing.T) {
			t.Parallel()
			s := newSim()
			s.from, s.sellSec = s.now, 5
			m := settle(t, s, w, hive)
			m.fast = .75
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", hive, "Mountain Top", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			missed := func(x State) bool { return strings.Contains(strings.Join(x.Log, "\n"), "Пушку не нашёл") }
			if st := run(t, s, e, func(x State) bool { return missed(x) || s.resets >= 3 }); missed(st) {
				t.Error("не дошёл до пушки")
			}
		})
	}
}

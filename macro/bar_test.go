package main

import (
	"strings"
	"testing"
)

// Полоску Pollen закрыло окно игры: макрос пробует снова и работает дальше. Если её нет совсем, он всё же останавливается и говорит почему.
func TestHiddenBar(t *testing.T) {
	w := bssWorld(t)
	for name, back := range map[string]bool{"закрыло на время": true, "нет совсем": false} {
		t.Run(name, func(t *testing.T) {
			s := newSim()
			s.from, s.sellSec = s.now, 5
			settle(t, s, w, 4)
			e := newEngine(s, Store{t.TempDir()})
			cfg := e.Config()
			cfg.Learn, cfg.Hive, cfg.Field, cfg.MaxMin = "off", 4, "Mountain Top", 1
			if err := e.SetConfig(cfg); err != nil {
				t.Fatal(err)
			}
			p, _ := w.Place("field", "Mountain Top")
			s.within = func() bool { return s.x-worldR > p.Box[0]-6 && s.x-worldR < p.Box[2]+6 }
			s.noHUD = true
			st := run(t, s, e, func(x State) bool {
				if back && strings.Contains(strings.Join(x.Log, "\n"), "Не вижу полоску Pollen, пробую ещё раз") {
					s.mu.Lock()
					s.noHUD = false
					s.mu.Unlock()
				}
				return x.Cycles >= 2
			})
			if back && (st.Error != "" || st.Cycles < 2) || !back && !strings.Contains(st.Error, "не вижу полоску Pollen") {
				t.Errorf("кругов %d, ошибка %q\n%s", st.Cycles, st.Error, strings.Join(st.Log, "\n"))
			}
		})
	}
}

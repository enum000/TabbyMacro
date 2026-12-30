package main

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestErrands(t *testing.T) {
	was := errands
	defer func() { errands = was }()
	errands = map[string]errand{}
	s := newSim()
	e := newEngine(s, Store{t.TempDir()})
	var did []string
	left := map[string]int{"quests": 1, "planters": 2}
	for id := range left {
		enlist(errand{id: id, name: id, due: func(*Engine, Config, time.Time) bool { return left[id] > 0 },
			run: func(e *Engine, _ Config) (bool, error) {
				if e.State().Errand != id {
					t.Error("не видно, чем занят:", e.State().Errand)
				}
				did, left[id] = append(did, id), left[id]-1
				return true, nil
			}})
	}
	if err := e.doErrands(e.Config()); err != nil || !slices.Equal(did, []string{"planters", "planters", "quests"}) || e.State().Errand != "" {
		t.Fatal(err, did, e.State().Errand)
	}
	// чужая ошибка останавливает круг, своя ждёт всё дольше
	left["quests"], did = 9, nil
	d := errands["quests"]
	d.run = func(*Engine, Config) (bool, error) { return false, errStop }
	enlist(d)
	if err := e.doErrands(e.Config()); !errors.Is(err, errStop) {
		t.Fatal(err)
	}
	if err := fmt.Errorf("не нашёл%w", errErrand); !errandFault(err) || errandFault(errStop) || errandFault(errFocus) {
		t.Fatal("ошибки перепутаны")
	}
	for i, want := range []time.Duration{5, 10, 20, 40, 60, 60} {
		if e.slipped("quests"); e.slips["quests"].till != s.now.Add(want*time.Minute) {
			t.Error(i, e.slips["quests"].till.Sub(s.now))
		}
	}
	if err := e.doErrands(e.Config()); err != nil { // рано
		t.Fatal(err)
	}
}

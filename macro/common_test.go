package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Чужой совет берётся с первого же раза, а плохой не мешает найти свой обход.
func TestCommonMemory(t *testing.T) {
	oldRoads(t)
	t.Parallel()
	type word struct {
		Spot
		ok bool
	}
	play := func(cure Cure, wide float64) (got []word, st State, own []Snag, asked bool) {
		s := newSim()
		e, err := recorded(t, s, walk)
		if err != nil {
			t.Fatal(err)
		}
		road, _ := e.store.road(1)
		road.From = "7-2"
		file, _ := e.store.routePath(road.ID)
		if err := save(file, road); err != nil {
			t.Fatal(err)
		}
		e.outToo = true
		s.boxes = []rock{{12, -40, 14, 4, false}}
		var mu sync.Mutex
		e.told = func(s Spot, ok bool) { mu.Lock(); got = append(got, word{s, ok}); mu.Unlock() }
		if cure != "" {
			var list []Spot
			for ms := 0; ms < 20000; ms += 700 {
				for leg := range 6 {
					list = append(list, Spot{Path: "7", N: 2, Leg: leg, Ms: ms, Cure: cure, Wide: wide, People: 3})
				}
			}
			e.common.Store(sortSpots(list))
		}
		st = run(t, s, e, func(x State) bool { return x.Cycles >= 2 })
		log, _ := os.ReadFile(filepath.Join(e.store.dir, "журнал.txt"))
		return got, st, e.trouble()[road.ID], strings.Contains(string(log), "застревали и другие")
	}
	got, st, own, asked := play("", 0)
	if len(got) == 0 || !got[0].ok || got[0].Cure != byLeft || got[0].Path != "7" || got[0].N != 2 || asked {
		t.Fatalf("%+v %v", got, st.Log)
	}
	wide := got[0].Wide
	got, st, own, asked = play(byLeft, wide)
	if st.Error != "" || !asked || len(got) == 0 || !got[0].ok || len(own) != 1 || own[0].Cure != byLeft {
		t.Fatalf("хороший совет: %q %+v %+v %v", st.Error, got, own, st.Log)
	}
	got, st, own, asked = play(byRight, 22)
	if st.Error != "" || !asked || st.Cycles < 2 || len(got) == 0 {
		t.Fatalf("плохой совет: %q %+v %+v %v", st.Error, got, own, st.Log)
	}
	t.Logf("%+v %+v", got, own)
}

// С сервера могло прийти что угодно.
func TestCommonBad(t *testing.T) {
	m := *sortSpots([]Spot{{Path: "1", N: 1, Leg: 1, Ms: 5, Cure: "телепорт", People: 9}, {Path: "1", N: 1, Leg: -1, Cure: byHop, People: 9},
		{Path: "1", N: 1, Leg: 1, Cure: byHop, People: 1}, {Path: "1", N: 1, Leg: 1, Cure: byLeft, Wide: 900, People: 3}})
	if l := m[roadEnd{"1-1", false}]; len(m) != 1 || len(l) != 1 || l[0].Wide != mostWide {
		t.Fatal(m)
	}
	if r := (&Route{ID: "5", From: "1-1", anywhere: true}); r.common() != "" {
		t.Fatal("дорога с любого места поля не общая")
	}
}
